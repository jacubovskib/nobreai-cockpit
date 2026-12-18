package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/codex"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// codexSetup monta o driver do Codex só com pastas temporárias: HOME,
// CODEX_HOME e o PATH de busca nunca apontam para o ~/.codex nem para o codex
// instalados na máquina.
func codexSetup(t *testing.T, e *setupEnv, withBin bool) (hooks, rules, instructions string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	home := filepath.Join(base, "codex-home")
	t.Setenv("CODEX_HOME", home)
	binDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if withBin {
		if err := os.WriteFile(filepath.Join(binDir, adapter.ExeName("codex")), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	nobre := filepath.Join(base, "nobre", adapter.ExeName("nobre"))
	if err := os.MkdirAll(filepath.Dir(nobre), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nobre, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := codex.New(nil, adapter.Deps{})
	a.SetPaths(codex.Paths{Home: home, SearchPATH: func() string { return binDir }})
	e.d.Drivers = []adapter.Adapter{a}
	e.d.NobreBin = nobre
	return filepath.Join(home, "hooks.json"), filepath.Join(home, "rules", "nobreai-cockpit.rules"), filepath.Join(home, "AGENTS.md")
}

func TestSetupCodexInstallsAndRemoves(t *testing.T) {
	e := newSetupEnv(t)
	hooks, rules, instructions := codexSetup(t, e, true)
	cwd := t.TempDir()

	r := e.run(t, "127.0.0.1:1", "", cwd, "--dry-run")
	if r.code != 0 || !strings.Contains(r.stdout, "[dry-run] Ganchos do Codex seriam gravados em "+hooks) {
		t.Fatalf("dry-run: %+v", r)
	}
	for _, p := range []string{hooks, rules, instructions} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("dry-run gravou %s", p)
		}
	}

	r = e.run(t, "127.0.0.1:1", "", cwd)
	if r.code != 0 || !strings.Contains(r.stdout, "✓ Ganchos do Codex gravados em "+hooks) ||
		!strings.Contains(r.stdout, "rode /hooks para aprovar") {
		t.Fatalf("setup: %+v", r)
	}
	for _, p := range []string{hooks, rules, instructions} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(hooks); !strings.Contains(string(b), testpath.Esc(adapter.QuoteCommandBin(e.d.NobreBin)+" hook codex SessionStart")) {
		t.Fatalf("hooks sem o nobre do setup: %s", b)
	}

	r = e.run(t, "127.0.0.1:1", "", cwd, "--remover")
	if r.code != 0 {
		t.Fatalf("remover: %+v", r)
	}
	for _, p := range []string{hooks, rules, instructions} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s continua", p)
		}
	}
}

func TestSetupCodexNotFoundSkips(t *testing.T) {
	e := newSetupEnv(t)
	hooks, rules, _ := codexSetup(t, e, false)
	r := e.run(t, "127.0.0.1:1", "", t.TempDir())
	if r.code != 0 || strings.Count(r.stdout, "Codex não encontrado") != 1 {
		t.Fatalf("setup: %+v", r)
	}
	for _, p := range []string{hooks, rules} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("instalou sem codex: %s", p)
		}
	}
}
