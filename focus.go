package main

import (
	"fmt"
	"math"
	"time"
)

const (
	focusDuration = 25 * time.Minute
	focusCueTime  = 1250 * time.Millisecond
	focusCueRise  = 260 * time.Millisecond
)

// focusTimer lives only in the active desktop process. Time.Sub uses the
// monotonic clock when start and now are obtained from time.Now, so a system
// clock correction neither jumps nor restarts a session. The desktop consumes
// completion once, whether it decides to show a pulse or stay hidden.
type focusTimer struct {
	started time.Time
	running bool
}

func (f *focusTimer) start(now time.Time) {
	if !f.running {
		f.started, f.running = now, true
	}
}

func (f *focusTimer) stop() { *f = focusTimer{} }

func (f *focusTimer) active() bool { return f.running }

func (f *focusTimer) remaining(now time.Time) time.Duration {
	if !f.running {
		return 0
	}
	elapsed := now.Sub(f.started)
	return focusDuration - min(focusDuration, max(0, elapsed))
}

func (f *focusTimer) tick(now time.Time) (finished bool) {
	if !f.running || f.remaining(now) > 0 {
		return false
	}
	f.stop()
	return true
}

// Round up while running so 25:00 does not become 24:59 immediately,
// and the label never shows 00:00 before the actual deadline.
func focusRemainingLabel(remaining time.Duration) string {
	d := min(focusDuration, max(0, remaining))
	seconds := (d + time.Second - 1) / time.Second
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// One eased rise/fade, no flashing or repeated loop. Quantized to a byte
// so the layered window can skip frames whose visual state is unchanged.
func focusCueFrame(now, start time.Time) uint8 {
	if start.IsZero() {
		return 0
	}
	elapsed := now.Sub(start)
	if elapsed <= 0 || elapsed >= focusCueTime {
		return 0
	}
	var u float64
	if elapsed < focusCueRise {
		u = float64(elapsed) / float64(focusCueRise)
	} else {
		u = float64(focusCueTime-elapsed) / float64(focusCueTime-focusCueRise)
	}
	return uint8(math.Round(255 * u * u * (3 - 2*u)))
}

// Call on a freshly rendered Pod frame. Lift its cooler metal toward a
// soft warm highlight, clamped to each pixel's alpha (BGRA premultiplied).
// This doesn't touch the silhouette, background, or embedded art.
func lightFocusPod(dst []byte, strength uint8) {
	if strength == 0 {
		return
	}
	const denom = 255 * 256
	weights := [...]int{23, 35, 51} // blue / green / red, max ~9 / 14 / 20%
	for i := 0; i+3 < len(dst); i += 4 {
		alpha := int(dst[i+3])
		for c, w := range weights {
			original := min(alpha, int(dst[i+c]))
			lift := ((alpha-original)*int(strength)*w + denom/2) / denom
			dst[i+c] = byte(original + lift)
		}
	}
}
