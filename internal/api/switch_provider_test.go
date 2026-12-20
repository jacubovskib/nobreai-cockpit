package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/agy"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/claude"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/codex"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/kiro"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

type noBinKiro struct{ *kiro.Adapter }

func (noBinKiro) Binary() string { return "" }

type multiProviderEnv struct {
	*execEnv
	agyEnvOut  string
	agyArgsOut string
}

func newMultiProviderEnv(t *testing.T) *multiProviderEnv {
	t.Helper()
	e := newExecEnv(t, true)
	e.company.AllowedProviders = []string{"claude", "agy"}
	if _, err := e.st.UpdateCompany(e.company); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	agyEnvOut := filepath.Join(tmp, "agy-env.out")
	agyArgsOut := filepath.Join(tmp, "agy-args.out")
	agyBin := filepath.Join(tmp, "agy")
	if fakeExes {
		agyBin = installFake(t, agyBin, fakeSpec{Mode: "envout", Out: agyEnvOut, ArgsOut: agyArgsOut})
	} else {
		script := "#!/bin/sh\n" +
			"echo \"$CLAUDE_CONFIG_DIR|$NOBRE_RESUME\" > " + agyEnvOut + "\n" +
			"printf '%s\\n' \"$@\" > " + agyArgsOut + "\n" +
			"sleep 30\n"
		if err := os.WriteFile(agyBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	claudeAd, _ := e.s.deps.Agents.Get("claude")
	agyAd := agy.New(e.st, adapter.Deps{Now: func() time.Time { return e.now }})
	agyAd.SetPaths(agy.Paths{AgyBin: agyBin})
	kiroAd := noBinKiro{Adapter: kiro.New(e.st, adapter.Deps{Now: func() time.Time { return e.now }})}
	e.s.deps.Agents = agents.New(claudeAd.(*claude.Adapter), kiroAd, agyAd)
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)

	return &multiProviderEnv{execEnv: e, agyEnvOut: agyEnvOut, agyArgsOut: agyArgsOut}
}

func readFileWait(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			return string(b)
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("arquivo %s não foi escrito a tempo", path)
	return ""
}

func TestAccountOptionsMultiProvider(t *testing.T) {
	m := newMultiProviderEnv(t)
	// Empresa com apenas 1 conta Claude e agy liberado (cenário real do usuário).
	m.company.ClaudeAccounts = []string{"bravonix"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}
	resets := m.now.Add(time.Hour)
	if _, err := m.st.RecordPlanLimits(domain.PlanReading{
		Agent: "agy", Group: "gemini", At: m.now,
		FiveHour: &domain.PlanWindow{UsedPct: 35, ResetsAt: &resets},
	}); err != nil {
		t.Fatal(err)
	}

	opts := m.getOptions(t)
	ta, ok := opts[m.oldTerm]
	if !ok {
		t.Fatalf("terminal Claude deveria listar Antigravity mesmo com 1 conta Claude: %+v", opts)
	}
	if ta.Agent != "claude" || len(ta.Options) != 1 {
		t.Fatalf("ta = %+v", ta)
	}
	o := ta.Options[0]
	if o.Agent != "agy" || o.Label != "Antigravity" || o.SameConversation || !o.HasPct || o.Pct != 35 {
		t.Fatalf("opção agy inesperada: %+v", o)
	}

	// Projeto com ligação própria (pessoal) ainda permite trocar para Antigravity.
	if _, err := m.st.DB.Exec(`UPDATE sessions SET project_id=? WHERE id='s1'`, m.projOwn.ID); err != nil {
		t.Fatal(err)
	}
	opts = m.getOptions(t)
	if ta, ok := opts[m.oldTerm]; !ok || len(ta.Options) != 1 || ta.Options[0].Agent != "agy" {
		t.Fatalf("projeto com ligação própria deveria ainda listar agy: %+v", opts)
	}

	// Terminal Antigravity lista a conta Claude do projeto (ligação própria -> pessoal).
	if err := os.MkdirAll(m.projOwnDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agyTm, err := m.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: m.projOwnDir, Agent: "agy", Origin: termOriginPlatform})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.StartSession(domain.Session{
		ID: "agy:1", Agent: "agy", ProviderSessionID: "agy-conv-1", ProjectID: &m.projOwn.ID,
		PID: agyTm.Info().PID, Cwd: m.projOwnDir, StartedAt: m.now, LastEventAt: m.now,
	}); err != nil {
		t.Fatal(err)
	}
	opts = m.getOptions(t)
	taAgy, ok := opts[agyTm.Info().ID]
	if !ok || taAgy.Agent != "agy" || len(taAgy.Options) != 1 {
		t.Fatalf("terminal agy = %+v", taAgy)
	}
	if taAgy.Options[0].Agent != "claude" || taAgy.Options[0].Account != "pessoal" || taAgy.Options[0].SameConversation {
		t.Fatalf("opção Claude em projOwn = %+v", taAgy.Options[0])
	}
}

func TestTrocaClaudeParaAntigravityComCard(t *testing.T) {
	m := newMultiProviderEnv(t)
	origPath := m.conversation(t)
	extra := `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"Implementei a autenticação básica."}]}}` + "\n"
	f, err := os.OpenFile(origPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(extra)
	f.Close()

	oldTm, _ := m.mgr.Get(m.oldTerm)
	oldDir := oldTm.Info().Dir

	rec := m.post(t, "/api/account-switches", map[string]any{
		"terminal_id": m.oldTerm,
		"to_agent":    "agy",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}

	sw := m.waitSwitchState(t, accounts.SwitchDone)
	if sw.ToAgent != "agy" || sw.FromAgent != "claude" || sw.NewTerminalID == "" {
		t.Fatalf("sw = %+v", sw)
	}

	newTm, ok := m.mgr.Get(sw.NewTerminalID)
	if !ok || newTm.Info().EndedAt != nil {
		t.Fatalf("terminal agy não está vivo: %v", sw.NewTerminalID)
	}
	if newTm.Info().Agent != "agy" || newTm.Info().Dir != oldDir || newTm.Info().CardKey != m.cardKey {
		t.Fatalf("novo terminal = %+v", newTm.Info())
	}

	envGot := strings.TrimSpace(readFileWait(t, m.agyEnvOut))
	if !strings.HasSuffix(envGot, "|"+m.cardKey) {
		t.Fatalf("NOBRE_RESUME ausente: %q", envGot)
	}
	argsGot := readFileWait(t, m.agyArgsOut)
	if !strings.Contains(argsGot, "-i\n") || !strings.Contains(argsGot, "Continue o card "+m.cardKey) ||
		!strings.Contains(argsGot, "Implementei a autenticação básica.") {
		t.Fatalf("prompt agy = %q", argsGot)
	}

	// Card tem nota de troca de agente e sessão antiga foi desligada
	sess, _ := m.st.GetSession("s1")
	if sess.CardID != nil {
		t.Fatalf("sessão antiga ainda presa ao card: %+v", sess)
	}
	evs, _ := m.st.SessionEvents([]string{"s1"}, 20)
	foundNote := false
	for _, ev := range evs {
		if strings.Contains(string(ev.Data), "Agente trocado de Claude (bravonix) para Antigravity.") {
			foundNote = true
			break
		}
	}
	if !foundNote {
		t.Fatalf("nota de troca de agente não encontrada: %+v", evs)
	}
}

func TestTrocaAntigravityParaClaudeComConta(t *testing.T) {
	m := newMultiProviderEnv(t)
	dir := t.TempDir()
	trPath := filepath.Join(t.TempDir(), "transcript_full.jsonl")
	tr := `{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>\nAjuste o layout\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"type":"PLANNER_RESPONSE","content":"Layout ajustado no GridTile."}` + "\n"
	if err := os.WriteFile(trPath, []byte(tr), 0o600); err != nil {
		t.Fatal(err)
	}

	agyTm, err := m.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: dir, Agent: "agy", Origin: termOriginPlatform})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.StartSession(domain.Session{
		ID: "agy:live", Agent: "agy", ProviderSessionID: "agy-live-1", ProjectID: &m.proj.ID,
		PID: agyTm.Info().PID, Cwd: dir, TranscriptPath: trPath, StartedAt: m.now, LastEventAt: m.now,
	}); err != nil {
		t.Fatal(err)
	}

	rec := m.post(t, "/api/account-switches", map[string]any{
		"terminal_id": agyTm.Info().ID,
		"to_agent":    "claude",
		"to":          "nobretech",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}

	deadline := time.Now().Add(5 * time.Second)
	var sw accounts.Switch
	for time.Now().Before(deadline) {
		if cur, ok := m.s.deps.Switches.Get("agy:live"); ok && cur.State == accounts.SwitchDone {
			sw = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if sw.State != accounts.SwitchDone {
		t.Fatalf("troca agy->claude não concluiu: %+v", sw)
	}
	newTm, ok := m.mgr.Get(sw.NewTerminalID)
	if !ok || newTm.Info().Agent != "claude" || newTm.Info().Account != "nobretech" || newTm.Info().Dir != dir {
		t.Fatalf("novo terminal Claude = %+v", newTm.Info())
	}
	argsGot := readFileWait(t, m.argsOut)
	if !strings.Contains(argsGot, "Antigravity para Claude (nobretech)") || !strings.Contains(argsGot, "Layout ajustado no GridTile.") {
		t.Fatalf("prompt Claude = %q", argsGot)
	}
}

func TestTrocaProviderRecusas(t *testing.T) {
	m := newMultiProviderEnv(t)

	// Kiro não permitido pela empresa
	rec := m.post(t, "/api/account-switches", map[string]any{"terminal_id": m.oldTerm, "to_agent": "kiro"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "não está liberado") {
		t.Fatalf("kiro não liberado: %d %s", rec.Code, rec.Body)
	}

	// Liberar kiro na empresa mas sem binário instalado
	m.company.AllowedProviders = []string{"claude", "agy", "kiro"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}
	rec = m.post(t, "/api/account-switches", map[string]any{"terminal_id": m.oldTerm, "to_agent": "kiro"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("kiro sem binário: %d %s", rec.Code, rec.Body)
	}
	assertStillAlive(t, m.execEnv)
}

func TestPinnedProtegeSessaoNovaAposTrocaDeProvider(t *testing.T) {
	m := newMultiProviderEnv(t)
	m.reading(t, m.nobre, 95, m.now.Add(time.Hour))

	dir := t.TempDir()
	agyTm, err := m.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: dir, Agent: "agy", Origin: termOriginPlatform})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.StartSession(domain.Session{
		ID: "agy:pin", Agent: "agy", ProviderSessionID: "agy-pin-1", ProjectID: &m.proj.ID,
		PID: agyTm.Info().PID, Cwd: dir, StartedAt: m.now, LastEventAt: m.now,
	}); err != nil {
		t.Fatal(err)
	}

	rec := m.post(t, "/api/account-switches", map[string]any{
		"terminal_id": agyTm.Info().ID, "to_agent": "claude", "to": "nobretech",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	var sw accounts.Switch
	for time.Now().Before(deadline) {
		if cur, ok := m.s.deps.Switches.Get("agy:pin"); ok && cur.State == accounts.SwitchDone {
			sw = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sw.Pinned || sw.TerminalID == "" {
		t.Fatalf("esperava Pinned com TerminalID: %+v", sw)
	}
	// Mesmo com a sessão antiga do agy encerrada, sweepSwitches mantém Pinned enquanto o novo terminal estiver vivo.
	_ = m.st.EndSession("agy:pin", "exit", m.now)
	m.s.sweepSwitches(m.now.Add(5 * time.Second))
	if _, ok := m.s.deps.Switches.Get("agy:pin"); !ok {
		t.Fatal("sweepSwitches removeu Pinned de troca de provider enquanto o novo terminal segue vivo")
	}

	// Nova sessão do Claude no terminal novo: oferta a 96% bloqueada; a 100% passa como Forced.
	if m.s.deps.Switches.Offer(accounts.Switch{
		SessionID: "claude:nova", CardKey: m.cardKey, From: "nobretech", To: "bravonix",
		Pct: 96, Platform: true, TerminalID: sw.TerminalID,
	}) {
		t.Fatal("Offer a 96% não deveria passar pelo Pinned do terminal")
	}
	if !m.s.deps.Switches.Offer(accounts.Switch{
		SessionID: "claude:nova", CardKey: m.cardKey, From: "nobretech", To: "bravonix",
		Pct: 100, Platform: true, TerminalID: sw.TerminalID,
	}) {
		t.Fatal("Offer a 100% deveria liberar o Pinned do terminal")
	}
	if got, _ := m.s.deps.Switches.Get("claude:nova"); !got.Forced || got.State != accounts.SwitchPending {
		t.Fatalf("esperava oferta Forced: %+v", got)
	}
}

func TestSweepDescartaProviderDesabilitadoNaEmpresa(t *testing.T) {
	m := newMultiProviderEnv(t)
	if err := m.st.TurnStart("s1", m.now); err != nil {
		t.Fatal(err)
	}
	rec := m.post(t, "/api/account-switches", map[string]any{"terminal_id": m.oldTerm, "to_agent": "agy"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	// Empresa desabilita agy enquanto a troca espera fim do turno
	m.company.AllowedProviders = []string{"claude"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}
	m.s.sweepSwitches(m.now.Add(5 * time.Second))
	if _, ok := m.s.deps.Switches.Get("s1"); ok {
		t.Fatal("sweepSwitches deveria descartar troca pendente para agente removido da empresa")
	}
}

// TestTrocaClaudeParaCodexComCard: o Codex é destino da troca manual de agente
// como o Antigravity; o terminal novo roda [codex, <prompt>] (sem flags: a
// troca não escolhe modelo) com NOBRE_RESUME do card.
func TestTrocaClaudeParaCodexComCard(t *testing.T) {
	m := newMultiProviderEnv(t)
	m.company.AllowedProviders = []string{"claude", "agy", "codex"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}
	m.conversation(t)

	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	envOut := filepath.Join(tmp, "codex-env.out")
	argsOut := filepath.Join(tmp, "codex-args.out")
	codexBin := filepath.Join(binDir, "codex")
	if fakeExes {
		codexBin = installFake(t, codexBin, fakeSpec{Mode: "envout", Out: envOut, ArgsOut: argsOut})
	} else {
		script := "#!/bin/sh\n" +
			"echo \"$CLAUDE_CONFIG_DIR|$NOBRE_RESUME\" > " + envOut + "\n" +
			"printf '%s\\n' \"$@\" > " + argsOut + "\n" +
			"sleep 30\n"
		if err := os.WriteFile(codexBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Caminhos temporários: nada do ~/.codex real nem do codex instalado.
	codexAd := codex.New(m.st, adapter.Deps{Now: func() time.Time { return m.now }})
	codexAd.SetPaths(codex.Paths{Home: filepath.Join(tmp, "codex-home"), SearchPATH: func() string { return binDir }})
	t.Cleanup(codexAd.Wait)
	// Guarda: a troca só pode lançar o codex falso, nunca o da máquina.
	if got := codexAd.Binary(); got == "" || filepath.Dir(got) != binDir {
		t.Fatalf("codex achado fora da pasta do teste: %q", got)
	}
	claudeAd, _ := m.s.deps.Agents.Get("claude")
	kiroAd, _ := m.s.deps.Agents.Get("kiro")
	agyAd, _ := m.s.deps.Agents.Get("agy")
	m.s.deps.Agents = agents.New(claudeAd, kiroAd, agyAd, codexAd)

	opts := m.getOptions(t)
	var codexOpt *AccountOption
	for i, o := range opts[m.oldTerm].Options {
		if o.Agent == "codex" {
			codexOpt = &opts[m.oldTerm].Options[i]
		}
	}
	if codexOpt == nil || codexOpt.Label != "Codex" || codexOpt.SameConversation {
		t.Fatalf("opção do Codex = %+v (opções %+v)", codexOpt, opts[m.oldTerm])
	}

	rec := m.post(t, "/api/account-switches", map[string]any{"terminal_id": m.oldTerm, "to_agent": "codex"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	sw := m.waitSwitchState(t, accounts.SwitchDone)
	if sw.ToAgent != "codex" || sw.FromAgent != "claude" || sw.NewTerminalID == "" {
		t.Fatalf("sw = %+v", sw)
	}
	newTm, ok := m.mgr.Get(sw.NewTerminalID)
	if !ok || newTm.Info().Agent != "codex" || newTm.Info().CardKey != m.cardKey {
		t.Fatalf("novo terminal = %+v", newTm.Info())
	}
	if envGot := strings.TrimSpace(readFileWait(t, envOut)); !strings.HasSuffix(envGot, "|"+m.cardKey) {
		t.Fatalf("NOBRE_RESUME ausente: %q", envGot)
	}
	// Depois do binário vem a flag do PTY (sem tela alternativa) e já o prompt.
	argsGot, hasFlag := strings.CutPrefix(readFileWait(t, argsOut), codexInlineFlag+"\n")
	if !hasFlag || !strings.HasPrefix(argsGot, "NobreAI Cockpit: este terminal trocou de Claude (bravonix) para Codex.") ||
		!strings.Contains(argsGot, "Continue o card "+m.cardKey) {
		t.Fatalf("argv do codex = %q", argsGot)
	}
}

func TestTrocaAgenteEmTerminalAgyECodexSemSessaoPID(t *testing.T) {
	m := newMultiProviderEnv(t)
	m.company.AllowedProviders = []string{"claude", "agy", "codex"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexEnvOut := filepath.Join(tmp, "codex-env.out")
	codexArgsOut := filepath.Join(tmp, "codex-args.out")
	codexBin := filepath.Join(binDir, "codex")
	if fakeExes {
		codexBin = installFake(t, codexBin, fakeSpec{Mode: "envout", Out: codexEnvOut, ArgsOut: codexArgsOut})
	} else {
		script := "#!/bin/sh\n" +
			"echo \"$CLAUDE_CONFIG_DIR|$NOBRE_RESUME\" > " + codexEnvOut + "\n" +
			"printf '%s\\n' \"$@\" > " + codexArgsOut + "\n" +
			"sleep 30\n"
		if err := os.WriteFile(codexBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	codexAd := codex.New(m.st, adapter.Deps{Now: func() time.Time { return m.now }})
	codexAd.SetPaths(codex.Paths{Home: filepath.Join(tmp, "codex-home"), SearchPATH: func() string { return binDir }})
	t.Cleanup(codexAd.Wait)
	claudeAd, _ := m.s.deps.Agents.Get("claude")
	kiroAd, _ := m.s.deps.Agents.Get("kiro")
	agyAd, _ := m.s.deps.Agents.Get("agy")
	m.s.deps.Agents = agents.New(claudeAd, kiroAd, agyAd, codexAd)

	// 1. Terminal Antigravity SEM nenhuma sessão registrada no banco (ex.: recém-aberto ou servidor compartilhado).
	agyTm, err := m.mgr.Start(pty.StartSpec{
		Argv:   []string{"sleep", "30"},
		Dir:    m.projDir,
		Agent:  "agy",
		Origin: termOriginPlatform,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 2. Terminal Codex SEM sessão registrada no banco, mas ligado a um card via CardKey.
	codexTm, err := m.mgr.Start(pty.StartSpec{
		Argv:    []string{"sleep", "30"},
		Dir:     m.projDir,
		Agent:   "codex",
		CardKey: m.cardKey,
		Origin:  termOriginPlatform,
	})
	if err != nil {
		t.Fatal(err)
	}

	opts := m.getOptions(t)
	taAgy, ok := opts[agyTm.Info().ID]
	if !ok || taAgy.Agent != "agy" {
		t.Fatalf("terminal agy sem sessão deveria listar opções: %+v", opts)
	}
	hasCodex, hasClaude := false, false
	for _, o := range taAgy.Options {
		if o.Agent == "codex" {
			hasCodex = true
		}
		if o.Agent == "claude" {
			hasClaude = true
		}
	}
	if !hasCodex || !hasClaude {
		t.Fatalf("terminal agy deveria listar claude e codex: %+v", taAgy.Options)
	}

	taCodex, ok := opts[codexTm.Info().ID]
	if !ok || taCodex.Agent != "codex" {
		t.Fatalf("terminal codex sem sessão deveria listar opções: %+v", opts)
	}
	hasAgy := false
	for _, o := range taCodex.Options {
		if o.Agent == "agy" {
			hasAgy = true
		}
	}
	if !hasAgy {
		t.Fatalf("terminal codex deveria listar agy: %+v", taCodex.Options)
	}

	// 3. Troca Antigravity (sem sessão) -> Codex
	rec := m.post(t, "/api/account-switches", map[string]any{
		"terminal_id": agyTm.Info().ID,
		"to_agent":    "codex",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST agy->codex = %d %s", rec.Code, rec.Body)
	}
	swKeyAgy := termSwitchID(agyTm.Info().ID)
	deadline := time.Now().Add(5 * time.Second)
	var swAgy accounts.Switch
	for time.Now().Before(deadline) {
		if cur, ok := m.s.deps.Switches.Get(swKeyAgy); ok && cur.State == accounts.SwitchDone {
			swAgy = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if swAgy.State != accounts.SwitchDone || swAgy.NewTerminalID == "" {
		t.Fatalf("troca agy->codex não concluiu: %+v", swAgy)
	}
	newCodexTm, ok := m.mgr.Get(swAgy.NewTerminalID)
	if !ok || newCodexTm.Info().Agent != "codex" || newCodexTm.Info().Dir != m.projDir {
		t.Fatalf("novo terminal codex = %+v", newCodexTm.Info())
	}
	if got := readFileWait(t, codexArgsOut); !strings.Contains(got, "trocou de Antigravity para Codex") {
		t.Fatalf("prompt do codex = %q", got)
	}

	// 4. Troca Codex (sem sessão, com CardKey) -> Antigravity preserva CardKey e NOBRE_RESUME
	rec = m.post(t, "/api/account-switches", map[string]any{
		"terminal_id": codexTm.Info().ID,
		"to_agent":    "agy",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST codex->agy = %d %s", rec.Code, rec.Body)
	}
	swKeyCodex := termSwitchID(codexTm.Info().ID)
	deadline = time.Now().Add(5 * time.Second)
	var swCodex accounts.Switch
	for time.Now().Before(deadline) {
		if cur, ok := m.s.deps.Switches.Get(swKeyCodex); ok && cur.State == accounts.SwitchDone {
			swCodex = cur
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if swCodex.State != accounts.SwitchDone || swCodex.NewTerminalID == "" {
		t.Fatalf("troca codex->agy não concluiu: %+v", swCodex)
	}
	newAgyTm, ok := m.mgr.Get(swCodex.NewTerminalID)
	if !ok || newAgyTm.Info().Agent != "agy" || newAgyTm.Info().CardKey != m.cardKey {
		t.Fatalf("novo terminal agy = %+v", newAgyTm.Info())
	}
	if envGot := strings.TrimSpace(readFileWait(t, m.agyEnvOut)); !strings.HasSuffix(envGot, "|"+m.cardKey) {
		t.Fatalf("NOBRE_RESUME ausente ao sair do Codex sem sessão: %q", envGot)
	}
}

func TestAccountOptionsAgySessaoServidorCompartilhado(t *testing.T) {
	m := newMultiProviderEnv(t)
	m.company.AllowedProviders = []string{"claude", "agy"}
	if _, err := m.st.UpdateCompany(m.company); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(m.projDir, "sub")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Terminal agy com PID X, enquanto a sessão no banco foi registrada com PID Y (servidor compartilhado do agy).
	agyTm, err := m.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: dir, Agent: "agy", Origin: termOriginPlatform})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.StartSession(domain.Session{
		ID: "agy:shared", Agent: "agy", ProviderSessionID: "conv-shared",
		ProjectID: &m.proj.ID, PID: agyTm.Info().PID + 99999, Cwd: dir,
		StartedAt: m.now, LastEventAt: m.now,
	}); err != nil {
		t.Fatal(err)
	}

	opts := m.getOptions(t)
	ta, ok := opts[agyTm.Info().ID]
	if !ok {
		t.Fatalf("terminal agy deveria aparecer mesmo com PID do servidor compartilhado: %+v", opts)
	}
	if ta.SessionID != "agy:shared" {
		t.Fatalf("esperava casar sessão agy:shared pelo diretório único, veio %q", ta.SessionID)
	}
}
