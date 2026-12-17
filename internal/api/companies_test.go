package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func TestCompaniesAPI(t *testing.T) {
	a := newTestAPI(t)

	// Lista inicial traz a empresa Pessoal.
	cs := decode[[]domain.Company](t, a.do(t, "GET", "/api/companies", nil, 0))
	if len(cs) != 1 || cs[0].Name != "Pessoal" {
		t.Fatalf("companies iniciais = %+v", cs)
	}

	// Validações no POST.
	if rec := a.do(t, "POST", "/api/companies", map[string]any{"name": ""}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("nome vazio = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "pessoal"}, 0); rec.Code != http.StatusConflict {
		t.Fatalf("duplicado = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Acme", "allowed_providers": []string{"desconhecido"}}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("provider inválido = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Acme", "claude_account": "empresa"}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("conta não cadastrada = %d %s", rec.Code, rec.Body)
	}

	// Cadastra conta do Claude no KV para poder vincular à empresa.
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts:    []accounts.Account{{Name: "empresa", ConfigDir: filepath.Join(t.TempDir(), "empresa")}},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatalf("put accounts: %v", err)
	}

	rec := a.do(t, "POST", "/api/companies", map[string]any{
		"name":              "Bravonix",
		"color":             "#3987E5",
		"allowed_providers": []string{"claude", "kiro"},
		"claude_account":    "empresa",
	}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST company = %d %s", rec.Code, rec.Body)
	}
	emp := decode[domain.Company](t, rec)
	if emp.Name != "Bravonix" || !slices.Equal(emp.AllowedProviders, []string{"claude", "kiro"}) || emp.ClaudeAccount != "empresa" {
		t.Fatalf("emp = %+v", emp)
	}

	// Remover conta usada por empresa é recusado com 409.
	if rec := a.do(t, "DELETE", "/api/accounts/empresa", nil, 0); rec.Code != http.StatusConflict {
		t.Fatalf("DELETE conta em uso pela empresa = %d %s", rec.Code, rec.Body)
	}

	// PATCH parcial preserva demais campos.
	rec = a.do(t, "PATCH", fmt.Sprintf("/api/companies/%d", emp.ID), map[string]any{"allowed_providers": []string{"claude"}}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH company = %d %s", rec.Code, rec.Body)
	}
	upd := decode[domain.Company](t, rec)
	if upd.Name != "Bravonix" || upd.ClaudeAccount != "empresa" || !slices.Equal(upd.AllowedProviders, []string{"claude"}) {
		t.Fatalf("upd = %+v", upd)
	}

	// Projeto criado já vinculado à empresa + sub-projeto herda + PATCH company_id propaga.
	rootDir := t.TempDir()
	childDir := filepath.Join(rootDir, "web")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rec = a.do(t, "POST", "/api/projects", map[string]any{"name": "mono", "path": rootDir, "company_id": emp.ID}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST project = %d %s", rec.Code, rec.Body)
	}
	proj := decode[domain.Project](t, rec)
	if proj.CompanyID == nil || *proj.CompanyID != emp.ID {
		t.Fatalf("proj.CompanyID = %v, esperava %d", proj.CompanyID, emp.ID)
	}

	rec = a.do(t, "POST", "/api/projects", map[string]any{"name": "web", "path": childDir, "parent_id": proj.ID}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST child = %d %s", rec.Code, rec.Body)
	}
	child := decode[domain.Project](t, rec)
	if child.CompanyID == nil || *child.CompanyID != emp.ID {
		t.Fatalf("child.CompanyID = %v, esperava %d", child.CompanyID, emp.ID)
	}

	// Mudar empresa no sub-projeto recusa com 400.
	if rec := a.do(t, "PATCH", fmt.Sprintf("/api/projects/%d", child.ID), map[string]any{"company_id": cs[0].ID}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("PATCH company_id em filho = %d %s", rec.Code, rec.Body)
	}

	// Excluir empresa com projetos ligados recusa com 409.
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/companies/%d", emp.ID), nil, 0); rec.Code != http.StatusConflict {
		t.Fatalf("DELETE empresa com projeto = %d %s", rec.Code, rec.Body)
	}

	// Mover projeto raiz para Pessoal propaga ao filho e libera exclusão de Bravonix.
	if rec := a.do(t, "PATCH", fmt.Sprintf("/api/projects/%d", proj.ID), map[string]any{"company_id": cs[0].ID}, 0); rec.Code != http.StatusOK {
		t.Fatalf("PATCH company_id raiz = %d %s", rec.Code, rec.Body)
	}
	ps := decode[[]domain.Project](t, a.do(t, "GET", "/api/projects", nil, 0))
	for _, p := range ps {
		if p.CompanyID == nil || *p.CompanyID != cs[0].ID {
			t.Fatalf("esperava todos em Pessoal (%d), veio %+v", cs[0].ID, p)
		}
	}
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/companies/%d", emp.ID), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("DELETE empresa vazia = %d %s", rec.Code, rec.Body)
	}

	// Batch cria família já vinculada à empresa.
	batchDir := t.TempDir()
	batchChild := filepath.Join(batchDir, "api")
	if err := os.MkdirAll(batchChild, 0o755); err != nil {
		t.Fatalf("mkdir batch: %v", err)
	}
	rec = a.do(t, "POST", "/api/projects/batch", map[string]any{
		"name":       "suite",
		"path":       batchDir,
		"company_id": cs[0].ID,
		"children":   []map[string]any{{"name": "api", "path": batchChild}},
	}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST batch = %d %s", rec.Code, rec.Body)
	}
	got := decode[struct {
		Project  domain.Project   `json:"project"`
		Children []domain.Project `json:"children"`
	}](t, rec)
	if got.Project.CompanyID == nil || *got.Project.CompanyID != cs[0].ID || len(got.Children) != 1 || got.Children[0].CompanyID == nil || *got.Children[0].CompanyID != cs[0].ID {
		t.Fatalf("batch não ligou empresa: %+v", got)
	}
}

func TestCompanyPolicyEnforcedInPlanLimits(t *testing.T) {
	a := newTestAPI(t)
	empDir := filepath.Join(t.TempDir(), "empresa")
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts:    []accounts.Account{{Name: "empresa", ConfigDir: empDir}},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	// Empresa que só permite Kiro (sem Claude): plan-limits retorna lista vazia de contas.
	kiroOnly := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{
		"name":              "SoKiro",
		"allowed_providers": []string{"kiro"},
	}, 0))
	rec := a.do(t, "GET", fmt.Sprintf("/api/plan-limits?company=%d", kiroOnly.ID), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan-limits SoKiro = %d %s", rec.Code, rec.Body)
	}
	res := decode[struct {
		Accounts []accountPlanView `json:"accounts"`
	}](t, rec)
	if len(res.Accounts) != 0 {
		t.Fatalf("esperava 0 contas do Claude para empresa SoKiro, veio %+v", res.Accounts)
	}

	// Empresa com Claude na conta "empresa": plan-limits retorna apenas a conta "empresa".
	emp := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{
		"name":              "Bravonix",
		"allowed_providers": []string{"claude"},
		"claude_account":    "empresa",
	}, 0))
	rec = a.do(t, "GET", fmt.Sprintf("/api/plan-limits?company=%d", emp.ID), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan-limits Bravonix = %d %s", rec.Code, rec.Body)
	}
	res = decode[struct {
		Accounts []accountPlanView `json:"accounts"`
	}](t, rec)
	if len(res.Accounts) != 1 || res.Accounts[0].Name != "empresa" {
		t.Fatalf("esperava só a conta empresa, veio %+v", res.Accounts)
	}
}

func TestCompanyPolicyBlocksDisallowedTerminalAndContinue(t *testing.T) {
	sh := writeScript(t, "#!/bin/sh\necho ok\n")
	e := newTermEnv(t, sh)
	projDir := t.TempDir()
	emp, err := e.st.CreateCompany(domain.Company{Name: "SoKiro", AllowedProviders: []string{"kiro"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.st.CreateProject("app", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetProjectCompany(p.ID, &emp.ID); err != nil {
		t.Fatal(err)
	}
	card, err := e.st.CreateCard(domain.Card{Title: "t", ProjectID: p.ID, Column: domain.Backlog})
	if err != nil {
		t.Fatal(err)
	}

	// POST /api/terminals com claude (proibido pela empresa SoKiro) retorna 403.
	treq, _ := http.NewRequest("POST", e.srv.URL+"/api/terminals",
		strings.NewReader(fmt.Sprintf(`{"agent":"claude","dir":%q}`, projDir)))
	treq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(treq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /api/terminals claude = %d, esperava 403", resp.StatusCode)
	}

	// POST /api/cards/{key}/continue com claude também retorna 403.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/cards/"+card.Key+"/continue",
		strings.NewReader(`{"agent":"claude","mode":"background"}`))
	req.Header.Set("Content-Type", "application/json")
	cresp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer cresp.Body.Close()
	if cresp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST continue claude = %d, esperava 403", cresp.StatusCode)
	}
}

func TestOverviewAndUsageFilteredByCompany(t *testing.T) {
	a := newTestAPI(t)
	empA := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{"name": "Empresa A"}, 0))
	empB := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{"name": "Empresa B"}, 0))
	empEmpty := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{"name": "Vazia"}, 0))

	pA, err := a.st.CreateProject("proj-a", testpath.Abs("/w/a"))
	if err != nil {
		t.Fatal(err)
	}
	pB, err := a.st.CreateProject("proj-b", testpath.Abs("/w/b"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(pA.ID, &empA.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(pB.ID, &empB.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.CreateCard(domain.Card{Title: "card A", ProjectID: pA.ID, Column: domain.EmAndamento}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.CreateCard(domain.Card{Title: "card B1", ProjectID: pB.ID, Column: domain.EmAndamento}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.CreateCard(domain.Card{Title: "card B2", ProjectID: pB.ID, Column: domain.EmAndamento}); err != nil {
		t.Fatal(err)
	}

	ovA := decode[Overview](t, a.do(t, "GET", fmt.Sprintf("/api/overview?company=%d", empA.ID), nil, 0))
	if ovA.Today.CardsInProgress != 1 {
		t.Fatalf("overview A CardsInProgress = %d, esperava 1", ovA.Today.CardsInProgress)
	}
	ovB := decode[Overview](t, a.do(t, "GET", fmt.Sprintf("/api/overview?company=%d", empB.ID), nil, 0))
	if ovB.Today.CardsInProgress != 2 {
		t.Fatalf("overview B CardsInProgress = %d, esperava 2", ovB.Today.CardsInProgress)
	}
	ovEmpty := decode[Overview](t, a.do(t, "GET", fmt.Sprintf("/api/overview?company=%d", empEmpty.ID), nil, 0))
	if ovEmpty.Today.CardsInProgress != 0 {
		t.Fatalf("overview Vazia CardsInProgress = %d, esperava 0", ovEmpty.Today.CardsInProgress)
	}

	// /api/usage/totals?company=<empty> também devolve vazio (nunca todos).
	ts := decode[[]any](t, a.do(t, "GET", fmt.Sprintf("/api/usage/totals?group=agent&company=%d", empEmpty.ID), nil, 0))
	if len(ts) != 0 {
		t.Fatalf("totals Vazia = %v, esperava 0", ts)
	}
}

func TestCompaniesAPIClaudeAccountsList(t *testing.T) {
	a := newTestAPI(t)
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts: []accounts.Account{
			{Name: "bravonix", ConfigDir: filepath.Join(t.TempDir(), "bravonix")},
			{Name: "nobretech", ConfigDir: filepath.Join(t.TempDir(), "nobretech")},
		},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}

	rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Duas", "claude_accounts": []string{"bravonix", "nobretech"}}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	emp := decode[domain.Company](t, rec)
	if !slices.Equal(emp.ClaudeAccounts, []string{"bravonix", "nobretech"}) || emp.ClaudeAccount != "bravonix" {
		t.Fatalf("emp = %+v", emp)
	}

	rec = a.do(t, "POST", "/api/companies", map[string]any{"name": "Rep", "claude_accounts": []string{"bravonix", "bravonix"}}, 0)
	if rec.Code != http.StatusBadRequest || decode[map[string]string](t, rec)["error"] != "conta do Claude repetida: bravonix" {
		t.Fatalf("repetida = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Nada", "claude_accounts": []string{"bravonix", "fantasma"}}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("inexistente = %d %s", rec.Code, rec.Body)
	}

	rec = a.do(t, "POST", "/api/companies", map[string]any{"name": "Legada", "claude_account": "bravonix"}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("legado = %d %s", rec.Code, rec.Body)
	}
	if leg := decode[domain.Company](t, rec); !slices.Equal(leg.ClaudeAccounts, []string{"bravonix"}) || leg.ClaudeAccount != "bravonix" {
		t.Fatalf("leg = %+v", leg)
	}

	// PATCH troca a ordem; a principal muda.
	rec = a.do(t, "PATCH", fmt.Sprintf("/api/companies/%d", emp.ID), map[string]any{"claude_accounts": []string{"nobretech", "bravonix"}}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	upd := decode[domain.Company](t, rec)
	if !slices.Equal(upd.ClaudeAccounts, []string{"nobretech", "bravonix"}) || upd.ClaudeAccount != "nobretech" {
		t.Fatalf("upd = %+v", upd)
	}

	// Conta em qualquer posição da lista impede a remoção.
	for _, n := range []string{"nobretech", "bravonix"} {
		if rec := a.do(t, "DELETE", "/api/accounts/"+n, nil, 0); rec.Code != http.StatusConflict {
			t.Fatalf("DELETE %s = %d %s", n, rec.Code, rec.Body)
		}
	}
}

// A tela de Empresas não envia mais claude_accounts: salvar nome e providers
// não pode apagar nem reordenar a lista de contas.
func TestCompanyPatchWithoutClaudeAccountsKeepsList(t *testing.T) {
	a := newTestAPI(t)
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts: []accounts.Account{
			{Name: "bravonix", ConfigDir: filepath.Join(t.TempDir(), "bravonix")},
			{Name: "nobretech", ConfigDir: filepath.Join(t.TempDir(), "nobretech")},
		},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Duas", "claude_accounts": []string{"nobretech", "bravonix"}}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	emp := decode[domain.Company](t, rec)
	rec = a.do(t, "PATCH", fmt.Sprintf("/api/companies/%d", emp.ID), map[string]any{"name": "Duas SA", "allowed_providers": []string{"claude"}}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	upd := decode[domain.Company](t, rec)
	if upd.Name != "Duas SA" || !slices.Equal(upd.ClaudeAccounts, []string{"nobretech", "bravonix"}) || upd.ClaudeAccount != "nobretech" {
		t.Fatalf("upd = %+v", upd)
	}
	got, err := a.st.GetCompany(emp.ID)
	if err != nil || !slices.Equal(got.ClaudeAccounts, []string{"nobretech", "bravonix"}) {
		t.Fatalf("persistido = %+v %v", got, err)
	}
}

// Empresa que deixa de permitir o Claude perde a lista de contas (a tela de
// Empresas não envia mais claude_accounts); voltar a permitir não ressuscita.
func TestCompanySemClaudeLimpaAsContas(t *testing.T) {
	a := newTestAPI(t)
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts: []accounts.Account{
			{Name: "bravonix", ConfigDir: filepath.Join(t.TempDir(), "bravonix")},
			{Name: "nobretech", ConfigDir: filepath.Join(t.TempDir(), "nobretech")},
		},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "POST", "/api/companies", map[string]any{"name": "Duas", "claude_accounts": []string{"bravonix", "nobretech"}}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	emp := decode[domain.Company](t, rec)
	path := fmt.Sprintf("/api/companies/%d", emp.ID)

	rec = a.do(t, "PATCH", path, map[string]any{"allowed_providers": []string{"agy"}}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH sem claude = %d %s", rec.Code, rec.Body)
	}
	if upd := decode[domain.Company](t, rec); len(upd.ClaudeAccounts) != 0 || upd.ClaudeAccount != "" {
		t.Fatalf("resposta = %+v", upd)
	}
	got, err := a.st.GetCompany(emp.ID)
	if err != nil || len(got.ClaudeAccounts) != 0 || got.ClaudeAccount != "" {
		t.Fatalf("persistido = %+v %v", got, err)
	}

	rec = a.do(t, "PATCH", path, map[string]any{"allowed_providers": []string{"agy", "claude"}}, 0)
	if upd := decode[domain.Company](t, rec); rec.Code != http.StatusOK || len(upd.ClaudeAccounts) != 0 || upd.ClaudeAccount != "" {
		t.Fatalf("voltar a permitir = %d %+v", rec.Code, upd)
	}

	// Lista enviada junto com providers sem o Claude também não fica.
	rec = a.do(t, "PATCH", path, map[string]any{"allowed_providers": []string{"agy"}, "claude_accounts": []string{"bravonix"}}, 0)
	if upd := decode[domain.Company](t, rec); rec.Code != http.StatusOK || len(upd.ClaudeAccounts) != 0 || upd.ClaudeAccount != "" {
		t.Fatalf("PATCH com lista e sem claude = %d %+v", rec.Code, upd)
	}

	// Criação: empresa sem o Claude nasce sem lista, mesmo que ela venha.
	rec = a.do(t, "POST", "/api/companies", map[string]any{"name": "Gemini", "allowed_providers": []string{"agy"}, "claude_accounts": []string{"bravonix"}}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST sem claude = %d %s", rec.Code, rec.Body)
	}
	if c := decode[domain.Company](t, rec); len(c.ClaudeAccounts) != 0 || c.ClaudeAccount != "" {
		t.Fatalf("criada = %+v", c)
	}
}

func TestDeleteCompanyDetachAndMoveTo(t *testing.T) {
	a := newTestAPI(t)
	cs := decode[[]domain.Company](t, a.do(t, "GET", "/api/companies", nil, 0))
	pessoal := cs[0]

	esp1 := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{"name": "Espaco 1"}, 0))
	esp2 := decode[domain.Company](t, a.do(t, "POST", "/api/companies", map[string]any{"name": "Espaco 2"}, 0))

	p1 := decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "p1", "path": t.TempDir(), "company_id": esp1.ID}, 0))
	p2 := decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "p2", "path": t.TempDir(), "company_id": esp2.ID}, 0))

	// move_to para o mesmo espaço falha com 400.
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/companies/%d?move_to=%d", esp1.ID, esp1.ID), nil, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("move_to igual = %d %s", rec.Code, rec.Body)
	}

	// move_to move p1 para pessoal e remove esp1.
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/companies/%d?move_to=%d", esp1.ID, pessoal.ID), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("DELETE move_to = %d %s", rec.Code, rec.Body)
	}
	ps := decode[[]domain.Project](t, a.do(t, "GET", "/api/projects", nil, 0))
	for _, p := range ps {
		if p.ID == p1.ID && (p.CompanyID == nil || *p.CompanyID != pessoal.ID) {
			t.Fatalf("p1 deveria estar em pessoal (%d), veio %+v", pessoal.ID, p.CompanyID)
		}
	}

	// detach desvincula p2 (company_id = nil) e remove esp2.
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/companies/%d?detach=true", esp2.ID), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("DELETE detach = %d %s", rec.Code, rec.Body)
	}
	ps = decode[[]domain.Project](t, a.do(t, "GET", "/api/projects", nil, 0))
	for _, p := range ps {
		if p.ID == p2.ID && p.CompanyID != nil {
			t.Fatalf("p2 deveria ficar sem espaço, veio %+v", *p.CompanyID)
		}
	}
}

func TestDeleteProjectForce(t *testing.T) {
	a := newTestAPI(t)

	rootDir := t.TempDir()
	childDir := filepath.Join(rootDir, "web")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	root := decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "mono", "path": rootDir}, 0))
	child := decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "web", "path": childDir, "parent_id": root.ID}, 0))

	// Cria card e sessão ligados ao projeto.
	card, err := a.st.CreateCard(domain.Card{ProjectID: root.ID, Title: "Card de teste"})
	if err != nil {
		t.Fatal(err)
	}
	pid := root.ID
	cid := card.ID
	if err := a.st.StartSession(domain.Session{ID: "sess-1", Agent: "claude", ProjectID: &pid, CardID: &cid, Cwd: rootDir}); err != nil {
		t.Fatal(err)
	}

	// Sem force, recusa (tem sub-projeto).
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/projects/%d", root.ID), nil, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("DELETE sem force = %d %s", rec.Code, rec.Body)
	}

	// Com force=true (padrão: desliga sub-projetos), remove root e cards, mantém child e sessão.
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/projects/%d?force=true", root.ID), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("DELETE force = %d %s", rec.Code, rec.Body)
	}
	ps := decode[[]domain.Project](t, a.do(t, "GET", "/api/projects", nil, 0))
	if len(ps) != 1 || ps[0].ID != child.ID || ps[0].ParentID != nil {
		t.Fatalf("esperava apenas child desligado, veio %+v", ps)
	}
	sess, err := a.st.GetSession("sess-1")
	if err != nil {
		t.Fatalf("sessão deveria ser preservada: %v", err)
	}
	if sess.ProjectID != nil || sess.CardID != nil {
		t.Fatalf("sessão deveria estar desvinculada, veio project=%v card=%v", sess.ProjectID, sess.CardID)
	}

	// Novo pai + filho removidos juntos com force=true&children=delete.
	root2Dir := t.TempDir()
	child2Dir := filepath.Join(root2Dir, "api")
	if err := os.MkdirAll(child2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	root2 := decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "mono2", "path": root2Dir}, 0))
	_ = decode[domain.Project](t, a.do(t, "POST", "/api/projects", map[string]any{"name": "api", "path": child2Dir, "parent_id": root2.ID}, 0))
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/projects/%d?force=true&children=delete", root2.ID), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("DELETE force children=delete = %d %s", rec.Code, rec.Body)
	}
	ps = decode[[]domain.Project](t, a.do(t, "GET", "/api/projects", nil, 0))
	if len(ps) != 1 || ps[0].ID != child.ID {
		t.Fatalf("esperava apenas child restante, veio %+v", ps)
	}
}
