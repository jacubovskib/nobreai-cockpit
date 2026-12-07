//go:build unix

package knowledge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// script grava um sh de mentira em t.TempDir() e devolve o caminho.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agente.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// isolatedEnv é o ambiente dos scripts de mentira: HOME e XDG_CONFIG_HOME
// temporários (nunca os do usuário), o PATH do teste e os extras.
func isolatedEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	return append([]string{"HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}, extra...)
}

// readPID lê o pid que o script gravou (o pgid do grupo, com Setpgid).
func readPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(string(b)) != "" {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("o script não gravou o pid em %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// groupGone espera o grupo sumir: o sleep órfão fica zumbi até o init
// recolhê-lo, então a conferência repete por até 3 s.
func groupGone(t *testing.T, pgid int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			syscall.Kill(-pgid, syscall.SIGKILL)
			t.Fatalf("o grupo %d continua vivo (kill 0 = %v)", pgid, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAskTimeoutKillsGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	bin := script(t, `echo $$ > "`+pidFile+`"; sleep 30 & sleep 30; wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, _, err := ExecRunner{}.Run(ctx, []string{bin}, t.TempDir(), isolatedEnv(t))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Run levou %s", d)
	}
	groupGone(t, readPID(t, pidFile))
}

// Um filho em segundo plano que sobrevive ao processo principal também morre.
func TestRunnerKillsLeftovers(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	bin := script(t, `echo $$ > "`+pidFile+`"; sleep 30 > /dev/null 2>&1 & echo pronto`)
	out, _, exit, err := ExecRunner{}.Run(context.Background(), []string{bin}, t.TempDir(), isolatedEnv(t))
	if err != nil || exit != 0 || strings.TrimSpace(string(out)) != "pronto" {
		t.Fatalf("out=%q exit=%d err=%v", out, exit, err)
	}
	groupGone(t, readPID(t, pidFile))
}

// A saída passa de 1 MB e o stderr de 64 KB: o resto é lido e jogado fora,
// sem travar o processo.
func TestRunnerOutputCap(t *testing.T) {
	bin := script(t, `head -c 2097152 /dev/zero | tr '\0' x; head -c 200000 /dev/zero | tr '\0' e >&2; exit 3`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, errOut, exit, err := ExecRunner{}.Run(ctx, []string{bin}, t.TempDir(), isolatedEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1<<20 || len(errOut) != 64<<10 || exit != 3 {
		t.Fatalf("stdout %d, stderr %d, exit %d", len(out), len(errOut), exit)
	}
}

func TestRunnerDirAndEnv(t *testing.T) {
	dir := t.TempDir()
	bin := script(t, `pwd; echo "$NOBRE_TESTE"`)
	out, _, _, err := ExecRunner{}.Run(context.Background(), []string{bin}, dir, []string{"NOBRE_TESTE=sim", "PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if got := strings.Split(strings.TrimSpace(string(out)), "\n"); len(got) != 2 || (got[0] != dir && got[0] != real) || got[1] != "sim" {
		t.Fatalf("saída = %q", out)
	}
	if _, _, _, err := (ExecRunner{}).Run(context.Background(), []string{filepath.Join(dir, "nao-existe")}, dir, nil); err == nil {
		t.Fatal("binário inexistente sem erro")
	}
}

func TestAgentEnv(t *testing.T) {
	env := AgentEnv([]string{"HOME=/h", "PATH=/velho", "NOBRE_RESUME=NAC-1", "NOBRE_AGENT_PID=42", "NOBRE_ADDR=127.0.0.1:7499", "NOBRE_RESUMEX=fica"}, "/novo:/bin")
	want := []string{"HOME=/h", "NOBRE_ADDR=127.0.0.1:7499", "NOBRE_RESUMEX=fica", "PATH=/novo:/bin"}
	if !slices.Equal(env, want) {
		t.Fatalf("env = %q", env)
	}
}
