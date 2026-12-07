package adapter

import "testing"

func TestBinutilWindowsAndUnix(t *testing.T) {
	if got := exeNameOn("linux", "nobre"); got != "nobre" {
		t.Errorf("linux exeName = %q", got)
	}
	if got := exeNameOn("windows", "nobre"); got != "nobre.exe" {
		t.Errorf("windows exeName = %q", got)
	}
	if got := exeNameOn("windows", "nobre.exe"); got != "nobre.exe" {
		t.Errorf("windows exeName idempotent = %q", got)
	}

	winPath := `C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin\nobre.exe`
	q := quoteCommandBinOn("windows", winPath)
	if q != `"`+winPath+`"` {
		t.Fatalf("quote windows = %q", q)
	}
	if u := UnquoteCommandBin(q); u != winPath {
		t.Fatalf("unquote windows = %q", u)
	}
	if !IsNobreBinary(q) || !IsNobreBinary(winPath) || !IsNobreBinary("/opt/bin/nobre") || !IsNobreBinary("nobre") {
		t.Fatal("IsNobreBinary deveria aceitar nobre e nobre.exe com/sem aspas")
	}
	if IsNobreBinary("/usr/bin/other") || IsNobreBinary(`C:\bin\nobred.exe`) {
		t.Fatal("IsNobreBinary não deve aceitar outros binários")
	}
	if got := quoteCommandBinOn("linux", "/opt/bin/nobre"); got != "/opt/bin/nobre" {
		t.Fatalf("linux safe = %q", got)
	}
	if got := quoteCommandBinOn("linux", "/opt/my dir/nobre"); got != "'/opt/my dir/nobre'" {
		t.Fatalf("linux space = %q", got)
	}
}
