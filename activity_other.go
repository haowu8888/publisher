//go:build !windows

package main

import "os/exec"

func hideProbe(_ *exec.Cmd) {}
