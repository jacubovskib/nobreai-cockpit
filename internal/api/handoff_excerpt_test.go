package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestExtractRecentExcerptClaude(t *testing.T) {
	e := newRotEnv(t)
	p := filepath.Join(t.TempDir(), "claude.jsonl")
	content := strings.Join([]string{
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"Implemente a rota /login"}}`,
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"segredo"},{"type":"text","text":"Rota /login criada com testes."}]}}`,
		`{"type":"user","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"saída gigante de ferramenta"}]}}`,
		`{"type":"user","uuid":"u3","message":{"role":"user","content":"Agora adicione refresh token"}}`,
		`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"Comecei a mexer em auth/refresh.go."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got := e.s.extractRecentExcerpt(domain.Session{ID: "s1", Agent: "claude", TranscriptPath: p})
	if !strings.Contains(got, "- Usuário: Implemente a rota /login") ||
		!strings.Contains(got, "- Agente: Comecei a mexer em auth/refresh.go.") {
		t.Fatalf("excerpt = %q", got)
	}
	if strings.Contains(got, "segredo") || strings.Contains(got, "saída gigante") {
		t.Fatalf("excerpt vazou thinking ou tool_result: %q", got)
	}
}

func TestExtractRecentExcerptAgy(t *testing.T) {
	e := newRotEnv(t)
	p := filepath.Join(t.TempDir(), "transcript_full.jsonl")
	content := strings.Join([]string{
		`{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>\nCorrija o bug do filtro\n</USER_REQUEST>\n<ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"type":"SYSTEM_MESSAGE","content":"sistema interno"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","thinking":"interno","content":""}`,
		`{"step_index":3,"type":"GENERIC","content":"saída de comando"}`,
		`{"step_index":4,"type":"PLANNER_RESPONSE","content":"Ajustei o filtro em filter.go e os testes passaram."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got := e.s.extractRecentExcerpt(domain.Session{ID: "agy:1", Agent: "agy", TranscriptPath: p})
	want := "- Usuário: Corrija o bug do filtro\n- Agente: Ajustei o filtro em filter.go e os testes passaram."
	if got != want {
		t.Fatalf("excerpt agy:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestExtractRecentExcerptFallbackEventosELimite(t *testing.T) {
	e := newRotEnv(t)
	if err := e.st.StartSession(domain.Session{ID: "kiro:1", Agent: "kiro", ProviderSessionID: "k1", StartedAt: e.now, LastEventAt: e.now}); err != nil {
		t.Fatal(err)
	}
	e.s.recordEvent("kiro:1", domain.EvPrompt, map[string]any{"text": "Crie o handler"})
	e.s.recordEvent("kiro:1", domain.EvNote, map[string]any{"text": "Handler pronto, falta teste"})

	got := e.s.extractRecentExcerpt(domain.Session{ID: "kiro:1", Agent: "kiro"})
	if !strings.Contains(got, "- Usuário: Crie o handler") || !strings.Contains(got, "- Nota: Handler pronto, falta teste") {
		t.Fatalf("fallback eventos = %q", got)
	}

	// Limite total de bytes respeitado mesmo com mensagens grandes
	bigTurns := make([]handoffTurn, 20)
	for i := range bigTurns {
		bigTurns[i] = handoffTurn{Role: "Agente", Text: strings.Repeat("a", 2000)}
	}
	formatted := formatExcerptTurns(bigTurns)
	if len(formatted) > maxExcerptTotalBytes+100 {
		t.Fatalf("excerpt excedeu limite: %d bytes", len(formatted))
	}
}

func TestProviderSwitchPrompt(t *testing.T) {
	p := providerSwitchPrompt("Claude (bravonix)", "Antigravity", "NAC-193", "- Usuário: oi")
	if !strings.Contains(p, "Claude (bravonix) para Antigravity") ||
		!strings.Contains(p, "Continue o card NAC-193") ||
		!strings.Contains(p, "- Usuário: oi") {
		t.Fatalf("prompt com card = %q", p)
	}
	pNoCard := providerSwitchPrompt("Antigravity", "Claude (nobretech)", "", "- Agente: feito")
	if strings.Contains(pNoCard, "card") || !strings.Contains(pNoCard, "Antigravity para Claude (nobretech)") {
		t.Fatalf("prompt sem card = %q", pNoCard)
	}
	pNul := providerSwitchPrompt("Claude", "Antigravity", "", "texto\x00com\x00nul")
	if strings.ContainsRune(pNul, 0) {
		t.Fatalf("prompt manteve byte NUL: %q", pNul)
	}
}
