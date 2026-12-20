package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
	"go.opentelemetry.io/otel/trace/noop"
)

// Exercita o mesmo despacho com subprocesso local e servidor compatível,
// sem credenciais nem tráfego para provedores reais.
func TestHybridDispatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture de processo POSIX")
	}
	a := newTestAPI(t)
	root := t.TempDir()
	s := server{st: a.st, deps: Deps{DataDir: root}}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	project, e := a.st.CreateProject("app", t.TempDir())
	must(e)
	c, e := a.st.CreateCard(domain.Card{Title: "Convites", ProjectID: project.ID})
	must(e)
	settings := domain.DefaultSettings()
	settings.Orchestration = true
	must(a.st.PutSettings(settings))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"api"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	bin := filepath.Join(root, "fixture")
	must(os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho '{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"cli\"}}'\necho '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":2}}'\n"), 0700))
	cfg := pilot{Project: project.Path, Files: runner.Scope{"invite.go": "back"}, Routes: []runner.Binding{
		{Provider: "codex", Model: "m", Binary: bin},
		{Provider: "compatible", Model: "m", Endpoint: srv.URL + "/v1/chat/completions", AccountID: 7},
	}}
	data, e := json.Marshal(cfg)
	must(e)
	must(os.Mkdir(filepath.Join(root, "orchestration"), 0700))
	must(os.WriteFile(filepath.Join(root, "orchestration", fmt.Sprintf("%d.json", project.ID)), data, 0600))
	in := o.Input{Project: project.ID, Title: c.Title, Card: c.Key, Policy: cfg.policyHash(), Options: o.Options{Budget: 100}, Prices: map[string]domain.Price{"m": {Model: "m", InputPerM: 1, OutputPerM: 1}}}
	run, e := s.st.NewOrchRun(c.ID, 1000000)
	must(e)
	routes := []domain.PersonaRoute{{Provider: "codex", Model: "m"}, {Provider: "compatible", Model: "m", AccountID: 7, AllowPaidFallback: true}}
	f := o.Flow{ID: run, Card: c.Key, Budget: 1000000, Plan: o.Plan{Hash: "v", Steps: []o.Step{{ID: "lead", Candidates: routes, PersonaID: 1, BudgetCents: 20}}}}
	exec := runner.Runner{Store: s.st, Tracer: noop.NewTracerProvider().Tracer("test")}
	call := func() (string, error) { return s.dispatchRoute(t.Context(), &f, in, cfg, exec, "demo") }
	if got, e := call(); e != nil || got != "cli" {
		t.Fatal(got, e)
	}
	must(os.WriteFile(bin, []byte("#!/bin/sh\necho invalid\n"), 0700))
	if _, e = call(); !errors.Is(e, runner.ErrUncertain) || calls.Load() != 0 {
		t.Fatal("repetiu após efeito incerto", e)
	}
	must(os.Rename(bin, bin+".offline"))
	routes[1].AllowPaidFallback = false
	if _, e = call(); !errors.Is(e, runner.ErrBlocked) || calls.Load() != 0 {
		t.Fatal("API sem consentimento", e)
	}
	routes[1].AllowPaidFallback = true
	if got, e := call(); e != nil || got != "api" || calls.Load() != 1 {
		t.Fatal(got, e, calls.Load())
	}
	var account int
	must(s.st.DB.QueryRow("SELECT account_id FROM orch_attempts WHERE provider='compatible'").Scan(&account))
	if account != 7 {
		t.Fatal(account)
	}
}
