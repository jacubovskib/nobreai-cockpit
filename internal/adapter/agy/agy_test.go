package agy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore/contracttest"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

const testSessionID = "2928eadd-171d-45cf-a482-f61ec5218bfc"

func decodeInjectedContext(r adapter.HookReply) []string {
	if r.Exit != 0 || r.Stdout == "" {
		return nil
	}
	var out struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if json.Unmarshal([]byte(r.Stdout), &out) != nil {
		return nil
	}
	var res []string
	for _, step := range out.InjectSteps {
		if step.SystemMessage.SystemMessage != "" {
			res = append(res, step.SystemMessage.SystemMessage)
		}
	}
	return res
}

func decodeHoldTurn(r adapter.HookReply) (string, bool) {
	var out struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if r.Exit != 0 || r.Stdout == "" || json.Unmarshal([]byte(r.Stdout), &out) != nil || out.Decision != "continue" {
		return "", false
	}
	return out.Reason, true
}

func TestAgentContract(t *testing.T) {
	contracttest.Run(t, func(st *store.Store, deps adapter.Deps) adapter.Adapter {
		a := New(st, deps)
		a.retries = nil
		return a
	}, contracttest.Fixtures{
		Start:        []byte(`{"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","hookEventName":"SessionStart","lastUserInput":"Leia a.txt","modelName":"gemini-4-neon-high","transcriptPath":"{{transcript}}","workspacePaths":["{{cwd}}"]}`),
		Prompt:       []byte(`{"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","hookEventName":"PreInvocation","initialNumSteps":1,"invocationNum":0,"lastUserInput":"Leia a.txt, rode echo oi e edite b.txt.","modelName":"gemini-4-neon-high","transcriptPath":"{{transcript}}","workspacePaths":["{{cwd}}"]}`),
		ReadAfter:    []byte(`{"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","error":"","hookEventName":"PostToolUse","result":"Showing lines 1-1 of 1\n1: ok","stepIdx":3,"toolCall":{"args":{"Path":"{{cwd}}/a.txt"},"id":"call_1","name":"read_file"},"transcriptPath":"{{transcript}}"}`),
		EditAfter:    []byte(`{"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","error":"","hookEventName":"PostToolUse","result":"Created file.","stepIdx":5,"toolCall":{"args":{"Content":"ok","Overwrite":true,"Path":"{{cwd}}/b.txt"},"id":"call_2","name":"write_file"},"transcriptPath":"{{transcript}}"}`),
		CommandAfter: []byte(`{"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","error":"","hookEventName":"PostToolUse","result":"Command exited with code 0.\n\nCommand output:\noi\n","stepIdx":4,"toolCall":{"args":{"CommandLine":"echo oi"},"id":"call_3","name":"run_command"},"transcriptPath":"{{transcript}}"}`),
		Stop:         []byte(`{"continuationActive":false,"conversationId":"{{session}}","rootConversationId":"{{session}}","cwd":"{{cwd}}","error":"","executionNum":0,"fullyIdle":true,"hookEventName":"Stop","terminationReason":"NO_TOOL_CALL","transcriptPath":"{{transcript}}"}`),
		Events: contracttest.EventNames{
			Start:        "SessionStart",
			Prompt:       "PreInvocation",
			ReadAfter:    "PostToolUse",
			EditAfter:    "PostToolUse",
			CommandAfter: "PostToolUse",
			Stop:         "Stop",
		},
		PromptText:    "Leia a.txt, rode echo oi e edite b.txt.",
		ReadPath:      "a.txt",
		EditPath:      "b.txt",
		Command:       "echo oi",
		DecodeContext: decodeInjectedContext,
		DecodeHold:    decodeHoldTurn,
	})
}

func TestTranslateAndRender(t *testing.T) {
	a := New(nil, adapter.Deps{})

	// PreToolUse neutro DEVE devolver saída vazia (nunca "{}", que o agy nega).
	reply, err := a.Render(agentcore.Event{Kind: agentcore.ToolBefore}, agentcore.Reply{})
	if err != nil || reply != (adapter.HookReply{}) {
		t.Fatalf("PreToolUse neutro = %+v, %v", reply, err)
	}

	// PreToolUse bloqueado devolve decision: deny.
	reply, err = a.Render(agentcore.Event{Kind: agentcore.ToolBefore}, agentcore.Reply{Block: &agentcore.Decision{Reason: "limite atingido"}})
	if err != nil || !strings.Contains(reply.Stdout, `"decision":"deny"`) || !strings.Contains(reply.Stdout, "limite atingido") {
		t.Fatalf("PreToolUse block = %+v, %v", reply, err)
	}

	// PostToolUse guarda avisos e entrega no próximo PreInvocation.
	evAfter := agentcore.Event{Kind: agentcore.ToolAfter, ProviderSessionID: testSessionID}
	reply, err = a.Render(evAfter, agentcore.Reply{Context: []string{"saída grande detectada"}})
	if err != nil || reply != (adapter.HookReply{}) {
		t.Fatalf("PostToolUse deve responder vazio, veio %+v, %v", reply, err)
	}
	evNext := agentcore.Event{Kind: agentcore.Other, ProviderSessionID: testSessionID}
	reply, err = a.Render(evNext, agentcore.Reply{})
	if err != nil {
		t.Fatal(err)
	}
	if ctx := decodeInjectedContext(reply); len(ctx) != 1 || ctx[0] != "saída grande detectada" {
		t.Fatalf("contexto pendente não foi entregue no PreInvocation: %q (%s)", ctx, reply.Stdout)
	}

	// PreInvocation com invocationNum > 0 vira Other (não duplica Prompt).
	ev, err := a.Translate("PreInvocation", []byte(`{"conversationId":"c1","cwd":"/w/api","invocationNum":1,"lastUserInput":"oi"}`))
	if err != nil || ev.Kind != agentcore.Other {
		t.Fatalf("PreInvocation invocationNum=1: ev=%+v err=%v", ev, err)
	}

	// Depois de Stop segurar o turno, o próximo PreInvocation (mesmo com invocationNum=0) vira Other.
	if _, err := a.Render(agentcore.Event{Kind: agentcore.TurnEnd, ProviderSessionID: "c1"}, agentcore.Reply{HoldTurn: &agentcore.Decision{Reason: "atualize o card"}}); err != nil {
		t.Fatal(err)
	}
	ev, err = a.Translate("PreInvocation", []byte(`{"conversationId":"c1","cwd":"/w/api","invocationNum":0,"lastUserInput":"oi"}`))
	if err != nil || ev.Kind != agentcore.Other {
		t.Fatalf("PreInvocation após HoldTurn deve ser Other, veio %+v (err=%v)", ev, err)
	}
	// No turno seguinte do usuário, invocationNum=0 volta a ser Prompt.
	ev, err = a.Translate("PreInvocation", []byte(`{"conversationId":"c1","cwd":"/w/api","invocationNum":0,"lastUserInput":"oi"}`))
	if err != nil || ev.Kind != agentcore.Prompt || ev.Prompt != "oi" {
		t.Fatalf("PreInvocation novo turno: ev=%+v err=%v", ev, err)
	}

	// Subagente: rootConversationId diferente vai para SubagentID e sessão principal fica no root.
	ev, err = a.Translate("PostToolUse", []byte(`{"conversationId":"sub-1","rootConversationId":"root-1","cwd":"/w/api","result":"Command exited with code 7.\n","toolCall":{"name":"run_command","args":{"CommandLine":"false"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.ProviderSessionID != "root-1" || ev.SubagentID != "sub-1" || ev.Tool.ExitCode == nil || *ev.Tool.ExitCode != 7 {
		t.Fatalf("subagente/exitCode = %+v", ev)
	}
}

func TestInstallDetectAndUninstall(t *testing.T) {
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "nobreai-cockpit")
	nobreBin := filepath.Join(home, "bin", "nobre")
	agyBin := filepath.Join(home, "bin", "agy")
	for _, f := range []string{nobreBin, agyBin} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	a := New(nil, adapter.Deps{})
	a.SetPaths(Paths{
		PluginDir: pluginDir,
		NobreBin:  nobreBin,
		AgyBin:    agyBin,
		Version:   func(string) string { return "1.5.24" },
	})

	// PlanInstall sem escrever
	plan, err := a.PlanInstall()
	if err != nil || len(plan.Changed) != 3 {
		t.Fatalf("PlanInstall = %+v, %v", plan, err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "hooks.json")); !os.IsNotExist(err) {
		t.Fatal("PlanInstall escreveu em disco")
	}

	// Install
	rep, err := a.Install()
	if err != nil || len(rep.Changed) != 3 {
		t.Fatalf("Install = %+v, %v", rep, err)
	}

	// Segunda chamada é idempotente
	rep2, err := a.Install()
	if err != nil || len(rep2.Changed) != 0 {
		t.Fatalf("Install idempotente = %+v, %v", rep2, err)
	}

	// Detect mostra tudo OK (exceto last_event sem store)
	det := a.Detect()
	if !det.Found || det.Version != "1.5.24" || det.Path != agyBin {
		t.Fatalf("Detect = %+v", det)
	}
	for _, ch := range det.Checks {
		if ch.Key != "last_event" && !ch.OK {
			t.Fatalf("check %s falhou: %+v", ch.Key, ch)
		}
	}

	// Uninstall dry-run não apaga
	urepDry, err := a.Uninstall(true)
	if err != nil || len(urepDry.Changed) != 3 {
		t.Fatalf("Uninstall dry = %+v, %v", urepDry, err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "hooks.json")); err != nil {
		t.Fatal("Uninstall dry apagou hooks.json")
	}

	// Uninstall remove arquivos e pasta
	urep, err := a.Uninstall(false)
	if err != nil || len(urep.Changed) != 3 {
		t.Fatalf("Uninstall = %+v, %v", urep, err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("pluginDir ainda existe: %v", err)
	}
}

func TestIngestTranscript(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	trPath := filepath.Join(dir, "transcript_full.jsonl")
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-04T18:52:15Z","content":"oi"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-04T18:52:16Z","model":"gemini-4-neon-high","input_tokens":9222,"cache_read_tokens":0,"output_tokens":389,"tool_calls":[{"name":"read_file","args":{"Path":"/w/api/a.txt"}},{"name":"run_command","args":{"CommandLine":"go test ./..."}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-04T18:52:21Z","content":"Showing lines 1-1 of 1\n1: hello"}`,
		`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-04T18:52:22Z","content":"Command exited with code 0.\nok"}`,
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-04T18:52:23Z","model":"gemini-4-neon-high","input_tokens":2798,"cache_read_tokens":6932,"output_tokens":124,"content":"feito"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(trPath, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 4, 18, 52, 25, 0, time.UTC)
	a := New(st, adapter.Deps{Now: func() time.Time { return now }})
	a.retries = nil

	if _, err := st.CreateProject("api", "/w/api"); err != nil {
		t.Fatal(err)
	}
	startPayload := `{"conversationId":"` + testSessionID + `","rootConversationId":"` + testSessionID + `","cwd":"/w/api","hookEventName":"SessionStart","transcriptPath":"` + testpath.Esc(trPath) + `"}`
	if _, err := a.HandleHook(context.Background(), adapter.HookCall{Event: "SessionStart", Payload: json.RawMessage(startPayload), AgentPID: 4242}); err != nil {
		t.Fatal(err)
	}
	stopPayload := `{"conversationId":"` + testSessionID + `","rootConversationId":"` + testSessionID + `","cwd":"/w/api","hookEventName":"Stop","transcriptPath":"` + testpath.Esc(trPath) + `","terminationReason":"NO_TOOL_CALL"}`
	if _, err := a.HandleHook(context.Background(), adapter.HookCall{Event: "Stop", Payload: json.RawMessage(stopPayload), AgentPID: 4242}); err != nil {
		t.Fatal(err)
	}
	a.Wait()

	sid := "agy:" + testSessionID
	sess, err := st.GetSession(sid)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Model != "gemini-4-neon-high" {
		t.Fatalf("model = %q, quer gemini-4-neon-high", sess.Model)
	}
	ctxLive, err := st.SessionContextAt(sid, now)
	if err != nil {
		t.Fatal(err)
	}
	if ctxLive.Tokens != 2798+6932 {
		t.Fatalf("ctx tokens = %d, quer %d", ctxLive.Tokens, 2798+6932)
	}
	if len(ctxLive.TopOutputs) != 2 {
		t.Fatalf("top outputs = %+v, quer 2", ctxLive.TopOutputs)
	}
	totals, err := st.Totals(store.TotalsFilter{GroupBy: "agent"})
	if err != nil || len(totals) != 1 || totals[0].Input != 9222+2798 || totals[0].CacheRead != 6932 || totals[0].Output != 389+124 {
		t.Fatalf("usage totals = %+v, %v", totals, err)
	}
}
