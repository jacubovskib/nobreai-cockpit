package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestPlatformCRUD(t *testing.T) {
	s := newTestStore(t)
	a, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: "pessoal", Storage: "keychain"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.CreatedAt.IsZero() {
		t.Fatalf("conta sem id/data: %+v", a)
	}
	list, err := s.ListPlatformAccounts()
	if err != nil || len(list) != 1 {
		t.Fatalf("lista = %v, err = %v", list, err)
	}
	if list[0].Companies == nil || list[0].Projects == nil {
		t.Fatal("Companies e Projects não podem ser nil")
	}
	b, _ := json.Marshal(list[0])
	if !strings.Contains(string(b), `"companies":[]`) || !strings.Contains(string(b), `"projects":[]`) {
		t.Fatalf("json = %s", b)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := s.UpdatePlatformCheck(a.ID, "nobre", "abcd", "file", &now, ""); err != nil {
		t.Fatal(err)
	}
	g, err := s.GetPlatformAccount(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.Login != "nobre" || g.Hint != "abcd" || g.Storage != "file" || g.CheckedAt == nil || !g.CheckedAt.Equal(now) {
		t.Fatalf("validação não gravada: %+v", g)
	}
	if err := s.UpdatePlatformCheck(a.ID, "nobre", "abcd", "file", nil, "token inválido"); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if g.CheckedAt != nil || g.CheckError != "token inválido" {
		t.Fatalf("erro não gravado: %+v", g)
	}
	if err := s.UpdatePlatformCheck(999, "", "", "file", nil, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update inexistente = %v", err)
	}
	if err := s.DeletePlatformAccount(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPlatformAccount(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get após apagar = %v", err)
	}
	if err := s.DeletePlatformAccount(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("apagar de novo = %v", err)
	}
}

func TestPlatformNomeRepetido(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: "x", Storage: "keychain"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: "x", Storage: "keychain"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("esperava ErrDuplicate, veio %v", err)
	}
	if _, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "trello", Name: "x", Storage: "keychain"}); err != nil {
		t.Fatalf("outro provider deveria passar: %v", err)
	}
}

func TestPlatformLinks(t *testing.T) {
	s := newTestStore(t)
	a, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: "a", Storage: "keychain"})
	if err != nil {
		t.Fatal(err)
	}
	c1, _ := s.CreateCompany(domain.Company{Name: "Um"})
	c2, _ := s.CreateCompany(domain.Company{Name: "Dois"})
	p1, _ := s.CreateProject("api", "/w/api")
	p2, _ := s.CreateProject("web", "/w/web")

	if err := s.SetPlatformLinks(a.ID, []int64{c1.ID, c2.ID, c1.ID}, []int64{p1.ID, p2.ID}); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetPlatformAccount(a.ID)
	if len(g.Companies) != 2 || len(g.Projects) != 2 {
		t.Fatalf("links = %+v", g)
	}
	// Substitui.
	if err := s.SetPlatformLinks(a.ID, []int64{c1.ID}, nil); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if len(g.Companies) != 1 || g.Companies[0] != c1.ID || g.Projects == nil || len(g.Projects) != 0 {
		t.Fatalf("substituição = %+v", g)
	}
	// Empresa inexistente: erro e links anteriores ficam.
	if err := s.SetPlatformLinks(a.ID, []int64{c2.ID, 9999}, []int64{p1.ID}); err == nil {
		t.Fatal("esperava erro com empresa inexistente")
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if len(g.Companies) != 1 || g.Companies[0] != c1.ID || len(g.Projects) != 0 {
		t.Fatalf("transação não preservou: %+v", g)
	}
	// Conta inexistente.
	if err := s.SetPlatformLinks(999, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("conta inexistente = %v", err)
	}
	// Cascata ao apagar projeto e empresa.
	if err := s.SetPlatformLinks(a.ID, []int64{c2.ID}, []int64{p2.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(p2.ID); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if len(g.Projects) != 0 || len(g.Companies) != 1 {
		t.Fatalf("cascata do projeto = %+v", g)
	}
	if err := s.DeleteCompany(c2.ID); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if len(g.Companies) != 0 {
		t.Fatalf("cascata da empresa = %+v", g)
	}
}

// Id de conta apagada não volta: o segredo mora em platform:<id>, e um id
// reaproveitado poderia herdar um segredo esquecido.
func TestPlatformIDNaoReaproveita(t *testing.T) {
	s := newTestStore(t)
	mk := func(name string) domain.PlatformAccount {
		t.Helper()
		a, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: name, Storage: "keychain"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	mk("a")
	b := mk("b")
	if err := s.DeletePlatformAccount(b.ID); err != nil {
		t.Fatal(err)
	}
	if c := mk("c"); c.ID <= b.ID {
		t.Fatalf("id reaproveitado: b=%d c=%d", b.ID, c.ID)
	}
}

// A conferência grava só login, checked_at e check_error: a dica e o lugar do
// segredo, que a troca de token pode ter mudado no meio, ficam como estão.
// Falha mantém login e checked_at e registra check_error.
func TestPlatformRecordCheck(t *testing.T) {
	s := newTestStore(t)
	a, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "github", Name: "a", Login: "velho", Hint: "aaaa", Storage: "keychain"})
	if err != nil {
		t.Fatal(err)
	}
	first := time.Now().UTC().Truncate(time.Millisecond)
	if err := s.UpdatePlatformCheck(a.ID, "velho", "aaaa", "keychain", &first, ""); err != nil {
		t.Fatal(err)
	}
	// Troca de token concorrente: dica e lugar mudam.
	if err := s.UpdatePlatformCheck(a.ID, "novo", "bbbb", "file", &first, ""); err != nil {
		t.Fatal(err)
	}
	later := first.Add(time.Minute)
	if err := s.RecordPlatformCheck(a.ID, "octo", &later, ""); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetPlatformAccount(a.ID)
	if g.Hint != "bbbb" || g.Storage != "file" || g.Login != "octo" || g.CheckedAt == nil || !g.CheckedAt.Equal(later) || g.CheckError != "" {
		t.Fatalf("sucesso = %+v", g)
	}
	if err := s.RecordPlatformCheck(a.ID, "", nil, "token recusado pelo GitHub"); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetPlatformAccount(a.ID)
	if g.Hint != "bbbb" || g.Storage != "file" || g.Login != "octo" || g.CheckedAt == nil || !g.CheckedAt.Equal(later) || g.CheckError != "token recusado pelo GitHub" {
		t.Fatalf("falha = %+v", g)
	}
	if err := s.RecordPlatformCheck(999, "x", &later, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente = %v", err)
	}
}
