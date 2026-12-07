//go:build windows

package knowledge

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExecRunnerWindowsOutputAndCancel(t *testing.T) {
	out, _, code, err := (ExecRunner{}).Run(context.Background(), []string{"cmd.exe", "/c", "echo ola-windows"}, t.TempDir(), nil)
	if err != nil || code != 0 || !strings.Contains(string(out), "ola-windows") {
		t.Fatalf("Run: code=%d err=%v out=%q", code, err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, _, err = (ExecRunner{}).Run(ctx, []string{"cmd.exe", "/c", "ping -n 30 127.0.0.1 >nul"}, t.TempDir(), nil)
	if err == nil {
		t.Fatal("esperava erro de deadline")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("cancelamento demorou demais: %v", time.Since(start))
	}
}
