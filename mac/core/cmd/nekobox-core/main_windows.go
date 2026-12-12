// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nekobox-mac/internal/engine"
	"nekobox-mac/internal/macos"
	"nekobox-mac/internal/server"
	"nekobox-mac/internal/store"
)

func generateSessionToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("neko-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:19850", "local HTTP API and UI listen address")
	dataDir := flag.String("data-dir", defaultDataDir(), "persistent data directory")
	yacdZip := flag.String("yacd-zip", "", "path to bundled yacd.zip (MetaCubeXD)")
	minimized := flag.Bool("minimized", false, "start minimized in system tray without opening UI window")
	noUI := flag.Bool("no-ui", false, "headless mode (no system tray or browser window)")
	showVersion := flag.Bool("version", false, "print tri-core version info and exit")
	flag.Parse()

	exePath, _ := os.Executable()
	if exePath != "" {
		// Clean up leftover binary from previous self-update.
		_ = os.Remove(exePath + ".old")
	}

	if absDir, err := filepath.Abs(*dataDir); err == nil {
		*dataDir = absDir
	}
	_ = os.MkdirAll(*dataDir, 0o755)

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	_ = os.Chdir(*dataDir)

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
		fmt.Printf("NekoBox-Windows %s\nsing-box: %s\nXray-core: %s\nMihomo: %s\n%s (%s / %s)\n",
			v.App, v.SingBox, v.Xray, v.Mihomo, v.Go, v.Arch, v.OS)
		return
	}

	apiToken := strings.TrimSpace(os.Getenv("NEKOBOX_API_TOKEN"))
	if apiToken == "" {
		apiToken = generateSessionToken()
	}

	srv := server.New(st, eng, exePath, apiToken)
	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		// Fallback to ephemeral loopback port if 19850 is already in use.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatalf("listen %s: %v", *listenAddr, err)
		}
	}

	httpServer := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Auto-connect if configured
	if st.Snapshot().Settings.AutoConnect && st.Snapshot().SelectedProfile > 0 {
		go func() {
			time.Sleep(400 * time.Millisecond)
			_ = eng.Start(st.Snapshot().SelectedProfile)
		}()
	}

	uiURL := fmt.Sprintf("http://%s/?token=%s", ln.Addr().String(), apiToken)
	quitCh := make(chan struct{}, 1)
	triggerQuit := func() {
		select {
		case quitCh <- struct{}{}:
		default:
		}
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		triggerQuit()
	}()

	go func() {
		log.Printf("NekoBox-Windows core listening on %s (data: %s)", uiURL, *dataDir)
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("http server error: %v", err)
		}
	}()

	if !*noUI {
		if !*minimized {
			go func() {
				time.Sleep(250 * time.Millisecond)
				openDesktopUI(uiURL, *dataDir)
			}()
		}
		runWindowsTray(
			func() { openDesktopUI(uiURL, *dataDir) },
			func() { triggerQuit() },
			quitCh,
		)
	} else {
		<-quitCh
	}

	log.Println("Shutting down NekoBox-Windows core...")
	_ = eng.Stop()
	_ = macos.DisableSystemProxy()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func defaultDataDir() string {
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "NekoBox")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "./nekobox-data"
	}
	return filepath.Join(home, "NekoBox")
}

func findBundledYacd() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "yacd.zip"),
		filepath.Join(dir, "assets", "yacd.zip"),
		filepath.Join(dir, "..", "assets", "yacd.zip"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// openDesktopUI opens the Liquid Glass Web UI in a standalone Edge/Chrome --app
// desktop window (no browser tabs/address bar), falling back to default browser.
func openDesktopUI(rawURL, dataDir string) {
	profileDir := filepath.Join(dataDir, "webview-profile")
	_ = os.MkdirAll(profileDir, 0o755)

	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, bin := range candidates {
		if bin == "" {
			continue
		}
		if _, err := os.Stat(bin); err == nil {
			cmd := exec.Command(bin,
				"--app="+rawURL,
				"--window-size=1080,740",
				"--user-data-dir="+profileDir,
				"--no-first-run",
				"--no-default-browser-check",
			)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Start(); err == nil {
				return
			}
		}
	}
	_ = macos.OpenURL(rawURL)
}
