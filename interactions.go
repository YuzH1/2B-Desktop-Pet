package main

import (
	"math"
	"time"
)

type followMode uint8

const (
	followNearby followMode = iota
	followEverywhere
	followOff
)

// Hysteresis at the outside of the attention zone, separate from the small
// near-face dead zone. A pointer crossing the border should not flip idle
// and gaze back and forth.
type attention struct {
	inside bool
	away   time.Time
}

func (a *attention) enabled(s motionInput) bool {
	if !s.follow || !s.mouseOK {
		*a = attention{}
		return false
	}
	if !s.nearOnly {
		*a = attention{}
		return true
	}
	dist := math.Hypot(s.dx, s.dy)
	if !a.inside {
		a.inside = dist <= s.size*1.14
		return a.inside
	}
	if dist <= s.size*1.40 {
		a.away = time.Time{}
	} else if a.away.IsZero() {
		a.away = s.now
	} else if s.now.Sub(a.away) >= 180*time.Millisecond {
		*a = attention{}
	}
	return a.inside
}

const (
	greetingWait = 950 * time.Millisecond
	greetingTime = 910 * time.Millisecond
)

type greeting struct {
	entry, exit, wave time.Time
	anchorX, anchorY  float64
	waved             bool
}

func (g *greeting) update(s motionInput) {
	if s.holding || recently(s.tapAt, s.now, heartTime) || recently(s.jumpAt, s.now, jumpTime+sparkTime) {
		// Direct interaction wins. Start another dwell only after the
		// direct reaction has finished; never chain a wave onto a click.
		g.entry, g.wave = time.Time{}, time.Time{}
		if s.onHead {
			g.waved = true
			g.exit = time.Time{}
		}
	}
	if !s.mouseOK || !s.onHead {
		g.entry = time.Time{}
		if g.exit.IsZero() {
			g.exit = s.now
		} else if s.now.Sub(g.exit) >= 240*time.Millisecond {
			g.waved = false
		}
		return
	}
	g.exit = time.Time{}
	if g.waved {
		return
	}
	if g.entry.IsZero() || math.Hypot(s.dx-g.anchorX, s.dy-g.anchorY) > max(3.5, s.size*.027) {
		g.entry, g.anchorX, g.anchorY = s.now, s.dx, s.dy
	}
	if s.now.Sub(g.entry) >= greetingWait {
		g.wave, g.waved = s.now, true
	}
}

func (g *greeting) poseAt(now time.Time) (pose, bool) {
	if !recently(g.wave, now, greetingTime) {
		return pose{}, false
	}
	// Follow the authored wave's four poses up and back down without a
	// snap from full extension to normal idle.
	cols := [...]int{0, 1, 2, 3, 2, 1, 0}
	i := int(now.Sub(g.wave) * time.Duration(len(cols)) / greetingTime)
	return pose{row: 3, col: cols[i]}, true
}

func recently(at, now time.Time, duration time.Duration) bool {
	elapsed := now.Sub(at)
	return !at.IsZero() && elapsed >= 0 && elapsed < duration
}

type leftPress struct {
	x, y            int32
	active, dragged bool
}

func (p *leftPress) begin(x, y int32) {
	*p = leftPress{x: x, y: y, active: true}
}

func (p *leftPress) move(x, y, threshold int32) bool {
	if !p.active {
		return false
	}
	dx, dy := x-p.x, y-p.y
	p.dragged = p.dragged || dx >= threshold || -dx >= threshold || dy >= threshold || -dy >= threshold
	return p.dragged
}

func (p *leftPress) release(x, y, threshold int32, valid bool) bool {
	dragged := p.move(x, y, threshold)
	tap := valid && p.active && !dragged
	*p = leftPress{}
	return tap
}
