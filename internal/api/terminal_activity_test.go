package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/activity"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// actEnv é o ambiente de terminais com o Tracker de estado ligado.
func actEnv(t *testing.T) (*termEnv, *activity.Tracker) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	tr := activity.New()
	srv := httptest.NewServer(New(st, Deps{Hub: hub, Terminals: mgr, Activity: tr,
		Agents: agents.New(&binAdapter{bin: catBin(t)})}))
	t.Cleanup(srv.Close)
	return &termEnv{srv: srv, mgr: mgr, hub: hub, st: st, dir: t.TempDir()}, tr
}

// listRaw devolve os terminais como o JSON da API, por id.
func (e *termEnv) listRaw(t *testing.T) map[string]map[string]any {
	t.Helper()
	resp, err := http.Get(e.srv.URL + "/api/terminals")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, m := range raw {
		out[m["id"].(string)] = m
	}
	return out
}

func (e *termEnv) card(t *testing.T) domain.Card {
	t.Helper()
	p, err := e.st.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.st.CreateCard(domain.Card{Title: "x", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListaTerminaisTrazActivity(t *testing.T) {
	e, tr := actEnv(t)
	_, info := e.create(t, map[string]any{})
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	tr.Mark(info.PID, domain.ActivityDone, at)
	got := e.listRaw(t)[info.ID]
	if got["activity"] != "concluido" || got["activity_at"] != "2026-12-09T12:00:00Z" {
		t.Fatalf("terminal = %v", got)
	}
}

func TestSemSinalNaoTemActivity(t *testing.T) {
	e, _ := actEnv(t)
	_, info := e.create(t, map[string]any{})
	got := e.listRaw(t)[info.ID]
	if _, ok := got["activity"]; ok {
		t.Fatalf("inventou estado: %v", got)
	}
}

func TestPerguntaAbertaViraAguardando(t *testing.T) {
	e, tr := actEnv(t)
	c := e.card(t)
	if _, err := e.st.AddQuestion(domain.Question{CardID: c.ID, Text: "qual?"}); err != nil {
		t.Fatal(err)
	}
	_, info := e.create(t, map[string]any{"card_key": c.Key})
	if got := e.listRaw(t)[info.ID]["activity"]; got != "aguardando" {
		t.Fatalf("sem hook: %v", got)
	}
	tr.Mark(info.PID, domain.ActivityWorking, time.Now())
	if got := e.listRaw(t)[info.ID]["activity"]; got != "implementando" {
		t.Fatalf("hook implementando: %v", got)
	}
	tr.Mark(info.PID, domain.ActivityDone, time.Now())
	if got := e.listRaw(t)[info.ID]["activity"]; got != "aguardando" {
		t.Fatalf("hook concluido: %v", got)
	}
	tr.Mark(info.PID, domain.ActivityWaiting, time.Now())
	if got := e.listRaw(t)[info.ID]["activity"]; got != "aguardando" {
		t.Fatalf("hook aguardando: %v", got)
	}
}

func TestPerguntaRespondidaOuDeProdutoNaoConta(t *testing.T) {
	e, tr := actEnv(t)
	c := e.card(t)
	q, err := e.st.AddQuestion(domain.Question{CardID: c.ID, Text: "qual?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddQuestion(domain.Question{CardID: c.ID, Text: "produto?", AddressedTo: "product"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AnswerQuestion(q.ID, "esta", time.Now()); err != nil {
		t.Fatal(err)
	}
	_, info := e.create(t, map[string]any{"card_key": c.Key})
	tr.Mark(info.PID, domain.ActivityDone, time.Now())
	if got := e.listRaw(t)[info.ID]["activity"]; got != "concluido" {
		t.Fatalf("activity = %v; pergunta respondida e a de produto não seguram", got)
	}
}

func TestTerminalEncerradoSemActivity(t *testing.T) {
	e, tr := actEnv(t)
	_, info := e.create(t, map[string]any{})
	tr.Mark(info.PID, domain.ActivityWorking, time.Now())
	tm := mustTerm(t, e, info.ID)
	if code := e.del(t, info.ID, ""); code != http.StatusNoContent {
		t.Fatalf("del = %d", code)
	}
	<-tm.Done()
	got := e.listRaw(t)[info.ID]
	if got == nil || got["ended_at"] == nil {
		t.Fatalf("terminal devia estar na lista, encerrado: %v", got)
	}
	if _, ok := got["activity"]; ok {
		t.Fatalf("encerrado com estado: %v", got)
	}
}

func TestPidReaproveitadoNaoHerda(t *testing.T) {
	e, tr := actEnv(t)
	_, info := e.create(t, map[string]any{})
	tr.Mark(info.PID, domain.ActivityWorking, time.Now())
	tm := mustTerm(t, e, info.ID)
	e.del(t, info.ID, "")
	<-tm.Done()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, _, ok := tr.Get(info.PID); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("o PID do terminal encerrado não foi esquecido; um processo novo com o mesmo PID herdaria o estado")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPidDuplicadoSemEstado(t *testing.T) {
	tr := activity.New()
	tr.Mark(77, domain.ActivityDone, time.Now())
	live := func(id string) pty.Info { return pty.Info{ID: id, PID: 77} }
	list := []pty.Info{live("a"), live("b"), {ID: "c", PID: 0}}
	applyActivity(list, tr, nil)
	for _, i := range list {
		if i.Activity != "" || i.ActivityAt != nil {
			t.Fatalf("terminal %s com estado ambíguo: %+v", i.ID, i)
		}
	}
}
