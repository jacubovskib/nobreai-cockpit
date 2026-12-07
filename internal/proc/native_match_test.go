package proc

import "testing"

func TestMatchProcessNameExe(t *testing.T) {
	names := []string{"claude", "kiro-cli", "agy"}
	for _, got := range []string{"claude", "claude.exe", "CLAUDE.EXE", "kiro-cli.exe", "Agy.exe"} {
		if !matchProcessName(got, names) {
			t.Errorf("matchProcessName(%q, %v) = false, esperava true", got, names)
		}
	}
	for _, got := range []string{"bash", "cmd.exe", "powershell.exe", "claude2.exe"} {
		if matchProcessName(got, names) {
			t.Errorf("matchProcessName(%q, %v) = true, esperava false", got, names)
		}
	}
}
