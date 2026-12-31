//go:build !linux

package oauthimport

import "os/exec"

func stopWithParent(cmd *exec.Cmd) {}
