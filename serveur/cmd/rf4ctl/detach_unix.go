//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach garde le serveur en vie quand le terminal se ferme.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
