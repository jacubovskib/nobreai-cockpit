package api

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/codex"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func TestProviderTargetLabelPorAgente(t *testing.T) {
	cases := []struct{ agent, account, want string }{
		{"codex", "", "Codex"},
		{"claude", "", "Claude"},
		{"", "", "Claude"},
		{"claude", "x", "Claude (x)"},
		{"agy", "", "Antigravity"},
		{"kiro", "", "Kiro"},
		{"outro", "", "outro"},
		{"outro", "x", "outro (x)"},
	}
	for _, c := range cases {
		if got := providerTargetLabel(c.agent, c.account); got != c.want {
			t.Errorf("providerTargetLabel(%q, %q) = %q, quer %q", c.agent, c.account, got, c.want)
		}
	}
}

// O modelo e o esforço do Codex entram logo depois do binário, antes do
// prompt inicial (forma confirmada ao vivo com o codex-cli 0.178.0).
func TestCodexFlagsDeModeloAntesDoPrompt(t *testing.T) {
	a := codex.New(nil, adapter.Deps{})
	got := insertFlagsAfterBin(a.LaunchCommand("/bin/codex", "Continue o card NAC-1"), modelEffortArgs("codex", "gpt-6-luna", "low"))
	want := []string{"/bin/codex", "--model", "gpt-6-luna", "-c", "model_reasoning_effort=low", "Continue o card NAC-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %q, quer %q", got, want)
	}
}

// codexRollout grava o histórico real do Codex (testdata do adaptador) com os
// marcadores trocados e devolve o caminho.
func codexRollout(t *testing.T, extra ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "adapter", "codex", "testdata", "rollout.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "rollout-teste.jsonl")
	r := strings.NewReplacer("{{cwd}}", testpath.Esc(dir), "{{transcript}}", testpath.Esc(p))
	content := r.Replace(string(b))
	for _, l := range extra {
		content += l + "\n"
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// O histórico real do Codex 0.178.0 guardado nos testes não tem linhas de
// mensagem que o leitor genérico entenda: nada sai dele.
func TestParseTranscriptJSONLHistoricoDoCodex(t *testing.T) {
	msgs, err := parseTranscriptJSONL(codexRollout(t), 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("esperava nenhuma mensagem do histórico do Codex, veio %+v", msgs)
	}
}

// Na troca de agente com o Codex como origem, o histórico do Codex não é lido
// (formato não confirmado; o Codex pode gravar como mensagem de usuário também
// o contexto do ambiente): o trecho sai dos prompts e notas que os ganchos
// gravaram no banco.
func TestExtractRecentExcerptCodexUsaOsEventosDoBanco(t *testing.T) {
	e := newRotEnv(t)
	ctxLine := `{"timestamp":"2026-12-17T13:46:56.100Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>contexto interno</environment_context>"}]}}`
	p := codexRollout(t, ctxLine)
	if err := e.st.StartSession(domain.Session{ID: "codex:1", Agent: "codex", ProviderSessionID: "c1", TranscriptPath: p, StartedAt: e.now, LastEventAt: e.now}); err != nil {
		t.Fatal(err)
	}
	e.s.recordEvent("codex:1", domain.EvPrompt, map[string]any{"text": "Rode o comando e crie a.txt"})

	got := e.s.extractRecentExcerpt(domain.Session{ID: "codex:1", Agent: "codex", TranscriptPath: p})
	if got != "- Usuário: Rode o comando e crie a.txt" {
		t.Fatalf("excerpt codex = %q", got)
	}

	// Sem eventos no banco, nada: a troca segue só com o resumo do card.
	if err := e.st.StartSession(domain.Session{ID: "codex:2", Agent: "codex", ProviderSessionID: "c2", TranscriptPath: p, StartedAt: e.now, LastEventAt: e.now}); err != nil {
		t.Fatal(err)
	}
	if got := e.s.extractRecentExcerpt(domain.Session{ID: "codex:2", Agent: "codex", TranscriptPath: p}); got != "" {
		t.Fatalf("excerpt codex sem eventos = %q", got)
	}
}

// Com o driver registrado, /api/agents devolve o Codex como instalável (sai do
// "em breve"). Pastas temporárias e PATH vazio: o Detect não acha nem executa
// o codex da máquina.
func TestAgentsCodexInstalavel(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex-home"))
	a := newTestAPI(t)
	cx := codex.New(a.st, adapter.Deps{})
	empty := t.TempDir()
	cx.SetPaths(codex.Paths{Home: filepath.Join(base, "codex-home"), SearchPATH: func() string { return empty }})
	t.Cleanup(cx.Wait)
	a.h = New(a.st, Deps{Now: func() time.Time { return testNow }, Hub: a.hub, Agents: agents.New(cx)})

	type row struct {
		Agent       string            `json:"agent"`
		Installable bool              `json:"installable"`
		Detection   adapter.Detection `json:"detection"`
	}
	rec := a.do(t, "GET", "/api/agents", nil, 0)
	rows := decode[[]row](t, rec)
	var got *row
	for i := range rows {
		if rows[i].Agent == "codex" {
			got = &rows[i]
		}
	}
	if rec.Code != http.StatusOK || got == nil || !got.Installable || got.Detection.Found {
		t.Fatalf("codex em /api/agents = %+v (%d %s)", got, rec.Code, rec.Body)
	}
}
