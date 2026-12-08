package api

import (
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

type assignEnv struct {
	*acctEnv
	nobretech, bravonix domain.Company
	p1, p2, p3          domain.Project
}

func newAssignEnv(t *testing.T) *assignEnv {
	t.Helper()
	e := &assignEnv{acctEnv: newAcctEnv(t)}
	reg := accounts.Registry{DefaultName: "pessoal", Accounts: []accounts.Account{
		{Name: "bravonix", ConfigDir: t.TempDir()}, {Name: "nobretech", ConfigDir: t.TempDir()}}}
	var err error
	if e.nobretech, err = e.st.CreateCompany(domain.Company{Name: "NobreTech", ClaudeAccounts: []string{"nobretech"}}); err != nil {
		t.Fatal(err)
	}
	if e.bravonix, err = e.st.CreateCompany(domain.Company{Name: "Bravonix"}); err != nil {
		t.Fatal(err)
	}
	e.p1, _ = e.st.CreateProject("p1", testpath.Abs("/w/p1"))
	e.p2, _ = e.st.CreateProject("p2", testpath.Abs("/w/p2"))
	e.p3, _ = e.st.CreateProject("p3", testpath.Abs("/w/p3"))
	reg.Link(e.p2.ID, "bravonix")  // ligado à conta, fora do pedido
	reg.Link(e.p3.ID, "nobretech") // ligado a outra conta
	if err := e.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *assignEnv) registry(t *testing.T) accounts.Registry {
	t.Helper()
	var r accounts.Registry
	if _, err := e.st.GetKV(accounts.RegistryKey, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *assignEnv) accountsOf(t *testing.T, c domain.Company) []string {
	t.Helper()
	got, err := e.st.GetCompany(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got.ClaudeAccounts
}

type compPos struct {
	ID       int64 `json:"id"`
	Position int   `json:"position"`
}

func TestAssignmentsOrdemETirar(t *testing.T) {
	e := newAssignEnv(t)
	body := map[string]any{"companies": []compPos{{e.nobretech.ID, 0}, {e.bravonix.ID, 0}}, "projects": []int64{}}
	// Bravonix na posição 1 da NobreTech.
	body["companies"] = []compPos{{e.nobretech.ID, 1}}
	code, out := e.do(t, "PUT", "/api/accounts/bravonix/assignments", body)
	if code != http.StatusOK || out["accounts"] == nil {
		t.Fatalf("code %d %v", code, out)
	}
	if got := e.accountsOf(t, e.nobretech); !slices.Equal(got, []string{"nobretech", "bravonix"}) {
		t.Fatalf("lista %v", got)
	}
	if got := e.accountsOf(t, e.bravonix); len(got) != 0 {
		t.Fatalf("bravonix %v", got)
	}
	// Sem a NobreTech no pedido, a conta sai da lista.
	code, out = e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"companies": []compPos{}, "projects": []int64{}})
	if code != http.StatusOK {
		t.Fatalf("code %d %v", code, out)
	}
	if got := e.accountsOf(t, e.nobretech); !slices.Equal(got, []string{"nobretech"}) {
		t.Fatalf("lista %v", got)
	}
	// Posição acima do tamanho é limitada; reinserir move.
	e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"companies": []compPos{{e.nobretech.ID, 9}}})
	e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"companies": []compPos{{e.nobretech.ID, 0}}})
	if got := e.accountsOf(t, e.nobretech); !slices.Equal(got, []string{"bravonix", "nobretech"}) {
		t.Fatalf("mover %v", got)
	}
}

func TestAssignmentsProjetos(t *testing.T) {
	e := newAssignEnv(t)
	code, out := e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"companies": []compPos{}, "projects": []int64{e.p1.ID}})
	if code != http.StatusOK {
		t.Fatalf("code %d %v", code, out)
	}
	r := e.registry(t)
	if r.Projects[idKey(e.p1.ID)] != "bravonix" {
		t.Fatalf("p1 %v", r.Projects)
	}
	if _, ok := r.Projects[idKey(e.p2.ID)]; ok {
		t.Fatalf("p2 devia perder a ligação: %v", r.Projects)
	}
	if r.Projects[idKey(e.p3.ID)] != "nobretech" {
		t.Fatalf("p3 mudou: %v", r.Projects)
	}
}

func TestAssignmentsEmpresaSemClaude(t *testing.T) {
	e := newAssignEnv(t)
	ag, err := e.st.CreateCompany(domain.Company{Name: "Agy", AllowedProviders: []string{"agy"}})
	if err != nil {
		t.Fatal(err)
	}
	code, out := e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{
		"companies": []compPos{{e.nobretech.ID, 1}, {ag.ID, 0}}, "projects": []int64{e.p1.ID}})
	if code != http.StatusBadRequest || out["error"] != "a empresa Agy não permite o Claude" {
		t.Fatalf("code %d %v", code, out)
	}
	if got := e.accountsOf(t, e.nobretech); !slices.Equal(got, []string{"nobretech"}) {
		t.Fatalf("lista mudou %v", got)
	}
	r := e.registry(t)
	if _, ok := r.Projects[idKey(e.p1.ID)]; ok || r.Projects[idKey(e.p2.ID)] != "bravonix" {
		t.Fatalf("projetos mudaram %v", r.Projects)
	}
}

func TestAssignmentsEntradasInvalidas(t *testing.T) {
	e := newAssignEnv(t)
	if code, _ := e.do(t, "PUT", "/api/accounts/fantasma/assignments", map[string]any{}); code != http.StatusNotFound {
		t.Fatalf("conta: %d", code)
	}
	if code, _ := e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"companies": []compPos{{9999, 0}}}); code != http.StatusBadRequest {
		t.Fatalf("empresa: %d", code)
	}
	if code, _ := e.do(t, "PUT", "/api/accounts/bravonix/assignments", map[string]any{"projects": []int64{9999}}); code != http.StatusBadRequest {
		t.Fatalf("projeto: %d", code)
	}
}

func idKey(id int64) string { return strconv.FormatInt(id, 10) }
