//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const wmUpdateResult = 0x8000 + 57

var openWindowsFile = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")

type updateReply struct {
	repo    string
	offer   updateOffer
	record  installRecord
	ready   bool
	started bool
	err     error
}

type updateControls struct {
	results chan updateReply
	busy    bool
	cancel  context.CancelFunc
}

func localUpdateChannel() (repo, root string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	repo, err = configuredRepo(filepath.Dir(exe))
	if err != nil || repo == "" {
		return repo, "", err
	}
	home := os.Getenv("LOCALAPPDATA")
	if home == "" {
		home, err = os.UserConfigDir()
	}
	if err != nil || !filepath.IsAbs(home) {
		return repo, "", errors.New("找不到当前用户的数据目录。")
	}
	key := sha256.Sum256([]byte(repo + "|" + runtime.GOARCH))
	return repo, filepath.Join(home, "2B Desktop Pet", "Updates", hex.EncodeToString(key[:10])), nil
}

func (a *desktopApp) updateDialog(text string, flags uintptr) uintptr {
	msg := wide(text)
	v, _, _ := messageBox.Call(a.hwnd, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(windowTitle)), flags)
	return v
}

func (a *desktopApp) runUpdateJob(fn func() updateReply) {
	if a.updater.results == nil {
		a.updater.results = make(chan updateReply, 1)
	}
	a.updater.busy = true
	ch, hwnd := a.updater.results, a.hwnd
	go func() {
		ch <- fn()
		postMessage.Call(hwnd, wmUpdateResult, 0, 0)
	}()
}

func (a *desktopApp) checkUpdates() {
	if a.updater.busy {
		a.updateDialog("正在检查、下载或启动新版，请稍等。", 0x40)
		return
	}
	repo, _, err := localUpdateChannel()
	if err != nil {
		a.updateDialog("更新设置无法读取。\n"+err.Error(), 0x30)
		return
	}
	if repo == "" {
		a.updateDialog("这个版本尚未绑定 GitHub 发行仓库。\n当前版本："+appVersion+"\n\n绑定后可在这里检查更新；现有桌宠互动照常可用。", 0x40)
		return
	}
	a.runUpdateJob(func() updateReply {
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		defer cancel()
		offer, err := queryUpdate(ctx, githubUpdates(14*time.Second), repo, appVersion, runtime.GOARCH)
		return updateReply{repo: repo, offer: offer, err: err}
	})
}

func (a *desktopApp) updateResult() {
	select {
	case res := <-a.updater.results:
		a.updater.busy = false
		if res.started {
			if a.updater.cancel != nil {
				a.updater.cancel()
				a.updater.cancel = nil
			}
			if res.err != nil {
				notice := "新版未能启动，当前桌宠继续运行。\n\n" + res.err.Error()
				if a.fullscreenHidden || (a.area != nil && a.fullscreen.hidden(a.hwnd, a.center(), time.Now())) {
					// A game or video may have gone fullscreen while the update
					// downloaded. Leave it alone until 2B is visible again.
					a.pendingNotice = notice
				} else {
					a.updateDialog(notice, 0x30)
				}
				return
			}
			destroyWindow.Call(a.hwnd) // The new window is live and committed.
			return
		}
		if res.err != nil {
			text := "没有安装更新。\n" + res.err.Error()
			repo, _, _ := localUpdateChannel()
			if repo == "" || repo != res.repo {
				a.updateDialog(text, 0x30)
				return
			}
			// Only open the pinned release page after an explicit user click.
			if a.updateDialog(text+"\n\n要打开 GitHub 发行页作为备用吗？", 0x134) == 6 {
				verb := wide("open")
				page := wide("https://github.com/" + repo + "/releases/latest")
				ret, _, _ := openWindowsFile.Call(a.hwnd, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(page)), 0, 0, 1)
				if ret <= 32 {
					a.updateDialog("浏览器未能打开。发行地址：github.com/"+repo+"/releases", 0x30)
				}
			}
			return
		}
		repo, root, err := localUpdateChannel()
		if root == "" || repo == "" || repo != res.repo || err != nil {
			a.updateDialog("更新源或数据目录不再可用。", 0x30)
			return
		}
		if res.ready {
			path, err := installPath(root, res.record, runtime.GOARCH)
			if err != nil {
				a.updateDialog("新版未启动。\n"+err.Error(), 0x30)
				return
			}
			a.beginUpdateHandoff(repo, root, path, res.record, false)
			return
		}
		if res.offer.Tag == "" {
			a.updateDialog("已经是最新版本："+appVersion, 0x40)
			return
		}
		prompt := fmt.Sprintf("发现新版 %s（当前 %s）。\n发行来源：github.com/%s\n大小约 %.1f MB。\n\n新版窗口开启后才会关闭当前桌宠。Windows 可能会要求确认。\n现在更新吗？", res.offer.Tag, appVersion, repo, float64(res.offer.Asset.Size)/1e6)
		if a.updateDialog(prompt, 0x124) != 6 {
			return
		} // Yes/No; default No.
		a.runUpdateJob(func() updateReply {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
			defer cancel()
			d, err := stageUpdate(ctx, githubUpdates(100*time.Second), root, repo, runtime.GOARCH, res.offer)
			return updateReply{repo: repo, record: d, ready: true, err: err}
		})
	default:
	}
}

func (a *desktopApp) beginUpdateHandoff(repo, root, path string, data installRecord, alreadySelected bool) {
	ctx, cancel := context.WithCancel(context.Background())
	a.updater.cancel = cancel
	a.savePreferences()
	owner := a.hwnd
	a.runUpdateJob(func() updateReply {
		err := matchesFile(path, data, runtime.GOARCH)
		if err == nil {
			err = markInternetFile(path, repo)
		}
		if err == nil {
			err = confirmedRestart(ctx, owner, path, func(signal func() error) error {
				if alreadySelected {
					return signal()
				}
				return commitUpdate(root, data, signal)
			})
		}
		return updateReply{repo: repo, started: true, err: err}
	})
}

func markInternetFile(path, repo string) error {
	// Preserve Windows Internet provenance for the downloaded executable.
	// Never unblock it or change Windows' protection settings.
	return os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\nReferrerUrl=https://github.com/"+repo+"/releases\r\n"), 0600)
}
