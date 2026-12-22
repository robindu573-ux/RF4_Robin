package main

import (
	"os/exec"
	"syscall"
)

// detach garde le serveur en vie quand la fenêtre de start.cmd se ferme.
func detach(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow,
		HideWindow:    true,
	}
}
