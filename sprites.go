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

//go:embed assets/2b-sprites.png
var encodedAtlas []byte

//go:embed assets/2b-gaze-inbetweens.png
var encodedInbetweens []byte

const baseRows = 11
const sheetRows = 13

var validColumns = [sheetRows]int{6, 8, 8, 4, 5, 8, 6, 6, 6, 8, 8, 8, 8}
var atlasOnce sync.Once
var atlas *image.RGBA
var atlasError error

func readAtlas() (*image.RGBA, error) {
	atlasOnce.Do(func() {
		base, err := decodeSheet(encodedAtlas, baseRows)
		if err != nil {
			atlasError = fmt.Errorf("2B base atlas: %w", err)
			return
		}
		middle, err := decodeSheet(encodedInbetweens, sheetRows-baseRows)
		if err != nil {
			atlasError = fmt.Errorf("2B gaze in-betweens: %w", err)
			return
		}
		atlas = image.NewRGBA(image.Rect(0, 0, 8*cellW, sheetRows*cellH))
		draw.Draw(atlas, base.Bounds(), base, base.Bounds().Min, draw.Src)
		draw.Draw(atlas, middle.Bounds().Add(image.Pt(0, baseRows*cellH)), middle, middle.Bounds().Min, draw.Src)
	})
	return atlas, atlasError
}

func decodeSheet(encoded []byte, rows int) (image.Image, error) {
	img, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	if img.Bounds() != image.Rect(0, 0, 8*cellW, rows*cellH) {
		return nil, fmt.Errorf("unexpected sheet dimensions: %v", img.Bounds())
	}
	return img, nil
}

type spring struct {
	left, right int
	q           int
}

func makeFilter(n, out int) []spring {
	f := make([]spring, out)
	for i := range f {
		at := clamp((float64(i)+.5)*float64(n)/float64(out)-.5, 0, float64(n-1))
		j := int(at)
		f[i] = spring{j, min(j+1, n-1), int(math.Round((at - float64(j)) * 256))}
	}
	return f
}

type bank struct {
	width, height int
	pixels        [sheetRows][8][]byte
	floor         [sheetRows][8]int
	lifeShape     []lifeRow
	pod           [podPhases]podBitmap
	dance         [danceCount][]byte
}

// Interpolate colors in premultiplied-alpha space and store top-down BGRA,
// the exact buffer accepted by a Win32 AC_SRC_ALPHA layered window.
func newBank(width int) (*bank, error) {
	if width < 48 || width > 432 {
		return nil, fmt.Errorf("unsupported pet width %d", width)
	}
	img, err := readAtlas()
	if err != nil {
		return nil, err
	}
	pod, err := newPodBank(width)
	if err != nil {
		return nil, fmt.Errorf("Pod 042 bitmap: %w", err)
	}
	b := &bank{width: width, height: (width*cellH + cellW/2) / cellW, pod: pod}
	b.lifeShape = makeLifeShape(b.height)
	xTab, yTab := makeFilter(cellW, b.width), makeFilter(cellH, b.height)
	if err := b.prepareDance(xTab, yTab); err != nil {
		return nil, err
	}
	for row, count := range validColumns {
		for col := 0; col < count; col++ {
			buf, floor := b.scaledSprite(img, row, col, xTab, yTab)
			b.floor[row][col] = floor
			b.pixels[row][col] = buf
		}
	}
	return b, nil
}

// Scale a source cell once when opening or resizing the window.
func (b *bank) scaledSprite(img *image.RGBA, row, col int, xTab, yTab []spring) ([]byte, int) {
	buf := make([]byte, b.width*b.height*4)
	floor := 0
	for y, yy := range yTab {
		for x, xx := range xTab {
			i0 := img.PixOffset(col*cellW+xx.left, row*cellH+yy.left)
			i1 := img.PixOffset(col*cellW+xx.right, row*cellH+yy.left)
			i2 := img.PixOffset(col*cellW+xx.left, row*cellH+yy.right)
			i3 := img.PixOffset(col*cellW+xx.right, row*cellH+yy.right)
			dst := (y*b.width + x) * 4
			for out := 0; out < 4; out++ {
				k := out
				if out < 3 {
					k = 2 - out
				}
				a := (256-xx.q)*int(img.Pix[i0+k]) + xx.q*int(img.Pix[i1+k])
				c := (256-xx.q)*int(img.Pix[i2+k]) + xx.q*int(img.Pix[i3+k])
				buf[dst+out] = byte(((256-yy.q)*a + yy.q*c + 32768) >> 16)
			}
			if buf[dst+3] > 16 {
				floor = y + 1
			}
		}
	}
	return buf, floor
}

func (b *bank) paint(dst []byte, p pose) {
	if p.music.figure != danceNone {
		b.paintDance(dst, p.music)
		return
	}
	b.paintSprite(dst, p)
	if p.reaction.kind != noReaction {
		b.decorate(dst, p)
	}
	if p.candy.active {
		b.paintCandy(dst, p, p.candy)
	}
}

func (b *bank) paintSprite(dst []byte, p pose) {
	src := b.pixels[p.row][p.col]
	if p.row != 4 {
		// Includes transparent pixels: do not alpha-composite onto the
		// previous surface. A new frame completely replaces the old one.
		copy(dst, src)
		if p.breathQ != 0 || p.leanQ != 0 {
			b.paintLife(dst, src, p)
		}
		return
	}
	const q = 256
	shift := (b.floor[0][0]-b.floor[p.row][p.col])*q - (p.liftQ*b.width+cellW/2)/cellW
	pitch := b.width * 4
	// Resample only the selected image at the hop's vertical offset.
	// The two sample rows below are neighboring pixels from that image,
	// not different animation frames. Transparent margins overwrite
	// whatever was placed in the DIB during the previous tick.
	for y := 0; y < b.height; y++ {
		yQ := y*q - shift
		sy, frac := yQ>>8, yQ&255
		line := dst[y*pitch : (y+1)*pitch]
		if frac == 0 && sy >= 0 && sy < b.height {
			copy(line, src[sy*pitch:(sy+1)*pitch])
			continue
		}
		if sy < -1 || sy >= b.height {
			clear(line)
			continue
		}
		var prev, next []byte
		if sy >= 0 {
			prev = src[sy*pitch : (sy+1)*pitch]
		}
		if sy+1 < b.height {
			next = src[(sy+1)*pitch : (sy+2)*pitch]
		}
		for x := range line {
			v := 0
			if prev != nil {
				v += (q - frac) * int(prev[x])
			}
			if next != nil {
				v += frac * int(next[x])
			}
			line[x] = byte((v + q/2) >> 8)
		}
	}
}
