package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func TestRenderDraftBody(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	rec := a.do(t, "POST", "/api/prompts/render", map[string]any{"card": c.Key, "body": "Card {{card.id}}: {{card.titulo}}"}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("render = %d %s", rec.Code, rec.Body)
	}
	if got := decode[map[string]string](t, rec)["text"]; got != "Card "+c.Key+": OAuth2" {
		t.Fatalf("text = %q", got)
	}
	rec = a.do(t, "POST", "/api/prompts/render", map[string]any{"card": c.Key, "body": "oi {{nao.existe}}"}, 0)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("desconhecida = %d %s", rec.Code, rec.Body)
	}
	if u := decode[struct {
		Unknown []string `json:"unknown"`
	}](t, rec).Unknown; len(u) != 1 || u[0] != "nao.existe" {
		t.Fatalf("unknown = %v", u)
	}
	if rec := a.do(t, "POST", "/api/prompts/render", map[string]any{"card": "NAC-999", "body": "x"}, 0); rec.Code != http.StatusNotFound {
		t.Fatalf("card inexistente = %d", rec.Code)
	}
}

func TestListEventsByKind(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	a.liveSession(t, "claude:s", 4242, c.Key)
	for _, e := range []domain.Event{
		{SessionID: "claude:s", Kind: domain.EvPrompt, Data: json.RawMessage(`{"text":"faz isso"}`), At: testNow},
		{SessionID: "claude:s", Kind: domain.EvNote, Data: json.RawMessage(`{"text":"nota"}`), At: testNow},
	} {
		if err := a.st.AddEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	rec := a.do(t, "GET", "/api/events?kind=prompt&limit=10", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("events = %d %s", rec.Code, rec.Body)
	}
	evs := decode[[]store.EventWithContext](t, rec)
	if len(evs) != 1 || evs[0].Kind != "prompt" || evs[0].Agent != "claude" || evs[0].CardKey != c.Key || string(evs[0].Data) != `{"text":"faz isso"}` {
		t.Fatalf("events = %+v", evs)
	}
	if rec := a.do(t, "GET", "/api/events", nil, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("sem kind = %d", rec.Code)
	}
}

func TestPromptHistoryPagination(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	a.liveSession(t, "claude:s1", 4242, c.Key)
	if err := a.st.StartSession(domain.Session{ID: "codex:s2", Agent: "codex", PID: 4243, Cwd: "/w/api/sub", StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []domain.Event{
		{SessionID: "claude:s1", CardID: &c.ID, Kind: domain.EvPrompt, Data: json.RawMessage(`{"text":"primeiro prompt"}`), At: testNow},
		{SessionID: "claude:s1", CardID: &c.ID, Kind: domain.EvPrompt, Data: json.RawMessage(`{"text":"   "}`), At: testNow},
		{SessionID: "codex:s2", Kind: domain.EvPrompt, Data: json.RawMessage(`{"text":"segundo prompt sobre auth"}`), At: testNow},
		{SessionID: "claude:s1", CardID: &c.ID, Kind: domain.EvPrompt, Data: json.RawMessage(`{"text":"terceiro prompt"}`), At: testNow},
		{SessionID: "claude:s1", CardID: &c.ID, Kind: domain.EvNote, Data: json.RawMessage(`{"text":"nota ignorada"}`), At: testNow},
	} {
		if err := a.st.AddEvent(e); err != nil {
			t.Fatal(err)
		}
	}

	type page struct {
		Items  []store.EventWithContext `json:"items"`
		Total  int                      `json:"total"`
		Limit  int                      `json:"limit"`
		Offset int                      `json:"offset"`
	}

	rec := a.do(t, "GET", "/api/prompts/history?limit=2&offset=0", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("page 1 = %d %s", rec.Code, rec.Body)
	}
	p1 := decode[page](t, rec)
	if p1.Total != 3 || p1.Limit != 2 || p1.Offset != 0 || len(p1.Items) != 2 {
		t.Fatalf("p1 = %+v", p1)
	}
	if string(p1.Items[0].Data) != `{"text":"terceiro prompt"}` || p1.Items[0].Agent != "claude" || p1.Items[0].CardKey != c.Key {
		t.Fatalf("p1[0] = %+v", p1.Items[0])
	}
	if string(p1.Items[1].Data) != `{"text":"segundo prompt sobre auth"}` || p1.Items[1].Agent != "codex" {
		t.Fatalf("p1[1] = %+v", p1.Items[1])
	}

	rec = a.do(t, "GET", "/api/prompts/history?limit=2&offset=2", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("page 2 = %d %s", rec.Code, rec.Body)
	}
	p2 := decode[page](t, rec)
	if p2.Total != 3 || len(p2.Items) != 1 || string(p2.Items[0].Data) != `{"text":"primeiro prompt"}` {
		t.Fatalf("p2 = %+v", p2)
	}

	rec = a.do(t, "GET", "/api/prompts/history?q=AUTH", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("search = %d %s", rec.Code, rec.Body)
	}
	ps := decode[page](t, rec)
	if ps.Total != 1 || len(ps.Items) != 1 || ps.Items[0].Agent != "codex" {
		t.Fatalf("search = %+v", ps)
	}

	rec = a.do(t, "GET", "/api/prompts/history?agent=claude", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent = %d %s", rec.Code, rec.Body)
	}
	pa := decode[page](t, rec)
	if pa.Total != 2 || len(pa.Items) != 2 {
		t.Fatalf("agent = %+v", pa)
	}

	if rec := a.do(t, "GET", "/api/prompts/history?limit=0", nil, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("limit=0 = %d", rec.Code)
	}
	if rec := a.do(t, "GET", "/api/prompts/history?offset=-1", nil, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("offset=-1 = %d", rec.Code)
	}
}
