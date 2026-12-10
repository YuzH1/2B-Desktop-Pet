package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopPreferencesMissingOrCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if _, found := readDesktopPreferences(path); found {
		t.Fatal("missing preferences should use startup defaults")
	}
	for _, raw := range []string{
		"",
		"null",
		"{",
		`{}`,
		`{"version":1,"x":-81,"y":7,"width":144}`,
		`{"version":1,"x":-81,"width":144,"follow":0}`,
		`{"version":1,"x":null,"y":7,"width":144,"follow":0}`,
		`{"version":1,"x":-81,"y":7,"width":144,"follow":null}`,
		`{"version":2,"x":-81,"y":7,"width":144,"follow":0}`,
		`{"version":1,"x":-81,"y":7,"width":145,"follow":0}`,
		`{"version":1,"x":-81,"y":7,"width":144,"follow":3}`,
		`{"version":1,"x":300000000,"y":7,"width":144,"follow":2}`,
		strings.Repeat(" ", maxPreferencesBytes+1),
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if p, found := readDesktopPreferences(path); found {
			t.Fatalf("expected defaults for corrupt settings (length %d), got %+v", len(raw), p)
		}
	}
}

func TestDesktopPreferencesReplaceAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "2B Desktop Pet", "preferences.json")
	p := desktopPreferences{Version: preferencesVersion, X: -1300, Y: -15, Width: 96, Follow: followOff}
	if err := writeDesktopPreferences(path, p, os.Rename); err != nil {
		t.Fatal(err)
	}
	assertSettings := func(want desktopPreferences) {
		t.Helper()
		if got, found := readDesktopPreferences(path); !found || got != want {
			t.Fatalf("read preferences = %+v, found %v; want %+v", got, found, want)
		}
	}
	assertSettings(p)
	q := desktopPreferences{Version: preferencesVersion, X: 1600, Y: 850, Width: 216, Follow: followEverywhere}
	failure := errors.New("replacement unavailable")
	if err := writeDesktopPreferences(path, q, func(_, _ string) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("replacement error = %v, want %v", err, failure)
	}
	assertSettings(p)
	staged, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".preferences-*"))
	if err != nil || len(staged) != 0 {
		t.Fatalf("failed replacement left temporary files: %v; %v", staged, err)
	}
	if err := writeDesktopPreferences(path, q, os.Rename); err != nil {
		t.Fatal(err)
	}
	assertSettings(q)
}

func TestDesktopPlacementClampsToSurvivingWorkArea(t *testing.T) {
	main := preferenceWorkArea{0, 0, 1920, 1040}
	leftMonitor := preferenceWorkArea{-1600, -160, 0, 700}
	smallArea := preferenceWorkArea{20, 30, 100, 70}
	for _, tc := range []struct {
		name string
		area preferenceWorkArea
		from preferencePoint
		want preferencePoint
	}{
		{"on main display", main, preferencePoint{1350, 600}, preferencePoint{1350, 600}},
		{"still on negative coordinate display", leftMonitor, preferencePoint{-1300, -50}, preferencePoint{-1300, -50}},
		{"removed negative display", main, preferencePoint{-1300, -50}, preferencePoint{0, 0}},
		{"removed display to right", main, preferencePoint{2100, 950}, preferencePoint{1776, 884}},
		{"taskbar or resolution change", main, preferencePoint{1700, 990}, preferencePoint{1700, 884}},
		{"work area smaller than sprite", smallArea, preferencePoint{60, 40}, preferencePoint{20, 30}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clampPreferencePosition(tc.from, tc.area, 144, 156); got != tc.want {
				t.Fatalf("placement = %+v; want %+v", got, tc.want)
			}
		})
	}
}
