package knowledge

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDir(t *testing.T) {
	if got := Dir("/x/y/cockpit.db"); got != filepath.FromSlash("/x/y/conhecimento") {
		t.Fatalf("Dir = %q, quer /x/y/conhecimento", got)
	}
}

func TestEnsureDir(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "conhecimento")
	got, err := EnsureDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("EnsureDir = %q, quer %q", got, dir)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.IsDir() || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700) {
		t.Fatalf("pasta com modo %v, quer diretório 0700", fi.Mode())
	}
	// A segunda chamada encontra a pasta pronta.
	if again, err := EnsureDir(dir); err != nil || again != dir {
		t.Fatalf("segunda chamada = %q, %v", again, err)
	}
}

// TestEnsureDirResolves: o caminho devolvido é absoluto e sem symlinks, para
// bater com o cwd que o agente manda nos hooks (o --db pode ser relativo).
func TestEnsureDirResolves(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(base, "atalho")); err != nil {
		t.Fatal(err)
	}
	got, err := EnsureDir(filepath.Join(base, "atalho", "conhecimento"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(real, "conhecimento"); got != want {
		t.Fatalf("pelo symlink: EnsureDir = %q, quer %q", got, want)
	}

	t.Chdir(base)
	got, err = EnsureDir("relativa")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "relativa"); got != want {
		t.Fatalf("relativo: EnsureDir = %q, quer %q", got, want)
	}
}
