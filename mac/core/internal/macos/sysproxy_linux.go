// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package macos

// On OpenWrt / Linux routers, traffic is routed via TUN gateway or LAN mixed proxy
// rather than desktop browser system proxy settings.

func ActiveNetworkServices() ([]string, error) {
	return []string{"OpenWrt / Linux Network"}, nil
}

func EnableSystemProxy(_ string, _ int) ([]string, error) {
	return []string{"OpenWrt / Linux Network"}, nil
}

func DisableSystemProxy() error {
	return nil
}

type SystemProxyStatus struct {
	Enabled  bool     `json:"enabled"`
	Host     string   `json:"host,omitempty"`
	Port     int      `json:"port,omitempty"`
	Services []string `json:"services,omitempty"`
}

func GetSystemProxyStatus() SystemProxyStatus {
	return SystemProxyStatus{}
}
