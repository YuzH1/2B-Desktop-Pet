//go:build windows && (amd64 || arm64)

package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestMusicControlOptInAndInteractionPriority(t *testing.T) {
	now := time.Now()
	a := &desktopApp{}
	a.music.sync(now, true)
	if a.music.worker != nil {
		t.Fatal("the preview must not open audio unless selected")
	}
	// A fake worker lets us drive state without a capturing device or any
	// need for recorded/user audio. Production reads an atomic signal.
	w := &musicWorker{done: make(chan struct{}), stop: make(chan struct{})}
	a.music.worker = w
	a.menuCommand(menuMusic, point{}, now)
	if !a.music.enabled {
		t.Fatal("right-click command did not opt in")
	}
	w.emit(musicListening, musicBeat{now, 3})
	if _, ok := a.music.frame(now, false); !ok {
		t.Fatal("a new enabled beat was not consumed")
	}
	later := now.Add(40 * time.Millisecond)
	if _, ok := a.music.frame(later, true); ok {
		t.Fatal("music covered a direct interaction")
	}
	if _, ok := a.music.frame(later, false); ok {
		t.Fatal("music replayed an interrupted beat")
	}
	later = later.Add(300 * time.Millisecond)
	w.emit(musicListening, musicBeat{later, 3})
	if _, ok := a.music.frame(later, false); !ok {
		t.Fatal("music did not resume for the next fresh beat")
	}
	// Hidden 2B does not keep the loopback stream open.
	a.music.sync(later, false)
	select {
	case <-w.stop:
	default:
		t.Fatal("fullscreen did not shut down audio")
	}
	if _, ok := a.music.frame(later, false); ok {
		t.Fatal("hidden music state was not cleared")
	}
	a.music.sync(later, true)
	if a.music.worker != w {
		t.Fatal("a second capture started before the previous one stopped")
	}
	a.menuCommand(menuMusic, point{}, later)
	close(w.done)
	a.music.sync(later, true)
	if a.music.worker != nil || a.music.enabled {
		t.Fatal("audio restarted after turning the feature off")
	}
}

// Uses real Win32 layered windows. Signals injected at the worker/GUI
// boundary make coverage independent of the test machine's sound hardware.
func TestNativeMusicOverlay(t *testing.T) {
	if os.Getenv("TWO_B_ISOLATED_WINDOWS_SMOKE") != "1" {
		t.Skip("requires an isolated Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := startDesktop()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.fullscreen.gate = fullscreenGate{}
	var hidden uintptr
	a.fullscreen.probe = func(uintptr, point) uintptr { return hidden }
	now := time.Now()
	a.changeSize(96)
	if a.music.worker != nil || a.music.enabled {
		t.Fatal("default settings opened an audio stream")
	}
	w := &musicWorker{stop: make(chan struct{}), done: make(chan struct{})}
	a.music.worker = w
	a.menuCommand(menuMusic, a.center(), now)
	at := func(when time.Time) {
		t.Helper()
		if err := a.draw(when, false); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		beat := now.Add(time.Duration(i) * 460 * time.Millisecond)
		w.emit(musicListening, musicBeat{beat, 3})
		at(beat.Add(82 * time.Millisecond))
	}
	m := a.drawn.music
	if m.figure != danceAir || !m.notes[2].accent || !a.shown {
		t.Fatalf("native overlay missed the audible accent: %+v", m)
	}
	count := a.area.image.width * a.area.image.height * 4
	pixels := unsafe.Slice((*byte)(a.area.memory), count)
	control := make([]byte, count)
	m.notes = [3]notePaint{}
	a.area.image.paint(control, pose{music: m})
	if bytes.Equal(pixels, control) {
		t.Fatal("the note did not reach the actual Win32 surface")
	}
	later := now.Add(2200 * time.Millisecond)
	at(later)
	if a.drawn.music.figure != danceNone {
		t.Fatal("music pose did not stop in silence")
	}
	a.area.image.paint(control, a.drawn)
	if !bytes.Equal(pixels, control) {
		t.Fatal("note pixels were left behind in the DIB")
	}
	hidden = 9
	for j := range 40 {
		at(later.Add(time.Duration(j) * 16 * time.Millisecond))
	}
	select {
	case <-w.stop:
	default:
		t.Fatal("the fullscreen guard did not stop listening")
	}
	if !a.fullscreenHidden || a.shown {
		t.Fatal("music survived desktop fullscreen hiding")
	}
}

func probeWindowsAudio(t *testing.T) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := audioInit.Call(0, 0)
	if err := audioHRESULT("init playback-device probe", hr); err != nil {
		t.Fatal(err)
	}
	defer audioUninit.Call()
	e, err := audioEnum()
	if err != nil {
		t.Fatal(err)
	}
	defer e.release()
	device, _, err := audioOutput(e)
	if err != nil {
		if strings.Contains(err.Error(), "0x80070490") {
			t.Skipf("Windows has no default output endpoint: %v", err)
		}
		t.Fatal(err)
	}
	device.release()
}

func testMusicWAV(t *testing.T, path string) {
	t.Helper()
	const rate = uint32(44100)
	const frames = rate * 6
	var wav bytes.Buffer
	u32 := func(v uint32) { _ = binary.Write(&wav, binary.LittleEndian, v) }
	u16 := func(v uint16) { _ = binary.Write(&wav, binary.LittleEndian, v) }
	wav.WriteString("RIFF")
	u32(36 + frames*2)
	wav.WriteString("WAVEfmt ")
	u32(16)
	u16(1)
	u16(1)
	u32(rate)
	u32(rate * 2)
	u16(2)
	u16(16)
	wav.WriteString("data")
	u32(frames * 2)
	for i := uint32(0); i < frames; i++ {
		u16(uint16(int16(32767 * testMusicSample(float64(i)/float64(rate), .5))))
	}
	if err := os.WriteFile(path, wav.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

// Run only on an isolated Windows machine with an active default playback
// device, because this integration test deliberately plays a short test beat.
func TestNativeMusicLoopback(t *testing.T) {
	mode := os.Getenv("TWO_B_ISOLATED_WINDOWS_AUDIO")
	if mode != "1" && mode != "auto" {
		t.Skip("requires an isolated Windows desktop with an actual playback device")
	}
	if mode == "auto" {
		probeWindowsAudio(t)
	}
	path := filepath.Join(t.TempDir(), "beat.wav")
	testMusicWAV(t, path)
	w := startMusicWorker()
	defer func() {
		w.cancel()
		select {
		case <-w.done:
		case <-time.After(time.Second):
			t.Error("capture worker did not stop")
		}
	}()
	for end := time.Now().Add(4 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if s := w.latest.Load(); s != nil && s.connection == musicListening {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the Windows default playback device did not open")
		}
	}
	play := syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")
	result, _, err := play.Call(uintptr(unsafe.Pointer(wide(path))), 0, 0x00020003) // SND_FILENAME | NODEFAULT | ASYNC
	if result == 0 {
		t.Fatalf("Windows could not play the fixture: %v", err)
	}
	defer play.Call(0, 0, 0)
	var last time.Time
	total := 0
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
		if s := w.latest.Load(); s != nil && s.connection == musicListening && s.beat.at.After(last) {
			last = s.beat.at
			total++
		}
	}
	if total < 4 {
		t.Fatalf("found only %d actual playback beats", total)
	}
}
