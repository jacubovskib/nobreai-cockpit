package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

type planResp struct {
	FiveHour *struct {
		UsedPct    float64    `json:"used_pct"`
		ResetsAt   *time.Time `json:"resets_at"`
		ReceivedAt time.Time  `json:"received_at"`
		Expired    bool       `json:"expired"`
	} `json:"five_hour"`
	SevenDay *struct {
		UsedPct float64 `json:"used_pct"`
		Expired bool    `json:"expired"`
	} `json:"seven_day"`
	History map[string][]struct {
		At      time.Time `json:"at"`
		UsedPct float64   `json:"used_pct"`
	} `json:"history"`
	WarnPct  int    `json:"warn_pct"`
	Account  string `json:"account"`
	Accounts []struct {
		Name     string `json:"name"`
		Default  bool   `json:"default"`
		FiveHour *struct {
			UsedPct float64 `json:"used_pct"`
		} `json:"five_hour"`
		SevenDay *struct {
			UsedPct float64 `json:"used_pct"`
		} `json:"seven_day"`
	} `json:"accounts"`
	Providers []struct {
		Agent    string `json:"agent"`
		Group    string `json:"group"`
		FiveHour *struct {
			UsedPct float64 `json:"used_pct"`
			Expired bool    `json:"expired"`
		} `json:"five_hour"`
		SevenDay *struct {
			UsedPct float64 `json:"used_pct"`
			Expired bool    `json:"expired"`
		} `json:"seven_day"`
	} `json:"providers"`
	Refreshable bool `json:"refreshable"`
}

func TestPlanLimitsPostAndGet(t *testing.T) {
	a := newTestAPI(t)
	ch, cancel := a.hub.Subscribe()
	defer cancel()
	reset := testNow.Add(2 * time.Hour).Unix()
	body := map[string]any{"session_id": "s1", "rate_limits": map[string]any{
		"five_hour": map[string]any{"used_percentage": 23.5, "resets_at": reset},
		"seven_day": map[string]any{"used_percentage": 41, "resets_at": testNow.Add(72 * time.Hour).Unix(), "spend_limit": map[string]any{"x": 1}},
		"extra":     map[string]any{"foo": "bar"},
	}}
	if rec := a.do(t, "POST", "/api/plan-limits", body, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	select {
	case k := <-ch:
		if k != "plan" {
			t.Fatalf("hub = %q", k)
		}
	case <-time.After(time.Second):
		t.Fatal("sem publicação plan")
	}
	rec := a.do(t, "GET", "/api/plan-limits?hours=24", nil, 0)
	if rec.Code != 200 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	p := decode[planResp](t, rec)
	if p.FiveHour == nil || p.FiveHour.UsedPct != 23.5 || p.FiveHour.Expired || p.FiveHour.ResetsAt.Unix() != reset {
		t.Fatalf("five_hour = %+v", p.FiveHour)
	}
	if p.SevenDay == nil || p.SevenDay.UsedPct != 41 {
		t.Fatalf("seven_day = %+v", p.SevenDay)
	}
	if len(p.History["five_hour"]) != 1 || len(p.History["seven_day"]) != 1 || p.WarnPct != 80 {
		t.Fatalf("history/warn = %+v", p)
	}
	// Mesma leitura de novo (sessão ociosa) ou menor: vigente igual, sem publicar.
	a.do(t, "POST", "/api/plan-limits", body, 0)
	body["rate_limits"].(map[string]any)["five_hour"] = map[string]any{"used_percentage": 10, "resets_at": reset}
	a.do(t, "POST", "/api/plan-limits", body, 0)
	select {
	case k := <-ch:
		t.Fatalf("publicou %q sem mudança da vigente", k)
	case <-time.After(100 * time.Millisecond):
	}
	// Valor maior muda a vigente: publica.
	body["rate_limits"].(map[string]any)["five_hour"] = map[string]any{"used_percentage": 30, "resets_at": reset}
	a.do(t, "POST", "/api/plan-limits", body, 0)
	select {
	case k := <-ch:
		if k != "plan" {
			t.Fatalf("hub = %q", k)
		}
	case <-time.After(time.Second):
		t.Fatal("sem publicação plan")
	}
}

func TestPlanLimitsGetEmptyAndExpired(t *testing.T) {
	a := newTestAPI(t)
	p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits", nil, 0))
	if p.FiveHour != nil || p.SevenDay != nil || p.History["five_hour"] == nil || len(p.History["seven_day"]) != 0 {
		t.Fatalf("vazio = %+v", p)
	}
	raw := a.do(t, "GET", "/api/plan-limits", nil, 0).Body.String()
	if !strings.Contains(raw, `"five_hour":null`) || !strings.Contains(raw, `"five_hour":[]`) {
		t.Fatalf("json = %s", raw)
	}
	a.do(t, "POST", "/api/plan-limits", map[string]any{"rate_limits": map[string]any{
		"five_hour": map[string]any{"used_percentage": 95, "resets_at": testNow.Add(-time.Minute).Unix()}}}, 0)
	p = decode[planResp](t, a.do(t, "GET", "/api/plan-limits", nil, 0))
	if p.FiveHour == nil || !p.FiveHour.Expired {
		t.Fatalf("expirada = %+v", p.FiveHour)
	}
}

func TestPlanLimitsValidation(t *testing.T) {
	a := newTestAPI(t)
	post := func(rl map[string]any) {
		t.Helper()
		if rec := a.do(t, "POST", "/api/plan-limits", map[string]any{"session_id": "s", "rate_limits": rl}, 0); rec.Code != 204 {
			t.Fatalf("POST = %d %s", rec.Code, rec.Body)
		}
	}
	post(map[string]any{"five_hour": map[string]any{"used_percentage": 101}, "seven_day": map[string]any{"used_percentage": -1}})
	post(map[string]any{"five_hour": map[string]any{"resets_at": 5}})
	post(nil)
	if rec := a.do(t, "POST", "/api/plan-limits", map[string]any{"session_id": "s"}, 0); rec.Code != 204 {
		t.Fatalf("sem rate_limits = %d", rec.Code)
	}
	p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits", nil, 0))
	if p.FiveHour != nil || p.SevenDay != nil {
		t.Fatalf("nada deveria ser gravado: %+v %+v", p.FiveHour, p.SevenDay)
	}
	// Janela válida com resets_at inválido (fracionário/negativo): grava sem reinício.
	post(map[string]any{"five_hour": map[string]any{"used_percentage": 100, "resets_at": 1.5}, "seven_day": map[string]any{"used_percentage": 0, "resets_at": -3}})
	p = decode[planResp](t, a.do(t, "GET", "/api/plan-limits", nil, 0))
	if p.FiveHour == nil || p.FiveHour.UsedPct != 100 || p.FiveHour.ResetsAt != nil || p.SevenDay == nil || p.SevenDay.UsedPct != 0 {
		t.Fatalf("limites 0 e 100 = %+v %+v", p.FiveHour, p.SevenDay)
	}
	if rec := a.do(t, "GET", "/api/plan-limits?hours=0", nil, 0); rec.Code != 400 {
		t.Fatalf("hours=0 = %d", rec.Code)
	}
	if rec := a.do(t, "GET", "/api/plan-limits?project=abc", nil, 0); rec.Code != 400 {
		t.Fatalf("project=abc = %d", rec.Code)
	}
}

func TestPlanLimitsPerAccountAndProject(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	a := &testAPI{st: st, h: New(st, Deps{Now: func() time.Time { return testNow }, Hub: hub, Home: home}), hub: hub}
	bravDir := filepath.Join(home, ".nobre", "contas", "bravonix")

	pNobre, err := a.st.CreateProject("nobretech", filepath.Join(home, "nobretech"))
	if err != nil {
		t.Fatal(err)
	}
	pBrav, err := a.st.CreateProject("bravonix", filepath.Join(home, "bravonix"))
	if err != nil {
		t.Fatal(err)
	}
	pBravSub, _, err := a.st.CreateChild("bravonix-api", filepath.Join(home, "bravonix", "api"), pBrav.ID)
	if err != nil {
		t.Fatal(err)
	}

	reg := accounts.Registry{
		DefaultName: "nobretech",
		Accounts:    []accounts.Account{{Name: "bravonix", ConfigDir: bravDir, CreatedAt: testNow}},
		Projects:    map[string]string{strconv.FormatInt(pBrav.ID, 10): "bravonix"},
	}
	if err := a.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}

	reset := testNow.Add(2 * time.Hour).Unix()
	resetW := testNow.Add(72 * time.Hour).Unix()

	// Nobretech (conta padrão, sem config_dir): 85% / 92%.
	if rec := a.do(t, "POST", "/api/plan-limits", map[string]any{
		"session_id": "s-nobre",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 85, "resets_at": reset},
			"seven_day": map[string]any{"used_percentage": 92, "resets_at": resetW},
		},
	}, 0); rec.Code != 204 {
		t.Fatalf("POST nobre = %d %s", rec.Code, rec.Body)
	}

	// Antes de qualquer leitura da bravonix, filtrar por bravonix NÃO mostra nobretech.
	p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits?project="+strconv.FormatInt(pBrav.ID, 10), nil, 0))
	if p.Account != "bravonix" || p.FiveHour != nil || p.SevenDay != nil {
		t.Fatalf("bravonix sem leitura vazou outra conta: %+v", p)
	}

	// Bravonix envia leitura própria (12% / 5%): não mistura com nobretech.
	if rec := a.do(t, "POST", "/api/plan-limits", map[string]any{
		"session_id": "s-brav",
		"config_dir": bravDir,
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 12, "resets_at": reset},
			"seven_day": map[string]any{"used_percentage": 5, "resets_at": resetW},
		},
	}, 0); rec.Code != 204 {
		t.Fatalf("POST brav = %d %s", rec.Code, rec.Body)
	}

	// Leitura com config_dir apontando para ~/.claude cai na conta padrão (nobretech).
	if rec := a.do(t, "POST", "/api/plan-limits", map[string]any{
		"session_id": "s-nobre-2",
		"config_dir": filepath.Join(home, ".claude"),
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 88, "resets_at": reset},
		},
	}, 0); rec.Code != 204 {
		t.Fatalf("POST default dir = %d %s", rec.Code, rec.Body)
	}

	// Projeto bravonix (e subprojeto herdando) devolve só bravonix.
	for _, id := range []int64{pBrav.ID, pBravSub.ID} {
		p = decode[planResp](t, a.do(t, "GET", "/api/plan-limits?project="+strconv.FormatInt(id, 10), nil, 0))
		if p.Account != "bravonix" || p.FiveHour == nil || p.FiveHour.UsedPct != 12 || p.SevenDay == nil || p.SevenDay.UsedPct != 5 {
			t.Fatalf("project %d = %+v", id, p)
		}
		if len(p.Accounts) != 1 || p.Accounts[0].Name != "bravonix" {
			t.Fatalf("accounts for project %d = %+v", id, p.Accounts)
		}
	}

	// Projeto nobretech devolve só nobretech (88% / 92%).
	p = decode[planResp](t, a.do(t, "GET", "/api/plan-limits?project="+strconv.FormatInt(pNobre.ID, 10), nil, 0))
	if p.Account != "nobretech" || p.FiveHour == nil || p.FiveHour.UsedPct != 88 || p.SevenDay == nil || p.SevenDay.UsedPct != 92 {
		t.Fatalf("project nobretech = %+v", p)
	}

	// Sem filtro de projeto ("Todos"): devolve as duas contas em accounts.
	all := decode[planResp](t, a.do(t, "GET", "/api/plan-limits", nil, 0))
	if len(all.Accounts) != 2 || all.Accounts[0].Name != "nobretech" || all.Accounts[1].Name != "bravonix" {
		t.Fatalf("all accounts = %+v", all.Accounts)
	}
	if all.Accounts[0].FiveHour.UsedPct != 88 || all.Accounts[1].FiveHour.UsedPct != 12 {
		t.Fatalf("all values = %+v", all.Accounts)
	}

	// Alertas na overview nomeiam a conta quando há mais de uma.
	ov := decode[Overview](t, a.do(t, "GET", "/api/overview", nil, 0))
	var planAlerts []Alert
	for _, al := range ov.Alerts {
		if al.Kind == "plan_limit" {
			planAlerts = append(planAlerts, al)
		}
	}
	if len(planAlerts) != 2 {
		t.Fatalf("esperava 2 alertas (só nobretech acima de 80%%): %+v", planAlerts)
	}
	for _, al := range planAlerts {
		if al.Account != "nobretech" || !strings.Contains(al.Text, "(nobretech)") {
			t.Fatalf("alerta sem nome da conta: %+v", al)
		}
	}

	// Filtro por ?account= inválido dá 404.
	if rec := a.do(t, "GET", "/api/plan-limits?account=inexistente", nil, 0); rec.Code != 404 {
		t.Fatalf("account inexistente = %d", rec.Code)
	}
}

func TestPlanLimitsAntigravityCompanyFilterAlertsAndRefresh(t *testing.T) {
	refreshed := false
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	a := &testAPI{
		st:  st,
		hub: hub,
		h: New(st, Deps{
			Now: func() time.Time { return testNow },
			Hub: hub,
			RefreshPlan: func(ctx context.Context) error {
				refreshed = true
				return nil
			},
		}),
	}
	rs5 := testNow.Add(2 * time.Hour).Unix()
	rsW := testNow.Add(5 * 24 * time.Hour).Unix()

	// Envia leitura do Antigravity acima do aviso (85%) em "Gemini Models".
	rec := a.do(t, "POST", "/api/plan-limits", map[string]any{
		"agent": "agy",
		"group": "Gemini Models",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 85, "resets_at": rs5},
			"seven_day": map[string]any{"used_percentage": 22, "resets_at": rsW},
		},
	}, 0)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST agy plan-limits = %d %s", rec.Code, rec.Body)
	}

	p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits?hours=24", nil, 0))
	if !p.Refreshable {
		t.Fatal("esperava refreshable=true")
	}
	if len(p.Providers) != 1 || p.Providers[0].Agent != "agy" || p.Providers[0].Group != "Gemini Models" || p.Providers[0].FiveHour.UsedPct != 85 {
		t.Fatalf("providers = %+v", p.Providers)
	}

	// Overview gera alerta plan_limit do Antigravity.
	ov := decode[Overview](t, a.do(t, "GET", "/api/overview", nil, 0))
	foundAgyAlert := false
	for _, al := range ov.Alerts {
		if al.Kind == "plan_limit" && al.Agent == "agy" && strings.Contains(al.Text, "Antigravity (Gemini Models)") {
			foundAgyAlert = true
		}
	}
	if !foundAgyAlert {
		t.Fatalf("esperava alerta plan_limit do agy, veio: %+v", ov.Alerts)
	}

	// Empresa que só permite Claude oculta providers do Antigravity e alertas do agy.
	onlyClaude, err := a.st.CreateCompany(domain.Company{Name: "SoClaude", AllowedProviders: []string{"claude"}})
	if err != nil {
		t.Fatal(err)
	}
	pFiltered := decode[planResp](t, a.do(t, "GET", "/api/plan-limits?company="+strconv.FormatInt(onlyClaude.ID, 10), nil, 0))
	if len(pFiltered.Providers) != 0 {
		t.Fatalf("SoClaude não deveria ver providers agy: %+v", pFiltered.Providers)
	}
	ovFiltered := decode[Overview](t, a.do(t, "GET", "/api/overview?company="+strconv.FormatInt(onlyClaude.ID, 10), nil, 0))
	for _, al := range ovFiltered.Alerts {
		if al.Kind == "plan_limit" && al.Agent == "agy" {
			t.Fatalf("SoClaude não deveria ver alerta agy: %+v", al)
		}
	}

	// POST /api/plan-limits/refresh aciona RefreshPlan.
	rec = a.do(t, "POST", "/api/plan-limits/refresh", nil, 0)
	if rec.Code != http.StatusOK || !refreshed {
		t.Fatalf("refresh = %d, refreshed=%v", rec.Code, refreshed)
	}
}

// O Codex entra no medidor e nos alertas do plano como o Antigravity (sem
// grupos), e a política da empresa vale para ele pelo nome.
func TestPlanLimitsCodexMedidorAlertasEEmpresa(t *testing.T) {
	a := newTestAPI(t)
	rs5 := testNow.Add(2 * time.Hour)
	rsW := testNow.Add(5 * 24 * time.Hour)
	if _, err := a.st.RecordPlanLimits(domain.PlanReading{
		Agent: "codex", SessionID: "codex:1", At: testNow.Add(-2 * time.Minute),
		FiveHour: &domain.PlanWindow{UsedPct: 85, ResetsAt: &rs5},
		SevenDay: &domain.PlanWindow{UsedPct: 10, ResetsAt: &rsW},
	}); err != nil {
		t.Fatal(err)
	}

	p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits?hours=24", nil, 0))
	if len(p.Providers) != 1 || p.Providers[0].Agent != "codex" || p.Providers[0].Group != "" ||
		p.Providers[0].FiveHour == nil || p.Providers[0].FiveHour.UsedPct != 85 ||
		p.Providers[0].SevenDay == nil || p.Providers[0].SevenDay.UsedPct != 10 {
		t.Fatalf("providers = %+v", p.Providers)
	}

	// A 100%, o alerta plan_limit do Codex aparece.
	if _, err := a.st.RecordPlanLimits(domain.PlanReading{
		Agent: "codex", SessionID: "codex:1", At: testNow,
		FiveHour: &domain.PlanWindow{UsedPct: 100, ResetsAt: &rs5},
	}); err != nil {
		t.Fatal(err)
	}
	codexAlert := func(path string) *Alert {
		t.Helper()
		ov := decode[Overview](t, a.do(t, "GET", path, nil, 0))
		for _, al := range ov.Alerts {
			if al.Kind == "plan_limit" && al.Agent == "codex" {
				al := al
				return &al
			}
		}
		return nil
	}
	al := codexAlert("/api/overview")
	if al == nil || al.Account != "" || !strings.HasPrefix(al.Text, "Codex — Sessão de 5 h em 100%") {
		t.Fatalf("alerta do Codex = %+v", al)
	}

	// Empresa que permite o Codex: medidor e alerta continuam.
	comCodex, err := a.st.CreateCompany(domain.Company{Name: "ComCodex", AllowedProviders: []string{"claude", "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	q := "?company=" + strconv.FormatInt(comCodex.ID, 10)
	if p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits"+q, nil, 0)); len(p.Providers) != 1 || p.Providers[0].Agent != "codex" {
		t.Fatalf("ComCodex providers = %+v", p.Providers)
	}
	if codexAlert("/api/overview"+q) == nil {
		t.Fatal("ComCodex deveria ver o alerta do Codex")
	}

	// Empresa que não permite o Codex: nenhum dos dois.
	semCodex, err := a.st.CreateCompany(domain.Company{Name: "SemCodex", AllowedProviders: []string{"claude", "agy"}})
	if err != nil {
		t.Fatal(err)
	}
	q = "?company=" + strconv.FormatInt(semCodex.ID, 10)
	if p := decode[planResp](t, a.do(t, "GET", "/api/plan-limits"+q, nil, 0)); len(p.Providers) != 0 {
		t.Fatalf("SemCodex não deveria ver o Codex no medidor: %+v", p.Providers)
	}
	if al := codexAlert("/api/overview" + q); al != nil {
		t.Fatalf("SemCodex não deveria ver alerta do Codex: %+v", al)
	}
}
