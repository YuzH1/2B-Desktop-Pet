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
	"time"
)

const (
	podTime     = 5400 * time.Millisecond
	podInterval = 16 * time.Millisecond
	podCycle    = 1120 * time.Millisecond
	podCellW    = 144
	podCellH    = 224
	podCols     = 8
	podRows     = 4
	podPhases   = podCols * podRows
)

//go:embed assets/pod042-motion.png
var embeddedPodPNG []byte

var podOnce sync.Once
var podPNG *image.RGBA
var podError error

func podFrame(now, summoned time.Time) uint16 {
	if !recently(summoned, now, podTime) {
		return 0
	}
	return 1 + uint16(now.Sub(summoned)/podInterval)
}

type podBitmap struct {
	width, height int
	bgra          []byte
}

func newPodBank(petWidth int) ([podPhases]podBitmap, error) {
	podOnce.Do(func() {
		im, err := png.Decode(bytes.NewReader(embeddedPodPNG))
		if err != nil {
			podError = err
			return
		}
		r := im.Bounds()
		if r.Dx() != podCols*podCellW || r.Dy() != podRows*podCellH {
			podError = fmt.Errorf("invalid Pod animation atlas dimensions: %v", r)
			return
		}
		podPNG = image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(podPNG, podPNG.Bounds(), im, r.Min, draw.Src)
	})
	var frames [podPhases]podBitmap
	if podError != nil {
		return frames, podError
	}
	for i := range frames {
		x, y := i%podCols*podCellW, i/podCols*podCellH
		r := image.Rect(x, y, x+podCellW, y+podCellH)
		frames[i] = resamplePod(podPNG.SubImage(r).(*image.RGBA), petWidth)
	}
	return frames, nil
}

func resamplePod(img *image.RGBA, petWidth int) podBitmap {
	r := img.Bounds()
	sw, sh := r.Dx(), r.Dy()
	scale := float64(petWidth) / cellW
	// Tall enough for the legs and antenna to register at desktop scale.
	fit := min(80.0/float64(sh), 54.0/float64(sw)) * scale
	w, h := max(1, int(math.Round(float64(sw)*fit))), max(1, int(math.Round(float64(sh)*fit)))
	// Leave one clear pixel for translations with fractional coordinates.
	bw, bh := w+2, h+2
	p := podBitmap{bw, bh, make([]byte, bw*bh*4)}
	dx, dy := float64(sw)/float64(w), float64(sh)/float64(h)

	// Box-filter from the transparent raster in premultiplied space so
	// small details remain visible and dark outlines do not get a matte.
	for y := 0; y < h; y++ {
		y0, y1 := float64(y)*dy, float64(y+1)*dy
		for x := 0; x < w; x++ {
			x0, x1 := float64(x)*dx, float64(x+1)*dx
			var v [4]float64
			for sy := int(y0); sy < min(sh, int(math.Ceil(y1))); sy++ {
				yw := min(y1, float64(sy+1)) - max(y0, float64(sy))
				for sx := int(x0); sx < min(sw, int(math.Ceil(x1))); sx++ {
					weight := yw * (min(x1, float64(sx+1)) - max(x0, float64(sx)))
					k := img.PixOffset(sx+r.Min.X, sy+r.Min.Y)
					for c, ch := range [...]int{2, 1, 0, 3} {
						v[c] += weight * float64(img.Pix[k+ch])
					}
				}
			}
			k := ((y+1)*bw + x + 1) * 4
			for c := range v {
				p.bgra[k+c] = byte(math.Round(clamp(v[c]/(dx*dy), 0, 255)))
			}
		}
	}
	return p
}

func podPhase(tick uint16) int {
	if tick == 0 {
		return 0
	}
	elapsed := time.Duration(tick-1) * podInterval
	return int(podPhases * (elapsed % podCycle) / podCycle)
}

// paintPodWindow overwrites a dedicated Pod surface. Bilinear subpixel
// placement retains the smooth flight of the small sprite, even at 96 px.
func paintPodWindow(dst []byte, p podBitmap, xFrac, yFrac float64, fade int) {
	clear(dst)
	if fade == 0 {
		return
	}
	xq := min(256, max(0, int(math.Round(xFrac*256))))
	yq := min(256, max(0, int(math.Round(yFrac*256))))
	weights := [...]int{xq * yq, (256 - xq) * yq, xq * (256 - yq), (256 - xq) * (256 - yq)}
	stride := p.width * 4
	for y := 1; y < p.height; y++ {
		for x := 1; x < p.width; x++ {
			i := y*stride + x*4
			at := [...]int{i - stride - 4, i - stride, i - 4, i}
			for c := 0; c < 4; c++ {
				v := 0
				for k := range at {
					v += weights[k] * int(p.bgra[at[k]+c])
				}
				dst[i+c] = byte((uint32(v)*uint32(fade) + (1 << 23)) >> 24)
			}
		}
	}
}
