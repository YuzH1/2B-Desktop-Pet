package main

import (
	"bytes"
	"testing"
	"time"
)

func TestFocusTimerPreservesDeadlineAndCompletesOnce(t *testing.T) {
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	var f focusTimer
	if f.active() || f.remaining(start) != 0 || f.tick(start) {
		t.Fatal("idle timer has a countdown or completion")
	}
	f.start(start)
	f.start(start.Add(2 * time.Minute)) // Double-clicking Start must not add time.
	if !f.active() {
		t.Fatal("timer did not start")
	}
	if got := f.remaining(start.Add(2 * time.Minute)); got != 23*time.Minute {
		t.Fatalf("timer restarted or used incorrect elapsed duration: %v", got)
	}
	if got := f.remaining(start.Add(-time.Hour)); got != focusDuration {
		t.Fatalf("negative elapsed time added to a fresh countdown: %v", got)
	}
	deadline := start.Add(focusDuration)
	if f.tick(deadline.Add(-time.Nanosecond)) || f.remaining(deadline.Add(-time.Nanosecond)) != time.Nanosecond {
		t.Fatal("timer finished early")
	}
	if !f.tick(deadline) || f.active() || f.remaining(deadline) != 0 {
		t.Fatal("timer failed to finish at its deadline and go idle")
	}
	if f.tick(deadline) || f.tick(deadline.Add(time.Hour)) {
		t.Fatal("completion repeated")
	}
}

func TestFocusTimerAbandonmentAndHiddenCompletion(t *testing.T) {
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	var f focusTimer
	f.start(start)
	f.stop()
	if f.active() || f.tick(start.Add(time.Hour)) {
		t.Fatal("cancelled timer emitted a completion")
	}
	start = start.Add(time.Hour)
	f.start(start)
	// Consume while hidden (or after delayed ticks) without playing the cue;
	// the active window must not be notified for that completed session.
	if !f.tick(start.Add(focusDuration + 5*time.Second)) {
		t.Fatal("missed an elapsed deadline while hidden")
	}
	if f.tick(start.Add(focusDuration+6*time.Second)) || f.active() {
		t.Fatal("elapsed hidden timer leaked a deferred cue")
	}
	f.start(start.Add(focusDuration + 7*time.Second))
	if !f.active() || f.remaining(start.Add(focusDuration+7*time.Second)) != focusDuration {
		t.Fatal("could not start another timer after completion")
	}
}

func TestFocusRemainingLabelRoundsUpAndFormats(t *testing.T) {
	for _, tc := range []struct {
		remaining time.Duration
		want      string
	}{
		{focusDuration, "25:00"},
		{focusDuration - time.Millisecond, "25:00"},
		{focusDuration - time.Second, "24:59"},
		{2*time.Minute + 7*time.Second, "02:07"},
		{time.Millisecond, "00:01"},
		{0, "00:00"},
		{-time.Hour, "00:00"},
		{time.Hour, "25:00"},
	} {
		if got := focusRemainingLabel(tc.remaining); got != tc.want {
			t.Errorf("focusRemainingLabel(%v) = %q, want %q", tc.remaining, got, tc.want)
		}
	}
}

func TestFocusCueHasOneSmoothPulse(t *testing.T) {
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	for _, now := range []time.Time{start.Add(-time.Millisecond), start, start.Add(focusCueTime), start.Add(2 * focusCueTime)} {
		if got := focusCueFrame(now, start); got != 0 {
			t.Errorf("cue not zero outside pulse: %v = %d", now.Sub(start), got)
		}
	}
	if focusCueFrame(start, time.Time{}) != 0 || focusCueFrame(start.Add(focusCueRise), start) != 255 {
		t.Fatal("the cue lacked a zero state or its one peak")
	}
	for offset, previous := time.Millisecond, uint8(0); offset <= focusCueTime; offset += time.Millisecond {
		got := focusCueFrame(start.Add(offset), start)
		if offset <= focusCueRise && got < previous || offset > focusCueRise && got > previous {
			t.Fatalf("cue reverted direction at %v, strength %d to %d", offset, previous, got)
		}
		previous = got
	}
}

func TestLightFocusPodPreservesPremultipliedAlpha(t *testing.T) {
	body := []byte{0, 0, 0, 0, 27, 33, 52, 101, 0, 0, 0, 255, 255, 255, 255, 255}
	zero, half, peak := bytes.Clone(body), bytes.Clone(body), bytes.Clone(body)
	lightFocusPod(zero, 0)
	lightFocusPod(half, 127)
	lightFocusPod(peak, 255)
	if !bytes.Equal(zero, body) || !bytes.Equal(peak[:4], body[:4]) || !bytes.Equal(peak[12:], body[12:]) {
		t.Fatal("cue painted a background, tinted white, or changed a zero-strength frame")
	}
	if bytes.Equal(peak, half) || bytes.Equal(half, body) || peak[10] <= peak[9] || peak[9] <= peak[8] {
		t.Fatal("expected an intensity-dependent warm highlight")
	}
	for i := 0; i < len(body); i += 4 {
		if peak[i+3] != body[i+3] || half[i+3] != body[i+3] {
			t.Fatalf("cue changed silhouette alpha at pixel %d", i/4)
		}
		for c := 0; c < 3; c++ {
			if !(body[i+c] <= half[i+c] && half[i+c] <= peak[i+c] && peak[i+c] <= body[i+3]) {
				t.Fatalf("pixel %d channel %d had invalid highlight: base=%d half=%d peak=%d alpha=%d", i/4, c, body[i+c], half[i+c], peak[i+c], body[i+3])
			}
		}
	}
}
