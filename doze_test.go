package main

import (
	"bytes"
	"testing"
	"time"
)

type dozeScene struct {
	anim animator
	in   motionInput
}

func newDozeScene() *dozeScene {
	return &dozeScene{in: motionInput{
		started: time.Unix(100, 0), now: time.Unix(100, 0), size: 144,
		mouseOK: true, follow: true, nearOnly: true, dx: 400,
	}}
}

func (g *dozeScene) frames(count int) (p pose) {
	for i := 0; i < count; i++ {
		g.in.last = g.in.now
		g.in.now = g.in.now.Add(16 * time.Millisecond)
		p = g.anim.step(g.in)
	}
	return p
}

func TestDozeWaitsAndBreathesOnOneSprite(t *testing.T) {
	g := newDozeScene()
	frames := int(dozeWait / (16 * time.Millisecond))
	last := g.frames(frames)
	if g.anim.doze.depth != 0 {
		t.Fatal("dozed before pointer was away long enough")
	}
	if p := g.frames(1); !p.sameSprite(last) || g.anim.doze.depth <= 0 {
		t.Fatalf("dipping did not begin from the already displayed idle pose: %+v", p)
	}
	nap := g.frames(56)
	if g.anim.doze.depth != 1 || nap.breathQ > lifeOffset(-12) || nap.reaction.kind != noReaction {
		t.Fatalf("expected one quiet, clearly lowered pose: %+v", nap)
	}
	if next := g.frames(65); !next.sameSprite(nap) || next.breathQ == nap.breathQ || next.reaction.kind != noReaction {
		t.Fatalf("sleep should only change the breathing, not the sprite or reaction: %+v", next)
	}

	// Staying in the buffer zone doesn't wake the pet. Moving near it
	// does, even while the cursor then stays perfectly still.
	g.in.dx = g.in.size * 1.3
	g.frames(40)
	if g.anim.doze.depth != 1 {
		t.Fatal("edge jitter woke the pet")
	}
	g.in.dx = g.in.size
	if call := g.frames(1); !call.sameSprite(nap) || g.anim.doze.depth >= 1 || g.anim.doze.depth <= 0 {
		t.Fatalf("the first wake frame should begin raising the same head: %+v", call)
	}
	if got := g.frames(16); got.row < 9 || g.anim.doze.depth != 0 {
		t.Fatalf("near cursor should resume normal gaze within 272 ms: %+v", got)
	}
	g.frames(2 * frames)
	if g.anim.doze.depth != 0 {
		t.Fatal("stationary nearby cursor should not put the pet to sleep")
	}
}

func TestDozeRequiresContinuousKnownDistance(t *testing.T) {
	for name, interrupt := range map[string]func(*motionInput){
		"mid-band":     func(s *motionInput) { s.dx = s.size * 1.4 },
		"comes nearby": func(s *motionInput) { s.dx = 90 },
		"lost cursor":  func(s *motionInput) { s.mouseOK = false },
	} {
		t.Run(name, func(t *testing.T) {
			g := newDozeScene()
			g.frames(630)
			interrupt(&g.in)
			g.frames(2)
			g.in.dx, g.in.mouseOK = 400, true
			g.frames(630)
			if g.anim.doze.depth != 0 {
				t.Fatal("an interrupted absence incorrectly counted toward the next nap")
			}
		})
	}
	g := newDozeScene()
	g.frames(40)
	g.in.last = g.in.now
	g.in.now = g.in.now.Add(time.Minute)
	g.anim.step(g.in)
	if g.anim.doze.depth != 0 {
		t.Fatal("a desktop suspension cannot establish continuous absence")
	}
}

func TestDozeHonorsFollowModesAndInteractions(t *testing.T) {
	g := newDozeScene()
	g.in.nearOnly = false // Always Follow
	p := g.frames(825)
	if p.row < 9 || g.anim.doze.depth != 0 {
		t.Fatal("Always Follow stopped tracking")
	}
	g.in.follow = false // No Follow still detects proximity for sleep/wake.
	g.frames(825)
	if g.anim.doze.depth != 1 {
		t.Fatal("No Follow should still doze")
	}
	g.in.dx = 140
	if p := g.frames(18); p.row != 0 || g.anim.looking || g.anim.doze.depth != 0 {
		t.Fatalf("No Follow should wake without turning to the cursor: %+v", p)
	}
	for _, interaction := range []string{"tap", "hop", "drag", "wave", "Pod"} {
		t.Run(interaction, func(t *testing.T) {
			g := newDozeScene()
			g.frames(825)
			at := g.in.now
			switch interaction {
			case "tap":
				g.in.tapAt = at
			case "hop":
				g.in.jumpAt = at
			case "drag":
				g.in.holding, g.in.runRow, g.in.runAt = true, 1, at
			case "wave":
				g.anim.greet.wave = at
			case "Pod":
				g.in.podAt = at
			}
			p := g.frames(12)
			if interaction == "Pod" {
				if g.anim.doze.depth != 1 || p.pod == 0 {
					t.Fatalf("independent Pod animation was interrupted: %+v", p)
				}
				return
			}
			if g.anim.doze.depth != 0 || (interaction == "tap" && p.reaction.kind != tapHeart) ||
				(interaction == "hop" && p.row != 4) || (interaction == "drag" && p.row != 1) ||
				(interaction == "wave" && p.row != 3) {
				t.Fatalf("%s was not immediately prioritized over sleep: %+v", interaction, p)
			}
		})
	}
}

func TestDozePaintKeepsFeetAndOverwritesOldPixels(t *testing.T) {
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		g := newDozeScene()
		p := g.frames(825)
		src := b.pixels[p.row][p.col]
		buf := bytes.Repeat([]byte{0xAA}, len(src))
		b.paint(buf, p)
		cut := len(b.lifeShape) * b.width * 4
		if bytes.Equal(buf[:cut], src[:cut]) || !bytes.Equal(buf[cut:], src[cut:]) {
			t.Fatalf("size %d: expected subtle head motion and fully stationary feet", size)
		}
		other := bytes.Repeat([]byte{0x37}, len(src))
		b.paint(other, p)
		if !bytes.Equal(buf, other) {
			t.Fatalf("size %d: new frame depends on the old surface", size)
		}
		for i := 0; i < len(buf); i += 4 {
			if buf[i] > buf[i+3] || buf[i+1] > buf[i+3] || buf[i+2] > buf[i+3] {
				t.Fatalf("size %d: invalid premultiplied alpha at pixel %d", size, i/4)
			}
		}
	}
}
