package api

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func TestRotas_LigarETrazer_Politica(t *testing.T) {
	var padroes []string
	for _, rt := range rotasCamada {
		padroes = append(padroes, rt.padrao)
	}
	for _, p := range []string{"POST /api/cards/{key}/backlog", "PATCH /api/cards/{key}"} {
		if !slices.Contains(padroes, p) {
			t.Fatalf("%s fora de rotasCamada", p)
		}
	}
	e := novoEnvDeps(t, func(d *Deps) {
		d.Can = func(scrum.Member, scrum.Action, scrum.Alvo) error { return errors.New("recusado pelo teste") }
	})
	wantErr(t, e.adm("POST", "/api/cards/PRD-1/backlog", nil), 403, "recusado pelo teste")
	wantErr(t, e.adm("PATCH", "/api/cards/PRD-1", map[string]any{"story_key": "PRD-2"}), 403, "recusado pelo teste")

	// story_key pede editar_backlog mesmo junto de pontos (que pedem estimar).
	e = novoEnvDeps(t, recusaSo(scrum.EditarBacklog))
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1))
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/backlog", nil), 403, "recusado: editar_backlog")
	wantErr(t, e.adm("PATCH", "/api/cards/"+key, map[string]any{"points": 3, "story_key": "PRD-9"}), 403, "recusado: editar_backlog")

	// Só story_key pede editar_backlog, mesmo num épico (que cai na recusa da R1).
	e = novoEnvDeps(t, recusaSo(scrum.EditarEpico))
	ep, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "E", Type: "epico"}, e.membro.ID, "web", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"story_key": "PRD-9"}), 400, "um épico não é item nem card de implementação")
}

func TestRotas_LigarETrazer(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	hist := e.novoItem("História")
	k1, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))

	// Trazer: resposta filtrada pelo custo, card vira item no fim.
	rr := e.do("POST", "/api/cards/"+k1+"/backlog", nil, caio, true)
	wantErr(t, rr, 200, "")
	jsonOf[cardJSON](t, rr).vazou(t, "backlog")
	c := jsonOf[store.Card](t, rr)
	if !c.IsItem || c.BacklogRank == nil {
		t.Fatalf("item = %+v", c)
	}
	d := jsonOf[detalheItem](t, e.adm("GET", "/api/cards/"+k1, nil))
	if len(d.Criteria) != 1 || d.Criteria[0].Text != "Entra" {
		t.Fatalf("critérios = %+v", d.Criteria)
	}
	var origem string
	for _, ch := range d.Changes {
		if ch.Field == "backlog" {
			origem = ch.Origin
		}
	}
	if origem != "web" {
		t.Fatalf("mudanças = %+v", d.Changes)
	}
	wantErr(t, e.adm("POST", "/api/cards/"+k1+"/backlog", nil), 400, "o card já é um item do backlog")
	wantErr(t, e.adm("POST", "/api/cards/PRD-99/backlog", nil), 404, "")

	// Ligar pelo PATCH: resposta filtrada, story_key preenchido.
	k2, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	rr = e.do("PATCH", "/api/cards/"+k2, map[string]any{"story_key": hist.Key}, caio, true)
	wantErr(t, rr, 200, "")
	env := jsonOf[struct {
		Card    json.RawMessage `json:"card"`
		Changes []store.Change  `json:"changes"`
	}](t, rr)
	var cj cardJSON
	if err := json.Unmarshal(env.Card, &cj); err != nil {
		t.Fatal(err)
	}
	cj.vazou(t, "patch story_key")
	var lig store.Card
	if err := json.Unmarshal(env.Card, &lig); err != nil {
		t.Fatal(err)
	}
	if lig.StoryKey != hist.Key || len(env.Changes) != 1 || env.Changes[0].Field != "story_id" || env.Changes[0].Origin != "web" {
		t.Fatalf("ligado = %+v, mudanças = %+v", lig, env.Changes)
	}
	// Desliga com "".
	rr = e.adm("PATCH", "/api/cards/"+k2, map[string]any{"story_key": ""})
	wantErr(t, rr, 200, "")
	if d := jsonOf[struct {
		Card store.Card `json:"card"`
	}](t, rr); d.Card.StoryKey != "" || d.Card.StoryID != nil {
		t.Fatalf("desligado = %+v", d.Card)
	}

	// Recusas: item (400) e item inexistente (409 com a frase da R3).
	wantErr(t, e.adm("PATCH", "/api/cards/"+k1, map[string]any{"story_key": hist.Key}), 400, "um item não pode ser ligado a uma história")
	wantErr(t, e.adm("PATCH", "/api/cards/"+k2, map[string]any{"story_key": "PRD-99"}), 409, "o item PRD-99 não existe no servidor do time")
}

func TestRotas_ItemTrazidoEditaPrioridade(t *testing.T) {
	e := novoEnv(t)
	key, _ := e.cardComCusto(domain.EmAndamento, nil)
	wantErr(t, e.adm("PATCH", "/api/cards/"+key, map[string]any{"priority": "alta"}), 409, msgDoDev)
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/backlog", nil), 200, "")
	rr := e.adm("PATCH", "/api/cards/"+key, map[string]any{"priority": "alta"})
	wantErr(t, rr, 200, "")
	got := jsonOf[struct {
		Card store.Card `json:"card"`
	}](t, rr)
	if got.Card.Priority != "alta" {
		t.Fatalf("card = %+v", got.Card)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+key, map[string]any{"type": "epico"}), 409, "um card do dev não vira épico")
}
