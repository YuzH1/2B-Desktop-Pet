package main

import (
	"math"
	"time"
)

type podSide uint8

const (
	podNoSide podSide = iota
	podLeft
	podRight
	podAbove
	podBelow
)

type podRect struct{ x0, y0, x1, y1 int }
type podPlacement struct {
	x, y    float64
	side    podSide
	opacity int
}

// placePod chooses a corridor outside 2B's own window and keeps it wholly on
// the same work area. Near one edge it picks another side; it preserves a
// usable prior side while 2B moves so Pod does not flip around on every tick.
func placePod(work, pet podRect, w, h int, tick uint16, preferred podSide) (podPlacement, bool) {
	if tick == 0 || w <= 0 || h <= 0 || work.x1-work.x0 < w || work.y1-work.y0 < h {
		return podPlacement{}, false
	}
	scale := float64(pet.x1-pet.x0) / cellW
	gap := max(3, int(math.Round(8*scale)))
	u := float64(time.Duration(tick-1)*podInterval) / float64(podTime)
	opacity := int(math.Round(256 * smooth01(u/.13) * (1 - smooth01((u-.80)/.20))))
	theta := 2 * math.Pi * (.56 + u)
	sway := (9 + 9*math.Cos(theta)) * scale
	bob := (12*math.Sin(theta) + 2.5*math.Sin(2*theta)) * scale
	x := float64(pet.x0+pet.x1-w) / 2
	y := float64(pet.y0) + .40*float64(pet.y1-pet.y0) - float64(h)/2
	for _, side := range [...]podSide{preferred, podLeft, podRight, podAbove, podBelow} {
		var px, py float64
		switch side {
		case podLeft:
			if pet.x0-gap-w < work.x0 {
				continue
			}
			px = clamp(float64(pet.x0-gap-w)-sway, float64(work.x0), float64(pet.x0-gap-w))
			py = y + bob
		case podRight:
			if pet.x1+gap+w > work.x1 {
				continue
			}
			px = clamp(float64(pet.x1+gap)+sway, float64(pet.x1+gap), float64(work.x1-w))
			py = y + bob
		case podAbove:
			if pet.y0-gap-h < work.y0 {
				continue
			}
			px = x + bob
			py = clamp(float64(pet.y0-gap-h)-sway, float64(work.y0), float64(pet.y0-gap-h))
		case podBelow:
			if pet.y1+gap+h > work.y1 {
				continue
			}
			px = x + bob
			py = clamp(float64(pet.y1+gap)+sway, float64(pet.y1+gap), float64(work.y1-h))
		default:
			continue
		}
		px = clamp(px, float64(work.x0), float64(work.x1-w))
		py = clamp(py, float64(work.y0), float64(work.y1-h))
		return podPlacement{px, py, side, opacity}, true
	}
	return podPlacement{}, false
}
