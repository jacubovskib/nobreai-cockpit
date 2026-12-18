package adapter

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileAtomicKeepsModeAndSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	if err := os.WriteFile(real, []byte("velho"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("sem symlink:", err)
	}
	if err := WriteFileAtomic(link, []byte("novo")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(real); string(b) != "novo" {
		t.Fatalf("destino = %q", b)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("o link não sobreviveu: %v", err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(real); st.Mode().Perm() != 0o600 {
			t.Fatalf("permissão = %v", st.Mode().Perm())
		}
	}
	// Pasta que não existe é criada.
	deep := filepath.Join(dir, "a", "b", "c.txt")
	if err := WriteFileAtomic(deep, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(deep); string(b) != "x" {
		t.Fatalf("arquivo novo = %q", b)
	}
}

func TestWriteBackupNeverOverwrites(t *testing.T) {
	name := filepath.Join(t.TempDir(), "x.bak")
	a, err := WriteBackup(name, []byte("1"))
	if err != nil || a != name {
		t.Fatalf("primeiro = %q, %v", a, err)
	}
	b, err := WriteBackup(name, []byte("2"))
	if err != nil || b != name+"-1" {
		t.Fatalf("segundo = %q, %v", b, err)
	}
	if got, _ := os.ReadFile(name); string(got) != "1" {
		t.Fatalf("o primeiro backup mudou: %q", got)
	}
}

func TestFindCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bit de execução do Unix")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	pathDir := t.TempDir()
	empty := func() string { return t.TempDir() }
	if got := FindCLI("ferramenta", empty); got != "" {
		t.Fatalf("sem nada = %q", got)
	}
	lb := filepath.Join(home, ".local", "bin", "ferramenta")
	if err := os.MkdirAll(filepath.Dir(lb), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lb, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindCLI("ferramenta", empty); got != lb {
		t.Fatalf("~/.local/bin = %q", got)
	}
	inPath := filepath.Join(pathDir, "ferramenta")
	if err := os.WriteFile(inPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindCLI("ferramenta", func() string { return pathDir }); got != inPath {
		t.Fatalf("PATH = %q", got)
	}
}
