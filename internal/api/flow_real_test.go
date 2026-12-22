package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Validação com os CLIs de assinatura instalados. Consome cota da conta e por
// isso só roda a pedido:
//
//	NOBRE_TEST_REAL_CLI=1 NOBRE_TEST_BWRAP=1 go test ./internal/api -run TestRealCLIPilot -count=1 -v -timeout 40m
//
// NOBRE_TEST_CLAUDE_MODEL e NOBRE_TEST_CODEX_MODEL trocam os modelos.
func TestRealCLIPilot(t *testing.T) {
	if os.Getenv("NOBRE_TEST_REAL_CLI") != "1" {
		t.Skip("execução real com Claude Code e Codex")
	}
	env := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}
	claude, e := exec.LookPath("claude")
	if e != nil {
		t.Skip("claude ausente")
	}
	codex, e := exec.LookPath("codex")
	if e != nil {
		t.Skip("codex ausente")
	}
	claudeModel, codexModel := env("NOBRE_TEST_CLAUDE_MODEL", "claude-haiku-5-5"), env("NOBRE_TEST_CODEX_MODEL", "gpt-6.3-astra")
	a := newTestAPI(t)
	root, repo := t.TempDir(), t.TempDir()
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
	must(os.WriteFile(filepath.Join(repo, "invites.py"), []byte("def invite(emails, member):\n    raise NotImplementedError\n"), 0600))
	must(os.WriteFile(filepath.Join(repo, "test_invites.py"), []byte(`import unittest
import invites
class Invite(unittest.TestCase):
 def test_new(self):
  self.assertEqual(invites.invite(["a@x.io"], "ana@x.io"), {"sent": ["a@x.io"], "duplicates": []})
 def test_duplicate(self):
  self.assertEqual(invites.invite(["a@x.io", "A@x.io ", "b@x.io"], "ana@x.io"), {"sent": ["a@x.io", "b@x.io"], "duplicates": ["a@x.io"]})
 def test_self(self):
  with self.assertRaises(ValueError): invites.invite(["ana@x.io"], "ana@x.io")
`), 0600))
	git("add", ".")
	git("-c", "user.email=local@example.invalid", "-c", "user.name=Test", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	p, e := a.st.CreateProject("convites", repo)
	must(e)
	c, e := a.st.CreateCard(domain.Card{Title: "Convidar membros por e-mail", ProjectID: p.ID,
		Goal:     "Implementar invites.invite(emails, member) em Python. Normaliza cada e-mail (sem espaços, minúsculas). Devolve {\"sent\": [...], \"duplicates\": [...]} na ordem de chegada, com cada repetido listado uma vez em duplicates. Convidar o próprio member levanta ValueError.",
		DoneWhen: "test_invites.py passa sem alterações no teste."})
	must(e)
	st := domain.DefaultSettings()
	st.Orchestration = true
	must(a.st.PutSettings(st))
	cents := func(v float64) *float64 { return &v }
	must(a.st.PutPrice(domain.Price{Model: claudeModel, InputPerM: 0.1, OutputPerM: 0.5, CacheWritePerM: cents(0.125), CacheReadPerM: cents(0.01)}))
	must(a.st.PutPrice(domain.Price{Model: codexModel, InputPerM: 8, OutputPerM: 40, CacheWritePerM: cents(10), CacheReadPerM: cents(0.4)}))
	routes := map[string]domain.PersonaRoute{"lead": {Provider: "claude", Model: claudeModel}, "arch": {Provider: "codex", Model: codexModel}, "engineer": {Provider: "claude", Model: claudeModel}, "qa": {Provider: "codex", Model: codexModel}}
	for _, role := range []string{"lead", "arch", "engineer", "qa"} {
		v, e := a.st.ChangePersona(role, store.PersonaChange{Project: p.ID, Action: "create", Profile: domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {routes[role]}}}})
		must(e)
		_, e = a.st.ChangePersona("on"+role, store.PersonaChange{Project: p.ID, Action: "activate", ID: v.ID, Role: role, Revision: 1})
		must(e)
	}
	tech, product := strings.Repeat("a", 32), strings.Repeat("b", 32)
	keys := map[string]string{"Tecnologia": tech, "Produto": product}
	cfg := pilot{Project: repo, Files: runner.Scope{"invites.py": "back", "test_invites.py": "read"},
		Routes:  []runner.Binding{{Provider: "claude", Model: claudeModel, Binary: claude}, {Provider: "codex", Model: codexModel, Binary: codex}},
		Signers: []signer{{"Dev", "Tecnologia", fmt.Sprintf("%x", sha256.Sum256([]byte(tech)))}, {"PM", "Produto", fmt.Sprintf("%x", sha256.Sum256([]byte(product)))}}}
	if os.Getenv("NOBRE_TEST_BWRAP") == "1" {
		cfg.Checks = []o.Check{{File: "test_invites.py", Target: "back", Seconds: 15}}
	}
	raw, e := json.Marshal(cfg)
	must(e)
	must(os.MkdirAll(filepath.Join(root, "orchestration"), 0700))
	must(os.WriteFile(filepath.Join(root, "orchestration", fmt.Sprintf("%d.json", p.ID)), raw, 0600))
	a.h = New(a.st, Deps{DataDir: root, Hub: a.hub, Git: gitinfo.Exec{}, FlowContext: t.Context()})
	post := func(url, key string, cmd flowCommand) (int, []byte) {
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
		return rec.Code, rec.Body.Bytes()
	}
	path := "/api/cards/" + c.Key
	options := o.Options{Scope: "back", Level: "N2", Budget: 20_000_000}
	plan := decode[o.Plan](t, a.do(t, "POST", path+"/plans", flowCommand{Options: options, Key: "plan"}, 0))
	if !plan.Executable {
		t.Fatalf("plano indisponível %+v", plan)
	}
	for _, s := range plan.Steps {
		t.Logf("plano %s · %s %s", s.ID, s.Provider, s.Model)
	}
	code, body := post(path+"/runs", tech, flowCommand{Options: options, Key: "start", Hash: plan.Hash})
	if code != 200 {
		t.Fatalf("início %d %s", code, body)
	}
	var f o.Flow
	must(json.Unmarshal(body, &f))
	decisions := fmt.Sprintf("/api/runs/%d/decisions", f.ID)
	deadline, seen := time.Now().Add(35*time.Minute), 0
	for time.Now().Before(deadline) {
		f, e = a.st.Flow(f.ID)
		must(e)
		for ; seen < len(f.History); seen++ {
			h := f.History[seen]
			t.Logf("%s %-8s %-10s %s %s · %s", h.At.Format("15:04:05"), h.Step, h.Kind, h.Actor, h.Role, strings.ReplaceAll(h.Detail, "\n", " ⏎ "))
		}
		if f.State == o.Completed || f.State == o.Reconciling || f.State == o.Paused || f.State == o.Cancelled {
			break
		}
		if f.State != o.Waiting || len(f.Pending) == 0 {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		role := f.Pending[0]
		cmd := flowCommand{Action: "approve", Version: f.Version, Digest: f.Digest}
		if f.Question {
			cmd.Action, cmd.Comment = "answer", "Siga o objetivo e o critério do card. Em caso de dúvida, escolha a opção mais simples que faça o teste passar."
		}
		if keys[role] == "" {
			t.Fatalf("sem signatário para %s", role)
		}
		if code, body = post(decisions, keys[role], cmd); code != 200 {
			t.Fatalf("decisão de %s: %d %s", role, code, body)
		}
	}
	for _, ev := range f.Evidence {
		t.Logf("QA isolado %s · saída %d · %d ms · versão %.10s", ev.File, ev.Exit, ev.Millis, ev.Tree)
	}
	t.Logf("estado %s · gasto %d µUSD · reservado %d · reprovações %d · worktree %s", f.State, f.Spent, f.Reserved, f.Failures, f.Worktree)
	if f.Worktree != "" {
		if got, e := os.ReadFile(filepath.Join(f.Worktree, "invites.py")); e == nil {
			t.Logf("invites.py:\n%s", got)
		}
	}
	if f.State != o.Completed {
		t.Fatalf("execução não concluída: %s", f.State)
	}
	if f.Spent <= 0 || f.Reserved != 0 {
		t.Fatalf("medição inconsistente: gasto %d, reservado %d", f.Spent, f.Reserved)
	}
	if base, e := os.ReadFile(filepath.Join(repo, "invites.py")); e != nil || !strings.Contains(string(base), "NotImplementedError") {
		t.Fatal("checkout principal alterado")
	}
	if len(cfg.Checks) > 0 && (len(f.Evidence) == 0 || f.Evidence[len(f.Evidence)-1].Exit != 0 || f.Evidence[len(f.Evidence)-1].Tree != f.Tree) {
		t.Fatal("a versão final não tem teste isolado aprovado")
	}
}
