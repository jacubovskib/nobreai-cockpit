package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

type detailSessionsResp struct {
	Live     *struct{ ID string } `json:"live"`
	Sessions []struct {
		ID    string `json:"id"`
		Usage struct {
			Input   int64   `json:"input"`
			CostUSD float64 `json:"cost_usd"`
		} `json:"usage"`
	} `json:"sessions"`
	Totals struct {
		CostUSD float64 `json:"cost_usd"`
	} `json:"totals"`
}

// Re-attach A→B: o custo de A fica em A, e A continua listando a sessão com o
// uso que ela teve em A.
func TestCardDetailKeepsHistoryAfterReattach(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	ca, _ := a.st.CreateCard(domain.Card{Title: "A", ProjectID: p.ID})
	cb, _ := a.st.CreateCard(domain.Card{Title: "B", ProjectID: p.ID})
	if err := a.st.PutPrice(domain.Price{Model: "m", InputPerM: 1, OutputPerM: 1}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.StartSession(domain.Session{ID: "claude:x", Agent: "claude", PID: 1, StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AttachSession("claude:x", ca.Key, false); err != nil {
		t.Fatal(err)
	}
	if err := a.st.UpsertUsage([]domain.UsageRow{{SessionID: "claude:x", MessageID: "m1", Model: "m", Input: 2_000_000, At: testNow}}); err != nil {
		t.Fatal(err)
	}
	if rec := a.do(t, "POST", "/api/cards/"+cb.Key+"/attach", map[string]any{"session_id": "claude:x"}, 0); rec.Code != http.StatusOK {
		t.Fatalf("attach B = %d %s", rec.Code, rec.Body)
	}
	if err := a.st.UpsertUsage([]domain.UsageRow{{SessionID: "claude:x", MessageID: "m2", Model: "m", Input: 1_000_000, At: testNow}}); err != nil {
		t.Fatal(err)
	}
	da := decode[detailSessionsResp](t, a.do(t, "GET", "/api/cards/"+ca.Key, nil, 0))
	if da.Totals.CostUSD != 2 || len(da.Sessions) != 1 || da.Sessions[0].ID != "claude:x" || da.Sessions[0].Usage.Input != 2_000_000 || da.Live != nil {
		t.Fatalf("A = %+v", da)
	}
	db := decode[detailSessionsResp](t, a.do(t, "GET", "/api/cards/"+cb.Key, nil, 0))
	if db.Totals.CostUSD != 1 || len(db.Sessions) != 1 || db.Sessions[0].Usage.Input != 1_000_000 || db.Live == nil {
		t.Fatalf("B = %+v", db)
	}
	list := decode[[]struct {
		Key          string `json:"key"`
		SessionCount int    `json:"session_count"`
		Totals       struct {
			CostUSD float64 `json:"cost_usd"`
		} `json:"totals"`
	}](t, a.do(t, "GET", "/api/cards", nil, 0))
	for _, c := range list {
		want := map[string]float64{ca.Key: 2, cb.Key: 1}[c.Key]
		if c.Totals.CostUSD != want || c.SessionCount != 1 {
			t.Fatalf("board %s = %+v, want custo %v", c.Key, c, want)
		}
	}
}

// Processo morto (pid_dead_at) durante a carência: não é "ao vivo".
func TestCardWithDeadProcessIsNotLive(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	if err := a.st.StartSession(domain.Session{ID: "claude:x", Agent: "claude", PID: 1, StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AttachSession("claude:x", c.Key, false); err != nil {
		t.Fatal(err)
	}
	dead := testNow.Add(-5 * time.Minute)
	if err := a.st.MarkPIDDead("claude:x", dead); err != nil {
		t.Fatal(err)
	}
	list := decode[[]struct {
		Live      bool       `json:"live"`
		PIDDeadAt *time.Time `json:"pid_dead_at"`
	}](t, a.do(t, "GET", "/api/cards", nil, 0))
	if len(list) != 1 || list[0].Live || list[0].PIDDeadAt == nil || !list[0].PIDDeadAt.Equal(dead) {
		t.Fatalf("board = %+v", list)
	}
	d := decode[detailSessionsResp](t, a.do(t, "GET", "/api/cards/"+c.Key, nil, 0))
	if d.Live != nil {
		t.Fatalf("detail.live = %+v, want null", d.Live)
	}
}

// manualState lê o card no detalhe e no board; os dois têm de concordar em
// coluna e "manual".
func manualState(t *testing.T, a *testAPI, key string) (d CardDetail) {
	t.Helper()
	d = decode[CardDetail](t, a.do(t, "GET", "/api/cards/"+key, nil, 0))
	for _, c := range decode[[]CardSummary](t, a.do(t, "GET", "/api/cards", nil, 0)) {
		if c.Key == key {
			if c.Column != d.Column || c.Manual != d.Manual {
				t.Fatalf("board = %s/%v, detalhe = %s/%v", c.Column, c.Manual, d.Column, d.Manual)
			}
			return d
		}
	}
	t.Fatalf("%s fora do board", key)
	return d
}

// Em andamento manual: o PATCH aceita o card sem sessão e ele fica "manual"
// enquanto não houver sessão aberta (viva ou na carência).
func TestPatchInProgressManual(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	c.Column, c.PauseReason, c.HandoffIncomplete, c.BlockedBy = domain.Pausado, "motivo", true, "NAC-99"
	if err := a.st.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	move := func(col string) {
		t.Helper()
		if rec := a.do(t, "PATCH", "/api/cards/"+c.Key, map[string]any{"column": col}, 0); rec.Code != http.StatusOK {
			t.Fatalf("mover para %s = %d %s", col, rec.Code, rec.Body)
		}
	}
	move("em_andamento")
	d := manualState(t, a, c.Key)
	if d.Column != domain.EmAndamento || !d.Manual || d.Live != nil {
		t.Fatalf("manual = %s/%v live=%+v", d.Column, d.Manual, d.Live)
	}
	if d.PauseReason != "" || d.HandoffIncomplete || d.BlockedBy != "" {
		t.Fatalf("pausa = %q, handoff incompleto = %v, bloqueio = %q", d.PauseReason, d.HandoffIncomplete, d.BlockedBy)
	}

	a.liveSession(t, "claude:x", 1, c.Key)
	if d = manualState(t, a, c.Key); d.Manual || d.Live == nil {
		t.Fatalf("com sessão: manual = %v live=%+v", d.Manual, d.Live)
	}
	if err := a.st.EndSession("claude:x", "fim", testNow); err != nil {
		t.Fatal(err)
	}
	if d = manualState(t, a, c.Key); d.Column != domain.Pausado || d.Manual {
		t.Fatalf("sessão encerrada = %s/%v", d.Column, d.Manual)
	}

	a.liveSession(t, "claude:y", 2, c.Key)
	if err := a.st.MarkPIDDead("claude:y", testNow); err != nil {
		t.Fatal(err)
	}
	if d = manualState(t, a, c.Key); d.Column != domain.EmAndamento || d.Manual || d.Live != nil {
		t.Fatalf("na carência = %s/%v live=%+v", d.Column, d.Manual, d.Live)
	}
}

// Card manual parado há mais de 24 h recebe o sinal "parado".
func TestManualCardGetsStaleSignal(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	if rec := a.do(t, "PATCH", "/api/cards/"+c.Key, map[string]any{"column": "em_andamento"}, 0); rec.Code != http.StatusOK {
		t.Fatalf("mover = %d %s", rec.Code, rec.Body)
	}
	a.setCard(t, c.Key, domain.EmAndamento, testNow.Add(-25*time.Hour))
	if got := a.boardCard(t, c.Key); got.Signal != "parado" {
		t.Fatalf("signal = %q, want parado", got.Signal)
	}
}

// O projeto efetivo de cada sessão do detalhe segue o card atual dela.
func TestCardDetailEffectiveProject(t *testing.T) {
	a := newTestAPI(t)
	p1, _ := a.st.CreateProject("api", testpath.Abs("/w/api"))
	p2, _ := a.st.CreateProject("web", testpath.Abs("/w/web"))
	c, err := a.st.CreateCard(domain.Card{Title: "x", ProjectID: p2.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.StartSession(domain.Session{ID: "claude:x", Agent: "claude", PID: 1, Cwd: testpath.Abs("/w/api"), ProjectID: &p1.ID, StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AttachSession("claude:x", c.Key, false); err != nil {
		t.Fatal(err)
	}
	d := decode[struct {
		Sessions []SessionWithUsage `json:"sessions"`
	}](t, a.do(t, "GET", "/api/cards/"+c.Key, nil, 0))
	if len(d.Sessions) != 1 || d.Sessions[0].EffectiveProjectID == nil || *d.Sessions[0].EffectiveProjectID != p2.ID {
		t.Fatalf("sessions = %+v, quer projeto efetivo %d", d.Sessions, p2.ID)
	}
}
