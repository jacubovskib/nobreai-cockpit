package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// fakeExes troca os scripts sh e os binários do sistema pelo executável de
// testdata/fakeagent. NOBRE_TEST_FAKEAGENT=1 exercita o mesmo caminho no Unix.
var fakeExes = runtime.GOOS == "windows" || os.Getenv("NOBRE_TEST_FAKEAGENT") != ""

// Os executáveis ficam fora dos t.TempDir: o Windows não apaga o binário de um
// processo que ainda está saindo.
var fakeBuild struct {
	once      sync.Once
	dir, path string
	err       error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if fakeBuild.dir != "" {
		_ = os.RemoveAll(fakeBuild.dir)
	}
	os.Exit(code)
}

type fakeSpec struct {
	Mode, Format, Out, ArgsOut, FailResume, Fail, Settings, Hook, Gain string
}

// installFake copia o agente falso para path (com .exe no Windows) e grava o
// que ele deve fazer; path "" cria um novo "agent". Devolve o caminho final.
func installFake(t *testing.T, path string, spec fakeSpec) string {
	t.Helper()
	fakeBuild.once.Do(func() {
		if fakeBuild.dir, fakeBuild.err = os.MkdirTemp("", "nobre-fakeagent-*"); fakeBuild.err != nil {
			return
		}
		fakeBuild.path = filepath.Join(fakeBuild.dir, adapter.ExeName("fakeagent"))
		out, err := exec.Command("go", "build", "-o", fakeBuild.path, "./testdata/fakeagent").CombinedOutput()
		if err != nil {
			fakeBuild.err = err
			t.Log(string(out))
		}
	})
	if fakeBuild.err != nil {
		t.Fatal("compilar o agente falso:", fakeBuild.err)
	}
	if path == "" {
		dir, err := os.MkdirTemp(fakeBuild.dir, "a")
		if err != nil {
			t.Fatal(err)
		}
		path = filepath.Join(dir, "agent")
	}
	path = adapter.ExeName(path)
	bin, err := os.ReadFile(fakeBuild.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bin, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(spec)
	if err := os.WriteFile(path+".json", b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// catBin é o /bin/cat; shBin, o /bin/sh (só os comandos dos testes).
func catBin(t *testing.T) string {
	t.Helper()
	if !fakeExes {
		return "/bin/cat"
	}
	return installFake(t, "", fakeSpec{Mode: "cat"})
}

func shBin(t *testing.T) string {
	t.Helper()
	if !fakeExes {
		return "/bin/sh"
	}
	return installFake(t, "", fakeSpec{Mode: "sh"})
}

// writeScript grava um agente falso com o script sh body. Sem sh, vale o
// fakeClaudeAuth ou um script de um único echo.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	if !fakeExes {
		p := filepath.Join(t.TempDir(), "agent")
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if body == fakeClaudeAuth {
		return installFake(t, "", fakeSpec{Mode: "claudeauth"})
	}
	line, ok := strings.CutPrefix(strings.TrimSpace(body), "#!/bin/sh\necho ")
	if !ok || strings.Contains(line, "\n") {
		t.Fatalf("script sem equivalente no agente falso: %q", body)
	}
	return installFake(t, "", fakeSpec{Mode: "echo", Format: strings.Trim(line, `"`)})
}

// vtSeq casa as sequências OSC e CSI/ESC que o ConPTY intercala na saída.
var vtSeq = regexp.MustCompile("\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b\\[[0-9;?<>=]*[ -/]*[@-~]|\x1b[=>78]")

// plain tira da saída do terminal o que o ConPTY acrescenta ao redesenhar a
// tela (sequências e quebras de linha), para procurar o texto do agente.
func plain(s string) string {
	if !fakeExes {
		return s
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(vtSeq.ReplaceAllString(s, ""))
}
