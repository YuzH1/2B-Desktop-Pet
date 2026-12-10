package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func testMusicSample(x, spacing float64) float64 {
	r := math.Mod(x, spacing)
	accent := 1.0
	if int(x/spacing)%4 == 0 {
		accent = 1.28
	}
	// Kick plus a little upper-frequency material and a continuous pad;
	// not an impulse train and no reference timestamps in the detector.
	kick := accent * .40 * math.Sin(2*math.Pi*(105*r-85*r*r)) *
		math.Exp(-r/.045) * min(1, r/.007)
	tick := .09 * math.Sin(2*math.Pi*3230*r) * math.Exp(-r/.029)
	pad := .055 * math.Sin(2*math.Pi*431*x)
	return kick + tick + pad
}

func testMusicFormat() musicPCM {
	return musicPCM{channels: 2, rate: 48000, stride: 4, bits: 16}
}

func TestMusicFindsBeatsButNotConstantOrOneOffSounds(t *testing.T) {
	cases := []struct {
		name    string
		sample  func(float64) float64
		spacing float64
		count   int
	}{
		{"steady", func(x float64) float64 { return .3 * math.Sin(2*math.Pi*72*x) }, 0, 0},
		{"high notes", func(x float64) float64 { return .3 * math.Sin(2*math.Pi*1840*x) * math.Exp(-math.Mod(x, .5)/.11) }, 0, 0},
		{"one kick", func(x float64) float64 { return .6 * math.Sin(2*math.Pi*80*x) * math.Exp(-math.Abs(x-1)/.047) }, 0, 0},
		{"normal", func(x float64) float64 { return testMusicSample(x, .5) }, .5, 9},
		{"fast", func(x float64) float64 { return testMusicSample(x, .32) }, .32, 15},
		{"soft", func(x float64) float64 { return .18 * testMusicSample(x, .67) }, .67, 7},
	}
	f := testMusicFormat()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newMusicAnalyzer(f)
			d := musicDetector{}
			base := time.Unix(42, 0)
			var beats []time.Duration
			// Irregular packet sizes and opposite-polarity L/R simulate
			// different drivers and guarantee stereo does not cancel out.
			buffer := make([]byte, f.stride*761)
			for i := 0; i < 5*f.rate; {
				n := min(251+i%511, 5*f.rate-i)
				for j := 0; j < n; j++ {
					sample := int16(c.sample(float64(i+j)/float64(f.rate)) * 32767)
					binary.LittleEndian.PutUint16(buffer[j*f.stride:], uint16(sample))
					binary.LittleEndian.PutUint16(buffer[j*f.stride+2:], uint16(-sample))
				}
				a.accept(buffer, n, false, func(index int, rms, bass float64) {
					offset := time.Duration(i+index) * time.Second / time.Duration(f.rate)
					if b := d.observe(base.Add(offset), rms, bass); !b.at.IsZero() {
						beats = append(beats, offset)
					}
				})
				i += n
			}
			if len(beats) != c.count {
				t.Fatalf("got %d beats: %v; wanted %d", len(beats), beats, c.count)
			}
			for i, at := range beats {
				expect := time.Duration(float64(i+1) * c.spacing * float64(time.Second))
				if at < expect || at-expect > 45*time.Millisecond {
					t.Fatalf("beat %d arrived at %s, wanted within 45ms of %s", i+1, at, expect)
				}
			}
			a.accept(nil, f.rate*2, true, func(index int, rms, bass float64) {
				at := base.Add(5*time.Second + time.Duration(index)*time.Second/time.Duration(f.rate))
				if b := d.observe(at, rms, bass); !b.at.IsZero() {
					t.Errorf("silence triggered beat at %v", b.at)
				}
			})
		})
	}
}

func TestMusicPCMDecodesWinMixFormats(t *testing.T) {
	format := make([]byte, 40)
	binary.LittleEndian.PutUint16(format[0:], 0xfffe)
	binary.LittleEndian.PutUint16(format[2:], 2)
	binary.LittleEndian.PutUint32(format[4:], 48000)
	binary.LittleEndian.PutUint16(format[12:], 8)
	binary.LittleEndian.PutUint16(format[14:], 32)
	binary.LittleEndian.PutUint16(format[16:], 22)
	binary.LittleEndian.PutUint16(format[18:], 32)
	copy(format[24:], []byte{3, 0, 0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113})
	f, ok := parseMusicPCM(format)
	if !ok || f != (musicPCM{channels: 2, rate: 48000, stride: 8, bits: 32, float: true}) {
		t.Fatalf("float format was %v, ok=%v", f, ok)
	}
	p := make([]byte, 4)
	binary.LittleEndian.PutUint32(p, math.Float32bits(-.75))
	if f.sample(p) != -.75 {
		t.Fatal("float decoding failed")
	}
	binary.LittleEndian.PutUint32(p, math.Float32bits(float32(math.Inf(1))))
	if f.sample(p) != 0 {
		t.Fatal("infinity reached detector")
	}
	format[24] = 1
	format[12] = 6
	format[14], format[18] = 24, 24
	f, ok = parseMusicPCM(format)
	if !ok || f.sample([]byte{0, 0, 192}) != -.5 {
		t.Fatal("signed 24-bit PCM decoding failed")
	}
	if _, ok := parseMusicPCM(format[:18]); ok {
		t.Fatal("truncated extensible format accepted")
	}
	format[26] = 5
	if _, ok := parseMusicPCM(format); ok {
		t.Fatal("unrecognized subtype accepted")
	}
}

func TestMusicDanceWindsDownAndDrawsExactlyOneRasterPose(t *testing.T) {
	start := time.Unix(52, 0)
	for _, width := range []int{96, 144, 216} {
		b, err := newBank(width)
		if err != nil {
			t.Fatal(err)
		}
		buf := bytes.Repeat([]byte{255}, b.width*b.height*4)
		fresh := make([]byte, len(buf))
		var d musicDance
		var used [danceCount + 1]bool
		hopped, accentNote, regularNote := false, false, false
		notePixels := 0
		for ms := 0; ms <= 2200; ms += 12 {
			at := start.Add(time.Duration(ms) * time.Millisecond)
			if ms%360 == 0 && ms < 1440 {
				d.take(musicBeat{at, 3}, at)
			}
			p, on := d.frame(at)
			if !on {
				continue
			}
			m := p.music
			if m.figure < danceReady || int(m.figure) > danceCount {
				t.Fatalf("invalid generated key pose %d", m.figure)
			}
			used[m.figure] = true
			hopped = hopped || (m.figure == danceAir && m.dy < -9*256)
			for _, n := range m.notes {
				accentNote = accentNote || (n.tick != 0 && n.accent)
				regularNote = regularNote || (n.tick != 0 && !n.accent)
			}
			b.paint(buf, p)
			if ms == 96 {
				q := p
				q.music.notes = [3]notePaint{}
				b.paint(fresh, q)
				for i := 3; i < len(buf); i += 4 {
					if buf[i] > 30 && fresh[i] == 0 {
						notePixels++
					}
				}
			}
			clear(fresh)
			b.paint(fresh, p)
			if !bytes.Equal(buf, fresh) {
				t.Fatalf("previous image leaked into dance at width %d", width)
			}
		}
		if !hopped || !accentNote || !regularNote || notePixels < 12 {
			t.Fatalf("missing a jump or legible note at width %d (only %d new pixels)", width, notePixels)
		}
		for i, seen := range used[1:] {
			if !seen {
				t.Fatalf("dance never used prepared pose %d", i+1)
			}
		}
		if _, ok := d.frame(start.Add(2600 * time.Millisecond)); ok {
			t.Fatal("dance continued with no audio")
		}
		idle := pose{row: 0, col: 0}
		b.paint(buf, idle)
		if !bytes.Equal(buf, b.pixels[0][0]) {
			t.Fatal("notes or generated pose leaked after returning to idle")
		}
	}
}

func TestDanceAtlasHasCleanTransparentGutters(t *testing.T) {
	atlas, err := oneDanceAtlas()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < danceCount; i++ {
		area := 0
		left, right := i*cellW, (i+1)*cellW-1
		for y := 0; y < cellH; y++ {
			for x := left; x <= right; x++ {
				a := atlas.RGBAAt(x, y).A
				if a != 0 && (x < left+6 || x > right-6 || y < 9 || y >= 198) {
					t.Fatalf("dirty transparent margin at (%d,%d) in pose %d", x-left, y, i+1)
				}
				if a > 100 {
					area++
				}
			}
		}
		if area < 15000 {
			t.Fatalf("insufficient isolated art in pose %d: %d pixels", i+1, area)
		}
	}
}

func BenchmarkDanceFrameLarge(b *testing.B) {
	bank, err := newBank(216)
	if err != nil {
		b.Fatal(err)
	}
	buf := make([]byte, bank.width*bank.height*4)
	p := pose{music: musicPaint{figure: danceRight, dx: 1024, dy: -768, turn: 640, squash: 48, notes: [3]notePaint{{32, true, true}, {58, false, false}, {158, true, false}}}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bank.paint(buf, p)
	}
}

func TestMusicRejectsStaleAndDuplicateBeats(t *testing.T) {
	var d musicDance
	at := time.Unix(3, 0)
	d.take(musicBeat{at, 3}, at.Add(time.Second))
	d.take(musicBeat{at.Add(time.Second), 3}, at)
	if d.step != 0 {
		t.Fatal("accepted a future or stale beat")
	}
	d.take(musicBeat{at, 3}, at)
	d.take(musicBeat{at, 3}, at.Add(20*time.Millisecond))
	if d.step != 1 {
		t.Fatal("a beat was consumed twice")
	}
}
