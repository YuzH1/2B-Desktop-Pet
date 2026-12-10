package main

import (
	"math"
	"time"
)

const (
	cellW         = 192
	cellH         = 208
	steps         = 32
	directionStep = 2 * math.Pi / steps
	jumpTime      = 400 * time.Millisecond
)

// One visible source sprite. Motion offsets are measured in 1/256th atlas
// pixels; shape changes never blend one animation pose into another.
type pose struct {
	row, col       int
	liftQ          int
	breathQ, leanQ int
	reaction       reactionFrame
	candy          candyFrame
	music          musicPaint
	pod            uint16
}

func (p pose) sameSprite(other pose) bool {
	return p.row == other.row && p.col == other.col
}

func clamp(v, low, high float64) float64 {
	return math.Min(high, math.Max(low, v))
}

func angleOf(dx, dy float64) float64 {
	return math.Atan2(dx, -dy)
}

func shortestAngle(a, b float64) float64 {
	return math.Atan2(math.Sin(b-a), math.Cos(b-a))
}

func nearestDirection(heading float64) int {
	i := int(math.Round(heading/directionStep)) % steps
	return (i + steps) % steps
}

// Alternate the preserved key poses (rows 9–10) with geometry-only
// in-betweens from the standalone atlas (rows 11–12).
func gazePose(direction int) pose {
	key := direction / 2
	row := 9 + 2*(direction%2) + key/8
	return pose{row: row, col: key % 8}
}

var idleTimes = []int{215, 100, 105, 120, 120, 250}
var runTimes = []int{80, 80, 80, 80, 80, 80, 80, 80}

func loopFrame(elapsed time.Duration, durations []int) int {
	ms := math.Max(0, float64(elapsed)/float64(time.Millisecond))
	var total int
	for _, d := range durations {
		total += d
	}
	ms = math.Mod(ms, float64(total))
	for i, dur := range durations {
		if ms < float64(dur) {
			return i
		}
		ms -= float64(dur)
	}
	return 0
}

type animator struct {
	heading   float64
	direction int
	looking   bool
	life      idleGaze
	reach     attention
	greet     greeting
	pat       headPat
	doze      doze
}

type motionInput struct {
	mouseOK, follow, nearOnly bool
	holding, onHead           bool
	dx, dy, size              float64
	started, now              time.Time
	last                      time.Time
	jumpAt, runAt, tapAt      time.Time
	podAt                     time.Time
	runRow                    int
}

func (a *animator) updateDirection(s motionInput, dt float64) {
	dead := math.Max(8, s.size*.095)
	dist := math.Hypot(s.dx, s.dy)
	if !a.reach.enabled(s) || dist <= dead || (!a.looking && dist <= 1.3*dead) {
		a.looking = false
		return
	}
	goal := angleOf(s.dx, s.dy)
	if !a.looking {
		a.heading = goal
		a.direction = nearestDirection(goal)
		a.looking = true
		return
	}
	a.heading += (1 - math.Exp(-dt/.043)) * shortestAngle(a.heading, goal)
	// Hysteresis gives the currently drawn pose a little extra room so the
	// pet cannot flicker between two frames when the cursor jitters.
	if math.Abs(shortestAngle(float64(a.direction)*directionStep, a.heading)) > .60*directionStep {
		a.direction = nearestDirection(a.heading)
	}
}

func (a *animator) step(s motionInput) pose {
	a.pat.update(s)
	if s.now.Equal(a.pat.started) && !a.pat.started.IsZero() {
		a.greet.wave = time.Time{}
		a.greet.waved = true
	}
	p := a.basePose(s)
	p.reaction = reactionAt(s.now, s.tapAt, s.jumpAt)
	if p.reaction.kind == noReaction && (p.row == 0 || p.row >= 9) {
		p = a.pat.nod(s, p)
	}
	p.pod = podFrame(s.now, s.podAt)
	return p
}

func (a *animator) basePose(s motionInput) pose {
	dt := clamp(s.now.Sub(s.last).Seconds(), 0, .08)
	if s.last.IsZero() {
		dt = 1.0 / 60.0
	}
	a.updateDirection(s, dt)
	a.greet.update(s)
	breathQ, leanQ := a.life.step(s, dt, a.looking)
	wave, waving := a.greet.poseAt(s.now)
	busy := s.holding || s.runRow == 1 || s.runRow == 2 || waving ||
		recently(s.tapAt, s.now, heartTime) || recently(s.jumpAt, s.now, jumpTime+sparkTime) ||
		recently(a.pat.started, s.now, patTime)
	nap, dozing := a.doze.step(s, dt, busy)
	if elapsed := s.now.Sub(s.jumpAt); !s.jumpAt.IsZero() && elapsed >= 0 && elapsed < jumpTime {
		t := float64(elapsed) / float64(jumpTime)
		// Continuous small hop (17 atlas pixels at the apex). Arms can
		// change pose but all frames share the same physical flight path.
		return pose{row: 4, col: min(4, int(5*t)), liftQ: int(math.Round(17 * 256 * 4 * t * (1 - t)))}
	}
	if s.runRow == 1 || s.runRow == 2 {
		return pose{row: s.runRow, col: loopFrame(s.now.Sub(s.runAt), runTimes)}
	}
	if waving {
		return wave
	}
	if dozing {
		return nap
	}
	if a.looking {
		p := gazePose(a.direction)
		p.breathQ, p.leanQ = breathQ, leanQ
		return p
	}
	p := pose{row: 0, col: loopFrame(s.now.Sub(s.started), idleTimes)}
	a.doze.idle = p
	return p
}
