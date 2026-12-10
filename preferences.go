package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	preferencesVersion   = 1
	defaultDesktopWidth  = 144
	maxDesktopCoordinate = 1 << 20
	maxPreferencesBytes  = 4096
)

// These are window coordinates, never the mouse position.
type desktopPreferences struct {
	Version int        `json:"version"`
	X       int32      `json:"x"`
	Y       int32      `json:"y"`
	Width   int        `json:"width"`
	Follow  followMode `json:"follow"`
}

func (p desktopPreferences) valid() bool {
	return p.Version == preferencesVersion &&
		(p.Width == 96 || p.Width == defaultDesktopWidth || p.Width == 216) &&
		p.Follow <= followOff &&
		p.X >= -maxDesktopCoordinate && p.X <= maxDesktopCoordinate &&
		p.Y >= -maxDesktopCoordinate && p.Y <= maxDesktopCoordinate
}

func readDesktopPreferences(path string) (desktopPreferences, bool) {
	if path == "" {
		return desktopPreferences{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return desktopPreferences{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPreferencesBytes {
		return desktopPreferences{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxPreferencesBytes+1))
	if err != nil || len(raw) > maxPreferencesBytes {
		return desktopPreferences{}, false
	}
	// For this version every field is required. Initializing with invalid
	// sentinels also rejects null coordinates or a missing follow mode.
	p := desktopPreferences{X: maxDesktopCoordinate + 1, Y: maxDesktopCoordinate + 1, Follow: 255}
	if err := json.Unmarshal(raw, &p); err != nil || !p.valid() {
		return desktopPreferences{}, false
	}
	return p, true
}

func writeDesktopPreferences(path string, p desktopPreferences, replace func(string, string) error) error {
	if !p.valid() {
		return errors.New("invalid desktop preferences")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".preferences-*")
	if err != nil {
		return err
	}
	stage := f.Name()
	defer os.Remove(stage)
	writeErr := json.NewEncoder(f).Encode(p)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return replace(stage, path)
}

type preferencePoint struct{ x, y int32 }

type preferenceWorkArea struct{ left, top, right, bottom int32 }

func clampPreferencePosition(at preferencePoint, work preferenceWorkArea, width, height int32) preferencePoint {
	return preferencePoint{
		x: max(work.left, min(at.x, max(work.left, work.right-width))),
		y: max(work.top, min(at.y, max(work.top, work.bottom-height))),
	}
}
