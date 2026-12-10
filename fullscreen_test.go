package main

import (
	"testing"
	"time"
)

func TestFullscreenRequiresCoverageOfPetMonitor(t *testing.T) {
	// The pet is on the left-hand 2560x1440 monitor; monitors can have
	// negative origins or sit at a different height on the virtual screen.
	m := fullscreenFrame{-2560, -200, 0, 1240}
	test := []struct {
		name  string
		frame fullscreenFrame
		want  bool
	}{
		{"borderless or exclusive fullscreen", m, true},
		{"DWM rounding or a small frame inset", fullscreenFrame{-2559, -198, -1, 1238}, true},
		{"reaches full width but leaves room for taskbar", fullscreenFrame{-2560, -200, 0, 1192}, false},
		{"next monitor only", fullscreenFrame{0, 0, 1920, 1080}, false},
		{"foreground on both monitors", fullscreenFrame{-2560, -200, 1920, 1240}, true},
		{"spans both but leaves some of pet's monitor", fullscreenFrame{-2500, -200, 1920, 1240}, false},
		{"ordinary large window", fullscreenFrame{-2400, -140, -160, 1140}, false},
		{"invalid rect", fullscreenFrame{-2560, -200, -2560, 1240}, false},
	}
	for _, c := range test {
		t.Run(c.name, func(t *testing.T) {
			s := fullscreenSample{frame: c.frame, monitor: m, visible: true}
			if s.coversMonitor() != c.want {
				t.Errorf("coverage = %v, want %v", s.coversMonitor(), c.want)
			}
		})
	}
}

func TestFullscreenIgnoresMaximizedAndOwnedEvenWithFullCoverage(t *testing.T) {
	frame := fullscreenFrame{0, 0, 1920, 1080}
	for _, tc := range []struct {
		name  string
		alter func(*fullscreenSample)
	}{
		{"maximized with auto-hidden taskbar", func(s *fullscreenSample) { s.maximized, s.resizeFrame = true, true }},
		{"captioned foreground with custom height", func(s *fullscreenSample) { s.caption = true }},
		{"hidden", func(s *fullscreenSample) { s.visible = false }},
		{"minimized", func(s *fullscreenSample) { s.minimized = true }},
		{"desktop, shell or own window", func(s *fullscreenSample) { s.excluded = true }},
		{"monitor unavailable", func(s *fullscreenSample) { s.monitor = fullscreenFrame{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fullscreenSample{frame: frame, monitor: frame, visible: true}
			tc.alter(&s)
			if s.coversMonitor() {
				t.Errorf("should not hide: %+v", s)
			}
		})
	}
}

func TestFullscreenFromMaximizedChromiumWindow(t *testing.T) {
	frame := fullscreenFrame{0, 0, 1920, 1080}
	// Chromium's fullscreen handler removes the caption and resize frame,
	// but leaves the existing maximize flag while sizing to the monitor.
	s := fullscreenSample{frame: frame, monitor: frame, visible: true, maximized: true}
	if !s.coversMonitor() {
		t.Fatal("F11 from a previously maximized native window did not count as fullscreen")
	}
	s.frame.bottom--
	if s.coversMonitor() {
		t.Fatal("ambiguous borderless maximized windows must cover even the auto-hide activation strip")
	}
}

func TestFullscreenGateDebouncesAndLimitsPolling(t *testing.T) {
	start := time.Unix(1, 0)
	var g fullscreenGate
	var current uintptr
	var calls int
	sample := func() uintptr { calls++; return current }
	check := func(ms int, hwnd uintptr, want bool) {
		t.Helper()
		current = hwnd
		if hidden := g.poll(start.Add(time.Duration(ms)*time.Millisecond), sample); hidden != want {
			t.Errorf("at %d ms for HWND %d, hidden = %v, want %v", ms, hwnd, hidden, want)
		}
	}
	check(0, 0, false)
	for ms := 1; ms < 90; ms++ {
		check(ms, 7, false)
	}
	if calls != 1 {
		t.Fatalf("expected one native probe during the first interval, got %d", calls)
	}
	check(90, 7, false) // short activation doesn't hide
	check(180, 0, false)
	check(270, 7, false)
	check(360, 8, false) // different foreground restarts confirmation
	check(450, 8, false)
	check(540, 8, true)
	check(630, 0, true) // fleeting NULL on focus change doesn't reveal
	check(720, 9, true) // fullscreen → fullscreen stays hidden
	check(810, 0, true)
	check(900, 0, true)
	check(990, 0, true)
	check(1080, 0, false)
}

func TestFullscreenGateStartsHiddenWithoutFlashing(t *testing.T) {
	var g fullscreenGate
	start := time.Unix(0, 0)
	if !g.poll(start, func() uintptr { return 42 }) {
		t.Fatal("started visible over an existing fullscreen program")
	}
	if g.poll(start.Add(-time.Second), func() uintptr { return 0 }) {
		t.Fatal("a fresh clock must take a fresh reading")
	}
}
