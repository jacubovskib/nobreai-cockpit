//go:build windows

package pty

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWindowsConPTYStartOutputAndExit(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close()

	tm, err := m.Start(StartSpec{
		Argv:   []string{"cmd.exe", "/c", "echo ola-conpty && exit /b 7"},
		Cols:   80,
		Rows:   24,
		Origin: "plataforma",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap, ch, cancel := tm.Subscribe()
	defer cancel()
	var buf bytes.Buffer
	buf.Write(snap)
	for b := range ch {
		buf.Write(b)
	}
	select {
	case <-tm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("timeout esperando fim do terminal ConPTY")
	}
	if !strings.Contains(buf.String(), "ola-conpty") {
		t.Fatalf("saída sem ola-conpty: %q", buf.String())
	}
	info := tm.Info()
	if info.ExitCode == nil || *info.ExitCode != 7 {
		t.Fatalf("exit_code = %v, esperava 7", info.ExitCode)
	}
}

func TestWindowsConPTYResizeAndKill(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close()

	tm, err := m.Start(StartSpec{
		Argv:   []string{"cmd.exe", "/c", "ping -n 30 127.0.0.1 >nul"},
		Cols:   80,
		Rows:   24,
		Origin: "plataforma",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := tm.Resize(120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if info := tm.Info(); info.Cols != 120 || info.Rows != 40 {
		t.Fatalf("tamanho = %dx%d, esperava 120x40", info.Cols, info.Rows)
	}
	if err := m.Kill(tm.Info().ID); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	select {
	case <-tm.Done():
	case <-time.After(8 * time.Second):
		t.Fatal("terminal não encerrou após Kill")
	}
	if info := tm.Info(); info.EndReason != EndKilled {
		t.Fatalf("end_reason = %q, esperava %q", info.EndReason, EndKilled)
	}
}
