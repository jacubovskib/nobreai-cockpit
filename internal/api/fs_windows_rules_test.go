package api

import "github.com/nobretech/nobreai-cockpit/internal/testpath"

import "testing"

func TestAllowedDirWindowsAndUnix(t *testing.T) {
	// Unix: exige estar dentro da home.
	if !allowedDir("linux", false, testpath.Abs("/home/u/proj"), testpath.Abs("/home/u")) {
		t.Fatal("linux dentro da home deveria passar")
	}
	if allowedDir("linux", false, "/etc", testpath.Abs("/home/u")) {
		t.Fatal("linux fora da home deveria recusar")
	}
	// Windows: aceita drives locais (C:\, D:\...) e bloqueia UNC.
	if !allowedDir("windows", false, `D:\workspace\api`, `C:\Users\u`) {
		t.Fatal("windows drive local D:\\ deveria passar")
	}
	if allowedDir("windows", false, `\\fileserver\share\repo`, `C:\Users\u`) {
		t.Fatal("windows UNC \\\\... deve ser bloqueado")
	}
	if allowedDir("windows", false, `//fileserver/share/repo`, `C:\Users\u`) {
		t.Fatal("windows UNC //... deve ser bloqueado")
	}
	// Windows case-insensitive com customHome (testes).
	if !allowedDir("windows", true, `c:\users\u\proj`, `C:\Users\u`) {
		t.Fatal("windows within deve ser case-insensitive")
	}
	if allowedDir("windows", true, `D:\fora`, `C:\Users\u`) {
		t.Fatal("windows com customHome deve respeitar a home injetada")
	}
}
