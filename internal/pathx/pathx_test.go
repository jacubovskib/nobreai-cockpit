package pathx

import (
	"path/filepath"
	"testing"
)

func TestRelAndWithin(t *testing.T) {
	root := filepath.FromSlash("/w/api")
	if r, ok := Rel(root, filepath.Join(root, "a", "b")); !ok || r != "a/b" {
		t.Fatalf("Rel = %q %v", r, ok)
	}
	if Inside(root, root) || !Within(root, root) {
		t.Fatal("a própria raiz só vale em Within")
	}
	if Within(root, filepath.FromSlash("/w/api-outro")) {
		t.Fatal("prefixo sem limite de diretório não pode casar")
	}
	if !Inside(string(filepath.Separator), root) {
		t.Fatal("a raiz do disco contém tudo")
	}
	if Within("", root) {
		t.Fatal("base vazia não contém nada")
	}
}
