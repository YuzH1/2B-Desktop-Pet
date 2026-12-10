package main

import (
	"math"
	"time"
)

const (
	dozeWait = 12 * time.Second
	dozeDown = .78 // seconds
	dozeUp   = .24
)

// Dozing is based on distance, not cursor inactivity: a nearby cursor
// may stay still for hours without putting 2B to sleep.
type doze struct {
	away  time.Time
	wants bool
	depth float64
	idle  pose // Hold one quiet sprite through lowering, breathing and waking.
}

func (n *doze) step(s motionInput, dt float64, busy bool) (pose, bool) {
	if busy || (s.follow && !s.nearOnly) {
		// A direct reaction must not wait for the wake transition, and an
		// explicit Always Follow selection must continue to mean always.
		*n = doze{}
		return pose{}, false
	}
	dist := math.Hypot(s.dx, s.dy)
	switch {
	case !s.mouseOK:
		// Failed cursor reads are not evidence of proximity or absence.
		n.away = time.Time{}
	case s.onHead || dist <= s.size*1.14:
		n.away, n.wants = time.Time{}, false
	case n.wants:
		// A middle band separates the sleep and wake radii.
	case n.depth > 0 || dist < s.size*1.55:
		n.away = time.Time{}
	case n.away.IsZero() || s.now.Before(n.away) || (!s.last.IsZero() && s.now.Sub(s.last) > 2*time.Second):
		n.away = s.now // Account for time we can actually sample the mouse.
	case s.now.Sub(n.away) >= dozeWait:
		n.wants = true
	}
	if n.wants {
		n.depth = min(1, n.depth+dt/dozeDown)
	} else {
		n.depth = max(0, n.depth-dt/dozeUp)
	}
	if n.depth == 0 && !n.wants {
		return pose{}, false
	}
	p := n.idle
	u := smooth01(n.depth)
	phase := 2 * math.Pi * s.now.Sub(s.started).Seconds() / 4.6
	// The existing per-sprite warp plants the feet. There is neither a
	// pose crossfade nor a second layer, glyph, window, or sound.
	p.breathQ = lifeOffset(u * (-13.5 + .77*math.Sin(phase)))
	p.leanQ = lifeOffset(u * 3.2)
	return p, true
}
