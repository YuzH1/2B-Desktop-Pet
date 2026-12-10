//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsPreferencesSavedAcrossInstances(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	path := desktopPreferencesPath()
	if want := filepath.Join(root, "2B Desktop Pet", "preferences.json"); path != want {
		t.Fatalf("preferences path = %s; want %s", path, want)
	}
	a := &desktopApp{
		area:  &surface{image: &bank{width: 216}},
		where: point{-950, 400}, follow: followNearby, preferencesPath: path,
	}
	a.savePreferences()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("preferences should not be written before the app started; stat error = %v", err)
	}
	a.preferencesReady = true
	a.changeFollow(followOff)
	want := desktopPreferences{Version: preferencesVersion, X: -950, Y: 400, Width: 216, Follow: followOff}
	if got, ok := readDesktopPreferences(desktopPreferencesPath()); !ok || got != want {
		t.Fatalf("a new app instance could not read saved preferences: %+v, %v", got, ok)
	}
	a.where = point{1000, 50}
	a.changeFollow(followEverywhere)
	want.X, want.Y, want.Follow = 1000, 50, followEverywhere
	if got, ok := readDesktopPreferences(desktopPreferencesPath()); !ok || got != want {
		t.Fatalf("native replacement did not retain latest settings: %+v, %v", got, ok)
	}
}
