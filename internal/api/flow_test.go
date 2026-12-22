package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func TestLiveFlowLocalPilot(t *testing.T) { exercisePilot(t, false, false, false) }

// Sem resultado válido, a execução bloqueia antes de chamar o modelo de QA.
func TestQAInconclusive(t *testing.T) { exercisePilot(t, true, true, false) }
func TestQACycle(t *testing.T) {
	if os.Getenv("NOBRE_TEST_BWRAP") != "1" {
		t.Skip("integração com Bubblewrap")
	}
	exercisePilot(t, true, false, false)
}
func exercisePilot(t *testing.T, isolated, blank, team bool) {
	a := newTestAPI(t)
	root := t.TempDir()
	repo := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, b)
		}
	}
	git("init", "-q")
	if isolated {
		body := `import unittest, pathlib
class Invite(unittest.TestCase):
 def test_fix(self):
  self.assertEqual(pathlib.Path("invite.go").read_text(), "corrigido")
`
		if blank {
			body = "\n"
		}
		must(os.WriteFile(filepath.Join(repo, "test_invite.py"), []byte(body), 0600))
		git("add", "test_invite.py")
	}
	git("-c", "user.email=local@example.invalid", "-c", "user.name=Test", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "base")
	p, e := a.st.CreateProject("app", repo)
	must(e)
	c, e := a.st.CreateCard(domain.Card{Title: "Convites", ProjectID: p.ID})
	must(e)
	st := domain.DefaultSettings()
	st.Orchestration = true
	must(a.st.PutSettings(st))
	must(a.st.PutPrice(domain.Price{Model: "demo", InputPerM: 1, OutputPerM: 1}))
	for _, role := range []string{"lead", "arch", "engineer", "qa"} {
		v, e := a.st.ChangePersona(role, store.PersonaChange{Project: p.ID, Action: "create", Profile: domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "litellm", Model: "demo"}}}}})
		must(e)
		_, e = a.st.ChangePersona("on"+role, store.PersonaChange{Project: p.ID, Action: "activate", ID: v.ID, Role: role, Revision: 1})
		must(e)
	}
	var count atomic.Int32
	started := make(chan struct{})
	hold := make(chan struct{})
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := count.Add(1)
		// A falha do teste local substitui a sexta chamada ao modelo.
		if isolated && n >= 6 {
			n++
		}
		d := o.Delivery{Summary: "ok", Outcome: "pass"}
		switch n {
		case 11:
			close(started)
			select {
			case <-hold:
			case <-time.After(5 * time.Second):
			}
			return
		case 1:
			d = o.Delivery{Summary: "Quem recebe?", Outcome: "question", Target: "Produto"}
		case 4:
			d.Files = map[string]string{"invite.go": "primeira versão"}
		case 6:
			d = o.Delivery{Summary: "Falta verificação", Outcome: "fix", Target: "back"}
		case 7:
			d.Files = map[string]string{"invite.go": "corrigido"}
		}
		raw, _ := json.Marshal(d)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n", raw)
	}))
	defer llm.Close()
	defer close(hold)
	tech, product := strings.Repeat("a", 32), strings.Repeat("b", 32)
	cfg := pilot{Project: repo, Endpoint: llm.URL + "/v1/chat/completions", Model: "demo", Files: runner.Scope{"invite.go": "back"}, Signers: []signer{{"Dev", "Tecnologia", fmt.Sprintf("%x", sha256.Sum256([]byte(tech)))}, {"PM", "Produto", fmt.Sprintf("%x", sha256.Sum256([]byte(product)))}}}
	if isolated {
		cfg.Files["test_invite.py"] = "read"
		cfg.Checks = []o.Check{{File: "test_invite.py", Target: "back", Seconds: 5}}
	}
	raw, e := json.Marshal(cfg)
	must(e)
	must(os.MkdirAll(filepath.Join(root, "orchestration"), 0700))
	must(os.WriteFile(filepath.Join(root, "orchestration", fmt.Sprintf("%d.json", p.ID)), raw, 0600))
	sink := &teamDecider{}
	a.h = New(a.st, Deps{DataDir: root, Hub: a.hub, Git: gitinfo.Exec{}, FlowContext: t.Context(), Team: sink})
	if sink.decide == nil {
		t.Fatal("a API não ligou a aplicação das decisões do time")
	}
	path := "/api/cards/" + c.Key
	options := o.Options{Scope: "back", Level: "N2", Budget: 100}
	cmd := flowCommand{Options: options, Key: "plan"}
	plan := decode[o.Plan](t, a.do(t, "POST", path+"/plans", cmd, 0))
	if !plan.Executable {
		t.Fatalf("plano indisponível %+v", plan)
	}
	cmd.Key = "start"
	cmd.Hash = plan.Hash
	post := func(url, key string, code int) o.Flow {
		t.Helper()
		data, e := json.Marshal(cmd)
		must(e)
		req := httptest.NewRequest("POST", url, bytes.NewReader(data))
		req.Host = "127.0.0.1:7420"
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("%s %d %s", url, rec.Code, rec.Body)
		}
		if code != 200 {
			return o.Flow{}
		}
		return decode[o.Flow](t, rec)
	}
	post(path+"/runs", "", 403)
	f := post(path+"/runs", tech, 200)
	cmd.Key = "duplicate"
	post(path+"/runs", tech, 409)
	wait := func(state string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			f, e = a.st.Flow(f.ID)
			must(e)
			if f.State == state {
				return
			}
			if f.State == o.Reconciling {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("esperava %s, estado %s, histórico %+v", state, f.State, f.History)
	}
	wait(o.Waiting)
	if !f.Question || count.Load() != 1 {
		t.Fatal(f)
	}
	decisions := fmt.Sprintf("/api/runs/%d/decisions", f.ID)
	cmd = flowCommand{Action: "answer", Digest: f.Digest, Version: f.Version, Comment: "Membros"}
	post(decisions, tech, 409)
	post(decisions, product, 200)
	for _, step := range []string{"arch", "summary"} {
		wait(o.Waiting)
		if f.Current().ID != step {
			t.Fatal(f)
		}
		if team {
			if teamDecisions(t, a, sink, c.ID, &f, step, &count) {
				return
			}
			continue
		}
		cmd = flowCommand{Action: "approve", Version: f.Version, Digest: f.Digest}
		f = post(decisions, product, 200)
		post(decisions, tech, 409)
		cmd.Version = f.Version
		f = post(decisions, tech, 200)
		if blank {
			wait(o.Reconciling)
			if len(f.Evidence) != 1 || f.Evidence[0].Exit != -1 || f.Evidence[0].Tree != f.Tree || f.Current().ID != "qa" || count.Load() != 5 {
				t.Fatal(f.Evidence, f.Current().ID, count.Load())
			}
			return
		}
	}
	wait(o.Completed)
	calls := int32(10)
	if isolated {
		calls = 9
		if len(f.Evidence) != 2 || f.Evidence[0].Exit != 1 || f.Evidence[1].Exit != 0 || f.Evidence[0].Tree == f.Evidence[1].Tree || f.Tree != f.Evidence[1].Tree {
			t.Fatal(f.Evidence)
		}
	}
	if f.Failures != 1 || count.Load() != calls || f.Spent != int64(calls)*7 || f.Reserved != 0 {
		t.Fatal(f, count.Load())
	}
	contents, e := os.ReadFile(filepath.Join(f.Worktree, "invite.go"))
	must(e)
	if string(contents) != "corrigido" {
		t.Fatal(string(contents))
	}
	if _, e = os.Stat(filepath.Join(repo, "invite.go")); !os.IsNotExist(e) {
		t.Fatal("checkout principal alterado")
	}

	cmd = flowCommand{Options: options, Key: "second-run", Hash: plan.Hash}
	f = post(path+"/runs", tech, 200)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("etapa não iniciada")
	}
	wait(o.Running)
	cmd = flowCommand{Action: "cancel", Version: f.Version}
	actions := fmt.Sprintf("/api/runs/%d/actions", f.ID)
	post(actions, product, 403)
	f = post(actions, tech, 200)
	if f.State != o.Cancelled || f.Reserved <= 0 {
		t.Fatal("cancelamento deve preservar a reserva pendente", f)
	}
}
