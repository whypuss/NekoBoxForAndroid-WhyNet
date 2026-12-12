// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package macos

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runRegistryKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const runRegistryValueName = "NekoBox"

func SetLaunchAtLogin(enabled bool, appPath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		_ = k.DeleteValue(runRegistryValueName)
		return nil
	}
	if appPath == "" {
		if exe, err := os.Executable(); err == nil {
			appPath = exe
		}
	}
	return k.SetStringValue(runRegistryValueName, fmt.Sprintf(`"%s" --minimized`, appPath))
}

func IsLaunchAtLoginEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(runRegistryValueName)
	return err == nil && strings.TrimSpace(val) != ""
}

func CanUseTUN() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

type SystemInfo struct {
	OSVersion string `json:"osVersion"`
	Arch      string `json:"arch"`
	ChipLabel string `json:"chipLabel"`
	IsRoot    bool   `json:"isRoot"`
	CanTUN    bool   `json:"canTun"`
}

func GetSystemInfo() SystemInfo {
	v := windows.RtlGetVersion()
	osVer := fmt.Sprintf("Windows %d.%d (Build %d)", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 {
		osVer = fmt.Sprintf("Windows 11 (Build %d)", v.BuildNumber)
	} else if v.MajorVersion == 10 {
		osVer = fmt.Sprintf("Windows 10 (Build %d)", v.BuildNumber)
	}
	chipLabel := "Windows x64 (amd64)"
	switch runtime.GOARCH {
	case "arm64":
		chipLabel = "Windows ARM64"
	case "386":
		chipLabel = "Windows x86 (32-bit)"
	}
	elevated := CanUseTUN()
	return SystemInfo{
		OSVersion: osVer,
		Arch:      runtime.GOARCH,
		ChipLabel: chipLabel,
		IsRoot:    elevated,
		CanTUN:    elevated,
	}
}

func OpenURL(rawURL string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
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
		OSMajor:         11,
		Arch:            si.Arch,
		ChipLabel:       si.ChipLabel,
		NetworkServices: []string{"Windows Internet Settings"},
		TunLaunchCmd:    "右键点击 NekoBox.exe -> 以管理员身份运行",
	}
	if strings.EqualFold(serviceMode, "tun") && !si.CanTUN {
		st.NeedsGuide = true
		st.BlockingIssues = append(st.BlockingIssues, "Windows TUN 模式需要管理员权限（或切换为「系统代理」模式免管理员运行）")
	}
	return st
}

func OpenSystemSettings(pane string) error {
	target := "ms-settings:network-proxy"
	switch strings.ToLower(strings.TrimSpace(pane)) {
	case "network", "proxy":
		target = "ms-settings:network-proxy"
	case "startup", "login":
		target = "ms-settings:startupapps"
	}
	return OpenURL(target)
}
