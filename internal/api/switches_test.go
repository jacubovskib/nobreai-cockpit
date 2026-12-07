package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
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
	if rec := e.post(t, "/api/account-switches/s1/cancel", nil); rec.Code != http.StatusConflict {
		t.Fatalf("running: %d", rec.Code)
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
