package launch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsPATHHelpers(t *testing.T) {
	got := mergePATHOn("windows", `C:\Users\u\bin;C:\Tools\`, `c:\tools;D:\Go\bin;relativo`)
	want := `C:\Users\u\bin;C:\Tools\;D:\Go\bin`
	if got != want {
		t.Fatalf("mergePATHOn windows = %q, quero %q", got, want)
	}
	if got := pathWithDirOn("windows", `C:\Windows\System32`, `C:\Nobre\bin`); got != `C:\Nobre\bin;C:\Windows\System32` {
		t.Fatalf("pathWithDirOn add = %q", got)
	}
	if got := pathWithDirOn("windows", `C:\Nobre\bin;C:\Windows`, `c:\nobre\bin\`); got != `C:\Nobre\bin;C:\Windows` {
		t.Fatalf("pathWithDirOn dup = %q", got)
	}
}

func TestLookPathInWindows(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, "claude.exe")
	if err := os.WriteFile(claude, []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lookPathInWindows("claude", dir, ".COM;.EXE;.BAT;.CMD"); got != claude {
		t.Fatalf("lookPathInWindows = %q, quero %q", got, claude)
	}
	if got := lookPathInWindows("claude.exe", dir, ".EXE"); got != claude {
		t.Fatalf("lookPathInWindows com .exe = %q, quero %q", got, claude)
	}
	if got := lookPathInWindows("ausente", dir, ".EXE"); got != "" {
		t.Fatalf("ausente = %q", got)
	}
}

func TestTerminalArgvWindowsNative(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	res := fakeResolve(map[string]string{
		"x-terminal-emulator": `C:\Users\u\AppData\Local\Microsoft\WindowsApps\wt.exe`,
		"pwsh.exe":            `C:\Program Files\PowerShell\7\pwsh.exe`,
	})
	argv := terminalArgvOn("windows", res, []string{"x-terminal-emulator"}, `C:\Nobre\bin;C:\Windows`, `D:\repo\api`,
		map[string]string{"NOBRE_RESUME": "NAC-161"}, []string{`C:\Users\u\bin\claude.exe`, "--", "Continue 'agora'"})
	if len(argv) != 12 || argv[0] != `C:\Users\u\AppData\Local\Microsoft\WindowsApps\wt.exe` ||
		argv[5] != "pwsh.exe" || argv[10] != "-File" {
		t.Fatalf("argv = %q", argv)
	}
	b, err := os.ReadFile(argv[11])
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	for _, want := range []string{
		"Remove-Item -LiteralPath $PSCommandPath",
		"$env:PATH = 'C:\\Nobre\\bin;C:\\Windows'",
		"Set-Location -LiteralPath 'D:\\repo\\api'",
		"$env:NOBRE_RESUME = 'NAC-161'",
		"& 'C:\\Users\\u\\bin\\claude.exe' '--' 'Continue ''agora'''",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("falta %q em:\n%s", want, body)
		}
	}
}

// A conta padrão chega como "env -u CLAUDE_CONFIG_DIR <agente>"; o PowerShell
// remove a variável sem chamar o env, que não existe no Windows.
func TestScriptPS1UnsetsVariableWithoutEnv(t *testing.T) {
	body := scriptPS1("", `D:\repo`, nil, []string{"env", "-u", "CLAUDE_CONFIG_DIR", `C:\bin\claude.exe`, "--"})
	if !strings.Contains(body, "Remove-Item -LiteralPath 'Env:CLAUDE_CONFIG_DIR'") ||
		!strings.Contains(body, `& 'C:\bin\claude.exe' '--'`) || strings.Contains(body, "'env'") {
		t.Fatalf("script:\n%s", body)
	}
}
