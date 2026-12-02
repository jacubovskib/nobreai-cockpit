package api

import (
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func TestBacklog_GetEMove(t *testing.T) {
	e := novoEnv(t)
	a, b, c := e.novoItem("A"), e.novoItem("B"), e.novoItem("C")
	if rr := e.mem("POST", "/api/sprints", map[string]any{}); rr.Code != 201 {
		t.Fatalf("planejar: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": c.Key, "after_key": a.Key, "before_key": b.Key}); rr.Code != 204 {
		t.Fatalf("mover: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": a.Key, "sprint_id": 1}); rr.Code != 204 {
		t.Fatalf("para o sprint: %d %s", rr.Code, rr.Body)
	}
	v := jsonOf[store.BacklogView](t, e.mem("GET", "/api/backlog", nil))
	if v.Planned == nil || len(v.Planned.Items) != 1 || v.Planned.Items[0].Key != a.Key ||
		len(v.Backlog) != 2 || v.Backlog[0].Key != c.Key || v.Backlog[1].Key != b.Key || v.Summary.Count != 2 {
		t.Fatalf("view = %+v", v)
	}
	if rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": b.Key, "sprint_id": 9}); rr.Code != 404 {
		t.Fatalf("sprint inexistente: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": b.Key, "extra": 1}); rr.Code != 400 {
		t.Fatalf("campo extra: %d %s", rr.Code, rr.Body)
	}
	e.mem("POST", "/api/sprints/1/start", nil)
	rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": a.Key})
	if rr.Code != 409 {
		t.Fatalf("sprint ativo: %d %s", rr.Code, rr.Body)
	}
}

func TestBacklog_VelocidadeNulaSemSprintEncerrado(t *testing.T) {
	e := novoEnv(t)
	e.novoItem("A")
	rr := e.mem("GET", "/api/backlog", nil)
	if rr.Code != 200 {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	m := jsonOf[map[string]any](t, rr)
	if v, ok := m["velocity"]; !ok || v != nil {
		t.Fatalf("velocity = %v (presente %v)", v, ok)
	}
	if o, _ := m["origins"].([]any); len(o) == 0 || o[0] != "Web do time" {
		t.Fatalf("origins = %v", m["origins"])
	}
}
