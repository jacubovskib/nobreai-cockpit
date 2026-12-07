package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

type rotEnv struct {
	s                   *server
	st                  *store.Store
	now                 time.Time
	mapPath             string
	brav, nobre         string
	company             domain.Company
	proj, projOwn       domain.Project
	projDir, projOwnDir string
}

func newRotEnv(t *testing.T) *rotEnv {
	t.Helper()
	e := &rotEnv{now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	home := t.TempDir()
	e.mapPath = filepath.Join(t.TempDir(), "contas.map")
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e.st = st
	e.brav, e.nobre = filepath.Join(home, "brav"), filepath.Join(home, "nobre")
	for _, d := range []string{e.brav, e.nobre} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, ".credentials.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reg := accounts.Registry{DefaultName: "pessoal", Accounts: []accounts.Account{
		{Name: "bravonix", ConfigDir: e.brav}, {Name: "nobretech", ConfigDir: e.nobre}}}
	if err := st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	e.company, err = st.CreateCompany(domain.Company{Name: "Bravonix", AllowedProviders: []string{"claude"},
		ClaudeAccounts: []string{"bravonix", "nobretech"}})
	if err != nil {
		t.Fatal(err)
	}
	e.projDir, e.projOwnDir = filepath.Join(home, "w", "a"), filepath.Join(home, "w", "b")
	e.proj, _ = st.CreateProject("a", e.projDir)
	e.projOwn, _ = st.CreateProject("b", e.projOwnDir)
	for _, p := range []domain.Project{e.proj, e.projOwn} {
		if err := st.SetProjectCompany(p.ID, &e.company.ID); err != nil {
			t.Fatal(err)
		}
	}
	reg.Link(e.projOwn.ID, "pessoal")
	if err := st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	hub := NewHub()
	t.Cleanup(hub.Close)
	e.s = &server{st: st, hub: hub, deps: Deps{Home: home, AccountMap: e.mapPath, Hub: hub, Now: func() time.Time { return e.now }}}
	e.s.RefreshAccountMap()
	e.s.lastActive = e.s.activeCompanyAccounts()
	return e
}

func (e *rotEnv) reading(t *testing.T, dir string, pct float64, resets time.Time) {
	t.Helper()
	_, err := e.st.RecordPlanLimits(domain.PlanReading{Agent: "claude", Account: dir, At: e.now,
		FiveHour: &domain.PlanWindow{UsedPct: pct, ResetsAt: &resets}})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *rotEnv) mapEntry(t *testing.T, project string) string {
	t.Helper()
	ent, err := accounts.ReadMap(e.mapPath)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := accounts.Lookup(ent, project)
	return m.ConfigDir
}

func TestRotationAtivaSegueLimiteEVoltaNoReset(t *testing.T) {
	e := newRotEnv(t)
	cid := e.company.ID
	if got := e.s.activeCompanyAccounts()[cid]; got != "bravonix" {
		t.Fatalf("sem leitura: %q", got)
	}
	e.reading(t, e.brav, 91, e.now.Add(time.Hour))
	if got := e.s.activeCompanyAccounts()[cid]; got != "nobretech" {
		t.Fatalf("bravonix acima do limite: %q", got)
	}
	e.s.recheckRotation()
	if got := e.mapEntry(t, e.projDir); got != e.nobre {
		t.Fatalf("mapa aponta %q, quer %q", got, e.nobre)
	}
	if got := e.mapEntry(t, e.projOwnDir); got != "" {
		t.Fatalf("projeto com ligação própria saiu da conta dele: %q", got)
	}
	e.now = e.now.Add(2 * time.Hour) // passou do resets_at
	e.s.recheckRotation()
	if got := e.mapEntry(t, e.projDir); got != e.brav {
		t.Fatalf("depois do reset mapa aponta %q, quer %q", got, e.brav)
	}
}

func TestRotationSemTrocaFicaNaPrincipal(t *testing.T) {
	e := newRotEnv(t)
	set, _ := e.st.GetSettings()
	set.AccountSwitchPct = 0
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	e.reading(t, e.brav, 99, e.now.Add(time.Hour))
	if got := e.s.activeCompanyAccounts()[e.company.ID]; got != "bravonix" {
		t.Fatalf("troca desligada: %q", got)
	}
}

func TestRotationContaDeslogadaNaoEAtiva(t *testing.T) {
	e := newRotEnv(t)
	os.Remove(filepath.Join(e.brav, ".credentials.json"))
	if got := e.s.activeCompanyAccounts()[e.company.ID]; got != "nobretech" {
		t.Fatalf("principal deslogada: %q", got)
	}
}
