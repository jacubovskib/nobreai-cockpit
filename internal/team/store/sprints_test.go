package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func planejar(t *testing.T, s *Store, m Member) Sprint {
	t.Helper()
	sp, err := s.PlanSprint(SprintInput{Goal: "meta"}, m.ID, t0)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

// itemPts cria um item com os pontos dados (nil = sem estimativa).
func itemPts(t *testing.T, s *Store, m Member, pts *float64) Card {
	t.Helper()
	c := item(t, s, m)
	if pts != nil {
		if _, err := s.DB.Exec(`UPDATE cards SET points = ? WHERE id = ?`, *pts, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func wantMsg(t *testing.T, err, kind error, msg string) {
	t.Helper()
	if !errors.Is(err, kind) || !strings.Contains(err.Error(), msg) {
		t.Fatalf("erro = %v, quer %v com %q", err, kind, msg)
	}
}

func TestPlanSprint_NumeroENome(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a := planejar(t, s, m)
	if a.Number != 1 || a.Name != "Sprint 1" || a.State != "planejado" || a.Goal != "meta" || a.CreatedBy != m.ID {
		t.Fatalf("sprint = %+v", a)
	}
	if _, err := s.StartSprint(a.ID, t0, time.UTC, 14); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE sprints SET state = 'encerrado' WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}
	if b := planejar(t, s, m); b.Number != 2 || b.Name != "Sprint 2" {
		t.Fatalf("sprint = %+v", b)
	}
	if todos, _ := s.Sprints(""); len(todos) != 2 || todos[0].Number != 1 {
		t.Fatalf("todos = %+v", todos)
	}
	if pl, _ := s.Sprints("planejado"); len(pl) != 1 || pl[0].Number != 2 {
		t.Fatalf("planejados = %+v", pl)
	}
}

func TestPlanSprint_SoUmPlanejado(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	planejar(t, s, m)
	_, err := s.PlanSprint(SprintInput{}, m.ID, t0)
	wantMsg(t, err, ErrConflict, "já existe um sprint planejado")
}

func TestPatchSprint_ScrumMasterRemovido(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	n, _ := s.CreateMember("b@x.com", "B", "membro", "h", t0)
	if _, err := s.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, fmtTime(t0), n.ID); err != nil {
		t.Fatal(err)
	}
	sm := &n.ID
	_, err := s.PatchSprint(sp.ID, SprintPatch{ScrumMasterID: &sm})
	wantMsg(t, err, ErrInvalid, "esse membro foi removido e não pode ser Scrum Master")
	nome, bud := "Foco", fp(5)
	out, err := s.PatchSprint(sp.ID, SprintPatch{Name: &nome, ScrumMasterID: &[]*int64{&m.ID}[0], AIBudgetUSD: &bud})
	if err != nil || out.Name != "Foco" || *out.ScrumMasterID != m.ID || *out.AIBudgetUSD != 5 {
		t.Fatalf("patch = %+v %v", out, err)
	}
	var nilSM *int64
	out, _ = s.PatchSprint(sp.ID, SprintPatch{ScrumMasterID: &nilSM})
	if out.ScrumMasterID != nil || out.Name != "Foco" {
		t.Fatalf("limpar = %+v", out)
	}
}

func TestStartSprint_CongelaComprometido(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	for _, p := range []*float64{fp(3), fp(5), nil} {
		c := itemPts(t, s, m, p)
		if err := s.PutSprintItem(sp.ID, c.Key, m.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.StartSprint(sp.ID, t0, time.UTC, 14)
	if err != nil {
		t.Fatal(err)
	}
	if out.State != "ativo" || *out.CommittedPoints != 8 || *out.CommittedUnestimated != 1 || out.StartedAt == nil {
		t.Fatalf("sprint = %+v", out)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM sprint_items WHERE sprint_id = ? AND committed = 1`, sp.ID).Scan(&n)
	if n != 3 {
		t.Fatalf("linhas committed = %d", n)
	}
}

func TestStartSprint_SemItens(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	out, err := s.StartSprint(sp.ID, t0, time.UTC, 14)
	if err != nil || *out.CommittedPoints != 0 || *out.CommittedUnestimated != 0 {
		t.Fatalf("sprint = %+v %v", out, err)
	}
	_, err = s.StartSprint(sp.ID, t0, time.UTC, 14)
	wantMsg(t, err, ErrConflict, "só um sprint planejado pode ser iniciado")
}

func TestStartSprint_DatasNoFusoDoTime(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skip("sem tzdata:", err)
	}
	out, err := s.StartSprint(sp.ID, time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC), loc, 14)
	if err != nil {
		t.Fatal(err)
	}
	if out.StartDate != "2026-11-30" || out.EndDate != "2026-12-13" {
		t.Fatalf("datas = %s %s", out.StartDate, out.EndDate)
	}
}

func TestStartSprint_RecusaComAtivo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a := planejar(t, s, m)
	if _, err := s.StartSprint(a.ID, t0, time.UTC, 14); err != nil {
		t.Fatal(err)
	}
	b := planejar(t, s, m)
	_, err := s.StartSprint(b.ID, t0, time.UTC, 14)
	wantMsg(t, err, ErrConflict, "encerre o Sprint 1 antes")
}

func TestPlanejadoSemData(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	if sp.StartDate != "" || sp.EndDate != "" || sp.StartedAt != nil || sp.CommittedPoints != nil {
		t.Fatalf("planejado = %+v", sp)
	}
	got, _ := s.Sprints("planejado")
	if got[0].StartDate != "" || got[0].EndDate != "" {
		t.Fatalf("lido = %+v", got[0])
	}
}

func TestPutSprintItem_SoItemAberto(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	sp := planejar(t, s, m)
	avulso := item(t, s, m)
	s.DB.Exec(`UPDATE cards SET backlog_at = NULL, backlog_by = NULL, backlog_rank = NULL WHERE id = ?`, avulso.ID)
	epico, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "E", Type: "epico"}, m.ID, "web", t0)
	cancelado := item(t, s, m)
	s.DB.Exec(`UPDATE cards SET canceled_at = ? WHERE id = ?`, fmtTime(t0), cancelado.ID)
	aceito := item(t, s, m)
	s.DB.Exec(`UPDATE cards SET accepted_at = ? WHERE id = ?`, fmtTime(t0), aceito.ID)
	for _, c := range []Card{avulso, epico, cancelado, aceito} {
		err := s.PutSprintItem(sp.ID, c.Key, m.ID, "web", t0)
		wantMsg(t, err, ErrInvalid, "só itens abertos entram num sprint")
	}
	ok := item(t, s, m)
	if err := s.PutSprintItem(sp.ID, ok.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	chs, _ := s.Changes(ok.ID)
	if len(chs) != 1 || chs[0].Field != "sprint" || chs[0].New != "1" || chs[0].Origin != "web" {
		t.Fatalf("mudanças = %+v", chs)
	}
	// Outro sprint planejado não existe ao mesmo tempo; o item fica no primeiro.
	wantMsg(t, s.PutSprintItem(sp.ID, ok.Key, m.ID, "web", t0), ErrConflict, "o item já está no Sprint 1")
	if err := s.PutSprintItem(999, ok.Key, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sprint inexistente: %v", err)
	}
}

func TestRemoveSprintItem_VoltaAoTopo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	a, b, c := item(t, s, m), item(t, s, m), item(t, s, m)
	if err := s.PutSprintItem(sp.ID, b.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	if err := s.RemoveSprintItem(sp.ID, b.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Card(b.Key)
	if got.BacklogRank == nil || *got.BacklogRank != *a.BacklogRank-1 {
		t.Fatalf("rank = %v, a = %v c = %v", got.BacklogRank, *a.BacklogRank, *c.BacklogRank)
	}
	var reason string
	var by int64
	var rem string
	s.DB.QueryRow(`SELECT removed_reason, removed_by, removed_at FROM sprint_items WHERE card_id = ?`, b.ID).Scan(&reason, &by, &rem)
	if reason != "backlog" || by != m.ID || rem != fmtTime(at) {
		t.Fatalf("linha = %s %d %s", reason, by, rem)
	}
	chs, _ := s.Changes(b.ID)
	if len(chs) != 2 || chs[1].Old != "1" || chs[1].New != "" || chs[1].Field != "sprint" {
		t.Fatalf("mudanças = %+v", chs)
	}
	if err := s.RemoveSprintItem(sp.ID, b.Key, m.ID, "web", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tirar de novo: %v", err)
	}
	// Pode voltar ao sprint depois de tirado.
	if err := s.PutSprintItem(sp.ID, b.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
}

func TestCancel_ItemNoSprintSaiDoEscopo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	tres, cinco := 3.0, 5.0
	a, b := itemPts(t, s, m, &tres), itemPts(t, s, m, &cinco)
	for _, c := range []Card{a, b} {
		if err := s.PutSprintItem(sp.ID, c.Key, m.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	at := t0.Add(time.Hour)
	if _, err := s.Cancel(b.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	var reason, rem string
	var by int64
	s.DB.QueryRow(`SELECT removed_reason, removed_by, removed_at FROM sprint_items WHERE card_id = ?`, b.ID).Scan(&reason, &by, &rem)
	if reason != "cancelado" || by != m.ID || rem != fmtTime(at) {
		t.Fatalf("linha = %q %d %q", reason, by, rem)
	}
	chs, _ := s.Changes(b.ID)
	achou := false
	for _, ch := range chs {
		achou = achou || (ch.Field == "sprint" && ch.Old == "1" && ch.New == "" && ch.Origin == "web")
	}
	if !achou {
		t.Fatalf("mudanças = %+v", chs)
	}
	got, err := s.StartSprint(sp.ID, at, time.UTC, 14)
	if err != nil {
		t.Fatal(err)
	}
	if got.CommittedPoints == nil || *got.CommittedPoints != 3 {
		t.Fatalf("comprometido = %v", got.CommittedPoints)
	}
}

func TestStartSprint_IgnoraCancelado(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	tres := 3.0
	a, b := itemPts(t, s, m, &tres), itemPts(t, s, m, nil)
	for _, c := range []Card{a, b} {
		if err := s.PutSprintItem(sp.ID, c.Key, m.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	// Linha aberta de um item cancelado por fora do Cancel (dado antigo).
	s.DB.Exec(`UPDATE cards SET canceled_at = ? WHERE id = ?`, fmtTime(t0), b.ID)
	got, err := s.StartSprint(sp.ID, t0, time.UTC, 14)
	if err != nil {
		t.Fatal(err)
	}
	if got.CommittedPoints == nil || *got.CommittedPoints != 3 || got.CommittedUnestimated == nil || *got.CommittedUnestimated != 0 {
		t.Fatalf("sprint = %+v", got)
	}
}

// ativo planeja o sprint, põe os itens e o inicia em at.
func ativo(t *testing.T, s *Store, m Member, at time.Time, cs ...Card) Sprint {
	t.Helper()
	sp := planejar(t, s, m)
	for _, c := range cs {
		if err := s.PutSprintItem(sp.ID, c.Key, m.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	sp, err := s.StartSprint(sp.ID, at, time.UTC, 14)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

type linhaSprint struct {
	sprintID    int64
	removedAt   string
	reason      string
	carriedFrom int64
}

// linhas devolve as linhas de sprint_items do card, na ordem de criação.
func linhas(t *testing.T, s *Store, cardID int64) []linhaSprint {
	t.Helper()
	rows, err := s.DB.Query(`SELECT sprint_id, COALESCE(removed_at, ''), removed_reason, COALESCE(carried_from, 0)
 FROM sprint_items WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []linhaSprint
	for rows.Next() {
		var l linhaSprint
		if err := rows.Scan(&l.sprintID, &l.removedAt, &l.reason, &l.carriedFrom); err != nil {
			t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

// mudancasSprint filtra as mudanças "sprint" do card.
func mudancasSprint(t *testing.T, s *Store, cardID int64) []Change {
	t.Helper()
	chs, err := s.Changes(cardID)
	if err != nil {
		t.Fatal(err)
	}
	var out []Change
	for _, ch := range chs {
		if ch.Field == "sprint" {
			out = append(out, ch)
		}
	}
	return out
}

func TestCloseSprint_FechaTodasAsLinhas(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	fora := item(t, s, m)
	aceito, levado, volta, cancelado := item(t, s, m), item(t, s, m), item(t, s, m), item(t, s, m)
	t1 := t0.Add(time.Hour)
	sp := ativo(t, s, m, t1, aceito, levado, volta, cancelado)
	if _, err := s.Accept(aceito.Key, m.ID, "web", t1.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	tc := t1.Add(2 * time.Minute)
	if _, err := s.Cancel(cancelado.Key, m.ID, "web", tc); err != nil {
		t.Fatal(err)
	}
	at := t1.Add(time.Hour)
	closed, next, err := s.CloseSprint(sp.ID, map[string]CloseChoice{volta.Key: "backlog"}, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if closed.State != "encerrado" || closed.EndedAt == nil || !closed.EndedAt.Equal(at) {
		t.Fatalf("encerrado = %+v", closed)
	}
	if next.State != "planejado" || next.Number != 2 {
		t.Fatalf("próximo = %+v", next)
	}
	want := map[int64][]linhaSprint{
		aceito.ID:    {{sp.ID, fmtTime(at), "entregue", 0}},
		levado.ID:    {{sp.ID, fmtTime(at), "levado", 0}, {next.ID, "", "", sp.ID}},
		volta.ID:     {{sp.ID, fmtTime(at), "backlog", 0}},
		cancelado.ID: {{sp.ID, fmtTime(tc), "cancelado", 0}},
	}
	for id, w := range want {
		got := linhas(t, s, id)
		if len(got) != len(w) {
			t.Fatalf("card %d: linhas = %+v, quer %+v", id, got, w)
		}
		for i := range w {
			if got[i] != w[i] {
				t.Fatalf("card %d: linhas = %+v, quer %+v", id, got, w)
			}
		}
	}
	// O que voltou ao backlog vai para o topo, como no RemoveSprintItem.
	got, _ := s.Card(volta.Key)
	if got.BacklogRank == nil || *got.BacklogRank >= *fora.BacklogRank {
		t.Fatalf("rank = %v, fora = %v", got.BacklogRank, *fora.BacklogRank)
	}
	// card_changes "sprint": levado vai de 1 a 2; o do backlog, de 1 a "".
	if chs := mudancasSprint(t, s, levado.ID); len(chs) != 2 || chs[1].Old != "1" || chs[1].New != "2" ||
		chs[1].Origin != "web" || !chs[1].At.Equal(at) || chs[1].MemberID != m.ID {
		t.Fatalf("levado: %+v", chs)
	}
	if chs := mudancasSprint(t, s, volta.ID); len(chs) != 2 || chs[1].Old != "1" || chs[1].New != "" {
		t.Fatalf("backlog: %+v", chs)
	}
	if chs := mudancasSprint(t, s, aceito.ID); len(chs) != 1 {
		t.Fatalf("aceito não muda de sprint: %+v", chs)
	}
	if chs := mudancasSprint(t, s, cancelado.ID); len(chs) != 2 || !chs[1].At.Equal(tc) {
		t.Fatalf("cancelado: %+v", chs)
	}
}

func TestCloseSprint_ChaveInvalida(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	aceito, aberto, fora := item(t, s, m), item(t, s, m), item(t, s, m)
	sp := ativo(t, s, m, t0, aceito, aberto)
	if _, err := s.Accept(aceito.Key, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	for _, items := range []map[string]CloseChoice{
		{aceito.Key: "next"},
		{fora.Key: "backlog"},
		{"NAO-1": "next"},
		{aberto.Key: "talvez"},
	} {
		_, _, err := s.CloseSprint(sp.ID, items, m.ID, "web", at)
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v: erro = %v", items, err)
		}
	}
	if got, _ := s.Sprints("ativo"); len(got) != 1 {
		t.Fatalf("o sprint deveria seguir ativo: %+v", got)
	}
}

func TestCloseSprint_CriaPlanejadoELeva(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a := item(t, s, m)
	sp := ativo(t, s, m, t0, a)
	at := t0.Add(time.Hour)
	_, next, err := s.CloseSprint(sp.ID, nil, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if next.Number != 2 || next.Name != "Sprint 2" || next.State != "planejado" || next.StartDate != "" ||
		next.CreatedBy != m.ID || !next.CreatedAt.Equal(at) {
		t.Fatalf("próximo = %+v", next)
	}
	got := linhas(t, s, a.ID)
	if len(got) != 2 || got[1] != (linhaSprint{next.ID, "", "", sp.ID}) {
		t.Fatalf("linhas = %+v", got)
	}
}

func TestCloseSprint_UsaPlanejadoExistente(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a, b := item(t, s, m), item(t, s, m)
	sp := ativo(t, s, m, t0, a)
	pl := planejar(t, s, m)
	if err := s.PutSprintItem(pl.ID, b.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	_, next, err := s.CloseSprint(sp.ID, nil, m.ID, "web", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != pl.ID {
		t.Fatalf("próximo = %+v, quer o planejado %d", next, pl.ID)
	}
	if todos, _ := s.Sprints(""); len(todos) != 2 {
		t.Fatalf("sprints = %+v", todos)
	}
	if got := linhas(t, s, a.ID); len(got) != 2 || got[1].sprintID != pl.ID || got[1].carriedFrom != sp.ID {
		t.Fatalf("linhas = %+v", got)
	}
}

func TestCloseSprint_DeliveredPointsNaHoraDoAceite(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a, b := item(t, s, m), item(t, s, m)
	tres, oito := 3.0, 8.0
	for _, x := range []struct {
		c   Card
		pts *float64
	}{{a, &tres}, {b, &oito}} {
		p := x.pts
		if _, _, err := s.PatchCard(x.c.Key, CardPatch{Points: &p}, m.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	t1 := t0.Add(time.Hour)
	sp := ativo(t, s, m, t1, a, b)
	if _, err := s.Accept(a.Key, m.ID, "web", t1.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	cinco := 5.0
	p := &cinco
	if _, _, err := s.PatchCard(a.Key, CardPatch{Points: &p}, m.ID, "web", t1.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	closed, _, err := s.CloseSprint(sp.ID, nil, m.ID, "web", t1.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if closed.DeliveredPoints == nil || *closed.DeliveredPoints != 3 {
		t.Fatalf("entregue = %v", closed.DeliveredPoints)
	}
}

func TestCloseSprint_SemAceiteEntregaZero(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := ativo(t, s, m, t0)
	closed, _, err := s.CloseSprint(sp.ID, nil, m.ID, "web", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if closed.DeliveredPoints == nil || *closed.DeliveredPoints != 0 {
		t.Fatalf("entregue = %v", closed.DeliveredPoints)
	}
}

func TestCloseSprint_SoAtivo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	pl := planejar(t, s, m)
	_, _, err := s.CloseSprint(pl.ID, nil, m.ID, "web", t0)
	wantMsg(t, err, ErrConflict, "só o sprint ativo pode ser encerrado")
	if _, _, err := s.CloseSprint(999, nil, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestCloseSprint_DuasVezes409(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a := item(t, s, m)
	sp := ativo(t, s, m, t0, a)
	at := t0.Add(time.Hour)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, _, err := s.CloseSprint(sp.ID, nil, m.ID, "web", at)
			errs <- err
		}()
	}
	var ok, conflito int
	for range 2 {
		err := <-errs
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrConflict) && strings.Contains(err.Error(), "só o sprint ativo pode ser encerrado"):
			conflito++
		default:
			t.Fatalf("erro = %v", err)
		}
	}
	if ok != 1 || conflito != 1 {
		t.Fatalf("ok = %d, conflito = %d", ok, conflito)
	}
	if pl, _ := s.Sprints("planejado"); len(pl) != 1 {
		t.Fatalf("planejados = %+v", pl)
	}
	if got := linhas(t, s, a.ID); len(got) != 2 {
		t.Fatalf("linhas = %+v", got)
	}
	_, _, err := s.CloseSprint(sp.ID, nil, m.ID, "web", at)
	wantMsg(t, err, ErrConflict, "só o sprint ativo pode ser encerrado")
}

func TestSprintItem_OrigemGravada(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	sp := planejar(t, s, m)
	a, b := item(t, s, m), item(t, s, m)
	if err := s.MoveItem(Move{Key: a.Key, SprintID: &sp.ID}, m.ID, "mcp", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveItem(Move{Key: a.Key}, m.ID, "mcp", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSprintItem(sp.ID, b.Key, m.ID, "mcp", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSprintItem(sp.ID, b.Key, m.ID, "mcp", t0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Card{a, b} {
		chs := mudancasSprint(t, s, c.ID)
		if len(chs) != 2 || chs[0].Origin != "mcp" || chs[1].Origin != "mcp" {
			t.Fatalf("%s: mudanças = %+v", c.Key, chs)
		}
	}
}

func TestCloseSprint_BacklogMantemOrdem(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	fora, a, b := item(t, s, m), item(t, s, m), item(t, s, m)
	sp := ativo(t, s, m, t0, a, b)
	if _, _, err := s.CloseSprint(sp.ID, map[string]CloseChoice{a.Key: "backlog", b.Key: "backlog"}, m.ID, "web", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	ga, _ := s.Card(a.Key)
	gb, _ := s.Card(b.Key)
	if !(*ga.BacklogRank < *gb.BacklogRank && *gb.BacklogRank < *fora.BacklogRank) {
		t.Fatalf("ranks a=%v b=%v fora=%v", *ga.BacklogRank, *gb.BacklogRank, *fora.BacklogRank)
	}
}

func TestCloseSprint_CanceladoComLinhaAberta(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a := item(t, s, m)
	sp := ativo(t, s, m, t0, a)
	// Dado antigo: cancelado por fora do Cancel, com a linha ainda aberta.
	s.DB.Exec(`UPDATE cards SET canceled_at = ? WHERE id = ?`, fmtTime(t0), a.ID)
	at := t0.Add(time.Hour)
	if _, _, err := s.CloseSprint(sp.ID, map[string]CloseChoice{a.Key: "next"}, m.ID, "web", at); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cancelado no mapa: %v", err)
	}
	if _, _, err := s.CloseSprint(sp.ID, nil, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	if got := linhas(t, s, a.ID); len(got) != 1 || got[0] != (linhaSprint{sp.ID, fmtTime(at), "cancelado", 0}) {
		t.Fatalf("linhas = %+v", got)
	}
}
