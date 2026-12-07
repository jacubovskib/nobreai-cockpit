//go:build unix

package launch

import (
	"os/exec"
	"syscall"
)

func detachLaunchCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
