//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestRestartShellInfoLayout(t *testing.T) {
	var s restartShellInfo
	if unsafe.Sizeof(s) != 112 || unsafe.Offsetof(s.owner) != 8 ||
		unsafe.Offsetof(s.parameters) != 32 || unsafe.Offsetof(s.show) != 48 ||
		unsafe.Offsetof(s.process) != 104 {
		t.Fatalf("bad SHELLEXECUTEINFOW layout: size %d, process %d", unsafe.Sizeof(s), unsafe.Offsetof(s.process))
	}
}

// Run only on a dedicated Windows display. The real tested candidate must
// be built from this source (with the v1 handoff), the baseline without it.
// The candidate is locally compiled: never click through a system warning.
func TestWindowsConfirmedRestart(t *testing.T) {
	oldExe, newExe := os.Getenv("TWO_B_OLD_EXE"), os.Getenv("TWO_B_NEW_EXE")
	if os.Getenv("TWO_B_ISOLATED_WINDOWS_SMOKE") != "1" || oldExe == "" || newExe == "" {
		t.Skip("requires the isolated Windows display and both GUI builds")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if qaFindPet(0) != 0 {
		t.Fatal("the test desktop is not empty")
	}
	mutex, already, err := acquireSingleInstance(instanceMutex)
	if err != nil || already || mutex == 0 {
		t.Fatalf("could not establish active instance guard: %v %v", already, err)
	}
	defer closeHandle.Call(mutex)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := startDesktop()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	oldWindow := a.hwnd
	osVisible := func(hwnd uintptr) bool { b, _, _ := petWindowVisible.Call(hwnd); return b != 0 }
	run := func(ctx context.Context, path string, persist func(func() error) error) error {
		t.Helper()
		ch := make(chan error, 1)
		go func() { ch <- confirmedRestart(ctx, oldWindow, path, persist) }()
		// Keep the current window's message queue live just like runDesktop.
		timer := time.NewTimer(22 * time.Second)
		defer timer.Stop()
		ticks := time.NewTicker(10 * time.Millisecond)
		defer ticks.Stop()
		for {
			select {
			case err := <-ch:
				return err
			case <-timer.C:
				return errors.New("native update QA did not finish")
			case now := <-ticks.C:
				if !osVisible(oldWindow) {
					t.Fatal("running pet disappeared before a replacement was committed")
				}
				if err := a.draw(now, false); err != nil {
					t.Fatal(err)
				}
				for {
					var msg winMessage
					n, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
					if n == 0 {
						break
					}
					translateMsg.Call(uintptr(unsafe.Pointer(&msg)))
					dispatchMsg.Call(uintptr(unsafe.Pointer(&msg)))
				}
			}
		}
	}
	// A pre-fix process cannot report ready; even returning success from
	// ShellExecuteEx must not be treated as a successful handoff.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	unexpected := errors.New("an unresponsive candidate reached the commit step")
	if err := run(ctx, oldExe, func(func() error) error { return unexpected }); err == nil || errors.Is(err, unexpected) || !osVisible(oldWindow) {
		t.Fatalf("the old version was not preserved on a failed start: %v", err)
	}

	// A genuine but uncommitted replacement must go away on rollback,
	// while the original keeps its window and its single-instance guard.
	reject := errors.New("synthetic failure writing the selected version")
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel2()
	if err := run(ctx2, newExe, func(func() error) error { return reject }); !errors.Is(err, reject) {
		t.Fatalf("expected a real replacement to reach the commit stage before declining: %v", err)
	}
	until := time.Now().Add(3 * time.Second)
	for qaFindPet(qaFindPet(0)) != 0 && time.Now().Before(until) {
		time.Sleep(20 * time.Millisecond)
	}
	if qaFindPet(0) != oldWindow || qaFindPet(oldWindow) != 0 {
		t.Fatal("an uncommitted replacement did not roll back")
	}
	// Finally approve the same locally built candidate and drive the
	// actual app's success callback. The new pet is already visible then.
	root := t.TempDir()
	d := installRecord{Tag: appVersion, Digest: "test-commit", Size: 1}
	ctx3, cancel3 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel3()
	if err := run(ctx3, newExe, func(signal func() error) error { return commitUpdate(root, d, signal) }); err != nil {
		t.Fatalf("confirmed replacement failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, updateState)); err != nil {
		t.Fatalf("missing committed selection: %v", err)
	}
	if !osVisible(oldWindow) || qaFindPet(qaFindPet(0)) == 0 {
		t.Fatal("the replacement must have a live desktop window before the old window is closed")
	}
	a.updater.results = make(chan updateReply, 1)
	a.updater.results <- updateReply{started: true}
	a.updateResult()
	if osVisible(oldWindow) {
		t.Fatal("successful handoff did not close the old pet")
	}
	h := qaWaitPet(t)
	defer qaClosePet(t, h)
	if path := qaImagePath(t, h); !stringsEqualPath(path, newExe) || qaFindPet(h) != 0 {
		t.Fatalf("expected only the just-confirmed replacement: %q", path)
	}
}

func stringsEqualPath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
