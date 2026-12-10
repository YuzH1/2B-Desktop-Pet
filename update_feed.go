package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const (
	updateFeedName = "2B-Update.json"
	maxUpdateFeed  = 16 << 10
)

type updateFeedAsset struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type updateFeed struct {
	Schema     int                        `json:"schema"`
	Repository string                     `json:"repository"`
	Version    string                     `json:"version"`
	Assets     map[string]updateFeedAsset `json:"assets"`
}

func staticReleaseFeedURL(repo string) string {
	return "https://github.com/" + repo + "/releases/latest/download/" + updateFeedName
}

func staticReleaseAssetURL(repo, tag, name string) string {
	return "https://github.com/" + repo + "/releases/download/" + tag + "/" + name
}

func queryUpdate(ctx context.Context, client *http.Client, repo, current, arch string) (updateOffer, error) {
	var empty updateOffer
	pinned, err := parseRepo(repo)
	if err != nil || pinned != repo {
		return empty, errors.New("更新仓库未配置。")
	}
	cur, ok := parseTag(current)
	if !ok {
		return empty, errors.New("当前版本号不正确。")
	}
	name := assetName(arch)
	if name == "" {
		return empty, errors.New("当前处理器不受支持。")
	}

	res, err := getUpdate(ctx, client, staticReleaseFeedURL(repo))
	if err != nil {
		var upstream *updateHTTPError
		// Repositories that have not yet uploaded a static feed still
		// work with the old protocol. Do NOT retry a blocked request
		// against the API, or silently ignore a present but invalid feed.
		if errors.As(err, &upstream) && upstream.status == http.StatusNotFound {
			return queryGitHubReleaseAPI(ctx, client, repo, current, arch)
		}
		return empty, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxUpdateFeed+1))
	if err != nil || len(raw) > maxUpdateFeed {
		return empty, errors.New("静态版本文件太大或读取失败。")
	}
	var feed updateFeed
	if json.Unmarshal(raw, &feed) != nil || feed.Schema != 1 || feed.Repository != repo {
		return empty, errors.New("静态版本文件格式或仓库不匹配；没有安装更新。")
	}
	next, ok := parseTag(feed.Version)
	if !ok {
		return empty, errors.New("静态版本文件没有有效的正式版版本号。")
	}
	if !next.newerThan(cur) {
		return empty, nil
	}
	spec, ok := feed.Assets[name]
	digest := "sha256:" + spec.SHA256
	if !ok || !validDigest(digest) || spec.Size <= 0 || spec.Size > maxExe {
		return empty, errors.New("此架构的更新文件缺少有效的校验值或大小。")
	}
	// The manifest cannot set arbitrary download URLs. The artifact is in
	// the pinned repository, at the stable numeric tag validated above.
	asset := updateAsset{Name: name, State: "uploaded", URL: staticReleaseAssetURL(repo, feed.Version, name), Digest: digest, Size: spec.Size}
	return updateOffer{Tag: feed.Version, Asset: asset}, nil
}
