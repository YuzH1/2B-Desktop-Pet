//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	restartShell       = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW")
	initCOM            = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")
	uninitCOM          = syscall.NewLazyDLL("ole32.dll").NewProc("CoUninitialize")
	createHandoffEvent = kernel32.NewProc("CreateEventW")
	openHandoffEvent   = kernel32.NewProc("OpenEventW")
	signalHandoffEvent = kernel32.NewProc("SetEvent")
	waitHandoffHandle  = kernel32.NewProc("WaitForSingleObject")
	openHandoffProcess = kernel32.NewProc("OpenProcess")
	processIDForHandle = kernel32.NewProc("GetProcessId")
	openHandoffMutex   = kernel32.NewProc("OpenMutexW")
	findPetSibling     = user32.NewProc("FindWindowExW")
	petWindowPID       = user32.NewProc("GetWindowThreadProcessId")
	petWindowVisible   = user32.NewProc("IsWindowVisible")
)

const (
	syncAccess          = 0x00100000
	modifyEvent         = 0x0002
	restartReadyTimeout = 12 * time.Second
)

type handoffEvents struct{ ready, commit, cancel uintptr }

func (h handoffEvents) close() {
	for _, handle := range []uintptr{h.ready, h.commit, h.cancel} {
		if handle != 0 {
			closeHandle.Call(handle)
		}
	}
}

func handoffNames(pid uint32, nonce string) [3]string {
	base := fmt.Sprintf("%s.Update.%d.%s.", instanceMutex, pid, nonce)
	return [3]string{base + "Ready", base + "Commit", base + "Cancel"}
}

func newHandoff() (handoffEvents, string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return handoffEvents{}, "", err
	}
	arg := handoffArgument(uint32(os.Getpid()), nonce)
	pid, token, _ := parseHandoffArgument(arg)
	var h handoffEvents
	fields := []*uintptr{&h.ready, &h.commit, &h.cancel}
	for i, name := range handoffNames(pid, token) {
		p := wide(name)
		handle, _, err := createHandoffEvent.Call(0, 1, 0, uintptr(unsafe.Pointer(p)))
		if handle == 0 || err == syscall.ERROR_ALREADY_EXISTS {
			if handle != 0 {
				closeHandle.Call(handle)
			}
			h.close()
			return handoffEvents{}, "", fmt.Errorf("无法创建更新握手：%w", err)
		}
		*fields[i] = handle
	}
	return h, arg, nil
}

type incomingHandoff struct {
	handoffEvents
	parent, guard uintptr
	deadline      time.Time
}

func openIncoming(pid uint32, nonce string) *incomingHandoff {
	h := &incomingHandoff{}
	fields := []*uintptr{&h.ready, &h.commit, &h.cancel}
	for i, name := range handoffNames(pid, nonce) {
		access := uintptr(syncAccess)
		if i == 0 {
			access = modifyEvent
		}
		p := wide(name)
		*fields[i], _, _ = openHandoffEvent.Call(access, 0, uintptr(unsafe.Pointer(p)))
		if *fields[i] == 0 {
			h.close()
			return nil
		}
	}
	h.parent, _, _ = openHandoffProcess.Call(syncAccess, 0, uintptr(pid))
	p := wide(instanceMutex)
	// A second reference keeps the existing single-instance guard alive.
	// No ordinary launch can enter during the handoff or after the old
	// process exits; only a process holding a live scoped ticket can join.
	h.guard, _, _ = openHandoffMutex.Call(syncAccess, 0, uintptr(unsafe.Pointer(p)))
	h.deadline = time.Now().Add(restartReadyTimeout + 2*time.Second)
	if h.parent == 0 || h.guard == 0 || h.aborted() {
		h.close()
		return nil
	}
	return h
}

func (h *incomingHandoff) close() {
	h.handoffEvents.close()
	for _, handle := range []uintptr{h.parent, h.guard} {
		if handle != 0 {
			closeHandle.Call(handle)
		}
	}
}

func pendingHandle(h uintptr) bool {
	v, _, _ := waitHandoffHandle.Call(h, 0)
	return v == 258 // WAIT_TIMEOUT; failures are not running/unsignaled.
}

func eventSet(h uintptr) bool {
	v, _, _ := waitHandoffHandle.Call(h, 0)
	return v == 0 // WAIT_OBJECT_0.
}

func (h *incomingHandoff) aborted() bool {
	return !pendingHandle(h.cancel) || !pendingHandle(h.parent) || time.Now().After(h.deadline)
}

func setHandoffEvent(h uintptr) error {
	r, _, err := signalHandoffEvent.Call(h)
	if r == 0 {
		return fmt.Errorf("无法完成更新握手：%w", err)
	}
	return nil
}

type restartShellInfo struct {
	size, mask                        uint32
	owner                             uintptr
	verb, file, parameters, directory *uint16
	show                              int32
	instance, idList, class, key      uintptr
	hotKey                            uint32
	icon, process                     uintptr
}

func openStagedProcess(owner uintptr, exe, argument string) (uintptr, error) {
	if !filepath.IsAbs(exe) {
		return 0, errors.New("更新路径不是绝对路径。")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := initCOM.Call(0, 0x6) // apartment-threaded; OLE1 DDE disabled
	if int32(hr) < 0 && uint32(hr) != 0x80010106 {
		return 0, fmt.Errorf("Windows 无法初始化新版启动（0x%08x）。", uint32(hr))
	}
	if int32(hr) >= 0 {
		defer uninitCOM.Call()
	}
	s := restartShellInfo{
		mask:  0x40 | 0x100, // NOCLOSEPROCESS | NOASYNC; never suppress security UI
		owner: owner, verb: wide("open"), file: wide(exe),
		parameters: wide(argument), directory: wide(filepath.Dir(exe)), show: 1,
	}
	s.size = uint32(unsafe.Sizeof(s))
	ok, _, err := restartShell.Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 {
		if s.process != 0 {
			closeHandle.Call(s.process)
		}
		if err == syscall.Errno(1223) {
			return 0, errors.New("已取消启动新版。")
		}
		return 0, fmt.Errorf("Windows 未能启动新版：%w", err)
	}
	if s.process == 0 {
		return 0, errors.New("Windows 未返回新版进程，无法确认已经启动。")
	}
	return s.process, nil
}

func visibleReplacement(pid uint32) bool {
	for last := uintptr(0); ; {
		h, _, _ := findPetSibling.Call(0, last, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)))
		if h == 0 || h == last {
			return false
		}
		var actual uint32
		petWindowPID.Call(h, uintptr(unsafe.Pointer(&actual)))
		if actual == pid {
			if visible, _, _ := petWindowVisible.Call(h); visible != 0 {
				return true
			}
		}
		last = h
	}
}

func confirmedRestart(ctx context.Context, owner uintptr, path string, persist func(func() error) error) error {
	ticket, arg, err := newHandoff()
	if err != nil {
		return err
	}
	defer ticket.close()
	committed := false
	defer func() {
		if !committed {
			_ = setHandoffEvent(ticket.cancel)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	// If Windows waits on an Internet-file prompt, this worker can wait.
	// The old pet's UI is not blocked and it is still the current version.
	process, err := openStagedProcess(owner, path, arg)
	if err != nil {
		return err
	}
	defer closeHandle.Call(process)
	pid, _, err := processIDForHandle.Call(process)
	if pid == 0 {
		return fmt.Errorf("无法识别新版进程：%w", err)
	}
	deadline := time.NewTimer(restartReadyTimeout)
	defer deadline.Stop()
	clock := time.NewTicker(32 * time.Millisecond)
	defer clock.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !pendingHandle(process) {
			return errors.New("新版进程在桌宠窗口准备好之前退出。")
		}
		if eventSet(ticket.ready) && visibleReplacement(uint32(pid)) {
			err := persist(func() error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if !pendingHandle(process) || !visibleReplacement(uint32(pid)) {
					return errors.New("新版窗口未能保持开启。")
				}
				return setHandoffEvent(ticket.commit)
			})
			if err != nil {
				return err
			}
			committed = true
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("等待新版窗口超时。")
		case <-clock.C:
		}
	}
}
