package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// item cria um item sem projeto com os critérios dados.
func item(t *testing.T, s *Store, m Member, criteria ...string) Card {
	t.Helper()
	c, err := s.CreateCard(NewCard{Title: "Item", Type: "historia", Criteria: criteria}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCreateCard_ItemNasceNoFimDoBacklog(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	a, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", Type: "historia", Criteria: []string{"x", " y "}}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateCard(NewCard{Title: "B"}, m.ID, "web", t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !a.IsItem || !b.IsItem {
		t.Fatalf("deveriam ser itens: %+v %+v", a, b)
	}
	if a.BacklogRank == nil || *a.BacklogRank != 1 || b.BacklogRank == nil || *b.BacklogRank != 2 {
		t.Fatalf("ranks = %v %v", a.BacklogRank, b.BacklogRank)
	}
	if a.BacklogBy == nil || *a.BacklogBy != m.ID || a.BacklogAt == nil || !a.BacklogAt.Equal(t0) {
		t.Fatalf("backlog = %v %v", a.BacklogBy, a.BacklogAt)
	}
	if a.ProjectID == nil || *a.ProjectID != p.ID || b.ProjectID != nil {
		t.Fatalf("projetos = %v %v", a.ProjectID, b.ProjectID)
	}
	cs, err := s.Criteria(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 2 || cs[0].Text != "x" || cs[0].Pos != 0 || cs[1].Text != "y" || cs[1].Pos != 1 {
		t.Fatalf("critérios = %+v", cs)
	}
	// A criação não grava histórico dos valores iniciais.
	if chs, _ := s.Changes(a.ID); len(chs) != 0 {
		t.Fatalf("mudanças = %+v", chs)
	}
}

func TestCreateCard_EpicoNaoEItem(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	ep, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "E", Type: "epico", EpicColor: "roxo", TargetSprint: &[]int{3}[0]}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if ep.IsItem || ep.BacklogAt != nil || ep.BacklogRank != nil || ep.EpicColor != "roxo" || ep.TargetSprint == nil || *ep.TargetSprint != 3 {
		t.Fatalf("épico = %+v", ep)
	}
	for _, c := range []struct {
		in  NewCard
		msg string
	}{
		{NewCard{Title: "E", Type: "epico"}, "escolha um projeto"},
		{NewCard{ProjectID: &p.ID, Title: "E", Type: "epico", Criteria: []string{"a"}}, "critérios só em item"},
		{NewCard{Title: "I", DoneWhen: "d"}, "num item, o pronto quando vira critérios de aceite"},
		{NewCard{Title: "I", CreatedVia: "Bard"}, "assistente desconhecido"},
		{NewCard{ProjectID: &p.ID, Title: "E", Type: "epico", EpicColor: "vermelho"}, "cor de épico inválida"},
		{NewCard{ProjectID: &p.ID, Title: "E", Type: "epico", TargetSprint: &[]int{0}[0]}, "a meta deve ser um número de sprint"},
		{NewCard{Title: "I", EpicColor: "azul"}, "cor e meta só em épico"},
		{NewCard{Title: "I", Origin: "mcp"}, "origem inválida"},
		{NewCard{Title: "I", Criteria: []string{" "}}, "o critério não pode ser vazio"},
	} {
		_, err := s.CreateCard(c.in, m.ID, "web", t0)
		if !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), c.msg) {
			t.Errorf("%+v: err = %v, quer %q", c.in, err, c.msg)
		}
	}
	// O pronto quando continua valendo fora do item.
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "E2", Type: "epico", DoneWhen: "d"}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
}

func TestCreateCard_OrigemEAssistente(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	c, err := s.CreateCard(NewCard{Title: "I", Origin: "markdown", CreatedVia: "Gemini"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if c.CreatedOrigin != "markdown" || c.Title.Origin != "web" || c.CreatedVia != "Gemini" {
		t.Fatalf("card = %+v", c)
	}
	c, _ = s.CreateCard(NewCard{Title: "J"}, m.ID, "mcp", t0)
	if c.CreatedOrigin != "mcp" {
		t.Fatalf("origem = %s", c.CreatedOrigin)
	}
}

func TestCreateCard_ItemNoSprint(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	execOK(t, s.DB, `INSERT INTO sprints(id, number, name, state, created_at, created_by) VALUES (4, 7, 'Sprint 7', 'planejado', ?, ?)`, fmtTime(t0), m.ID)
	execOK(t, s.DB, `INSERT INTO sprints(id, number, name, state, created_at, created_by) VALUES (5, 6, 'Sprint 6', 'encerrado', ?, ?)`, fmtTime(t0), m.ID)
	sid := int64(4)
	c, err := s.CreateCard(NewCard{Title: "I", SprintID: &sid}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM sprint_items WHERE sprint_id = 4 AND card_id = ? AND removed_at IS NULL AND committed = 0`, c.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("sprint_items = %d %v", n, err)
	}
	chs, _ := s.Changes(c.ID)
	if len(chs) != 1 || chs[0].Field != "sprint" || chs[0].New != "7" {
		t.Fatalf("mudanças = %+v", chs)
	}
	enc := int64(5)
	if _, err := s.CreateCard(NewCard{Title: "J", SprintID: &enc}, m.ID, "web", t0); !errors.Is(err, ErrConflict) || !strings.HasSuffix(err.Error(), "o sprint já foi encerrado") {
		t.Fatalf("encerrado: %v", err)
	}
	nada := int64(99)
	if _, err := s.CreateCard(NewCard{Title: "K", SprintID: &nada}, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
	if _, err := s.CreateCard(NewCard{ProjectID: projeto(t, s), Title: "E", Type: "epico", SprintID: &sid}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), "só itens abertos entram num sprint") {
		t.Fatalf("épico no sprint: %v", err)
	}
	// Recusa desfaz tudo: nenhuma chave nem card a mais.
	var cards int
	s.DB.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&cards)
	if cards != 1 {
		t.Fatalf("cards = %d", cards)
	}
}

// projeto devolve o id do primeiro projeto.
func projeto(t *testing.T, s *Store) *int64 {
	t.Helper()
	var id int64
	if err := s.DB.QueryRow(`SELECT id FROM projects ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return &id
}

func TestSetCriteria_CriaEditaReordenaRemove(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	c := item(t, s, m, "a", "b", "c")
	cs, _ := s.Criteria(c.ID)
	a, b, cc := cs[0], cs[1], cs[2]
	t1 := t0.Add(time.Hour)
	got, err := s.SetCriteria(c.Key, []CriterionInput{{ID: &cc.ID, Text: "c2"}, {ID: &a.ID, Text: "a"}, {Text: "d"}}, m.ID, "web", t1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != cc.ID || got[0].Text != "c2" || got[0].Pos != 0 ||
		got[1].ID != a.ID || got[1].Pos != 1 || got[2].Text != "d" || got[2].Pos != 2 {
		t.Fatalf("critérios = %+v", got)
	}
	if again, _ := s.Criteria(c.ID); len(again) != 3 {
		t.Fatalf("Criteria = %+v", again)
	}
	var removed string
	if err := s.DB.QueryRow(`SELECT removed_at FROM criteria WHERE id = ?`, b.ID).Scan(&removed); err != nil || removed != fmtTime(t1) {
		t.Fatalf("removido = %q %v", removed, err)
	}
	chs, _ := s.Changes(c.ID)
	if len(chs) != 1 || chs[0].Field != "criteria" || chs[0].Old != "3 critérios" || chs[0].New != "3 critérios" || chs[0].Origin != "web" {
		t.Fatalf("mudanças = %+v", chs)
	}
	// A mesma lista de novo não grava nada.
	if _, err := s.SetCriteria(c.Key, []CriterionInput{{ID: &cc.ID, Text: "c2"}, {ID: &a.ID, Text: "a"}, {ID: &got[2].ID, Text: "d"}}, m.ID, "web", t1); err != nil {
		t.Fatal(err)
	}
	if chs, _ := s.Changes(c.ID); len(chs) != 1 {
		t.Fatalf("mudanças = %+v", chs)
	}
	one, err := s.SetCriteria(c.Key, []CriterionInput{{ID: &a.ID, Text: "a"}}, m.ID, "web", t1)
	if err != nil || len(one) != 1 {
		t.Fatalf("um = %+v %v", one, err)
	}
	if chs, _ := s.Changes(c.ID); chs[len(chs)-1].New != "1 critério" {
		t.Fatalf("mudanças = %+v", chs)
	}
	// Removido e id de outro card são recusados.
	outro := item(t, s, m, "z")
	oc, _ := s.Criteria(outro.ID)
	for _, in := range [][]CriterionInput{{{ID: &b.ID, Text: "b"}}, {{ID: &oc[0].ID, Text: "z"}}, {{ID: &a.ID, Text: "a"}, {ID: &a.ID, Text: "a"}}} {
		if _, err := s.SetCriteria(c.Key, in, m.ID, "web", t1); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v", in, err)
		}
	}
	if _, err := s.SetCriteria(c.Key, []CriterionInput{{Text: strings.Repeat("é", MaxText+1)}}, m.ID, "web", t1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("longo: %v", err)
	}
	if _, err := s.SetCriteria("PRD-99", nil, m.ID, "web", t1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestSetCriteria_SoEmItem(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	ep, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "E", Type: "epico"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SetCriteria(ep.Key, []CriterionInput{{Text: "a"}}, m.ID, "web", t0)
	if !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), "critérios só em item") {
		t.Fatalf("err = %v", err)
	}
	if cs, err := s.Criteria(ep.ID); err != nil || cs == nil || len(cs) != 0 {
		t.Fatalf("Criteria = %#v %v", cs, err)
	}
}

func TestPatchCard_ItemProjetoECorEMeta(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c := item(t, s, m)
	pid := &p.ID
	got, chs, err := s.PatchCard(c.Key, CardPatch{ProjectID: &pid}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID == nil || *got.ProjectID != p.ID || len(chs) != 1 || chs[0].Field != "project_id" || chs[0].Old != "" || chs[0].New != idStr(pid) {
		t.Fatalf("card = %+v, mudanças = %+v", got, chs)
	}
	var nada *int64
	if got, _, err = s.PatchCard(c.Key, CardPatch{ProjectID: &nada}, m.ID, "web", t0); err != nil || got.ProjectID != nil {
		t.Fatalf("sem projeto: %+v %v", got, err)
	}
	ep, _ := s.CreateCard(NewCard{ProjectID: pid, Title: "E", Type: "epico"}, m.ID, "web", t0)
	if _, _, err := s.PatchCard(ep.Key, CardPatch{ProjectID: &nada}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), "escolha um projeto") {
		t.Fatalf("épico sem projeto: %v", err)
	}
	cor, meta := "verde", &[]int{4}[0]
	got, chs, err = s.PatchCard(ep.Key, CardPatch{EpicColor: &cor, TargetSprint: &meta}, m.ID, "web", t0)
	if err != nil || got.EpicColor != "verde" || got.TargetSprint == nil || *got.TargetSprint != 4 || len(chs) != 0 {
		t.Fatalf("épico = %+v %+v %v", got, chs, err)
	}
	ruim, zero := "vinho", &[]int{0}[0]
	for _, pt := range []struct {
		p   CardPatch
		key string
		msg string
	}{
		{CardPatch{EpicColor: &ruim}, ep.Key, "cor de épico inválida"},
		{CardPatch{TargetSprint: &zero}, ep.Key, "a meta deve ser um número de sprint"},
		{CardPatch{EpicColor: &cor}, c.Key, "cor e meta só em épico"},
		{CardPatch{DoneWhen: sp("feito")}, c.Key, "num item, o pronto quando vira critérios de aceite"},
	} {
		if _, _, err := s.PatchCard(pt.key, pt.p, m.ID, "web", t0); !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), pt.msg) {
			t.Errorf("%+v: err = %v, quer %q", pt.p, err, pt.msg)
		}
	}
	// Limpar o pronto quando de um item passa.
	if _, _, err := s.PatchCard(c.Key, CardPatch{DoneWhen: sp("")}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
}

func TestPatchCard_TrocaDeTipoMantemR1(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	primeiro := item(t, s, m)
	c := item(t, s, m, "a")
	// Épico precisa de projeto.
	if _, _, err := s.PatchCard(c.Key, CardPatch{Type: sp("epico")}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), "escolha um projeto") {
		t.Fatalf("épico sem projeto: %v", err)
	}
	got, chs, err := s.PatchCard(c.Key, CardPatch{Type: sp("epico"), ProjectID: &[]*int64{&p.ID}[0]}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.IsItem || got.BacklogAt != nil || got.BacklogBy != nil || got.BacklogRank != nil {
		t.Fatalf("épico ainda é item: %+v", got)
	}
	var bk *Change
	for i := range chs {
		if chs[i].Field == "backlog" {
			bk = &chs[i]
		}
	}
	if bk == nil || bk.Old != "backlog" || bk.New != "" {
		t.Fatalf("mudanças = %+v", chs)
	}
	// Os critérios ficam no banco.
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM criteria WHERE card_id = ? AND removed_at IS NULL`, c.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("critérios = %d", n)
	}

	// Épico que vira história nasce item no fim do backlog.
	t1 := t0.Add(time.Hour)
	got, chs, err = s.PatchCard(c.Key, CardPatch{Type: sp("historia")}, m.ID, "web", t1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsItem || got.BacklogAt == nil || !got.BacklogAt.Equal(t1) || got.BacklogBy == nil || *got.BacklogBy != m.ID ||
		got.BacklogRank == nil || *got.BacklogRank != *primeiro.BacklogRank+1 {
		t.Fatalf("item = %+v", got)
	}
	if last := chs[len(chs)-1]; last.Field != "backlog" || last.Old != "" || last.New != "backlog" {
		t.Fatalf("mudanças = %+v", chs)
	}

	// Item num sprint aberto não vira épico, e nada muda.
	execOK(t, s.DB, `INSERT INTO sprints(id, number, name, state, created_at, created_by) VALUES (1, 1, 'Sprint 1', 'ativo', ?, ?)`, fmtTime(t0), m.ID)
	execOK(t, s.DB, `INSERT INTO sprint_items(sprint_id, card_id, added_at, added_by) VALUES (1, ?, ?, ?)`, primeiro.ID, fmtTime(t0), m.ID)
	antes, _ := s.Changes(primeiro.ID)
	_, _, err = s.PatchCard(primeiro.Key, CardPatch{Type: sp("epico"), Title: sp("novo"), ProjectID: &[]*int64{&p.ID}[0]}, m.ID, "web", t1)
	if !errors.Is(err, ErrConflict) || !strings.HasSuffix(err.Error(), "tire o item do sprint antes de virar épico") {
		t.Fatalf("err = %v", err)
	}
	agora, _ := s.Card(primeiro.Key)
	depois, _ := s.Changes(primeiro.ID)
	if agora.Type != "historia" || agora.Title.Value != "Item" || !agora.IsItem || len(depois) != len(antes) {
		t.Fatalf("mudou: %+v %+v", agora, depois)
	}
}

func TestPatchCard_DoneWhenNoEstadoFinal(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	ep, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "E", Type: "epico", DoneWhen: " baixa sem erro "}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	// O épico que vira item não aceita pronto quando em texto.
	if _, _, err := s.PatchCard(ep.Key, CardPatch{Type: sp("historia"), DoneWhen: sp("x")}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), "num item, o pronto quando vira critérios de aceite") {
		t.Fatalf("épico → item com done_when: %v", err)
	}
	// O texto que ele já tinha vira o primeiro critério.
	t1 := t0.Add(time.Hour)
	got, chs, err := s.PatchCard(ep.Key, CardPatch{Type: sp("historia")}, m.ID, "web", t1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsItem || got.DoneWhen.Value != "" || got.DoneWhen.UpdatedBy != m.ID || !got.DoneWhen.UpdatedAt.Equal(t1) {
		t.Fatalf("item = %+v", got)
	}
	cs, _ := s.Criteria(got.ID)
	if len(cs) != 1 || cs[0].Pos != 0 || cs[0].Text != "baixa sem erro" {
		t.Fatalf("critérios = %+v", cs)
	}
	campos := map[string]Change{}
	for _, ch := range chs {
		campos[ch.Field] = ch
	}
	if ch := campos["done_when"]; ch.Old != " baixa sem erro " || ch.New != "" {
		t.Fatalf("mudanças = %+v", chs)
	}
	if ch := campos["criteria"]; ch.Old != "0 critérios" || ch.New != "1 critério" {
		t.Fatalf("mudanças = %+v", chs)
	}
	// O item que vira épico pode levar o pronto quando em texto.
	got, _, err = s.PatchCard(ep.Key, CardPatch{Type: sp("epico"), DoneWhen: sp("pronto do épico")}, m.ID, "web", t1)
	if err != nil || got.IsItem || got.DoneWhen.Value != "pronto do épico" {
		t.Fatalf("item → épico: %+v %v", got, err)
	}
}

func TestCheckCriterion_MarcaEDesmarca(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	it := item(t, s, m, "abre a tela")
	cs, _ := s.Criteria(it.ID)
	id := cs[0].ID
	if _, err := s.DB.Exec(`UPDATE criteria SET note = 'obs' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	t1 := t0.Add(time.Minute)
	got, err := s.CheckCriterion(id, true, m.ID, "web", t1)
	if err != nil {
		t.Fatal(err)
	}
	if got.CheckedAt == nil || !got.CheckedAt.Equal(t1) || got.CheckedBy == nil || *got.CheckedBy != m.ID || got.CheckedOrigin != "web" {
		t.Fatalf("marcado = %+v", got)
	}
	// Repetir é no-op: sem nova mudança, hora preservada.
	again, err := s.CheckCriterion(id, true, m.ID, "web", t1.Add(time.Hour))
	if err != nil || !again.CheckedAt.Equal(t1) {
		t.Fatalf("repetido = %+v %v", again, err)
	}
	got, err = s.CheckCriterion(id, false, m.ID, "web", t1.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.CheckedAt != nil || got.CheckedBy != nil || got.CheckedOrigin != "" || got.Note != "obs" {
		t.Fatalf("desmarcado = %+v", got)
	}
	if _, err := s.CheckCriterion(id, false, m.ID, "web", t1.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	chs, _ := s.Changes(it.ID)
	if len(chs) != 2 {
		t.Fatalf("mudanças = %+v", chs)
	}
	if chs[0].Field != "criteria" || chs[0].Old != "☐ abre a tela" || chs[0].New != "☑ abre a tela" || chs[0].Origin != "web" {
		t.Fatalf("mudança 0 = %+v", chs[0])
	}
	if chs[1].Old != "☑ abre a tela" || chs[1].New != "☐ abre a tela" {
		t.Fatalf("mudança 1 = %+v", chs[1])
	}
}

func TestCheckCriterion_ItemAceito409(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	it := item(t, s, m, "a")
	cs, _ := s.Criteria(it.ID)
	if _, err := s.DB.Exec(`UPDATE cards SET accepted_at = ? WHERE id = ?`, fmtTime(t0), it.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.CheckCriterion(cs[0].ID, true, m.ID, "web", t0)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "critério de item aceito não muda") {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.DB.Exec(`UPDATE cards SET accepted_at = NULL, canceled_at = ? WHERE id = ?`, fmtTime(t0), it.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.CheckCriterion(cs[0].ID, true, m.ID, "web", t0)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "o card foi cancelado") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckCriterion_Removido404(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	it := item(t, s, m, "a")
	cs, _ := s.Criteria(it.ID)
	if _, err := s.SetCriteria(it.Key, nil, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckCriterion(cs[0].ID, true, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removido: %v", err)
	}
	if _, err := s.CheckCriterion(9999, true, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
}
