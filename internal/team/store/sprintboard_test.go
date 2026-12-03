package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

const staleTeste = 10 * time.Minute

func adminDe(m Member) scrum.Member  { return scrum.Member{ID: m.ID, Role: "admin"} }
func membroDe(m Member) scrum.Member { return scrum.Member{ID: m.ID, Role: "membro"} }

// vistoEm grava a última notícia do dispositivo.
func vistoEm(t *testing.T, s *Store, d Device, at time.Time) {
	t.Helper()
	if _, err := s.DB.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ?`, fmtTime(at), d.ID); err != nil {
		t.Fatal(err)
	}
}

// sessao monta uma sessão do retrato com o custo dado (nil = não compartilhado).
func sessao(agent string, at time.Time, custo *float64) syncproto.Session {
	return syncproto.Session{Agent: agent, Model: "m", StartedAt: at, CostUSD: custo}
}

// implComCusto sobe um card do dispositivo com custo e sessões e o liga ao item hist.
func implComCusto(t *testing.T, s *Store, d Device, m Member, p Project, hist Card, id int64, col domain.Column, custo *float64, sess ...syncproto.Session) Card {
	t.Helper()
	snap := retrato(p, col)
	snap.Dev.CostUSD = custo
	snap.Dev.Sessions = sess
	c := envia(t, s, d, m, id, snap, t0.Add(time.Hour))
	if _, err := s.LinkStory(c.Key, hist.Key, m.ID, "web", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return c
}

func porChave(b *SprintBoard) map[string]SprintBoardItem {
	out := map[string]SprintBoardItem{}
	for _, it := range b.Items {
		out[it.Key] = it
	}
	return out
}

func quadro(t *testing.T, s *Store, me scrum.Member, now time.Time) *SprintBoard {
	t.Helper()
	b, err := s.SprintBoard(me, scrum.Can, now, staleTeste)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil {
		t.Fatal("sem board")
	}
	return b
}

func TestSprintBoard_SemAtivo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	planejar(t, s, m)
	b, err := s.SprintBoard(adminDe(m), scrum.Can, t0, staleTeste)
	if err != nil || b != nil {
		t.Fatalf("board = %+v, %v", b, err)
	}
}

func TestSprintBoard_ResumoEColunas(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	aceito, revisao, semPts := itemPts(t, s, m, fp(3)), itemPts(t, s, m, fp(5)), itemPts(t, s, m, nil)
	cancelado := itemPts(t, s, m, fp(13))
	sp := ativo(t, s, m, t0, aceito, revisao, semPts, cancelado)
	// Dado antigo: cancelado com a linha ainda aberta não entra no board.
	if _, err := s.DB.Exec(`UPDATE cards SET canceled_at = ? WHERE id = ?`, fmtTime(t0), cancelado.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(aceito.Key, m.ID, "web", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	implDe(t, s, d, m, p, revisao, 1, domain.Revisao, t0.Add(30*time.Minute))
	planejado := planejar(t, s, m)
	ep := webCard(t, s, m, p, "Checkout", "epico")
	if _, err := s.DB.Exec(`UPDATE cards SET epic_color = 'azul' WHERE id = ?`, ep.ID); err != nil {
		t.Fatal(err)
	}
	noEpico(t, s, m, revisao.Key, &ep.ID)

	b := quadro(t, s, adminDe(m), t0.Add(2*time.Hour))
	if b.Sprint.ID != sp.ID || b.TeamName == "" || b.Planned == nil || b.Planned.Number != planejado.Number {
		t.Fatalf("board = %+v", b)
	}
	if b.Summary.AcceptedPoints != 3 || b.Summary.ScopePoints != 8 || b.Summary.ReviewPoints != 5 || b.Summary.Unestimated != 1 {
		t.Fatalf("resumo = %+v", b.Summary)
	}
	if len(b.Items) != 3 || b.Items[0].Key != aceito.Key || b.Items[1].Key != revisao.Key || b.Items[2].Key != semPts.Key {
		t.Fatalf("itens = %+v", b.Items)
	}
	it := porChave(b)
	if it[aceito.Key].State != scrum.StateConcluido || it[aceito.Key].Signal.Kind != "aceito" {
		t.Fatalf("aceito = %+v", it[aceito.Key])
	}
	if it[revisao.Key].State != scrum.StateRevisao || it[revisao.Key].Signal.Kind != "aguardando_aceite" {
		t.Fatalf("revisão = %+v", it[revisao.Key])
	}
	if r := it[revisao.Key]; r.EpicKey != ep.Key || r.EpicTitle != "Checkout" || r.EpicColor != "azul" {
		t.Fatalf("épico = %q %q %q", r.EpicKey, r.EpicTitle, r.EpicColor)
	}
	if r := it[aceito.Key]; r.EpicKey != "" || r.EpicTitle != "" || r.EpicColor != "" {
		t.Fatalf("sem épico = %+v", r)
	}
	if it[semPts.Key].State != scrum.StateAFazer || it[semPts.Key].Signal.Kind != "aberto" || it[semPts.Key].Points != nil {
		t.Fatalf("sem pontos = %+v", it[semPts.Key])
	}
	// t0 é quinta, 19 nov; o sprint de 14 dias vai até 2 dez (quarta): 9 dias úteis depois de hoje.
	if b.Days != 9 || b.DaysKind != "faltam" {
		t.Fatalf("dias = %d %s", b.Days, b.DaysKind)
	}
	if b.Attention.ProductQuestions != 0 || b.Attention.StaleCards != 0 || b.Attention.StaleMax != nil {
		t.Fatalf("atenção = %+v", b.Attention)
	}

	// Hoje é no fuso do time: 01:00 UTC de 20 nov ainda é 19 nov em São Paulo.
	cfg, err := s.TeamConfig()
	if err != nil {
		t.Fatal(err)
	}
	madrugada := time.Date(2026, 11, 20, 1, 0, 0, 0, time.UTC)
	cfg.Timezone = "UTC"
	if err := s.SetTeamConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if b := quadro(t, s, adminDe(m), madrugada); b.Days != 8 {
		t.Fatalf("dias em UTC = %d", b.Days)
	}
	cfg.Timezone = "America/Sao_Paulo"
	if err := s.SetTeamConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if b := quadro(t, s, adminDe(m), madrugada); b.Days != 9 || b.DaysKind != "faltam" {
		t.Fatalf("dias no fuso = %d %s", b.Days, b.DaysKind)
	}
}

func TestSprintBoard_Atencao(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d1, d2 := dispositivo(t, s, m, "a"), dispositivo(t, s, m, "b")
	h1, h2 := itemPts(t, s, m, fp(1)), itemPts(t, s, m, fp(2))
	ativo(t, s, m, t0, h1, h2)
	c1 := implDe(t, s, d1, m, p, h1, 1, domain.EmAndamento, t0)
	c2 := implDe(t, s, d2, m, p, h2, 1, domain.EmAndamento, t0)
	now := t0.Add(5 * time.Hour)
	vistoEm(t, s, d1, now.Add(-time.Minute))
	vistoEm(t, s, d2, now.Add(-3*time.Hour))
	if _, err := s.AddQuestion(c1.ID, m.ID, "qual cor?", "web", "dev", "product", t0); err != nil {
		t.Fatal(err)
	}
	// Pergunta ao dev e pergunta respondida não contam.
	if _, err := s.AddQuestion(c2.ID, m.ID, "e o teste?", "web", "product", "dev", t0); err != nil {
		t.Fatal(err)
	}
	q, err := s.AddQuestion(h2.ID, m.ID, "já foi?", "web", "dev", "product", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerQuestion(q.ID, m.ID, "sim", "web", t0); err != nil {
		t.Fatal(err)
	}

	b := quadro(t, s, adminDe(m), now)
	if b.Attention.ProductQuestions != 1 || b.Attention.StaleCards != 1 ||
		b.Attention.StaleMax == nil || *b.Attention.StaleMax != 3*time.Hour {
		t.Fatalf("atenção = %+v", b.Attention)
	}
	raw, err := json.Marshal(b.Attention)
	if err != nil || !strings.Contains(string(raw), `"stale_max_s":10800`) {
		t.Fatalf("json da atenção = %s, %v", raw, err)
	}
	var volta SprintAttention
	if err := json.Unmarshal(raw, &volta); err != nil || volta.StaleMax == nil || *volta.StaleMax != 3*time.Hour ||
		volta.StaleCards != 1 || volta.ProductQuestions != 1 {
		t.Fatalf("ida e volta = %+v, %v", volta, err)
	}
	it := porChave(b)
	if it[h1.Key].ProductQuestions != 1 || it[h2.Key].ProductQuestions != 0 {
		t.Fatalf("perguntas = %d %d", it[h1.Key].ProductQuestions, it[h2.Key].ProductQuestions)
	}
	if it[h2.Key].Signal.Kind != "sem_noticia" || it[h2.Key].Signal.LocalKey != c2.LocalKey {
		t.Fatalf("sinal h2 = %+v", it[h2.Key].Signal)
	}
	if it[h1.Key].State != scrum.StateEmAndamento || it[h2.Key].State != scrum.StateEmAndamento {
		t.Fatalf("estados = %s %s", it[h1.Key].State, it[h2.Key].State)
	}
}

func TestSprintBoard_CustoDoItemRestrito(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	beto, err := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	da, db := dispositivo(t, s, ana, "a"), dispositivo(t, s, beto, "b")
	misto, soBeto, semCard := itemPts(t, s, ana, fp(1)), itemPts(t, s, ana, fp(1)), itemPts(t, s, ana, fp(1))
	ativo(t, s, ana, t0, misto, soBeto, semCard)
	at := t0.Add(time.Hour)
	implComCusto(t, s, da, ana, p, misto, 1, domain.EmAndamento, fp(2), sessao("claude", at, fp(2)))
	implComCusto(t, s, db, beto, p, misto, 1, domain.EmAndamento, fp(3), sessao("codex", at.Add(time.Minute), fp(3)))
	implComCusto(t, s, db, beto, p, soBeto, 2, domain.EmAndamento, nil, sessao("kiro", at, fp(1.5)), sessao("kiro", at, nil))
	now := t0.Add(3 * time.Hour)

	b := quadro(t, s, membroDe(beto), now)
	it := porChave(b)
	if c := it[misto.Key].Cost; c.USD != nil || !c.Restricted || c.Partial {
		t.Fatalf("misto para o Beto = %+v", c)
	}
	// O card do Beto não compartilhou o custo total: soma 0, parcial, visível a ele.
	if c := it[soBeto.Key].Cost; c.USD == nil || *c.USD != 0 || c.Restricted || !c.Partial {
		t.Fatalf("só do Beto = %+v", c)
	}
	if c := it[semCard.Key].Cost; c.USD == nil || *c.USD != 0 || c.Restricted || c.Partial {
		t.Fatalf("sem card = %+v", c)
	}
	if it[misto.Key].Agent != "codex" || it[soBeto.Key].Agent != "kiro" || it[semCard.Key].Agent != "" {
		t.Fatalf("agentes = %q %q %q", it[misto.Key].Agent, it[soBeto.Key].Agent, it[semCard.Key].Agent)
	}
	if c := b.Summary.Cost; c.USD == nil || *c.USD != 6.5 || c.Restricted || b.Summary.UnsharedSessions != 1 {
		t.Fatalf("total para o Beto = %+v, sem custo %d", c, b.Summary.UnsharedSessions)
	}

	b = quadro(t, s, adminDe(ana), now)
	it = porChave(b)
	if c := it[misto.Key].Cost; c.USD == nil || *c.USD != 5 || c.Restricted || c.Partial {
		t.Fatalf("misto para a Ana = %+v", c)
	}
	if c := b.Summary.Cost; c.USD == nil || *c.USD != 6.5 || c.Restricted {
		t.Fatalf("total para a Ana = %+v", c)
	}
}

func TestSprintBoard_CustoDoSprintSoNaJanela(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	h, saiu := itemPts(t, s, m, fp(1)), itemPts(t, s, m, fp(1))
	sp := ativo(t, s, m, t0, h, saiu)
	budget := 300.0
	if _, err := s.DB.Exec(`UPDATE sprints SET ai_budget_usd = ? WHERE id = ?`, budget, sp.ID); err != nil {
		t.Fatal(err)
	}
	implComCusto(t, s, d, m, p, h, 1, domain.EmAndamento, fp(12),
		sessao("claude", t0.Add(-time.Hour), fp(10)), // antes do started_at
		sessao("claude", t0.Add(time.Hour), fp(2)),
		sessao("claude", t0.Add(90*time.Minute), nil),
		sessao("claude", t0.Add(10*time.Hour), fp(100))) // depois de agora
	implComCusto(t, s, d, m, p, saiu, 2, domain.EmAndamento, fp(4), sessao("codex", t0.Add(time.Hour), fp(4)))
	// O item que saiu e voltou tem duas linhas em sprint_items: conta uma vez.
	if err := s.RemoveSprintItem(sp.ID, saiu.Key, m.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSprintItem(sp.ID, saiu.Key, m.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSprintItem(sp.ID, saiu.Key, m.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}

	b := quadro(t, s, adminDe(m), t0.Add(3*time.Hour))
	if c := b.Summary.Cost; c.USD == nil || *c.USD != 6 || c.Restricted || b.Summary.UnsharedSessions != 1 {
		t.Fatalf("custo do sprint = %+v, sem custo %d", c, b.Summary.UnsharedSessions)
	}
	if b.Summary.BudgetUSD == nil || *b.Summary.BudgetUSD != budget {
		t.Fatalf("orçamento = %v", b.Summary.BudgetUSD)
	}
	if len(b.Items) != 1 || b.Items[0].Key != h.Key {
		t.Fatalf("itens = %+v", b.Items)
	}
}
