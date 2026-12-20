package runner

import (
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"os"
	"path/filepath"
	"testing"
)

func TestScopedFiles(t *testing.T) {
	root := t.TempDir()
	files := Scope{"api.go": "back", "ui.ts": "front"}
	_, digest, e := files.Read(root)
	if e != nil {
		t.Fatal(e)
	}
	f := orchestrator.Flow{Worktree: root, Tree: digest, Plan: orchestrator.Plan{Steps: []orchestrator.Step{{ID: "back"}}}}
	if _, e = files.Apply(f, map[string]string{"ui.ts": "bad"}); e == nil {
		t.Fatal("outra área")
	}
	hash, e := files.Apply(f, map[string]string{"api.go": "ok"})
	if e != nil || hash == digest {
		t.Fatal(e)
	}
	if _, e = files.Apply(f, map[string]string{"api.go": "overwrite"}); e == nil {
		t.Fatal("árvore alterada")
	}
	if e = os.Symlink(t.TempDir(), filepath.Join(root, "link")); e == nil {
		if _, _, e = (Scope{"link/file": "back"}).Read(root); e == nil {
			t.Fatal("link externo")
		}
	}
}
