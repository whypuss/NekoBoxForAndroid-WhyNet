// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package macos

type InstalledApp struct {
	Name        string `json:"name"`
	BundleID    string `json:"bundleId"`
	ProcessName string `json:"processName"`
	Path        string `json:"path"`
	IsSystem    bool   `json:"isSystem"`
	Category    string `json:"category"`
}

func ExtraProcessNamesForBundle(_ string) []string {
	return nil
}

func LookupInstalledAppsByBundleID() map[string]InstalledApp {
	return map[string]InstalledApp{}
}

func ListInstalledApps() []InstalledApp {
	return nil
}
