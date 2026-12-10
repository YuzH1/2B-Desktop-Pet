//go:build windows

package main

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	audioOLE          = syscall.NewLazyDLL("ole32.dll")
	audioInit         = audioOLE.NewProc("CoInitializeEx")
	audioUninit       = audioOLE.NewProc("CoUninitialize")
	audioCreate       = audioOLE.NewProc("CoCreateInstance")
	audioFree         = audioOLE.NewProc("CoTaskMemFree")
	audioStringLength = kernel32.NewProc("lstrlenW")
	audioCounter      = kernel32.NewProc("QueryPerformanceCounter")
	audioFrequency    = kernel32.NewProc("QueryPerformanceFrequency")
)

type musicGUID struct {
	a uint32
	b uint16
	c uint16
	d [8]byte
}

var (
	audioDeviceClass = musicGUID{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	audioDeviceIID   = musicGUID{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	audioClientIID   = musicGUID{0x1cb9ad4c, 0xdbfa, 0x4c32, [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	audioCaptureIID  = musicGUID{0xc8adbd64, 0xe71e, 0x48a0, [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}
)

type musicCOM struct {
	vtable *[15]uintptr
}

func (p *musicCOM) release() {
	if p != nil {
		syscall.SyscallN(p.vtable[2], uintptr(unsafe.Pointer(p)))
	}
}

func audioHRESULT(op string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s: HRESULT %#08x", op, uint32(hr))
	}
	return nil
}

func audioEnum() (*musicCOM, error) {
	var enumerator *musicCOM
	hr, _, _ := audioCreate.Call(uintptr(unsafe.Pointer(&audioDeviceClass)), 0, 1,
		uintptr(unsafe.Pointer(&audioDeviceIID)), uintptr(unsafe.Pointer(&enumerator)))
	return enumerator, audioHRESULT("create audio device enumerator", hr)
}

func audioOutput(enumerator *musicCOM) (*musicCOM, string, error) {
	var device *musicCOM
	// eRender (0), eMultimedia (1). Never request eCapture.
	hr, _, _ := syscall.SyscallN(enumerator.vtable[4], uintptr(unsafe.Pointer(enumerator)), 0, 1,
		uintptr(unsafe.Pointer(&device)))
	if err := audioHRESULT("get default playback device", hr); err != nil {
		return nil, "", err
	}
	var id *uint16
	hr, _, _ = syscall.SyscallN(device.vtable[5], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&id)))
	if err := audioHRESULT("get playback device ID", hr); err != nil {
		device.release()
		return nil, "", err
	}
	defer audioFree.Call(uintptr(unsafe.Pointer(id)))
	n, _, _ := audioStringLength.Call(uintptr(unsafe.Pointer(id)))
	if n == 0 || n > 4096 {
		device.release()
		return nil, "", fmt.Errorf("invalid playback device ID")
	}
	return device, syscall.UTF16ToString(unsafe.Slice(id, int(n))), nil
}

type loopbackAudio struct {
	client, capture *musicCOM
	analyzer        musicAnalyzer
	detector        musicDetector
	frequency       int64
}

func openLoopback(device *musicCOM) (*loopbackAudio, error) {
	var client *musicCOM
	hr, _, _ := syscall.SyscallN(device.vtable[3], uintptr(unsafe.Pointer(device)),
		uintptr(unsafe.Pointer(&audioClientIID)), 1, 0, uintptr(unsafe.Pointer(&client)))
	if err := audioHRESULT("activate playback client", hr); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			client.release()
		}
	}()
	var format *byte
	hr, _, _ = syscall.SyscallN(client.vtable[8], uintptr(unsafe.Pointer(client)), uintptr(unsafe.Pointer(&format)))
	if err := audioHRESULT("get playback mix format", hr); err != nil {
		return nil, err
	}
	defer audioFree.Call(uintptr(unsafe.Pointer(format)))
	if format == nil {
		return nil, fmt.Errorf("missing playback mix format")
	}
	n := 18
	base := unsafe.Slice(format, n)
	if base[0] == 0xfe && base[1] == 0xff && int(base[16])+256*int(base[17]) >= 22 {
		n = 40
	}
	pcm, supported := parseMusicPCM(unsafe.Slice(format, n))
	if !supported {
		return nil, fmt.Errorf("unsupported playback mix format")
	}
	const loopback = 0x00020000
	// Shared loopback, a modest 100 ms buffer, no separate session GUID.
	// The application ships only for x64 and ARM64, where each REFERENCE_TIME
	// argument is one pointer-width slot.
	hr, _, _ = syscall.SyscallN(client.vtable[3], uintptr(unsafe.Pointer(client)), 0, loopback,
		1_000_000, 0, uintptr(unsafe.Pointer(format)), 0)
	if err := audioHRESULT("initialize playback loopback", hr); err != nil {
		return nil, err
	}
	var capture *musicCOM
	hr, _, _ = syscall.SyscallN(client.vtable[14], uintptr(unsafe.Pointer(client)),
		uintptr(unsafe.Pointer(&audioCaptureIID)), uintptr(unsafe.Pointer(&capture)))
	if err := audioHRESULT("get audio capture interface", hr); err != nil {
		return nil, err
	}
	hr, _, _ = syscall.SyscallN(client.vtable[10], uintptr(unsafe.Pointer(client)))
	if err := audioHRESULT("start playback loopback", hr); err != nil {
		capture.release()
		return nil, err
	}
	var frequency int64
	audioFrequency.Call(uintptr(unsafe.Pointer(&frequency)))
	ok = true
	return &loopbackAudio{client: client, capture: capture, analyzer: newMusicAnalyzer(pcm), frequency: frequency}, nil
}

func (s *loopbackAudio) close() {
	syscall.SyscallN(s.client.vtable[11], uintptr(unsafe.Pointer(s.client)))
	s.capture.release()
	s.client.release()
}

func (s *loopbackAudio) read(report func(musicBeat)) error {
	c := s.capture
	for i := 0; i < 32; i++ { // A device cannot starve the stop/request path.
		var available, frames, flags uint32
		hr, _, _ := syscall.SyscallN(c.vtable[5], uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&available)))
		if err := audioHRESULT("get audio packet size", hr); err != nil || available == 0 {
			return err
		}
		var data *byte
		var stamp uint64 // GetBuffer converts QPC to 100 ns units.
		hr, _, _ = syscall.SyscallN(c.vtable[3], uintptr(unsafe.Pointer(c)),
			uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)),
			uintptr(unsafe.Pointer(&flags)), 0, uintptr(unsafe.Pointer(&stamp)))
		if err := audioHRESULT("get audio packet", hr); err != nil {
			return err
		}
		if frames == 0 {
			return nil // AUDCLNT_S_BUFFER_EMPTY does not have a packet to release.
		}
		silent := flags&2 != 0
		var packet []byte
		valid := frames <= uint32(s.analyzer.f.rate*2) && (silent || data != nil)
		if valid {
			if !silent {
				packet = unsafe.Slice(data, int(frames)*s.analyzer.f.stride)
			}
			if flags&1 != 0 {
				s.analyzer = newMusicAnalyzer(s.analyzer.f)
				s.detector = musicDetector{}
			}
			now := time.Now()
			rate := time.Duration(s.analyzer.f.rate)
			start := now.Add(-time.Duration(frames) * time.Second / rate)
			if flags&4 == 0 && s.frequency > 0 && stamp > 0 {
				var q int64
				if r, _, _ := audioCounter.Call(uintptr(unsafe.Pointer(&q))); r != 0 {
					us100 := (q/s.frequency)*10_000_000 + (q%s.frequency)*10_000_000/s.frequency
					delta := us100 - int64(stamp)
					if delta >= 0 && delta < 20_000_000 {
						start = now.Add(-time.Duration(delta) * 100)
					}
				}
			}
			s.analyzer.accept(packet, int(frames), silent, func(index int, rms, bass float64) {
				at := start.Add(time.Duration(index) * time.Second / rate)
				if at.After(now) {
					at = now
				}
				if b := s.detector.observe(at, rms, bass); !b.at.IsZero() {
					report(b)
				}
			})
		}
		hr, _, _ = syscall.SyscallN(c.vtable[4], uintptr(unsafe.Pointer(c)), uintptr(frames))
		if err := audioHRESULT("release audio packet", hr); err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("invalid audio packet")
		}
	}
	return nil
}

type musicConnection uint8

const (
	musicConnecting musicConnection = iota
	musicListening
	musicUnavailable
)

type musicSignal struct {
	connection musicConnection
	beat       musicBeat
}

type musicWorker struct {
	latest   atomic.Pointer[musicSignal]
	stop     chan struct{}
	done     chan struct{}
	stopping bool // Only touched by the GUI thread.
}

func startMusicWorker() *musicWorker {
	w := &musicWorker{stop: make(chan struct{}), done: make(chan struct{})}
	go w.run()
	return w
}

func (w *musicWorker) cancel() {
	if !w.stopping {
		close(w.stop)
		w.stopping = true
	}
}

func (w *musicWorker) emit(state musicConnection, b musicBeat) {
	w.latest.Store(&musicSignal{connection: state, beat: b})
}

func (w *musicWorker) run() {
	defer close(w.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := audioInit.Call(0, 0) // COINIT_MULTITHREADED.
	if audioHRESULT("initialize audio COM", hr) != nil {
		w.emit(musicUnavailable, musicBeat{})
		return
	}
	defer audioUninit.Call()
	e, err := audioEnum()
	if err != nil {
		w.emit(musicUnavailable, musicBeat{})
		return
	}
	defer e.release()
	timer := time.NewTimer(0)
	defer timer.Stop()
	var stream *loopbackAudio
	var endpoint string
	var nextProbe time.Time
	defer func() {
		if stream != nil {
			stream.close()
		}
	}()
	disconnect := func() {
		if stream != nil {
			stream.close()
			stream = nil
		}
		endpoint = ""
	}
	for {
		select {
		case <-w.stop:
			return
		case <-timer.C:
			select {
			case <-w.stop:
				return
			default:
			}
			if now := time.Now(); !now.Before(nextProbe) {
				nextProbe = now.Add(time.Second)
				device, id, err := audioOutput(e)
				if err == nil {
					if id != endpoint || stream == nil {
						disconnect()
						if stream, err = openLoopback(device); err == nil {
							endpoint = id
							w.emit(musicListening, musicBeat{})
						}
					}
					device.release()
				}
				if err != nil {
					disconnect()
					w.emit(musicUnavailable, musicBeat{})
				}
			}
			if stream != nil {
				if err := stream.read(func(b musicBeat) { w.emit(musicListening, b) }); err != nil {
					disconnect()
					w.emit(musicUnavailable, musicBeat{})
				}
			}
			if stream != nil {
				timer.Reset(12 * time.Millisecond)
			} else {
				timer.Reset(max(15*time.Millisecond, time.Until(nextProbe)))
			}
		}
	}
}
