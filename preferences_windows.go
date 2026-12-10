//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const wmSettingChange = 0x001A

var movePreferencesFile = kernel32.NewProc("MoveFileExW")

func desktopPreferencesPath() string {
	// Unlike update payloads, these settings belong to the user and not to
	// an architecture, version, release channel, or executable directory.
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		var err error
		root, err = os.UserConfigDir()
		if err != nil || !filepath.IsAbs(root) {
			return ""
		}
	}
	return filepath.Join(root, "2B Desktop Pet", "preferences.json")
}

func replaceDesktopPreferences(stage, path string) error {
	source, err := syscall.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	dest, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// Same-directory replacement keeps the previous file untouched until
	// the new file has been flushed and can take its place.
	const replaceExisting = 1
	const writeThrough = 8
	ok, _, err := movePreferencesFile.Call(
		uintptr(unsafe.Pointer(source)), uintptr(unsafe.Pointer(dest)), replaceExisting|writeThrough)
	if ok == 0 {
		return fmt.Errorf("replace desktop preferences: %w", err)
	}
	return nil
}

func (a *desktopApp) savePreferences() {
	if !a.preferencesReady || a.preferencesPath == "" || a.area == nil {
		return
	}
	p := desktopPreferences{Version: preferencesVersion, X: a.where.x, Y: a.where.y, Width: a.area.image.width, Follow: a.follow}
	if a.lastPreferences == p {
		return
	}
	if writeDesktopPreferences(a.preferencesPath, p, replaceDesktopPreferences) == nil {
		a.lastPreferences = p
	}
}

func (a *desktopApp) changeFollow(mode followMode) {
	if a.follow != mode {
		a.follow = mode
		a.savePreferences()
	}
}
