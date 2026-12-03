package api

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// O sprint inteiro, do Iniciar ao Encerrar, só pela API e pelos retratos do
// dispositivo do Beto. O relógio anda em minutos a partir do Now do env, e as
// horas locais do retrato ficam antes da chegada, para provar que o servidor
// guarda a hora local e não a de chegada.
func TestFatia2_SprintDoIniciarAoEncerrar(t *testing.T) {
	agora := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	t0 := agora
	e := novoEnvDeps(t, func(d *Deps) { d.Now = func() time.Time { return agora } })
	em := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }

	// 1. Itens A (3 pts) e B (5 pts), com critério e projeto; planeja, move e inicia.
	criar := func(title string, pts float64, crit string) store.Card {
		t.Helper()
		rr := e.mem("POST", "/api/cards", map[string]any{"title": title, "goal": "Como dev, quero " + title, "type": "historia",
			"criteria": []string{crit}, "points": pts, "project_id": e.proj.ID})
		if rr.Code != 201 {
			t.Fatalf("criar %s: %d %s", title, rr.Code, rr.Body)
		}
		return jsonOf[store.Card](t, rr)
	}
	a := criar("entrar com Google", 3, "volta logado")
	b := criar("sair", 5, "encerra a sessão")
	rr := e.mem("POST", "/api/sprints", map[string]any{"goal": "login"})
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

	// 2. O dispositivo do Beto envia o NAC-61 e depois o NAC-62.
	tk := e.pareia("nb")
	n := func(v int64) *int64 { return &v }
	plano := func() *syncproto.Plan {
		return &syncproto.Plan{Done: 1, Total: 4, Risk: "medio", Tasks: []syncproto.PlanTask{
			{N: 1, Title: "rota", Status: "concluida"}, {N: 2, Title: "tela", Status: "em_andamento"},
			{N: 3, Title: "teste", Status: "a_fazer"}, {N: 4, Title: "docs", Status: "a_fazer"}}}
	}
	retratoDe := func(local string, sessao time.Time) syncproto.Snapshot {
		s := retrato(e.proj.ID)
		s.LocalKey, s.Column, s.Live = local, domain.EmAndamento, true
		s.Dev.Plan = plano()
		s.Dev.Sessions = []syncproto.Session{{Agent: "claude", Model: "opus", StartedAt: sessao, DurationS: 240, ActiveS: n(180),
			Input: n(10), Output: n(20), CacheRead: n(5), CacheWrite: n(1)}}
		return s
	}
	push := func(localID int, s syncproto.Snapshot) string {
		t.Helper()
		rr := e.bearer("PUT", "/api/sync/v1/cards/"+strconv.Itoa(localID), tk.Token, s)
		if rr.Code != 200 {
			t.Fatalf("push %s: %d %s", s.LocalKey, rr.Code, rr.Body)
		}
		return jsonOf[syncproto.PushResult](t, rr).Key
	}
	agora = em(5)
	perguntaEm := em(4)
	s61 := retratoDe("NAC-61", em(1))
	s61.Questions = []syncproto.Question{{LocalID: 1, Text: "Google ou GitHub primeiro?", AddressedTo: "product", AskedAt: &perguntaEm}}
	k61 := push(61, s61)
	k62 := push(62, retratoDe("NAC-62", em(2)))

	// 3. A web liga o NAC-61 a A e o NAC-62 a B.
	agora = em(6)
	for k, item := range map[string]string{k61: a.Key, k62: b.Key} {
		if rr := e.mem("PATCH", "/api/cards/"+k, map[string]any{"story_key": item}); rr.Code != 200 {
			t.Fatalf("ligar %s a %s: %d %s", k, item, rr.Code, rr.Body)
		}
	}

	// 4. Board: A em andamento, ao vivo pelo NAC-61; 1 pergunta para produto; chave local gravada.
	board := func() store.SprintBoard {
		t.Helper()
		rr := e.mem("GET", "/api/sprint", nil)
		if rr.Code != 200 {
			t.Fatalf("sprint: %d %s", rr.Code, rr.Body)
		}
		return jsonOf[store.SprintBoard](t, rr)
	}
	itemDe := func(bd store.SprintBoard, key string) store.SprintBoardItem {
		t.Helper()
		for _, it := range bd.Items {
			if it.Key == key {
				return it
			}
		}
		t.Fatalf("%s fora do board: %+v", key, bd.Items)
		return store.SprintBoardItem{}
	}
	bd := board()
	ia := itemDe(bd, a.Key)
	if ia.State != scrum.StateEmAndamento || ia.Signal.Kind != "ao_vivo" || ia.Signal.LocalKey != "NAC-61" {
		t.Fatalf("A no board = %+v", ia)
	}
	if bd.Attention.ProductQuestions != 1 {
		t.Fatalf("atenção = %+v", bd.Attention)
	}
	detalhe := func(key string) detalheItem {
		t.Helper()
		rr := e.mem("GET", "/api/cards/"+key, nil)
		if rr.Code != 200 {
			t.Fatalf("detalhe %s: %d %s", key, rr.Code, rr.Body)
		}
		return jsonOf[detalheItem](t, rr)
	}
	if c := detalhe(k61).Card; c.LocalKey != "NAC-61" || c.StoryKey != a.Key {
		t.Fatalf("NAC-61 = local %q, história %q", c.LocalKey, c.StoryKey)
	}

	// 5. O NAC-61 vai para revisão com a hora local; A passa para revisão.
	agora = em(20)
	revisaoEm := em(18)
	s61.Column, s61.ColumnAt = domain.Revisao, &revisaoEm
	push(61, s61)
	if ia := itemDe(board(), a.Key); ia.State != scrum.StateRevisao {
		t.Fatalf("A depois da revisão = %+v", ia)
	}
	var coluna *store.Change
	for _, ch := range detalhe(k61).Changes {
		if ch.Field == "column" && ch.New == string(domain.Revisao) {
			coluna = &ch
		}
	}
	if coluna == nil || !coluna.At.Equal(revisaoEm) || coluna.Origin != "sync" {
		t.Fatalf("mudança de coluna = %+v", coluna)
	}

	// 6. A web marca o critério de A e aceita; o NAC-61 fica concluído.
	agora = em(25)
	da := detalhe(a.Key)
	if len(da.Criteria) != 1 {
		t.Fatalf("critérios de A = %+v", da.Criteria)
	}
	if rr := e.mem("POST", "/api/criteria/"+strconv.FormatInt(da.Criteria[0].ID, 10)+"/check", map[string]any{"checked": true}); rr.Code != 200 {
		t.Fatalf("marcar: %d %s", rr.Code, rr.Body)
	}
	if rr := e.mem("POST", "/api/cards/"+a.Key+"/accept", nil); rr.Code != 200 {
		t.Fatalf("aceitar: %d %s", rr.Code, rr.Body)
	}
	if c := detalhe(k61).Card; c.Column != domain.Concluido {
		t.Fatalf("NAC-61 depois do aceite = %s", c.Column)
	}

	// 7. A história de A: plano na atividade, tempo ativo e a pergunta com a hora local.
	rr = e.mem("GET", "/api/cards/"+a.Key+"/story", nil)
	if rr.Code != 200 {
		t.Fatalf("história: %d %s", rr.Code, rr.Body)
	}
	v := jsonOf[struct {
		State     scrum.State           `json:"state"`
		Activity  []store.ActivityEvent `json:"activity"`
		Questions []store.Question      `json:"questions"`
		Effort    struct {
			ActiveS *int64 `json:"active_s"`
		} `json:"effort"`
	}](t, rr)
	plan := false
	for _, ev := range v.Activity {
		if ev.Kind == "change" && ev.Field == "plan" && ev.New == "4 tarefas" && ev.LocalKey == "NAC-61" {
			plan = true
		}
	}
	if !plan {
		t.Fatalf("sem o plano na atividade: %+v", v.Activity)
	}
	if v.State != scrum.StateConcluido || v.Effort.ActiveS == nil || *v.Effort.ActiveS != 180 {
		t.Fatalf("história: estado %s, esforço ativo %v", v.State, v.Effort.ActiveS)
	}
	if len(v.Questions) != 1 || v.Questions[0].AddressedTo != "product" || v.Questions[0].AskedAt == nil || !v.Questions[0].AskedAt.Equal(perguntaEm) {
		t.Fatalf("perguntas = %+v", v.Questions)
	}

	// 8. A web encerra com B no próximo sprint.
	agora = em(30)
	rr = e.mem("POST", fmt.Sprintf("/api/sprints/%d/close", sprintID), map[string]any{"items": map[string]string{b.Key: "next"}})
	if rr.Code != 200 {
		t.Fatalf("encerrar: %d %s", rr.Code, rr.Body)
	}
	fim := jsonOf[map[string]store.Sprint](t, rr)
	closed, next := fim["closed"], fim["next"]
	if closed.ID != sprintID || closed.State != "encerrado" || closed.DeliveredPoints == nil || *closed.DeliveredPoints != 3 {
		t.Fatalf("encerrado = %+v", closed)
	}
	if next.Number != 2 || next.State != "planejado" {
		t.Fatalf("próximo = %+v", next)
	}
	bl := jsonOf[store.BacklogView](t, e.mem("GET", "/api/backlog", nil))
	if bl.Planned == nil || bl.Planned.Sprint.ID != next.ID || len(bl.Planned.Items) != 1 || bl.Planned.Items[0].Key != b.Key {
		t.Fatalf("planejado no backlog = %+v", bl.Planned)
	}
	// Nenhuma rota mostra as linhas do sprint: leitura direta, sem mudar nada.
	var carried int64
	if err := e.st.DB.QueryRow(`SELECT carried_from FROM sprint_items WHERE sprint_id = ? AND card_id = ?`, next.ID, b.ID).Scan(&carried); err != nil || carried != sprintID {
		t.Fatalf("carried_from de B = %d %v", carried, err)
	}
	var motivo string
	if err := e.st.DB.QueryRow(`SELECT removed_reason FROM sprint_items WHERE sprint_id = ? AND card_id = ?`, sprintID, a.ID).Scan(&motivo); err != nil || motivo != "entregue" {
		t.Fatalf("linha de A = %q %v", motivo, err)
	}
}
