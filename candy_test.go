package main

import (
	"bytes"
	"math"
	"testing"
	"time"
)

func TestCandyTimelineAndSide(t *testing.T) {
	start := time.Unix(1, 0)
	for _, at := range []time.Time{start.Add(-time.Millisecond), start.Add(candyTime), start.Add(candyTime + time.Second)} {
		if f := candyAt(at, start); f != (candyFrame{}) {
			t.Errorf("delivery was still active at %s: %+v", at.Sub(start), f)
		}
	}
	if f := candyAt(start, time.Time{}); f.active {
		t.Fatal("candy triggered without a deliberate start")
	}
	f := candyAt(start.Add(600*time.Millisecond), start)
	if m := candyPlacement(f); !f.active || m.alpha != 0 || m.hug != 0 {
		t.Fatalf("sweet should wait for Pod: %+v", m)
	}
	f = candyAt(start.Add(1040*time.Millisecond), start)
	f.side = podRight
	r := candyPlacement(f)
	f.side = podLeft
	l := candyPlacement(f)
	if r.x <= 96 || l.x >= 96 || math.Abs(r.x+l.x-192) > .0005 || l.y != r.y || l.rotation != -r.rotation {
		t.Fatalf("left and right deliveries did not start on their own sides: %+v / %+v", l, r)
	}
	f.side = podAbove
	a := candyPlacement(f)
	f.side = podBelow
	b := candyPlacement(f)
	if a.y >= r.y || b.y <= r.y {
		t.Fatalf("fallback Pod positions did not travel from their own sides: above=%+v below=%+v", a, b)
	}
	f = candyAt(start.Add(1664*time.Millisecond), start)
	if m := candyPlacement(f); m.alpha < .96 || m.hug < .99 || m.x != 96 || m.y < 148 || m.y > 156 {
		t.Fatalf("missing settled catch: %+v", m)
	}
	if p := candyPose(pose{}, f); p.row != 0 || p.col != 0 || p.liftQ != 0 || p.breathQ >= 0 {
		t.Fatalf("the front grounded pose should make a small nod: %+v", p)
	}
	f = candyAt(start.Add(candyTime-candyInterval), start)
	if m := candyPlacement(f); !f.active || m.alpha != 0 || m.hug != 0 {
		t.Fatalf("before delivery finishes, the prop should already fade: %+v", m)
	}
}

func TestCandyRepaintsWithoutTailsOrMovingFeet(t *testing.T) {
	start := time.Unix(1, 0)
	for _, width := range []int{96, 144, 216} {
		b, err := newBank(width)
		if err != nil {
			t.Fatal(err)
		}
		original := b.pixels[0][0]
		dst := make([]byte, b.width*b.height*4)
		fresh := make([]byte, len(dst))
		base := make([]byte, len(dst))
		baseline := alphaFloor(original, width)
		for _, side := range []podSide{podLeft, podRight, podAbove, podBelow} {
			for _, dt := range []time.Duration{0, 864, 960, 1104, 1264, 1472, 1680, 1968, 2224, 2384, 2576, 2608} {
				f := candyAt(start.Add(dt*time.Millisecond), start)
				f.side = side
				p := candyPose(pose{}, f)
				b.paintSprite(base, p)
				if got := alphaFloor(base, width); got != baseline {
					t.Fatalf("sweet animation moved the underlying feet at width %d, side %d, t=%d: %d vs %d", width, side, dt, got, baseline)
				}
				b.paintSprite(dst, p) // dst still contains the last candy frame.
				b.paintCandy(dst, p, f)
				clear(fresh)
				b.paintSprite(fresh, p)
				b.paintCandy(fresh, p, f)
				if !bytes.Equal(dst, fresh) {
					t.Fatalf("stale pixels changed the next frame at width %d, side %d, t=%d", width, side, dt)
				}
				for i := 0; i < len(dst); i += 4 {
					if dst[i] > dst[i+3] || dst[i+1] > dst[i+3] || dst[i+2] > dst[i+3] {
						t.Fatalf("premultiplied alpha was lost at width %d, pixel %d: %v", width, i/4, dst[i:i+4])
					}
				}
				if dt == 1680 && bytes.Equal(dst, base) {
					t.Fatalf("no visible candy with width %d in the hold phase", width)
				}
			}
			if !bytes.Equal(dst, original) {
				t.Fatalf("the completed delivery didn't restore exactly the unadorned sprite at width %d, side %d", width, side)
			}
		}
	}
}
