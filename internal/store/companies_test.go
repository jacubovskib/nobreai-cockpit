package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestCompaniesMigrationSeedsPessoalAndBackfills(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cockpit.db")
	// Abre até a migração 28 e cria um projeto antes da 29.
	s28, err := openUpTo(path, 28)
	if err != nil {
		t.Fatalf("openUpTo 28: %v", err)
	}
	if _, err := s28.DB.Exec(`INSERT INTO projects(name, path, kind) VALUES ('legado', '/tmp/legado', 'repo')`); err != nil {
		t.Fatalf("insert legado: %v", err)
	}
	if err := s28.Close(); err != nil {
		t.Fatalf("close 28: %v", err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("open 29: %v", err)
	}
	defer s.Close()

	cs, err := s.ListCompanies()
	if err != nil {
		t.Fatalf("list companies: %v", err)
	}
	if len(cs) != 1 || cs[0].Name != "Pessoal" || len(cs[0].AllowedProviders) != 0 || cs[0].ClaudeAccount != "" {
		t.Fatalf("esperava empresa inicial Pessoal, veio %+v", cs)
	}
	ps, err := s.ListProjects()
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if len(ps) != 1 || ps[0].CompanyID == nil || *ps[0].CompanyID != cs[0].ID {
		t.Fatalf("projeto legado deveria apontar para Pessoal (%d), veio %+v", cs[0].ID, ps)
	}
}

func TestCompaniesCRUDAndValidation(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()

	if _, err := s.CreateCompany(domain.Company{Name: "   "}); !errors.Is(err, ErrCompanyName) {
		t.Fatalf("esperava ErrCompanyName, veio %v", err)
	}
	if _, err := s.CreateCompany(domain.Company{Name: "pessoal"}); !errors.Is(err, ErrCompanyExists) {
		t.Fatalf("esperava ErrCompanyExists (case-insensitive), veio %v", err)
	}

	emp, err := s.CreateCompany(domain.Company{
		Name:             "Bravonix",
		Color:            "#3987E5",
		AllowedProviders: []string{"claude", "kiro", "claude"},
		ClaudeAccount:    "empresa",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if emp.Name != "Bravonix" || !slices.Equal(emp.AllowedProviders, []string{"claude", "kiro"}) || emp.ClaudeAccount != "empresa" {
		t.Fatalf("empresa criada inesperada: %+v", emp)
	}
	if !emp.AllowsProvider("claude") || !emp.AllowsProvider("kiro") || emp.AllowsProvider("agy") {
		t.Fatalf("AllowsProvider inesperado para %+v", emp)
	}

	emp.AllowedProviders = nil
	emp.Name = "Bravonix Ltda"
	upd, err := s.UpdateCompany(emp)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if upd.Name != "Bravonix Ltda" || len(upd.AllowedProviders) != 0 || !upd.AllowsProvider("agy") {
		t.Fatalf("update inesperado: %+v", upd)
	}

	// Projeto ligado impede exclusão.
	p, err := s.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := s.SetProjectCompany(p.ID, &upd.ID); err != nil {
		t.Fatalf("set project company: %v", err)
	}
	if err := s.DeleteCompany(upd.ID); !errors.Is(err, ErrCompanyHasProjects) {
		t.Fatalf("esperava ErrCompanyHasProjects, veio %v", err)
	}

	// Desligar libera exclusão.
	if err := s.SetProjectCompany(p.ID, nil); err != nil {
		t.Fatalf("clear company: %v", err)
	}
	if err := s.DeleteCompany(upd.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetCompany(upd.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("esperava ErrNotFound após excluir, veio %v", err)
	}
}

func TestCompanyPropagatesAcrossFamily(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()

	empA, err := s.CreateCompany(domain.Company{Name: "Empresa A"})
	if err != nil {
		t.Fatalf("create A: %v", err)
	}
	empB, err := s.CreateCompany(domain.Company{Name: "Empresa B"})
	if err != nil {
		t.Fatalf("create B: %v", err)
	}

	root, err := s.CreateProject("mono", "/w/mono")
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.SetProjectCompany(root.ID, &empA.ID); err != nil {
		t.Fatalf("set company A: %v", err)
	}

	// Sub-projeto novo herda empresa do pai.
	web, _, err := s.CreateChild("web", "/w/mono/web", root.ID)
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if web.CompanyID == nil || *web.CompanyID != empA.ID {
		t.Fatalf("filho deveria herdar empresa A (%d), veio %+v", empA.ID, web.CompanyID)
	}

	// Recusa mudar empresa diretamente em sub-projeto.
	if err := s.SetProjectCompany(web.ID, &empB.ID); !errors.Is(err, ErrFamily) {
		t.Fatalf("esperava ErrFamily ao mudar empresa em sub-projeto, veio %v", err)
	}

	// Mudar empresa do pai propaga para o filho.
	if err := s.SetProjectCompany(root.ID, &empB.ID); err != nil {
		t.Fatalf("set company B: %v", err)
	}
	kids, err := s.Children(root.ID)
	if err != nil || len(kids) != 1 || kids[0].CompanyID == nil || *kids[0].CompanyID != empB.ID {
		t.Fatalf("filho não acompanhou empresa B: %+v, err=%v", kids, err)
	}

	// SetParent liga projeto solto e herda empresa do pai.
	api, err := s.CreateProject("api", "/w/mono/api")
	if err != nil {
		t.Fatalf("create loose: %v", err)
	}
	if err := s.SetProjectCompany(api.ID, &empA.ID); err != nil {
		t.Fatalf("set loose A: %v", err)
	}
	if _, err := s.SetParent(api.ID, &root.ID); err != nil {
		t.Fatalf("set parent: %v", err)
	}
	ids, err := s.CompanyProjectIDs(&empB.ID)
	if err != nil || !slices.Equal(ids, []int64{root.ID, web.ID, api.ID}) {
		t.Fatalf("CompanyProjectIDs(B) = %v, err=%v", ids, err)
	}

	// CreateFamily cria principal já ligado à empresa e propaga aos filhos.
	fam, famKids, _, err := s.CreateFamily(
		domain.Project{Name: "suite", Path: "/w/suite", Kind: "repo", CompanyID: &empA.ID},
		[]ChildSpec{{Name: "app", Path: "/w/suite/app"}},
	)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	if fam.CompanyID == nil || *fam.CompanyID != empA.ID || len(famKids) != 1 || famKids[0].CompanyID == nil || *famKids[0].CompanyID != empA.ID {
		t.Fatalf("CreateFamily não propagou empresa A: fam=%+v kids=%+v", fam, famKids)
	}
}
