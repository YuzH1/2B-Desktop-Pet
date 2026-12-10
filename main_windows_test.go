//go:build windows

package main

import (
	"bytes"
	"math"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// Run ONLY with a private Windows-compatible display. The test drives the
// test display's actual system pointer and restores its original position.
func TestNativeWindowsOverlay(t *testing.T) {
	if os.Getenv("TWO_B_ISOLATED_WINDOWS_SMOKE") != "1" {
		t.Skip("requires an isolated Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	setPos := user32.NewProc("SetCursorPos")
	windowRect := user32.NewProc("GetWindowRect")
	visible := user32.NewProc("IsWindowVisible")
	old, ok := pointer()
	if !ok {
		t.Fatal("private smoke-test display has no pointer")
	}
	defer setPos.Call(uintptr(old.x), uintptr(old.y))
	a, err := startDesktop()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if v, _, _ := visible.Call(a.hwnd); v == 0 {
		t.Fatal("the layered window is not visible")
	}
	work := workArea(old)
	a.where = point{(work.left+work.right)/2 - 72, (work.top+work.bottom)/2 - 78}
	a.clampToWorkArea()
	now := time.Now()
	if err := a.draw(now, true); err != nil {
		t.Fatal(err)
	}
	var actual rect
	yes, _, _ := windowRect.Call(a.hwnd, uintptr(unsafe.Pointer(&actual)))
	if yes == 0 || actual.left != a.where.x || actual.top != a.where.y ||
		actual.right-actual.left != int32(a.area.image.width) {
		t.Fatalf("logical / layered position mismatch: %+v / %+v", a.where, actual)
	}
	c := a.center()
	for dir := 0; dir < steps; dir++ {
		angle := float64(dir) * directionStep
		moveTo := point{c.x + int32(math.Round(120*math.Sin(angle))), c.y - int32(math.Round(120*math.Cos(angle)))}
		var after point
		var matched bool
		for attempt := 0; attempt < 3 && !matched; attempt++ {
			moved, _, _ := setPos.Call(uintptr(moveTo.x), uintptr(moveTo.y))
			if moved == 0 {
				t.Fatal("the native system cursor did not move")
			}
			var ok bool
			after, ok = pointer()
			if !ok || after != moveTo {
				continue
			}
			for j := 0; j < 22; j++ {
				now = now.Add(16 * time.Millisecond)
				if err := a.draw(now, false); err != nil {
					t.Fatal(err)
				}
			}
			// Hosted Windows runners can reassert their own cursor briefly
			// while starting a job. Re-establish the input rather than
			// comparing a pose drawn for an OS-moved pointer.
			after, ok = pointer()
			matched = ok && after == moveTo && a.drawn.sameSprite(gazePose(dir))
		}
		if !matched {
			t.Errorf("system cursor %+v selected %+v, wanted direction %d at %+v", after, a.drawn, dir, moveTo)
		}
	}
	held := a.drawn
	animated := false
	for j := 0; j < 320; j++ {
		now = now.Add(16 * time.Millisecond)
		if err := a.draw(now, false); err != nil {
			t.Fatal(err)
		}
		if !a.drawn.sameSprite(held) {
			t.Fatalf("standing still should not stop looking at that direction: %+v", a.drawn)
		}
		animated = animated || a.drawn != held
	}
	if !animated {
		t.Fatal("the Windows overlay did not keep animating for the fixed cursor")
	}
	// Exercise the real pointer, render buffer, and transparent window
	// using a simulated clock so the hosted display needn't wait 12 s.
	nearX, farX := c.x+72, work.right-2
	if c.x-work.left > farX-c.x {
		farX = work.left + 1
	}
	if math.Abs(float64(farX-c.x)) >= float64(a.area.image.width)*1.6 {
		pointFrames := func(x int32, count int) {
			t.Helper()
			for j := 0; j < count; j++ {
				// Reassert the cursor on the isolated VM in case its display
				// switched during startup, then read it through draw().
				moved, _, _ := setPos.Call(uintptr(x), uintptr(c.y))
				if moved == 0 {
					t.Fatal("the native cursor could not be positioned for a nap")
				}
				now = now.Add(16 * time.Millisecond)
				if err := a.draw(now, false); err != nil {
					t.Fatal(err)
				}
			}
		}
		pointFrames(farX, 840)
		if a.anim.doze.depth != 1 || a.drawn.row != 0 || a.drawn.breathQ > lifeOffset(-12) || a.drawn.reaction.kind != noReaction {
			t.Fatalf("the native overlay did not show the quiet nap: %+v", a.drawn)
		}
		pointFrames(nearX, 20)
		if a.anim.doze.depth != 0 || !a.drawn.sameSprite(gazePose(8)) {
			t.Fatalf("re-approaching the desktop pet did not wake it: %+v", a.drawn)
		}
	} else {
		t.Log("isolated display had no room outside the nap radius; the portable motion tests still cover it")
	}
	// The actual layered Pod window must animate without any additional
	// pointer input and must not resize or move the independent 2B window.
	a.pod = now
	firstTime := now.Add(1100 * time.Millisecond)
	if err := a.draw(firstTime, false); err != nil {
		t.Fatal(err)
	}
	pod := &a.companion
	if !pod.visible || pod.hwnd == 0 || pod.hwnd == a.hwnd || pod.h < 59 {
		t.Fatalf("a separate full-size Pod layer was not shown: %+v", pod)
	}
	getStyle := user32.NewProc("GetWindowLongPtrW")
	style, _, _ := getStyle.Call(pod.hwnd, ^uintptr(19)) // GWL_EXSTYLE = -20
	if style&0x00000020 == 0 || style&0x08000000 == 0 {
		t.Fatal("Pod window must neither capture clicks nor activate")
	}
	wantPet := actual
	var actualPod rect
	if yes, _, _ := windowRect.Call(pod.hwnd, uintptr(unsafe.Pointer(&actualPod))); yes == 0 {
		t.Fatal("could not read Pod position")
	}
	if actualPod.left < wantPet.right && actualPod.right > wantPet.left &&
		actualPod.top < wantPet.bottom && actualPod.bottom > wantPet.top {
		t.Fatalf("Pod overlaps 2B: %+v versus %+v", actualPod, wantPet)
	}
	buffer := unsafe.Slice((*byte)(pod.dib.memory), pod.w*pod.h*4)
	before := bytes.Clone(buffer)
	phase := podPhase(pod.lastTick)
	if err := a.draw(firstTime.Add(432*time.Millisecond), false); err != nil {
		t.Fatal(err)
	}
	if !pod.visible || podPhase(pod.lastTick) == phase || bytes.Equal(buffer, before) {
		t.Fatal("summoned Pod failed to reach a new rendered phase while the mouse was still")
	}
	yes, _, _ = windowRect.Call(a.hwnd, uintptr(unsafe.Pointer(&actual)))
	if yes == 0 || actual != wantPet {
		t.Fatalf("summoning Pod moved or resized 2B: %+v vs %+v", actual, wantPet)
	}
	now = firstTime.Add(432 * time.Millisecond)
	a.pod = time.Time{}
	if err := a.draw(now, false); err != nil || pod.visible {
		t.Fatal("dismissed Pod should hide its own window")
	}

	a.changeSize(96)
	if a.area.image.width != 96 || a.err != nil {
		t.Fatalf("native resize failed: %v", a.err)
	}
	a.jump = now
	if err := a.draw(now.Add(100*time.Millisecond), false); err != nil || a.drawn.row != 4 {
		t.Fatalf("native jump render failed: %v, pose %+v", err, a.drawn)
	}
	if mainTimer := frameTimer(); mainTimer != 0 {
		cancelTimer.Call(mainTimer)
		closeHandle.Call(mainTimer)
	}
}

// Exercise real layered windows and menu commands, using controlled
// fullscreen observations and clock advance rather than a real 25-min wait.
func TestNativeDesktopExtras(t *testing.T) {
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
	var simulatedFullscreen uintptr
	a.fullscreen.probe = func(uintptr, point) uintptr { return simulatedFullscreen }
	now := time.Now()
	current := func() {
		t.Helper()
		if err := a.draw(now, false); err != nil {
			t.Fatal(err)
		}
	}
	advance := func(d time.Duration) {
		t.Helper()
		end := now.Add(d)
		for now.Before(end) {
			now = now.Add(min(16*time.Millisecond, end.Sub(now)))
			current()
		}
	}
	visible := func(h uintptr) bool {
		yes, _, _ := petWindowVisible.Call(h)
		return yes != 0
	}
	current()
	where := a.where
	a.menuCommand(menuCandy, a.center(), now)
	a.menuCommand(menuFocusStart, a.center(), now)
	started := now
	advance(1700 * time.Millisecond)
	if !a.drawn.candy.active || !visible(a.hwnd) || !visible(a.companion.hwnd) || !a.focus.active() {
		t.Fatal("the explicit candy and focus menu commands did not start")
	}
	simulatedFullscreen = 1
	advance(500 * time.Millisecond)
	if !a.fullscreenHidden || visible(a.hwnd) || visible(a.companion.hwnd) || !a.candyStarted.IsZero() {
		t.Fatal("2B and Pod must both hide, cancelling the interrupted candy animation")
	}
	now = started.Add(focusDuration + time.Second)
	current()
	if a.focus.active() || !a.focusDone || !a.focusCue.IsZero() {
		t.Fatal("focus should complete in fullscreen without queuing a visual cue")
	}
	simulatedFullscreen = 0
	advance(500 * time.Millisecond)
	if !visible(a.hwnd) || visible(a.companion.hwnd) || a.where != where || a.drawn.candy.active {
		t.Fatal("leaving fullscreen must restore 2B in place without replaying old actions")
	}

	a.menuCommand(menuFocusStart, a.center(), now)
	end := now.Add(focusDuration)
	now = end
	current()
	advance(300 * time.Millisecond)
	if !visible(a.companion.hwnd) || !a.companion.lastCueOnly || a.companion.lastCue == 0 || !a.focusDone {
		t.Fatal("the visible timer completion must give Pod one silent pulse")
	}
	advance(focusCueTime)
	if visible(a.companion.hwnd) {
		t.Fatal("the Pod pulse must end, without joining the regular flight")
	}
	a.menuCommand(menuFocusStart, a.center(), now)
	a.menuCommand(menuFocusStop, a.center(), now)
	now = now.Add(focusDuration + time.Second)
	current()
	if a.focusDone || !a.focusCue.IsZero() || visible(a.companion.hwnd) {
		t.Fatal("cancelled focus must not light up Pod")
	}
}
