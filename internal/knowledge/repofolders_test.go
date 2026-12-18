package knowledge

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func TestSyncRepoFolder(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repoDir := t.TempDir()
	adrDir := filepath.Join(repoDir, "docs", "adr")
	if err := os.MkdirAll(adrDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(adrDir, "0001-auth-oidc.md")
	if err := os.WriteFile(f1, []byte("# ADR-001 Auth OIDC\n\n## Decisão\nUsar Google OIDC Internal.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := st.CreateProject("cockpit", repoDir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 19, 30, 0, 0, time.UTC)
	folder, err := st.AddRepoFolder(p.ID, "docs/adr", now)
	if err != nil {
		t.Fatal(err)
	}

	res, err := SyncRepoFolder(st, folder.ID, now)
	if err != nil {
		t.Fatalf("SyncRepoFolder: %v", err)
	}
	if res.Synced != 1 || res.Added != 1 || res.Removed != 0 {
		t.Fatalf("resultado inesperado: %+v", res)
	}

	docs, err := st.ListDocuments(store.DocFilter{Status: domain.DocVerificado, AllScopes: true})
	if err != nil || len(docs) != 1 {
		t.Fatalf("esperava 1 doc verificado, veio %+v (err=%v)", docs, err)
	}
	if docs[0].DocKind != domain.DocKindADR || docs[0].Origin != domain.OriginRepoFolder {
		t.Fatalf("tipo/origem inesperados: kind=%s origin=%s", docs[0].DocKind, docs[0].Origin)
	}

	// Remove arquivo do disco e sincroniza: documento é podado.
	if err := os.Remove(f1); err != nil {
		t.Fatal(err)
	}
	res2, err := SyncRepoFolder(st, folder.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Synced != 0 || res2.Removed != 1 {
		t.Fatalf("esperava 1 removido, veio %+v", res2)
	}
}
