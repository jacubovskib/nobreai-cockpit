package launch

import "testing"

func TestIsWSLOn(t *testing.T) {
	noEnv := func(string) string { return "" }
	noProc := func() string { return "Linux version 6.8.0-generic" }
	msProc := func() string { return "Linux version 5.15.153.1-microsoft-standard-WSL2" }

	if isWSLOn("darwin", func(k string) string { return "Ubuntu" }, msProc) {
		t.Fatal("darwin nunca é WSL")
	}
	if isWSLOn("windows", func(k string) string { return "Ubuntu" }, msProc) {
		t.Fatal("windows nativo nunca é WSL")
	}
	if isWSLOn("linux", noEnv, noProc) {
		t.Fatal("Linux comum não é WSL")
	}
	if !isWSLOn("linux", func(k string) string {
		if k == "WSL_DISTRO_NAME" {
			return "Ubuntu-24.04"
		}
		return ""
	}, noProc) {
		t.Fatal("WSL_DISTRO_NAME deveria indicar WSL")
	}
	if !isWSLOn("linux", func(k string) string {
		if k == "WSL_INTEROP" {
			return "/run/WSL/12_interop"
		}
		return ""
	}, noProc) {
		t.Fatal("WSL_INTEROP deveria indicar WSL")
	}
	if !isWSLOn("linux", noEnv, msProc) {
		t.Fatal("/proc/version com microsoft deveria indicar WSL")
	}
}
