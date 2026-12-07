//go:build windows

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32PTY              = windows.NewLazySystemDLL("kernel32.dll")
	procUpdateProcThreadAttr = kernel32PTY.NewProc("UpdateProcThreadAttribute")
)

func updatePseudoConsoleAttr(al *windows.ProcThreadAttributeListContainer, hpc windows.Handle) error {
	r1, _, err := procUpdateProcThreadAttr.Call(
		uintptr(unsafe.Pointer(al.List())),
		0,
		uintptr(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE),
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if r1 == 0 {
		return err
	}
	return nil
}

type winPTY struct {
	pid  int
	hpc  windows.Handle
	inW  windows.Handle
	outR windows.Handle
	proc windows.Handle
	job  windows.Handle

	mu     sync.Mutex
	closed bool
}

func startPTY(spec StartSpec) (ptyProc, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("conpty pipe entrada: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, fmt.Errorf("conpty pipe saída: %w", err)
	}

	var hpc windows.Handle
	coord := windows.Coord{X: int16(spec.Cols), Y: int16(spec.Rows)}
	if err := windows.CreatePseudoConsole(coord, inR, outW, 0, &hpc); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		_ = windows.CloseHandle(outW)
		return nil, fmt.Errorf("CreatePseudoConsole: %w", err)
	}
	// O ConPTY já assumiu as pontas inR e outW; fechamos nossas cópias.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)

	cleanupPipes := func() {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
	}

	al, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		cleanupPipes()
		return nil, fmt.Errorf("ProcThreadAttributeList: %w", err)
	}
	defer al.Delete()
	if err := updatePseudoConsoleAttr(al, hpc); err != nil {
		cleanupPipes()
		return nil, fmt.Errorf("atualizar atributo ConPTY: %w", err)
	}

	argv := append([]string(nil), spec.Argv...)
	if resolved := resolveWinExe(argv[0], spec.Env); resolved != "" {
		argv[0] = resolved
	}
	cmdLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		cleanupPipes()
		return nil, err
	}
	var dirPtr *uint16
	if spec.Dir != "" {
		if dirPtr, err = windows.UTF16PtrFromString(spec.Dir); err != nil {
			cleanupPipes()
			return nil, err
		}
	}
	envBlock := createEnvBlock(spec.Env)
	var envPtr *uint16
	if len(envBlock) > 0 {
		envPtr = &envBlock[0]
	}

	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = al.List()
	// Sem handles padrão explícitos (nulos), o filho herda os redirecionados de
	// quem o criou (serviço, CI, go test) e escreve fora do pseudoconsole.
	si.Flags |= windows.STARTF_USESTDHANDLES
	var pi windows.ProcessInformation

	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcess(nil, cmdLine, nil, nil, false, flags, envPtr, dirPtr, &si.StartupInfo, &pi); err != nil {
		cleanupPipes()
		return nil, fmt.Errorf("CreateProcess ConPTY: %w", err)
	}

	job, jobErr := createKillJob()
	if jobErr == nil {
		if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		cleanupPipes()
		return nil, fmt.Errorf("ResumeThread ConPTY: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	return &winPTY{
		pid:  int(pi.ProcessId),
		hpc:  hpc,
		inW:  inW,
		outR: outR,
		proc: pi.Process,
		job:  job,
	}, nil
}

func createKillJob() (windows.Handle, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func createEnvBlock(env []string) []uint16 {
	if len(env) == 0 {
		return nil
	}
	var out []uint16
	for _, kv := range env {
		if kv == "" {
			continue
		}
		out = append(out, utf16.Encode([]rune(kv))...)
		out = append(out, 0)
	}
	out = append(out, 0)
	return out
}

func resolveWinExe(name string, env []string) string {
	if filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
		return name
	}
	var pathVal, pathExt string
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(k, "PATH") {
			pathVal = v
		} else if strings.EqualFold(k, "PATHEXT") {
			pathExt = v
		}
	}
	if pathVal != "" {
		exts := []string{".exe", ".cmd", ".bat", ".com"}
		if pathExt != "" {
			var parsed []string
			for _, e := range strings.Split(pathExt, ";") {
				e = strings.TrimSpace(e)
				if e != "" {
					parsed = append(parsed, strings.ToLower(e))
				}
			}
			if len(parsed) > 0 {
				exts = parsed
			}
		}
		hasExt := filepath.Ext(name) != ""
		for _, d := range strings.Split(pathVal, ";") {
			d = strings.TrimSpace(d)
			if d == "" {
				continue
			}
			if hasExt {
				p := filepath.Join(d, name)
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p
				}
				continue
			}
			for _, ext := range exts {
				p := filepath.Join(d, name+ext)
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p
				}
			}
		}
	}
	if lp, err := exec.LookPath(name); err == nil {
		return lp
	}
	return name
}

func (w *winPTY) PID() int { return w.pid }

func (w *winPTY) Read(p []byte) (int, error) {
	w.mu.Lock()
	h := w.outR
	closed := w.closed
	w.mu.Unlock()
	if closed || h == 0 {
		return 0, io.EOF
	}
	var n uint32
	err := windows.ReadFile(h, p, &n, nil)
	if err != nil {
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) || errors.Is(err, windows.ERROR_INVALID_HANDLE) {
			return int(n), io.EOF
		}
		return int(n), err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func (w *winPTY) Write(p []byte, timeout time.Duration) error {
	w.mu.Lock()
	h := w.inW
	closed := w.closed
	w.mu.Unlock()
	if closed || h == 0 {
		return ErrEnded
	}
	done := make(chan error, 1)
	go func() {
		rem := p
		for len(rem) > 0 {
			var n uint32
			if err := windows.WriteFile(h, rem, &n, nil); err != nil {
				done <- err
				return
			}
			rem = rem[n:]
		}
		done <- nil
	}()
	if timeout <= 0 {
		return <-done
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		_ = windows.CancelIoEx(h, nil)
		return os.ErrDeadlineExceeded
	}
}

func (w *winPTY) Resize(cols, rows uint16) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.hpc == 0 {
		return ErrEnded
	}
	return windows.ResizePseudoConsole(w.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

func (w *winPTY) Terminate() {
	// Envia Ctrl+C ao pseudoconsole; se o processo não sair dentro de
	// killGrace, ForceKill derruba o Job Object inteiro.
	_ = w.Write([]byte{0x03}, 500*time.Millisecond)
}

func (w *winPTY) ForceKill() {
	w.mu.Lock()
	job := w.job
	proc := w.proc
	w.mu.Unlock()
	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
	}
	if proc != 0 {
		_ = windows.TerminateProcess(proc, 1)
	}
}

func (w *winPTY) Wait() int {
	_, _ = windows.WaitForSingleObject(w.proc, windows.INFINITE)
	var code uint32
	if err := windows.GetExitCodeProcess(w.proc, &code); err != nil {
		return -1
	}
	// Fecha o ConPTY para que o pipe de saída esgote o buffer e devolva EOF ao leitor.
	w.mu.Lock()
	if w.hpc != 0 {
		windows.ClosePseudoConsole(w.hpc)
		w.hpc = 0
	}
	w.mu.Unlock()
	return int(code)
}

func (w *winPTY) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	hpc, inW, outR, job, proc := w.hpc, w.inW, w.outR, w.job, w.proc
	w.hpc, w.inW, w.outR, w.job, w.proc = 0, 0, 0, 0, 0
	w.mu.Unlock()

	if hpc != 0 {
		windows.ClosePseudoConsole(hpc)
	}
	if inW != 0 {
		_ = windows.CloseHandle(inW)
	}
	if outR != 0 {
		_ = windows.CancelIoEx(outR, nil)
		_ = windows.CloseHandle(outR)
	}
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
	if proc != 0 {
		_ = windows.CloseHandle(proc)
	}
	return nil
}
