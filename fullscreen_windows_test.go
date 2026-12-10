//go:build windows

package main

import (
	"os"
	"runtime"
	"testing"
	"unsafe"
)

// Only the isolated test desktop gets visible native fixtures. They never
// activate or move the system cursor; inject the HWND into the classifier.
func TestNativeFullscreenClassification(t *testing.T) {
	if os.Getenv("TWO_B_ISOLATED_WINDOWS_SMOKE") != "1" {
		t.Skip("requires an isolated Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if setProcessDPI.Find() == nil {
		setProcessDPI.Call(^uintptr(3))
	}
	m, ok := fullscreenMonitorRect(point{})
	if !ok {
		t.Fatal("no usable test monitor")
	}
	center := point{m.left + (m.right-m.left)/2, m.top + (m.bottom-m.top)/2}
	instance, _, _ := getInstance.Call(0)
	const popup = 0x80000000
	const caption = 0x00c00000
	const noActivate = 0x08000000
	var fixtures []uintptr
	defer func() {
		for i := len(fixtures) - 1; i >= 0; i-- {
			destroyWindow.Call(fixtures[i])
		}
	}()
	window := func(style uintptr, area rect, owner uintptr, show bool) uintptr {
		t.Helper()
		class, title := wide("STATIC"), wide("2B fullscreen test fixture")
		h, _, err := createWindow.Call(noActivate, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), style,
			uintptr(area.left), uintptr(area.top), uintptr(area.right-area.left), uintptr(area.bottom-area.top),
			owner, 0, instance, 0)
		if h == 0 {
			t.Fatalf("could not create fullscreen fixture: %v", err)
		}
		fixtures = append(fixtures, h)
		if show {
			showWindow.Call(h, 4) // SW_SHOWNOACTIVATE
		}
		return h
	}
	full := window(popup, m, 0, true)
	if fullscreenForWindow(full, 0, center) != full {
		t.Fatal("a visible, screen-sized borderless window was not fullscreen")
	}
	if fullscreenForWindow(full, full, center) != 0 {
		t.Fatal("the pet's own foreground was treated as fullscreen")
	}
	owned := window(popup, m, full, true)
	if fullscreenForWindow(owned, full, center) != 0 {
		t.Fatal("an owned popup was not excluded")
	}
	normal := window(popup|caption, m, 0, true)
	if fullscreenForWindow(normal, 0, center) != 0 {
		t.Fatal("a normal captioned window was treated as fullscreen")
	}
	hidden := window(popup, m, 0, false)
	if fullscreenForWindow(hidden, 0, center) != 0 {
		t.Fatal("a hidden window was not excluded")
	}
	short := window(popup, rect{m.left, m.top, m.right, m.bottom - 32}, 0, true)
	if fullscreenForWindow(short, 0, center) != 0 {
		t.Fatal("a window leaving a 32 px edge was treated as fullscreen")
	}
}
