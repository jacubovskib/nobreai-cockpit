package api

import (
	"fmt"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

func TestOrchestrationPreview(t *testing.T) {
	a := newTestAPI(t)
	p, e := a.st.CreateProject("app", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	path := fmt.Sprintf("/api/projects/%d/personas", p.ID)
	if r := a.do(t, "GET", path, nil, 0); r.Code != 403 {
		t.Fatalf("%d", r.Code)
	}
	st := domain.DefaultSettings()
	st.Orchestration = true
	if e = a.st.PutSettings(st); e != nil {
		t.Fatal(e)
	}
	c, e := a.st.CreateCard(domain.Card{ProjectID: p.ID, Title: "Convites"})
	if e != nil {
		t.Fatal(e)
	}
	for _, role := range []string{"lead", "arch", "engineer", "qa"} {
		body := map[string]any{"request_id": role, "profile": domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "codex"}}}}}
		var v domain.Persona
		for range 2 {
			r := a.do(t, "POST", path, body, 0)
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			v = decode[domain.Persona](t, r)
		}
		if role == "lead" {
			body["request_id"] = "edit"
			body["revision"] = 1
			body["project_id"] = p.ID
			edit := fmt.Sprintf("/api/personas/%d/versions", v.ID)
			if r := a.do(t, "POST", edit, body, 0); r.Code != 200 {
				t.Fatal(r.Body)
			}
			body["request_id"] = "again"
			if r := a.do(t, "POST", edit, body, 0); r.Code != 409 {
				t.Fatal(r.Code)
			}
		}
		r := a.do(t, "PUT", path+"/"+role, map[string]any{"request_id": "set" + role, "id": v.ID, "revision": 1}, 0)
		if r.Code != 200 {
			t.Fatal(r.Body)
		}
	}
	path = "/api/cards/" + c.Key + "/plans"
	r := a.do(t, "POST", path, map[string]any{"request_id": "preview", "scope": "both"}, 0)
	if r.Code != 200 {
		t.Fatal(r.Body)
	}
	plan := decode[orchestrator.Plan](t, r)
	if len(plan.Steps) != 7 || plan.Steps[0].Provider != "codex" {
		t.Fatal(plan)
	}
	if r = a.do(t, "POST", path, map[string]any{"request_id": "bad", "scope": "x"}, 0); r.Code != 422 {
		t.Fatal(r.Code)
	}
}

func TestOrchestrationProjectBoundary(t *testing.T) {
	a := newTestAPI(t)
	p, e := a.st.CreateProject("app", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	path := fmt.Sprintf("/api/projects/%d/personas", p.ID)
	if r := a.do(t, "PUT", "/api/settings", map[string]any{"orchestration": true}, 0); r.Code != 200 {
		t.Fatal(r.Body)
	}
	if r := a.do(t, "POST", path, map[string]any{"project_id": p.ID + 1}, 0); r.Code != 403 {
		t.Fatal(r.Code)
	}
	c, e := a.st.CreateCard(domain.Card{Title: "Convites", ProjectID: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	if r := a.do(t, "POST", "/api/cards/"+c.Key+"/runs", map[string]any{}, 0); r.Code < 400 {
		t.Fatal("execução habilitada")
	}
	if r := a.do(t, "PUT", "/api/settings", map[string]any{"orchestration": false}, 0); r.Code != 200 {
		t.Fatal(r.Body)
	}
	if r := a.do(t, "GET", path, nil, 0); r.Code != 403 {
		t.Fatal(r.Code)
	}
}
