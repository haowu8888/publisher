package main

import (
	"os/exec"
	"syscall"
)

func hideProbe(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
