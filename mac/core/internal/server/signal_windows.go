// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package server

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func relaunchInstalledApp(dest string) {
	time.Sleep(250 * time.Millisecond)
	cmd := exec.Command(dest)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}
