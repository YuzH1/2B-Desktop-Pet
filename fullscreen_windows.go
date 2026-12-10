//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	fullscreenForeground = user32.NewProc("GetForegroundWindow")
	fullscreenDesktop    = user32.NewProc("GetDesktopWindow")
	fullscreenShell      = user32.NewProc("GetShellWindow")
	fullscreenAncestor   = user32.NewProc("GetAncestor")
	fullscreenClass      = user32.NewProc("GetClassNameW")
	fullscreenIconic     = user32.NewProc("IsIconic")
	fullscreenZoomed     = user32.NewProc("IsZoomed")
	fullscreenStyle      = user32.NewProc("GetWindowLongPtrW")
	fullscreenRect       = user32.NewProc("GetWindowRect")
	fullscreenDPIContext = user32.NewProc("GetThreadDpiAwarenessContext")
	fullscreenDPILevel   = user32.NewProc("GetAwarenessFromDpiAwarenessContext")
	fullscreenDWM        = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

type fullscreenGuard struct {
	gate  fullscreenGate
	probe func(owner uintptr, petCenter point) uintptr // native when nil; deterministic isolated overlay tests
}

func (g *fullscreenGuard) hidden(owner uintptr, petCenter point, now time.Time) bool {
	return g.gate.poll(now, func() uintptr {
		if g.probe != nil {
			return g.probe(owner, petCenter)
		}
		hwnd, _, _ := fullscreenForeground.Call()
		return fullscreenForWindow(hwnd, owner, petCenter)
	})
}

func fullscreenForWindow(hwnd, owner uintptr, center point) uintptr {
	const (
		gaRootOwner  = 3
		wsCaption    = 0x00c00000
		wsThickFrame = 0x00040000
		gwStyle      = ^uintptr(15) // GWL_STYLE = -16
		dwmCloaked   = 14
	)
	if hwnd == 0 || hwnd == owner {
		return 0
	}
	root, _, _ := fullscreenAncestor.Call(hwnd, gaRootOwner)
	if owner != 0 && root == owner {
		return 0 // a 2B-owned dialog or Pod
	}
	desktop, _, _ := fullscreenDesktop.Call()
	shell, _, _ := fullscreenShell.Call()
	if hwnd == desktop || hwnd == shell || (root != 0 && (root == desktop || root == shell)) {
		return 0
	}
	var name [128]uint16
	n, _, _ := fullscreenClass.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if n == 0 || n >= uintptr(len(name)) {
		return 0
	}
	switch strings.ToLower(syscall.UTF16ToString(name[:n])) {
	case "twobdesktoppetwindow", "progman", "workerw", "shell_traywnd", "shell_secondarytraywnd",
		"multitaskingviewframe", "taskswitcherwnd":
		return 0
	}
	visible, _, _ := petWindowVisible.Call(hwnd)
	if visible == 0 {
		return 0
	}
	minimized, _, _ := fullscreenIconic.Call(hwnd)
	maximized, _, _ := fullscreenZoomed.Call(hwnd)
	style, _, _ := fullscreenStyle.Call(hwnd, gwStyle)
	sample := fullscreenSample{visible: true, minimized: minimized != 0, maximized: maximized != 0,
		caption: style&wsCaption == wsCaption, resizeFrame: style&wsThickFrame != 0}
	if !sample.eligible() {
		return 0
	}
	if fullscreenDWM.Find() == nil {
		var cloaked uint32
		hr, _, _ := fullscreenDWM.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
		if int32(hr) >= 0 && cloaked != 0 {
			return 0 // e.g. an app on another virtual desktop
		}
	}
	window, ok := visibleFullscreenRect(hwnd)
	if !ok {
		return 0
	}
	monitor, ok := fullscreenMonitorRect(center)
	if !ok {
		return 0
	}
	sample.frame, sample.monitor = fullscreenFrame(window), fullscreenFrame(monitor)
	if sample.coversMonitor() {
		return hwnd
	}
	return 0
}

func visibleFullscreenRect(hwnd uintptr) (rect, bool) {
	const (
		dwmExtendedFrameBounds = 9
		perMonitorAware        = 2
	)
	var result rect
	// The DWM frame omits invisible resize borders. It always uses
	// physical pixels; only combine it with other per-monitor-aware
	// coordinates when that is also the effective awareness on this thread.
	if fullscreenDWM.Find() == nil && fullscreenDPIContext.Find() == nil && fullscreenDPILevel.Find() == nil {
		ctx, _, _ := fullscreenDPIContext.Call()
		level, _, _ := fullscreenDPILevel.Call(ctx)
		if int32(level) == perMonitorAware {
			hr, _, _ := fullscreenDWM.Call(hwnd, dwmExtendedFrameBounds, uintptr(unsafe.Pointer(&result)), unsafe.Sizeof(result))
			if int32(hr) >= 0 && fullscreenFrame(result).valid() {
				return result, true
			}
		}
	}
	ok, _, _ := fullscreenRect.Call(hwnd, uintptr(unsafe.Pointer(&result)))
	return result, ok != 0 && fullscreenFrame(result).valid()
}

func fullscreenMonitorRect(center point) (rect, bool) {
	xy := uintptr(uint64(uint32(center.x)) | uint64(uint32(center.y))<<32)
	h, _, _ := monitorFromPoint.Call(xy, 2) // MONITOR_DEFAULTTONEAREST
	if h == 0 {
		return rect{}, false
	}
	var data monitorData
	data.bytes = uint32(unsafe.Sizeof(data))
	ok, _, _ := monitorInfo.Call(h, uintptr(unsafe.Pointer(&data)))
	return data.frame, ok != 0 && fullscreenFrame(data.frame).valid()
}
