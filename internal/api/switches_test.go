package api

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/claude"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/board"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// switchEnv é o rotEnv com o livro de trocas e uma sessão viva com card.
type switchEnv struct {
	*rotEnv
	h   http.Handler
	sid string
}

func newSwitchEnv(t *testing.T, own, withCard bool) *switchEnv {
	t.Helper()
	e := &switchEnv{rotEnv: newRotEnv(t), sid: "claude-sess-1"}
	project := e.proj
	if own {
		project = e.projOwn
	}
	e.s.deps.Switches = accounts.NewSwitchBook()
	mux := http.NewServeMux()
	e.s.planLimitsRoutes(mux)
	e.s.switchRoutes(mux)
	e.s.overviewRoutes(mux)
	e.h = mux
	sess := domain.Session{ID: "s1", Agent: "claude", ProviderSessionID: e.sid, ProjectID: &project.ID, PID: 4242,
		StartedAt: e.now, LastEventAt: e.now}
	if withCard {
		c, err := e.st.CreateCard(domain.Card{ProjectID: project.ID, Title: "troca"})
		if err != nil {
			t.Fatal(err)
		}
		sess.CardID = &c.ID
	}
	if err := e.st.StartSession(sess); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *switchEnv) post(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *switchEnv) send(t *testing.T, dir string, pct float64) {
	t.Helper()
	rec := e.post(t, "/api/plan-limits", map[string]any{
		"session_id": e.sid, "agent": "claude", "config_dir": dir,
		"rate_limits": map[string]any{"five_hour": map[string]any{
			"used_percentage": pct, "resets_at": float64(e.now.Add(time.Hour).Unix())}},
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST plan-limits: %d %s", rec.Code, rec.Body)
	}
}

func (e *switchEnv) list(t *testing.T) []accounts.Switch {
	t.Helper()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/account-switches", nil))
	var out []accounts.Switch
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSwitchLeituraAcimaDoLimiteCriaTrocaUnica(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	for i := 0; i < 5; i++ {
		e.send(t, e.brav, 91)
	}
	got := e.list(t)
	if len(got) != 1 {
		t.Fatalf("trocas: %+v", got)
	}
	sw := got[0]
	if sw.From != "bravonix" || sw.To != "nobretech" || sw.Pct != 91 || sw.Window != "five_hour" ||
		sw.SessionID != "s1" || sw.State != accounts.SwitchPending || sw.Platform {
		t.Fatalf("troca: %+v", sw)
	}
	if !strings.HasPrefix(sw.CardKey, "NAC-") && sw.CardKey == "" {
		t.Fatalf("card_key vazio")
	}
	// A troca guarda o resets_at da janela que a disparou.
	if want := e.now.Add(time.Hour); sw.WindowResetsAt == nil || !sw.WindowResetsAt.Equal(want) {
		t.Fatalf("window_resets_at = %v, quer %v", sw.WindowResetsAt, want)
	}
}

func TestSwitchNaoOferece(t *testing.T) {
	cases := map[string]func(t *testing.T) *switchEnv{
		"sessão sem card": func(t *testing.T) *switchEnv { return newSwitchEnv(t, false, false) },
		"ligação própria": func(t *testing.T) *switchEnv { return newSwitchEnv(t, true, true) },
		"uma conta só": func(t *testing.T) *switchEnv {
			e := newSwitchEnv(t, false, true)
			c := e.company
			c.ClaudeAccounts = []string{"bravonix"}
			if _, err := e.st.UpdateCompany(c); err != nil {
				t.Fatal(err)
			}
			return e
		},
		"próxima também no limite": func(t *testing.T) *switchEnv {
			e := newSwitchEnv(t, false, true)
			e.reading(t, e.nobre, 95, e.now.Add(time.Hour))
			return e
		},
		"troca desligada": func(t *testing.T) *switchEnv {
			e := newSwitchEnv(t, false, true)
			set, _ := e.st.GetSettings()
			set.AccountSwitchPct = 0
			if err := e.st.PutSettings(set); err != nil {
				t.Fatal(err)
			}
			return e
		},
		"abaixo do limite": func(t *testing.T) *switchEnv { return nil },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			e := mk(t)
			pct := 91.0
			if e == nil {
				e = newSwitchEnv(t, false, true)
				pct = 50
			}
			e.send(t, e.brav, pct)
			if got := e.list(t); len(got) != 0 {
				t.Fatalf("trocas: %+v", got)
			}
		})
	}
}

func TestSwitchPlatformQuandoHaTerminalComOPIDDaSessao(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	term, err := mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.s.deps.Terminals = mgr
	sess, _ := e.st.GetSession("s1")
	e.s.offerSwitch(withPID(sess, term.Info().PID), e.brav, domain.PlanReading{Agent: "claude",
		FiveHour: &domain.PlanWindow{UsedPct: 95}})
	got := e.list(t)
	if len(got) != 1 || !got[0].Platform {
		t.Fatalf("trocas: %+v", got)
	}
}

func withPID(s domain.Session, pid int) domain.Session { s.PID = pid; return s }

// Terminal da plataforma já encerrado com o mesmo PID (PID reaproveitado pelo
// sistema) não faz a sessão contar como da plataforma.
func TestSwitchTerminalEncerradoNaoContaComoPlataforma(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	term, err := mgr.Start(pty.StartSpec{Argv: []string{"true"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-term.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("o terminal não encerrou")
	}
	e.s.deps.Terminals = mgr
	sess, _ := e.st.GetSession("s1")
	e.s.offerSwitch(withPID(sess, term.Info().PID), e.brav, domain.PlanReading{Agent: "claude",
		FiveHour: &domain.PlanWindow{UsedPct: 95}})
	got := e.list(t)
	if len(got) != 1 || got[0].Platform {
		t.Fatalf("trocas: %+v", got)
	}
}

func TestSwitchCancelar(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	if rec := e.post(t, "/api/account-switches/s1/cancel", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("sem troca: %d", rec.Code)
	}
	e.send(t, e.brav, 91)
	if rec := e.post(t, "/api/account-switches/s1/cancel", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("cancelar: %d", rec.Code)
	}
	if got := e.list(t); len(got) != 1 || got[0].State != accounts.SwitchCancelled {
		t.Fatalf("trocas: %+v", got)
	}
	// reenviar a leitura não ressuscita a troca cancelada
	e.send(t, e.brav, 92)
	if got := e.list(t); got[0].State != accounts.SwitchCancelled {
		t.Fatalf("ressuscitou: %+v", got)
	}
}

func TestSwitchCancelarAposIniciarDa409(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	e.send(t, e.brav, 91)
	e.s.deps.Switches.Start("s1")
	if rec := e.post(t, "/api/account-switches/s1/cancel", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "a troca já começou") {
		t.Fatalf("running: %d %s", rec.Code, rec.Body)
	}
	for _, errMsg := range []string{"", "falhou ao abrir"} { // done, failed
		e.s.deps.Switches.Finish("s1", "t9", errMsg)
		if rec := e.post(t, "/api/account-switches/s1/cancel", nil); rec.Code != http.StatusConflict ||
			!strings.Contains(rec.Body.String(), "a troca já terminou") {
			t.Fatalf("terminada (%q): %d %s", errMsg, rec.Code, rec.Body)
		}
	}
}

func TestSwitchAlertaNoOverview(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	e.send(t, e.brav, 91)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/overview", nil))
	var o struct {
		Alerts []Alert `json:"alerts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	card := e.list(t)[0].CardKey
	want := "Conta bravonix em 91% do limite de 5h: reabra " + card + " na plataforma para seguir na conta nobretech."
	for _, a := range o.Alerts {
		if a.Kind == "account_switch" {
			if a.Text != want || a.CardKey != card || a.Agent != "claude" || a.Account != "bravonix" {
				t.Fatalf("alerta: %+v", a)
			}
			return
		}
	}
	t.Fatalf("sem alerta account_switch: %+v", o.Alerts)
}

func TestSwitchAlertaJanelaSemanal(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
		Window: domain.PlanSevenDay, Pct: 92, Platform: true})
	got := e.s.switchAlerts()
	want := "Conta bravonix em 92% do limite semanal: NAC-1 reabre na conta nobretech ao fim do turno."
	if len(got) != 1 || got[0].Text != want {
		t.Fatalf("alertas: %+v", got)
	}
}

// execEnv é o switchEnv com o que a execução da troca usa: o claude falso
// (grava o CLAUDE_CONFIG_DIR que recebeu), o gerenciador de terminais e o
// terminal da plataforma onde a sessão s1 roda.
type execEnv struct {
	*switchEnv
	mgr        *pty.Manager
	envOut     string
	argsOut    string
	failResume string
	oldTerm    string
	cardKey    string
	cardID     int64
}

func newExecEnv(t *testing.T, platform bool) *execEnv {
	t.Helper()
	e := &execEnv{switchEnv: newSwitchEnv(t, false, true)}
	e.s.deps.DataDir = t.TempDir()
	if err := os.MkdirAll(e.projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	e.envOut = filepath.Join(tmpDir, "env.out")
	e.argsOut = filepath.Join(tmpDir, "args.out")
	e.failResume = filepath.Join(tmpDir, "fail-resume")
	bin := filepath.Join(t.TempDir(), "claude")
	if fakeExes {
		bin = installFake(t, bin, fakeSpec{Mode: "envout", Out: e.envOut, ArgsOut: e.argsOut, FailResume: e.failResume})
	} else {
		script := "#!/bin/sh\n" +
			"if [ -f " + e.failResume + " ] && [ \"$1\" = \"--resume\" ]; then\n" +
			"  want=$(cat " + e.failResume + ")\n" +
			"  if [ -z \"$want\" ] || [ \"$want\" = \"1\" ] || [ \"$want\" = \"$CLAUDE_CONFIG_DIR\" ]; then exit 1; fi\n" +
			"fi\n" +
			"echo \"$CLAUDE_CONFIG_DIR|$NOBRE_RESUME\" > " + e.envOut + "\n" +
			"printf '%s\\n' \"$@\" > " + e.argsOut + "\n" +
			"sleep 30\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ad := claude.New(e.st, adapter.Deps{Now: func() time.Time { return e.now }})
	ad.SetPaths(claude.Paths{ClaudeBin: bin})
	e.s.deps.Agents = agents.New(ad)
	e.mgr = pty.NewManager(pty.Options{})
	t.Cleanup(e.mgr.Close)
	e.s.deps.Terminals = e.mgr
	if platform {
		term, err := e.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir(), Agent: "claude", Origin: termOriginPlatform, Account: "bravonix"})
		if err != nil {
			t.Fatal(err)
		}
		e.oldTerm = term.Info().ID
		if _, err := e.st.DB.Exec(`UPDATE sessions SET pid=? WHERE id='s1'`, term.Info().PID); err != nil {
			t.Fatal(err)
		}
	}
	sess, _ := e.st.GetSession("s1")
	c, err := e.st.GetCardByID(*sess.CardID)
	if err != nil {
		t.Fatal(err)
	}
	e.cardKey, e.cardID = c.Key, c.ID
	if err := e.st.MoveCard(c.Key, domain.EmAndamento); err != nil { // a sessão viva trabalha nele
		t.Fatal(err)
	}
	return e
}

// offer cria a troca bravonix → nobretech com a leitura de 92% (o mapa já
// aponta o projeto para a nobretech).
func (e *execEnv) offer(t *testing.T) accounts.Switch {
	t.Helper()
	e.send(t, e.brav, 92)
	got := e.list(t)
	if len(got) != 1 {
		t.Fatalf("trocas: %+v", got)
	}
	return got[0]
}

// run executa a troca pelo livro (Start → executor) e espera terminar.
func (e *execEnv) run(t *testing.T) accounts.Switch {
	t.Helper()
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)
	if !e.s.deps.Switches.Start("s1") {
		t.Fatal("Start recusou")
	}
	return e.waitFinal(t)
}

// waitFinal espera a troca terminar: done, failed, refused ou fora do livro.
func (e *execEnv) waitFinal(t *testing.T) accounts.Switch {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sw, ok := e.s.deps.Switches.Get("s1")
		if !ok || sw.State == accounts.SwitchDone || sw.State == accounts.SwitchFailed || sw.State == accounts.SwitchRefused {
			return sw // !ok: falhou antes de mexer e saiu do livro (State "")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a troca não terminou")
	return accounts.Switch{}
}

func (e *execEnv) envSeen(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(e.envOut); err == nil && len(b) > 0 {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("o claude falso não abriu")
	return ""
}

func (e *execEnv) notes(t *testing.T) []string {
	t.Helper()
	evs, err := e.st.SessionEvents([]string{"s1"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range evs {
		if ev.Kind != domain.EvNote || ev.CardID == nil || *ev.CardID != e.cardID {
			continue
		}
		var d struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(ev.Data, &d)
		out = append(out, d.Text)
	}
	return out
}

func drain(ch <-chan string) map[string]bool {
	got := map[string]bool{}
	for {
		select {
		case k := <-ch:
			got[k] = true
		default:
			return got
		}
	}
}

func TestSwitchExecutaNaPlataforma(t *testing.T) {
	e := newExecEnv(t, true)
	sw := e.offer(t)
	if !sw.Platform {
		t.Fatalf("troca deveria ser da plataforma: %+v", sw)
	}
	ch, cancel := e.s.hub.Subscribe()
	defer cancel()
	got := e.run(t)
	if got.State != accounts.SwitchDone || got.Error != "" || got.NewTerminalID == "" ||
		got.OldTerminalID != e.oldTerm || got.To != "nobretech" {
		t.Fatalf("troca: %+v", got)
	}
	if _, ok := e.mgr.Get(e.oldTerm); ok {
		t.Fatal("o terminal antigo não foi fechado")
	}
	nt, ok := e.mgr.Get(got.NewTerminalID)
	if !ok || nt.Info().Agent != "claude" || nt.Info().CardKey != e.cardKey {
		t.Fatalf("terminal novo: %v %+v", ok, nt)
	}
	if seen := e.envSeen(t); seen != e.nobre+"|"+e.cardKey {
		t.Fatalf("o claude reaberto viu %q, quer %q", seen, e.nobre+"|"+e.cardKey)
	}
	c, _ := e.st.GetCardByID(e.cardID)
	want := "Troca de conta por limite (bravonix → nobretech, 5h em 92%). Última nota: nenhuma."
	if c.WhereStopped != want {
		t.Fatalf("Onde parei = %q, quer %q", c.WhereStopped, want)
	}
	if c.Column != domain.Pausado {
		t.Fatalf("coluna %s", c.Column)
	}
	if n := e.notes(t); len(n) != 1 || n[0] != "Conta trocada de bravonix para nobretech (limite de 5h em 92%)." {
		t.Fatalf("notas: %q", n)
	}
	if s, _ := e.st.GetSession("s1"); s.CardID != nil {
		t.Fatal("a sessão antiga continua com o card")
	}
	pub := drain(ch)
	for _, k := range []string{"switches", "cards", "terminals"} {
		if !pub[k] {
			t.Fatalf("não publicou %s: %v", k, pub)
		}
	}
}

func TestSwitchOndePareiRecenteNaoESobrescrito(t *testing.T) {
	e := newExecEnv(t, true)
	if err := e.st.SetWhereStopped(e.cardID, "parei no handler.", e.now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.offer(t)
	if got := e.run(t); got.State != accounts.SwitchDone {
		t.Fatalf("troca: %+v", got)
	}
	if c, _ := e.st.GetCardByID(e.cardID); c.WhereStopped != "parei no handler." {
		t.Fatalf("sobrescreveu: %q", c.WhereStopped)
	}
}

func TestSwitchOndePareiAntigoComEdicaoDepois(t *testing.T) {
	e := newExecEnv(t, true)
	if err := e.st.SetWhereStopped(e.cardID, "parei no handler.", e.now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AddEvent(domain.Event{SessionID: "s1", Kind: domain.EvFileEdit,
		Data: []byte(`{"path":"a.go"}`), At: e.now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	e.offer(t)
	if got := e.run(t); got.State != accounts.SwitchDone {
		t.Fatalf("troca: %+v", got)
	}
	want := "Troca de conta por limite (bravonix → nobretech, 5h em 92%). Última nota: parei no handler."
	if c, _ := e.st.GetCardByID(e.cardID); c.WhereStopped != want {
		t.Fatalf("Onde parei = %q, quer %q", c.WhereStopped, want)
	}
}

// Janela semanal: nota e "Onde parei" dizem "semanal", como a faixa.
func TestSwitchJanelaSemanalNaNotaENoOndeParei(t *testing.T) {
	e := newExecEnv(t, true)
	e.reading(t, e.brav, 92, e.now.Add(time.Hour))
	e.s.recheckRotation()
	e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: e.cardKey, From: "bravonix", To: "nobretech",
		Window: domain.PlanSevenDay, Pct: 92, Platform: true})
	if got := e.run(t); got.State != accounts.SwitchDone {
		t.Fatalf("troca: %+v", got)
	}
	if n := e.notes(t); len(n) != 1 || n[0] != "Conta trocada de bravonix para nobretech (limite semanal em 92%)." {
		t.Fatalf("notas: %q", n)
	}
	want := "Troca de conta por limite (bravonix → nobretech, semanal em 92%). Última nota: nenhuma."
	if c, _ := e.st.GetCardByID(e.cardID); c.WhereStopped != want {
		t.Fatalf("Onde parei = %q, quer %q", c.WhereStopped, want)
	}
}

// Um "Onde parei" automático de troca anterior não é aninhado: vale a última
// nota dele.
func TestSwitchOndePareiAutomaticoNaoAninha(t *testing.T) {
	for prev, last := range map[string]string{
		"Troca de conta por limite (nobretech → bravonix, 5h em 95%). Última nota: parei no handler.": "parei no handler",
		"Troca de conta por limite (nobretech → bravonix, 5h em 95%). Última nota: nenhuma.":          "nenhuma",
	} {
		t.Run(last, func(t *testing.T) {
			e := newExecEnv(t, true)
			if err := e.st.SetWhereStopped(e.cardID, prev, e.now.Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err := e.st.AddEvent(domain.Event{SessionID: "s1", Kind: domain.EvFileEdit,
				Data: []byte(`{"path":"a.go"}`), At: e.now.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
			e.offer(t)
			if got := e.run(t); got.State != accounts.SwitchDone {
				t.Fatalf("troca: %+v", got)
			}
			want := "Troca de conta por limite (bravonix → nobretech, 5h em 92%). Última nota: " + last + "."
			if c, _ := e.st.GetCardByID(e.cardID); c.WhereStopped != want {
				t.Fatalf("Onde parei = %q, quer %q", c.WhereStopped, want)
			}
		})
	}
}

// A sessão antiga ainda pode estar viva com o card: a reabertura usa forçar.
func TestSwitchAbreComForce(t *testing.T) {
	e := newExecEnv(t, true)
	if err := e.st.StartSession(domain.Session{ID: "s2", Agent: "claude", PID: os.Getpid(), CardID: &e.cardID,
		StartedAt: e.now, LastEventAt: e.now}); err != nil {
		t.Fatal(err)
	}
	e.offer(t)
	if got := e.run(t); got.State != accounts.SwitchDone || got.NewTerminalID == "" {
		t.Fatalf("troca: %+v", got)
	}
}

func TestSwitchFalhaAoAbrirDeixaCardPausado(t *testing.T) {
	e := newExecEnv(t, true)
	if err := os.RemoveAll(e.projDir); err != nil { // o terminal novo não consegue entrar na pasta
		t.Fatal(err)
	}
	e.offer(t)
	ch, cancel := e.s.hub.Subscribe()
	defer cancel()
	got := e.run(t)
	if got.State != accounts.SwitchFailed || !strings.HasSuffix(got.Error, restartLaunchFailed) ||
		!strings.Contains(got.Error, "não consegui iniciar o terminal") {
		t.Fatalf("troca: %+v", got)
	}
	if c, _ := e.st.GetCardByID(e.cardID); c.Column != domain.Pausado {
		t.Fatalf("coluna %s", c.Column)
	}
	if !drain(ch)["switches"] {
		t.Fatal("não publicou switches")
	}
	if _, ok := e.mgr.Get(e.oldTerm); ok {
		t.Fatal("falha depois de encerrar o terminal antigo deveria tirá-lo da lista")
	}
}

func TestSwitchSemContaDisponivelNaoFechaTerminal(t *testing.T) {
	e := newExecEnv(t, true)
	e.offer(t)
	e.reading(t, e.nobre, 95, e.now.Add(time.Hour)) // a reserva chegou ao limite depois da oferta
	ch, cancel := e.s.hub.Subscribe()
	defer cancel()
	got := e.run(t)
	if got.State != accounts.SwitchRefused || got.Error != msgNoSwitchAccount || got.OldTerminalID != "" {
		t.Fatalf("falha sem efeito deveria ficar recusada com o motivo: %+v", got)
	}
	if !drain(ch)["switches"] {
		t.Fatal("não publicou switches")
	}
	if e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", From: "bravonix", To: "nobretech", Window: "five_hour", Pct: 92, Platform: true}) {
		t.Fatal("nova oferta duplicou a troca recusada")
	}
	want := "Troca de conta de " + e.cardKey + " recusada: " + msgNoSwitchAccount
	if a := e.s.switchAlerts(); len(a) != 1 || a[0].Text != want || a[0].Kind != "account_switch" ||
		a[0].CardKey != e.cardKey || a[0].Account != "bravonix" {
		t.Fatalf("alertas: %+v", a)
	}
	if tm, ok := e.mgr.Get(e.oldTerm); !ok || tm.Info().EndedAt != nil {
		t.Fatal("fechou o terminal sem ter para onde ir")
	}
	if s, _ := e.st.GetSession("s1"); s.CardID == nil {
		t.Fatal("desligou o card sem ter para onde ir")
	}
	if n := e.notes(t); len(n) != 0 {
		t.Fatalf("gravou nota: %q", n)
	}
}

func TestSwitchPanicNoExecutorViraFalha(t *testing.T) {
	hub := NewHub()
	t.Cleanup(hub.Close)
	book := accounts.NewSwitchBook()
	s := &server{hub: hub, deps: Deps{Switches: book, Hub: hub, Now: time.Now}} // sem store: pânico
	book.Offer(accounts.Switch{SessionID: "s1", Platform: true})
	book.SetExecutor(s.executeSwitch)
	book.Start("s1")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sw, _ := book.Get("s1"); sw.State == accounts.SwitchFailed {
			if sw.Error == "" {
				t.Fatal("falha sem mensagem")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("o pânico não virou falha")
}

func TestSweepSwitches(t *testing.T) {
	cases := []struct {
		name     string
		idle     time.Duration
		platform bool
		prep     func(e *switchEnv)
		want     accounts.SwitchState
	}{
		{"parada há 61 s", 61 * time.Second, true, nil, accounts.SwitchRunning},
		{"parada há 60 s", 60 * time.Second, true, nil, accounts.SwitchRunning},
		{"ativa há 30 s", 30 * time.Second, true, nil, accounts.SwitchPending},
		{"cancelada", 61 * time.Second, true, func(e *switchEnv) {
			e.reading(t, e.brav, 92, e.now.Add(time.Hour)) // origem ainda no limite: a cancelada fica
			e.s.deps.Switches.Cancel("s1")
		}, accounts.SwitchCancelled},
		{"terminal do sistema", 61 * time.Second, false, nil, accounts.SwitchPending},
		{"sessão encerrada sai do livro", 61 * time.Second, true, func(e *switchEnv) {
			_ = e.st.EndSession("s1", "exit", e.now)
		}, ""},
		{"cancelada de sessão encerrada sai do livro", 61 * time.Second, false, func(e *switchEnv) {
			e.s.deps.Switches.Cancel("s1")
			_ = e.st.EndSession("s1", "exit", e.now)
		}, ""},
		{"recusada de sessão encerrada sai do livro", 61 * time.Second, true, func(e *switchEnv) {
			e.reading(t, e.brav, 92, e.now.Add(time.Hour)) // origem ainda no limite
			e.s.deps.Switches.Claim("s1")
			e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
			_ = e.st.EndSession("s1", "exit", e.now)
		}, ""},
		{"dispensada fica escondida", 61 * time.Second, true, func(e *switchEnv) {
			e.reading(t, e.brav, 92, e.now.Add(time.Hour))
			e.s.deps.Switches.Claim("s1")
			e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
			e.s.deps.Switches.Dismiss("s1")
		}, accounts.SwitchCancelled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			ran := make(chan accounts.Switch, 1)
			e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
			e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
				Window: "five_hour", Pct: 92, Platform: tc.platform})
			if tc.prep != nil {
				tc.prep(e)
			}
			e.s.sweepSwitches(e.now.Add(tc.idle))
			sw, ok := e.s.deps.Switches.Get("s1")
			if tc.want == "" {
				if ok {
					t.Fatalf("troca de sessão encerrada ficou: %+v", sw)
				}
				return
			}
			if sw.State != tc.want {
				t.Fatalf("estado %s, quer %s", sw.State, tc.want)
			}
			if tc.want == accounts.SwitchRunning {
				select {
				case <-ran:
				case <-time.After(2 * time.Second):
					t.Fatal("executor não rodou")
				}
			}
		})
	}
}

// Com o turno aberto, a varredura só troca sem segurar quando o uso ATUAL da
// conta de origem chegou a 100% (o agente parou por limite) ou a troca foi
// forçada; o Pct da oferta não conta. Sem turno aberto, 60 s parada basta.
func TestSweepSwitchesTurnoAberto(t *testing.T) {
	cases := []struct {
		name     string
		turn     bool
		idle     time.Duration
		usage    float64 // leitura atual da bravonix
		offerPct float64
		forced   bool
		want     accounts.SwitchState
	}{
		{"turno aberto, 92% há 61 s fica pendente", true, 61 * time.Second, 92, 92, false, accounts.SwitchPending},
		{"turno aberto, 100% há 61 s troca", true, 61 * time.Second, 100, 92, false, accounts.SwitchRunning},
		{"turno aberto, oferta em 100% mas uso atual 92% fica pendente", true, 61 * time.Second, 92, 100, false, accounts.SwitchPending},
		{"turno aberto, 100% ativa há 30 s fica pendente", true, 30 * time.Second, 100, 92, false, accounts.SwitchPending},
		{"turno aberto, forçada troca", true, 61 * time.Second, 92, 92, true, accounts.SwitchRunning},
		{"turno fechado, 92% há 61 s troca", false, 61 * time.Second, 92, 92, false, accounts.SwitchRunning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			ran := make(chan accounts.Switch, 1)
			e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
			e.reading(t, e.brav, tc.usage, e.now.Add(time.Hour))
			if tc.turn {
				if err := e.st.TurnStart("s1", e.now.Add(-time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
				Window: "five_hour", Pct: tc.offerPct, Platform: true})
			if tc.forced {
				e.s.deps.Switches.Cancel("s1")
				e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", Pct: 100})
				if sw, _ := e.s.deps.Switches.Get("s1"); !sw.Forced || sw.State != accounts.SwitchPending {
					t.Fatalf("não forçou: %+v", sw)
				}
			}
			e.s.sweepSwitches(e.now.Add(tc.idle))
			sw, _ := e.s.deps.Switches.Get("s1")
			if sw.State != tc.want {
				t.Fatalf("estado %s, quer %s", sw.State, tc.want)
			}
			if tc.want == accounts.SwitchRunning {
				select {
				case <-ran:
				case <-time.After(2 * time.Second):
					t.Fatal("executor não rodou")
				}
			}
		})
	}
}

// Fim da sessão antiga pelos dois caminhos (gancho sessionEnd e reconciliação
// com o processo morto) com a troca em andamento: o livro mantém a troca e o
// card segue retomável na conta nova.
func TestSwitchFimDaSessaoNaoApagaTrocaEmAndamento(t *testing.T) {
	for _, path := range []string{"gancho", "reconcile"} {
		t.Run(path, func(t *testing.T) {
			e := newExecEnv(t, true)
			e.offer(t)
			sw, ok := e.s.deps.Switches.Claim("s1")
			if !ok {
				t.Fatal("claim recusou")
			}
			switch path {
			case "gancho": // o que o agentcore faz no Ended
				e.s.deps.Switches.SessionEnded("s1")
				if err := board.FinishSession(e.st, "s1", "encerrada pelo agente", e.now); err != nil {
					t.Fatal(err)
				}
			case "reconcile":
				set, _ := e.st.GetSettings()
				set.GraceMin = 0
				live := board.Liveness{ProcRoot: t.TempDir()} // nenhum processo: morto
				for _, at := range []time.Time{e.now, e.now.Add(time.Second)} {
					if _, err := board.Reconcile(e.st, live, at, set); err != nil {
						t.Fatal(err)
					}
				}
			}
			if s, _ := e.st.GetSession("s1"); s.Live() {
				t.Fatal("a sessão antiga deveria ter terminado")
			}
			if cur, ok := e.s.deps.Switches.Get("s1"); !ok || cur.State != accounts.SwitchRunning {
				t.Fatalf("a troca em andamento sumiu: %+v %v", cur, ok)
			}
			e.s.executeSwitch(sw)
			got, _ := e.s.deps.Switches.Get("s1")
			if got.State != accounts.SwitchDone || got.NewTerminalID == "" {
				t.Fatalf("troca: %+v", got)
			}
			if seen := e.envSeen(t); !strings.HasPrefix(seen, e.nobre+"|") {
				t.Fatalf("o claude reaberto viu %q", seen)
			}
		})
	}
}

// RF 5: depois de reiniciar o daemon o livro está vazio; a lista e o mapa seguem.
func TestSwitchLivroVazioAposRestart(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	e.s.deps.Switches = accounts.NewSwitchBook()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/account-switches", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("lista: %d %s", rec.Code, rec.Body)
	}
	e.reading(t, e.brav, 92, e.now.Add(time.Hour))
	e.s.recheckRotation()
	e.s.sweepSwitches(e.now.Add(time.Hour))
	if got := e.mapEntry(t, e.projDir); got != e.nobre {
		t.Fatalf("mapa aponta %q", got)
	}
}

func TestSwitchReabrirTerminalDoSistema(t *testing.T) {
	e := newExecEnv(t, false)
	other, err := e.mgr.Start(pty.StartSpec{Argv: []string{"sleep", "30"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if rec := e.post(t, "/api/account-switches/s1/reopen", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("sem troca: %d %s", rec.Code, rec.Body)
	}
	sw := e.offer(t)
	if sw.Platform {
		t.Fatalf("troca deveria ser de terminal do sistema: %+v", sw)
	}
	e.s.deps.Switches.Cancel("s1") // cancelada também reabre
	rec := e.post(t, "/api/account-switches/s1/reopen", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reabrir: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		TerminalID string `json:"terminal_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	got, _ := e.s.deps.Switches.Get("s1")
	if out.TerminalID == "" || got.State != accounts.SwitchDone || got.NewTerminalID != out.TerminalID || got.OldTerminalID != "" {
		t.Fatalf("resposta %s troca %+v", rec.Body, got)
	}
	if _, ok := e.mgr.Get(other.Info().ID); !ok {
		t.Fatal("fechou um terminal")
	}
	if seen := e.envSeen(t); seen != e.nobre+"|"+e.cardKey {
		t.Fatalf("o claude reaberto viu %q", seen)
	}
	s, _ := e.st.GetSession("s1")
	if s.CardID != nil || !s.Live() {
		t.Fatalf("sessão antiga: card %v viva %v", s.CardID, s.Live())
	}
	want := "Troca de conta por limite (bravonix → nobretech, 5h em 92%). Última nota: nenhuma."
	if c, _ := e.st.GetCardByID(e.cardID); c.WhereStopped != want {
		t.Fatalf("Onde parei = %q", c.WhereStopped)
	}
	if rec := e.post(t, "/api/account-switches/s1/reopen", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "a troca já terminou") {
		t.Fatalf("já feita: %d %s", rec.Code, rec.Body)
	}
}

func TestSwitchReabrirRecusaTrocaDaPlataforma(t *testing.T) {
	e := newExecEnv(t, true)
	e.offer(t)
	if rec := e.post(t, "/api/account-switches/s1/reopen", nil); rec.Code != http.StatusConflict {
		t.Fatalf("plataforma: %d %s", rec.Code, rec.Body)
	}
	if sw, _ := e.s.deps.Switches.Get("s1"); sw.State != accounts.SwitchPending {
		t.Fatalf("mudou a troca: %+v", sw)
	}
}

func TestSwitchReabrirSemContaDisponivel(t *testing.T) {
	e := newExecEnv(t, false)
	e.offer(t)
	e.reading(t, e.nobre, 95, e.now.Add(time.Hour))
	rec := e.post(t, "/api/account-switches/s1/reopen", nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Nenhuma outra conta do Claude disponível para trocar.") {
		t.Fatalf("reabrir: %d %s", rec.Code, rec.Body)
	}
	if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchRefused || sw.Error != msgNoSwitchAccount {
		t.Fatalf("falha sem efeito deveria ficar recusada com o motivo: %+v %v", sw, ok)
	}
}

// A janela da conta de origem venceu entre a oferta e a execução: o mapa volta
// a entregá-la, então a troca falha sem mexer em nada.
func TestSwitchOrigemVoltouAoLimiteNaoTroca(t *testing.T) {
	e := newExecEnv(t, false)
	logs := &syncBuf{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	e.offer(t) // leitura de 92% da bravonix vence em 1 h
	e.now = e.now.Add(2 * time.Hour)
	rec := e.post(t, "/api/account-switches/s1/reopen", nil)
	if got := logs.String(); !strings.Contains(got, "troca de conta da sessão s1 descartada") ||
		!strings.Contains(got, "voltou a ficar abaixo do limite") {
		t.Fatalf("sem log da troca descartada: %q", got)
	}
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "A conta bravonix voltou a ficar abaixo do limite") {
		t.Fatalf("reabrir: %d %s", rec.Code, rec.Body)
	}
	if s, _ := e.st.GetSession("s1"); s.CardID == nil {
		t.Fatal("desligou o card")
	}
	if n := e.notes(t); len(n) != 0 {
		t.Fatalf("gravou nota: %q", n)
	}
	if sw, ok := e.s.deps.Switches.Get("s1"); ok {
		t.Fatalf("falha sem efeito deveria sair do livro: %+v", sw)
	}
	if !e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", From: "bravonix", To: "nobretech", Window: "five_hour", Pct: 92}) {
		t.Fatal("a sessão não aceita nova troca")
	}
}

// Ordem real: a troca termina, o card já tem a sessão nova e só então a
// antiga encerra (gancho ou reconciliação). O card fica com a sessão nova.
func TestSwitchFimDaSessaoAntigaDepoisDaTroca(t *testing.T) {
	for _, path := range []string{"gancho", "reconcile"} {
		t.Run(path, func(t *testing.T) {
			e := newExecEnv(t, true)
			e.offer(t)
			if got := e.run(t); got.State != accounts.SwitchDone {
				t.Fatalf("troca: %+v", got)
			}
			if err := e.st.StartSession(domain.Session{ID: "s3", Agent: "claude", PID: os.Getpid(),
				StartedAt: e.now, LastEventAt: e.now}); err != nil {
				t.Fatal(err)
			}
			if err := e.st.AttachSession("s3", e.cardKey, false); err != nil {
				t.Fatal(err)
			}
			switch path {
			case "gancho":
				e.s.deps.Switches.SessionEnded("s1")
				if err := board.FinishSession(e.st, "s1", "encerrada pelo agente", e.now); err != nil {
					t.Fatal(err)
				}
			case "reconcile":
				set, _ := e.st.GetSettings()
				set.GraceMin = 0
				// só o processo da sessão nova existe
				live := board.Liveness{ProcRoot: fakeProcRoot(t, os.Getpid())}
				for _, at := range []time.Time{e.now, e.now.Add(time.Second)} {
					if _, err := board.Reconcile(e.st, live, at, set); err != nil {
						t.Fatal(err)
					}
				}
			}
			if s, _ := e.st.GetSession("s1"); s.Live() {
				t.Fatal("a sessão antiga deveria ter terminado")
			}
			if c, _ := e.st.GetCardByID(e.cardID); c.Column != domain.EmAndamento {
				t.Fatalf("coluna %s", c.Column)
			}
			e.s.sweepSwitches(e.now)
			if cur, ok := e.s.deps.Switches.Get("s1"); !ok || cur.State != accounts.SwitchDone {
				t.Fatalf("a troca sumiu: %+v %v", cur, ok)
			}
		})
	}
}

func fakeProcRoot(t *testing.T, pids ...int) string {
	t.Helper()
	root := t.TempDir()
	for _, pid := range pids {
		if err := os.MkdirAll(filepath.Join(root, strconv.Itoa(pid)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// New registra o executor no livro e o verificador varre as trocas paradas.
func TestSwitchNewLigaExecutorEVarredura(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	book := accounts.NewSwitchBook()
	New(e.st, Deps{Now: func() time.Time { return e.now.Add(2 * time.Minute) }, Hub: e.s.hub, Home: e.s.deps.Home,
		Switches: book, RotationTick: 10 * time.Millisecond})
	book.Offer(accounts.Switch{SessionID: "s1", From: "bravonix", To: "nobretech", Window: "five_hour", Pct: 92, Platform: true})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		// a origem não passou do limite: a troca falha antes de mexer e sai do
		// livro, mas foi o executor de New que rodou
		if _, ok := book.Get("s1"); !ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	sw, _ := book.Get("s1")
	t.Fatalf("a varredura não executou a troca: %+v", sw)
}

// refuseNoAccount deixa a troca de s1 recusada por falta de conta: a reserva
// nobretech chega ao limite depois da oferta.
func (e *execEnv) refuseNoAccount(t *testing.T) {
	t.Helper()
	e.offer(t)
	e.reading(t, e.nobre, 95, e.now.Add(time.Hour))
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)
	if !e.s.deps.Switches.Start("s1") {
		t.Fatal("Start recusou")
	}
	if got := e.waitFinal(t); got.State != accounts.SwitchRefused {
		t.Fatalf("troca: %+v", got)
	}
}

// freeReserve devolve a nobretech para baixo do limite (leitura mais nova).
func (e *execEnv) freeReserve(t *testing.T) {
	t.Helper()
	e.reading(t, e.nobre, 10, e.now.Add(90*time.Minute))
}

// RF 1: Tentar de novo com a mesma falha volta a recusada (sem duplicar nem
// travar); com outra falha, o motivo é o novo.
func TestSwitchTentarDeNovoFalhaDeNovo(t *testing.T) {
	for _, platform := range []bool{true, false} {
		t.Run(map[bool]string{true: "plataforma", false: "sistema"}[platform], func(t *testing.T) {
			e := newExecEnv(t, platform)
			e.refuseNoAccount(t)
			retry := func(wantMsg string) {
				t.Helper()
				rec := e.post(t, "/api/account-switches/s1/retry", nil)
				if platform {
					if rec.Code != http.StatusNoContent {
						t.Fatalf("retry: %d %s", rec.Code, rec.Body)
					}
				} else if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), wantMsg) {
					t.Fatalf("retry: %d %s", rec.Code, rec.Body)
				}
				got := e.waitFinal(t)
				if got.State != accounts.SwitchRefused || got.Error != wantMsg {
					t.Fatalf("troca: %+v", got)
				}
				if l := e.list(t); len(l) != 1 {
					t.Fatalf("trocas: %+v", l)
				}
			}
			retry(msgNoSwitchAccount)
			e.freeReserve(t)
			// nova leitura acima do limite (já com destino) não duplica a recusada
			e.send(t, e.brav, 93)
			if l := e.list(t); len(l) != 1 || l[0].State != accounts.SwitchRefused || l[0].Error != msgNoSwitchAccount {
				t.Fatalf("trocas: %+v", l)
			}
			if err := e.st.DetachSessionCard("s1"); err != nil {
				t.Fatal(err)
			}
			retry("a sessão não tem mais card")
			if tm, ok := e.mgr.Get(e.oldTerm); platform && (!ok || tm.Info().EndedAt != nil) {
				t.Fatal("fechou o terminal")
			}
		})
	}
}

func TestSwitchTentarDeNovoExecuta(t *testing.T) {
	t.Run("plataforma", func(t *testing.T) {
		e := newExecEnv(t, true)
		e.refuseNoAccount(t)
		e.freeReserve(t)
		if rec := e.post(t, "/api/account-switches/s1/retry", nil); rec.Code != http.StatusNoContent {
			t.Fatalf("retry: %d %s", rec.Code, rec.Body)
		}
		// sem turno aberto, a troca inicia já no pedido
		if sw, _ := e.s.deps.Switches.Get("s1"); sw.State == accounts.SwitchPending || sw.State == accounts.SwitchRefused {
			t.Fatalf("retry sem turno aberto não iniciou: %+v", sw)
		}
		got := e.waitFinal(t)
		if got.State != accounts.SwitchDone || got.Error != "" || got.NewTerminalID == "" || got.OldTerminalID != e.oldTerm {
			t.Fatalf("troca: %+v", got)
		}
		if _, ok := e.mgr.Get(e.oldTerm); ok {
			t.Fatal("o terminal antigo não foi fechado")
		}
		if seen := e.envSeen(t); seen != e.nobre+"|"+e.cardKey {
			t.Fatalf("o claude reaberto viu %q", seen)
		}
	})
	t.Run("sistema", func(t *testing.T) {
		e := newExecEnv(t, false)
		e.refuseNoAccount(t)
		e.freeReserve(t)
		rec := e.post(t, "/api/account-switches/s1/retry", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("retry: %d %s", rec.Code, rec.Body)
		}
		var out struct {
			TerminalID string `json:"terminal_id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		got, _ := e.s.deps.Switches.Get("s1")
		if out.TerminalID == "" || got.State != accounts.SwitchDone || got.NewTerminalID != out.TerminalID {
			t.Fatalf("resposta %s troca %+v", rec.Body, got)
		}
		if seen := e.envSeen(t); seen != e.nobre+"|"+e.cardKey {
			t.Fatalf("o claude reaberto viu %q", seen)
		}
	})
}

func TestSwitchTentarDeNovoEstadoInvalido(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	if rec := e.post(t, "/api/account-switches/s1/retry", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("sem troca: %d %s", rec.Code, rec.Body)
	}
	e.send(t, e.brav, 91)
	if rec := e.post(t, "/api/account-switches/s1/retry", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), switchBusyMsg(accounts.SwitchPending)) {
		t.Fatalf("pendente: %d %s", rec.Code, rec.Body)
	}
	e.s.deps.Switches.Claim("s1")
	e.s.deps.Switches.Finish("s1", "t9", "")
	if rec := e.post(t, "/api/account-switches/s1/retry", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "a troca já terminou") {
		t.Fatalf("concluída: %d %s", rec.Code, rec.Body)
	}
}

// Anti-objetivo 1: Tentar de novo na plataforma com o turno aberto não fecha o
// terminal: a troca volta a pendente e espera o fim do turno (ou a varredura).
func TestSwitchTentarDeNovoTurnoAberto(t *testing.T) {
	e := newExecEnv(t, true)
	e.refuseNoAccount(t)
	e.freeReserve(t)
	if err := e.st.TurnStart("s1", e.now); err != nil {
		t.Fatal(err)
	}
	ran := make(chan accounts.Switch, 1)
	e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
	if rec := e.post(t, "/api/account-switches/s1/retry", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	if sw, _ := e.s.deps.Switches.Get("s1"); sw.State != accounts.SwitchPending || sw.Error != "" {
		t.Fatalf("troca: %+v", sw)
	}
	select {
	case sw := <-ran:
		t.Fatalf("a troca iniciou com o turno aberto: %+v", sw)
	case <-time.After(100 * time.Millisecond):
	}
	if tm, ok := e.mgr.Get(e.oldTerm); !ok || tm.Info().EndedAt != nil {
		t.Fatal("fechou o terminal com o turno aberto")
	}
}

// Sem conseguir ler o turno, Tentar de novo não arrisca: fica pendente.
func TestSwitchTentarDeNovoTurnoIlegivel(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	ran := make(chan accounts.Switch, 1)
	e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
	e.s.deps.Switches.Offer(accounts.Switch{SessionID: "fantasma", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
		Window: "five_hour", Pct: 92, Platform: true})
	e.s.deps.Switches.Claim("fantasma")
	e.s.deps.Switches.Refuse("fantasma", msgNoSwitchAccount)
	if rec := e.post(t, "/api/account-switches/fantasma/retry", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	if sw, _ := e.s.deps.Switches.Get("fantasma"); sw.State != accounts.SwitchPending {
		t.Fatalf("troca: %+v", sw)
	}
	select {
	case sw := <-ran:
		t.Fatalf("a troca iniciou sem ler o turno: %+v", sw)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSwitchDispensar(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	if rec := e.post(t, "/api/account-switches/s1/dismiss", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("sem troca: %d %s", rec.Code, rec.Body)
	}
	e.send(t, e.brav, 91)
	if rec := e.post(t, "/api/account-switches/s1/dismiss", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), switchBusyMsg(accounts.SwitchPending)) {
		t.Fatalf("pendente: %d %s", rec.Code, rec.Body)
	}
	e.s.deps.Switches.Claim("s1")
	if rec := e.post(t, "/api/account-switches/s1/dismiss", nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "a troca já começou") {
		t.Fatalf("running: %d %s", rec.Code, rec.Body)
	}
	e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
	ch, cancel := e.s.hub.Subscribe()
	defer cancel()
	if rec := e.post(t, "/api/account-switches/s1/dismiss", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("recusada: %d %s", rec.Code, rec.Body)
	}
	// dispensada fica escondida no livro (cancelada): sem alerta e sem nova
	// oferta abaixo de 100%
	if got := e.list(t); len(got) != 1 || got[0].State != accounts.SwitchCancelled {
		t.Fatalf("trocas: %+v", got)
	}
	if !drain(ch)["switches"] {
		t.Fatal("não publicou switches")
	}
	if a := e.s.switchAlerts(); len(a) != 0 {
		t.Fatalf("alertas: %+v", a)
	}
	e.send(t, e.brav, 95)
	if got := e.list(t); len(got) != 1 || got[0].State != accounts.SwitchCancelled {
		t.Fatalf("nova leitura abaixo de 100%% ofereceu de novo: %+v", got)
	}
	if a := e.s.switchAlerts(); len(a) != 0 {
		t.Fatalf("alertas: %+v", a)
	}
	// cancelada sai do livro ao dispensar
	if rec := e.post(t, "/api/account-switches/s1/dismiss", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("cancelada: %d %s", rec.Code, rec.Body)
	}
	if got := e.list(t); len(got) != 0 {
		t.Fatalf("trocas: %+v", got)
	}
}

// A recusada some sozinha quando a conta de origem volta abaixo do limite.
func TestSweepSwitchesLimpaRecusada(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	e.reading(t, e.brav, 92, e.now.Add(time.Hour))
	e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
		Window: "five_hour", Pct: 92, Platform: true})
	e.s.deps.Switches.Claim("s1")
	e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
	e.s.sweepSwitches(e.now.Add(time.Minute))
	if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchRefused {
		t.Fatalf("origem ainda no limite: %+v %v", sw, ok)
	}
	e.reading(t, e.brav, 50, e.now.Add(2*time.Hour))
	ch, cancel := e.s.hub.Subscribe()
	defer cancel()
	e.s.sweepSwitches(e.now.Add(time.Minute))
	if sw, ok := e.s.deps.Switches.Get("s1"); ok {
		t.Fatalf("recusada com a origem abaixo do limite ficou: %+v", sw)
	}
	if !drain(ch)["switches"] {
		t.Fatal("não publicou switches")
	}
}

// A cancelada (pelo usuário ou recusada dispensada) vale só pela janela: com a
// origem de volta abaixo do limite, a varredura a tira do livro e uma nova
// leitura acima do limite volta a oferecer.
func TestSweepSwitchesLimpaCancelada(t *testing.T) {
	for name, cancel := range map[string]func(e *switchEnv){
		"cancelada pelo usuário": func(e *switchEnv) { e.s.deps.Switches.Cancel("s1") },
		"recusada dispensada": func(e *switchEnv) {
			e.s.deps.Switches.Claim("s1")
			e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
			e.s.deps.Switches.Dismiss("s1")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			e.send(t, e.brav, 92)
			cancel(e)
			if sw, _ := e.s.deps.Switches.Get("s1"); sw.State != accounts.SwitchCancelled {
				t.Fatalf("não cancelou: %+v", sw)
			}
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchCancelled {
				t.Fatalf("origem ainda no limite: %+v %v", sw, ok)
			}
			e.reading(t, e.brav, 50, e.now.Add(2*time.Hour))
			ch, cancelSub := e.s.hub.Subscribe()
			defer cancelSub()
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("cancelada com a origem abaixo do limite ficou: %+v", sw)
			}
			if !drain(ch)["switches"] {
				t.Fatal("não publicou switches")
			}
			e.send(t, e.brav, 93)
			if l := e.list(t); len(l) != 1 || l[0].State != accounts.SwitchPending {
				t.Fatalf("nova leitura acima do limite não ofereceu: %+v", l)
			}
		})
	}
}

// Com a troca desligada (limite 0) nada do que ainda não rodou executa: a
// varredura tira do livro a pendente, a segurada, a recusada e a cancelada e
// publica; a running não é tocada.
func TestSweepSwitchesTrocaDesligada(t *testing.T) {
	off := func(t *testing.T, e *switchEnv) {
		set, _ := e.st.GetSettings()
		set.AccountSwitchPct = 0
		if err := e.st.PutSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []accounts.SwitchState{accounts.SwitchPending, accounts.SwitchHeld, accounts.SwitchRefused, accounts.SwitchCancelled} {
		t.Run(string(state)+" sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			switch state {
			case accounts.SwitchPending, accounts.SwitchHeld:
				e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
					Window: domain.PlanFiveHour, Pct: 92, Platform: true})
				if state == accounts.SwitchHeld {
					e.s.deps.Switches.TurnEnd("s1", false, true)
				}
			default:
				refusedOrCancelled(e, state, domain.PlanFiveHour)
			}
			if sw, _ := e.s.deps.Switches.Get("s1"); sw.State != state {
				t.Fatalf("preparo: %+v", sw)
			}
			e.reading(t, e.brav, 95, e.now.Add(time.Hour))
			off(t, e)
			ch, cancel := e.s.hub.Subscribe()
			defer cancel()
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com a troca desligada a %s ficou: %+v", state, sw)
			}
			if !drain(ch)["switches"] {
				t.Fatal("não publicou switches")
			}
		})
	}
	t.Run("running fica", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
			Window: domain.PlanFiveHour, Pct: 92, Platform: true})
		e.s.deps.Switches.Claim("s1")
		off(t, e)
		e.s.sweepSwitches(e.now.Add(time.Minute))
		if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchRunning {
			t.Fatalf("a running foi tocada: %+v %v", sw, ok)
		}
	})
}

// A grade nunca fica sem a vaga da sessão: durante a troca o terminal antigo
// segue na lista (encerrado) até o novo existir; ao fim, só o novo.
func TestSwitchMantemTerminalAntigoAteONovoExistir(t *testing.T) {
	e := newExecEnv(t, true)
	old, ok := e.mgr.Get(e.oldTerm)
	if !ok {
		t.Fatal("sem terminal antigo")
	}
	e.offer(t)
	stop, done := make(chan struct{}), make(chan string, 1)
	go func() {
		var gap string
		for {
			select {
			case <-stop:
				done <- gap
				return
			default:
			}
			hasOld, hasNew := false, false
			for _, i := range e.mgr.List() {
				hasOld = hasOld || i.ID == e.oldTerm
				hasNew = hasNew || (i.ID != e.oldTerm && i.CardKey == e.cardKey)
			}
			if !hasOld && !hasNew && gap == "" {
				gap = "a lista ficou sem o terminal antigo e sem o novo"
			}
		}
	}()
	got := e.run(t)
	close(stop)
	if gap := <-done; gap != "" {
		t.Fatal(gap)
	}
	if got.State != accounts.SwitchDone || got.NewTerminalID == "" {
		t.Fatalf("troca: %+v", got)
	}
	nt, ok := e.mgr.Get(got.NewTerminalID)
	if !ok {
		t.Fatal("sem terminal novo")
	}
	if a := nt.Info().Account; a != "nobretech" {
		t.Fatalf("conta do terminal novo = %q, quer a reserva nobretech", a)
	}
	oi := old.Info()
	if oi.EndedAt == nil || oi.EndReason != pty.EndKilled || oi.EndedAt.After(nt.Info().StartedAt) {
		t.Fatalf("o antigo deveria ter encerrado (killed) antes de o novo abrir: antigo %+v novo %+v", oi, nt.Info())
	}
	if l := e.mgr.List(); len(l) != 1 || l[0].ID != got.NewTerminalID {
		t.Fatalf("ao fim só o novo deveria estar na lista: %+v", l)
	}
}

// Com o gerenciador no limite, a vaga do terminal antigo vale para o novo: a
// troca espera o antigo encerrar de fato (aqui ele ignora o SIGTERM e só cai
// no SIGKILL) antes de abrir o novo.
func TestSwitchComLimiteDeTerminaisCheio(t *testing.T) {
	e := newExecEnv(t, false)
	mgr := pty.NewManager(pty.Options{MaxLive: 1})
	t.Cleanup(mgr.Close)
	term, err := mgr.Start(pty.StartSpec{Argv: []string{"sh", "-c", "trap '' TERM; sleep 30"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.Exec(`UPDATE sessions SET pid=? WHERE id='s1'`, term.Info().PID); err != nil {
		t.Fatal(err)
	}
	e.mgr, e.oldTerm, e.s.deps.Terminals = mgr, term.Info().ID, mgr
	if sw := e.offer(t); !sw.Platform {
		t.Fatalf("troca deveria ser da plataforma: %+v", sw)
	}
	e.s.deps.Switches.SetExecutor(e.s.executeSwitch)
	if !e.s.deps.Switches.Start("s1") {
		t.Fatal("Start recusou")
	}
	var got accounts.Switch
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got, _ = e.s.deps.Switches.Get("s1"); got.State == accounts.SwitchDone || got.State == accounts.SwitchFailed {
			break
		}
	}
	if got.State != accounts.SwitchDone || got.NewTerminalID == "" || got.OldTerminalID != e.oldTerm {
		t.Fatalf("troca: %+v", got)
	}
	if l := mgr.List(); len(l) != 1 || l[0].ID != got.NewTerminalID {
		t.Fatalf("lista: %+v", l)
	}
}

// refusedOrCancelled põe s1 no livro recusada ou cancelada, na janela dada,
// sem gravar leitura nenhuma.
func refusedOrCancelled(e *switchEnv, state accounts.SwitchState, window string) {
	e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
		Window: window, Pct: 92, Platform: true})
	if state == accounts.SwitchCancelled {
		e.s.deps.Switches.Cancel("s1")
		return
	}
	e.s.deps.Switches.Claim("s1")
	e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
}

// Sem leitura da origem não é "abaixo do limite": a recusada e a cancelada só
// saem com leitura abaixo do limite ou com o reset da janela da troca vencido.
func TestSweepSwitchesSemLeituraNaoEAbaixoDoLimite(t *testing.T) {
	for _, state := range []accounts.SwitchState{accounts.SwitchRefused, accounts.SwitchCancelled} {
		t.Run(string(state)+" sem leitura fica", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			refusedOrCancelled(e, state, domain.PlanFiveHour)
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != state {
				t.Fatalf("sem leitura da origem a troca saiu: %+v %v", sw, ok)
			}
		})
		t.Run(string(state)+" com leitura abaixo sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			refusedOrCancelled(e, state, domain.PlanFiveHour)
			e.reading(t, e.brav, 40, e.now.Add(time.Hour))
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com a origem abaixo do limite a troca ficou: %+v", sw)
			}
		})
		t.Run(string(state)+" sem leitura mas reset vencido sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			refusedOrCancelled(e, state, domain.PlanFiveHour)
			// A única leitura é a da janela da troca, já vencida: sem leitura vigente.
			e.reading(t, e.brav, 95, e.now.Add(time.Hour))
			e.s.sweepSwitches(e.now.Add(2 * time.Hour))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com o reset da janela da troca vencido a troca ficou: %+v", sw)
			}
		})
		t.Run(string(state)+" reset vencido com a semanal acima sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			refusedOrCancelled(e, state, domain.PlanFiveHour)
			e.reading(t, e.brav, 95, e.now.Add(time.Hour))
			// A semanal segue vigente e acima do limite: só o reset da janela da troca conta.
			week := e.now.Add(48 * time.Hour)
			if _, err := e.st.RecordPlanLimits(domain.PlanReading{Agent: "claude", Account: e.brav, At: e.now,
				SevenDay: &domain.PlanWindow{UsedPct: 95, ResetsAt: &week}}); err != nil {
				t.Fatal(err)
			}
			e.s.sweepSwitches(e.now.Add(2 * time.Hour))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com o reset da janela da troca vencido a troca ficou: %+v", sw)
			}
		})
	}
}

// Com a troca desligada (limite 0), uma conta de empresa com mais de uma conta
// que chega a 100% gera um aviso por conta, até cair abaixo ou o reset passar.
func TestSwitchOffAlerts(t *testing.T) {
	setPct := func(t *testing.T, e *switchEnv, pct int) {
		set, _ := e.st.GetSettings()
		set.AccountSwitchPct = pct
		if err := e.st.PutSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	const want5h = `Conta do Claude "bravonix" esgotada (limite de 5h). A troca automática está desligada — ligue em Configuração › Contas.`
	t.Run("conta em 100% de empresa com 2 contas", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		setPct(t, e, 0)
		resets := e.now.Add(time.Hour)
		e.reading(t, e.brav, 100, resets)
		e.reading(t, e.nobre, 60, resets)
		// Na mesma conta, outra empresa: o aviso é por conta, não por empresa.
		if _, err := e.st.CreateCompany(domain.Company{Name: "Outra", AllowedProviders: []string{"claude"},
			ClaudeAccounts: []string{"nobretech", "bravonix"}}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/overview", nil))
		var o struct {
			Alerts []Alert `json:"alerts"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		var got []Alert
		for _, a := range o.Alerts {
			if a.Kind == "account_switch_off" {
				got = append(got, a)
			}
		}
		if len(got) != 1 || got[0].Text != want5h || got[0].Account != "bravonix" || got[0].Agent != "claude" ||
			got[0].CardKey != "" || got[0].ResetsAt == nil || !got[0].ResetsAt.Equal(resets) {
			t.Fatalf("alertas account_switch_off: %+v", got)
		}
	})
	t.Run("janela semanal", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		setPct(t, e, 0)
		week := e.now.Add(48 * time.Hour)
		if _, err := e.st.RecordPlanLimits(domain.PlanReading{Agent: "claude", Account: e.brav, At: e.now,
			SevenDay: &domain.PlanWindow{UsedPct: 100, ResetsAt: &week}}); err != nil {
			t.Fatal(err)
		}
		want := `Conta do Claude "bravonix" esgotada (limite semanal). A troca automática está desligada — ligue em Configuração › Contas.`
		if got := e.s.switchOffAlerts(e.now); len(got) != 1 || got[0].Text != want {
			t.Fatalf("alertas: %+v", got)
		}
	})
	t.Run("sem aviso", func(t *testing.T) {
		for name, setup := range map[string]func(t *testing.T, e *switchEnv){
			"troca ligada": func(t *testing.T, e *switchEnv) {
				setPct(t, e, 90)
				e.reading(t, e.brav, 100, e.now.Add(time.Hour))
			},
			"abaixo de 100 por cento": func(t *testing.T, e *switchEnv) {
				setPct(t, e, 0)
				e.reading(t, e.brav, 99, e.now.Add(time.Hour))
			},
			"reset vencido": func(t *testing.T, e *switchEnv) {
				setPct(t, e, 0)
				e.reading(t, e.brav, 100, e.now.Add(-time.Minute))
			},
			"empresa com uma conta": func(t *testing.T, e *switchEnv) {
				setPct(t, e, 0)
				e.reading(t, e.brav, 100, e.now.Add(time.Hour))
				c := e.company
				c.ClaudeAccounts = []string{"bravonix"}
				if _, err := e.st.UpdateCompany(c); err != nil {
					t.Fatal(err)
				}
			},
		} {
			t.Run(name, func(t *testing.T) {
				e := newSwitchEnv(t, false, true)
				setup(t, e)
				if got := e.s.switchOffAlerts(e.now); len(got) != 0 {
					t.Fatalf("alertas: %+v", got)
				}
			})
		}
	})
}

// A troca desligada depois da oferta (o fim de turno ou a varredura a
// iniciam antes da limpeza): a execução confere a configuração antes de
// qualquer efeito e a descarta, sem fechar o terminal nem mexer no card.
func TestSwitchDesligadaNaoExecuta(t *testing.T) {
	e := newExecEnv(t, true)
	logs := &syncBuf{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	e.offer(t)
	set, _ := e.st.GetSettings()
	set.AccountSwitchPct = 0
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	if sw := e.run(t); sw.State != "" {
		t.Fatalf("a troca deveria sair do livro: %+v", sw)
	}
	if got := logs.String(); !strings.Contains(got, "troca de conta da sessão s1 descartada") || !strings.Contains(got, "A troca automática está desligada") {
		t.Fatalf("sem log da troca desligada: %q", got)
	}
	old, ok := e.mgr.Get(e.oldTerm)
	if !ok || old.Info().EndedAt != nil {
		t.Fatalf("fechou o terminal antigo: %v %+v", ok, old)
	}
	if s, _ := e.st.GetSession("s1"); s.CardID == nil {
		t.Fatal("desligou o card")
	}
	if n := e.notes(t); len(n) != 0 {
		t.Fatalf("gravou nota: %q", n)
	}
}

// A recusada e a cancelada valem só pela janela da oferta: saem quando ela
// acaba (now >= WindowResetsAt) ou quando chega leitura de uma janela nova,
// mesmo que essa leitura já venha acima do limite. Na mesma janela, acima do
// limite, ficam.
func TestSweepSwitchesCanceladaNaoAtravessaJanela(t *testing.T) {
	week := func(t *testing.T, e *switchEnv, pct float64, resets time.Time) {
		t.Helper()
		if _, err := e.st.RecordPlanLimits(domain.PlanReading{Agent: "claude", Account: e.brav, At: e.now,
			SevenDay: &domain.PlanWindow{UsedPct: pct, ResetsAt: &resets}}); err != nil {
			t.Fatal(err)
		}
	}
	// offered põe s1 no livro no estado pedido, com a janela de 5h da oferta
	// reiniciando em uma hora.
	offered := func(e *switchEnv, state accounts.SwitchState) time.Time {
		resets := e.now.Add(time.Hour)
		e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
			Window: domain.PlanFiveHour, WindowResetsAt: &resets, Pct: 92, Platform: true})
		if state == accounts.SwitchCancelled {
			e.s.deps.Switches.Cancel("s1")
		} else {
			e.s.deps.Switches.Claim("s1")
			e.s.deps.Switches.Refuse("s1", msgNoSwitchAccount)
		}
		return resets
	}
	for _, state := range []accounts.SwitchState{accounts.SwitchRefused, accounts.SwitchCancelled} {
		t.Run(string(state)+" janela nova com a primeira leitura a 95% sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			resets := offered(e, state)
			e.reading(t, e.brav, 95, resets.Add(5*time.Hour))
			e.s.sweepSwitches(resets.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("a %s atravessou a janela: %+v", state, sw)
			}
		})
		t.Run(string(state)+" leitura com resets_at posterior sai antes do reset guardado", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			resets := offered(e, state)
			e.reading(t, e.brav, 95, resets.Add(5*time.Hour))
			ch, cancel := e.s.hub.Subscribe()
			defer cancel()
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com leitura de janela nova a %s ficou: %+v", state, sw)
			}
			if !drain(ch)["switches"] {
				t.Fatal("não publicou switches")
			}
		})
		t.Run(string(state)+" mesma janela a 95% fica", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			resets := offered(e, state)
			e.reading(t, e.brav, 95, resets)
			// A semanal reinicia depois, mas é outra janela: não conta.
			week(t, e, 95, e.now.Add(48*time.Hour))
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != state {
				t.Fatalf("na mesma janela a %s saiu: %+v %v", state, sw, ok)
			}
		})
		t.Run(string(state)+" reset guardado vencido sem leitura sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			resets := offered(e, state)
			e.s.sweepSwitches(resets)
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com a janela da oferta vencida a %s ficou: %+v", state, sw)
			}
		})
	}
}

// Troca que ainda não rodou cuja conta de origem saiu do cadastro ou da lista
// de contas da empresa da sessão nunca teria leitura: a varredura a tira do
// livro, com log, e publica. Origem no cadastro e na lista fica; a running não
// é tocada.
func TestSweepSwitchesOrigemForaDoCadastro(t *testing.T) {
	unregister := func(t *testing.T, e *switchEnv) {
		t.Helper()
		reg, err := e.s.loadRegistry()
		if err != nil {
			t.Fatal(err)
		}
		var kept []accounts.Account
		for _, a := range reg.Accounts {
			if a.Name != "bravonix" {
				kept = append(kept, a)
			}
		}
		reg.Accounts = kept
		if err := e.st.PutKV(accounts.RegistryKey, reg); err != nil {
			t.Fatal(err)
		}
	}
	unlist := func(t *testing.T, e *switchEnv) {
		t.Helper()
		c := e.company
		c.ClaudeAccounts = []string{"nobretech", "pessoal"}
		if _, err := e.st.UpdateCompany(c); err != nil {
			t.Fatal(err)
		}
	}
	pending := func(e *switchEnv) {
		e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "bravonix", To: "nobretech",
			Window: domain.PlanFiveHour, Pct: 92, Platform: true})
	}
	const (
		whyReg  = `troca de conta da sessão s1 descartada: a conta "bravonix" saiu do cadastro`
		whyList = `troca de conta da sessão s1 descartada: a conta "bravonix" saiu da lista de contas da empresa`
	)
	cases := []struct {
		name   string
		state  accounts.SwitchState
		remove func(t *testing.T, e *switchEnv)
		log    string
	}{
		{"cancelada fora do cadastro", accounts.SwitchCancelled, unregister, whyReg},
		{"recusada fora do cadastro", accounts.SwitchRefused, unregister, whyReg},
		{"pendente fora do cadastro", accounts.SwitchPending, unregister, whyReg},
		{"segurada fora do cadastro", accounts.SwitchHeld, unregister, whyReg},
		{"cancelada fora da lista da empresa", accounts.SwitchCancelled, unlist, whyList},
	}
	for _, tc := range cases {
		t.Run(tc.name+" sai", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			if tc.state == accounts.SwitchPending || tc.state == accounts.SwitchHeld {
				pending(e)
				if tc.state == accounts.SwitchHeld {
					e.s.deps.Switches.TurnEnd("s1", false, true)
				}
				if sw, _ := e.s.deps.Switches.Get("s1"); sw.State != tc.state {
					t.Fatalf("preparo: %+v", sw)
				}
			} else {
				refusedOrCancelled(e, tc.state, domain.PlanFiveHour)
			}
			tc.remove(t, e)
			var buf bytes.Buffer
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			ch, cancel := e.s.hub.Subscribe()
			defer cancel()
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); ok {
				t.Fatalf("com a origem fora a troca ficou: %+v", sw)
			}
			if !drain(ch)["switches"] {
				t.Fatal("não publicou switches")
			}
			if !strings.Contains(buf.String(), tc.log) {
				t.Fatalf("log: %q", buf.String())
			}
		})
	}
	for _, state := range []accounts.SwitchState{accounts.SwitchCancelled, accounts.SwitchRefused} {
		t.Run(string(state)+" com a origem no cadastro e na lista fica", func(t *testing.T) {
			e := newSwitchEnv(t, false, true)
			refusedOrCancelled(e, state, domain.PlanFiveHour)
			e.reading(t, e.brav, 95, e.now.Add(time.Hour))
			e.s.sweepSwitches(e.now.Add(time.Minute))
			if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != state {
				t.Fatalf("a troca saiu: %+v %v", sw, ok)
			}
		})
	}
	t.Run("pendente da conta padrão fica", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		c := e.company
		c.ClaudeAccounts = []string{"pessoal", "nobretech"}
		if _, err := e.st.UpdateCompany(c); err != nil {
			t.Fatal(err)
		}
		e.s.deps.Switches.Offer(accounts.Switch{SessionID: "s1", CardKey: "NAC-1", From: "pessoal", To: "nobretech",
			Window: domain.PlanFiveHour, Pct: 92})
		e.s.sweepSwitches(e.now.Add(time.Minute))
		if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchPending {
			t.Fatalf("a troca da conta padrão saiu: %+v %v", sw, ok)
		}
	})
	// Sem conseguir ler as empresas, a regra da origem fica fora da varredura:
	// listas vazias tirariam do livro todas as trocas em espera.
	t.Run("erro ao ler as empresas fica", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		refusedOrCancelled(e, accounts.SwitchCancelled, domain.PlanFiveHour)
		e.reading(t, e.brav, 95, e.now.Add(time.Hour))
		if _, err := e.st.DB.Exec(`ALTER TABLE companies RENAME TO companies_fora`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.ListCompanies(); err == nil {
			t.Fatal("ListCompanies deveria falhar")
		}
		e.s.sweepSwitches(e.now.Add(time.Minute))
		if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchCancelled {
			t.Fatalf("com erro ao ler as empresas a troca saiu: %+v %v", sw, ok)
		}
	})
	t.Run("running fica", func(t *testing.T) {
		e := newSwitchEnv(t, false, true)
		pending(e)
		e.s.deps.Switches.Claim("s1")
		unregister(t, e)
		e.s.sweepSwitches(e.now.Add(time.Minute))
		if sw, ok := e.s.deps.Switches.Get("s1"); !ok || sw.State != accounts.SwitchRunning {
			t.Fatalf("a running foi tocada: %+v %v", sw, ok)
		}
	})
}

// projectAccountRefsWith monta as referências a partir das empresas dadas, sem
// ler as empresas de novo: quem já leu (a varredura) passa a mesma leitura
// adiante e não corre o risco de uma segunda leitura falhar e vir vazia.
func TestProjectAccountRefsWithUsaAsEmpresasDadas(t *testing.T) {
	e := newSwitchEnv(t, false, true)
	cs, err := e.st.ListCompanies()
	if err != nil {
		t.Fatal(err)
	}
	ps, err := e.st.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.Exec(`ALTER TABLE companies RENAME TO companies_fora`); err != nil {
		t.Fatal(err)
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, r := range e.s.projectAccountRefsWith(ps, cs) {
		byID[r.ID] = r
	}
	if got := accounts.CompanyAccountsOf(e.proj.ID, byID); len(got) != 2 || got[0] != "bravonix" || got[1] != "nobretech" {
		t.Fatalf("lista da empresa = %v", got)
	}
	if a := byID[e.proj.ID].CompanyAccount; a != "bravonix" {
		t.Fatalf("conta ativa = %q", a)
	}
}
