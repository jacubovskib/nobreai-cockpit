package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsPathsAndStatusLineRules(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	winBin := `C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin\nobre.exe`

	// Sem status line anterior: instala hooks (com aspas duplas) e --resumo.
	rep, slErr, err := InstallSettings(settings, winBin, true, false)
	if err != nil || slErr != nil {
		t.Fatalf("InstallSettings: err=%v slErr=%v rep=%+v", err, slErr, rep)
	}
	missing, bins, err := installedHooks(settings)
	if err != nil || len(missing) != 0 || len(bins) != 1 || bins[0] != winBin {
		t.Fatalf("installedHooks: missing=%v bins=%v err=%v", missing, bins, err)
	}
	b, _ := os.ReadFile(settings)
	if !strings.Contains(string(b), `\"C:\\Users\\Joao Silva\\AppData\\Local\\nobreai-cockpit\\bin\\nobre.exe\" statusline --resumo`) {
		t.Fatalf("settings sem --resumo esperado:\n%s", b)
	}

	// Idempotência na segunda chamada.
	rep2, slErr2, err2 := InstallSettings(settings, winBin, true, false)
	if err2 != nil || slErr2 != nil || len(rep2.Changed) != 0 {
		t.Fatalf("segunda chamada não foi idempotente: changed=%v slErr=%v err=%v", rep2.Changed, slErr2, err2)
	}

	// Remoção limpa tudo.
	if _, slErr, err := UninstallSettings(settings, false); err != nil || slErr != nil {
		t.Fatalf("UninstallSettings: err=%v slErr=%v", err, slErr)
	}
	if _, bins, _ := installedHooks(settings); len(bins) != 0 {
		t.Fatalf("sobraram hooks: %v", bins)
	}

	// Com status line anterior e sem Git Bash: avisa sem quebrar os hooks.
	origHas := hasPosixShell
	hasPosixShell = func() bool { return false }
	t.Cleanup(func() { hasPosixShell = origHas })

	settings2 := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings2, []byte(`{"statusLine":{"type":"command","command":"echo oi"}}`), 0o600)
	_, slErr, err = InstallSettings(settings2, winBin, true, false)
	if err != nil {
		t.Fatalf("hooks não deveriam falhar: %v", err)
	}
	if slErr == nil || !strings.Contains(slErr.Error(), "Git Bash") {
		t.Fatalf("esperava aviso de Git Bash, veio %v", slErr)
	}
}
