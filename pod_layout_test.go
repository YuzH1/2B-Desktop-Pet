package main

import (
	"math"
	"testing"
)

func TestPodPlacementClearsPetAndMonitorEdgesThroughoutFlight(t *testing.T) {
	cases := []struct {
		name      string
		work, pet podRect
		expected  podSide
	}{
		{"default bottom right", podRect{0, 0, 1280, 800}, podRect{1113, 621, 1257, 777}, podLeft},
		{"near left edge", podRect{0, 0, 1280, 800}, podRect{1, 621, 145, 777}, podRight},
		{"left-hand monitor with negative coordinates", podRect{-1280, -800, 0, 0}, podRect{-155, -170, -11, -14}, podLeft},
		{"only space above", podRect{0, 0, 150, 480}, podRect{2, 280, 146, 436}, podAbove},
		{"only space below", podRect{0, 0, 150, 480}, podRect{2, 4, 146, 160}, podBelow},
	}
	const width, height = 41, 62
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var preferred podSide
			for tick := uint16(1); tick <= 331; tick++ {
				p, ok := placePod(tc.work, tc.pet, width, height, tick, preferred)
				if !ok || p.side != tc.expected {
					t.Fatalf("at %d: expected side %d, got %+v", tick, tc.expected, p)
				}
				x, y := int(math.Floor(p.x)), int(math.Floor(p.y))
				if x < tc.work.x0 || x+width > tc.work.x1 || y < tc.work.y0 || y+height > tc.work.y1 {
					t.Fatalf("at %d: Pod left the work area: %+v", tick, p)
				}
				if x < tc.pet.x1 && x+width > tc.pet.x0 && y < tc.pet.y1 && y+height > tc.pet.y0 {
					t.Fatalf("at %d: Pod overlapped 2B: %+v", tick, p)
				}
				preferred = p.side
			}
		})
	}
}

func TestPodPlacementPreservesUsableSide(t *testing.T) {
	work, pet := podRect{0, 0, 1000, 1000}, podRect{450, 600, 594, 756}
	left, ok := placePod(work, pet, 41, 62, 60, podNoSide)
	if !ok || left.side != podLeft {
		t.Fatal("default left-side placement was lost")
	}
	right, ok := placePod(work, pet, 41, 62, 60, podRight)
	if !ok || right.side != podRight {
		t.Fatal("right-side placement should stay while it fits")
	}
	if _, ok := placePod(pet, pet, 41, 62, 60, podNoSide); ok {
		t.Fatal("Pod should hide rather than cover 2B")
	}
	if _, ok := placePod(work, pet, 41, 62, 0, podNoSide); ok {
		t.Fatal("a dismissed Pod should have no placement")
	}
}
