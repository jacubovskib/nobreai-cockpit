package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var t0 = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

func novo(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// base cria um membro e um projeto.
func base(t *testing.T, s *Store) (Member, Project) {
	t.Helper()
	m, err := s.CreateMember("ana@x.com", "Ana", "admin", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject("App", "github.com/org/app", t0)
	if err != nil {
		t.Fatal(err)
	}
	return m, p
}

func TestCreateCard_KeysAndDefaults(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c1, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", Goal: "g"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	c2, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "B"}, m.ID, "mcp", t0)
	if c1.Key != "PRD-1" || c2.Key != "PRD-2" {
		t.Fatalf("chaves = %s, %s", c1.Key, c2.Key)
	}
	if c1.Column != domain.Backlog {
		t.Fatalf("coluna = %s", c1.Column)
	}
	if c1.Title.Value != "A" || c1.Title.Origin != "web" || c1.Title.UpdatedBy != m.ID || !c1.Title.UpdatedAt.Equal(t0) {
		t.Fatalf("title = %+v", c1.Title)
	}
	if c1.Goal.Origin != "web" || c1.DoneWhen.UpdatedBy != m.ID || c1.CreatedOrigin != "web" || c1.CreatedBy != m.ID {
		t.Fatalf("card = %+v", c1)
	}
	if err := s.SetSettings("Time", "ABC"); err != nil {
		t.Fatal(err)
	}
	c3, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "C"}, m.ID, "web", t0)
	if c3.Key != "ABC-3" {
		t.Fatalf("chave = %s", c3.Key)
	}
	name, prefix, _ := s.Settings()
	if name != "Time" || prefix != "ABC" {
		t.Fatalf("settings = %s %s", name, prefix)
	}
	got, err := s.Card("PRD-1")
	if err != nil || got.ID != c1.ID {
		t.Fatalf("Card = %+v %v", got, err)
	}
	if _, err := s.Card("ZZZ-9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateCard_ConcurrentKeys(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	var wg sync.WaitGroup
	keys := make(chan string, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x"}, m.ID, "web", t0)
			if err != nil {
				t.Error(err)
				return
			}
			keys <- c.Key
		}()
	}
	wg.Wait()
	close(keys)
	seen := map[string]bool{}
	for k := range keys {
		seen[k] = true
	}
	for i := 1; i <= 20; i++ {
		if !seen[fmt.Sprintf("PRD-%d", i)] {
			t.Errorf("faltou PRD-%d", i)
		}
	}
}

func TestPatchCard(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	// Épico: o pronto quando em texto não vale em item (D17).
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", Goal: "g", DoneWhen: "d", Type: "epico"}, m.ID, "web", t0)

	t1 := t0.Add(time.Hour)
	novoTitulo := "A2"
	got, ch, err := s.PatchCard(c.Key, CardPatch{Title: &novoTitulo}, b.ID, "mcp", t1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title.Value != "A2" || got.Goal.Value != "g" || got.DoneWhen.Value != "d" {
		t.Fatalf("card = %+v", got)
	}
	if got.Title.UpdatedBy != b.ID || got.Title.Origin != "mcp" || !got.Title.UpdatedAt.Equal(t1) {
		t.Fatalf("title = %+v", got.Title)
	}
	if got.Goal.UpdatedBy != m.ID || got.Goal.Origin != "web" {
		t.Fatalf("goal mudou: %+v", got.Goal)
	}
	if len(ch) != 1 || ch[0].Field != "title" || ch[0].Old != "A" || ch[0].New != "A2" || ch[0].MemberID != b.ID || ch[0].Origin != "mcp" {
		t.Fatalf("changes = %+v", ch)
	}

	// patch sem mudança real
	_, ch, err = s.PatchCard(c.Key, CardPatch{Title: &novoTitulo}, b.ID, "web", t1)
	if err != nil || len(ch) != 0 {
		t.Fatalf("sem mudança: %+v %v", ch, err)
	}

	// responsável
	as := &b.ID
	got, ch, err = s.PatchCard(c.Key, CardPatch{AssigneeID: &as}, m.ID, "web", t1)
	if err != nil {
		t.Fatal(err)
	}
	if got.AssigneeID == nil || *got.AssigneeID != b.ID || got.AssignedBy == nil || *got.AssignedBy != m.ID || got.AssignedAt == nil || !got.AssignedAt.Equal(t1) {
		t.Fatalf("responsável = %+v", got)
	}
	if len(ch) != 1 || ch[0].Field != "assignee_id" || ch[0].Old != "" || ch[0].New != fmt.Sprint(b.ID) {
		t.Fatalf("changes = %+v", ch)
	}
	var nada *int64
	got, ch, err = s.PatchCard(c.Key, CardPatch{AssigneeID: &nada}, m.ID, "web", t1)
	if err != nil || got.AssigneeID != nil || len(ch) != 1 {
		t.Fatalf("limpar: %+v %+v %v", got, ch, err)
	}
	all, _ := s.Changes(c.ID)
	if len(all) != 3 {
		t.Fatalf("Changes = %d", len(all))
	}
	if _, _, err := s.PatchCard("ZZZ-1", CardPatch{}, m.ID, "web", t1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestApproveReturnCancel(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A"}, m.ID, "web", t0)
	if _, err := s.Approve(c.Key, m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("approve fora de revisão: %v", err)
	}
	if _, _, err := s.Return(c.Key, "por quê?", m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("return fora de revisão: %v", err)
	}

	s.SetColumn(c.Key, domain.Revisao)
	got, q, err := s.Return(c.Key, "falta X", m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Column != domain.Pausado || q.AskedBySide != "product" || q.AddressedTo != "dev" || q.Text != "falta X" || q.AuthorID != m.ID {
		t.Fatalf("return: %+v %+v", got, q)
	}
	qs, _ := s.Questions(c.ID)
	if len(qs) != 1 {
		t.Fatalf("questions = %d", len(qs))
	}
	if _, _, err := s.Return(c.Key, "", m.ID, "web", t0); err == nil {
		t.Fatal("pergunta vazia deveria falhar")
	}

	s.SetColumn(c.Key, domain.Revisao)
	got, err = s.Approve(c.Key, m.ID, "web", t0)
	if err != nil || got.Column != domain.Concluido {
		t.Fatalf("approve: %+v %v", got, err)
	}

	c2, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "B"}, m.ID, "web", t0)
	got, err = s.Cancel(c2.Key, m.ID, "web", t0)
	if err != nil || got.CanceledAt == nil || got.Column != domain.Backlog {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	vivos, _ := s.ListCards(CardFilter{})
	if len(vivos) != 1 || vivos[0].Key != c.Key {
		t.Fatalf("vivos = %+v", vivos)
	}
	cancelados, _ := s.ListCards(CardFilter{Canceled: true})
	if len(cancelados) != 1 || cancelados[0].Key != c2.Key {
		t.Fatalf("cancelados = %+v", cancelados)
	}
}

func TestListCards_OrderAndFilter(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	p2, _ := s.CreateProject("Outro", "github.com/org/outro", t0)
	a, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "a"}, m.ID, "web", t0)
	b, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "b", AssigneeID: &m.ID}, m.ID, "web", t0.Add(time.Minute))
	c, _ := s.CreateCard(NewCard{ProjectID: &p2.ID, Title: "c"}, m.ID, "web", t0.Add(2*time.Minute))
	s.SetColumn(a.Key, domain.Concluido)
	s.SetColumn(c.Key, domain.Pausado)
	got, _ := s.ListCards(CardFilter{})
	if len(got) != 3 || got[0].Key != b.Key || got[1].Key != c.Key || got[2].Key != a.Key {
		t.Fatalf("ordem = %v", got)
	}
	got, _ = s.ListCards(CardFilter{ProjectID: &p2.ID})
	if len(got) != 1 || got[0].Key != c.Key {
		t.Fatalf("projeto = %v", got)
	}
	got, _ = s.ListCards(CardFilter{AssigneeID: &m.ID})
	if len(got) != 1 || got[0].Key != b.Key {
		t.Fatalf("responsável = %v", got)
	}
	col := domain.Pausado
	got, _ = s.ListCards(CardFilter{Column: &col})
	if len(got) != 1 || got[0].Key != c.Key {
		t.Fatalf("coluna = %v", got)
	}
}

func TestDevFieldsJSON(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A"}, m.ID, "web", t0)
	raw, _ := json.Marshal(c)
	var out map[string]any
	json.Unmarshal(raw, &out)
	dev := out["dev"].(map[string]any)
	for _, k := range []string{"decisions", "files", "todos", "sessions"} {
		if l, ok := dev[k].([]any); !ok || len(l) != 0 {
			t.Errorf("dev.%s = %v, queria []", k, dev[k])
		}
	}
	if dev["cost_usd"] != nil || dev["last_seen"] != nil {
		t.Errorf("dev = %v", dev)
	}
	for _, k := range []string{"key", "project_id", "done_when", "assignee_id", "column", "created_origin"} {
		if _, ok := out[k]; !ok {
			t.Errorf("faltou %s", k)
		}
	}
	if f := out["title"].(map[string]any); f["value"] != "A" || f["origin"] != "web" {
		t.Errorf("title = %v", f)
	}
	mraw, _ := json.Marshal(m)
	if string(mraw) == "" || json.Valid(mraw) == false {
		t.Fatal("membro")
	}
	var mm map[string]any
	json.Unmarshal(mraw, &mm)
	if _, ok := mm["PasswordHash"]; ok || mm["email"] == nil {
		t.Errorf("membro = %v", mm)
	}
	if _, ok := mm["password_hash"]; ok {
		t.Errorf("hash vazou: %v", mm)
	}
}

func TestQuestions(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A"}, m.ID, "web", t0)
	q, err := s.AddQuestion(c.ID, m.ID, "como?", "web", "product", "dev", t0)
	if err != nil || q.Answer != "" || q.AnsweredAt != nil {
		t.Fatalf("q = %+v %v", q, err)
	}
	got, err := s.AnswerQuestion(q.ID, m.ID, "assim", "mcp", t0.Add(time.Hour))
	if err != nil || got.Answer != "assim" || got.AnsweredBy == nil || *got.AnsweredBy != m.ID || got.AnswerOrigin != "mcp" || got.AnsweredAt == nil {
		t.Fatalf("resposta = %+v %v", got, err)
	}
	if _, err := s.AnswerQuestion(q.ID, m.ID, "outra", "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("segunda resposta: %v", err)
	}
	if _, err := s.AnswerQuestion(999, m.ID, "x", "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
	if _, err := s.AddQuestion(c.ID, m.ID, "x", "web", "lado", "dev", t0); err == nil {
		t.Fatal("lado inválido deveria falhar")
	}
	qs, _ := s.Questions(c.ID)
	if len(qs) != 1 || qs[0].Answer != "assim" {
		t.Fatalf("questions = %+v", qs)
	}
}

func TestMembers(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	if _, err := s.CreateMember("ANA@x.com", "Outra", "membro", "h", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicado: %v", err)
	}
	got, err := s.MemberByEmail("ANA@X.COM")
	if err != nil || got.ID != m.ID || got.Email != "ana@x.com" {
		t.Fatalf("por email: %+v %v", got, err)
	}
	if _, err := s.MemberByEmail("zz@x.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", AssigneeID: &b.ID}, m.ID, "web", t0)
	if c.AssigneeID == nil || c.AssignedBy == nil || *c.AssignedBy != m.ID {
		t.Fatalf("responsável na criação: %+v", c)
	}
	s.DB.Exec(`INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES ('x', ?, 'a', 'b')`, b.ID)
	if err := s.RemoveMember(b.ID, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	c, _ = s.Card(c.Key)
	if c.AssigneeID != nil {
		t.Fatalf("responsável = %v", c.AssigneeID)
	}
	l, _ := s.ListMembers()
	if len(l) != 1 || l[0].ID != m.ID {
		t.Fatalf("lista = %+v", l)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM login_sessions`).Scan(&n)
	if n != 0 {
		t.Fatalf("sessões = %d", n)
	}
	if err := s.RemoveMember(999, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestProjects(t *testing.T) {
	s := novo(t)
	_, p := base(t, s)
	if _, err := s.CreateProject("Dup", "github.com/org/app", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicado: %v", err)
	}
	p2, _ := s.CreateProject("B", "github.com/org/b", t0)
	if _, err := s.UpdateProject(p2.ID, "B", "github.com/org/app"); !errors.Is(err, ErrConflict) {
		t.Fatalf("update duplicado: %v", err)
	}
	got, err := s.UpdateProject(p.ID, "App2", "github.com/org/app2")
	if err != nil || got.Name != "App2" || got.RepoURL != "github.com/org/app2" {
		t.Fatalf("update: %+v %v", got, err)
	}
	if _, err := s.UpdateProject(999, "x", "y/z"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	l, _ := s.ListProjects()
	if len(l) != 2 {
		t.Fatalf("lista = %d", len(l))
	}
}

func TestFixes_ChangesTimesValidation(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A"}, m.ID, "web", t0)

	// transições gravam Change
	s.SetColumn(c.Key, domain.Revisao)
	s.Approve(c.Key, m.ID, "web", t0)
	s.SetColumn(c.Key, domain.Revisao)
	s.Return(c.Key, " ajustar ", m.ID, "mcp", t0)
	s.Cancel(c.Key, m.ID, "web", t0)
	ch, _ := s.Changes(c.ID)
	if len(ch) != 3 || ch[0].Field != "column" || ch[0].Old != "revisao" || ch[0].New != "concluido" ||
		ch[1].New != "pausado" || ch[1].Origin != "mcp" || ch[2].Field != "canceled" || ch[2].New != "true" {
		t.Fatalf("changes = %+v", ch)
	}
	qs, _ := s.Questions(c.ID)
	if qs[0].Text != "ajustar" {
		t.Fatalf("texto = %q", qs[0].Text)
	}

	// horário de largura fixa
	var raw string
	s.DB.QueryRow(`SELECT created_at FROM cards WHERE id = ?`, c.ID).Scan(&raw)
	if raw != "2026-11-19T10:00:00.000000000Z" {
		t.Fatalf("created_at = %q", raw)
	}
	if got := parseTime("2026-11-19T10:00:00.5Z"); got.Nanosecond() != 500000000 {
		t.Fatalf("parse RFC3339Nano: %v", got)
	}

	// FK -> ErrNotFound
	if _, err := s.CreateCard(NewCard{ProjectID: &[]int64{999}[0], Title: "x"}, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("projeto inexistente: %v", err)
	}
	bad := int64(999)
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x", AssigneeID: &bad}, m.ID, "web", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("responsável inexistente: %v", err)
	}
	if _, err := s.AddQuestion(999, m.ID, "x", "web", "dev", "product", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("card inexistente: %v", err)
	}

	// responsável removido
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	s.RemoveMember(b.ID, m.ID, "web", t0)
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x", AssigneeID: &b.ID}, m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("create removido: %v", err)
	}
	c2, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "y"}, m.ID, "web", t0)
	as := &b.ID
	if _, _, err := s.PatchCard(c2.Key, CardPatch{AssigneeID: &as}, m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("patch removido: %v", err)
	}

	// ErrInvalid
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "  "}, m.ID, "web", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("título vazio: %v", err)
	}
	s.SetColumn(c2.Key, domain.Revisao)
	if _, _, err := s.Return(c2.Key, "  ", m.ID, "web", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("return vazio: %v", err)
	}
	if got, _ := s.Card(c2.Key); got.Column != domain.Revisao {
		t.Fatalf("coluna mudou: %s", got.Column)
	}
	if _, err := s.AddQuestion(c2.ID, m.ID, " ", "web", "dev", "product", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("pergunta vazia: %v", err)
	}
	q, _ := s.AddQuestion(c2.ID, m.ID, "x", "web", "dev", "product", t0)
	if _, err := s.AnswerQuestion(q.ID, m.ID, " \n", "web", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("resposta vazia: %v", err)
	}
}

func TestRemoveMember_UltimoAdmin(t *testing.T) {
	s := novo(t)
	a, _ := s.CreateMember("a@x.com", "A", "admin", "h", t0)
	m, _ := s.CreateMember("m@x.com", "M", "membro", "h", t0)
	if err := s.RemoveMember(a.ID, m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("único admin: %v", err)
	}
	if err := s.RemoveMember(m.ID, m.ID, "web", t0); err != nil {
		t.Fatalf("membro comum: %v", err)
	}
	b, _ := s.CreateMember("b@x.com", "B", "admin", "h", t0)
	if err := s.RemoveMember(a.ID, m.ID, "web", t0); err != nil {
		t.Fatalf("há outro admin: %v", err)
	}
	if err := s.RemoveMember(b.ID, m.ID, "web", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("agora b é o último: %v", err)
	}
}

func TestListCards_OpenQuestionCounts(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	a, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "a"}, m.ID, "web", t0)
	b, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "b"}, m.ID, "web", t0)
	q1, _ := s.AddQuestion(a.ID, m.ID, "1", "web", "dev", "product", t0)
	s.AddQuestion(a.ID, m.ID, "2", "web", "dev", "product", t0)
	s.AddQuestion(a.ID, m.ID, "3", "web", "product", "dev", t0)
	q4, _ := s.AddQuestion(a.ID, m.ID, "4", "web", "product", "dev", t0)
	s.AnswerQuestion(q1.ID, m.ID, "ok", "web", t0)
	s.AnswerQuestion(q4.ID, m.ID, "ok", "web", t0)
	got, err := s.ListCards(CardFilter{})
	if err != nil || len(got) != 2 {
		t.Fatalf("list = %v %v", got, err)
	}
	for _, c := range got {
		switch c.Key {
		case a.Key:
			if c.OpenQuestions != 2 || c.OpenQuestionsForProduct != 1 {
				t.Fatalf("a: %d/%d", c.OpenQuestions, c.OpenQuestionsForProduct)
			}
		case b.Key:
			if c.OpenQuestions != 0 || c.OpenQuestionsForProduct != 0 {
				t.Fatalf("b: %d/%d", c.OpenQuestions, c.OpenQuestionsForProduct)
			}
		}
	}
}

func TestTeamConfig_PadraoEGrava(t *testing.T) {
	s := novo(t)
	c, err := s.TeamConfig()
	if err != nil || c.POMemberID != nil || c.Timezone != "America/Sao_Paulo" || c.SprintDays != 14 || c.ForecastMode != "nenhuma" {
		t.Fatalf("padrão = %+v %v", c, err)
	}
	c.Timezone, c.SprintDays = "America/Manaus", 7
	if err := s.SetTeamConfig(c); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.TeamConfig(); g.Timezone != "America/Manaus" || g.SprintDays != 7 {
		t.Fatalf("gravou %+v", g)
	}
	c.SprintDays = 99
	if err := s.SetTeamConfig(c); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveMember_LimpaOPO(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	b, _ := s.CreateMember("po@x.com", "PO", "membro", "h", t0)
	c, _ := s.TeamConfig()
	c.POMemberID = &b.ID
	if err := s.SetTeamConfig(c); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMember(b.ID, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.TeamConfig(); g.POMemberID != nil {
		t.Fatalf("PO ficou = %d", *g.POMemberID)
	}
}

func TestSetTeamConfig_POGravadoNaoRevalida(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	b, _ := s.CreateMember("po@x.com", "PO", "membro", "h", t0)
	// PO antigo removido sem passar pelo RemoveMember (dado de antes da correção).
	s.DB.Exec(`UPDATE settings SET po_member_id = ? WHERE id = 1`, b.ID)
	s.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, fmtTime(t0), b.ID)
	c, _ := s.TeamConfig()
	c.SprintDays = 7
	if err := s.SetTeamConfig(c); err != nil {
		t.Fatalf("manter o PO gravado: %v", err)
	}
	// Escolher de novo um removido continua recusado.
	c.POMemberID = &m.ID
	if err := s.SetTeamConfig(c); err != nil {
		t.Fatal(err)
	}
	c.POMemberID = &b.ID
	if err := s.SetTeamConfig(c); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}
