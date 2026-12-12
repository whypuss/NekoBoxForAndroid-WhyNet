// SPDX-License-Identifier: GPL-3.0-or-later
//go:build !windows

package server

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func relaunchInstalledApp(dest string) {
	time.Sleep(250 * time.Millisecond)
	_ = exec.Command("/usr/bin/open", "-n", "-a", dest).Start()
	time.Sleep(200 * time.Millisecond)
	if ppid := os.Getppid(); ppid > 1 {
		_ = syscall.Kill(ppid, syscall.SIGTERM)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}
