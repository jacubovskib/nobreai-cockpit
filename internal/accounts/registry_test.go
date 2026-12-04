package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func i64(v int64) *int64 { return &v }

func reg(t *testing.T) Registry {
	t.Helper()
	var r Registry
	if err := r.SetDefault("pessoal"); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Account{Name: "empresa", ConfigDir: "/c/empresa"}, "/h/.claude"); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegistryAddRegras(t *testing.T) {
	var r Registry
	if err := r.Add(Account{Name: "empresa", ConfigDir: "/c/e"}, "/h/.claude"); err != ErrNoDefault {
		t.Fatalf("sem padrão: %v", err)
	}
	r = reg(t)
	for _, c := range []struct {
		a    Account
		want error
	}{
		{Account{Name: "Empresa X", ConfigDir: "/c/x"}, ErrName},
		{Account{Name: "empresa", ConfigDir: "/c/outra"}, ErrExists},
		{Account{Name: "outra", ConfigDir: "/c/empresa/"}, ErrExists},
		{Account{Name: "pessoal", ConfigDir: "/c/p"}, ErrExists},
		{Account{Name: "x", ConfigDir: "/h/.claude"}, ErrDefaultDir},
	} {
		if err := r.Add(c.a, "/h/.claude"); err != c.want {
			t.Fatalf("%v: got %v, want %v", c.a, err, c.want)
		}
	}
}

func TestRegistryRemoveRecusaEmUso(t *testing.T) {
	r := reg(t)
	r.Link(7, "empresa")
	if _, err := r.Remove("empresa"); err != ErrInUse {
		t.Fatalf("got %v", err)
	}
	r.Link(7, "")
	if a, err := r.Remove("empresa"); err != nil || a.ConfigDir != "/c/empresa" {
		t.Fatalf("got %v %v", a, err)
	}
	if _, err := r.Remove("pessoal"); err != ErrNotFound {
		t.Fatalf("padrão: %v", err)
	}
}

func TestRegistryEffectiveHerdaDoGrupo(t *testing.T) {
	r := reg(t)
	ps := []ProjectRef{{ID: 1, Path: "/w/grupo"}, {ID: 2, ParentID: i64(1), Path: "/w/grupo/api"}, {ID: 3, ParentID: i64(1), Path: "/w/grupo/meu"}, {ID: 4, Path: "/w/solto"}, {ID: 5}}
	r.Link(1, "empresa")
	r.Link(3, "pessoal")
	byID := map[int64]ProjectRef{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	for id, want := range map[int64]string{1: "empresa", 2: "empresa", 3: "pessoal", 4: "pessoal"} {
		if got := r.Effective(id, byID); got != want {
			t.Fatalf("projeto %d: %q, want %q", id, got, want)
		}
	}
	es := r.Entries(ps)
	if len(es) != 4 {
		t.Fatalf("grupo sem pasta não entra: %v", es)
	}
	if e, _ := Lookup(es, "/w/grupo/api/x"); e.ConfigDir != "/c/empresa" {
		t.Fatalf("api: %v", e)
	}
	if e, _ := Lookup(es, "/w/grupo/meu"); e.ConfigDir != "" {
		t.Fatalf("meu: %v", e)
	}
}

func TestWriteMapCabecalhoOrdemEPermissao(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "contas.map")
	if err := WriteMap(p, []MapEntry{{"/w", ""}, {"/w/a/b", "/c/e"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.HasPrefix(s, "# Gerado pelo NobreAI Cockpit") || strings.Index(s, "/w/a/b") > strings.Index(s, "/w\t\n") {
		t.Fatalf("conteúdo: %q", s)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", fi.Mode().Perm())
	}
	got, _ := ReadMap(p)
	if len(got) != 2 {
		t.Fatalf("relido: %v", got)
	}
}
