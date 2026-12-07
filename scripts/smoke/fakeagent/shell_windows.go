//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// shellCommand entrega a linha crua ao cmd.exe: o escape de argumentos do Go
// (\") não vale para ele e quebraria as aspas do comando.
func shellCommand(cmd string) *exec.Cmd {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /s /c "` + cmd + `"`}
	return c
}
