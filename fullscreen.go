package main

import "time"

type fullscreenFrame struct{ left, top, right, bottom int32 }

func (f fullscreenFrame) valid() bool {
	return f.left < f.right && f.top < f.bottom
}

type fullscreenSample struct {
	frame, monitor                         fullscreenFrame
	visible, minimized, maximized, caption bool
	resizeFrame, excluded                  bool
}

func (s fullscreenSample) eligible() bool {
	// Ordinary framed maximized apps remain ordinary even when the
	// auto-hidden taskbar doesn't reserve a work-area strip. Chromium F11
	// strips WS_CAPTION and WS_THICKFRAME but can retain WS_MAXIMIZE.
	return !s.excluded && s.visible && !s.minimized && !s.caption && !(s.maximized && s.resizeFrame)
}

func (s fullscreenSample) coversMonitor() bool {
	if !s.eligible() || !s.frame.valid() || !s.monitor.valid() {
		return false
	}
	// Two physical pixels allow for compositor rounding or a presentation
	// edge. Test against the entire monitor, not its taskbar-free work area.
	// The foreground can span multiple monitors, but it has to cover this one.
	edge := int64(2)
	if s.maximized {
		// For the ambiguous chromeless/zoomed case require actual complete
		// coverage. Don't count a thin taskbar activation strip as covered.
		edge = 0
	}
	f, m := s.frame, s.monitor
	return int64(f.left)-int64(m.left) <= edge && int64(f.top)-int64(m.top) <= edge &&
		int64(m.right)-int64(f.right) <= edge && int64(m.bottom)-int64(f.bottom) <= edge
}

const (
	fullscreenPollEvery = 90 * time.Millisecond
	fullscreenEnter     = 140 * time.Millisecond
	fullscreenLeave     = 220 * time.Millisecond
)

type fullscreenGate struct {
	polled, changed time.Time
	candidate       uintptr
	hidden          bool
	initialized     bool
	transition      bool
}

// A zero sample is ordinary foreground (including a transient NULL); a
// nonzero sample identifies the fullscreen window. Only one native probe
// runs per interval, regardless of the overlay's animation frame rate.
func (g *fullscreenGate) poll(now time.Time, probe func() uintptr) bool {
	if g.initialized && now.Before(g.polled) {
		*g = fullscreenGate{}
	}
	if g.initialized && now.Sub(g.polled) < fullscreenPollEvery {
		return g.hidden
	}
	g.polled = now
	next := probe()
	want := next != 0
	if !g.initialized {
		// Do not flash the overlay when its first frame is already on top
		// of a stable fullscreen foreground.
		g.initialized, g.hidden = true, want
		return g.hidden
	}
	if want == g.hidden {
		g.transition = false
		return g.hidden
	}
	if !g.transition || g.candidate != next {
		g.transition, g.candidate, g.changed = true, next, now
		return g.hidden
	}
	delay := fullscreenLeave
	if want {
		delay = fullscreenEnter
	}
	if now.Sub(g.changed) >= delay {
		g.hidden, g.transition = want, false
	}
	return g.hidden
}
