package api

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// O Codex sob o PTY do Cockpit abre sem tela alternativa: é o histórico do
// xterm que rola. Vale para conversa nova, com prompt e retomada.
func TestPtyArgvCodexSemTelaAlternativa(t *testing.T) {
	for _, c := range []struct {
		agent    string
		in, want []string
	}{
		{"codex", []string{"/bin/codex"}, []string{"/bin/codex", "--no-alt-screen"}},
		{"codex", []string{"/bin/codex", "--model", "m", "corrija"}, []string{"/bin/codex", "--no-alt-screen", "--model", "m", "corrija"}},
		{"codex", []string{"/bin/codex", "resume", "abc"}, []string{"/bin/codex", "--no-alt-screen", "resume", "abc"}},
		{"codex", []string{"/bin/codex", "--no-alt-screen", "resume", "abc"}, []string{"/bin/codex", "--no-alt-screen", "resume", "abc"}},
		// depois de "--" é prompt, não flag
		{"codex", []string{"/bin/codex", "--", "--no-alt-screen"}, []string{"/bin/codex", "--no-alt-screen", "--", "--no-alt-screen"}},
		{"claude", []string{"/bin/claude", "--resume", "abc"}, []string{"/bin/claude", "--resume", "abc"}},
		{"codex", nil, nil},
	} {
		in := append([]string(nil), c.in...)
		if got := ptyArgv(c.agent, c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ptyArgv(%s, %v) = %v, quer %v", c.agent, c.in, got, c.want)
		}
		if !reflect.DeepEqual(c.in, in) {
			t.Errorf("ptyArgv mudou a entrada: %v", c.in)
		}
	}
}

// Todo terminal do Codex passa por startTerminal: o processo recebe a flag.
func TestStartTerminalCodexSemTelaAlternativa(t *testing.T) {
	e := newRotEnv(t)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	e.s.deps.Terminals = mgr
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + out + ".tmp && mv " + out + ".tmp " + out + "\nsleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.startTerminal(pty.StartSpec{Argv: []string{bin, "resume", "abc"}, Dir: dir,
		Env: []string{"PATH=/bin:/usr/bin"}, Agent: "codex"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(out)
		if err == nil {
			if got := strings.Fields(string(b)); !reflect.DeepEqual(got, []string{"--no-alt-screen", "resume", "abc"}) {
				t.Fatalf("args = %v", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("o processo não gravou os argumentos")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
