package accounts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// abs é o testpath.Abs: no Windows o mapa só aceita caminho com unidade.
var abs = testpath.Abs

func writeMap(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "contas.map")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadMapIgnoraComentariosELinhasInvalidas(t *testing.T) {
	p := writeMap(t, "# comentário\n\n"+abs("/w/empresa")+"\t"+abs("/c/empresa")+"\nrelativo\t"+abs("/c/x")+"\n"+abs("/w/pessoal")+"\t\n"+abs("/w/b")+"\tc/relativo\n"+abs("/w/fim/")+"\t"+abs("/c/fim/")+"\n")
	got, err := ReadMap(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []MapEntry{{abs("/w/empresa"), abs("/c/empresa")}, {abs("/w/pessoal"), ""}, {abs("/w/fim"), abs("/c/fim")}}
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
	if len(got) != 1 || got[0].ProjectDir != filepath.Join(home, "w", "x") || got[0].ConfigDir != filepath.Join(home, ".nobre", "contas", "empresa") {
		t.Fatalf("got %v", got)
	}
}

func TestLookupLimiteDeDiretorio(t *testing.T) {
	es := []MapEntry{{abs("/w/cliente"), abs("/c/empresa")}}
	if _, ok := Lookup(es, abs("/w/cliente-x")); ok {
		t.Fatal("/w/cliente-x não pode casar /w/cliente")
	}
	if e, ok := Lookup(es, abs("/w/cliente/.worktrees/f")); !ok || e.ConfigDir != abs("/c/empresa") {
		t.Fatalf("subpasta: %v %v", e, ok)
	}
	if _, ok := Lookup(es, abs("/w/cliente")); !ok {
		t.Fatal("a própria pasta casa")
	}
}

func TestLookupMaisFundoVence(t *testing.T) {
	es := []MapEntry{{abs("/w"), abs("/c/empresa")}, {abs("/w/meu"), ""}}
	if e, ok := Lookup(es, abs("/w/meu/app")); !ok || e.ConfigDir != "" {
		t.Fatalf("got %v %v", e, ok)
	}
	if e, _ := Lookup(es, abs("/w/outro")); e.ConfigDir != abs("/c/empresa") {
		t.Fatalf("got %v", e)
	}
}

func TestApply(t *testing.T) {
	p := writeMap(t, abs("/w/empresa")+"\t"+abs("/c/empresa")+"\n"+abs("/w/pessoal")+"\t\n")
	base := []string{"A=1", "CLAUDE_CONFIG_DIR=/herdado"}
	if got := Apply(slices.Clone(base), p, abs("/w/empresa/x")); !slices.Equal(got, []string{"A=1", "CLAUDE_CONFIG_DIR=" + abs("/c/empresa")}) {
		t.Fatalf("empresa: %v", got)
	}
	if got := Apply(slices.Clone(base), p, abs("/w/pessoal")); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("padrão tira a variável: %v", got)
	}
	if got := Apply(slices.Clone(base), p, abs("/fora")); !slices.Equal(got, base) {
		t.Fatalf("fora do mapa fica igual: %v", got)
	}
	if got := Apply(slices.Clone(base), "", abs("/w/empresa")); !slices.Equal(got, base) {
		t.Fatalf("sem mapa fica igual: %v", got)
	}
}

func TestApplyWorktreeForaDoProjetoUsaOProjeto(t *testing.T) {
	p := writeMap(t, abs("/w/app")+"\t"+abs("/c/empresa")+"\n")
	got := Apply([]string{"A=1"}, p, abs("/home/u/worktrees/app-x"), abs("/w/app"))
	if !slices.Equal(got, []string{"A=1", "CLAUDE_CONFIG_DIR=" + abs("/c/empresa")}) {
		t.Fatalf("got %v", got)
	}
	// A pasta do terminal vem antes: uma entrada para ela vence a do projeto.
	p2 := writeMap(t, abs("/w/app")+"\t"+abs("/c/empresa")+"\n"+abs("/home/u/wt")+"\t\n")
	if got := Apply([]string{"A=1"}, p2, abs("/home/u/wt"), abs("/w/app")); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("got %v", got)
	}
	if v, ok := EnvMap(p, "", abs("/w/app/x")); !ok || v != abs("/c/empresa") {
		t.Fatalf("EnvMap = %q %v", v, ok)
	}
}
