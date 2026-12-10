package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"sync"
)

// ImageGen dance cuts, aligned to a common floor by tools/prepare_dance.py.
//
//go:embed assets/2b-dance.png
var musicCuts []byte

const (
	danceNone uint8 = iota
	danceReady
	danceLeft
	danceRight
	danceGather
	danceAir
	danceLand
	danceCount = int(danceLand)
)

type notePaint struct {
	tick          uint8
	right, accent bool
}

type musicPaint struct {
	figure               uint8
	dx, dy, turn, squash int16
	notes                [3]notePaint
}

var oneDanceAtlas = sync.OnceValues(func() (*image.RGBA, error) {
	src, err := png.Decode(bytes.NewReader(musicCuts))
	if err != nil {
		return nil, err
	}
	if src.Bounds() != image.Rect(0, 0, cellW*danceCount, cellH) {
		return nil, fmt.Errorf("invalid dance atlas: %v", src.Bounds())
	}
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return dst, nil
})

func (b *bank) prepareDance(xt, yt []spring) error {
	img, err := oneDanceAtlas()
	if err != nil {
		return err
	}
	for i := range b.dance {
		b.dance[i], _ = b.scaledSprite(img, 0, i, xt, yt)
	}
	return nil
}

func (b *bank) paintDance(dst []byte, m musicPaint) {
	src := b.dance[m.figure-1]
	if m.dx == 0 && m.dy == 0 && m.turn == 0 && m.squash == 0 {
		copy(dst, src)
	} else {
		b.danceTransform(dst, src, m)
	}
	for _, n := range m.notes {
		if n.tick != 0 {
			b.paintNote(dst, n)
		}
	}
}

func (b *bank) danceTransform(dst, src []byte, p musicPaint) {
	// Inverse affine map around the original foot baseline. Resampling
	// each pixel from ONE source preserves clean transparent edges.
	theta := float64(p.turn) * math.Pi / (256 * 180)
	c, s := math.Cos(theta), math.Sin(theta)
	yScale := 1 / (1 - float64(p.squash)/4096)
	r := float64(b.width) / cellW
	cx, cy := float64(b.width-1)*.5, 196*r
	dx, dy := float64(p.dx)*r/256, float64(p.dy)*r/256
	const q = 4096
	ux, uy := int(math.Round(q*c)), int(math.Round(-q*s*yScale))
	stride := b.width * 4
	for y := range b.height {
		fy := float64(y) - cy - dy
		fx := -cx - dx
		xq := int(math.Round(q * (cx + c*fx + s*fy)))
		yq := int(math.Round(q * (cy + (-s*fx+c*fy)*yScale)))
		row := dst[y*stride : (y+1)*stride]
		for x := range b.width {
			x0, y0 := xq>>12, yq>>12
			a, z := (xq>>4)&255, (yq>>4)&255
			i := x * 4
			if x0 >= 0 && x0 < b.width-1 && y0 >= 0 && y0 < b.height-1 {
				j := y0*stride + x0*4
				w00, w01 := (256-a)*(256-z), a*(256-z)
				w10, w11 := (256-a)*z, a*z
				for k := 0; k < 4; k++ {
					row[i+k] = byte((32768 + w00*int(src[j+k]) + w01*int(src[j+4+k]) +
						w10*int(src[j+stride+k]) + w11*int(src[j+stride+4+k])) >> 16)
				}
			} else {
				clear(row[i : i+4]) // Edges of the source cell have margin.
			}
			xq, yq = xq+ux, yq+uy
		}
	}
}

// A true eighth note (♪), or a beamed pair (♫). Two-layer coverage gives
// the small signs a contrasting silhouette on light and dark wallpapers.
func noteInk(x, y, spread float64, pair bool) bool {
	oval := func(x, y, cx, cy float64) bool {
		u, v := (x-cx)+.42*(y-cy), (y-cy)+.22*(x-cx)
		return u*u/((.275+spread)*(.275+spread))+
			v*v/((.177+spread)*(.177+spread)) <= 1
	}
	stem := func(x, y, cx, top, bottom float64) bool {
		return math.Abs(x-cx) < .073+spread && y >= top-spread && y <= bottom+spread
	}
	if pair {
		beam := x >= -.30-spread && x <= .68+spread &&
			math.Abs(y+.62+.20*(x+.15)) < .091+spread
		return beam || stem(x, y, -.28, -.60, .50) || stem(x, y, .59, -.78, .33) ||
			oval(x, y, -.52, .49) || oval(x, y, .35, .31)
	}
	u := x - .12
	curve := -.72 + 1.02*u + 1.5*u*u
	flag := u >= -spread && u <= .42+spread &&
		math.Abs(y-curve) <= .085+spread
	return stem(x, y, .12, -.74, .50) || oval(x, y, -.10, .49) || flag
}

func (b *bank) paintNote(dst []byte, n notePaint) {
	u := float64(n.tick-1) / 190
	alpha := smooth01(u/.105) * (1 - smooth01((u-.43)/.57))
	if alpha < .012 {
		return
	}
	scale := float64(b.width) / cellW
	rise := smooth01(u)
	side := -1.0
	fill, rim := pigment{242, 214, 254}, pigment{97, 72, 135}
	if n.right {
		side = 1
		fill, rim = pigment{255, 225, 173}, pigment{139, 87, 67}
	}
	// Head narrows towards its crown; notes travel up and out beside it,
	// never over the mouth or the hands.
	cx, cy := (96+side*(81+1.5*rise))*scale, (43-25*rise)*scale
	r := (12.0 + .9*math.Sin(math.Pi*u)) * scale
	if n.accent {
		r *= 1.12
	}
	a := side * (.18 - .31*rise)
	sn, cs := math.Sin(a), math.Cos(a)
	extent := 1.25 * r
	for y := max(0, int(cy-extent)); y < min(b.height, int(cy+extent)+1); y++ {
		for x := max(0, int(cx-extent)); x < min(b.width, int(cx+extent)+1); x++ {
			var inside, edge int
			for sy := range 3 {
				for sx := range 3 {
					dx := (float64(x) + (float64(sx)+.5)/3 - cx) / r
					dy := (float64(y) + (float64(sy)+.5)/3 - cy) / r
					xx, yy := dx*cs+dy*sn, dy*cs-dx*sn
					if noteInk(xx, yy, 0, n.accent) {
						inside++
					} else if noteInk(xx, yy, .081, n.accent) {
						edge++
					}
				}
			}
			if total := inside + edge; total > 0 {
				mix := func(in, out int) int { return (inside*in + edge*out + total/2) / total }
				c := pigment{mix(fill.r, rim.r), mix(fill.g, rim.g), mix(fill.b, rim.b)}
				rgbaOverPixel(dst, (y*b.width+x)*4, c, .96*alpha*float64(total)/9)
			}
		}
	}
	if n.accent {
		b.glyph(dst, starGlyph, 96-side*(74+5*rise), 39-13*rise,
			4.9, .76*alpha, pigment{255, 234, 190}, pigment{162, 110, 90})
	}
}
