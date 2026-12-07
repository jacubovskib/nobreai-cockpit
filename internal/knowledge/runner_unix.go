//go:build unix

package knowledge

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

func (ExecRunner) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	if len(argv) == 0 {
		return nil, nil, -1, errors.New("comando vazio")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = pipeWait
	out, errOut := &capBuffer{max: maxStdout}, &capBuffer{max: maxStderr}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Start(); err != nil {
		return nil, nil, -1, err
	}
	werr := cmd.Wait()
	_ = killGroup(cmd)
	exit := cmd.ProcessState.ExitCode()
	if err := ctx.Err(); err != nil {
		return out.Bytes(), errOut.Bytes(), exit, err
	}
	var ee *exec.ExitError
	if werr != nil && !errors.As(werr, &ee) && !errors.Is(werr, exec.ErrWaitDelay) {
		return out.Bytes(), errOut.Bytes(), exit, werr
	}
	return out.Bytes(), errOut.Bytes(), exit, nil
}

// killGroup manda SIGKILL ao grupo do processo (pgid = pid, pelo Setpgid).
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
