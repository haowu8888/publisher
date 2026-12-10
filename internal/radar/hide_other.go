//go:build !windows

package radar

import "os/exec"

func hide(*exec.Cmd) {}
