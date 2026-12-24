//go:build !windows

package usercmd

import "os/exec"

func hideWindow(*exec.Cmd) {}
