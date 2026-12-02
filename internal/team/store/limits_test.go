package store

import (
	"errors"
	"strings"
	"testing"
)

func TestTextLimits(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	r := func(n int) string { return strings.Repeat("é", n) } // runes, não bytes
	invalido := func(err error, msg string) {
		t.Helper()
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), msg) {
			t.Fatalf("err = %v, quer ErrInvalid com %q", err, msg)
		}
	}

	// Criar: no limite passa, um a mais falha. O pronto quando em texto só
	// vale fora do item (D17), por isso o épico.
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: r(200), Goal: r(4000), DoneWhen: r(4000), Type: "epico"}, m.ID, "web", t0)
	if err != nil {
		t.Fatalf("no limite: %v", err)
	}
	_, err = s.CreateCard(NewCard{ProjectID: &p.ID, Title: r(201)}, m.ID, "web", t0)
	invalido(err, "título: no máximo 200 caracteres")
	_, err = s.CreateCard(NewCard{ProjectID: &p.ID, Title: "a\nb"}, m.ID, "web", t0)
	invalido(err, "o título deve ter uma linha só")
	_, err = s.CreateCard(NewCard{ProjectID: &p.ID, Title: "t", Goal: r(4001)}, m.ID, "web", t0)
	invalido(err, "objetivo: no máximo 4000 caracteres")
	_, err = s.CreateCard(NewCard{ProjectID: &p.ID, Title: "t", DoneWhen: r(4001)}, m.ID, "web", t0)
	invalido(err, "critério de pronto: no máximo 4000 caracteres")

	// Editar.
	for _, patch := range []struct {
		p   CardPatch
		msg string
	}{
		{CardPatch{Title: ptr(r(201))}, "título"},
		{CardPatch{Title: ptr("x\ry")}, "uma linha só"},
		{CardPatch{Goal: ptr(r(4001))}, "objetivo"},
		{CardPatch{DoneWhen: ptr(r(4001))}, "critério de pronto"},
	} {
		_, _, err := s.PatchCard(c.Key, patch.p, m.ID, "web", t0)
		invalido(err, patch.msg)
	}
	if _, _, err := s.PatchCard(c.Key, CardPatch{Goal: ptr(r(3999))}, m.ID, "web", t0); err != nil {
		t.Fatalf("patch válido: %v", err)
	}

	// Perguntas e respostas.
	_, err = s.AddQuestion(c.ID, m.ID, r(2001), "web", "product", "dev", t0)
	invalido(err, "pergunta: no máximo 2000 caracteres")
	q, err := s.AddQuestion(c.ID, m.ID, r(2000), "web", "product", "dev", t0)
	if err != nil {
		t.Fatalf("pergunta no limite: %v", err)
	}
	_, err = s.AnswerQuestion(q.ID, m.ID, r(2001), "web", t0)
	invalido(err, "resposta: no máximo 2000 caracteres")
	if _, err := s.AnswerQuestion(q.ID, m.ID, r(2000), "web", t0); err != nil {
		t.Fatalf("resposta no limite: %v", err)
	}

	// Projetos.
	_, err = s.CreateProject(r(121), "github.com/a/b", t0)
	invalido(err, "nome do projeto: no máximo 120 caracteres")
	_, err = s.CreateProject("n", "github.com/a/"+strings.Repeat("x", 488), t0) // 501
	invalido(err, "URL do repositório: no máximo 500 caracteres")
	if _, err := s.CreateProject(r(120), "github.com/a/"+strings.Repeat("x", 487), t0); err != nil { // 500
		t.Fatalf("projeto no limite: %v", err)
	}
	_, err = s.UpdateProject(p.ID, r(121), p.RepoURL)
	invalido(err, "nome do projeto")
	_, err = s.UpdateProject(p.ID, "ok", strings.Repeat("x", 501))
	invalido(err, "URL do repositório")
}

func ptr(s string) *string { return &s }
