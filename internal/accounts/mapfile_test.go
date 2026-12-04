package accounts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeMap(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "contas.map")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadMapIgnoraComentariosELinhasInvalidas(t *testing.T) {
	p := writeMap(t, "# comentário\n\n/w/empresa\t/c/empresa\nrelativo\t/c/x\n/w/pessoal\t\n/w/b\tc/relativo\n/w/fim/\t/c/fim/\n")
	got, err := ReadMap(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []MapEntry{{"/w/empresa", "/c/empresa"}, {"/w/pessoal", ""}, {"/w/fim", "/c/fim"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReadMapSemArquivo(t *testing.T) {
	got, err := ReadMap(filepath.Join(t.TempDir(), "nao-existe"))
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestReadMapExpandeHome(t *testing.T) {
	home, _ := os.UserHomeDir()
	got, _ := ReadMap(writeMap(t, "~/w/x\t~/.nobre/contas/empresa\n"))
	if len(got) != 1 || got[0].ProjectDir != home+"/w/x" || got[0].ConfigDir != home+"/.nobre/contas/empresa" {
		t.Fatalf("got %v", got)
	}
}

func TestLookupLimiteDeDiretorio(t *testing.T) {
	es := []MapEntry{{"/w/cliente", "/c/empresa"}}
	if _, ok := Lookup(es, "/w/cliente-x"); ok {
		t.Fatal("/w/cliente-x não pode casar /w/cliente")
	}
	if e, ok := Lookup(es, "/w/cliente/.worktrees/f"); !ok || e.ConfigDir != "/c/empresa" {
		t.Fatalf("subpasta: %v %v", e, ok)
	}
	if _, ok := Lookup(es, "/w/cliente"); !ok {
		t.Fatal("a própria pasta casa")
	}
}

func TestLookupMaisFundoVence(t *testing.T) {
	es := []MapEntry{{"/w", "/c/empresa"}, {"/w/meu", ""}}
	if e, ok := Lookup(es, "/w/meu/app"); !ok || e.ConfigDir != "" {
		t.Fatalf("got %v %v", e, ok)
	}
	if e, _ := Lookup(es, "/w/outro"); e.ConfigDir != "/c/empresa" {
		t.Fatalf("got %v", e)
	}
}

func TestApply(t *testing.T) {
	p := writeMap(t, "/w/empresa\t/c/empresa\n/w/pessoal\t\n")
	base := []string{"A=1", "CLAUDE_CONFIG_DIR=/herdado"}
	if got := Apply(slices.Clone(base), p, "/w/empresa/x"); !slices.Equal(got, []string{"A=1", "CLAUDE_CONFIG_DIR=/c/empresa"}) {
		t.Fatalf("empresa: %v", got)
	}
	if got := Apply(slices.Clone(base), p, "/w/pessoal"); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("padrão tira a variável: %v", got)
	}
	if got := Apply(slices.Clone(base), p, "/fora"); !slices.Equal(got, base) {
		t.Fatalf("fora do mapa fica igual: %v", got)
	}
	if got := Apply(slices.Clone(base), "", "/w/empresa"); !slices.Equal(got, base) {
		t.Fatalf("sem mapa fica igual: %v", got)
	}
}

func TestApplyWorktreeForaDoProjetoUsaOProjeto(t *testing.T) {
	p := writeMap(t, "/w/app\t/c/empresa\n")
	got := Apply([]string{"A=1"}, p, "/home/u/worktrees/app-x", "/w/app")
	if !slices.Equal(got, []string{"A=1", "CLAUDE_CONFIG_DIR=/c/empresa"}) {
		t.Fatalf("got %v", got)
	}
	// A pasta do terminal vem antes: uma entrada para ela vence a do projeto.
	p2 := writeMap(t, "/w/app\t/c/empresa\n/home/u/wt\t\n")
	if got := Apply([]string{"A=1"}, p2, "/home/u/wt", "/w/app"); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("got %v", got)
	}
	if v, ok := EnvMap(p, "", "/w/app/x"); !ok || v != "/c/empresa" {
		t.Fatalf("EnvMap = %q %v", v, ok)
	}
}
