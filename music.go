package main

import (
	"math"
	"time"
)

const musicHold = 1400 * time.Millisecond

type musicBeat struct {
	at       time.Time
	strength float64
}

// musicDetector gets ten-millisecond RMS and bass energy windows; it
// never retains audio. Two plausible onsets are required before 2B moves.
type musicDetector struct {
	avgBass, prevBass float64
	lastOnset         time.Time
}

func (d *musicDetector) observe(at time.Time, rms, bass float64) musicBeat {
	const minSpacing = 225 * time.Millisecond
	const maxSpacing = 1100 * time.Millisecond
	old := d.avgBass
	d.avgBass += .042 * (bass - d.avgBass)
	rise := bass - d.prevBass
	d.prevBass = bass
	if rms < .004 || bass < .0019 || bass < rms*.17 ||
		bass < old*1.68+.0008 || rise < max(.00065, old*.24, bass*.24) {
		return musicBeat{}
	}
	previous := d.lastOnset
	if !previous.IsZero() && at.Sub(previous) < minSpacing {
		return musicBeat{}
	}
	d.lastOnset = at
	if previous.IsZero() || at.Sub(previous) > maxSpacing {
		return musicBeat{}
	}
	return musicBeat{at, clamp(bass/max(.001, old), 1, 4)}
}

type danceSpark struct {
	at     time.Time
	right  bool
	accent bool
}

type musicDance struct {
	last, hop time.Time
	step      int
	strength  float64
	period    time.Duration
	sparks    [3]danceSpark
}

const musicHopLength = 355 * time.Millisecond
const musicNoteLife = 590 * time.Millisecond

func (d *musicDance) take(b musicBeat, now time.Time) {
	if b.at.IsZero() || b.at.After(now) || now.Sub(b.at) > 95*time.Millisecond ||
		(!d.last.IsZero() && !b.at.After(d.last)) {
		return
	}
	if d.last.IsZero() || b.at.Sub(d.last) > musicHold {
		*d = musicDance{period: 460 * time.Millisecond}
	}
	if !d.last.IsZero() {
		interval := b.at.Sub(d.last)
		d.period = (3*d.period + 2*interval) / 5
	}
	d.last, d.strength = b.at, b.strength
	d.step++
	accent := d.step%4 == 0 && b.strength >= 1.9 &&
		(d.hop.IsZero() || b.at.Sub(d.hop) >= 950*time.Millisecond)
	if accent {
		d.hop = b.at
	}
	d.sparks[0], d.sparks[1], d.sparks[2] =
		d.sparks[1], d.sparks[2], danceSpark{b.at, d.step%2 == 0, accent}
}

// One generated pose at a time, with a continuous foot-anchored pose
// adjustment between the key positions. Notes never live in the source art.
func (d *musicDance) frame(now time.Time) (pose, bool) {
	t := now.Sub(d.last)
	if d.last.IsZero() || t < 0 || t >= 700*time.Millisecond {
		return pose{}, false
	}
	m := musicPaint{figure: danceReady}
	for i, particle := range d.sparks {
		if age := now.Sub(particle.at); !particle.at.IsZero() && age >= 0 && age < musicNoteLife {
			m.notes[i] = notePaint{uint8(1 + age*190/musicNoteLife), particle.right, particle.accent}
		}
	}
	side := -1.0
	key := danceLeft
	if d.step%2 == 0 {
		side, key = 1, danceRight
	}
	// The width of a step follows the observed tempo but won't stall on
	// the last beat of a track. The hit is a distinct photographed pose.
	cycle := clamp(d.period.Seconds(), .255, .495)
	u := clamp(t.Seconds()/cycle, 0, 1)
	progression := smooth01(u/.29) * (1 - smooth01((u-.45)/.47))
	recoil := math.Sin(math.Pi * clamp((u-.56)/.4, 0, 1))
	if u >= .105 && u < .61 {
		m.figure = key
	}
	power := .80 + .20*clamp((d.strength-1)/2, 0, 1)
	x, y := 6.8*side*progression, (-3.0*progression+1.05*recoil)*power
	angle := 2.0 * side * progression
	squash := (.012*progression + .008*recoil) * power
	if h := now.Sub(d.hop); !d.hop.IsZero() && h >= 0 && h < musicHopLength {
		j := float64(h) / float64(musicHopLength)
		x, y, angle, squash = 0, 0, 0, 0
		switch {
		case j < .17:
			m.figure = danceGather
			squash = .016 * smooth01(j/.17)
		case j < .78:
			m.figure = danceAir
			p := (j - .17) / .61
			y = -13.4 * math.Sin(math.Pi*p)
			angle = 3.2 * math.Sin(2*math.Pi*p)
		default:
			m.figure = danceLand
			p := (j - .78) / .22
			squash = .025 * math.Sin(math.Pi*p)
		}
	}
	m.dx, m.dy = int16(lifeOffset(x)), int16(lifeOffset(y))
	m.turn, m.squash = int16(math.Round(angle*256)), int16(math.Round(4096*squash))
	return pose{music: m}, true
}
