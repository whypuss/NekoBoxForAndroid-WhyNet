// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package macos

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsKeyPath = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	internetOptSettingsChg  = 39
	internetOptRefresh      = 37
	windowsProxyOverride    = "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;192.168.*;<local>"
)

var (
	wininetDLL          = syscall.NewLazyDLL("wininet.dll")
	procInternetSetOptW = wininetDLL.NewProc("InternetSetOptionW")
)

func notifyInternetSettingsChanged() {
	_, _, _ = procInternetSetOptW.Call(0, internetOptSettingsChg, 0, 0)
	_, _, _ = procInternetSetOptW.Call(0, internetOptRefresh, 0, 0)
}

func ActiveNetworkServices() ([]string, error) {
	return []string{"Windows Internet Settings"}, nil
}

func EnableSystemProxy(host string, port int) ([]string, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, internetSettingsKeyPath, registry.SET_VALUE)
	if err != nil {
		return nil, fmt.Errorf("open Internet Settings registry: %w", err)
	}
	defer k.Close()

	proxyAddr := fmt.Sprintf("%s:%d", host, port)
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return nil, err
	}
	if err := k.SetStringValue("ProxyServer", proxyAddr); err != nil {
		return nil, err
	}
	_ = k.SetStringValue("ProxyOverride", windowsProxyOverride)
	notifyInternetSettingsChanged()
	return []string{"Windows Internet Settings"}, nil
}

func DisableSystemProxy() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKeyPath, registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
		return err
	}
	notifyInternetSettingsChanged()
	return nil
}

type SystemProxyStatus struct {
	Enabled  bool     `json:"enabled"`
	Host     string   `json:"host,omitempty"`
	Port     int      `json:"port,omitempty"`
	Services []string `json:"services,omitempty"`
}

func GetSystemProxyStatus() SystemProxyStatus {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return SystemProxyStatus{}
	}
	defer k.Close()

	en, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || en == 0 {
		return SystemProxyStatus{}
	}
	srv, _, _ := k.GetStringValue("ProxyServer")
	host, port := parseWindowsProxyServer(srv)
	return SystemProxyStatus{
		Enabled:  true,
		Host:     host,
		Port:     port,
		Services: []string{"Windows Internet Settings"},
	}
}

func parseWindowsProxyServer(srv string) (string, int) {
	s := strings.TrimSpace(srv)
	if s == "" {
		return "", 0
	}
	// Handle "http=127.0.0.1:2080;https=127.0.0.1:2080" or plain "127.0.0.1:2080"
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if idx := strings.Index(part, "="); idx >= 0 {
			part = part[idx+1:]
		}
		if h, pStr, err := net.SplitHostPort(part); err == nil {
			if p, err := strconv.Atoi(pStr); err == nil {
				return h, p
			}
		}
	}
	return s, 0
}
