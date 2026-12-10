package main

import (
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Default channel may be pinned by the maintainer at build time:
// -ldflags "-X main.releaseRepo=OWNER/REPO".
var releaseRepo string
var appVersion = "v1.9.4"

const (
	repoConfig  = "2B-update-repo.txt"
	updateState = "selected.json"
	maxExe      = 40 << 20
)

var (
	repoPart = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	tagExpr  = regexp.MustCompile(`^v(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5}))?$`)
)

type version [3]int

func parseTag(tag string) (version, bool) {
	var v version
	in := tagExpr.FindStringSubmatch(tag)
	if in == nil {
		return v, false
	}
	v[0], _ = strconv.Atoi(in[1])
	v[1], _ = strconv.Atoi(in[2])
	v[2], _ = strconv.Atoi(in[4])
	return v, true
}

func (v version) newerThan(b version) bool {
	for i := range v {
		if v[i] != b[i] {
			return v[i] > b[i]
		}
	}
	return false
}

func parseRepo(s string) (string, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "\uFEFF"))
	if strings.HasPrefix(s, "https://github.com/") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "https://github.com/"), "/")
	}
	p := strings.Split(s, "/")
	if len(p) != 2 {
		return "", errors.New("更新源必须是 GitHub 仓库的 owner/repo。")
	}
	for _, part := range p {
		if !repoPart.MatchString(part) || part == "." || part == ".." {
			return "", errors.New("更新源包含无效的仓库名。")
		}
	}
	return strings.ToLower(s), nil
}

func configuredRepo(exeDir string) (string, error) {
	if releaseRepo != "" {
		return parseRepo(releaseRepo)
	}
	in, err := readSmall(filepath.Join(exeDir, repoConfig), 1024)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if len(strings.TrimSpace(string(in))) == 0 {
		return "", nil
	}
	return parseRepo(string(in))
}

func readSmall(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, n+1))
	if err == nil && int64(len(buf)) > n {
		err = errors.New("更新设置太大。")
	}
	return buf, err
}

func assetName(arch string) string {
	switch arch {
	case "amd64":
		return "2B-Desktop-Pet-x64.exe"
	case "arm64":
		return "2B-Desktop-Pet-ARM64.exe"
	default:
		return ""
	}
}

type updateAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type updateOffer struct {
	Tag     string        `json:"tag_name"`
	Draft   bool          `json:"draft"`
	Preview bool          `json:"prerelease"`
	Assets  []updateAsset `json:"assets"`
	Asset   updateAsset   `json:"-"`
}

func githubTransportURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	default:
		return false
	}
}

func githubUpdates(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || !githubTransportURL(req.URL) || req.Method != "GET" {
			return errors.New("更新下载被重定向到不受信任的地址。")
		}
		return nil
	}}
}

type updateHTTPError struct {
	status      int
	rateLimited bool
}

func (e *updateHTTPError) Error() string {
	switch {
	case e.rateLimited:
		return "GitHub 暂时限制请求频率，请稍后再试。"
	case e.status == http.StatusForbidden:
		return "GitHub 拒绝了更新请求（403）。不一定是限流；请检查 GitHub 发行页是否能打开。"
	case e.status == http.StatusNotFound:
		return "更新文件不可访问，或还没有公开的正式发行版。"
	default:
		return fmt.Sprintf("GitHub 返回 HTTP %d。", e.status)
	}
}

func getUpdate(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	u, err := url.Parse(address)
	if err != nil || !githubTransportURL(u) {
		return nil, errors.New("更新地址不是受信任的 GitHub HTTPS 地址。")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "2B-Desktop-Pet/"+appVersion)
	if u.Host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		rateLimited := res.StatusCode == http.StatusTooManyRequests ||
			(res.StatusCode == http.StatusForbidden &&
				(res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != ""))
		return nil, &updateHTTPError{status: res.StatusCode, rateLimited: rateLimited}
	}
	return res, nil
}

func queryGitHubReleaseAPI(ctx context.Context, client *http.Client, repo, current, arch string) (updateOffer, error) {
	var offer updateOffer
	pinned, err := parseRepo(repo)
	if err != nil || pinned != repo {
		return offer, errors.New("更新仓库未配置。")
	}
	cur, ok := parseTag(current)
	if !ok {
		return offer, errors.New("当前版本号不正确。")
	}
	res, err := getUpdate(ctx, client, "https://api.github.com/repos/"+repo+"/releases/latest")
	if err != nil {
		return offer, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return offer, errors.New("GitHub 的发行信息太大或读取失败。")
	}
	if err = json.Unmarshal(body, &offer); err != nil {
		return offer, errors.New("GitHub 发行信息无法识别。")
	}
	next, ok := parseTag(offer.Tag)
	if !ok || offer.Draft || offer.Preview {
		return offer, errors.New("只支持带版本号的正式发行版。")
	}
	if !next.newerThan(cur) {
		return updateOffer{}, nil
	}
	want := assetName(arch)
	if want == "" {
		return offer, errors.New("当前处理器不受支持。")
	}
	for _, a := range offer.Assets {
		if a.Name != want || a.State != "uploaded" {
			continue
		}
		u, e := url.Parse(a.URL)
		expected := "/" + repo + "/releases/download/" + offer.Tag + "/" + want
		if e != nil || !githubTransportURL(u) || u.Host != "github.com" || u.RawQuery != "" ||
			u.RawPath != "" || !strings.EqualFold(u.Path, expected) {
			return offer, errors.New("更新文件不属于指定的 GitHub 发行版。")
		}
		if !validDigest(a.Digest) || a.Size <= 0 || a.Size > maxExe {
			return offer, errors.New("更新文件缺少有效的 SHA-256 或大小信息。")
		}
		offer.Asset = a
		return offer, nil
	}
	return offer, errors.New("这个正式发行版没有适合此电脑的 EXE。")
}

func validDigest(s string) bool {
	if len(s) != len("sha256:")+64 || !strings.HasPrefix(s, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(s[len("sha256:"):])
	return err == nil
}

func validateExecutable(path, arch string) error {
	f, err := pe.Open(path)
	if err != nil {
		return errors.New("下载文件不是可用的 Windows 程序。")
	}
	defer f.Close()
	h, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	machine := uint16(pe.IMAGE_FILE_MACHINE_AMD64)
	if arch == "arm64" {
		machine = pe.IMAGE_FILE_MACHINE_ARM64
	}
	if !ok || h.Subsystem != 2 || f.FileHeader.Machine != machine || assetName(arch) == "" {
		return errors.New("下载文件与当前 Windows 架构不匹配。")
	}
	return nil
}

type installRecord struct {
	Tag    string `json:"tag"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

func installPath(root string, data installRecord, arch string) (string, error) {
	if _, ok := parseTag(data.Tag); !ok || !validDigest(data.Digest) ||
		data.Size <= 0 || data.Size > maxExe || assetName(arch) == "" {
		return "", errors.New("保存的更新记录无效。")
	}
	return filepath.Join(root, data.Tag, assetName(arch)), nil
}

func matchesFile(path string, d installRecord, arch string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, d.Size+1))
	if err != nil {
		return err
	}
	if n != d.Size || !strings.EqualFold("sha256:"+hex.EncodeToString(h.Sum(nil)), d.Digest) {
		return errors.New("更新文件 SHA-256 或长度校验失败。")
	}
	return validateExecutable(path, arch)
}

func stageUpdate(ctx context.Context, client *http.Client, root, repo, arch string, offer updateOffer) (installRecord, error) {
	d := installRecord{offer.Tag, offer.Asset.Digest, offer.Asset.Size}
	dest, err := installPath(root, d, arch)
	if err != nil {
		return d, err
	}
	if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return d, err
	}
	if matchesFile(dest, d, arch) == nil {
		return d, atomicUpdateWrite(filepath.Join(filepath.Dir(dest), repoConfig), []byte(repo+"\n"))
	}
	out, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return d, err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	res, err := getUpdate(ctx, client, offer.Asset.URL)
	if err != nil {
		return d, err
	}
	defer res.Body.Close()
	n, err := io.Copy(out, io.LimitReader(res.Body, d.Size+1))
	if err != nil {
		return d, err
	}
	if n != d.Size {
		return d, errors.New("下载长度与发行版信息不符。")
	}
	if err = out.Close(); err != nil {
		return d, err
	}
	if err = matchesFile(out.Name(), d, arch); err != nil {
		return d, err
	}
	if err = os.Rename(out.Name(), dest); err != nil {
		return d, err
	}
	if err = atomicUpdateWrite(filepath.Join(filepath.Dir(dest), repoConfig), []byte(repo+"\n")); err != nil {
		return d, err
	}
	return d, nil
}

func atomicUpdateWrite(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func managedUpdate(root, current, arch string) string {
	_, path := managedSelection(root, current, arch)
	return path
}

func managedSelection(root, current, arch string) (installRecord, string) {
	body, err := readSmall(filepath.Join(root, updateState), 4096)
	if err != nil {
		return installRecord{}, ""
	}
	var d installRecord
	if json.Unmarshal(body, &d) != nil {
		return installRecord{}, ""
	}
	installed, ok := parseTag(d.Tag)
	running, currentOK := parseTag(current)
	if !ok || !currentOK || !installed.newerThan(running) {
		return installRecord{}, ""
	}
	path, err := installPath(root, d, arch)
	if err != nil || matchesFile(path, d, arch) != nil {
		return installRecord{}, ""
	}
	return d, path
}
