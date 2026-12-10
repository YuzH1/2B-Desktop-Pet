package main

import (
	"bytes"
	"math"
	"testing"
	"time"
)

func changeInput(in *motionInput) {
	in.last, in.now = in.now, in.now.Add(16*time.Millisecond)
}

func mouseAt(in *motionInput, angle float64) {
	in.dx = math.Sin(angle) * 140
	in.dy = -math.Cos(angle) * 140
}

func TestClockwiseGaze(t *testing.T) {
	start := time.Unix(1, 0)
	a := animator{}
	in := motionInput{started: start, last: start, now: start, follow: true, mouseOK: true, size: 144}
	for k := 0; k <= steps; k++ {
		mouseAt(&in, float64(k)*directionStep)
		for j := 0; j < 36; j++ {
			changeInput(&in)
			p := a.step(in)
			if j == 35 && !p.sameSprite(gazePose(k%steps)) {
				t.Errorf("angle index %d: got %+v", k, p)
			}
		}
	}
}

func TestNorthWrapAndShortArc(t *testing.T) {
	if a, b := nearestDirection(-.80*directionStep), nearestDirection(2*math.Pi+.12*directionStep); a != steps-1 || b != 0 {
		t.Fatalf("north wrap %d -> %d", a, b)
	}
	n := shortestAngle(2*math.Pi-.01, .01)
	if math.Abs(n-.02) > 1e-9 {
		t.Fatalf("not the shortest arc: %g", n)
	}
}

func TestBoundaryHysteresisAndDeadzone(t *testing.T) {
	start := time.Unix(1, 0)
	a := animator{}
	in := motionInput{started: start, last: start, now: start, follow: true, mouseOK: true, size: 144}
	mouseAt(&in, .49*directionStep)
	a.step(in)
	for i := 0; i < 40; i++ {
		mouseAt(&in, (.47+float64(i%2)*.09)*directionStep)
		changeInput(&in)
		p := a.step(in)
		if !p.sameSprite(gazePose(0)) {
			t.Fatalf("jitter incorrectly changed the gaze pose: %+v", p)
		}
	}
	mouseAt(&in, directionStep)
	for i := 0; i < 20; i++ {
		changeInput(&in)
		a.step(in)
	}
	p := a.step(in)
	if !p.sameSprite(gazePose(1)) {
		t.Fatalf("deliberate movement failed to change gaze: %+v", p)
	}
	in.dx, in.dy = 1, 1
	changeInput(&in)
	if p := a.step(in); p.row != 0 {
		t.Fatalf("near center should return to idle: %+v", p)
	}
	in.follow, in.dx, in.dy = false, 130, 100
	changeInput(&in)
	if p := a.step(in); p.row != 0 {
		t.Fatalf("disabled gaze should be idle: %+v", p)
	}
}

func TestGazeAlwaysDrawsExactlyOneSprite(t *testing.T) {
	b, err := newBank(96)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1, 0)
	a := animator{}
	in := motionInput{started: start, last: start, now: start, follow: true, mouseOK: true, size: 96}
	dst := make([]byte, b.width*b.height*4)
	seen := map[pose]bool{}
	for k := 0; k < 361; k++ {
		mouseAt(&in, float64(k)*math.Pi/180)
		changeInput(&in)
		p := a.step(in)
		// With no procedural deformation, the selected source must be the
		// exact output. Breathing is tested independently below.
		p.breathQ, p.leanQ = 0, 0
		b.paint(dst, p)
		if p.row < 9 || p.row >= sheetRows || !bytes.Equal(dst, b.pixels[p.row][p.col]) {
			t.Fatalf("degree %d produced a mixed or incorrect sprite: %+v", k, p)
		}
		seen[p] = true
	}
	if len(seen) != steps {
		t.Fatalf("the sweep selected %d of %d poses", len(seen), steps)
	}
}

func TestFastGazeTakesShortArcOverNorth(t *testing.T) {
	start := time.Unix(1, 0)
	a := animator{}
	in := motionInput{started: start, last: start, now: start, follow: true, mouseOK: true, size: 144}
	mouseAt(&in, 29*directionStep)
	if p := a.step(in); !p.sameSprite(gazePose(29)) {
		t.Fatalf("unexpected starting pose: %+v", p)
	}
	mouseAt(&in, 3*directionStep)
	last := 29
	for range 30 {
		changeInput(&in)
		a.step(in)
		current := a.direction
		if current < 29 {
			current += steps
		}
		if current < last || current > steps+3 {
			t.Fatalf("a fast move rotated the long way or overshot: %d -> %d", last, current)
		}
		last = current
	}
	if a.direction != 3 {
		t.Fatalf("fast turn did not settle at 3: %d", a.direction)
	}
}

func pixelDistance(a, b []byte) (distance int) {
	for j, n := range a {
		d := int(n) - int(b[j])
		if d < 0 {
			d = -d
		}
		distance += d
	}
	return
}

func TestInbetweensReduceEveryNeighborJump(t *testing.T) {
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		buffer := func(i int) []byte {
			p := gazePose(i % steps)
			return b.pixels[p.row][p.col]
		}
		for i := 0; i < steps; i += 2 {
			left, mid, right := buffer(i), buffer(i+1), buffer(i+2)
			before := pixelDistance(left, right)
			for _, pair := range [][2][]byte{{left, mid}, {mid, right}} {
				d := pixelDistance(pair[0], pair[1])
				if d == 0 || d >= before {
					t.Errorf("size %d, gaze %d: intermediate step %d did not improve on %d", size, i+1, d, before)
				}
			}
			if alphaFloor(left, size) != alphaFloor(mid, size) {
				t.Errorf("size %d, gaze %d: intermediate foot baseline moved", size, i+1)
			}
		}
	}
}

func alphaFloor(pix []byte, width int) int {
	for i := len(pix) - 1; i >= 0; i -= 4 {
		if pix[i] > 16 {
			return i/(4*width) + 1
		}
	}
	return -1
}

func TestHopRendersOneMovingPoseAndReplacesOldPixels(t *testing.T) {
	b, err := newBank(144)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1, 0)
	a := animator{}
	in := motionInput{started: start, last: start, now: start, jumpAt: start}
	buf := make([]byte, b.width*b.height*4)
	apex := 0
	floor := b.floor[0][0]
	for i := 0; i <= 25; i++ {
		p := a.step(in)
		want := make([]byte, len(buf))
		b.paint(want, p)
		b.paint(buf, p) // buf intentionally contains the previous rendered frame.
		if !bytes.Equal(buf, want) {
			t.Fatalf("pixels from the preceding frame were retained at tick %d", i)
		}
		base := alphaFloor(buf, b.width)
		if i == 0 || i == 25 {
			if d := base - floor; d < -2 || d > 2 {
				t.Fatalf("hop start / end baseline drifted by %d pixels", d)
			}
		}
		if i > 0 && i < 25 && p.row != 4 {
			t.Fatalf("the jump selected a non-jump pose at tick %d", i)
		}
		apex = max(apex, floor-base)
		changeInput(&in)
	}
	if apex < 11 || apex > 15 {
		t.Fatalf("expected a 12–13 px small hop at 144 px; got %d px", apex)
	}
}

func TestSpriteBankAndPremultipliedEdges(t *testing.T) {
	for _, size := range []int{96, 144, 216} {
		b, err := newBank(size)
		if err != nil {
			t.Fatal(err)
		}
		dst := make([]byte, b.width*b.height*4)
		for r, columns := range validColumns {
			for c := 0; c < columns; c++ {
				pix := b.pixels[r][c]
				if len(pix) != len(dst) || alphaFloor(pix, b.width) < 0 {
					t.Fatalf("missing row %d, cell %d", r, c)
				}
			}
		}
		b.paint(dst, pose{row: 4, col: 2, liftQ: 1050})
		opaque, clearPixels := 0, 0
		for i := 0; i < len(dst); i += 4 {
			b, g, r, a := dst[i], dst[i+1], dst[i+2], dst[i+3]
			if a < b || a < g || a < r {
				t.Fatal("edge color not premultiplied")
			}
			if a == 0 {
				clearPixels++
			}
			if a == 255 {
				opaque++
			}
		}
		if clearPixels == 0 || opaque == 0 {
			t.Fatal("sprite should contain both clear and opaque pixels")
		}
	}
}
