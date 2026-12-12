// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package macos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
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

func (u *Updater) setProgress(fn func(*UpdateProgress)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(&u.progress)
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

func makeUpdateHTTPClient(proxyPort int, timeout time.Duration) *http.Client {
	tr := &http.Transport{}
	if proxyPort > 0 {
		if pu, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func (u *Updater) Check(ctx context.Context, currentVersion, appPath string, proxyPort int) (*UpdateCheckResult, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", u.repo)
	client := makeUpdateHTTPClient(proxyPort, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NekoBox-Windows-Updater")
	resp, err := client.Do(req)
	if err != nil && proxyPort > 0 {
		client = makeUpdateHTTPClient(0, 15*time.Second)
		resp, err = client.Do(req)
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

	wantArch := "amd64"
	switch runtime.GOARCH {
	case "arm64":
		wantArch = "arm64"
	case "386":
		wantArch = "x86"
	}
	var best *UpdateAsset
	var sumsURL string
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if lower == "sha256sums.txt" {
			sumsURL = a.BrowserDownloadURL
		}
		if strings.HasSuffix(lower, ".exe") && strings.Contains(lower, wantArch) {
			best = &UpdateAsset{
				Name:        a.Name,
				Arch:        wantArch,
				Size:        a.Size,
				DownloadURL: a.BrowserDownloadURL,
			}
		}
	}
	latestVer := NormalizeVersion(rel.TagName)
	target := ResolveInstallTarget(appPath)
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
		InstallTarget:    target,
		CanInPlaceUpdate: best != nil && target != "",
		CheckedAt:        time.Now().Unix(),
	}, nil
}

type ApplyRequest struct {
	Version       string `json:"version"`
	AssetName     string `json:"assetName"`
	DownloadURL   string `json:"downloadUrl"`
	SHA256SumsURL string `json:"sha256SumsUrl"`
}

func (u *Updater) StartApply(req ApplyRequest, currentVersion, appPath string, proxyPort int, beforeExit func()) error {
	if !IsAllowedUpdateURL(req.DownloadURL) {
		return errors.New("disallowed update URL")
	}
	u.mu.Lock()
	if u.progress.Active {
		u.mu.Unlock()
		return errors.New("update already in progress")
	}
	u.progress = UpdateProgress{
		Active:        true,
		Stage:         "downloading",
		TargetVersion: req.Version,
		AssetName:     req.AssetName,
		InstallTarget: ResolveInstallTarget(appPath),
		Message:       "正在下载新版本...",
	}
	u.mu.Unlock()

	go u.runApply(req, appPath, proxyPort, beforeExit)
	return nil
}

func (u *Updater) runApply(req ApplyRequest, appPath string, proxyPort int, beforeExit func()) {
	fail := func(err error) {
		u.setProgress(func(p *UpdateProgress) {
			p.Active = false
			p.Stage = "error"
			p.Error = err.Error()
			p.Message = "更新失败: " + err.Error()
		})
	}

	target := ResolveInstallTarget(appPath)
	if target == "" {
		fail(errors.New("cannot resolve current exe path"))
		return
	}
	newPath := target + ".new"
	oldPath := target + ".old"

	client := makeUpdateHTTPClient(proxyPort, 5*time.Minute)
	resp, err := client.Get(req.DownloadURL)
	if err != nil && proxyPort > 0 {
		resp, err = makeUpdateHTTPClient(0, 5*time.Minute).Get(req.DownloadURL)
	}
	if err != nil {
		fail(err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail(fmt.Errorf("download HTTP %d", resp.StatusCode))
		return
	}

	f, err := os.Create(newPath)
	if err != nil {
		fail(err)
		return
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	_ = f.Close()
	if err != nil {
		_ = os.Remove(newPath)
		fail(err)
		return
	}

	if req.SHA256SumsURL != "" && IsAllowedUpdateURL(req.SHA256SumsURL) {
		u.setProgress(func(p *UpdateProgress) {
			p.Stage = "verifying"
			p.Message = "正在校验 SHA-256..."
		})
		if sr, err := client.Get(req.SHA256SumsURL); err == nil {
			body, _ := io.ReadAll(io.LimitReader(sr.Body, 64*1024))
			_ = sr.Body.Close()
			gotHex := hex.EncodeToString(h.Sum(nil))
			for _, line := range strings.Split(string(body), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && filepath.Base(fields[1]) == req.AssetName {
					if !strings.EqualFold(fields[0], gotHex) {
						_ = os.Remove(newPath)
						fail(fmt.Errorf("SHA-256 mismatch: got %s want %s", gotHex, fields[0]))
						return
					}
				}
			}
		}
	}

	u.setProgress(func(p *UpdateProgress) {
		p.Stage = "installing"
		p.Percent = 95
		p.Message = "正在替换程序并重启..."
	})
	_ = os.Remove(oldPath)
	if err := os.Rename(target, oldPath); err != nil {
		_ = os.Remove(newPath)
		fail(err)
		return
	}
	if err := os.Rename(newPath, target); err != nil {
		_ = os.Rename(oldPath, target)
		fail(err)
		return
	}
	if beforeExit != nil {
		beforeExit()
	}
	cmd := exec.Command(target)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
	os.Exit(0)
}
