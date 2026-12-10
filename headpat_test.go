package main

import (
	"bytes"
	"testing"
	"time"
)

func beginStrokeInput() motionInput {
	now := time.Unix(650, 0)
	return motionInput{
		mouseOK: true, follow: true, nearOnly: true, onHead: true, size: 144,
		started: now, now: now, last: now, dy: -42,
	}
}

func stroke(a *animator, s *motionInput, x float64, ticks int) pose {
	s.dx = x
	p := pose{}
	for range ticks {
		changeInput(s)
		p = a.step(*s)
	}
	return p
}

func TestHeadPatRequiresARealRoundTrip(t *testing.T) {
	a := animator{}
	in := beginStrokeInput()
	stroke(&a, &in, -24, 6)
	stroke(&a, &in, 0, 10)
	if p := stroke(&a, &in, 24, 8); p.reaction.kind == patGlimmer {
		t.Fatal("a single pass across the head triggered a pat")
	}
	for range 12 {
		stroke(&a, &in, 22, 1)
		stroke(&a, &in, 25, 1)
	}
	if !a.pat.started.IsZero() {
		t.Fatal("pointer jitter triggered a pat")
	}
	p := stroke(&a, &in, -24, 15)
	if p.reaction.kind != patGlimmer || p.breathQ >= -200 {
		t.Fatalf("round trip did not visibly dip the head: %+v", p)
	}
	take := a.pat.started
	for range 4 {
		stroke(&a, &in, 23, 10)
		stroke(&a, &in, -24, 10)
	}
	if !a.pat.started.Equal(take) {
		t.Fatal("continuously rubbing should not spam the same reaction")
	}
	in.onHead = false
	stroke(&a, &in, 80, 22)
	in.onHead = true
	stroke(&a, &in, 24, 8)
	stroke(&a, &in, -24, 8)
	if p := stroke(&a, &in, 24, 12); p.reaction.kind != patGlimmer {
		t.Fatal("leaving and coming back should rearm patting")
	}
}

func TestSteadyHoverAndClickStillWin(t *testing.T) {
	a := animator{}
	in := beginStrokeInput()
	stroke(&a, &in, 22, 59)
	if p := stroke(&a, &in, 22, 12); p.row != 3 || p.reaction.kind == patGlimmer {
		t.Fatalf("still hover should remain the wave gesture: %+v", p)
	}
	stroke(&a, &in, -24, 9)
	stroke(&a, &in, 24, 9)
	if p := stroke(&a, &in, -24, 15); p.reaction.kind != patGlimmer {
		t.Fatal("fresh hair stroke wasn't recognized after wave")
	}
	in.tapAt = in.now
	if p := stroke(&a, &in, -24, 10); p.reaction.kind != tapHeart {
		t.Fatalf("explicit click should take priority over nod: %+v", p)
	}
}

func TestPodUsesSeparatePixelsAndClearsCompletely(t *testing.T) {
	start := time.Unix(650, 0)
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		p := gazePose(0)
		base := b.pixels[p.row][p.col]
		dst := make([]byte, b.width*b.height*4)
		var first []byte
		for _, since := range []time.Duration{900 * time.Millisecond, 2400 * time.Millisecond, 3850 * time.Millisecond} {
			p.pod = podFrame(start.Add(since), start)
			b.paint(dst, p)
			if !bytes.Equal(dst, base) {
				t.Fatalf("size %d: summon changed the 2B-only layer", size)
			}
			img := b.pod[podPhase(p.pod)]
			podPixels := make([]byte, img.width*img.height*4)
			paintPodWindow(podPixels, img, .17, .63, 211)
			visible := 0
			for i := 0; i < len(podPixels); i += 4 {
				if podPixels[i+3] > 0 {
					visible++
				}
				if max(podPixels[i], podPixels[i+1], podPixels[i+2]) > podPixels[i+3] {
					t.Fatal("Pod produced invalid premultiplied alpha")
				}
			}
			if visible < 40 {
				t.Fatalf("size %d: Pod did not draw a visible silhouette", size)
			}
			if first == nil {
				first = bytes.Clone(podPixels)
			} else if bytes.Equal(podPixels, first) {
				t.Fatal("Pod did not move to the next part of its animation")
			}
			paintPodWindow(podPixels, img, 0, 0, 0)
			if !bytes.Equal(podPixels, make([]byte, len(podPixels))) {
				t.Fatal("Pod retained visible pixels after fading out")
			}
		}
		if p.pod = podFrame(start.Add(podTime), start); p.pod != 0 {
			t.Fatal("Pod remained scheduled after its visit")
		}
	}
}

func TestPodUsesAReadableTransparentBitmap(t *testing.T) {
	frames, err := newPodBank(144)
	if err != nil {
		t.Fatal(err)
	}
	p := frames[0]
	if p.height < 59 || p.height > 63 || p.width < 36 || p.width > 44 {
		t.Fatalf("unexpected default Pod dimensions: %dx%d", p.width, p.height)
	}
	if p.bgra[3] != 0 || p.bgra[len(p.bgra)-1] != 0 {
		t.Fatal("sprite should have clean transparent edges")
	}
	transparent, opaque := 0, 0
	for c := 3; c < len(p.bgra); c += 4 {
		switch {
		case p.bgra[c] == 0:
			transparent++
		case p.bgra[c] >= 250:
			opaque++
		}
	}
	if transparent < 40 || opaque < 80 {
		t.Fatalf("pod should have a solid subject and empty surroundings: %d/%d", transparent, opaque)
	}
}

func TestPodClawsAnimateWithNoMouseInput(t *testing.T) {
	start := time.Unix(700, 0)
	a := animator{}
	in := motionInput{size: 144, started: start, now: start, last: start, podAt: start}
	b, err := newBank(144)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for range 100 {
		changeInput(&in)
		p := a.step(in)
		if p.pod == 0 {
			t.Fatal("a summoned Pod stopped while the mouse was still")
		}
		seen[podPhase(p.pod)] = true
	}
	if len(seen) != podPhases {
		t.Fatalf("expected all %d phases, reached %d", podPhases, len(seen))
	}
	first, stretch := b.pod[8], b.pod[24]
	cut := 2 * first.height / 3 * first.width * 4
	if !bytes.Equal(first.bgra[:cut-2*first.width*4], stretch.bgra[:cut-2*first.width*4]) {
		t.Fatal("Pod housing changed shape instead of just the lower joints")
	}
	if bytes.Equal(first.bgra[cut:], stretch.bgra[cut:]) {
		t.Fatal("the mechanical arms did not move between phases")
	}
}
