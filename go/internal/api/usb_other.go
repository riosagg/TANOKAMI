//go:build !windows

package api

import "os/exec"

func hideUSBWindow(cmd *exec.Cmd) {}
