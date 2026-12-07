package agentcore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

type namedDriver struct {
	fakeDriver
	name string
}

func (d *namedDriver) Name() string { return d.name }

func TestHookBlocksDisallowedProvider(t *testing.T) {
	e, _ := newFake(t)
	d := &namedDriver{name: "agy"}
	core := New(e.st, e.c.deps, d)

	p := e.project(t)
	emp, err := e.st.CreateCompany(domain.Company{Name: "Bravonix", AllowedProviders: []string{"claude", "kiro"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetProjectCompany(p.ID, &emp.ID); err != nil {
		t.Fatal(err)
	}

	d.next = Event{Kind: Started, ProviderSessionID: "s1", Cwd: p.Path}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "SessionStart", AgentPID: 42}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); !strings.Contains(strings.Join(r.Context, "\n"), "Bravonix não permite o provider agy") {
		t.Fatalf("SessionStart sem aviso de provider proibido: %+v", r.Context)
	}

	d.next = Event{Kind: ToolBefore, ProviderSessionID: "s1", Cwd: p.Path, Tool: Tool{Kind: ToolRead, Path: "a.go"}}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "PreToolUse", AgentPID: 42}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); r.Block == nil || !strings.Contains(r.Block.Reason, "Bravonix") {
		t.Fatalf("ToolBefore deveria bloquear provider proibido, veio %+v", r)
	}
}

func TestHookBlocksWrongClaudeAccountInheritedFromCompany(t *testing.T) {
	e, _ := newFake(t)
	d := &namedDriver{name: "claude"}
	core := New(e.st, e.c.deps, d)

	p := e.project(t)
	empDir := filepath.Join(t.TempDir(), "empresa")
	reg := accounts.Registry{
		DefaultName: "pessoal",
		Accounts:    []accounts.Account{{Name: "empresa", ConfigDir: empDir}},
	}
	if err := e.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	emp, err := e.st.CreateCompany(domain.Company{Name: "Bravonix", AllowedProviders: []string{"claude"}, ClaudeAccount: "empresa"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetProjectCompany(p.ID, &emp.ID); err != nil {
		t.Fatal(err)
	}

	// Sessão aberta sem CLAUDE_CONFIG_DIR (conta padrão pessoal): Prompt e ToolBefore bloqueiam.
	d.next = Event{Kind: Started, ProviderSessionID: "s2", Cwd: p.Path}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "SessionStart", AgentPID: 43}); err != nil {
		t.Fatal(err)
	}
	d.next = Event{Kind: Prompt, ProviderSessionID: "s2", Cwd: p.Path, Prompt: "oi"}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "UserPromptSubmit", AgentPID: 43}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); r.HoldTurn == nil || !strings.Contains(r.HoldTurn.Reason, `"empresa"`) {
		t.Fatalf("Prompt no claude deveria bloquear conta errada, veio %+v", r)
	}

	d.next = Event{Kind: ToolBefore, ProviderSessionID: "s2", Cwd: p.Path, Tool: Tool{Kind: ToolRead, Path: "a.go"}}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "PreToolUse", AgentPID: 43}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); r.Block == nil || !strings.Contains(r.Block.Reason, `"empresa"`) {
		t.Fatalf("ToolBefore deveria bloquear conta errada, veio %+v", r)
	}

	// Com o CLAUDE_CONFIG_DIR da conta empresa: passa livremente.
	env := map[string]string{accounts.EnvVar: empDir}
	d.next = Event{Kind: Prompt, ProviderSessionID: "s2", Cwd: p.Path, Prompt: "oi"}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "UserPromptSubmit", AgentPID: 43, Env: env}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); r.HoldTurn != nil {
		t.Fatalf("conta certa não deveria bloquear Prompt: %+v", r)
	}
	d.next = Event{Kind: ToolBefore, ProviderSessionID: "s2", Cwd: p.Path, Tool: Tool{Kind: ToolRead, Path: "a.go"}}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "PreToolUse", AgentPID: 43, Env: env}); err != nil {
		t.Fatal(err)
	}
	if r := lastReply(t, &d.fakeDriver); r.Block != nil {
		t.Fatalf("conta certa não deveria bloquear ToolBefore: %+v", r)
	}
}

func TestHookAcceptsAnyCompanyAccountFromList(t *testing.T) {
	e, _ := newFake(t)
	d := &namedDriver{name: "claude"}
	core := New(e.st, e.c.deps, d)

	p := e.project(t)
	dirA, dirB, dirOut := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b"), filepath.Join(t.TempDir(), "fora")
	reg := accounts.Registry{DefaultName: "pessoal", Accounts: []accounts.Account{
		{Name: "a", ConfigDir: dirA}, {Name: "b", ConfigDir: dirB}, {Name: "fora", ConfigDir: dirOut}}}
	if err := e.st.PutKV(accounts.RegistryKey, reg); err != nil {
		t.Fatal(err)
	}
	emp, err := e.st.CreateCompany(domain.Company{Name: "Bravonix", AllowedProviders: []string{"claude"}, ClaudeAccounts: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetProjectCompany(p.ID, &emp.ID); err != nil {
		t.Fatal(err)
	}
	d.next = Event{Kind: Started, ProviderSessionID: "s3", Cwd: p.Path}
	if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "SessionStart", AgentPID: 44}); err != nil {
		t.Fatal(err)
	}
	prompt := func(dir string) Reply {
		d.next = Event{Kind: Prompt, ProviderSessionID: "s3", Cwd: p.Path, Prompt: "oi"}
		if _, err := core.Handle(context.Background(), adapter.HookCall{Event: "UserPromptSubmit", AgentPID: 44, Env: map[string]string{accounts.EnvVar: dir}}); err != nil {
			t.Fatal(err)
		}
		return lastReply(t, &d.fakeDriver)
	}
	for _, dir := range []string{dirA, dirB} {
		if r := prompt(dir); r.HoldTurn != nil {
			t.Fatalf("conta %s da lista não deveria bloquear: %+v", dir, r)
		}
	}
	if r := prompt(dirOut); r.HoldTurn == nil || !strings.Contains(r.HoldTurn.Reason, `"a"`) {
		t.Fatalf("conta fora da lista deveria bloquear, veio %+v", r)
	}
}
