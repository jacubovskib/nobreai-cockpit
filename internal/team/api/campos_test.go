package api

import (
	"errors"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

const msgDoDev = "tipo, épico, prioridade, pontos e labels deste card vêm do dev"

func (e *env) cardWeb(corpo map[string]any) store.Card {
	e.t.Helper()
	corpo["project_id"] = e.proj.ID
	if corpo["title"] == nil {
		corpo["title"] = "Algo"
	}
	rr := e.adm("POST", "/api/cards", corpo)
	if rr.Code != 201 {
		e.t.Fatalf("criar card: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[store.Card](e.t, rr)
}

// epicoDoDispositivo empurra um retrato de épico e devolve a chave dele.
func (e *env) epicoDoDispositivo() string {
	e.t.Helper()
	tk := e.pareia("nb")
	s := retrato(e.proj.ID)
	s.LocalKey = "NAC-9"
	tp := "epico"
	s.Type = &tp
	rr := e.bearer("PUT", "/api/sync/v1/cards/9", tk.Token, s)
	if rr.Code != 200 {
		e.t.Fatalf("push épico: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[struct {
		Key string `json:"key"`
	}](e.t, rr).Key
}

func TestCampos_CriarEEditarPelaWeb(t *testing.T) {
	e := novoEnv(t)
	c := e.cardWeb(map[string]any{"type": "historia", "priority": "alta", "points": 1.5, "labels": []string{"api", "web"}})
	if c.Type != "historia" || c.Priority != "alta" || c.Points == nil || *c.Points != 1.5 || len(c.Labels) != 2 {
		t.Fatalf("card criado = %+v", c)
	}
	ep := e.cardWeb(map[string]any{"type": "epico", "title": "Épico"})

	rr := e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": nil})
	wantErr(t, rr, 200, "")
	if got := jsonOf[struct{ Card store.Card }](t, rr).Card; got.Points != nil {
		t.Fatalf("points deveria limpar: %v", *got.Points)
	}
	rr = e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": 3, "parent_id": ep.ID})
	wantErr(t, rr, 200, "")

	rr = e.adm("GET", "/api/cards/"+c.Key, nil)
	got := jsonOf[struct{ Card store.Card }](t, rr).Card
	if got.ParentKey != ep.Key || got.Points == nil || *got.Points != 3 || got.Priority != "alta" {
		t.Fatalf("card = %+v", got)
	}
	rr = e.adm("GET", "/api/cards/"+ep.Key, nil)
	pai := jsonOf[struct{ Card store.Card }](t, rr).Card
	if len(pai.Children) != 1 || pai.Children[0].Key != c.Key {
		t.Fatalf("children = %+v", pai.Children)
	}
	// parent_id null tira do épico; ausente não mexe.
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"title": "Novo"}), 200, "")
	if g := jsonOf[struct{ Card store.Card }](t, e.adm("GET", "/api/cards/"+c.Key, nil)).Card; g.ParentKey != ep.Key {
		t.Fatalf("parent mudou sem pedir: %+v", g)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"parent_id": nil}), 200, "")
	if g := jsonOf[struct{ Card store.Card }](t, e.adm("GET", "/api/cards/"+c.Key, nil)).Card; g.ParentKey != "" {
		t.Fatalf("parent deveria limpar: %+v", g)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"parent_id": "x"}), 400, "parent_id inválido")
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": "x"}), 400, "points inválido")
}

func TestCampos_CardDoDispositivo409(t *testing.T) {
	e := novoEnv(t)
	key, _ := e.cardComCusto(domain.EmAndamento, nil)
	wantErr(t, e.adm("PATCH", "/api/cards/"+key, map[string]any{"priority": "alta"}), 409, msgDoDev)
}

func TestCampos_ConflitosDeEpicoComFrase(t *testing.T) {
	e := novoEnv(t)
	// P1: card da web não entra em épico do dispositivo.
	dev := e.epicoDoDispositivo()
	devEp := jsonOf[struct{ Card store.Card }](t, e.adm("GET", "/api/cards/"+dev, nil)).Card
	c := e.cardWeb(nil2())
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"parent_id": devEp.ID}), 409,
		"este épico vem do dev; só cards do dev entram nele")

	// P3: aprovar épico com filha pendente e devolver épico.
	ep := e.cardWeb(map[string]any{"type": "epico", "title": "Épico"})
	e.cardWeb(map[string]any{"parent_id": ep.ID})
	if err := e.st.SetColumn(ep.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.adm("POST", "/api/cards/"+ep.Key+"/approve", nil), 409, "a coluna do épico segue as filhas: à mão, só dá para concluir com todas concluídas ou reabrir um épico concluído")
	wantErr(t, e.adm("POST", "/api/cards/"+ep.Key+"/return", map[string]any{"question": "por quê?"}), 409,
		"a coluna do épico segue as filhas: à mão, só dá para concluir com todas concluídas ou reabrir um épico concluído")
	// Card comum fora de Revisão segue com a frase de antes.
	t1 := e.cardWeb(nil2())
	wantErr(t, e.adm("POST", "/api/cards/"+t1.Key+"/approve", nil), 409, msgNaoRevisao)
	// Responsável removido segue com a frase de antes.
	if err := e.st.RemoveMember(e.membro.ID, e.admin.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+t1.Key, map[string]any{"assignee_id": e.membro.ID}), 409, msgRemovido)
}

func nil2() map[string]any { return map[string]any{} }

func TestCampos_EpicoUsaEditarEpico(t *testing.T) {
	e := novoEnvDeps(t, func(d *Deps) {
		d.Can = func(_ scrum.Member, a scrum.Action, _ scrum.Alvo) error {
			if a == scrum.EditarEpico {
				return errors.New("sem permissão de épico")
			}
			return nil
		}
	})
	body := func(m map[string]any) map[string]any { m["project_id"] = e.proj.ID; m["title"] = "X"; return m }
	wantErr(t, e.adm("POST", "/api/cards", body(map[string]any{"type": "epico"})), 403, "sem permissão de épico")
	if rr := e.adm("POST", "/api/cards", body(map[string]any{"type": "tarefa"})); rr.Code != 201 {
		t.Fatalf("tarefa: %d %s", rr.Code, rr.Body)
	}
	// épico existente e tarefa que vira épico, criados direto no store.
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	ep, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "E", Type: "epico"}, e.admin.ID, "web", now)
	if err != nil {
		t.Fatal(err)
	}
	tf, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "T"}, e.admin.ID, "web", now)
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.adm("PATCH", "/api/cards/"+ep.Key, map[string]any{"title": "E2"}), 403, "sem permissão de épico")
	wantErr(t, e.adm("PATCH", "/api/cards/"+tf.Key, map[string]any{"type": "epico"}), 403, "sem permissão de épico")
	wantErr(t, e.adm("PATCH", "/api/cards/"+tf.Key, map[string]any{"title": "T2"}), 200, "")
	// card inexistente: 404 do store.
	wantErr(t, e.adm("PATCH", "/api/cards/PRD-999", map[string]any{"title": "T2"}), 404, "")
}

func TestCampos_ValidacaoVira400(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("POST", "/api/cards", map[string]any{"project_id": e.proj.ID, "title": "X", "type": "lenda"})
	if rr.Code != 400 {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body)
	}
	if msg := jsonOf[map[string]string](t, rr)["error"]; msg == "" || msg == "erro interno" {
		t.Fatalf("erro = %q", msg)
	}
	c := e.cardWeb(nil2())
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"priority": "urgente"}), 400, "")
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"points": -1}), 400, "")
	wantErr(t, e.adm("PATCH", "/api/cards/"+c.Key, map[string]any{"parent_id": 9999}), 400, "épico não encontrado")
	wantErr(t, e.adm("POST", "/api/cards", map[string]any{"project_id": e.proj.ID, "title": "X", "parent_id": 9999}), 400,
		"épico não encontrado")
}
