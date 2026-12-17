package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

func (e *execEnv) getOptions(t *testing.T) map[string]TerminalAccounts {
	t.Helper()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/account-options", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/account-options: %d %s", rec.Code, rec.Body)
	}
	var out map[string]TerminalAccounts
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v", err)
	}
	return out
}

func (e *execEnv) waitSwitchState(t *testing.T, want accounts.SwitchState) accounts.Switch {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sw, ok := e.s.deps.Switches.Get("s1"); ok && sw.State == want {
			return sw
		}
		time.Sleep(15 * time.Millisecond)
	}
	sw, _ := e.s.deps.Switches.Get("s1")
	t.Fatalf("timeout esperando estado %s; atual=%+v", want, sw)
	return sw
}

func TestAccountOptions(t *testing.T) {
	e := newExecEnv(t, true)
	e.reading(t, e.nobre, 42, e.now.Add(time.Hour))

	opts := e.getOptions(t)
	ta, ok := opts[e.oldTerm]
	if !ok {
		t.Fatalf("terminal %s não apareceu em account-options: %+v", e.oldTerm, opts)
	}
	if ta.SessionID != "s1" || ta.Current != "bravonix" || ta.TurnOpen {
		t.Fatalf("ta = %+v", ta)
	}
	if len(ta.Options) != 1 {
		t.Fatalf("esperava 1 opção (sem a atual), veio %+v", ta.Options)
	}
	o := ta.Options[0]
	if o.Name != "nobretech" || o.Pct != 42 || !o.LoggedIn || o.OverLimit {
		t.Fatalf("opção = %+v", o)
	}
}

func TestAccountOptionsSemSeletor(t *testing.T) {
	t.Run("projeto com ligação própria", func(t *testing.T) {
		e := newExecEnv(t, true)
		if _, err := e.st.DB.Exec(`UPDATE sessions SET project_id=? WHERE id='s1'`, e.projOwn.ID); err != nil {
			t.Fatal(err)
		}
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio, veio %+v", opts)
		}
	})

	t.Run("empresa com uma conta", func(t *testing.T) {
		e := newExecEnv(t, true)
		e.company.ClaudeAccounts = []string{"bravonix"}
		if _, err := e.st.UpdateCompany(e.company); err != nil {
			t.Fatal(err)
		}
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio, veio %+v", opts)
		}
	})

	t.Run("agente agy sem outro agente liberado", func(t *testing.T) {
		e := newExecEnv(t, true)
		e.company.AllowedProviders = []string{"agy"}
		if _, err := e.st.UpdateCompany(e.company); err != nil {
			t.Fatal(err)
		}
		tm, err := e.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir(), Agent: "agy", Origin: termOriginPlatform})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.DB.Exec(`UPDATE sessions SET pid=?, agent='agy' WHERE id='s1'`, tm.Info().PID); err != nil {
			t.Fatal(err)
		}
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio quando empresa só libera agy, veio %+v", opts)
		}
	})

	t.Run("origem nobre run", func(t *testing.T) {
		e := newExecEnv(t, true)
		tm, err := e.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir(), Agent: "claude", Origin: termOriginRun, Account: "bravonix"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.DB.Exec(`UPDATE sessions SET pid=? WHERE id='s1'`, tm.Info().PID); err != nil {
			t.Fatal(err)
		}
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio para nobre run, veio %+v", opts)
		}
	})

	t.Run("encerrado", func(t *testing.T) {
		e := newExecEnv(t, true)
		_ = e.mgr.Kill(e.oldTerm)
		tm, _ := e.mgr.Get(e.oldTerm)
		<-tm.Done()
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio para encerrado, veio %+v", opts)
		}
	})

	t.Run("sem conta conhecida", func(t *testing.T) {
		e := newExecEnv(t, true)
		tm, err := e.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir(), Agent: "claude", Origin: termOriginPlatform})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.DB.Exec(`UPDATE sessions SET pid=? WHERE id='s1'`, tm.Info().PID); err != nil {
			t.Fatal(err)
		}
		if opts := e.getOptions(t); len(opts) != 0 {
			t.Fatalf("esperava vazio sem conta conhecida, veio %+v", opts)
		}
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": tm.Info().ID, "to": "nobretech"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "este terminal não permite trocar de conta") {
			t.Fatalf("POST sem conta: %d %s", rec.Code, rec.Body)
		}
	})
}

func TestManualSemTurnoTrocaNaHora(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)

	// Limite 0 e origem em 10%
	set, _ := e.st.GetSettings()
	set.AccountSwitchPct = 0
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	e.reading(t, e.brav, 10, e.now.Add(time.Hour))

	go e.hookStart(t)
	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}

	sw := e.waitSwitchState(t, accounts.SwitchDone)
	if !sw.Manual {
		t.Fatalf("esperava Manual=true: %+v", sw)
	}
	args := e.readArgs(t)
	if len(args) < 4 || args[0] != "--resume" || args[1] != e.sid {
		t.Fatalf("args = %q", args)
	}
}

func TestManualComTurnoEsperaOFim(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)
	if err := e.st.TurnStart("s1", e.now); err != nil {
		t.Fatal(err)
	}

	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	sw, ok := e.s.deps.Switches.Get("s1")
	if !ok || sw.State != accounts.SwitchPending || !sw.Manual {
		t.Fatalf("esperava pending manual: %+v", sw)
	}
	tm, _ := e.mgr.Get(e.oldTerm)
	if tm.Info().EndedAt != nil {
		t.Fatal("terminal antigo não deveria ter encerrado com turno aberto")
	}

	// Fim de turno dispara a troca
	go e.hookStart(t)
	hold, handled := e.s.deps.Switches.TurnEnd("s1", false, true)
	if hold != "" || !handled {
		t.Fatalf("TurnEnd = (%q, %v)", hold, handled)
	}
	e.waitSwitchState(t, accounts.SwitchDone)
}

func TestManualSemCard(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	if err := e.st.DetachSessionCard("s1"); err != nil {
		t.Fatal(err)
	}
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)

	go e.hookStart(t)
	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST sem card = %d %s", rec.Code, rec.Body)
	}
	sw := e.waitSwitchState(t, accounts.SwitchDone)
	if sw.CardKey != "" {
		t.Fatalf("esperava CardKey vazio: %+v", sw)
	}
	args := e.readArgs(t)
	if len(args) < 4 || strings.Contains(args[3], "nobre note") {
		t.Fatalf("prompt sem card não deveria citar nobre note: %q", args)
	}
}

func TestManualContaAcimaDoLimiteFica(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)
	// nobretech já está em 95% (acima do limite padrão 90%)
	e.reading(t, e.nobre, 95, e.now.Add(time.Hour))

	go e.hookStart(t)
	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	sw := e.waitSwitchState(t, accounts.SwitchDone)
	if !sw.Pinned {
		t.Fatalf("esperava Pinned=true ao escolher conta acima do limite: %+v", sw)
	}

	// Leitura de 96% na conta escolhida não cria nova troca
	e.send(t, e.nobre, 96)
	sw, _ = e.s.deps.Switches.Get("s1")
	if sw.State != accounts.SwitchDone || !sw.Pinned {
		t.Fatalf("96%% não deveria tirar da conta escolhida: %+v", sw)
	}

	// 100% cria oferta Forced
	e.send(t, e.nobre, 100)
	sw, _ = e.s.deps.Switches.Get("s1")
	if sw.State != accounts.SwitchPending || !sw.Forced || sw.Manual {
		t.Fatalf("100%% deveria criar oferta Forced: %+v", sw)
	}
}

func TestManualSubstituiAutomatica(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	if err := e.st.TurnStart("s1", e.now); err != nil {
		t.Fatal(err)
	}
	// Oferta automática pendente
	e.offer(t)

	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	sw, _ := e.s.deps.Switches.Get("s1")
	if !sw.Manual || sw.State != accounts.SwitchPending {
		t.Fatalf("esperava troca manual substituindo automática: %+v", sw)
	}
}

func TestManualRecusas(t *testing.T) {
	t.Run("terminal inexistente 404", func(t *testing.T) {
		e := newExecEnv(t, true)
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": "t-nao-existe", "to": "nobretech"})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("terminal não permite trocar", func(t *testing.T) {
		e := newExecEnv(t, true)
		if _, err := e.st.DB.Exec(`UPDATE sessions SET project_id=? WHERE id='s1'`, e.projOwn.ID); err != nil {
			t.Fatal(err)
		}
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "este terminal não permite trocar de conta") {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
		assertStillAlive(t, e)
	})

	t.Run("conta fora da lista da empresa", func(t *testing.T) {
		e := newExecEnv(t, true)
		e.conversation(t)
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "pessoal"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "não está na lista da empresa do projeto") {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
		assertStillAlive(t, e)
	})

	t.Run("conta sem login", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("accounts.LoggedIn depende de .credentials.json (Linux)")
		}
		e := newExecEnv(t, true)
		e.conversation(t)
		_ = os.Remove(filepath.Join(e.nobre, ".credentials.json"))
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "está sem login") {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
		assertStillAlive(t, e)
	})

	t.Run("troca já em andamento", func(t *testing.T) {
		e := newExecEnv(t, true)
		e.conversation(t)
		e.offer(t)
		e.s.deps.Switches.Claim("s1")
		rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), accounts.ErrSwitchRunning.Error()) {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
		assertStillAlive(t, e)
	})
}

func assertStillAlive(t *testing.T, e *execEnv) {
	t.Helper()
	tm, ok := e.mgr.Get(e.oldTerm)
	if !ok || tm.Info().EndedAt != nil {
		t.Fatal("terminal antigo não deveria ter sido fechado")
	}
	c, err := e.st.GetCardByID(e.cardID)
	if err != nil || c.Column != domain.EmAndamento {
		t.Fatalf("card alterado: %+v (err=%v)", c, err)
	}
}

func TestManualSemConversa(t *testing.T) {
	e := newExecEnv(t, true)
	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), accounts.ErrNoConversation.Error()) {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	assertStillAlive(t, e)
}

func TestManualConversaEmDuasJanelas(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	if err := e.st.StartSession(domain.Session{
		ID: "s2", Agent: "claude", ProviderSessionID: e.sid, ProjectID: &e.proj.ID, PID: 9999,
		StartedAt: e.now, LastEventAt: e.now,
	}); err != nil {
		t.Fatal(err)
	}
	rec := e.post(t, "/api/account-switches", map[string]any{"terminal_id": e.oldTerm, "to": "nobretech"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "esta conversa está aberta em outra janela") {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	assertStillAlive(t, e)
}

func TestSweepNaoDescartaManual(t *testing.T) {
	e := newExecEnv(t, true)
	set, _ := e.st.GetSettings()
	set.AccountSwitchPct = 0
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	e.reading(t, e.brav, 10, e.now.Add(time.Hour))
	if err := e.st.TurnStart("s1", e.now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.deps.Switches.Request(accounts.Switch{
		SessionID: "s1", CardKey: e.cardKey, From: "bravonix", To: "nobretech", TerminalID: e.oldTerm,
	}); err != nil {
		t.Fatal(err)
	}

	e.s.sweepSwitches(e.now.Add(10 * time.Second))
	sw, ok := e.s.deps.Switches.Get("s1")
	if !ok || sw.State != accounts.SwitchPending || !sw.Manual {
		t.Fatalf("sweep descartou troca manual: ok=%v sw=%+v", ok, sw)
	}
}
