package main

import (
	"encoding/binary"
	"math"
)

type musicPCM struct {
	channels, rate, stride, bits int
	float                        bool
}

func parseMusicPCM(raw []byte) (musicPCM, bool) {
	if len(raw) < 18 {
		return musicPCM{}, false
	}
	tag := binary.LittleEndian.Uint16(raw)
	if tag == 0xfffe {
		if len(raw) < 40 || binary.LittleEndian.Uint16(raw[16:]) < 22 {
			return musicPCM{}, false
		}
		if binary.LittleEndian.Uint16(raw[18:]) > binary.LittleEndian.Uint16(raw[14:]) {
			return musicPCM{}, false
		}
		// Standard PCM and IEEE_FLOAT extensible GUIDs share this suffix.
		if string(raw[26:40]) != "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71" {
			return musicPCM{}, false
		}
		tag = binary.LittleEndian.Uint16(raw[24:])
	}
	f := musicPCM{
		channels: int(binary.LittleEndian.Uint16(raw[2:])),
		rate:     int(binary.LittleEndian.Uint32(raw[4:])),
		stride:   int(binary.LittleEndian.Uint16(raw[12:])),
		bits:     int(binary.LittleEndian.Uint16(raw[14:])),
		float:    tag == 3,
	}
	if f.channels < 1 || f.channels > 32 || f.rate < 8000 || f.rate > 384000 ||
		(f.float && f.bits != 32) ||
		(!f.float && (tag != 1 || (f.bits != 16 && f.bits != 24 && f.bits != 32))) ||
		f.stride != f.channels*(f.bits/8) {
		return musicPCM{}, false
	}
	return f, true
}

func (f musicPCM) sample(in []byte) float64 {
	switch {
	case f.float:
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(in)))
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return clamp(v, -1, 1)
	case f.bits == 16:
		return float64(int16(binary.LittleEndian.Uint16(in))) / 32768
	case f.bits == 24:
		return float64(int32(uint32(in[0])<<8|uint32(in[1])<<16|uint32(in[2])<<24)) / 2147483648
	default:
		return float64(int32(binary.LittleEndian.Uint32(in))) / 2147483648
	}
}

type musicBand struct {
	fast, slow  float64
	total, bass float64
}

type musicAnalyzer struct {
	f        musicPCM
	c        [32]musicBand
	a, b     float64
	n, every int
}

func newMusicAnalyzer(f musicPCM) musicAnalyzer {
	return musicAnalyzer{f: f, every: f.rate / 100,
		a: 1 - math.Exp(-2*math.Pi*156/float64(f.rate)), b: 1 - math.Exp(-2*math.Pi*38/float64(f.rate))}
}

// accept receives the borrowed native packet. Each channel is processed
// separately, so opposite-polarity stereo bass does not cancel out.
func (a *musicAnalyzer) accept(packet []byte, count int, silent bool, report func(index int, rms, bass float64)) {
	if silent {
		for ch := 0; ch < a.f.channels; ch++ {
			a.c[ch].fast, a.c[ch].slow = 0, 0
		}
	}
	for i := 0; i < count; i++ {
		if !silent { // Silent WASAPI packets may have an invalid data pointer.
			base := i * a.f.stride
			for ch := 0; ch < a.f.channels; ch++ {
				v := a.f.sample(packet[base+ch*(a.f.bits/8):])
				c := &a.c[ch]
				c.fast += a.a * (v - c.fast)
				c.slow += a.b * (v - c.slow)
				b := c.fast - c.slow
				c.total += v * v
				c.bass += b * b
			}
		}
		a.n++
		if a.n == a.every {
			var total, bass float64
			for ch := 0; ch < a.f.channels; ch++ {
				c := &a.c[ch]
				total = max(total, c.total)
				bass = max(bass, c.bass)
				c.total, c.bass = 0, 0
			}
			report(i+1, math.Sqrt(total/float64(a.n)), math.Sqrt(bass/float64(a.n)))
			a.n = 0
		}
	}
}
