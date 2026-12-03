package api

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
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

func TestRotasItem_Politica(t *testing.T) {
	var padroes []string
	for _, rt := range rotasCamada {
		padroes = append(padroes, rt.padrao)
	}
	for _, p := range []string{"POST /api/cards/{key}/accept", "POST /api/cards/{key}/reopen", "POST /api/cards/{key}/return"} {
		if !slices.Contains(padroes, p) {
			t.Fatalf("%s fora de rotasCamada", p)
		}
	}
	for rota, a := range map[string]scrum.Action{"accept": scrum.Aceitar, "reopen": scrum.Reabrir, "return": scrum.Devolver} {
		e := novoEnvDeps(t, recusaSo(a))
		it := e.novoItem("Item")
		wantErr(t, e.adm("POST", "/api/cards/"+it.Key+"/"+rota, map[string]any{"reason": "x"}), 403, "recusado: "+string(a))
	}
}

func TestRotasItem_CustoFiltradoNaResposta(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	key, _ := e.cardComCusto(domain.Revisao, f64(1.5))
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/backlog", nil), 200, "")
	c, err := e.st.Card(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sp, err := e.st.PlanSprint(store.SprintInput{Goal: "meta"}, e.membro.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.PutSprintItem(sp.ID, key, e.membro.ID, "web", now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.StartSprint(sp.ID, now, time.UTC, 10); err != nil {
		t.Fatal(err)
	}

	// Devolver: motivo obrigatório, pergunta ao dev, card filtrado.
	wantErr(t, e.do("POST", "/api/cards/"+key+"/return", map[string]any{"reason": "  "}, caio, true), 400, "explique por que está devolvendo")
	rr := e.do("POST", "/api/cards/"+key+"/return", map[string]any{"reason": "falta o teste"}, caio, true)
	wantErr(t, rr, 200, "")
	env := jsonOf[struct {
		Card     cardJSON       `json:"card"`
		Question store.Question `json:"question"`
	}](t, rr)
	env.Card.vazou(t, "return")
	if env.Question.CardID != c.ID || env.Question.AddressedTo != "dev" || env.Question.Text != "falta o teste" {
		t.Fatalf("pergunta = %+v", env.Question)
	}
	wantErr(t, e.do("POST", "/api/cards/"+key+"/return", map[string]any{"reason": "de novo"}, caio, true), 409, "só dá para devolver item em revisão")

	// Aceitar: 409 dos critérios com a frase, depois aceita e filtra.
	if err := e.st.SetColumn(key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.do("POST", "/api/cards/"+key+"/accept", nil, caio, true), 409, "marque os 1 critérios que faltam antes de aceitar")
	if _, err := e.st.DB.Exec(`UPDATE criteria SET checked_at = ?, checked_by = ? WHERE card_id = ?`,
		now.UTC().Format(time.RFC3339Nano), e.membro.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	rr = e.do("POST", "/api/cards/"+key+"/accept", nil, caio, true)
	wantErr(t, rr, 200, "")
	jsonOf[cardJSON](t, rr).vazou(t, "accept")
	if got := jsonOf[store.Card](t, rr); got.AcceptedAt == nil || got.Column != domain.Concluido {
		t.Fatalf("aceito = %+v", got)
	}
	wantErr(t, e.do("POST", "/api/cards/"+key+"/accept", nil, caio, true), 409, "só dá para aceitar item aberto")

	// Reabrir: filtrado, aceite limpo.
	rr = e.do("POST", "/api/cards/"+key+"/reopen", nil, caio, true)
	wantErr(t, rr, 200, "")
	jsonOf[cardJSON](t, rr).vazou(t, "reopen")
	if got := jsonOf[store.Card](t, rr); got.AcceptedAt != nil {
		t.Fatalf("reaberto = %+v", got)
	}
	wantErr(t, e.do("POST", "/api/cards/"+key+"/reopen", nil, caio, true), 409, "só dá para reabrir item aceito no sprint ativo")

	// Origem web nas mudanças.
	d := jsonOf[detalheItem](t, e.adm("GET", "/api/cards/"+key, nil))
	var n int
	for _, ch := range d.Changes {
		if ch.Field == "accepted" {
			n++
			if ch.Origin != "web" {
				t.Fatalf("mudança = %+v", ch)
			}
		}
	}
	if n != 2 {
		t.Fatalf("mudanças = %+v", d.Changes)
	}
}

func TestRotasItem_ReturnDeCardSegueComoHoje(t *testing.T) {
	e := novoEnv(t)
	// Card que não é item continua pedindo question.
	key, _ := e.cardComCusto(domain.Revisao, nil)
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/return", map[string]any{"reason": "x"}), 400, "explique por que está devolvendo")
	rr := e.adm("POST", "/api/cards/"+key+"/return", map[string]any{"question": "por quê?"})
	wantErr(t, rr, 200, "")
	if got := jsonOf[struct {
		Card store.Card `json:"card"`
	}](t, rr); got.Card.Column != domain.Pausado {
		t.Fatalf("card = %+v", got.Card)
	}
}

func TestRotasCriterio_Marcar(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("POST", "/api/cards", map[string]any{"title": "Item", "type": "historia", "criteria": []string{"abre a tela"}})
	wantErr(t, rr, 201, "")
	it := jsonOf[store.Card](t, rr)
	cs, err := e.st.Criteria(it.ID)
	if err != nil || len(cs) != 1 {
		t.Fatalf("critérios = %+v %v", cs, err)
	}
	url := "/api/criteria/" + strconv.FormatInt(cs[0].ID, 10) + "/check"
	rr = e.mem("POST", url, map[string]any{"checked": true})
	wantErr(t, rr, 200, "")
	got := jsonOf[store.Criterion](t, rr)
	if got.CheckedAt == nil || got.CheckedBy == nil || *got.CheckedBy != e.membro.ID || got.CheckedOrigin != "web" {
		t.Fatalf("marcado = %+v", got)
	}
	rr = e.mem("POST", url, map[string]any{"checked": false})
	wantErr(t, rr, 200, "")
	if got := jsonOf[store.Criterion](t, rr); got.CheckedAt != nil {
		t.Fatalf("desmarcado = %+v", got)
	}
	wantErr(t, e.mem("POST", url, map[string]any{"checked": true, "x": 1}), 400, "JSON inválido")
	wantErr(t, e.mem("POST", "/api/criteria/9999/check", map[string]any{"checked": true}), 404, "não encontrado")
	wantErr(t, e.mem("POST", "/api/criteria/abc/check", map[string]any{"checked": true}), 404, "não encontrado")
	if _, err := e.st.DB.Exec(`UPDATE cards SET accepted_at = ? WHERE id = ?`, "2026-11-19T10:00:00Z", it.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.mem("POST", url, map[string]any{"checked": true}), 409, "critério de item aceito não muda")
}

func TestRotasCriterio_Politica(t *testing.T) {
	e := novoEnvDeps(t, recusaSo(scrum.MarcarCriterio))
	wantErr(t, e.adm("POST", "/api/criteria/1/check", map[string]any{"checked": true}), 403, "recusado: marcar_criterio")
}

func TestGetSprint_204ComPlanejado(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("GET", "/api/sprint", nil)
	if rr.Code != 204 || rr.Header().Get("X-Sprint-Planejado") != "" || rr.Body.Len() != 0 {
		t.Fatalf("sem sprint: %d %q %s", rr.Code, rr.Header().Get("X-Sprint-Planejado"), rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/sprints", map[string]any{"goal": "g"}), 201, "")
	rr = e.mem("GET", "/api/sprint", nil)
	if rr.Code != 204 || rr.Header().Get("X-Sprint-Planejado") != "1" {
		t.Fatalf("com planejado: %d %q %s", rr.Code, rr.Header().Get("X-Sprint-Planejado"), rr.Body)
	}
	if rr := e.do("GET", "/api/sprint", nil, nil, true); rr.Code != 401 {
		t.Fatalf("sem login: %d", rr.Code)
	}
}

func TestGetSprint_CustoFiltrado(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) // o Now dos Deps do teste
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/backlog", nil), 200, "")
	sp, err := e.st.PlanSprint(store.SprintInput{Goal: "meta"}, e.membro.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.PutSprintItem(sp.ID, key, e.membro.ID, "web", now); err != nil {
		t.Fatal(err)
	}
	// Começa antes da sessão do retrato (9h), para ela entrar no total.
	if _, err := e.st.StartSprint(sp.ID, now.Add(-2*time.Hour), time.UTC, 10); err != nil {
		t.Fatal(err)
	}
	type board struct {
		Sprint  store.Sprint `json:"sprint"`
		Summary struct {
			Cost struct {
				USD        *float64 `json:"cost_usd"`
				Restricted bool     `json:"cost_restricted"`
			} `json:"cost"`
		} `json:"summary"`
		Items []struct {
			Key  string `json:"key"`
			Cost struct {
				USD        *float64 `json:"cost_usd"`
				Restricted *bool    `json:"cost_restricted"`
			} `json:"cost"`
			Agent string `json:"agent"`
		} `json:"items"`
	}

	rr := e.do("GET", "/api/sprint", nil, caio, true)
	wantErr(t, rr, 200, "")
	b := jsonOf[board](t, rr)
	if b.Sprint.ID != sp.ID || len(b.Items) != 1 || b.Items[0].Key != key || b.Items[0].Agent != "claude" {
		t.Fatalf("board = %s", rr.Body)
	}
	if c := b.Items[0].Cost; c.USD != nil || c.Restricted == nil || !*c.Restricted {
		t.Fatalf("custo do item vazou para o Caio: %s", rr.Body)
	}
	if c := b.Summary.Cost; c.USD == nil || *c.USD != 1.5 || c.Restricted {
		t.Fatalf("total do sprint para o Caio: %s", rr.Body)
	}
	raw := rr.Body.String()
	for _, frag := range []string{`"cost":{"cost_usd":null,"cost_restricted":true}`, `"stale_max_s":`, `"days_kind":"faltam"`} {
		if !strings.Contains(raw, frag) {
			t.Fatalf("falta %s em %s", frag, raw)
		}
	}

	b = jsonOf[board](t, e.mem("GET", "/api/sprint", nil))
	if c := b.Items[0].Cost; c.USD == nil || *c.USD != 1.5 || *c.Restricted {
		t.Fatalf("custo do item para o Beto (dono) = %+v", c)
	}
}

// historiaJSON é o que a tela da história lê da resposta.
type historiaJSON struct {
	Item   cardJSON   `json:"item"`
	State  string     `json:"state"`
	Impl   []cardJSON `json:"impl"`
	Effort struct {
		Cost struct {
			USD        *float64 `json:"cost_usd"`
			Restricted bool     `json:"cost_restricted"`
		} `json:"cost"`
		DurationS        int64  `json:"duration_s"`
		Tokens           *int64 `json:"tokens"`
		TokensRestricted bool   `json:"tokens_restricted"`
	} `json:"effort"`
	Markdown string `json:"markdown"`
	Package  string `json:"package"`
}

func TestGetStory_CustoMarkdownEPacote(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	hist := e.novoItem("História")
	k1, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	wantErr(t, e.adm("PATCH", "/api/cards/"+k1, map[string]any{"story_key": hist.Key}), 200, "")
	url := "/api/cards/" + hist.Key + "/story"

	rr := e.do("GET", url, nil, caio, true)
	wantErr(t, rr, 200, "")
	v := jsonOf[historiaJSON](t, rr)
	if len(v.Impl) != 1 || v.Impl[0].Key != k1 || v.State != "em_andamento" {
		t.Fatalf("história = %s", rr.Body)
	}
	v.Impl[0].vazou(t, "story")
	raw := rr.Body.String()
	for _, frag := range []string{`"tokens":null,"tokens_restricted":true`, `"cost":{"cost_usd":null,"cost_restricted":true}`,
		`"status":`, `"activity":[`, `"questions":[]`, `"criteria":[]`, `"sprint":null`} {
		if !strings.Contains(raw, frag) {
			t.Fatalf("falta %s em %s", frag, raw)
		}
	}
	if v.Effort.DurationS != 60 {
		t.Fatalf("esforço = %+v", v.Effort)
	}

	// Markdown do item com a linha de meta e os cards; pacote com o do card aberto.
	if !strings.HasPrefix(v.Markdown, "# "+hist.Key+" · História\n") ||
		!strings.Contains(v.Markdown, " · tipo: história · pontos: sem pontos · prioridade: média · épico: sem épico · sprint: backlog\n") ||
		!strings.Contains(v.Markdown, "## Cards de implementação\n- NAC-1 · Beto · ") {
		t.Fatalf("markdown = %s", v.Markdown)
	}
	cardMd := e.adm("GET", "/api/cards/"+k1+"/markdown", nil).Body.String()
	if v.Package != v.Markdown+"\n\n---\n\n"+cardMd {
		t.Fatalf("pacote = %s", v.Package)
	}

	// O dono vê custo e tokens.
	v = jsonOf[historiaJSON](t, e.mem("GET", url, nil))
	if c := v.Effort.Cost; c.USD == nil || *c.USD != 1.5 || c.Restricted || v.Effort.Tokens == nil || *v.Effort.Tokens != 36 || v.Effort.TokensRestricted {
		t.Fatalf("esforço para o dono = %+v", v.Effort)
	}
	if v.Impl[0].Dev.CostUSD == nil || v.Impl[0].Dev.Sessions[0].Input == nil {
		t.Fatalf("card para o dono = %+v", v.Impl[0].Dev)
	}

	// Card concluído sai do pacote.
	if err := e.st.SetColumn(k1, domain.Concluido); err != nil {
		t.Fatal(err)
	}
	if v = jsonOf[historiaJSON](t, e.mem("GET", url, nil)); v.Package != v.Markdown {
		t.Fatalf("pacote com concluído = %s", v.Package)
	}

	wantErr(t, e.mem("GET", "/api/cards/"+k1+"/story", nil), 404, "não é uma história")
	wantErr(t, e.mem("GET", "/api/cards/PRD-999/story", nil), 404, "não encontrado")
	if rr := e.do("GET", url, nil, nil, true); rr.Code != 401 {
		t.Fatalf("sem login: %d", rr.Code)
	}
}

func TestGetStory_ItemTrazidoNaoVazaCusto(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	wantErr(t, e.adm("POST", "/api/cards/"+key+"/backlog", nil), 200, "")

	rr := e.do("GET", "/api/cards/"+key+"/story", nil, caio, true)
	wantErr(t, rr, 200, "")
	v := jsonOf[historiaJSON](t, rr)
	v.Item.vazou(t, "story item")
	if len(v.Impl) != 1 || v.Impl[0].Key != key {
		t.Fatalf("impl = %s", rr.Body)
	}
	v.Impl[0].vazou(t, "story impl")
	if !strings.Contains(rr.Body.String(), `"tokens":null,"tokens_restricted":true`) {
		t.Fatalf("tokens vazaram: %s", rr.Body)
	}
	// O próprio item não entra duas vezes no pacote.
	if v.Package != v.Markdown {
		t.Fatalf("pacote = %s", v.Package)
	}
}

func TestGetStory_MetaComEpicoESprint(t *testing.T) {
	e := novoEnv(t)
	hist := e.novoItem("História")
	ep, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "Checkout", Type: "epico"}, e.membro.ID, "web", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.mem("PATCH", "/api/cards/"+hist.Key, map[string]any{"parent_id": ep.ID, "points": 3}), 200, "")
	sp, err := e.st.PlanSprint(store.SprintInput{Goal: "meta"}, e.membro.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.PutSprintItem(sp.ID, hist.Key, e.membro.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	v := jsonOf[historiaJSON](t, e.mem("GET", "/api/cards/"+hist.Key+"/story", nil))
	if !strings.Contains(v.Markdown, " · tipo: história · pontos: 3 · prioridade: média · épico: Checkout · sprint: "+sp.Name+"\n") ||
		strings.Contains(v.Markdown, "## Cards de implementação") || v.Package != v.Markdown {
		t.Fatalf("markdown = %s", v.Markdown)
	}
}
