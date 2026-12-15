package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
)

type memShareFakeGit struct {
	gitinfo.Exec
	locs map[string]gitinfo.Location
}

func (g memShareFakeGit) Locate(dir string) gitinfo.Location {
	if loc, ok := g.locs[dir]; ok {
		return loc
	}
	return gitinfo.Location{}
}

func TestSharedMemoryUsaRepositorioPrincipal(t *testing.T) {
	probe := t.TempDir()
	if err := os.Symlink(probe, filepath.Join(probe, "lnk")); err != nil {
		t.Skipf("os.Symlink indisponível: %v", err)
	}
	e := newRotEnv(t)
	e.s.deps.DataDir = t.TempDir()

	wt := filepath.Join(e.projDir, ".worktrees", "feat")
	e.s.deps.Git = memShareFakeGit{
		locs: map[string]gitinfo.Location{
			wt: {Root: wt, Main: e.projDir},
		},
	}

	notice := e.s.shareMemory(e.proj.ID, wt, "bravonix", "nobretech")
	if notice != "" {
		t.Fatalf("notice inesperado: %q", notice)
	}

	slug, ok := accounts.ProjectSlug(e.projDir)
	if !ok {
		t.Fatal("ProjectSlug falhou")
	}
	canonical := filepath.Join(e.s.deps.DataDir, "memoria-contas", slug)
	for _, cfg := range []string{e.brav, e.nobre} {
		memDir := filepath.Join(cfg, "projects", slug, "memory")
		st, err := os.Lstat(memDir)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s deveria ser ligação simbólica (err=%v)", memDir, err)
		}
		target, err := os.Readlink(memDir)
		if err != nil || !accounts.SameDir(target, canonical) {
			t.Fatalf("%s aponta para %q, quero %q", memDir, target, canonical)
		}
	}
}

func TestPruneSharedMemory(t *testing.T) {
	probe := t.TempDir()
	if err := os.Symlink(probe, filepath.Join(probe, "lnk")); err != nil {
		t.Skipf("os.Symlink indisponível: %v", err)
	}
	e := newRotEnv(t)
	e.s.deps.DataDir = t.TempDir()

	if notice := e.s.shareMemory(e.proj.ID, e.projDir, "bravonix", "nobretech"); notice != "" {
		t.Fatalf("notice inesperado: %q", notice)
	}

	slug, _ := accounts.ProjectSlug(e.projDir)
	nobreMem := filepath.Join(e.nobre, "projects", slug, "memory")
	if err := os.WriteFile(filepath.Join(nobreMem, "nota.md"), []byte("fica"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Tirar "nobretech" da lista da empresa
	e.company.ClaudeAccounts = []string{"bravonix"}
	if _, err := e.st.UpdateCompany(e.company); err != nil {
		t.Fatal(err)
	}

	e.s.pruneSharedMemory()

	st, err := os.Lstat(nobreMem)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		t.Fatalf("nobretech deveria ter virado pasta real após sair da lista (err=%v)", err)
	}
	b, err := os.ReadFile(filepath.Join(nobreMem, "nota.md"))
	if err != nil || string(b) != "fica" {
		t.Fatalf("cópia da memória não preservada: %q (err=%v)", string(b), err)
	}

	// bravonix continua ligada
	bravMem := filepath.Join(e.brav, "projects", slug, "memory")
	st, err = os.Lstat(bravMem)
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("bravonix deveria continuar ligada (err=%v)", err)
	}
}
