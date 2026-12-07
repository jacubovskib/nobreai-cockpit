//go:build unix

package main

import (
	"os/exec"
	"os/signal"
	"syscall"
)

func ignoreSigpipe() {
	signal.Ignore(syscall.SIGPIPE)
}

func detachStatuslineCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
