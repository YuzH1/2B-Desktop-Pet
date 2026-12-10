package main

import (
	"math"
	"time"
)

const (
	candyTime     = 2600 * time.Millisecond
	candyInterval = 16 * time.Millisecond

	// Give the existing Pod visit time to arrive before the candy leaves it.
	candyLeaves  = .78
	candyCatches = 1.36
)

// candyFrame is value-only so the layered-window paint cache can compare
// frames without having to inspect or retain an image buffer.
type candyFrame struct {
	active bool
	tick   uint16
	side   podSide
}

func candyAt(now, start time.Time) candyFrame {
	if !recently(start, now, candyTime) {
		return candyFrame{}
	}
	return candyFrame{active: true, tick: uint16(now.Sub(start) / candyInterval)}
}

func (f candyFrame) seconds() float64 {
	return (time.Duration(f.tick) * candyInterval).Seconds()
}

// Start life offsets from one anchored front sprite, not a crossfade. With
// the same atlas row and column the existing renderer never moves her feet.
func candyPose(p pose, f candyFrame) pose {
	if !f.active {
		return p
	}
	t := f.seconds()
	expect := smooth01((t-.27)/.48) * (1 - smooth01((t-1.09)/.23))
	nod := smooth01((t-1.28)/.42) * (1 - smooth01((t-2.08)/.43))
	lean := 2.7*expect - .7*nod
	if f.side == podLeft {
		lean = -lean
	} else if f.side == podAbove || f.side == podBelow {
		lean = 0
	}
	p.breathQ += lifeOffset(2.4*expect - 5.3*nod)
	p.leanQ += lifeOffset(lean)
	return p
}

type candyMoment struct {
	x, y, rotation, alpha, hug float64
}

func candyPlacement(f candyFrame) candyMoment {
	if !f.active {
		return candyMoment{}
	}
	t := f.seconds()
	if t < candyLeaves {
		return candyMoment{}
	}
	u := clamp((t-candyLeaves)/(candyCatches-candyLeaves), 0, 1)
	e := smooth01(u)
	hold := smooth01((t - candyCatches) / .26)
	stow := smooth01((t - 2.13) / .30)
	// The flight starts just inside the pet's own transparent window on
	// the side Pod was able to occupy, then glides into her mittens.
	sx, sy, spin := 174., 124., 1.
	arc := 12. * math.Sin(math.Pi*u)
	switch f.side {
	case podLeft:
		sx, spin = 18, -1
	case podAbove:
		sx, sy = 123, 18
		arc *= -.45 // Avoid crossing the middle of the blindfold before landing.
	case podBelow:
		sx, sy = 109, 190
		arc *= -.22
	}
	return candyMoment{
		x:        sx + (96-sx)*e,
		y:        sy + (156-sy)*e - arc - 4.6*hold + 5.6*stow,
		rotation: spin * ((.46 - .53*e) + .23*math.Sin(2*math.Pi*u)),
		alpha:    smooth01((t-candyLeaves)/.11) * (1 - stow),
		hug:      smooth01((t-1.19)/.28) * (1 - smooth01((t-2.14)/.30)),
	}
}

// Render the single wrapped sweet and a tiny grip from the front sprite.
// No decoration survives a subsequent frame because the normal sprite
// paint replaces the whole premultiplied DIB before this overlay runs.
func (b *bank) paintCandy(dst []byte, p pose, f candyFrame) {
	m := candyPlacement(f)
	if m.alpha <= 0 && m.hug <= 0 {
		return
	}
	// A restrained little blush replaces sparkles or additional stickers.
	t := f.seconds()
	b.blush(dst, p, .80*smooth01((t-1.22)/.37)*(1-smooth01((t-2.08)/.38)))
	b.candyShape(dst, m.x, m.y, m.rotation, 18, m.alpha, sweetSample)
	if m.hug > 0 {
		// Mittens come out from the black sleeves and close around the
		// bottom wrapper corners. Draw them last for a distinct catch.
		spread := 32 - 18.5*m.hug
		y := m.y + 5.7 + 1.7*(1-m.hug)
		b.candyShape(dst, 96-spread, y, -.25, 9, m.hug, candyMittsSample)
		b.candyShape(dst, 96+spread, y, .25, 9, m.hug, candyMittsSample)
	}
}

// Supersample geometry in atlas space. Averaging covered RGB and applying
// coverage once avoids dark edges and maintains premultiplied BGRA.
func (b *bank) candyShape(dst []byte, cx, cy, angle, radius, opacity float64, shape func(float64, float64) (pigment, bool)) {
	if opacity < .012 {
		return
	}
	scale := float64(b.width) / cellW
	sin, cos := math.Sincos(angle)
	minX, minY := max(0, int(math.Floor((cx-radius)*scale))), max(0, int(math.Floor((cy-radius)*scale)))
	maxX, maxY := min(b.width, int(math.Ceil((cx+radius)*scale))), min(b.height, int(math.Ceil((cy+radius)*scale)))
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			var count, r, g, blue int
			for j := 0; j < 3; j++ {
				for i := 0; i < 3; i++ {
					a := (float64(x)+(float64(i)+.5)/3)/scale - cx
					v := (float64(y)+(float64(j)+.5)/3)/scale - cy
					if c, ok := shape(a*cos+v*sin, -a*sin+v*cos); ok {
						count++
						r, g, blue = r+c.r, g+c.g, blue+c.b
					}
				}
			}
			if count != 0 {
				rgbaOverPixel(dst, (y*b.width+x)*4, pigment{r / count, g / count, blue / count}, opacity*float64(count)/9)
			}
		}
	}
}

func sweetSample(x, y float64) (pigment, bool) {
	a, v := math.Abs(x), math.Abs(y)
	q := (x/10.4)*(x/10.4) + (y/7.15)*(y/7.15)
	if q <= 1 {
		switch {
		case q > .79:
			return pigment{129, 54, 71}, true // Outline stays soft but visible at 96 px.
		case y < -1.6 && (x+1.7)*(x+1.7)/(6.5*6.5)+(y+2.7)*(y+2.7)/(2.2*2.2) < 1:
			return pigment{255, 219, 204}, true
		case y > 3.0:
			return pigment{222, 112, 132}, true
		default:
			return pigment{246, 152, 164}, true
		}
	}
	// Two folded triangular ends, distinct from a heart or generic dot.
	edge := 2.0 + .48*(a-8.2)
	if a < 8.2 || a > 16.5 || v > edge {
		return pigment{}, false
	}
	switch {
	case a > 15.55 || v > edge-.9:
		return pigment{143, 64, 77}, true
	case math.Abs(y-(a-8.2)*.16) < .66:
		return pigment{193, 90, 111}, true
	default:
		return pigment{250, 175, 165}, true
	}
}

func candyMittsSample(x, y float64) (pigment, bool) {
	q := (x/7.7)*(x/7.7) + (y/5.7)*(y/5.7)
	if q > 1 {
		return pigment{}, false
	}
	if y < -.7 && q > .72 {
		return pigment{137, 107, 89}, true // Subtle piping from the dress.
	}
	if y < -1 && q < .47 {
		return pigment{58, 49, 49}, true
	}
	if q > .80 {
		return pigment{24, 20, 23}, true
	}
	return pigment{44, 37, 41}, true
}
