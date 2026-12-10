package main

import (
	"bytes"
	"testing"
	"time"
)

func absInt(i int) int {
	return max(i, -i)
}

func TestStationaryCursorKeepsBreathingAndRelaxes(t *testing.T) {
	start := time.Unix(300, 0)
	a := animator{}
	in := motionInput{
		mouseOK: true, follow: true, dx: 140, size: 144,
		started: start, now: start, last: start,
	}
	first := a.step(in)
	minBreath, maxBreath, maxLean := 0, 0, 0
	last := first
	for i := 1; i <= 625; i++ {
		changeInput(&in)
		in.dx = 140 + .45*float64(i%3-1)
		in.dy = .60 * float64(i%5-2) // sensor noise, not fresh movement
		p := a.step(in)
		if !p.sameSprite(gazePose(8)) {
			t.Fatalf("gaze changed despite a stationary pointer at tick %d: %+v", i, p)
		}
		if absInt(p.breathQ-last.breathQ) > 44 || absInt(p.leanQ-last.leanQ) > 44 {
			t.Fatalf("idle movement snapped at tick %d: %+v to %+v", i, last, p)
		}
		if i > 120 {
			minBreath, maxBreath = min(minBreath, p.breathQ), max(maxBreath, p.breathQ)
			maxLean = max(maxLean, p.leanQ)
		}
		last = p
	}
	if maxBreath-minBreath < 740 || maxLean < 450 || last.leanQ >= maxLean-150 {
		t.Fatalf("expected sustained breathing and a head tilt with a return: range %d, peak %d, end %d", maxBreath-minBreath, maxLean, last.leanQ)
	}
}

func TestMovingCursorPromptlyResumesFollowing(t *testing.T) {
	start := time.Unix(301, 0)
	a := animator{}
	in := motionInput{
		mouseOK: true, follow: true, dx: 140, size: 144,
		started: start, now: start, last: start,
	}
	for range 347 {
		changeInput(&in)
		a.step(in)
	}
	if a.life.lean < 1.0 {
		t.Fatal("test did not begin during a tilt")
	}
	in.dx, in.dy = 0, -140
	for range 12 {
		changeInput(&in)
		a.step(in)
	}
	if a.direction != 0 || a.life.lean > .7 || a.life.rest > .5 {
		t.Fatalf("tracking did not promptly resume: direction %d, lean %.2f, rest %.2f", a.direction, a.life.lean, a.life.rest)
	}
	in.follow = false
	changeInput(&in)
	if p := a.step(in); p.row != 0 || p.breathQ != 0 || p.leanQ != 0 || !a.life.stillSince.IsZero() {
		t.Fatalf("disabled tracking did not restore ordinary idle: %+v", p)
	}
}

func TestSlowPointerCreepIsNotStationary(t *testing.T) {
	start := time.Unix(301, 0)
	a := animator{}
	in := motionInput{
		mouseOK: true, follow: true, dx: 100, size: 144,
		started: start, now: start, last: start,
	}
	for range 130 {
		changeInput(&in)
		in.dx += .17
		a.step(in)
	}
	if a.life.rest > .12 || in.now.Sub(a.life.stillSince) > 300*time.Millisecond {
		t.Fatalf("slow motion was mistaken for stopped cursor: %+v", a.life)
	}
}

func TestIdleWarpUsesOneSpriteAndKeepsFeetPlanted(t *testing.T) {
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		feet := len(b.lifeShape) * b.width * 4
		dst := make([]byte, b.width*b.height*4)
		single := make([]byte, len(dst))
		for i := 0; i < steps; i++ {
			p := gazePose(i)
			base := b.pixels[p.row][p.col]
			p.breathQ, p.leanQ = -2*256, 2*256
			// Only this source exists in the isolated bank. Keep the main
			// buffer dirty with the preceding pose to detect stale pixels.
			bare := bank{width: b.width, height: b.height, lifeShape: b.lifeShape}
			bare.pixels[p.row][p.col] = base
			bare.paint(single, p)
			b.paint(dst, p)
			if !bytes.Equal(dst, single) || bytes.Equal(dst[:feet], base[:feet]) {
				t.Fatalf("size %d, direction %d did not deform exactly one pose", size, i)
			}
			if !bytes.Equal(dst[feet:], base[feet:]) {
				t.Fatalf("size %d, direction %d moved the feet or retained old pixels", size, i)
			}
			for j := 0; j < len(dst); j += 4 {
				if max(dst[j], dst[j+1], dst[j+2]) > dst[j+3] {
					t.Fatalf("size %d, direction %d produced non-premultiplied pixels", size, i)
				}
			}
		}
	}
}

func BenchmarkIdleWarp216(b *testing.B) {
	bank, err := newBank(216)
	if err != nil {
		b.Fatal(err)
	}
	p := gazePose(11)
	p.breathQ, p.leanQ = 281, 333
	dst := make([]byte, bank.width*bank.height*4)
	b.ResetTimer()
	for range b.N {
		bank.paint(dst, p)
	}
}
