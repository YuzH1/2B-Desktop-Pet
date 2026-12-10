//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	registerClass    = user32.NewProc("RegisterClassExW")
	unregisterClass  = user32.NewProc("UnregisterClassW")
	createWindow     = user32.NewProc("CreateWindowExW")
	findWindow       = user32.NewProc("FindWindowW")
	defWindow        = user32.NewProc("DefWindowProcW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	updateLayer      = user32.NewProc("UpdateLayeredWindow")
	showWindow       = user32.NewProc("ShowWindow")
	setWindowPos     = user32.NewProc("SetWindowPos")
	messageBox       = user32.NewProc("MessageBoxW")
	loadCursor       = user32.NewProc("LoadCursorW")
	getCursor        = user32.NewProc("GetCursorPos")
	getCapture       = user32.NewProc("GetCapture")
	setCapture       = user32.NewProc("SetCapture")
	releaseCapture   = user32.NewProc("ReleaseCapture")
	peekMessage      = user32.NewProc("PeekMessageW")
	translateMsg     = user32.NewProc("TranslateMessage")
	dispatchMsg      = user32.NewProc("DispatchMessageW")
	postQuit         = user32.NewProc("PostQuitMessage")
	postMessage      = user32.NewProc("PostMessageW")
	waitInput        = user32.NewProc("MsgWaitForMultipleObjectsEx")
	setWindowTimer   = user32.NewProc("SetTimer")
	killWindowTimer  = user32.NewProc("KillTimer")
	monitorFromPoint = user32.NewProc("MonitorFromPoint")
	monitorInfo      = user32.NewProc("GetMonitorInfoW")
	systemMetrics    = user32.NewProc("GetSystemMetrics")
	setProcessDPI    = user32.NewProc("SetProcessDpiAwarenessContext")
	createPop        = user32.NewProc("CreatePopupMenu")
	appendMenu       = user32.NewProc("AppendMenuW")
	trackMenu        = user32.NewProc("TrackPopupMenuEx")
	destroyMenu      = user32.NewProc("DestroyMenu")
	foreground       = user32.NewProc("SetForegroundWindow")

	getInstance  = kernel32.NewProc("GetModuleHandleW")
	createTimer  = kernel32.NewProc("CreateWaitableTimerExW")
	setTimer     = kernel32.NewProc("SetWaitableTimer")
	cancelTimer  = kernel32.NewProc("CancelWaitableTimer")
	closeHandle  = kernel32.NewProc("CloseHandle")
	createDC     = gdi32.NewProc("CreateCompatibleDC")
	deleteDC     = gdi32.NewProc("DeleteDC")
	createDIB    = gdi32.NewProc("CreateDIBSection")
	selectObject = gdi32.NewProc("SelectObject")
	deleteObject = gdi32.NewProc("DeleteObject")
)

const (
	wmNull     = 0x0000
	wmDestroy  = 0x0002
	wmClose    = 0x0010
	wmQuit     = 0x0012
	wmErase    = 0x0014
	wmMouseAct = 0x0021
	wmCancel   = 0x001F
	wmDisplay  = 0x007E
	wmTimer    = 0x0113
	wmMove     = 0x0200
	wmDown     = 0x0201
	wmUp       = 0x0202
	wmDouble   = 0x0203
	wmRightUp  = 0x0205
	wmCapture  = 0x0215
)

var className = wide("TwoBDesktopPetWindow")
var windowTitle = wide("2B Desktop Pet")
var currentApp *desktopApp
var windowCallback = syscall.NewCallback(windowProc)

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }
type size struct{ w, h int32 }

type winClass struct {
	bytes, style uint32
	callback     uintptr
	classExtra   int32
	windowExtra  int32
	instance     uintptr
	icon         uintptr
	cursor       uintptr
	background   uintptr
	menu         *uint16
	name         *uint16
	smallIcon    uintptr
}

type winMessage struct {
	hwnd           uintptr
	message        uint32
	wparam, lparam uintptr
	time           uint32
	cursor         point
	private        uint32
}

type monitorData struct {
	bytes       uint32
	frame, work rect
	flags       uint32
}

type dibInfo struct {
	bytes        uint32
	w, h         int32
	planes, bits uint16
	compression  uint32
	imageBytes   uint32
	x, y         int32
	colors       uint32
	important    uint32
	paletteColor uint32
}

type blendFunction struct {
	operation, flags, alpha, alphaFormat byte
}

type surface struct {
	dc, bmp, old uintptr
	memory       unsafe.Pointer
	image        *bank
}

func newSurface(width int) (*surface, error) {
	b, err := newBank(width)
	if err != nil {
		return nil, err
	}
	s, err := newLayerSurface(b.width, b.height)
	if err != nil {
		return nil, err
	}
	s.image = b
	return s, nil
}

func newLayerSurface(width, height int) (*surface, error) {
	s := &surface{}
	var err error
	s.dc, _, err = createDC.Call(0)
	if s.dc == 0 {
		return nil, fmt.Errorf("create drawing surface: %w", err)
	}
	info := dibInfo{bytes: 40, w: int32(width), h: -int32(height), planes: 1, bits: 32}
	s.bmp, _, err = createDIB.Call(s.dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&s.memory)), 0, 0)
	if s.bmp == 0 || s.memory == nil {
		s.close()
		return nil, fmt.Errorf("create bitmap: %w", err)
	}
	s.old, _, err = selectObject.Call(s.dc, s.bmp)
	if s.old == 0 || s.old == ^uintptr(0) {
		s.old = 0
		s.close()
		return nil, fmt.Errorf("select bitmap: %w", err)
	}
	return s, nil
}

func (s *surface) close() {
	if s.old != 0 {
		selectObject.Call(s.dc, s.old)
	}
	if s.bmp != 0 {
		deleteObject.Call(s.bmp)
	}
	if s.dc != 0 {
		deleteDC.Call(s.dc)
	}
	s.dc, s.bmp, s.old, s.memory = 0, 0, 0, nil
}

func pointer() (point, bool) {
	var p point
	ok, _, _ := getCursor.Call(uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func workArea(p point) rect {
	xy := uintptr(uint64(uint32(p.x)) | uint64(uint32(p.y))<<32)
	h, _, _ := monitorFromPoint.Call(xy, 2)
	var m monitorData
	m.bytes = uint32(unsafe.Sizeof(m))
	ok, _, _ := monitorInfo.Call(h, uintptr(unsafe.Pointer(&m)))
	if ok != 0 {
		return m.work
	}
	w, _, _ := systemMetrics.Call(0)
	hh, _, _ := systemMetrics.Call(1)
	if w == 0 || hh == 0 {
		return rect{0, 0, 1024, 768}
	}
	return rect{0, 0, int32(w), int32(hh)}
}

type desktopApp struct {
	updater              updateControls
	incoming             *incomingHandoff
	preferencesPath      string
	lastPreferences      desktopPreferences
	preferencesReady     bool
	hwnd, instance       uintptr
	area                 *surface
	where                point
	painting             bool
	anim                 animator
	follow               followMode
	press                leftPress
	grab                 point
	mouseLast            point
	runRow               int
	start, last          time.Time
	jump, tap, run, move time.Time
	companion            podWindow
	pod                  time.Time
	candyStarted         time.Time
	candySide            podSide
	focus                focusTimer
	music                musicControl
	focusCue             time.Time
	focusDone            bool
	fullscreen           fullscreenGuard
	fullscreenHidden     bool
	shown                bool
	pendingNotice        string
	drawn                pose
	drawnAt              point
	hasDrawn             bool
	exited               bool
	err                  error
}

func (a *desktopApp) center() point {
	w, h := a.area.image.width, a.area.image.height
	return point{a.where.x + int32(w/2), a.where.y + int32(h*42/100)}
}

func (a *desktopApp) dock(p point) {
	r := workArea(p)
	a.where = point{r.right - int32(a.area.image.width) - 23, r.bottom - int32(a.area.image.height) - 23}
	a.clampToWorkArea()
}

func (a *desktopApp) clampToWorkArea() {
	w, h := int32(a.area.image.width), int32(a.area.image.height)
	r := workArea(point{a.where.x + w/2, a.where.y + h/2})
	a.where = point(clampPreferencePosition(preferencePoint(a.where), preferenceWorkArea(r), w, h))
}

func hideLayerWindow(hwnd uintptr) {
	const hideWithoutActivation = 0x80 | 0x10 | 0x04 | 0x02 | 0x01
	if ok, _, _ := setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, hideWithoutActivation); ok == 0 {
		showWindow.Call(hwnd, 0)
	}
}

func (a *desktopApp) draw(now time.Time, force bool) error {
	if a.painting || a.exited || a.hwnd == 0 || a.area == nil {
		return nil
	}
	a.painting = true
	defer func() { a.painting = false }()
	c := a.center()
	hidden := a.fullscreen.hidden(a.hwnd, c, now)
	a.music.sync(now, !hidden && a.incoming == nil)
	if a.focus.tick(now) {
		a.focusDone = true
		if !hidden {
			a.focusCue = now
		}
	}
	if hidden {
		if !a.fullscreenHidden {
			a.anim = animator{}
			a.pod, a.focusCue = time.Time{}, time.Time{}
			a.tap, a.jump = time.Time{}, time.Time{}
			if a.press.active {
				dragged := a.press.dragged
				a.press = leftPress{}
				if captured, _, _ := getCapture.Call(); captured == a.hwnd {
					releaseCapture.Call()
				}
				if dragged {
					a.clampToWorkArea()
					a.savePreferences()
				}
			}
			a.cancelCandy()
			a.companion.hide()
			if a.shown {
				hideLayerWindow(a.hwnd)
				a.shown = false
			}
		}
		a.fullscreenHidden, a.last = true, now
		return nil
	}
	force = force || a.fullscreenHidden || !a.shown
	a.fullscreenHidden = false
	p, ok := pointer()
	row := 0
	if a.press.dragged && now.Sub(a.move) <= 145*time.Millisecond {
		row = a.runRow
	}
	dx, dy := float64(p.x)-float64(c.x), float64(p.y)-float64(c.y)
	width := float64(a.area.image.width)
	onHead := dx >= -.29*width && dx <= .29*width && dy >= -.37*width && dy <= -.085*width
	next := a.anim.step(motionInput{
		mouseOK: ok, follow: a.follow != followOff, nearOnly: a.follow == followNearby,
		holding: a.press.active, onHead: onHead,
		dx: dx, dy: dy, size: width, started: a.start, now: now, last: a.last,
		jumpAt: a.jump, runAt: a.run, tapAt: a.tap, podAt: a.pod, runRow: row,
	})
	a.last = now
	podTick := next.pod
	next.pod = 0 // Pod ticks must never invalidate the 2B-only render cache.
	candy := candyAt(now, a.candyStarted)
	_, waving := a.anim.greet.poseAt(now)
	interrupted := a.press.active || next.row == 4 || next.reaction.kind != noReaction ||
		candy.active || waving || recently(a.anim.pat.started, now, patTime)
	if dancing, ok := a.music.frame(now, interrupted); ok {
		next = dancing
		a.anim.doze = doze{}
	}
	if f := candy; f.active && !a.press.active {
		if a.candySide == podNoSide && a.companion.visible {
			a.candySide = a.companion.side
		}
		f.side = a.candySide
		next = candyPose(pose{row: 0, col: 0}, f)
		next.candy = f
	}
	if force || !a.hasDrawn || a.drawn != next || a.drawnAt != a.where {
		w, h := a.area.image.width, a.area.image.height
		a.area.image.paint(unsafe.Slice((*byte)(a.area.memory), w*h*4), next)
		dim := size{int32(w), int32(h)}
		origin := point{}
		alpha := blendFunction{0, 0, 255, 1}
		yes, _, err := updateLayer.Call(a.hwnd, 0, uintptr(unsafe.Pointer(&a.where)), uintptr(unsafe.Pointer(&dim)), a.area.dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&alpha)), 2)
		if yes == 0 {
			return fmt.Errorf("draw 2B: %w", err)
		}
		a.drawn, a.drawnAt, a.hasDrawn = next, a.where, true
	}
	if !a.shown {
		showWindow.Call(a.hwnd, 4) // SW_SHOWNOACTIVATE, only after the new frame.
		a.shown = true
	}
	a.drawPodWindow(c, podTick, focusCueFrame(now, a.focusCue))
	return nil
}

func (a *desktopApp) tick(now time.Time) {
	if h := a.incoming; h != nil {
		if eventSet(h.commit) {
			a.incoming = nil
			a.preferencesReady = true
			a.savePreferences()
		} else if h.aborted() {
			destroyWindow.Call(a.hwnd)
			return
		}
	}
	if err := a.draw(now, false); err != nil {
		a.err = err
		destroyWindow.Call(a.hwnd)
		return
	}
	if !a.fullscreenHidden && a.pendingNotice != "" {
		notice := a.pendingNotice
		a.pendingNotice = ""
		a.updateDialog(notice, 0x30)
	}
}

func (a *desktopApp) changeSize(w int) {
	if a.area.image.width == w {
		return
	}
	next, err := newSurface(w)
	if err != nil {
		messageBox.Call(a.hwnd, uintptr(unsafe.Pointer(wide("暂时无法改变尺寸。"))), uintptr(unsafe.Pointer(windowTitle)), 0x30)
		return
	}
	old := a.area
	a.where.x += int32(old.image.width-next.image.width) / 2
	a.where.y += int32(old.image.height-next.image.height) / 2
	a.area = next
	a.clampToWorkArea()
	old.close()
	a.hasDrawn = false
	a.tick(time.Now())
	a.savePreferences()
}

const (
	menuCandy      = 16
	menuFocusStart = 17
	menuFocusStop  = 18
	menuMusic      = 19
)

// A preview identifies itself without advancing the stable update channel.
var previewLabel string

func (a *desktopApp) menu() {
	p, ok := pointer()
	if !ok {
		return
	}
	m, _, _ := createPop.Call()
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	append := func(flags, id uintptr, label string) {
		var name *uint16
		if label != "" {
			name = wide(label)
		}
		appendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(name)))
	}
	checked := func(ok bool) uintptr {
		if ok {
			return 8
		}
		return 0
	}
	append(checked(a.follow == followNearby), 1, "靠近才看")
	append(checked(a.follow == followEverywhere), 8, "一直跟随")
	append(checked(a.follow == followOff), 9, "不跟随")
	append(0x800, 0, "")
	append(0, 10, "挥挥手")
	append(0, 2, "跳一下")
	now := time.Now()
	if recently(a.pod, now, podTime) {
		append(0, 11, "收回 Pod")
	} else {
		append(0, 12, "召唤 Pod")
	}
	append(0, menuCandy, "Pod 送糖")
	append(0x800, 0, "")
	append(checked(a.music.enabled), menuMusic, "音乐律动")
	if a.music.enabled {
		append(0x3, 0, a.music.label(now))
	}
	append(0x800, 0, "")
	if a.focus.active() {
		append(0x3, 0, "专注剩余 "+focusRemainingLabel(a.focus.remaining(now)))
		append(0, menuFocusStop, "取消专注计时")
	} else {
		if a.focusDone {
			append(0x3, 0, "上次专注已完成")
		}
		append(0, menuFocusStart, "开始 25 分钟专注")
	}
	append(0x800, 0, "")
	append(checked(a.area.image.width == 96), 3, "小号")
	append(checked(a.area.image.width == 144), 4, "中号")
	append(checked(a.area.image.width == 216), 5, "大号")
	append(0, 6, "回到右下角")
	append(0x800, 0, "")
	label := appVersion
	if previewLabel == "" {
		append(0, 15, "检查更新（"+label+"）")
	} else {
		append(0x3, 0, previewLabel)
	}
	append(0, 7, "退出 2B")
	// A deliberate right click may focus this standard system menu. Normal
	// painting, movement, and window startup never activate the desktop pet.
	foreground.Call(a.hwnd)
	cmd, _, _ := trackMenu.Call(m, 0x102, uintptr(p.x), uintptr(p.y), a.hwnd, 0)
	postMessage.Call(a.hwnd, wmNull, 0, 0)
	a.menuCommand(cmd, p, time.Now())
}

func (a *desktopApp) menuCommand(cmd uintptr, p point, now time.Time) {
	switch cmd {
	case 15:
		if previewLabel == "" {
			a.checkUpdates()
		}
	case menuMusic:
		a.music.enabled = !a.music.enabled
		a.music.sync(now, !a.fullscreenHidden && a.incoming == nil)
	case 1:
		a.changeFollow(followNearby)
	case 8:
		a.changeFollow(followEverywhere)
	case 9:
		a.changeFollow(followOff)
	case 11:
		a.pod = time.Time{}
		a.cancelCandy()
	case 12:
		a.pod = now
		a.cancelCandy()
	case menuCandy:
		if !candyAt(now, a.candyStarted).active {
			a.candyStarted = now
			a.candySide = podNoSide
			a.pod = a.candyStarted
			a.tap, a.jump = time.Time{}, time.Time{}
			a.anim = animator{}
		}
	case menuFocusStart:
		a.focus.start(now)
		a.focusDone, a.focusCue = false, time.Time{}
	case menuFocusStop:
		a.focus.stop()
		a.focusDone, a.focusCue = false, time.Time{}
	case 10:
		a.cancelCandy()
		a.anim.pat.started = time.Time{}
		a.tap = time.Time{}
		a.anim.greet.wave = time.Now()
		a.anim.greet.waved = true
	case 2:
		a.startHop()
	case 3:
		a.changeSize(96)
	case 4:
		a.changeSize(144)
	case 5:
		a.changeSize(216)
	case 6:
		a.dock(p)
		a.tick(time.Now())
		a.savePreferences()
	case 7:
		destroyWindow.Call(a.hwnd)
	}
}

func (a *desktopApp) cancelCandy() {
	a.candyStarted, a.candySide = time.Time{}, podNoSide
}

func (a *desktopApp) startHop() {
	a.cancelCandy()
	a.tap = time.Time{}
	a.jump = time.Now()
	a.tick(a.jump)
}

func (a *desktopApp) dragThreshold() int32 {
	return max(3, int32(a.area.image.width/38))
}

func windowProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	a := currentApp
	if a == nil {
		r, _, _ := defWindow.Call(hwnd, msg, wparam, lparam)
		return r
	}
	switch msg {
	case wmClose:
		destroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		a.exited = true
		postQuit.Call(0)
		return 0
	case wmErase:
		return 1
	case wmMouseAct:
		return 3 // MA_NOACTIVATE: deliver the click without stealing focus.
	case wmUpdateResult:
		a.updateResult()
		return 0
	case wmDisplay, wmSettingChange:
		if a.area != nil {
			previous := a.where
			a.clampToWorkArea()
			a.tick(time.Now())
			if a.where != previous {
				a.savePreferences()
			}
		}
		return 0
	case wmTimer:
		a.tick(time.Now())
		return 0
	case wmDown:
		if p, ok := pointer(); ok {
			a.cancelCandy()
			a.grab = point{p.x - a.where.x, p.y - a.where.y}
			a.mouseLast = p
			a.press.begin(p.x, p.y)
			a.runRow = 0
			setCapture.Call(hwnd)
		}
		return 0
	case wmMove:
		if a.press.active {
			if p, ok := pointer(); ok && a.press.move(p.x, p.y, a.dragThreshold()) {
				a.tap = time.Time{}
				before := a.mouseLast
				a.mouseLast = p
				a.where = point{p.x - a.grab.x, p.y - a.grab.y}
				row := 0
				switch {
				case p.x > before.x:
					row = 1
				case p.x < before.x:
					row = 2
				}
				if row != 0 {
					if row != a.runRow || time.Since(a.move) > 145*time.Millisecond {
						a.run = time.Now()
					}
					a.runRow, a.move = row, time.Now()
				}
				a.tick(time.Now())
			}
		}
		return 0
	case wmUp, wmCancel:
		if a.press.active {
			dragged := a.press.dragged
			p, ok := pointer()
			if a.press.release(p.x, p.y, a.dragThreshold(), msg == wmUp && ok) {
				a.tap = time.Now()
			}
			if h, _, _ := getCapture.Call(); h == hwnd {
				releaseCapture.Call()
			}
			a.clampToWorkArea()
			a.tick(time.Now())
			if dragged {
				a.savePreferences()
			}
		}
		return 0
	case wmCapture:
		dragged := a.press.dragged
		a.press = leftPress{}
		if dragged {
			a.clampToWorkArea()
			a.tick(time.Now())
			a.savePreferences()
		}
		return 0
	case wmDouble:
		a.press = leftPress{}
		a.startHop()
		return 0
	case wmRightUp:
		a.menu()
		return 0
	}
	r, _, _ := defWindow.Call(hwnd, msg, wparam, lparam)
	return r
}

func startDesktop() (*desktopApp, error) {
	return createDesktop(nil)
}

func createDesktop(incoming *incomingHandoff) (*desktopApp, error) {
	const exTool = 0x00000080
	const exTop = 0x00000008
	const exLayered = 0x00080000
	const exNoActivate = 0x08000000
	if setProcessDPI.Find() == nil {
		setProcessDPI.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2.
	}
	prefsPath := desktopPreferencesPath()
	prefs, restored := readDesktopPreferences(prefsPath)
	width := defaultDesktopWidth
	if restored {
		width = prefs.Width
	}
	s, err := newSurface(width)
	if err != nil {
		return nil, err
	}
	a := &desktopApp{area: s, start: time.Now(), follow: followNearby, preferencesPath: prefsPath, incoming: incoming}
	if restored {
		a.lastPreferences = prefs
		a.follow = prefs.Follow
		a.where = point{prefs.X, prefs.Y}
		a.clampToWorkArea()
	} else {
		p, _ := pointer()
		a.dock(p)
	}
	a.instance, _, _ = getInstance.Call(0)
	cursor, _, _ := loadCursor.Call(0, 32649) // IDC_HAND.
	cl := winClass{style: 8, callback: windowCallback, instance: a.instance, cursor: cursor, name: className}
	cl.bytes = uint32(unsafe.Sizeof(cl))
	id, _, err := registerClass.Call(uintptr(unsafe.Pointer(&cl)))
	if id == 0 {
		s.close()
		return nil, fmt.Errorf("register 2B window: %w", err)
	}

	currentApp = a
	h, _, err := createWindow.Call(
		exTool|exTop|exLayered|exNoActivate, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowTitle)), 0x80000000, uintptr(a.where.x), uintptr(a.where.y),
		uintptr(s.image.width), uintptr(s.image.height), 0, 0, a.instance, 0,
	)
	if h == 0 {
		a.close()
		return nil, fmt.Errorf("open 2B window: %w", err)
	}
	a.hwnd = h
	if incoming != nil && incoming.aborted() {
		a.close()
		return nil, fmt.Errorf("更新启动已取消")
	}
	if err := a.draw(time.Now(), true); err != nil {
		a.close()
		return nil, err
	}
	a.preferencesReady = incoming == nil
	if restored && a.preferencesReady {
		a.savePreferences() // Persists relocation if a monitor disappeared while closed.
	}
	return a, nil
}

func (a *desktopApp) close() {
	a.music.enabled = false
	a.music.sync(time.Time{}, false)
	if a.updater.cancel != nil {
		a.updater.cancel()
	}
	if a.area != nil && a.preferencesReady {
		a.clampToWorkArea()
		a.savePreferences()
	}
	a.companion.close()
	if !a.exited && a.hwnd != 0 {
		destroyWindow.Call(a.hwnd)
	}
	currentApp = nil
	unregisterClass.Call(uintptr(unsafe.Pointer(className)), a.instance)
	if a.area != nil {
		a.area.close()
	}
}

func frameTimer() uintptr {
	if createTimer.Find() != nil {
		return 0
	}
	h, _, _ := createTimer.Call(0, 0, 2, 0x00100002) // high resolution | SYNCHRONIZE + TIMER_MODIFY_STATE.
	if h == 0 {
		return 0
	}
	first := int64(-10000)
	ok, _, _ := setTimer.Call(h, uintptr(unsafe.Pointer(&first)), 16, 0, 0, 0)
	if ok == 0 {
		closeHandle.Call(h)
		return 0
	}
	return h
}

func (a *desktopApp) loop() error {
	timer := frameTimer()
	var n uintptr
	var handles *uintptr
	if timer != 0 {
		n, handles = 1, &timer
		defer closeHandle.Call(timer)
		defer cancelTimer.Call(timer)
	} else {
		yes, _, err := setWindowTimer.Call(a.hwnd, 1, 16, 0)
		if yes == 0 {
			return fmt.Errorf("start animation timer: %w", err)
		}
		defer killWindowTimer.Call(a.hwnd, 1)
	}
	if h := a.incoming; h != nil {
		if h.aborted() {
			return nil
		}
		if err := setHandoffEvent(h.ready); err != nil {
			return err
		}
	}

	for !a.exited {
		r, _, err := waitInput.Call(n, uintptr(unsafe.Pointer(handles)), 0xFFFFFFFF, 0x04FF, 4)
		if r == 0xFFFFFFFF {
			return fmt.Errorf("wait for desktop events: %w", err)
		}
		if n == 1 && r == 0 {
			a.tick(time.Now())
		}
		for !a.exited {
			var msg winMessage
			ok, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
			if msg.message == wmQuit {
				a.exited = true
				break
			}
			translateMsg.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMsg.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	return a.err
}

func runDesktop() error {
	if len(os.Args) > 1 {
		if pid, token, ok := parseHandoffArgument(os.Args[1]); ok {
			incoming := openIncoming(pid, token)
			if incoming == nil {
				return nil // No active, matching ticket. Never bypass the guard.
			}
			defer incoming.close()
			a, err := createDesktop(incoming)
			if err == nil {
				_ = a.loop()
				a.close()
			}
			return nil // The old instance owns startup diagnostics.
		}
	}
	h, alreadyOpen, err := acquireSingleInstance(instanceMutex)
	if err != nil {
		return err
	}
	if alreadyOpen {
		// A second click should neither create another pet nor steal focus.
		return nil
	}
	defer closeHandle.Call(h)

	// v1.0 and v1.1 predate the mutex. Refuse to draw over a legacy
	// standalone window if it is already running on the current desktop.
	// The ChatGPT pet uses a different window class.
	legacy, _, _ := findWindow.Call(uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)))
	if legacy != 0 {
		warn("旧版 2B 桌宠还在运行。请右键旧版，选择「退出 2B」，再打开新版。", 0x30)
		return nil
	}
	a, err := startDesktop()
	if err != nil {
		return err
	}
	defer a.close()
	// A previously selected update is tried with the same visible-window
	// handshake. Opening an older shortcut never leaves an empty desktop.
	if repo, root, _ := localUpdateChannel(); previewLabel == "" && root != "" {
		if selected, path := managedSelection(root, appVersion, runtime.GOARCH); path != "" {
			a.beginUpdateHandoff(repo, root, path, selected, true)
		}
	}
	return a.loop()
}

func warn(message string, style uintptr) {
	messageBox.Call(0, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(windowTitle)), style)
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := runDesktop(); err != nil {
		warn("无法开启 2B 桌宠。\n\n"+err.Error(), 0x10)
	}
}
