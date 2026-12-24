//go:build windows

package tools

import "os/exec"

func detachFromTerminal(cmd *exec.Cmd) {}
