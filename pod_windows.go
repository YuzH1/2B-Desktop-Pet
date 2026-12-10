//go:build windows

package main

import (
	"fmt"
	"math"
	"time"
	"unsafe"
)

var podWindowClass = wide("STATIC")
var podWindowTitle = wide("2B Desktop Pet · Pod 042")

type podWindow struct {
	hwnd              uintptr
	dib               *surface
	w, h              int
	side              podSide
	visible           bool
	lastTick          uint16
	lastCue           uint8
	lastCueOnly       bool
	lastPet, lastWork podRect
}

func (w *podWindow) hide() {
	if w.hwnd != 0 && w.visible {
		hideLayerWindow(w.hwnd)
		w.visible = false
	}
	w.lastTick = 0
	w.lastCue = 0
	w.lastCueOnly = false
	w.side = podNoSide
}

func (w *podWindow) close() {
	if w.hwnd != 0 {
		destroyWindow.Call(w.hwnd)
	}
	if w.dib != nil {
		w.dib.close()
	}
	*w = podWindow{}
}

func (w *podWindow) ensure(owner, instance uintptr, width, height int) error {
	if w.hwnd != 0 && width == w.w && height == w.h {
		return nil
	}
	w.close()
	dib, err := newLayerSurface(width, height)
	if err != nil {
		return err
	}
	// The system window class and these extended styles make Pod an owned,
	// click-through window. It never joins the taskbar or receives 2B input.
	const exNoActivate = 0x08000000
	const exLayered = 0x00080000
	const exTransparent = 0x00000020
	const exTool = 0x00000080
	const exTopmost = 0x00000008
	const wsPopup = 0x80000000
	hwnd, _, err := createWindow.Call(
		exNoActivate|exLayered|exTransparent|exTool|exTopmost, uintptr(unsafe.Pointer(podWindowClass)),
		uintptr(unsafe.Pointer(podWindowTitle)), wsPopup, 0, 0, uintptr(width), uintptr(height),
		owner, 0, instance, 0,
	)
	if hwnd == 0 {
		dib.close()
		return fmt.Errorf("open Pod window: %w", err)
	}
	*w = podWindow{hwnd: hwnd, dib: dib, w: width, h: height}
	return nil
}

func (a *desktopApp) drawPodWindow(center point, tick uint16, cue uint8) {
	w := &a.companion
	if tick == 0 && cue == 0 {
		w.hide()
		return
	}
	cueOnly := tick == 0
	if cueOnly {
		// A quiet, stationary appearance for completion, not a five-second
		// flight. The same single PNG pose fades with the one light cue.
		tick = 1 + uint16((podTime/2)/podInterval)
	}
	bank := a.area.image
	img := bank.pod[podPhase(tick)]
	native := workArea(center)
	work := podRect{int(native.left), int(native.top), int(native.right), int(native.bottom)}
	pet := podRect{int(a.where.x), int(a.where.y), int(a.where.x) + bank.width, int(a.where.y) + bank.height}
	if w.visible && w.lastTick == tick && w.lastCue == cue && w.lastCueOnly == cueOnly && w.lastPet == pet && w.lastWork == work {
		return
	}
	where, ok := placePod(work, pet, img.width, img.height, tick, w.side)
	if cueOnly {
		where.opacity = (where.opacity*int(cue) + 127) / 255
	}
	if !ok || where.opacity == 0 {
		w.hide()
		return
	}
	if err := w.ensure(a.hwnd, a.instance, img.width, img.height); err != nil {
		a.failPod(cueOnly || cue != 0)
		return
	}
	x, y := math.Floor(where.x), math.Floor(where.y)
	dst := unsafe.Slice((*byte)(w.dib.memory), img.width*img.height*4)
	paintPodWindow(dst, img, where.x-x, where.y-y, where.opacity)
	if cue != 0 {
		lightFocusPod(dst, cue)
	}
	location := point{int32(x), int32(y)}
	dim := size{int32(img.width), int32(img.height)}
	origin := point{}
	alpha := blendFunction{0, 0, 255, 1}
	yes, _, _ := updateLayer.Call(w.hwnd, 0, uintptr(unsafe.Pointer(&location)), uintptr(unsafe.Pointer(&dim)), w.dib.dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&alpha)), 2)
	if yes == 0 {
		a.failPod(cueOnly || cue != 0)
		return
	}
	if !w.visible {
		showWindow.Call(w.hwnd, 4) // SW_SHOWNOACTIVATE
		w.visible = true
	}
	w.lastTick, w.lastPet, w.lastWork, w.side = tick, pet, work, where.side
	w.lastCue, w.lastCueOnly = cue, cueOnly
}

func (a *desktopApp) failPod(quiet bool) {
	a.companion.close()
	a.pod = time.Time{}
	a.focusCue = time.Time{}
	a.cancelCandy()
	if !quiet {
		a.updateDialog("Pod 暂时无法显示，2B 不受影响。", 0x30)
	}
}
