//go:build !windows

package main

import "os/exec"

func shellCommand(cmd string) *exec.Cmd { return exec.Command("/bin/sh", "-c", cmd) }
