//go:build unix

package pty

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	cpty "github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type unixPTY struct {
	ptmx *os.File
	cmd  *exec.Cmd
}

func startPTY(spec StartSpec) (ptyProc, error) {
	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	// StartWithSize já define Setsid+Setctty.
	ptmx, err := cpty.StartWithSize(cmd, &cpty.Winsize{Cols: spec.Cols, Rows: spec.Rows})
	if err != nil {
		return nil, err
	}
	ptmx, err = pollable(ptmx)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	return &unixPTY{ptmx: ptmx, cmd: cmd}, nil
}

// pollable recria o master em modo não bloqueante: assim Close interrompe o
// leitor e Write aceita prazo. (As ioctls do creack/pty chamam Fd(), que deixa
// o arquivo bloqueante; por isso o redimensionamento usa SyscallConn.)
func pollable(f *os.File) (*os.File, error) {
	nfd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	name := f.Name()
	_ = f.Close()
	if err := syscall.SetNonblock(nfd, true); err != nil {
		_ = syscall.Close(nfd)
		return nil, err
	}
	return os.NewFile(uintptr(nfd), name), nil
}

func (u *unixPTY) PID() int                      { return u.cmd.Process.Pid }
func (u *unixPTY) Read(p []byte) (int, error)    { return u.ptmx.Read(p) }
func (u *unixPTY) Close() error                  { return u.ptmx.Close() }
func (u *unixPTY) Terminate()                    { _ = syscall.Kill(-u.cmd.Process.Pid, syscall.SIGTERM) }
func (u *unixPTY) ForceKill()                    { _ = syscall.Kill(-u.cmd.Process.Pid, syscall.SIGKILL) }

func (u *unixPTY) Write(p []byte, timeout time.Duration) error {
	_ = u.ptmx.SetWriteDeadline(time.Now().Add(timeout))
	_, err := u.ptmx.Write(p)
	return err
}

func (u *unixPTY) Resize(cols, rows uint16) error {
	rc, err := u.ptmx.SyscallConn()
	if err != nil {
		return err
	}
	var ierr error
	if err := rc.Control(func(fd uintptr) {
		ierr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
	}); err != nil {
		return err
	}
	return ierr
}

func (u *unixPTY) Wait() int {
	_ = u.cmd.Wait()
	code := u.cmd.ProcessState.ExitCode()
	if ws, ok := u.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	return code
}
