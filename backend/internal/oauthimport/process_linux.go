//go:build linux

package oauthimport

import (
	"os/exec"
	"syscall"
)

func stopWithParent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
