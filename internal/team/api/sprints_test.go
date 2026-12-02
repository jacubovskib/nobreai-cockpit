package api

import (
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func (e *env) novoItem(title string) store.Card {
	rr := e.mem("POST", "/api/cards", map[string]any{"title": title, "type": "historia"})
	if rr.Code != 201 {
		e.t.Fatalf("criar item: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[store.Card](e.t, rr)
}

func TestSprints_CicloPelaAPI(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("POST", "/api/sprints", map[string]any{"goal": "entregar"})
	if rr.Code != 201 {
		t.Fatalf("planejar: %d %s", rr.Code, rr.Body)
	}
	sp := jsonOf[store.Sprint](t, rr)
	if sp.Number != 1 || sp.Name != "Sprint 1" || sp.State != "planejado" || sp.StartDate != "" {
		t.Fatalf("sprint = %+v", sp)
	}
	a, b := e.novoItem("A"), e.novoItem("B")
	base := "/api/sprints/1/items/"
	for _, c := range []store.Card{a, b} {
		if rr := e.mem("PUT", base+c.Key, nil); rr.Code != 204 {
			t.Fatalf("pôr %s: %d %s", c.Key, rr.Code, rr.Body)
		}
	}
	if rr := e.mem("DELETE", base+b.Key, nil); rr.Code != 204 {
		t.Fatalf("tirar: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("PUT", base+b.Key, nil); rr.Code != 204 {
		t.Fatalf("pôr de novo: %d %s", rr.Code, rr.Body)
	}
	rr = e.mem("PATCH", "/api/sprints/1", map[string]any{"name": "Foco", "ai_budget_usd": 12.5})
	if got := jsonOf[store.Sprint](t, rr); rr.Code != 200 || got.Name != "Foco" || *got.AIBudgetUSD != 12.5 || got.Goal != "entregar" {
		t.Fatalf("patch: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("GET", "/api/sprints?state=ativo", nil); len(jsonOf[[]store.Sprint](t, rr)) != 0 {
		t.Fatalf("ativo antes do iniciar: %s", rr.Body)
	}
	rr = e.mem("POST", "/api/sprints/1/start", nil)
	if rr.Code != 200 {
		t.Fatalf("iniciar: %d %s", rr.Code, rr.Body)
	}
	ativos := jsonOf[[]store.Sprint](t, e.mem("GET", "/api/sprints?state=ativo", nil))
	if len(ativos) != 1 || ativos[0].State != "ativo" || ativos[0].StartDate == "" || ativos[0].EndDate == "" ||
		*ativos[0].CommittedPoints != 0 || *ativos[0].CommittedUnestimated != 2 {
		t.Fatalf("ativos = %+v", ativos)
	}
	if todos := jsonOf[[]store.Sprint](t, e.mem("GET", "/api/sprints", nil)); len(todos) != 1 {
		t.Fatalf("todos = %+v", todos)
	}
}

func TestSprints_FrasesDeErro(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.mem("POST", "/api/sprints", map[string]any{"goal": "x", "extra": 1}), 400, "")
	if rr := e.mem("POST", "/api/sprints", map[string]any{}); rr.Code != 201 {
		t.Fatalf("planejar: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/sprints", map[string]any{}), 409, "já existe um sprint planejado")
	wantErr(t, e.mem("POST", "/api/sprints/99/start", nil), 404, "")
	wantErr(t, e.mem("POST", "/api/sprints/x/start", nil), 404, "")
	wantErr(t, e.mem("PATCH", "/api/sprints/1", map[string]any{"scrum_master_id": "x"}), 400, "")
	// card avulso (com projeto, fora do backlog) não entra.
	avulso := e.novoCard("avulso")
	e.st.DB.Exec(`UPDATE cards SET backlog_at = NULL, backlog_rank = NULL WHERE key = ?`, avulso.Key)
	wantErr(t, e.mem("PUT", "/api/sprints/1/items/"+avulso.Key, nil), 400, "só itens abertos entram num sprint")
	wantErr(t, e.mem("PUT", "/api/sprints/1/items/NAO-1", nil), 404, "")
	it := e.novoItem("I")
	wantErr(t, e.mem("DELETE", "/api/sprints/1/items/"+it.Key, nil), 404, "")
	if rr := e.mem("PUT", "/api/sprints/1/items/"+it.Key, nil); rr.Code != 204 {
		t.Fatalf("pôr: %d", rr.Code)
	}
	if rr := e.mem("POST", "/api/sprints/1/start", nil); rr.Code != 200 {
		t.Fatalf("iniciar: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/sprints/1/start", nil), 409, "só um sprint planejado pode ser iniciado")
	e.mem("POST", "/api/sprints", map[string]any{})
	wantErr(t, e.mem("POST", "/api/sprints/2/start", nil), 409, "encerre o Sprint 1 antes")
	it2 := e.novoItem("J")
	wantErr(t, e.mem("PUT", "/api/sprints/2/items/"+it.Key, nil), 409, "o item já está no Sprint 1")
	_ = it2
	e.st.DB.Exec(`UPDATE sprints SET state = 'encerrado' WHERE id = 1`)
	wantErr(t, e.mem("PUT", "/api/sprints/1/items/"+it2.Key, nil), 409, "o sprint já foi encerrado")
}

func TestSprints_EncerrarPelaAPI(t *testing.T) {
	e := novoEnv(t)
	e.mem("POST", "/api/sprints", map[string]any{})
	a, b := e.novoItem("A"), e.novoItem("B")
	for _, c := range []store.Card{a, b} {
		if rr := e.mem("PUT", "/api/sprints/1/items/"+c.Key, nil); rr.Code != 204 {
			t.Fatalf("pôr %s: %d %s", c.Key, rr.Code, rr.Body)
		}
	}
	wantErr(t, e.mem("POST", "/api/sprints/1/close", map[string]any{}), 409, "só o sprint ativo pode ser encerrado")
	if rr := e.mem("POST", "/api/sprints/1/start", nil); rr.Code != 200 {
		t.Fatalf("iniciar: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/sprints/1/close", map[string]any{"items": map[string]string{}, "extra": 1}), 400, "")
	wantErr(t, e.mem("POST", "/api/sprints/1/close", map[string]any{"items": map[string]string{"NAO-1": "next"}}), 400, "NAO-1 não é item aberto do sprint")
	wantErr(t, e.mem("POST", "/api/sprints/1/close", map[string]any{"items": map[string]string{a.Key: "x"}}), 400, "destino inválido para "+a.Key)
	wantErr(t, e.mem("POST", "/api/sprints/99/close", map[string]any{}), 404, "")
	rr := e.mem("POST", "/api/sprints/1/close", map[string]any{"items": map[string]string{b.Key: "backlog"}})
	if rr.Code != 200 {
		t.Fatalf("encerrar: %d %s", rr.Code, rr.Body)
	}
	got := jsonOf[map[string]store.Sprint](t, rr)
	if got["closed"].State != "encerrado" || got["closed"].DeliveredPoints == nil || got["next"].Number != 2 || got["next"].State != "planejado" {
		t.Fatalf("resposta = %s", rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/sprints/1/close", map[string]any{}), 409, "só o sprint ativo pode ser encerrado")
	for _, c := range []store.Card{a, b} {
		chs, _ := e.st.Changes(c.ID)
		last := chs[len(chs)-1]
		if last.Field != "sprint" || last.Old != "1" || last.Origin != "web" {
			t.Fatalf("%s: mudanças = %+v", c.Key, chs)
		}
	}
}
