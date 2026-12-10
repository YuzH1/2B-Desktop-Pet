package main

import (
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testUpdateRepo = "young/2b-desktop-pet"

func feedTestAsset(b []byte) updateFeedAsset {
	return updateFeedAsset{SHA256: fmt.Sprintf("%x", sha256.Sum256(b)), Size: int64(len(b))}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestStaticFeedWorksWithoutRESTOrLogin(t *testing.T) {
	files := map[string][]byte{
		assetName("amd64"): fixtureEXE(t, pe.IMAGE_FILE_MACHINE_AMD64),
		assetName("arm64"): fixtureEXE(t, pe.IMAGE_FILE_MACHINE_ARM64),
	}
	feed := updateFeed{1, testUpdateRepo, "v1.10.0", map[string]updateFeedAsset{}}
	for name, file := range files {
		feed.Assets[name] = feedTestAsset(file)
	}
	client := githubUpdates(3 * time.Second)
	cdn := "https://release-assets.githubusercontent.com/static-feed-test"
	downloads := 0
	client.Transport = fakeGitHub(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.URL.Host == "api.github.com" {
			t.Fatalf("static feed unexpectedly used GitHub REST or login: %s", r.URL)
		}
		switch r.URL.String() {
		case staticReleaseFeedURL(testUpdateRepo):
			resp := fakeResponse(http.StatusFound, nil)
			resp.Header.Set("Location", cdn)
			return resp, nil
		case cdn:
			return fakeResponse(http.StatusOK, mustJSON(t, feed)), nil
		}
		for name, file := range files {
			if r.URL.String() == staticReleaseAssetURL(testUpdateRepo, feed.Version, name) {
				downloads++
				return fakeResponse(http.StatusOK, file), nil
			}
		}
		t.Fatalf("unexpected download %s", r.URL)
		return nil, nil
	})
	for i, arch := range []string{"amd64", "arm64"} {
		offer, err := queryUpdate(context.Background(), client, testUpdateRepo, "v1.9.1", arch)
		if err != nil || offer.Tag != feed.Version || offer.Asset.Name != assetName(arch) || downloads != i {
			t.Fatalf("wrong architecture, extra download or check failed: %+v (%v), downloaded %d", offer, err, downloads)
		}
		if _, err := stageUpdate(context.Background(), client, t.TempDir(), testUpdateRepo, arch, offer); err != nil {
			t.Fatalf("verified static download: %v", err)
		}
	}
	for _, current := range []string{"v1.10", "v2.0.0"} {
		offer, err := queryUpdate(context.Background(), client, testUpdateRepo, current, "amd64")
		if err != nil || offer.Tag != "" || downloads != 2 {
			t.Fatalf("up-to-date or newer version got an update: %+v %v", offer, err)
		}
	}
}

func TestStaticFeedOnlyFallsBackWhenAbsent(t *testing.T) {
	const version = "v1.10.0"
	raw := mustJSON(t, releaseFixture(t, fixtureEXE(t, pe.IMAGE_FILE_MACHINE_AMD64), version, "amd64"))
	for _, tc := range []struct {
		name    string
		status  int
		header  string
		body    []byte
		wantAPI bool
		wantErr string
	}{
		{name: "no feed", status: 404, wantAPI: true},
		{name: "permission denied", status: 403, wantErr: "拒绝"},
		{name: "confirmed throttling", status: 403, header: "0", wantErr: "限制请求频率"},
		{name: "throttling status", status: 429, wantErr: "限制请求频率"},
		{name: "not a manifest", status: 200, body: []byte("<html>network portal</html>"), wantErr: "格式"},
		{name: "large manifest", status: 200, body: make([]byte, maxUpdateFeed+1), wantErr: "太大"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usedAPI := false
			client := githubUpdates(3 * time.Second)
			client.Transport = fakeGitHub(func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case staticReleaseFeedURL(testUpdateRepo):
					resp := fakeResponse(tc.status, tc.body)
					if tc.header != "" {
						resp.Header.Set("X-RateLimit-Remaining", tc.header)
					}
					return resp, nil
				case "https://api.github.com/repos/" + testUpdateRepo + "/releases/latest":
					usedAPI = true
					return fakeResponse(200, raw), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL)
					return nil, nil
				}
			})
			offer, err := queryUpdate(context.Background(), client, testUpdateRepo, "v1.9.1", "amd64")
			if usedAPI != tc.wantAPI || (tc.wantAPI && (err != nil || offer.Tag != version)) {
				t.Fatalf("wrong API fallback: called=%v offer=%+v err=%v", usedAPI, offer, err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("wrong feedback: %v, wanted %q", err, tc.wantErr)
			}
		})
	}
}

func TestStaticFeedRejectsUnsafeOrIncompleteManifest(t *testing.T) {
	amount := feedTestAsset(fixtureEXE(t, pe.IMAGE_FILE_MACHINE_AMD64))
	name := assetName("amd64")
	for _, tc := range []updateFeed{
		{3, testUpdateRepo, "v1.10.0", map[string]updateFeedAsset{name: amount}},
		{1, "other/repo", "v1.10.0", map[string]updateFeedAsset{name: amount}},
		{1, testUpdateRepo, "v1.10.0-preview", map[string]updateFeedAsset{name: amount}},
		{1, testUpdateRepo, "v1.10.0", map[string]updateFeedAsset{name: {SHA256: "bad", Size: amount.Size}}},
		{1, testUpdateRepo, "v1.10.0", map[string]updateFeedAsset{name: {SHA256: amount.SHA256, Size: maxExe + 1}}},
		{1, testUpdateRepo, "v1.10.0", map[string]updateFeedAsset{assetName("arm64"): amount}},
	} {
		client := githubUpdates(3 * time.Second)
		client.Transport = fakeGitHub(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != staticReleaseFeedURL(testUpdateRepo) {
				t.Fatalf("unsafe manifest triggered another request: %s", r.URL)
			}
			return fakeResponse(200, mustJSON(t, tc)), nil
		})
		if _, err := queryUpdate(context.Background(), client, testUpdateRepo, "v1.9.1", "amd64"); err == nil {
			t.Fatalf("accepted invalid manifest: %#v", tc)
		}
	}
}
