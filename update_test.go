package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeGitHub func(*http.Request) (*http.Response, error)

func (g fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) { return g(req) }
func fakeResponse(n int, buf []byte) *http.Response {
	return &http.Response{StatusCode: n, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(buf))}
}

func TestStableUpdateVersionsAndRepo(t *testing.T) {
	for _, s := range []string{"v1.7.2-rc.1", "1.8.0", "v1.08", "v1.8.0/", "../up", "v1.999999999"} {
		if _, ok := parseTag(s); ok {
			t.Fatalf("accepted unsupported version %q", s)
		}
	}
	a, _ := parseTag("v1.10")
	b, _ := parseTag("v1.9.1")
	c, _ := parseTag("v1.10.0")
	if !a.newerThan(b) || a.newerThan(c) {
		t.Fatal("version comparison was not numeric")
	}
	got, err := parseRepo("\uFEFF https://github.com/Young/2B-Desktop-Pet/\n")
	if err != nil || got != "young/2b-desktop-pet" {
		t.Fatalf("repository mismatch: %q (%v)", got, err)
	}
	for _, s := range []string{"owner/../wrong", "owner/repo?x=1", "https://github.com.evil.test/user/repo", "owner//repo", ".\u202e/.."} {
		if _, err := parseRepo(s); err == nil {
			t.Fatalf("invalid repo accepted: %q", s)
		}
	}
}

func fixtureEXE(t *testing.T, machine uint16) []byte {
	t.Helper()
	var b bytes.Buffer
	prefix := make([]byte, 64)
	copy(prefix, []byte("MZ"))
	binary.LittleEndian.PutUint32(prefix[60:], 64)
	b.Write(prefix)
	b.WriteString("PE\x00\x00")
	fh := pe.FileHeader{Machine: machine, SizeOfOptionalHeader: 240}
	opt := pe.OptionalHeader64{Magic: 0x20b, Subsystem: 2, NumberOfRvaAndSizes: 16}
	for _, v := range []any{fh, opt} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func releaseFixture(t *testing.T, exe []byte, tag, arch string) updateOffer {
	t.Helper()
	name := assetName(arch)
	return updateOffer{Tag: tag, Assets: []updateAsset{{Name: name, State: "uploaded", URL: "https://github.com/young/2b-desktop-pet/releases/download/" + tag + "/" + name, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(exe)), Size: int64(len(exe))}}}
}

func TestGitHubCheckStagesAndKeepsOriginal(t *testing.T) {
	const repo = "young/2b-desktop-pet"
	exe := fixtureEXE(t, pe.IMAGE_FILE_MACHINE_AMD64)
	fixture := releaseFixture(t, exe, "v1.10.0", "amd64")
	metadata, _ := json.Marshal(fixture)
	client := githubUpdates(2 * time.Second)
	gotAsset := false
	client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case "https://api.github.com/repos/young/2b-desktop-pet/releases/latest":
			if req.Header.Get("X-GitHub-Api-Version") == "" {
				t.Fatal("missing GitHub API version")
			}
			return fakeResponse(200, metadata), nil
		case fixture.Assets[0].URL:
			gotAsset = true
			res := fakeResponse(302, nil)
			res.Header.Set("Location", "https://release-assets.githubusercontent.com/test/2b")
			return res, nil
		case "https://release-assets.githubusercontent.com/test/2b":
			return fakeResponse(200, exe), nil
		default:
			t.Fatalf("unexpected connection to %s", req.URL)
			return nil, nil
		}
	})
	offer, err := queryGitHubReleaseAPI(context.Background(), client, repo, "v1.9.0", "amd64")
	if err != nil || offer.Tag != fixture.Tag || gotAsset {
		t.Fatalf("check failed or downloaded without approval: %+v, %v", offer, err)
	}
	root := t.TempDir()
	d, err := stageUpdate(context.Background(), client, root, repo, "amd64", offer)
	if err != nil || !gotAsset {
		t.Fatalf("staging failed: %v", err)
	}
	if managedUpdate(root, "v1.9.0", "amd64") != "" {
		t.Fatal("staged update must not launch before selection")
	}
	raw, _ := json.Marshal(d)
	if err := atomicUpdateWrite(filepath.Join(root, updateState), raw); err != nil {
		t.Fatal(err)
	}
	path := managedUpdate(root, "v1.9.0", "amd64")
	if path == "" || managedUpdate(root, "v1.10", "amd64") != "" {
		t.Fatal("managed state should start only a newer version")
	}
	r, err := configuredRepo(filepath.Dir(path))
	if err != nil || r != repo {
		t.Fatalf("the new version lost its update source: %q %v", r, err)
	}
	oldFile := filepath.Join(t.TempDir(), "original.exe")
	if err = os.WriteFile(oldFile, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if managedUpdate(root, "v1.9.0", "amd64") != "" {
		t.Fatal("tampered file was picked for startup")
	}
	data, _ := os.ReadFile(oldFile)
	if string(data) != "old" {
		t.Fatal("original file changed")
	}
}

func TestUpdateRejectsWrongRepositoryChecksumsAndArchitecture(t *testing.T) {
	const repo = "young/2b-desktop-pet"
	exe := fixtureEXE(t, pe.IMAGE_FILE_MACHINE_ARM64)
	offer := releaseFixture(t, exe, "v1.9.0", "amd64")
	cases := []struct {
		name string
		mod  func(*updateOffer)
	}{
		{"missing SHA", func(o *updateOffer) { o.Assets[0].Digest = "" }},
		{"other repo", func(o *updateOffer) { o.Assets[0].URL = strings.Replace(o.Assets[0].URL, "young/", "other/", 1) }},
		{"prerelease", func(o *updateOffer) { o.Preview = true }},
		{"other host", func(o *updateOffer) { o.Assets[0].URL = "https://evil.example/x.exe" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := offer
			x.Assets = append([]updateAsset(nil), x.Assets...)
			c.mod(&x)
			raw, _ := json.Marshal(x)
			client := githubUpdates(2 * time.Second)
			client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) { return fakeResponse(200, raw), nil })
			if _, err := queryGitHubReleaseAPI(context.Background(), client, repo, "v1.8", "amd64"); err == nil {
				t.Fatal("accepted bad release")
			}
		})
	}
	offer.Asset = offer.Assets[0]
	client := githubUpdates(2 * time.Second)
	client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) { return fakeResponse(200, exe), nil })
	if _, err := stageUpdate(context.Background(), client, t.TempDir(), repo, "amd64", offer); err == nil {
		t.Fatal("ARM binary passed x64 validation")
	}
	good := fixtureEXE(t, pe.IMAGE_FILE_MACHINE_AMD64)
	offer = releaseFixture(t, good, "v1.9.0", "amd64")
	offer.Asset = offer.Assets[0]
	client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) {
		bad := bytes.Clone(good)
		bad[len(bad)-1] ^= 1
		return fakeResponse(200, bad), nil
	})
	if _, err := stageUpdate(context.Background(), client, t.TempDir(), repo, "amd64", offer); err == nil {
		t.Fatal("wrong digest accepted")
	}
	client.Transport = fakeGitHub(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "github.com" {
			t.Fatal("left the allowlist")
		}
		res := fakeResponse(302, nil)
		res.Header.Set("Location", "https://evil.example/file")
		return res, nil
	})
	if _, err := getUpdate(context.Background(), client, offer.Asset.URL); err == nil {
		t.Fatal("external redirect accepted")
	}
}
