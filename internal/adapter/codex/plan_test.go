package codex

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// tokenCount monta uma linha token_count do histórico (com "\n").
func tokenCount(ts, primary, secondary string) string {
	return `{"timestamp": "` + ts + `", "type": "event_msg", "payload": {"type": "token_count", "info": {"model_context_window": 258400}, ` +
		`"rate_limits": {"limit_id": "codex", "primary": ` + primary + `, "secondary": ` + secondary + `, "plan_type": "plus"}}}` + "\n"
}

// rate monta uma janela de rate_limits.
func rate(pct float64, minutes int, resets int64) string {
	return `{"used_percent": ` + strconv.FormatFloat(pct, 'f', 1, 64) + `, "window_minutes": ` + strconv.Itoa(minutes) +
		`, "resets_at": ` + strconv.FormatInt(resets, 10) + `}`
}

const (
	reset5h = int64(1797528650)
	reset7d = int64(1798115450)
)

func assertWindow(t *testing.T, name string, w *domain.PlanWindow, pct float64, resets int64) {
	t.Helper()
	if w == nil {
		t.Fatalf("%s ausente", name)
	}
	if w.UsedPct != pct || w.ResetsAt == nil || !w.ResetsAt.Equal(time.Unix(resets, 0)) {
		t.Fatalf("%s = %v %v, quer %v %v", name, w.UsedPct, w.ResetsAt, pct, time.Unix(resets, 0).UTC())
	}
}

func TestParsePlan(t *testing.T) {
	t.Run("histórico real", func(t *testing.T) {
		b, err := os.ReadFile(filepath.Join("testdata", "rollout.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		rd, found, consumed := parsePlan(strings.NewReader(string(b)))
		if !found || consumed != int64(len(b)) {
			t.Fatalf("found %v, consumed %d de %d", found, consumed, len(b))
		}
		assertWindow(t, "five_hour", rd.FiveHour, 2.0, reset5h)
		assertWindow(t, "seven_day", rd.SevenDay, 0.0, reset7d)
		want := time.Date(2026, 12, 17, 13, 49, 48, 661_000_000, time.UTC)
		if rd.Agent != "codex" || rd.Group != "" || rd.Account != "" || !rd.At.Equal(want) {
			t.Fatalf("leitura = %+v, At quer %v", rd, want)
		}
	})

	t.Run("primary e secondary invertidos", func(t *testing.T) {
		in := tokenCount("2026-12-17T13:00:00Z", rate(7, 10080, reset7d), rate(30, 300, reset5h))
		rd, found, _ := parsePlan(strings.NewReader(in))
		if !found {
			t.Fatal("não achou")
		}
		assertWindow(t, "five_hour", rd.FiveHour, 30, reset5h)
		assertWindow(t, "seven_day", rd.SevenDay, 7, reset7d)
	})

	t.Run("secondary null", func(t *testing.T) {
		rd, found, _ := parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", rate(12, 300, reset5h), "null")))
		if !found || rd.SevenDay != nil {
			t.Fatalf("found %v, seven_day %+v", found, rd.SevenDay)
		}
		assertWindow(t, "five_hour", rd.FiveHour, 12, reset5h)
	})

	t.Run("window_minutes desconhecido", func(t *testing.T) {
		rd, found, _ := parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", rate(50, 60, reset5h), rate(3, 10080, reset7d))))
		if !found || rd.FiveHour != nil {
			t.Fatalf("found %v, five_hour %+v", found, rd.FiveHour)
		}
		assertWindow(t, "seven_day", rd.SevenDay, 3, reset7d)
		// Só janelas desconhecidas: não há leitura.
		if _, found, _ := parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", rate(50, 60, reset5h), "null"))); found {
			t.Fatal("janela desconhecida virou leitura")
		}
	})

	t.Run("window_minutes decimal", func(t *testing.T) {
		// 300.0 e 10080.0 valem como 300 e 10080: uma mudança de formato não
		// pode perder a leitura.
		five := `{"used_percent": 40.0, "window_minutes": 300.0, "resets_at": ` + strconv.FormatInt(reset5h, 10) + `}`
		seven := `{"used_percent": 4.0, "window_minutes": 10080.0, "resets_at": ` + strconv.FormatInt(reset7d, 10) + `}`
		rd, found, _ := parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", five, seven)))
		if !found {
			t.Fatal("não achou")
		}
		assertWindow(t, "five_hour", rd.FiveHour, 40, reset5h)
		assertWindow(t, "seven_day", rd.SevenDay, 4, reset7d)
		// Inteiro continua valendo.
		rd, found, _ = parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", rate(41, 300, reset5h), "null")))
		if !found {
			t.Fatal("não achou com inteiro")
		}
		assertWindow(t, "five_hour", rd.FiveHour, 41, reset5h)
		// Valor quebrado longe de uma janela conhecida não vira janela.
		odd := `{"used_percent": 1.0, "window_minutes": 300.6, "resets_at": ` + strconv.FormatInt(reset5h, 10) + `}`
		if _, found, _ := parsePlan(strings.NewReader(tokenCount("2026-12-17T13:00:00Z", odd, "null"))); found {
			t.Fatal("300.6 virou a janela de 5 horas")
		}
	})

	t.Run("última linha cortada", func(t *testing.T) {
		first := tokenCount("2026-12-17T13:00:00Z", rate(10, 300, reset5h), rate(1, 10080, reset7d))
		second := tokenCount("2026-12-17T13:05:00Z", rate(90, 300, reset5h), rate(9, 10080, reset7d))
		rd, found, consumed := parsePlan(strings.NewReader(first + second[:len(second)/2]))
		if !found || consumed != int64(len(first)) {
			t.Fatalf("found %v, consumed %d, quer %d", found, consumed, len(first))
		}
		assertWindow(t, "five_hour", rd.FiveHour, 10, reset5h)
		// Linha inteira, mas ainda sem "\n": também fica para a próxima leitura.
		_, _, consumed = parsePlan(strings.NewReader(first + strings.TrimSuffix(second, "\n")))
		if consumed != int64(len(first)) {
			t.Fatalf("consumed %d, quer %d", consumed, len(first))
		}
	})

	t.Run("sem token_count", func(t *testing.T) {
		in := `{"timestamp": "2026-12-17T13:00:00Z", "type": "event_msg", "payload": {"type": "task_complete"}}` + "\n" + "não é json\n"
		_, found, consumed := parsePlan(strings.NewReader(in))
		if found || consumed != int64(len(in)) {
			t.Fatalf("found %v, consumed %d de %d", found, consumed, len(in))
		}
	})

	t.Run("rate_limits null", func(t *testing.T) {
		in := `{"timestamp": "2026-12-17T13:00:00Z", "type": "event_msg", "payload": {"type": "token_count", "info": null, "rate_limits": null}}` + "\n"
		if _, found, _ := parsePlan(strings.NewReader(in)); found {
			t.Fatal("rate_limits null virou leitura")
		}
	})
}

// writeRollout grava o histórico de teste num arquivo temporário.
func writeRollout(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func appendRollout(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func (o *obs) planFive(t *testing.T) (domain.PlanWindowState, bool) {
	t.Helper()
	m, err := o.st.LatestPlanLimitsFor("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	w, ok := m[domain.PlanFiveHour]
	return w, ok
}

func (o *obs) count(kind string) int {
	o.pubMu.Lock()
	defer o.pubMu.Unlock()
	n := 0
	for _, k := range *o.published {
		if k == kind {
			n++
		}
	}
	return n
}

func TestIngestRecordsPlan(t *testing.T) {
	o := newObs(t)
	b, err := os.ReadFile(filepath.Join("testdata", "rollout.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	path := writeRollout(t, string(b))
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()

	w, ok := o.planFive(t)
	at := time.Date(2026, 12, 17, 13, 49, 48, 661_000_000, time.UTC)
	if !ok || w.UsedPct != 2 || !w.ResetsAt.Equal(time.Unix(reset5h, 0)) || !w.ReceivedAt.Equal(at) {
		t.Fatalf("five_hour = %+v (ok %v)", w, ok)
	}
	var sessID string
	if err := o.st.DB.QueryRow(`SELECT session_id FROM plan_limits WHERE agent='codex' LIMIT 1`).Scan(&sessID); err != nil || sessID != o.sess.ID {
		t.Fatalf("session_id = %q, %v", sessID, err)
	}
	if n := o.count("plan"); n != 1 {
		t.Fatalf("publicações de plan = %d", n)
	}
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != int64(len(b)) {
		t.Fatalf("offset = %d, quer %d", off, len(b))
	}

	// Nada novo no arquivo: não publica de novo.
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if n := o.count("plan"); n != 1 {
		t.Fatalf("releitura sem novidade publicou: %d", n)
	}

	// Turno novo no fim da sessão (Ended): lê só o trecho novo.
	appendRollout(t, path, tokenCount("2026-12-17T14:00:00Z", rate(5, 300, reset5h), rate(1, 10080, reset7d)))
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.Ended, TranscriptPath: path})
	o.a.wg.Wait()
	if w, _ := o.planFive(t); w.UsedPct != 5 {
		t.Fatalf("five_hour depois do turno novo = %+v", w)
	}
	if n := o.count("plan"); n != 2 {
		t.Fatalf("publicações de plan = %d", n)
	}
}

// Linha sem timestamp: At vira o relógio do adaptador.
func TestIngestPlanWithoutTimestamp(t *testing.T) {
	o := newObs(t)
	line := strings.Replace(tokenCount("x", rate(8, 300, reset5h), "null"), `"timestamp": "x", `, "", 1)
	path := writeRollout(t, line)
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if w, ok := o.planFive(t); !ok || w.UsedPct != 8 || !w.ReceivedAt.Equal(usageAt) {
		t.Fatalf("five_hour = %+v (ok %v), ReceivedAt quer %v", w, ok, usageAt)
	}
}

func TestObservePromptReadsPlan(t *testing.T) {
	o := newObs(t)
	path := writeRollout(t, tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d)))
	// Prompt sem uso na fila (ProviderSessionID vazio): a leitura acontece mesmo assim.
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.Prompt, TranscriptPath: path})
	o.a.wg.Wait()
	if w, ok := o.planFive(t); !ok || w.UsedPct != 15 {
		t.Fatalf("five_hour = %+v (ok %v)", w, ok)
	}
	// Outros eventos não leem.
	appendRollout(t, path, tokenCount("2026-12-17T13:01:00Z", rate(16, 300, reset5h), rate(2, 10080, reset7d)))
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.ToolAfter, TranscriptPath: path})
	o.a.wg.Wait()
	if w, _ := o.planFive(t); w.UsedPct != 15 {
		t.Fatalf("ToolAfter leu o plano: %+v", w)
	}
}

func TestIngestPlanMissingOrBadFile(t *testing.T) {
	o := newObs(t)
	missing := filepath.Join(t.TempDir(), "nao-existe.jsonl")
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: missing})
	bad := writeRollout(t, "{lixo\n"+`{"type": "event_msg", "payload": {"type": "token_count", "rate_limits": {"primary": {"used_percent": "x"}}}}`+"\n")
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: bad})
	o.a.wg.Wait()
	if _, ok := o.planFive(t); ok {
		t.Fatal("arquivo ausente ou inválido gravou leitura")
	}
	if n := o.count("plan"); n != 0 {
		t.Fatalf("publicou sem leitura: %d", n)
	}
	// Sem histórico nenhum: nada a fazer.
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd})
	o.a.wg.Wait()
}

// Arquivo menor que o offset guardado (trocado ou truncado): relê do começo.
func TestIngestPlanFileShrunk(t *testing.T) {
	o := newObs(t)
	long := tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d))
	path := writeRollout(t, long+long)
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	short := tokenCount("2026-12-17T13:10:00Z", rate(20, 300, reset5h), "null")
	if err := os.WriteFile(path, []byte(short), 0o600); err != nil {
		t.Fatal(err)
	}
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if w, _ := o.planFive(t); w.UsedPct != 20 {
		t.Fatalf("five_hour = %+v", w)
	}
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != int64(len(short)) {
		t.Fatalf("offset = %d, quer %d", off, len(short))
	}
}

// A leitura do plano só mexe no offset do arquivo: os turnos de contexto
// gravados pelo Observe ficam intactos e o próximo turno segue a numeração.
func TestPlanReadKeepsContextTurns(t *testing.T) {
	o := newObs(t)
	first := tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d))
	path := writeRollout(t, first)
	post := func(resp string, input int64) {
		t.Helper()
		o.a.queueUsage(providerID, modelUsage{ResponseID: resp, Model: "gpt-6.3-astra", Kind: "sampling", Status: "completed", Input: input, Output: 5})
		sess, err := o.st.GetSession(o.sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		o.a.Observe(sess, agentcore.Event{Kind: agentcore.Other, ProviderSessionID: providerID, TranscriptPath: path, At: usageAt})
	}
	post("resp_1", 10000)
	post("resp_2", 11000)
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != int64(len(first)) {
		t.Fatalf("offset = %d, quer %d", off, len(first))
	}
	post("resp_3", 12000)

	turns, err := o.st.ContextTurnsOf(o.sess.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 3 {
		t.Fatalf("turnos = %+v", turns)
	}
	for i, id := range []string{"resp_1", "resp_2", "resp_3"} {
		if turns[i].Turn != i || turns[i].MessageID != id || turns[i].Segment != 0 {
			t.Fatalf("turno %d = %+v", i, turns[i])
		}
	}

	// A leitura seguinte parte do offset avançado: só o trecho novo conta.
	second := tokenCount("2026-12-17T13:30:00Z", rate(25, 300, reset5h), rate(3, 10080, reset7d))
	appendRollout(t, path, second)
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != int64(len(first)+len(second)) {
		t.Fatalf("offset = %d, quer %d", off, len(first)+len(second))
	}
	if w, _ := o.planFive(t); w.UsedPct != 25 {
		t.Fatalf("five_hour = %+v", w)
	}
	if turns, _ := o.st.ContextTurnsOf(o.sess.ID, path); len(turns) != 3 {
		t.Fatalf("turnos depois da segunda leitura = %+v", turns)
	}
}

// Depois do Wait (banco fechando) nenhuma leitura nova começa.
func TestIngestAfterWaitIsNoop(t *testing.T) {
	o := newObs(t)
	path := writeRollout(t, tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d)))
	o.a.Wait()
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.Prompt, TranscriptPath: path})
	o.a.wg.Wait()
	if _, ok := o.planFive(t); ok {
		t.Fatal("leitura depois do Wait")
	}
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != 0 {
		t.Fatalf("offset = %d", off)
	}
}

// Leituras pedidas enquanto o Wait roda: ou terminam antes dele voltar, ou
// nem começam. O histórico cresce a cada pedido, então uma leitura que
// começasse depois do Wait mexeria no offset.
func TestIngestConcurrentWithWait(t *testing.T) {
	o := newObs(t)
	path := writeRollout(t, tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d)))
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		<-start
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			done <- err
			return
		}
		defer f.Close()
		for n := 0; n < 50; n++ {
			if _, err := f.WriteString(tokenCount("2026-12-17T13:00:00Z", rate(float64(16+n), 300, reset5h), "null")); err != nil {
				done <- err
				return
			}
			o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
		}
		done <- nil
	}()
	close(start)
	o.a.Wait()
	after, err := o.st.FileOffset(o.sess.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Mais um pedido, certamente depois do Wait, com linha nova no histórico.
	appendRollout(t, path, tokenCount("2026-12-17T14:00:00Z", rate(99, 300, reset5h), "null"))
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if off, _ := o.st.FileOffset(o.sess.ID, path); off != after {
		t.Fatalf("leitura depois do Wait: offset %d → %d", after, off)
	}
	if st, _ := os.Stat(path); st.Size() <= after {
		t.Fatalf("o histórico (%d bytes) não passou do offset %d", st.Size(), after)
	}
}

// O fim da sessão solta a trava de leitura dela; o fim de turno não.
func TestPlanReadDroppedOnEnd(t *testing.T) {
	o := newObs(t)
	path := writeRollout(t, tokenCount("2026-12-17T13:00:00Z", rate(15, 300, reset5h), rate(2, 10080, reset7d)))
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.TurnEnd, TranscriptPath: path})
	o.a.wg.Wait()
	if _, ok := o.a.planRead.Load(o.sess.ID); !ok {
		t.Fatal("trava sumiu no fim de turno")
	}
	o.a.Ingest(o.sess, agentcore.Event{Kind: agentcore.Ended, TranscriptPath: path})
	o.a.wg.Wait()
	if _, ok := o.a.planRead.Load(o.sess.ID); ok {
		t.Fatal("trava da sessão encerrada ficou")
	}
}
