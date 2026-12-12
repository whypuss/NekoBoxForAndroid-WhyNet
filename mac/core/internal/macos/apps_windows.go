// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package macos

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type InstalledApp struct {
	Name        string `json:"name"`
	BundleID    string `json:"bundleId"`
	ProcessName string `json:"processName"`
	Path        string `json:"path"`
	IsSystem    bool   `json:"isSystem"`
	Category    string `json:"category"` // china, overseas, other
}

func ExtraProcessNamesForBundle(_ string) []string {
	return nil
}

func LookupInstalledAppsByBundleID() map[string]InstalledApp {
	apps := ListInstalledApps()
	m := make(map[string]InstalledApp, len(apps))
	for _, a := range apps {
		m[a.BundleID] = a
	}
	return m
}

func ListInstalledApps() []InstalledApp {
	roots := []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		filepath.Join(os.Getenv("LocalAppData"), "Programs"),
	}
	seen := map[string]struct{}{}
	var out []InstalledApp

	for _, root := range roots {
		if root == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(root, e.Name())
			sub, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, f := range sub {
				if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), ".exe") {
					continue
				}
				lower := strings.ToLower(f.Name())
				if strings.Contains(lower, "unins") || strings.Contains(lower, "update") || strings.Contains(lower, "crash") {
					continue
				}
				if _, dup := seen[lower]; dup {
					continue
				}
				seen[lower] = struct{}{}
				name := strings.TrimSuffix(f.Name(), filepath.Ext(f.Name()))
				out = append(out, InstalledApp{
					Name:        name,
					BundleID:    lower,
					ProcessName: f.Name(),
					Path:        filepath.Join(dir, f.Name()),
					Category:    classifyWindowsApp(lower),
				})
				if len(out) >= 200 {
					break
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func classifyWindowsApp(lowerExe string) string {
	china := []string{"wechat", "weixin", "qq", "dingtalk", "feishu", "lark", "wps", "baidu", "bilibili", "douyin", "cloudmusic", "youku", "iqiyi"}
	for _, k := range china {
		if strings.Contains(lowerExe, k) {
			return "china"
		}
	}
	overseas := []string{"telegram", "discord", "slack", "spotify", "chrome", "msedge", "firefox", "cursor", "code", "steam"}
	for _, k := range overseas {
		if strings.Contains(lowerExe, k) {
			return "overseas"
		}
	}
	return "other"
}
