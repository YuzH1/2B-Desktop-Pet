package main

import (
	"math"
	"time"
)

const (
	heartTime = 1040 * time.Millisecond
	sparkTime = 505 * time.Millisecond
)

type reactionKind uint8

const (
	noReaction reactionKind = iota
	tapHeart
	hopSpark
	patGlimmer
)

type reactionFrame struct {
	kind reactionKind
	tick uint8
}

func reactionAt(now, tap, jump time.Time) reactionFrame {
	if recently(jump, now, jumpTime) {
		return reactionFrame{}
	}
	if tap.After(jump) && recently(tap, now, heartTime) {
		return reactionFrame{tapHeart, uint8(64 * (now.Sub(tap)) / heartTime)}
	}
	if now.After(jump) && !jump.IsZero() && recently(jump.Add(jumpTime), now, sparkTime) {
		return reactionFrame{hopSpark, uint8(64 * (now.Sub(jump) - jumpTime) / sparkTime)}
	}
	return reactionFrame{}
}

type pigment struct{ r, g, b int }

func rgbaOverPixel(dst []byte, k int, color pigment, amount float64) {
	q := int(math.Round(255 * clamp(amount, 0, 1)))
	keep := 255 - q
	dst[k] = byte((q*color.b + keep*int(dst[k]) + 127) / 255)
	dst[k+1] = byte((q*color.g + keep*int(dst[k+1]) + 127) / 255)
	dst[k+2] = byte((q*color.r + keep*int(dst[k+2]) + 127) / 255)
	dst[k+3] = byte(q + (keep*int(dst[k+3])+127)/255)
}

type artPoint struct{ x, y float64 }

var mouthAnchors = [...]artPoint{
	{97, 85}, {118, 92}, {137, 101}, {143, 109},
	{147, 117}, {142, 127}, {136, 135}, {128, 145},
	{96, 148}, {87, 145}, {64, 138}, {54, 131},
	{42, 123}, {45, 113}, {53, 100}, {66, 92},
}
var idleMouthY = [...]float64{121, 111, 111, 121, 129, 121}

func mouthFor(p pose) (artPoint, bool) {
	if p.row == 0 {
		return artPoint{97, idleMouthY[p.col]}, true
	}
	if p.row < 9 || p.row >= 13 {
		return artPoint{}, false
	}
	if p.row < 11 {
		return mouthAnchors[(p.row-9)*8+p.col], true
	}
	i := (p.row-11)*8 + p.col
	a, b := mouthAnchors[i], mouthAnchors[(i+1)%len(mouthAnchors)]
	return artPoint{(a.x + b.x) / 2, (a.y + b.y) / 2}, true
}

func (b *bank) blush(dst []byte, p pose, opacity float64) {
	mouth, ok := mouthFor(p)
	if !ok {
		return
	}
	scale := float64(b.width) / cellW
	y := int(mouth.y * scale)
	if y < len(b.lifeShape) {
		shape := b.lifeShape[y]
		mouth.y -= float64(p.breathQ*shape.breath) / 65536
		mouth.x += float64(p.leanQ*shape.lean) / 65536
	}
	for _, side := range []float64{-1, 1} {
		cx, cy := (mouth.x+side*12.5)*scale, (mouth.y+.8)*scale
		rx, ry := 7.1*scale, 3.2*scale
		for y := max(0, int(cy-2*ry)); y < min(b.height, int(cy+2*ry)+1); y++ {
			for x := max(0, int(cx-2*rx)); x < min(b.width, int(cx+2*rx)+1); x++ {
				dx, dy := (float64(x)+.5-cx)/rx, (float64(y)+.5-cy)/ry
				q := dx*dx + dy*dy
				if q >= 1 {
					continue
				}
				k := (y*b.width + x) * 4
				if dst[k+3] < 249 || dst[k+2] < 147 || dst[k+1] < 99 || dst[k+2]-min(dst[k+2], dst[k]) < 8 {
					continue // preserve the eye mask, mouth and transparent edge
				}
				w := (1 - q) * (1 - q) * opacity
				for j, c := range [...]int{137, 113, 239} {
					// Tint the existing face in place; preserve its alpha.
					goal := float64(c) * float64(dst[k+3]) / 255
					dst[k+j] = byte(math.Round(float64(dst[k+j])*(1-w) + goal*w))
				}
			}
		}
	}
}

type glyph uint8

const (
	heartGlyph glyph = iota
	starGlyph
)

func shapeContains(g glyph, x, y float64) bool {
	if g == heartGlyph {
		// Analytic heart, oriented upright in screen coordinates.
		q := x*x + y*y - 1
		return q*q*q+x*x*y*y*y <= 0
	}
	// Concave four-point diamond, just a sparkle, not an emoji font.
	x, y = math.Abs(x), math.Abs(y)
	return x+y+3.2*min(x, y) <= 1
}

func (b *bank) glyph(dst []byte, g glyph, cx, cy, radius, opacity float64, fill, rim pigment) {
	if opacity < .015 || radius < .50 {
		return
	}
	scale := float64(b.width) / cellW
	cx, cy, radius = cx*scale, cy*scale, radius*scale
	outer := 1.4 * radius
	left, top := max(0, int(math.Floor(cx-outer))), max(0, int(math.Floor(cy-outer)))
	right, bottom := min(b.width, int(math.Ceil(cx+outer))), min(b.height, int(math.Ceil(cy+outer)))
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			var coverage, inside int
			for yy := 0; yy < 3; yy++ {
				for xx := 0; xx < 3; xx++ {
					sx := (float64(x) + (float64(xx)+.5)/3 - cx) / radius
					sy := (float64(y) + (float64(yy)+.5)/3 - cy) / radius
					if shapeContains(g, sx, sy) {
						coverage++
						if shapeContains(g, sx/.83, sy/.83) {
							inside++
						}
					}
				}
			}
			if coverage > 0 {
				t := float64(inside) / float64(coverage)
				c := pigment{
					int(math.Round(float64(rim.r)*(1-t) + float64(fill.r)*t)),
					int(math.Round(float64(rim.g)*(1-t) + float64(fill.g)*t)),
					int(math.Round(float64(rim.b)*(1-t) + float64(fill.b)*t)),
				}
				rgbaOverPixel(dst, (y*b.width+x)*4, c, opacity*float64(coverage)/9)
			}
		}
	}
}

func (b *bank) decorate(dst []byte, p pose) {
	u := float64(p.reaction.tick) / 64
	switch p.reaction.kind {
	case tapHeart:
		blush := .67 * smooth01(u/.12) * (1 - smooth01((u-.48)/.52))
		b.blush(dst, p, blush)
		rise := 1 - math.Pow(1-u, 1.6)
		bob := math.Sin(5*math.Pi*u) * math.Exp(-5*u)
		alpha := .95 * smooth01(u/.12) * (1 - smooth01((u-.56)/.44))
		b.glyph(dst, heartGlyph, 164+9*rise, 47-26*rise, 8.4*(.70+.30*smooth01(u/.22)+.14*bob), alpha,
			pigment{245, 123, 166}, pigment{177, 76, 115})
	case patGlimmer:
		glow := smooth01(u/.28) * (1 - smooth01((u-.53)/.47))
		b.blush(dst, p, .58*glow)
		b.glyph(dst, starGlyph, 166+6*u, 35-10*u, 8.4, .88*glow,
			pigment{241, 200, 248}, pigment{149, 100, 163})
		b.glyph(dst, starGlyph, 179+2*u, 54-8*u, 5.8, .69*glow,
			pigment{251, 222, 249}, pigment{149, 100, 163})
	case hopSpark:
		for _, s := range []struct{ x, y, size, delay, dx float64 }{
			{41, 179, 9.1, 0, -11}, {150, 183, 8.4, .07, 12}, {166, 167, 5.9, .19, 6},
		} {
			v := clamp((u-s.delay)/(1-s.delay), 0, 1)
			alpha := .88 * smooth01(v/.15) * (1 - smooth01((v-.36)/.64))
			b.glyph(dst, starGlyph, s.x+s.dx*v, s.y-12*v, s.size*(.65+.35*smooth01(v/.32)), alpha,
				pigment{255, 234, 175}, pigment{181, 122, 63})
		}
	}
}
