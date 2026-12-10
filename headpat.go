package main

import (
	"time"
)

const (
	patTime      = 880 * time.Millisecond
	strokeWindow = 1500 * time.Millisecond
)

type headPat struct {
	first, last, away time.Time
	side, strokes     int
	latched           bool
	started           time.Time
	held              pose
}

func (g *headPat) resetStrokes() {
	g.first, g.last = time.Time{}, time.Time{}
	g.side, g.strokes = 0, 0
}

func (g *headPat) update(s motionInput) {
	if s.holding || recently(s.tapAt, s.now, heartTime) || recently(s.jumpAt, s.now, jumpTime+sparkTime) {
		g.resetStrokes()
		g.started = time.Time{}
		return
	}
	if !s.mouseOK || !s.onHead {
		g.resetStrokes()
		if g.away.IsZero() {
			g.away = s.now
		} else if s.now.Sub(g.away) >= 250*time.Millisecond {
			g.latched = false
		}
		return
	}
	g.away = time.Time{}
	if g.latched {
		return
	}
	if !recently(g.first, s.now, strokeWindow) {
		g.resetStrokes()
	}
	band := .095 * s.size
	side := 0
	if s.dx < -band {
		side = -1
	} else if s.dx > band {
		side = 1
	}
	if side == 0 || side == g.side {
		return
	}
	if g.first.IsZero() {
		g.side, g.first, g.last = side, s.now, s.now
		return
	}
	if s.now.Sub(g.last) < 68*time.Millisecond {
		return
	}
	g.side, g.last = side, s.now
	g.strokes++
	if g.strokes == 2 {
		g.started, g.latched = s.now, true
		g.resetStrokes()
	}
}

func (g *headPat) nod(s motionInput, p pose) pose {
	if !recently(g.started, s.now, patTime) {
		return p
	}
	if s.now.Equal(g.started) {
		g.held = p
	}
	p = g.held
	u := float64(s.now.Sub(g.started)) / float64(patTime)
	var dip float64
	if u < .43 {
		dip = smooth01(u / .43)
	} else {
		dip = 1 - smooth01((u-.43)/.57)
	}
	p.breathQ += lifeOffset(-5.8 * dip)
	p.leanQ += lifeOffset(1.45 * dip)
	p.reaction = reactionFrame{patGlimmer, uint8(u * 64)}
	return p
}
