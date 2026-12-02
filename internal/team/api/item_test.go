package api

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

type detalheItem struct {
	Card     store.Card        `json:"card"`
	Criteria []store.Criterion `json:"criteria"`
	Changes  []store.Change    `json:"changes"`
}

// recusaSo é a política padrão, mas recusa a ação dada.
func recusaSo(a scrum.Action) func(*Deps) {
	return func(d *Deps) {
		d.Can = func(m scrum.Member, x scrum.Action, alvo scrum.Alvo) error {
			if x == a {
				return errors.New("recusado: " + string(a))
			}
			return scrum.Can(m, x, alvo)
		}
	}
}

func TestItem_CriarComCriteriosEPontos(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("POST", "/api/cards", map[string]any{"type": "historia", "title": "Login", "goal": "g",
		"criteria": []string{"a", "b"}, "points": 3, "origin": "markdown", "created_via": "Claude"})
	wantErr(t, rr, 201, "")
	c := jsonOf[store.Card](t, rr)
	if !c.IsItem || c.ProjectID != nil || c.Points == nil || *c.Points != 3 || c.CreatedOrigin != "markdown" ||
		c.CreatedVia != "Claude" || c.BacklogRank == nil || *c.BacklogRank != 1 || c.BacklogBy == nil || *c.BacklogBy != e.membro.ID {
		t.Fatalf("item = %+v", c)
	}
	// A resposta de mutação passa pelo filtro de custo como as demais.
	if c.Dev.Sessions == nil {
		t.Fatalf("dev = %+v", c.Dev)
	}
	d := jsonOf[detalheItem](t, e.mem("GET", "/api/cards/"+c.Key, nil))
	if len(d.Criteria) != 2 || d.Criteria[0].Text != "a" || d.Criteria[1].Text != "b" {
		t.Fatalf("critérios = %+v", d.Criteria)
	}
	ep := e.cardWeb(map[string]any{"type": "epico", "title": "E", "epic_color": "roxo", "target_sprint": 16})
	if ep.IsItem || ep.EpicColor != "roxo" || ep.TargetSprint == nil || *ep.TargetSprint != 16 {
		t.Fatalf("épico = %+v", ep)
	}
	rr = e.mem("GET", "/api/cards/"+ep.Key, nil)
	if d := jsonOf[map[string]any](t, rr); d["criteria"] == nil {
		t.Fatalf("criteria deveria ser lista vazia: %s", rr.Body)
	}
}

func TestItem_ValidacoesDeOrigemCorEMeta(t *testing.T) {
	e := novoEnv(t)
	post := func(b map[string]any) map[string]any {
		if b["title"] == nil {
			b["title"] = "x"
		}
		return b
	}
	for _, c := range []struct {
		corpo map[string]any
		msg   string
	}{
		{map[string]any{"origin": "mcp"}, "origem inválida"},
		{map[string]any{"created_via": "Bard"}, "assistente desconhecido"},
		{map[string]any{"type": "epico", "project_id": e.proj.ID, "epic_color": "vermelho"}, "cor de épico inválida"},
		{map[string]any{"type": "epico", "project_id": e.proj.ID, "target_sprint": 0}, "a meta deve ser um número de sprint"},
		{map[string]any{"type": "epico", "project_id": e.proj.ID, "criteria": []string{"a"}}, "critérios só em item"},
		{map[string]any{"type": "epico"}, "escolha um projeto"},
	} {
		wantErr(t, e.adm("POST", "/api/cards", post(c.corpo)), 400, c.msg)
	}
	ep := e.cardWeb(map[string]any{"type": "epico"})
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"epic_color": "vinho"}), 400, "cor de épico inválida")
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"target_sprint": -1}), 400, "a meta deve ser um número de sprint")
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"project_id": nil}), 400, "escolha um projeto")
	rr := e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"epic_color": "ciano", "target_sprint": nil})
	wantErr(t, rr, 200, "")
	if got := jsonOf[struct{ Card store.Card }](t, rr).Card; got.EpicColor != "ciano" || got.TargetSprint != nil {
		t.Fatalf("épico = %+v", got)
	}
}

func TestItem_PatchPontosUsaEstimar(t *testing.T) {
	e := novoEnvDeps(t, recusaSo(scrum.Estimar))
	c := e.cardWeb(map[string]any{"type": "historia"})
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": 5}), 403, "recusado: estimar")
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": 5, "title": "t"}), 403, "recusado: estimar")
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"title": "t"}), 200, "")
}

func TestItem_EpicoUsaEditarEpico(t *testing.T) {
	e := novoEnvDeps(t, recusaSo(scrum.EditarEpico))
	wantErr(t, e.adm("POST", "/api/cards", map[string]any{"type": "epico", "title": "E", "project_id": e.proj.ID}), 403, "recusado: editar_epico")
	wantErr(t, e.adm("POST", "/api/cards", map[string]any{"type": "historia", "title": "H"}), 201, "")
	ep, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "E", Type: "epico"}, e.admin.ID, "web", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h, _ := e.st.Card("PRD-1")
	wantErr(t, e.adm("PATCH", "/api/cards/"+h.Key, map[string]any{"epic_color": "azul"}), 403, "recusado: editar_epico")
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"title": "E2"}), 403, "recusado: editar_epico")
	// Só pontos num épico pede estimar, não editar_epico.
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"points": 8}), 200, "")
}

func TestItem_DoneWhenRecusadoEmItem(t *testing.T) {
	e := novoEnv(t)
	const msg = "num item, o pronto quando vira critérios de aceite"
	wantErr(t, e.adm("POST", "/api/cards", map[string]any{"title": "I", "done_when": "feito"}), 400, msg)
	c := e.cardWeb(map[string]any{"type": "bug"})
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"done_when": "feito"}), 400, msg)
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"done_when": ""}), 200, "")
	if ep := e.cardWeb(map[string]any{"type": "epico", "done_when": "feito"}); ep.DoneWhen.Value != "feito" {
		t.Fatalf("épico = %+v", ep)
	}
}

func TestItem_PatchProjetoGravaHistorico(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("POST", "/api/cards", map[string]any{"title": "I"})
	wantErr(t, rr, 201, "")
	c := jsonOf[store.Card](t, rr)
	rr = e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"project_id": e.proj.ID})
	wantErr(t, rr, 200, "")
	out := jsonOf[struct {
		Card    store.Card
		Changes []store.Change
	}](t, rr)
	if out.Card.ProjectID == nil || *out.Card.ProjectID != e.proj.ID || len(out.Changes) != 1 ||
		out.Changes[0].Field != "project_id" || out.Changes[0].New != strconv.FormatInt(e.proj.ID, 10) || out.Changes[0].Origin != "web" {
		t.Fatalf("patch = %+v", out)
	}
	chs, _ := e.st.Changes(c.ID)
	if len(chs) != 1 || chs[0].Field != "project_id" {
		t.Fatalf("card_changes = %+v", chs)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"project_id": 999}), 404, "")
	rr = e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"project_id": nil})
	wantErr(t, rr, 200, "")
	if got := jsonOf[struct{ Card store.Card }](t, rr).Card; got.ProjectID != nil {
		t.Fatalf("sem projeto: %+v", got)
	}
	// O projeto do card do dispositivo vem do repositório ligado.
	outro, err := e.st.CreateProject("Outro", "github.com/org/outro", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dev := e.epicoDoDispositivo()
	wantErr(t, e.adm("PATCH", "/api/cards/"+dev, map[string]any{"project_id": outro.ID}), 409, "o projeto deste card vem do dev")
}

func TestItem_CriteriosPelaRota(t *testing.T) {
	e := novoEnv(t)
	c := e.cardWeb(map[string]any{"type": "historia"})
	rr := e.mem("PUT", "/api/cards/"+c.Key+"/criteria", []map[string]any{{"text": "a"}, {"text": "b"}})
	wantErr(t, rr, 200, "")
	cs := jsonOf[struct{ Criteria []store.Criterion }](t, rr).Criteria
	if len(cs) != 2 || cs[0].Text != "a" || cs[1].Pos != 1 {
		t.Fatalf("critérios = %+v", cs)
	}
	rr = e.mem("PUT", "/api/cards/"+c.Key+"/criteria", []map[string]any{{"id": cs[1].ID, "text": "b2"}})
	wantErr(t, rr, 200, "")
	d := jsonOf[detalheItem](t, e.mem("GET", "/api/cards/"+c.Key, nil))
	if len(d.Criteria) != 1 || d.Criteria[0].ID != cs[1].ID || d.Criteria[0].Text != "b2" || d.Criteria[0].Pos != 0 {
		t.Fatalf("critérios = %+v", d.Criteria)
	}
	if n := len(d.Changes); n != 2 || d.Changes[n-1].Field != "criteria" || d.Changes[n-1].New != "1 critério" {
		t.Fatalf("mudanças = %+v", d.Changes)
	}
	rr = e.mem("PUT", "/api/cards/"+c.Key+"/criteria", []map[string]any{})
	if cs := jsonOf[map[string]any](t, rr)["criteria"]; cs == nil {
		t.Fatalf("lista vazia virou null: %s", rr.Body)
	}
	ep := e.cardWeb(map[string]any{"type": "epico"})
	wantErr(t, e.mem("PUT", "/api/cards/"+ep.Key+"/criteria", []map[string]any{{"text": "a"}}), 400, "critérios só em item")
	wantErr(t, e.mem("PUT", "/api/cards/PRD-99/criteria", []map[string]any{}), 404, "")
	wantErr(t, e.mem("PUT", "/api/cards/"+c.Key+"/criteria", map[string]any{"text": "a"}), 400, "JSON inválido")
	wantErr(t, e.mem("PUT", "/api/cards/"+c.Key+"/criteria", []map[string]any{{"text": "a", "x": 1}}), 400, "JSON inválido")
}

func TestItem_ParseDevolveCriterios(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("POST", "/api/markdown/parse", map[string]string{"text": "Pontos: 2\nTipo: tarefa\nÉpico: Login\n# T\n## Pronto quando\n- a\n- b"})
	wantErr(t, rr, 200, "")
	f := jsonOf[struct {
		Title    string   `json:"title"`
		Criteria []string `json:"criteria"`
		Points   *float64 `json:"points"`
		Type     string   `json:"type"`
		Epic     string   `json:"epic"`
	}](t, rr)
	if f.Title != "T" || len(f.Criteria) != 2 || f.Points == nil || *f.Points != 2 || f.Type != "tarefa" || f.Epic != "Login" {
		t.Fatalf("parse = %+v", f)
	}
	rr = e.mem("POST", "/api/markdown/parse", map[string]string{"text": "# T"})
	if m := jsonOf[map[string]any](t, rr); m["criteria"] == nil || m["points"] != nil {
		t.Fatalf("parse = %s", rr.Body)
	}
}

func TestItem_EpicoNaoMostraCriteriosAntigos(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("POST", "/api/cards", map[string]any{"title": "I", "project_id": e.proj.ID, "criteria": []string{"a"}})
	wantErr(t, rr, 201, "")
	c := jsonOf[store.Card](t, rr)
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"type": "epico"}), 200, "")
	if cs, _ := e.st.Criteria(c.ID); len(cs) != 1 {
		t.Fatalf("o critério devia ficar no banco: %+v", cs)
	}
	rr = e.adm("GET", "/api/cards/"+c.Key, nil)
	if cs, ok := jsonOf[map[string]any](t, rr)["criteria"].([]any); !ok || len(cs) != 0 {
		t.Fatalf("épico devia vir com criteria []: %s", rr.Body)
	}
	if md := e.adm("GET", "/api/cards/"+c.Key+"/markdown", nil).Body.String(); strings.Contains(md, "- [ ] a") {
		t.Fatalf("markdown com critério antigo:\n%s", md)
	}
}
