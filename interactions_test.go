package main

import (
	"bytes"
	"testing"
	"time"
)

func TestNearbyFollowLetsGoWithoutFlicker(t *testing.T) {
	start := time.Unix(400, 0)
	a := animator{}
	s := motionInput{mouseOK: true, follow: true, nearOnly: true, size: 144, started: start, now: start, last: start}
	s.dx = 400
	if p := a.step(s); p.row != 0 {
		t.Fatalf("far pointer controlled the pet on launch: %+v", p)
	}
	s.dx = 150
	changeInput(&s)
	if p := a.step(s); !p.sameSprite(gazePose(8)) {
		t.Fatalf("a nearby pointer did not attract gaze: %+v", p)
	}
	for i := 0; i < 24; i++ {
		s.dx = 201 + float64(i%2)*4 // straddle exit radius briefly
		changeInput(&s)
		if p := a.step(s); p.row < 9 {
			t.Fatalf("boundary noise incorrectly stopped gaze: %+v", p)
		}
	}
	s.dx = 410
	for range 13 {
		changeInput(&s)
		a.step(s)
	}
	if p := a.step(s); p.row != 0 {
		t.Fatalf("pet kept staring after pointer went away: %+v", p)
	}
	s.dx = 182 // between the exclusive enter and exit radii
	changeInput(&s)
	if p := a.step(s); p.row != 0 {
		t.Fatalf("pet reacquired outside the inner radius: %+v", p)
	}
	s.nearOnly = false
	changeInput(&s)
	if p := a.step(s); !p.sameSprite(gazePose(8)) {
		t.Fatalf("explicit full following did not work: %+v", p)
	}
	s.follow = false
	changeInput(&s)
	if p := a.step(s); p.row != 0 {
		t.Fatalf("off mode still followed: %+v", p)
	}
}

func TestHoverWavesOnceAndWorksWithoutTracking(t *testing.T) {
	start := time.Unix(400, 0)
	a := animator{}
	s := motionInput{
		mouseOK: true, follow: false, onHead: true, size: 144,
		dx: -12, dy: -34, started: start, now: start, last: start,
	}
	countStarts := func(n int) int {
		count := 0
		wasWave := false
		for range n {
			changeInput(&s)
			waving := a.step(s).row == 3
			if waving && !wasWave {
				count++
			}
			wasWave = waving
		}
		return count
	}
	if got := countStarts(365); got != 1 {
		t.Fatalf("long dwell waved %d times, want 1", got)
	}
	s.onHead = false
	if countStarts(22) != 0 {
		t.Fatal("leaving the pet should not start another wave")
	}
	s.onHead = true
	if countStarts(130) != 1 {
		t.Fatal("hovering again did not rearm the wave")
	}
}

func TestHoverDoesNotInterruptOtherInteractions(t *testing.T) {
	start := time.Unix(400, 0)
	a := animator{}
	s := motionInput{mouseOK: true, onHead: true, size: 144, holding: true, started: start, now: start, last: start}
	for range 70 {
		changeInput(&s)
		if p := a.step(s); p.row == 3 {
			t.Fatal("hover interrupted a held button")
		}
	}
	s.holding = false
	s.tapAt = s.now
	for range 135 {
		changeInput(&s)
		if p := a.step(s); p.row == 3 {
			t.Fatal("pet waved again without a fresh approach")
		}
	}
}

func TestTapIsNotDragOrDoubleClickRelease(t *testing.T) {
	p := leftPress{}
	p.begin(100, -100)
	if p.move(101, -98, 4) || !p.release(103, -101, 4, true) {
		t.Fatal("small hand jitter should still count as a tap")
	}
	p.begin(100, -100)
	if !p.move(95, -100, 4) || p.release(100, -100, 4, true) {
		t.Fatal("returning to the start after a drag must not tap")
	}
	p.begin(100, -100)
	if p.release(108, -100, 4, true) {
		t.Fatal("mouse can leave the drag threshold without a delivered move")
	}
	p.begin(100, -100)
	if p.release(100, -100, 4, false) || p.release(100, -100, 4, true) {
		t.Fatal("cancelled capture or trailing double-click release should not tap")
	}
}

func TestReactionsAreShortAndLandAfterHop(t *testing.T) {
	start := time.Unix(400, 0)
	tap := start.Add(time.Second)
	hop := tap.Add(90 * time.Millisecond)
	if p := reactionAt(start, time.Time{}, time.Time{}); p.kind != noReaction {
		t.Fatal("idle launched a reaction")
	}
	if p := reactionAt(tap.Add(240*time.Millisecond), tap, time.Time{}); p.kind != tapHeart {
		t.Fatal("a tap did not produce a heart")
	}
	if p := reactionAt(hop.Add(jumpTime-time.Millisecond), tap, hop); p.kind != noReaction {
		t.Fatal("a double-click left a tap effect active in the air")
	}
	if p := reactionAt(hop.Add(jumpTime+90*time.Millisecond), tap, hop); p.kind != hopSpark {
		t.Fatal("a jump did not produce landing sparkles")
	}
	if p := reactionAt(hop.Add(2*time.Second), tap, hop); p.kind != noReaction {
		t.Fatal("an old reaction survived after landing")
	}
}

func TestReactionChangesOnlyCheeksAndAHandfulOfPixels(t *testing.T) {
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		p := pose{row: 0, col: 0}
		for _, kind := range []reactionKind{tapHeart, hopSpark} {
			dst := make([]byte, b.width*b.height*4)
			base := b.pixels[p.row][p.col]
			p.reaction = reactionFrame{kind, 17}
			b.paint(dst, p)
			var active, heartCount, blushCount int
			for i := 0; i < len(dst); i += 4 {
				if !bytes.Equal(dst[i:i+4], base[i:i+4]) {
					active++
					if base[i+3] == 0 {
						heartCount++
					} else if dst[i+3] == base[i+3] {
						blushCount++
					}
				}
				if max(dst[i], dst[i+1], dst[i+2]) > dst[i+3] {
					t.Fatalf("size %d: reaction produced non-premultiplied pixels", size)
				}
			}
			if active > b.width*b.height/16 || heartCount < 6 || (kind == tapHeart && blushCount < 3) {
				t.Fatalf("size %d, reaction %d invalid footprint: total=%d outside=%d existing=%d", size, kind, active, heartCount, blushCount)
			}
			p.reaction = reactionFrame{}
			b.paint(dst, p)
			if !bytes.Equal(dst, base) {
				t.Fatalf("size %d: stale mark survived the next ordinary frame", size)
			}
		}
	}
}
