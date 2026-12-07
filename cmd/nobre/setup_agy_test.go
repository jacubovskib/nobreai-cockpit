package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/agy"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func agySetup(t *testing.T, e *setupEnv, withBin bool) (manifest, hooks, rules string) {
	t.Helper()
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "nobreai-cockpit")
	manifest = filepath.Join(pluginDir, "plugin.json")
	hooks = filepath.Join(pluginDir, "hooks.json")
	rules = filepath.Join(pluginDir, "rules", "AGENTS.md")
	bin := filepath.Join(home, "bin", "agy")
	if withBin {
		os.MkdirAll(filepath.Dir(bin), 0o755)
		os.WriteFile(bin, []byte("x"), 0o755)
	}
	nobre := filepath.Join(home, "bin", "nobre")
	os.MkdirAll(filepath.Dir(nobre), 0o755)
	os.WriteFile(nobre, []byte("x"), 0o755)
	a := agy.New(nil, adapter.Deps{})
	a.SetPaths(agy.Paths{PluginDir: pluginDir, AgyBin: bin})
	e.d.Drivers = []adapter.Adapter{a}
	e.d.NobreBin = nobre
	return manifest, hooks, rules
}

func TestSetupAgyInstallsAndRemoves(t *testing.T) {
	e := newSetupEnv(t)
	manifest, hooks, rules := agySetup(t, e, true)
	cwd := t.TempDir()

	r := e.run(t, "127.0.0.1:1", "", cwd, "--dry-run")
	if r.code != 0 || !strings.Contains(r.stdout, "[dry-run] Hooks do Antigravity seriam gravados em "+hooks) {
		t.Fatalf("dry-run: %+v", r)
	}
	if _, err := os.Stat(hooks); err == nil {
		t.Fatal("dry-run gravou")
	}

	r = e.run(t, "127.0.0.1:1", "", cwd)
	if r.code != 0 || !strings.Contains(r.stdout, "✓ Hooks do Antigravity gravados em "+hooks) {
		t.Fatalf("setup: %+v", r)
	}
	for _, p := range []string{manifest, hooks, rules} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(hooks); !strings.Contains(string(b), testpath.Esc(adapter.QuoteCommandBin(e.d.NobreBin)+" hook agy SessionStart")) {
		t.Fatalf("hooks sem o nobre do setup: %s", b)
	}

	r = e.run(t, "127.0.0.1:1", "", cwd, "--remover")
	if r.code != 0 {
		t.Fatalf("remover: %+v", r)
	}
	for _, p := range []string{manifest, hooks, rules} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s continua", p)
		}
	}
}

func TestSetupAgyNotFoundSkips(t *testing.T) {
	e := newSetupEnv(t)
	_, hooks, _ := agySetup(t, e, false)
	r := e.run(t, "127.0.0.1:1", "", t.TempDir())
	if r.code != 0 || strings.Count(r.stdout, "Antigravity não encontrado") != 1 {
		t.Fatalf("setup: %+v", r)
	}
	if _, err := os.Stat(hooks); err == nil {
		t.Fatal("instalou sem agy")
	}
}
