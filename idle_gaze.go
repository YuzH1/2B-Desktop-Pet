package main

import (
	"math"
	"time"
)

// idleGaze measures how long the pointer has really been still. Ignore
// tiny sensor jitter, but accumulate small movements against one anchor so
// deliberate slow tracking still returns to the alert posture.
type idleGaze struct {
	stillSince       time.Time
	anchorX, anchorY float64
	rest, lean       float64
}

func smooth01(x float64) float64 {
	x = clamp(x, 0, 1)
	return x * x * (3 - 2*x)
}

func approach(from, to, dt, timeConstant float64) float64 {
	return from + (to-from)*(1-math.Exp(-dt/timeConstant))
}

// Round to 1/16th of an atlas pixel. The desktop can skip unchanged display
// frames without losing subpixel movement on a small or high-DPI display.
func lifeOffset(px float64) int {
	return int(math.Round(px*16)) * 16
}

func (g *idleGaze) step(s motionInput, dt float64, looking bool) (breathQ, leanQ int) {
	if !looking {
		*g = idleGaze{}
		return 0, 0
	}
	jitter := math.Max(2.5, s.size*.018)
	if g.stillSince.IsZero() || s.now.Before(g.stillSince) ||
		math.Hypot(s.dx-g.anchorX, s.dy-g.anchorY) >= jitter {
		g.stillSince, g.anchorX, g.anchorY = s.now, s.dx, s.dy
	}

	still := s.now.Sub(g.stillSince).Seconds()
	settle := smooth01((still - .20) / .95)
	// Adds a gentle resting posture after two seconds, without losing the
	// cursor as the gaze target or changing the selected directional sprite.
	resting := smooth01((still - 1.8) / 1.15)
	g.rest = approach(g.rest, settle, dt, .19)

	gesture := 0.0
	if elapsed := still - 4.7; elapsed > 0 {
		span := math.Mod(elapsed, 10.8)
		if span < 1.75 {
			side := 1.0
			if math.Mod(elapsed/10.8, 2) >= 1 {
				side = -1
			}
			// An occasional quiet head tilt: zero position and zero speed
			// at either end, with a small relax-and-return motion.
			gesture = side * (.5 - .5*math.Cos(2*math.Pi*span/1.75))
		}
	}
	g.lean = approach(g.lean, 1.65*gesture+.48*resting, dt, .15)

	elapsed := math.Max(0, s.now.Sub(s.started).Seconds())
	phase := 2 * math.Pi * elapsed / 3.55
	wave := math.Sin(phase + .19*math.Sin(2*math.Pi*elapsed/10.6))
	// Keep the breathing clock independent of mouse activity. When the
	// user moves again the amplitude eases away, not the pose itself.
	lift := (.29+1.38*g.rest)*wave - .42*g.rest
	return lifeOffset(lift), lifeOffset(g.lean)
}

type lifeRow struct {
	breath, lean int
}

func makeLifeShape(height int) []lifeRow {
	shape := make([]lifeRow, 0, height)
	for y := 0; y < height; y++ {
		at := (float64(y)+.5)*cellH/float64(height) - .5
		breath := int(math.Round(256 * smooth01((170-at)/77)))
		lean := int(math.Round(256 * smooth01((149-at)/89)))
		if breath == 0 && lean == 0 {
			break
		}
		shape = append(shape, lifeRow{breath, lean})
	}
	return shape
}

func roundedDivide(n, d int) int {
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

// Read from ONE source only. Inverse-map rows of that sprite in premultiplied
// BGRA, lifting the upper body and bending gently toward the crown. Each
// row below the chest is already copied byte-for-byte, so the feet stay put.
func (b *bank) paintLife(dst, src []byte, p pose) {
	pitch := b.width * 4
	for y, shape := range b.lifeShape {
		dy := roundedDivide(p.breathQ*b.width*shape.breath, cellW*256)
		dx := -roundedDivide(p.leanQ*b.width*shape.lean, cellW*256)
		if dx == 0 && dy == 0 {
			continue
		}
		yQ := y*256 + dy
		fromY := yQ >> 8
		line := dst[y*pitch : (y+1)*pitch]
		if fromY < -1 || fromY >= b.height {
			clear(line)
			continue
		}

		var row0, row1 []byte
		if fromY >= 0 {
			row0 = src[fromY*pitch : (fromY+1)*pitch]
		}
		if fromY+1 < b.height {
			row1 = src[(fromY+1)*pitch : (fromY+2)*pitch]
		}
		fracX, fracY := dx&255, yQ&255
		intX := dx >> 8
		if dx == 0 && row0 != nil && row1 != nil {
			for i := range line {
				line[i] = byte(((256-fracY)*int(row0[i]) + fracY*int(row1[i]) + 128) >> 8)
			}
			continue
		}
		w00, w01 := (256-fracX)*(256-fracY), fracX*(256-fracY)
		w10, w11 := (256-fracX)*fracY, fracX*fracY
		// The atlas has transparent margins at every supported size. Clamp
		// taps to the valid span and clear the exposed edge, never leave old pixels.
		start, end := max(0, -intX), min(b.width, b.width-intX-1)
		clear(line[:start*4])
		clear(line[end*4:])
		if row0 == nil || row1 == nil {
			// Only reachable within three pixels of a vertical atlas edge,
			// well outside even the tallest sprite at all three display sizes.
			clear(line)
			continue
		}
		for i := start * 4; i < end*4; i += 4 {
			j := i + intX*4
			for c := 0; c < 4; c++ {
				line[i+c] = byte((w00*int(row0[j+c]) + w01*int(row0[j+4+c]) +
					w10*int(row1[j+c]) + w11*int(row1[j+4+c]) + 32768) >> 16)
			}
		}
	}
}
