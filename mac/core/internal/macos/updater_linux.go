// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package macos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultUpdateRepo = "whypuss/nekobox"
)

type UpdateAsset struct {
	Name        string `json:"name"`
	Arch        string `json:"arch"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"downloadUrl"`
}

type UpdateCheckResult struct {
	CurrentVersion   string       `json:"currentVersion"`
	LatestVersion    string       `json:"latestVersion"`
	LatestTag        string       `json:"latestTag"`
	HasUpdate        bool         `json:"hasUpdate"`
	ReleaseName      string       `json:"releaseName"`
	ReleaseNotes     string       `json:"releaseNotes"`
	ReleaseURL       string       `json:"releaseUrl"`
	PublishedAt      string       `json:"publishedAt"`
	Asset            *UpdateAsset `json:"asset,omitempty"`
	SHA256SumsURL    string       `json:"sha256SumsUrl,omitempty"`
	InstallTarget    string       `json:"installTarget"`
	CanInPlaceUpdate bool         `json:"canInPlaceUpdate"`
	CheckedAt        int64        `json:"checkedAt"`
}

type UpdateProgress struct {
	Active          bool   `json:"active"`
	Stage           string `json:"stage"`
	TargetVersion   string `json:"targetVersion,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	Percent         int    `json:"percent"`
	Message         string `json:"message,omitempty"`
	Error           string `json:"error,omitempty"`
	InstallTarget   string `json:"installTarget,omitempty"`
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type Updater struct {
	repo     string
	mu       sync.RWMutex
	progress UpdateProgress
}

func NewUpdater(repo string) *Updater {
	if strings.TrimSpace(repo) == "" {
		repo = DefaultUpdateRepo
	}
	return &Updater{
		repo:     repo,
		progress: UpdateProgress{Stage: "idle"},
	}
}

func (u *Updater) Status() UpdateProgress {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.progress
}

func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	return v
}

func CompareSemver(a, b string) int {
	pa := strings.Split(NormalizeVersion(a), ".")
	pb := strings.Split(NormalizeVersion(b), ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func IsAllowedUpdateURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "github.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

func ResolveInstallTarget(appPath string) string {
	if strings.TrimSpace(appPath) != "" {
		return appPath
	}
	exe, _ := os.Executable()
	return exe
}

func (u *Updater) Check(ctx context.Context, currentVersion, appPath string, proxyPort int) (*UpdateCheckResult, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", u.repo)
	tr := &http.Transport{}
	if proxyPort > 0 {
		if pu, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NekoBox-OpenWrt-Updater")
	resp, err := client.Do(req)
	if err != nil && proxyPort > 0 {
		resp, err = (&http.Client{Timeout: 15 * time.Second}).Do(req)
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api HTTP %d", resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}

	wantArch := runtime.GOARCH
	if wantArch == "arm" {
		wantArch = "armv7"
	}
	var best *UpdateAsset
	var sumsURL string
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if lower == "sha256sums.txt" {
			sumsURL = a.BrowserDownloadURL
		}
		if strings.Contains(lower, "openwrt") && strings.Contains(lower, wantArch) && strings.HasSuffix(lower, ".tar.gz") {
			best = &UpdateAsset{
				Name:        a.Name,
				Arch:        wantArch,
				Size:        a.Size,
				DownloadURL: a.BrowserDownloadURL,
			}
		}
	}
	latestVer := NormalizeVersion(rel.TagName)
	return &UpdateCheckResult{
		CurrentVersion:   NormalizeVersion(currentVersion),
		LatestVersion:    latestVer,
		LatestTag:        rel.TagName,
		HasUpdate:        CompareSemver(currentVersion, latestVer) < 0,
		ReleaseName:      rel.Name,
		ReleaseNotes:     rel.Body,
		ReleaseURL:       rel.HTMLURL,
		PublishedAt:      rel.PublishedAt,
		Asset:            best,
		SHA256SumsURL:    sumsURL,
		InstallTarget:    ResolveInstallTarget(appPath),
		CanInPlaceUpdate: false,
		CheckedAt:        time.Now().Unix(),
	}, nil
}

type ApplyRequest struct {
	Version       string `json:"version"`
	AssetName     string `json:"assetName"`
	DownloadURL   string `json:"downloadUrl"`
	SHA256SumsURL string `json:"sha256SumsUrl"`
}

func (u *Updater) StartApply(_ ApplyRequest, _, _ string, _ int, _ func()) error {
	return errors.New("OpenWrt 请在路由器 SSH 执行一键升级脚本更新")
}
