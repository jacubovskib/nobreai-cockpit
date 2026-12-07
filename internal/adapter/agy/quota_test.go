package agy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

const sampleUsageJSON = `{
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "buckets": [
            {"id":"gemini-weekly","window":"weekly","remaining_fraction":0.8277726769447327,"reset_time":"2026-12-11T18:32:56Z"},
            {"id":"gemini-5h","window":"5h","remaining_fraction":0.3364003300666809,"reset_time":"2026-12-04T23:32:56Z"}
          ]
        },
        {
          "name": "Claude and GPT models",
          "buckets": [
            {"id":"3p-weekly","window":"weekly","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"},
            {"id":"3p-5h","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}
          ]
        }
      ]
    }
  }
}`

func TestParseUsageJSON(t *testing.T) {
	groups, err := ParseUsageJSON([]byte(sampleUsageJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %d, quer 2", len(groups))
	}
	g0 := groups[0]
	if g0.Name != "Gemini Models" || g0.FiveHour == nil || g0.SevenDay == nil {
		t.Fatalf("g0 = %+v", g0)
	}
	if g0.FiveHour.UsedPct != 66.36 || g0.FiveHour.ResetsAt == nil || g0.FiveHour.ResetsAt.Format(time.RFC3339) != "2026-12-04T23:32:56Z" {
		t.Fatalf("g0.FiveHour = %+v", g0.FiveHour)
	}
	if g0.SevenDay.UsedPct != 17.22 || g0.SevenDay.ResetsAt == nil || g0.SevenDay.ResetsAt.Format(time.RFC3339) != "2026-12-11T18:32:56Z" {
		t.Fatalf("g0.SevenDay = %+v", g0.SevenDay)
	}
	g1 := groups[1]
	if g1.Name != "Claude and GPT models" || g1.FiveHour == nil || g1.SevenDay == nil {
		t.Fatalf("g1 = %+v", g1)
	}
	if g1.FiveHour.UsedPct != 0 || g1.FiveHour.ResetsAt != nil {
		t.Fatalf("reset_time na época Unix deve virar ResetsAt nil: %+v", g1.FiveHour)
	}
}

func TestFetchQuotaAndTriggerCooldown(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	var published []string
	a := New(st, adapter.Deps{
		Now:     func() time.Time { return now },
		Publish: func(k string) { published = append(published, k) },
	})
	var calls atomic.Int32
	a.runUsage = func(ctx context.Context, bin string) ([]byte, error) {
		calls.Add(1)
		return []byte(sampleUsageJSON), nil
	}

	changed, err := a.FetchQuota(context.Background())
	if err != nil || !changed {
		t.Fatalf("FetchQuota 1 = %v, %v", changed, err)
	}
	if len(published) != 1 || published[0] != "plan" {
		t.Fatalf("published = %v", published)
	}
	latest, err := st.LatestPlanLimitsFor("agy", "", "Gemini Models")
	if err != nil {
		t.Fatal(err)
	}
	if latest[domain.PlanFiveHour].UsedPct != 66.36 || latest[domain.PlanSevenDay].UsedPct != 17.22 {
		t.Fatalf("latest = %+v", latest)
	}

	// Segunda chamada igual não muda nada e não republica.
	changed, err = a.FetchQuota(context.Background())
	if err != nil || changed {
		t.Fatalf("FetchQuota 2 = %v, %v", changed, err)
	}
	if len(published) != 1 {
		t.Fatalf("não deveria republicar sem mudança: %v", published)
	}

	// TriggerQuotaRefresh dentro do cooldown não executa.
	a.quotaActive = true
	beforeCalls := calls.Load()
	a.TriggerQuotaRefresh()
	a.Wait()
	if calls.Load() != beforeCalls {
		t.Fatalf("TriggerQuotaRefresh ignorou cooldown: %d -> %d", beforeCalls, calls.Load())
	}
}

func TestLiveCostLimitBlocksMidTurn(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.CreateProject("api", "/w/api"); err != nil {
		t.Fatal(err)
	}
	// Preço de US$ 10/1M entrada e saída; limite diário US$ 1,00 com ação pause.
	zero := 0.0
	if err := st.PutPrice(domain.Price{Model: "gemini-4-neon-high", InputPerM: 10, OutputPerM: 10, CacheReadPerM: &zero}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLimit(domain.Limit{Agent: "agy", DailyUSD: 1.0, WarnPct: 80, Action: "pause"}); err != nil {
		t.Fatal(err)
	}

	trPath := filepath.Join(dir, "transcript_full.jsonl")
	// 150.000 tokens de entrada = US$ 1,50 (acima de US$ 1,00).
	line := `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-04T18:52:16Z","model":"gemini-4-neon-high","input_tokens":150000,"cache_read_tokens":0,"output_tokens":0}` + "\n"
	if err := os.WriteFile(trPath, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 4, 18, 53, 0, 0, time.UTC)
	a := New(st, adapter.Deps{Now: func() time.Time { return now }})
	a.retries = nil

	start := `{"conversationId":"` + testSessionID + `","rootConversationId":"` + testSessionID + `","cwd":"/w/api","hookEventName":"SessionStart","transcriptPath":"` + testpath.Esc(trPath) + `"}`
	if _, err := a.HandleHook(context.Background(), adapter.HookCall{Event: "SessionStart", Payload: json.RawMessage(start), AgentPID: 4242}); err != nil {
		t.Fatal(err)
	}
	// PostToolUse dispara ingestão incremental ainda durante o turno.
	post := `{"conversationId":"` + testSessionID + `","rootConversationId":"` + testSessionID + `","cwd":"/w/api","hookEventName":"PostToolUse","result":"ok","stepIdx":3,"toolCall":{"name":"read_file","args":{"Path":"/w/api/a.txt"}},"transcriptPath":"` + testpath.Esc(trPath) + `"}`
	if _, err := a.HandleHook(context.Background(), adapter.HookCall{Event: "PostToolUse", Payload: json.RawMessage(post), AgentPID: 4242}); err != nil {
		t.Fatal(err)
	}
	a.Wait()

	// Próximo PreToolUse é bloqueado pelo limite diário do Antigravity.
	pre := `{"conversationId":"` + testSessionID + `","rootConversationId":"` + testSessionID + `","cwd":"/w/api","hookEventName":"PreToolUse","stepIdx":4,"toolCall":{"name":"edit_file","args":{"Path":"/w/api/a.txt"}},"transcriptPath":"` + testpath.Esc(trPath) + `"}`
	rep, err := a.HandleHook(context.Background(), adapter.HookCall{Event: "PreToolUse", Payload: json.RawMessage(pre), AgentPID: 4242})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Stdout, `"decision":"deny"`) || !strings.Contains(rep.Stdout, "limite de custo atingido") {
		t.Fatalf("PreToolUse deveria negar por limite de custo, veio: %+v", rep)
	}
}
