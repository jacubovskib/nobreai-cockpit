package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// O "PO Beto" é o membro não admin do env (Beto, papel membro).
// O relógio é 2026-12-01 02:00Z, que em São Paulo ainda é 30/11 23:00: prova que as datas
// do sprint saem no fuso do time e não em UTC.
func TestFatia1_MontaEIniciaSprint1(t *testing.T) {
	e := novoEnvDeps(t, func(d *Deps) {
		d.Now = func() time.Time { return time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC) }
	})

	// 1. O admin grava a configuração do time.
	rr := e.adm("PUT", "/api/settings", map[string]any{"name": "Time", "key_prefix": "TIME", "po_member_id": e.membro.ID,
		"timezone": "America/Sao_Paulo", "sprint_days": 14})
	if rr.Code != 200 {
		t.Fatalf("configurar: %d %s", rr.Code, rr.Body)
	}
	cfg := jsonOf[map[string]any](t, e.mem("GET", "/api/settings", nil))
	if cfg["timezone"] != "America/Sao_Paulo" || cfg["sprint_days"] != float64(14) || cfg["po_member_id"] != float64(e.membro.ID) {
		t.Fatalf("settings = %v", cfg)
	}

	// 2. O membro cria épico e itens.
	criar := func(body map[string]any) store.Card {
		t.Helper()
		rr := e.mem("POST", "/api/cards", body)
		if rr.Code != 201 {
			t.Fatalf("criar %v: %d %s", body["title"], rr.Code, rr.Body)
		}
		return jsonOf[store.Card](t, rr)
	}
	epico := criar(map[string]any{"title": "Login", "type": "epico", "project_id": e.proj.ID})
	a := criar(map[string]any{"title": "Entrar com Google", "goal": "Como dev, quero entrar com Google, para não decorar senha", "type": "historia",
		"criteria": []string{"abre o fluxo do Google", "volta logado"}, "points": 3, "project_id": e.proj.ID, "parent_id": epico.ID})
	b := criar(map[string]any{"title": "Configurar o cliente OAuth", "goal": "Registrar o app no Google", "type": "tarefa",
		"criteria": []string{"credenciais no cofre"}, "points": 5, "project_id": e.proj.ID})
	c := criar(map[string]any{"title": "Sair", "goal": "Como dev, quero sair, para encerrar a sessão", "type": "historia"})

	// 3. Prontidão no backlog.
	v := jsonOf[store.BacklogView](t, e.mem("GET", "/api/backlog", nil))
	estado := map[string]string{}
	for _, r := range v.Backlog {
		estado[r.Key] = r.Ready.Text
	}
	if estado[a.Key] != "pronta" || estado[b.Key] != "pronta" || estado[c.Key] != "falta critério de aceite" || v.Summary.Ready != 2 {
		t.Fatalf("prontidão = %v, resumo = %+v", estado, v.Summary)
	}

	// 4. Planeja o sprint, move A e B e inicia.
	rr = e.mem("POST", "/api/sprints", map[string]any{"goal": "login"})
	if rr.Code != 201 {
		t.Fatalf("planejar: %d %s", rr.Code, rr.Body)
	}
	sprintID := jsonOf[store.Sprint](t, rr).ID
	for _, k := range []string{a.Key, b.Key} {
		if rr := e.mem("POST", "/api/backlog/move", map[string]any{"key": k, "sprint_id": sprintID}); rr.Code != 204 {
			t.Fatalf("mover %s: %d %s", k, rr.Code, rr.Body)
		}
	}
	if rr := e.mem("POST", fmt.Sprintf("/api/sprints/%d/start", sprintID), nil); rr.Code != 200 {
		t.Fatalf("iniciar: %d %s", rr.Code, rr.Body)
	}

	// 5. Sprint ativo e backlog restante.
	ativos := jsonOf[[]store.Sprint](t, e.mem("GET", "/api/sprints?state=ativo", nil))
	if len(ativos) != 1 {
		t.Fatalf("ativos = %+v", ativos)
	}
	sp := ativos[0]
	if sp.Number != 1 || *sp.CommittedPoints != 8 || sp.StartDate != "2026-11-30" || sp.EndDate != "2026-12-13" {
		t.Fatalf("sprint = %+v", sp)
	}
	v = jsonOf[store.BacklogView](t, e.mem("GET", "/api/backlog", nil))
	if len(v.Backlog) != 1 || v.Backlog[0].Key != c.Key {
		t.Fatalf("backlog depois do início = %+v", v.Backlog)
	}

	// 6. Membro não configura o time.
	wantErr(t, e.mem("PUT", "/api/settings", map[string]any{"name": "Outro"}), 403, "só administradores podem configurar o time")
}
