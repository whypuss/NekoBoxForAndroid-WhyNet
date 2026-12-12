// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package macos

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func SetLaunchAtLogin(enabled bool, _ string) error {
	if _, err := os.Stat("/etc/init.d/nekobox"); err != nil {
		return nil
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	return exec.Command("/etc/init.d/nekobox", action).Run()
}

func IsLaunchAtLoginEnabled() bool {
	if _, err := os.Stat("/etc/init.d/nekobox"); err != nil {
		return false
	}
	return exec.Command("/etc/init.d/nekobox", "enabled").Run() == nil
}

func CanUseTUN() bool {
	return os.Geteuid() == 0
}

type SystemInfo struct {
	OSVersion string `json:"osVersion"`
	Arch      string `json:"arch"`
	ChipLabel string `json:"chipLabel"`
	IsRoot    bool   `json:"isRoot"`
	CanTUN    bool   `json:"canTun"`
}

func detectLinuxOSVersion() string {
	for _, path := range []string{"/etc/openwrt_release", "/etc/os-release"} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "DISTRIB_DESCRIPTION=") || strings.HasPrefix(line, "PRETTY_NAME=") {
				_, val, _ := strings.Cut(line, "=")
				val = strings.Trim(val, `"'`)
				if val != "" {
					return val
				}
			}
		}
	}
	return "OpenWrt / Linux"
}

func GetSystemInfo() SystemInfo {
	chip := "Linux " + runtime.GOARCH
	switch runtime.GOARCH {
	case "amd64":
		chip = "OpenWrt / Linux x86_64"
	case "arm64":
		chip = "OpenWrt / Linux ARM64 (aarch64)"
	case "arm":
		chip = "OpenWrt / Linux ARMv7"
	case "mipsle":
		chip = "OpenWrt / Linux MIPSLE"
	case "mips":
		chip = "OpenWrt / Linux MIPS"
	}
	isRoot := os.Geteuid() == 0
	return SystemInfo{
		OSVersion: detectLinuxOSVersion(),
		Arch:      runtime.GOARCH,
		ChipLabel: chip,
		IsRoot:    isRoot,
		CanTUN:    isRoot,
	}
}

func OpenURL(_ string) error {
	return nil
}

func ClearQuarantine(_ string) bool {
	return false
}

func InstallToApplications(srcAppPath string) (string, error) {
	return srcAppPath, nil
}

type PermissionStatus struct {
	AppPath          string   `json:"appPath"`
	InApplications   bool     `json:"inApplications"`
	InReadOnlyVolume bool     `json:"inReadOnlyVolume"`
	HasQuarantine    bool     `json:"hasQuarantine"`
	IsSigned         bool     `json:"isSigned"`
	IsDeveloperID    bool     `json:"isDeveloperId"`
	IsRoot           bool     `json:"isRoot"`
	CanTUN           bool     `json:"canTun"`
	OSVersion        string   `json:"osVersion"`
	OSMajor          int      `json:"osMajor"`
	Arch             string   `json:"arch"`
	ChipLabel        string   `json:"chipLabel"`
	NetworkServices  []string `json:"networkServices"`
	NeedsGuide       bool     `json:"needsGuide"`
	BlockingIssues   []string `json:"blockingIssues"`
	Reasons          []string `json:"reasons"`
	QuarantineCmd    string   `json:"quarantineCmd"`
	TunLaunchCmd     string   `json:"tunLaunchCmd"`
}

func InspectPermissions(appPath, serviceMode string) PermissionStatus {
	si := GetSystemInfo()
	if appPath == "" {
		if exe, err := os.Executable(); err == nil {
			appPath = exe
		}
	}
	st := PermissionStatus{
		AppPath:         appPath,
		InApplications:  true,
		IsSigned:        true,
		IsRoot:          si.IsRoot,
		CanTUN:          si.CanTUN,
		OSVersion:       si.OSVersion,
		OSMajor:         24,
		Arch:            si.Arch,
		ChipLabel:       si.ChipLabel,
		NetworkServices: []string{"OpenWrt / Linux Network"},
		TunLaunchCmd:    "/etc/init.d/nekobox restart",
	}
	if strings.EqualFold(serviceMode, "tun") && !si.CanTUN {
		st.NeedsGuide = true
		st.BlockingIssues = append(st.BlockingIssues, "TUN 模式需要 root 权限运行")
	}
	return st
}

func OpenSystemSettings(_ string) error {
	return nil
}
