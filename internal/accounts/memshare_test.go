package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requireSymlink(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(dir, "lnk")); err != nil {
		t.Skipf("os.Symlink indisponível: %v", err)
	}
}

func TestShareMemoryJuntaSemSobrescrever(t *testing.T) {
	requireSymlink(t)
	base := t.TempDir()
	canonical := filepath.Join(base, "canonical")
	backup := filepath.Join(base, "backup")
	dirA := filepath.Join(base, "acc-a", "memory")
	dirB := filepath.Join(base, "acc-b", "memory")

	if err := os.MkdirAll(dirA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "MEMORY.md"), []byte("- a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "x.md"), []byte("um"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "MEMORY.md"), []byte("- b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "x.md"), []byte("dois"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "y.md"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}

	members := []MemoryDir{
		{Account: "a", Dir: dirA},
		{Account: "b", Dir: dirB},
	}
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	rep, err := ShareMemory(canonical, backup, members, os.Symlink, now)
	if err != nil {
		t.Fatalf("ShareMemory: %v", err)
	}
	if len(rep.Linked) != 2 || len(rep.Copied) != 0 || len(rep.Skipped) != 0 {
		t.Fatalf("report = %+v", rep)
	}

	checkFile := func(path, want string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ler %s: %v", path, err)
		}
		if string(b) != want {
			t.Fatalf("%s = %q, quero %q", path, string(b), want)
		}
	}
	checkFile(filepath.Join(canonical, "x.md"), "um")
	checkFile(filepath.Join(canonical, "x.de-b.md"), "dois")
	checkFile(filepath.Join(canonical, "y.md"), "y")
	checkFile(filepath.Join(canonical, "MEMORY.md"), "- a\n- b\n")

	for _, d := range []string{dirA, dirB} {
		st, err := os.Lstat(d)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s deveria ser ligação simbólica (err=%v)", d, err)
		}
		target, err := os.Readlink(d)
		if err != nil || !SameDir(target, canonical) {
			t.Fatalf("%s aponta para %q, quero %q", d, target, canonical)
		}
	}

	// Backup tem o conteúdo antigo dos dois
	bakEntries, err := os.ReadDir(backup)
	if err != nil || len(bakEntries) != 2 {
		t.Fatalf("esperava 2 pastas de backup, achei %v (err=%v)", bakEntries, err)
	}

	// Segunda chamada: nada muda (sem variantes novas)
	rep2, err := ShareMemory(canonical, backup, members, os.Symlink, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ShareMemory 2: %v", err)
	}
	if len(rep2.Linked) != 2 {
		t.Fatalf("report 2 = %+v", rep2)
	}
	canEntries, err := os.ReadDir(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if len(canEntries) != 4 {
		t.Fatalf("esperava exatamente 4 arquivos em canonical, achei %d", len(canEntries))
	}
}

func TestShareMemoryNaoMexeEmLigacaoDoUsuario(t *testing.T) {
	requireSymlink(t)
	base := t.TempDir()
	canonical := filepath.Join(base, "canonical")
	backup := filepath.Join(base, "backup")
	dotfiles := filepath.Join(base, "dotfiles-memory")
	dirA := filepath.Join(base, "acc-a", "memory")

	if err := os.MkdirAll(dotfiles, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotfiles, "keep.md"), []byte("meu"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dirA), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, dirA); err != nil {
		t.Fatal(err)
	}

	rep, err := ShareMemory(canonical, backup, []MemoryDir{{Account: "a", Dir: dirA}}, os.Symlink, time.Now())
	if err != nil {
		t.Fatalf("ShareMemory: %v", err)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0] != "a" {
		t.Fatalf("esperava Skipped=[a], veio %+v", rep)
	}
	target, err := os.Readlink(dirA)
	if err != nil || !SameDir(target, dotfiles) {
		t.Fatalf("ligação do usuário foi alterada: %q (err=%v)", target, err)
	}
	b, err := os.ReadFile(filepath.Join(dotfiles, "keep.md"))
	if err != nil || string(b) != "meu" {
		t.Fatalf("conteúdo do usuário alterado: %q (err=%v)", string(b), err)
	}
}

func TestShareMemoryContaSemMemoria(t *testing.T) {
	requireSymlink(t)
	base := t.TempDir()
	canonical := filepath.Join(base, "canonical")
	backup := filepath.Join(base, "backup")
	dirA := filepath.Join(base, "acc-a", "projects", "-p", "memory")

	rep, err := ShareMemory(canonical, backup, []MemoryDir{{Account: "a", Dir: dirA}}, os.Symlink, time.Now())
	if err != nil {
		t.Fatalf("ShareMemory: %v", err)
	}
	if len(rep.Linked) != 1 || rep.Linked[0] != "a" {
		t.Fatalf("report = %+v", rep)
	}
	st, err := os.Lstat(dirA)
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("pasta inexistente deveria virar ligação")
	}
}

func TestShareMemorySemLigacao(t *testing.T) {
	base := t.TempDir()
	canonical := filepath.Join(base, "canonical")
	backup := filepath.Join(base, "backup")
	dirA := filepath.Join(base, "acc-a", "memory")
	dirB := filepath.Join(base, "acc-b", "memory")

	if err := os.MkdirAll(dirA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "x.md"), []byte("inicial"), 0o600); err != nil {
		t.Fatal(err)
	}

	failSym := func(target, link string) error { return errors.New("symlink bloqueado") }
	members := []MemoryDir{{Account: "a", Dir: dirA}, {Account: "b", Dir: dirB}}
	now := time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)

	rep, err := ShareMemory(canonical, backup, members, failSym, now)
	if err != nil {
		t.Fatalf("ShareMemory 1: %v", err)
	}
	if len(rep.Copied) != 2 || len(rep.Linked) != 0 {
		t.Fatalf("report 1 = %+v", rep)
	}

	// Editar x.md só em B e sincronizar -> A recebe a edição, sem variante
	if err := os.WriteFile(filepath.Join(dirB, "x.md"), []byte("editado-b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareMemory(canonical, backup, members, failSym, now.Add(time.Minute)); err != nil {
		t.Fatalf("ShareMemory 2: %v", err)
	}
	gotA, err := os.ReadFile(filepath.Join(dirA, "x.md"))
	if err != nil || string(gotA) != "editado-b" {
		t.Fatalf("A não recebeu edição de B: %q (err=%v)", string(gotA), err)
	}
	entries, err := os.ReadDir(dirA)
	if err != nil || len(entries) != 1 {
		t.Fatalf("não deveria criar variante quando só um lado mudou: %v", entries)
	}

	// Editar nos dois -> os dois conteúdos presentes
	if err := os.WriteFile(filepath.Join(dirA, "x.md"), []byte("versao-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "x.md"), []byte("versao-b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareMemory(canonical, backup, members, failSym, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("ShareMemory 3: %v", err)
	}
	allContent := ""
	entries, _ = os.ReadDir(canonical)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(canonical, e.Name()))
		allContent += string(b) + "\n"
	}
	if !strings.Contains(allContent, "versao-a") || !strings.Contains(allContent, "versao-b") {
		t.Fatalf("os dois conteúdos deveriam estar presentes em canonical:\n%s", allContent)
	}
}

func TestDetachMemory(t *testing.T) {
	requireSymlink(t)
	base := t.TempDir()
	canonical := filepath.Join(base, "canonical")
	dirA := filepath.Join(base, "acc-a", "memory")
	if err := os.MkdirAll(canonical, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(canonical, "m.md"), []byte("guardado"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dirA), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(canonical, dirA); err != nil {
		t.Fatal(err)
	}

	if err := DetachMemory(canonical, dirA); err != nil {
		t.Fatalf("DetachMemory: %v", err)
	}
	st, err := os.Lstat(dirA)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		t.Fatalf("dirA deveria ser pasta real após DetachMemory (err=%v)", err)
	}
	got, err := os.ReadFile(filepath.Join(dirA, "m.md"))
	if err != nil || string(got) != "guardado" {
		t.Fatalf("conteúdo em dirA = %q (err=%v)", string(got), err)
	}
	gotCan, err := os.ReadFile(filepath.Join(canonical, "m.md"))
	if err != nil || string(gotCan) != "guardado" {
		t.Fatalf("canonical foi alterada: %q (err=%v)", string(gotCan), err)
	}
}
