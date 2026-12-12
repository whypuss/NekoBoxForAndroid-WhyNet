// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nekobox-mac/internal/engine"
	"nekobox-mac/internal/server"
	"nekobox-mac/internal/store"
)

func main() {
	listenAddr := flag.String("listen", "0.0.0.0:19850", "HTTP Web UI and API listen address (default 0.0.0.0:19850 for OpenWrt LAN access)")
	dataDir := flag.String("data-dir", defaultDataDir(), "persistent data directory")
	yacdZip := flag.String("yacd-zip", "", "path to bundled yacd.zip (MetaCubeXD)")
	apiTokenFlag := flag.String("token", "", "optional API auth token (empty = open to LAN on OpenWrt)")
	showVersion := flag.Bool("version", false, "print tri-core version info and exit")
	flag.Parse()

	if absDir, err := filepath.Abs(*dataDir); err == nil {
		*dataDir = absDir
	}
	_ = os.MkdirAll(*dataDir, 0o755)

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	_ = os.Chdir(*dataDir)

	// On OpenWrt routers, default to AllowLAN=true so LAN devices can use the router proxy directly.
	if snap := st.Snapshot(); !snap.Settings.AllowLAN && isOpenWrt() {
		s := snap.Settings
		s.AllowLAN = true
		if os.Geteuid() == 0 && (s.ServiceMode == "" || s.ServiceMode == "system_proxy") {
			s.ServiceMode = "tun"
		}
		_, _ = st.UpdateSettings(s)
	}

	resolvedYacd := *yacdZip
	if resolvedYacd == "" {
		resolvedYacd = findBundledYacd()
	}

	eng, err := engine.New(st, *dataDir, resolvedYacd)
	if err != nil {
		log.Fatalf("init engine: %v", err)
	}

	if *showVersion {
		v := eng.Versions()
		fmt.Printf("NekoBox-OpenWrt %s\nsing-box: %s\nXray-core: %s\nMihomo: %s\n%s (%s / %s)\n",
			v.App, v.SingBox, v.Xray, v.Mihomo, v.Go, v.Arch, v.OS)
		return
	}

	apiToken := strings.TrimSpace(*apiTokenFlag)
	if apiToken == "" {
		apiToken = strings.TrimSpace(os.Getenv("NEKOBOX_API_TOKEN"))
	}

	exePath, _ := os.Executable()
	srv := server.New(st, eng, exePath, apiToken)
	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		log.Fatalf("listen %s: %v", *listenAddr, err)
	}

	httpServer := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Auto-connect on router boot if configured
	if st.Snapshot().Settings.AutoConnect && st.Snapshot().SelectedProfile > 0 {
		go func() {
			time.Sleep(500 * time.Millisecond)
			if err := eng.Start(st.Snapshot().SelectedProfile); err != nil {
				log.Printf("auto-connect failed: %v", err)
			}
		}()
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("NekoBox-OpenWrt listening on http://%s (data: %s)", ln.Addr().String(), *dataDir)
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("http server error: %v", err)
		}
	}()

	<-sigCh
	log.Println("Shutting down NekoBox-OpenWrt...")
	_ = eng.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func isOpenWrt() bool {
	_, err := os.Stat("/etc/openwrt_release")
	return err == nil
}

func defaultDataDir() string {
	if isOpenWrt() || os.Geteuid() == 0 {
		return "/etc/nekobox"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "./nekobox-data"
	}
	return filepath.Join(home, ".config", "nekobox")
}

func findBundledYacd() string {
	candidates := []string{
		"/usr/share/nekobox/yacd.zip",
		"/etc/nekobox/yacd.zip",
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "yacd.zip"),
			filepath.Join(dir, "..", "share", "nekobox", "yacd.zip"),
		)
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}
