//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// This test runs real desktop executables on a dedicated Windows VM.
// No hooks or synthetic credentials are built into the public program.
func TestWindowsUpdateHandoff(t *testing.T) {
	oldExe, newExe := os.Getenv("TWO_B_OLD_EXE"), os.Getenv("TWO_B_NEW_EXE")
	if oldExe == "" || newExe == "" {
		t.Skip("needs two desktop builds on an isolated Windows VM")
	}
	if !filepath.IsAbs(oldExe) || !filepath.IsAbs(newExe) {
		t.Fatal("test executable paths must be absolute")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if h := qaFindPet(0); h != 0 {
		t.Fatal("a pet is already running on this desktop; refusing to interfere")
	}
	if _, ok := pointer(); !ok {
		t.Fatal("no accessible Windows input desktop on this VM")
	}
	if setProcessDPI.Find() == nil {
		setProcessDPI.Call(^uintptr(3))
	}

	home := t.TempDir()
	if actual := os.Getenv("TWO_B_HOST_LOCALAPPDATA"); filepath.IsAbs(actual) {
		// Model an ordinary application-data install instead of executing an
		// Internet-marked update from Windows' system temporary directory.
		// The runner still has its own disposable, per-test profile.
		var err error
		home, err = os.MkdirTemp(actual, "2B-IsolatedQA-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(home) })
	}
	t.Setenv("LOCALAPPDATA", home)
	trace := filepath.Join(home, "bootstrap.log")
	t.Setenv("TWO_B_HARNESS_TRACE", trace)
	repo := "yuzh1/2b-desktop-pet"
	channel := sha256.Sum256([]byte(repo + "|" + runtime.GOARCH))
	root := filepath.Join(home, "2B Desktop Pet", "Updates", hex.EncodeToString(channel[:10]))
	original, err := os.ReadFile(oldExe)
	if err != nil {
		t.Fatal(err)
	}
	update, err := os.ReadFile(newExe)
	if err != nil {
		t.Fatal(err)
	}
	sha := sha256.Sum256(update)
	tag := appVersion
	oldTag := os.Getenv("TWO_B_OLD_TAG")
	if oldTag == "" {
		oldTag = "v1.9.2"
	}
	name := assetName(runtime.GOARCH)
	asset := updateAsset{Name: name, State: "uploaded", Size: int64(len(update)),
		Digest: fmt.Sprintf("sha256:%x", sha), URL: "https://github.com/" + repo + "/releases/download/" + tag + "/" + name}
	release, _ := json.Marshal(updateFeed{Schema: 1, Repository: repo, Version: tag, Assets: map[string]updateFeedAsset{name: {SHA256: hex.EncodeToString(sha[:]), Size: asset.Size}}})
	client := githubUpdates(4 * time.Second)
	client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case staticReleaseFeedURL(repo):
			return fakeResponse(200, release), nil
		case asset.URL:
			return fakeResponse(200, update), nil
		}
		return nil, errors.New("unexpected test URL")
	})
	ctx := context.Background()
	offer, err := queryUpdate(ctx, client, repo, oldTag, runtime.GOARCH)
	if err != nil || offer.Tag != tag {
		t.Fatalf("update check: %v, %q", err, offer.Tag)
	}

	// Declining must cause no staging or selection.
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("checking changed existing installation data")
	}
	run := func() *exec.Cmd {
		t.Helper()
		cmd := exec.Command(oldExe)
		cmd.Dir = filepath.Dir(oldExe)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		t.Cleanup(func() {
			select {
			case <-done:
			default:
				_ = cmd.Process.Kill()
				<-done
			}
		})
		return cmd
	}
	declined := run()
	h := qaWaitPet(t)
	if qaWindowPID(h) != uint32(declined.Process.Pid) {
		t.Fatal("declining did not start the existing build")
	}
	qaClosePet(t, h)

	// Stage without selection, then verify an incorrect digest leaves old usable.
	selected, err := stageUpdate(ctx, client, root, repo, runtime.GOARCH, offer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, updateState)); !os.IsNotExist(err) {
		t.Fatal("staging made an update active without approval")
	}
	install, err := installPath(root, selected, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	bad := selected
	bad.Digest = "sha256:" + strings.Repeat("0", 64)
	selectRecord := func(d installRecord) {
		t.Helper()
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := atomicUpdateWrite(filepath.Join(root, updateState), raw); err != nil {
			t.Fatal(err)
		}
	}
	selectRecord(bad)
	rejected := run()
	h = qaWaitPet(t)
	if qaWindowPID(h) != uint32(rejected.Process.Pid) {
		t.Fatal("wrong checksum was allowed to replace the old build")
	}
	qaClosePet(t, h)

	// Model an existing profile before the restart. It is not stored beside
	// either EXE, so a portable upgrade must not lose it.
	prefHome := filepath.Join(home, "2B Desktop Pet")
	prefFile := filepath.Join(prefHome, "preferences.json")
	here, _ := pointer()
	w := workArea(here)
	wantX, wantY := w.left+50, w.top+50
	if err := os.MkdirAll(prefHome, 0700); err != nil {
		t.Fatal(err)
	}
	pref := fmt.Sprintf(`{"version":1,"x":%d,"y":%d,"width":96,"follow":2}`, wantX, wantY)
	if err := os.WriteFile(prefFile, []byte(pref), 0600); err != nil {
		t.Fatal(err)
	}

	// The old launcher reads the validated selection and uses Windows
	// ShellExecute to open the new GUI. A confirmed-handoff launcher can
	// briefly display its existing window first.
	// The candidate was compiled on this VM and never fetched. First
	// exercise it as a local executable; the Internet-marked path is
	// exercised below separately without removing any provenance marker.
	selectRecord(selected)
	restarted := run()
	var security string
	h, security = qaWaitReplacement(t, uint32(restarted.Process.Pid), install, trace)
	if security != "" {
		marker, err := os.ReadFile(install + ":Zone.Identifier")
		if err != nil || !strings.Contains(string(marker), "ZoneId=3") {
			t.Fatalf("Windows prompt without preserved Internet provenance: %v", err)
		}
		old := qaFindPet(0)
		if old == 0 || qaWindowPID(old) != uint32(restarted.Process.Pid) || qaFindPet(old) != 0 {
			t.Fatal("security prompt must leave only the incumbent running until confirmed")
		}
		t.Logf("Confirmed v1.9.4 is still visible while Windows asks before opening the Internet-marked candidate: %s", security)
		// Do not approve, dismiss or change the protection prompt. The test
		// cleanup shuts down just this throwaway incumbent process.
		return
	}
	if !stringsEqualPath(qaImagePath(t, h), install) {
		t.Fatalf("the visible pet did not switch to the selected executable: %q", qaImagePath(t, h))
	}
	t.Cleanup(func() {
		if p := qaFindPet(0); p == h {
			qaClosePet(t, p)
		}
	})
	var box rect
	if ok, _, _ := user32.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&box))); ok == 0 || box.left != wantX || box.top != wantY || box.right-box.left != 96 {
		t.Fatalf("size and position did not survive restart: %+v, wanted %d,%d / 96 px", box, wantX, wantY)
	}

	duplicate := run()
	time.Sleep(400 * time.Millisecond)
	if qaFindPet(0) != h || qaFindPet(h) != 0 || qaWindowPID(h) == uint32(duplicate.Process.Pid) {
		t.Fatal("expected exactly one visible pet after opening the old shortcut again")
	}
	oldBytes, err := os.ReadFile(oldExe)
	if err != nil || sha256.Sum256(oldBytes) != sha256.Sum256(original) {
		t.Fatal("update modified or removed the original EXE")
	}
	qaClosePet(t, h)
	t.Log("Windows old → new shortcut handoff, invalid-digest fallback, original EXE, and single instance verified")

	if err := markInternetFile(install, repo); err != nil {
		t.Fatalf("Windows could not preserve download provenance: %v", err)
	}
	if zone, err := os.ReadFile(install + ":Zone.Identifier"); err != nil || !strings.Contains(string(zone), "ZoneId=3") {
		t.Fatalf("could not verify Internet provenance: %v", err)
	}
	// Do not dismiss, bypass, or alter any Windows security prompts.
	// If Windows waits on one, report that separately from the tested
	// application restart instead of claiming unattended success.
	started := run()
	until := time.Now().Add(12 * time.Second)
	for time.Now().Before(until) {
		if q := qaVisibleOtherPet(uint32(started.Process.Pid)); q != 0 {
			if !strings.EqualFold(qaImagePath(t, q), install) {
				qaClosePet(t, q)
				t.Fatal("Internet-marked update did not open the selected executable")
			}
			qaClosePet(t, q)
			t.Log("Internet-marked update started on this Windows VM")
			return
		}
		titles := qaWindowTitles()
		for _, name := range titles {
			name = strings.ToLower(name)
			if strings.Contains(name, "security warning") || strings.Contains(name, "protected your pc") || strings.Contains(name, "smartscreen") {
				t.Logf("Internet-marked launch requires Windows confirmation; left protection untouched: %v", titles)
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("Internet-marked launch did not open a pet; visible Windows titles: %v", qaWindowTitles())
}

// The incumbent can still be visible during a confirmed restart.
func qaVisibleOtherPet(previousPID uint32) uintptr {
	for h := qaFindPet(0); h != 0; h = qaFindPet(h) {
		if visible, _, _ := petWindowVisible.Call(h); visible != 0 && qaWindowPID(h) != previousPID {
			return h
		}
	}
	return 0
}

func qaWaitReplacement(t *testing.T, previousPID uint32, installed, trace string) (uintptr, string) {
	t.Helper()
	readDialogs := qaDialogReader()
	var details []string
	var observedPID uint32
	var next time.Time
	for until := time.Now().Add(85 * time.Second); time.Now().Before(until); time.Sleep(60 * time.Millisecond) {
		if h := qaVisibleOtherPet(previousPID); h != 0 {
			observedPID = qaWindowPID(h)
			if qaFindPet(0) == h && qaFindPet(h) == 0 {
				return h, ""
			}
		}
		if time.Now().After(next) {
			next = time.Now().Add(400 * time.Millisecond)
			details = readDialogs()
			for _, d := range details {
				if looksLikeWindowsSecurity(d) {
					return 0, d
				}
			}
		}
	}
	marker, markErr := os.ReadFile(installed + ":Zone.Identifier")
	log, logErr := os.ReadFile(trace)
	t.Logf("launch stage: zone=%q (%v), replacement PID=%d, bootstrap=%s (%v)", marker, markErr, observedPID, log, logErr)
	t.Fatalf("the replacement neither opened nor requested Windows confirmation; windows: %v, dialogs: %v", qaWindowTitles(), details)
	return 0, ""
}

// Do not infer a security prompt from an unidentified window or a timeout.
func looksLikeWindowsSecurity(detail string) bool {
	detail = strings.ToLower(strings.ReplaceAll(detail, "&", ""))
	return strings.Contains(detail, "open file - security warning") ||
		strings.Contains(detail, "open file – security warning") ||
		strings.Contains(detail, "windows protected your pc") ||
		strings.Contains(detail, "microsoft defender smartscreen") ||
		(strings.Contains(detail, "publisher") && strings.Contains(detail, "run") &&
			strings.Contains(detail, "cancel") && strings.Contains(detail, ".exe"))
}

func qaDialogReader() func() []string {
	var windows []string
	var children []string
	send := user32.NewProc("SendMessageTimeoutW")
	title := user32.NewProc("GetWindowTextW")
	class := user32.NewProc("GetClassNameW")
	enumChild := user32.NewProc("EnumChildWindows")
	enum := user32.NewProc("EnumWindows")
	child := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if len(children) >= 28 {
			return 0
		}
		var text [640]uint16
		var result uintptr
		// Read child labels only; never click buttons or close a security dialog.
		if ok, _, _ := send.Call(hwnd, 0x000d, uintptr(len(text)), uintptr(unsafe.Pointer(&text[0])),
			3, 70, uintptr(unsafe.Pointer(&result))); ok != 0 && result != 0 {
			children = append(children, syscall.UTF16ToString(text[:]))
		}
		return 1
	})
	top := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if visible, _, _ := petWindowVisible.Call(hwnd); visible == 0 {
			return 1
		}
		var t, c [256]uint16
		title.Call(hwnd, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)))
		class.Call(hwnd, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)))
		name, kind := syscall.UTF16ToString(t[:]), syscall.UTF16ToString(c[:])
		low := strings.ToLower(name + " " + kind)
		if name == "" || kind == "TwoBDesktopPetWindow" ||
			(kind != "#32770" && !strings.Contains(low, "dialog") && !strings.Contains(low, "smartscreen") &&
				!strings.Contains(low, "security") && !strings.Contains(low, "2b desktop pet")) {
			return 1
		}
		children = children[:0]
		enumChild.Call(hwnd, child, 0)
		windows = append(windows, name+" ("+kind+"): "+strings.Join(children, " | "))
		return 1
	})
	return func() []string {
		windows = windows[:0]
		enum.Call(top, 0)
		return windows
	}
}

func qaFindPet(after uintptr) uintptr {
	w, _, _ := user32.NewProc("FindWindowExW").Call(0, after, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)))
	return w
}

func qaWaitPet(t *testing.T) uintptr {
	t.Helper()
	for until := time.Now().Add(12 * time.Second); time.Now().Before(until); {
		if p := qaFindPet(0); p != 0 {
			if v, _, _ := user32.NewProc("IsWindowVisible").Call(p); v != 0 {
				return p
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	t.Fatalf("no 2B window appeared; visible Windows titles: %v", qaWindowTitles())
	return 0
}

func qaClosePet(t *testing.T, hwnd uintptr) {
	t.Helper()
	postMessage.Call(hwnd, wmClose, 0, 0)
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		if qaFindPet(0) == 0 {
			// WM_CLOSE destroys the window just before the app drops its process mutex.
			time.Sleep(300 * time.Millisecond)
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Error("the test pet did not shut down cleanly")
}

func qaWindowPID(hwnd uintptr) uint32 {
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func qaImagePath(t *testing.T, hwnd uintptr) string {
	t.Helper()
	h, _, e := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(qaWindowPID(hwnd)))
	if h == 0 {
		t.Fatalf("inspect test process: %v", e)
	}
	defer closeHandle.Call(h)
	var result [32768]uint16
	size := uint32(len(result))
	n, _, e := kernel32.NewProc("QueryFullProcessImageNameW").Call(h, 0, uintptr(unsafe.Pointer(&result[0])), uintptr(unsafe.Pointer(&size)))
	if n == 0 {
		t.Fatalf("inspect test executable path: %v", e)
	}
	return syscall.UTF16ToString(result[:size])
}

func qaWindowTitles() []string {
	result := []string{}
	getText := user32.NewProc("GetWindowTextW")
	showing := user32.NewProc("IsWindowVisible")
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		ok, _, _ := showing.Call(hwnd)
		if ok == 0 {
			return 1
		}
		var buf [256]uint16
		n, _, _ := getText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n != 0 {
			result = append(result, syscall.UTF16ToString(buf[:]))
		}
		return 1
	})
	user32.NewProc("EnumWindows").Call(cb, 0)
	return result
}
