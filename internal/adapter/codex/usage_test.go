package codex

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

var usageAt = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func TestUsageRow(t *testing.T) {
	u := modelUsage{ResponseID: "resp_1", Model: "gpt-6.3-astra", Kind: "sampling", Status: "completed",
		Input: 12381, Cached: 9472, Output: 60}
	r, ok := usageRow("s1", u, usageAt)
	want := domain.UsageRow{SessionID: "s1", MessageID: "resp_1", Model: "gpt-6.3-astra",
		Input: 2909, CacheRead: 9472, CacheWrite: 0, Output: 60, At: usageAt}
	if !ok || r != want {
		t.Fatalf("linha = %+v (ok %v), quer %+v", r, ok, want)
	}

	// Cache maior que a entrada: nunca negativo.
	r, ok = usageRow("s1", modelUsage{ResponseID: "r", Status: "completed", Input: 400, Cached: 500, Output: 1}, usageAt)
	if !ok || r.Input != 0 {
		t.Fatalf("cache > entrada: %+v, ok %v", r, ok)
	}

	// Escrita de cache sai da entrada também.
	r, _ = usageRow("s1", modelUsage{ResponseID: "r", Status: "completed", Input: 1000, Cached: 300, CacheWrite: 200, Output: 1}, usageAt)
	if r.Input != 500 || r.CacheRead != 300 || r.CacheWrite != 200 {
		t.Fatalf("com escrita de cache: %+v", r)
	}

	if _, ok := usageRow("s1", modelUsage{ResponseID: "r", Status: "failed", Input: 10, Output: 1}, usageAt); ok {
		t.Fatal("chamada que falhou virou linha")
	}
	if _, ok := usageRow("s1", modelUsage{ResponseID: "r", Status: "completed"}, usageAt); ok {
		t.Fatal("tokens zerados viraram linha")
	}
	if _, ok := usageRow("s1", modelUsage{Status: "completed", Input: 5}, usageAt); ok {
		t.Fatal("sem response_id virou linha")
	}
}

// obs é um adaptador com banco e uma sessão do Codex.
type obs struct {
	a         *Adapter
	pubMu     sync.Mutex
	published *[]string
	st        *store.Store
	sess      domain.Session
}

func newObs(t *testing.T) *obs {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sess := domain.Session{ID: "sess-1", Agent: "codex", ProviderSessionID: providerID, Cwd: testCwd}
	if err := st.StartSession(sess); err != nil {
		t.Fatal(err)
	}
	o := &obs{st: st, sess: sess, published: new([]string)}
	// A leitura do plano publica de uma goroutine: o registro é protegido.
	o.a = New(st, adapter.Deps{Now: func() time.Time { return usageAt }, Publish: func(k string) {
		o.pubMu.Lock()
		defer o.pubMu.Unlock()
		*o.published = append(*o.published, k)
	}})
	// Registrado depois do Close: roda antes dele (ordem inversa).
	t.Cleanup(o.a.Wait)
	return o
}

// post enfileira um PostModelRequest e chama Observe, como o núcleo faz.
func (o *obs) post(t *testing.T, resp, agent, status string, input, cached, output int64) {
	t.Helper()
	o.a.queueUsage(providerID, modelUsage{ResponseID: resp, Model: "gpt-6.3-astra", Kind: "sampling", AgentID: agent,
		Status: status, Input: input, Cached: cached, Output: output})
	sess, err := o.st.GetSession(o.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	o.a.Observe(sess, agentcore.Event{Kind: agentcore.Other, ProviderSessionID: providerID, TranscriptPath: testTranscript, At: usageAt})
}

func (o *obs) usageIDs(t *testing.T) []string {
	t.Helper()
	rows, err := o.st.DB.Query(`SELECT message_id FROM usage WHERE session_id=? ORDER BY message_id`, o.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

type turnRow struct {
	Turn, Segment                        int
	MessageID                            string
	Tokens, Input, CacheRead, CacheWrite int64
}

func (o *obs) turns(t *testing.T) []turnRow {
	t.Helper()
	rows, err := o.st.DB.Query(`SELECT turn, segment, message_id, tokens, input, cache_read, cache_write FROM context_turns WHERE session_id=? AND path=? ORDER BY turn`,
		o.sess.ID, testTranscript)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []turnRow
	for rows.Next() {
		var r turnRow
		if err := rows.Scan(&r.Turn, &r.Segment, &r.MessageID, &r.Tokens, &r.Input, &r.CacheRead, &r.CacheWrite); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestObserveRecordsUsageOnce(t *testing.T) {
	o := newObs(t)
	o.post(t, "resp_a", "", "completed", 12381, 9472, 60)
	o.post(t, "resp_a", "", "completed", 12381, 9472, 60)
	if ids := o.usageIDs(t); len(ids) != 1 || ids[0] != "resp_a" {
		t.Fatalf("linhas de uso = %v", ids)
	}
	o.post(t, "resp_b", "", "completed", 13000, 9472, 80)
	if ids := o.usageIDs(t); len(ids) != 2 {
		t.Fatalf("linhas de uso = %v", ids)
	}
	if got := o.turns(t); len(got) != 2 {
		t.Fatalf("o mesmo response_id não pode virar dois turnos: %+v", got)
	}
	sess, _ := o.st.GetSession(o.sess.ID)
	if sess.Model != "gpt-6.3-astra" || sess.TranscriptPath != testTranscript {
		t.Fatalf("sessão: modelo %q, histórico %q", sess.Model, sess.TranscriptPath)
	}
	// Chamada que falhou não vira uso.
	o.post(t, "resp_c", "", "failed", 100, 0, 0)
	if ids := o.usageIDs(t); len(ids) != 2 {
		t.Fatalf("chamada que falhou gravou uso: %v", ids)
	}
}

func TestObserveContextTurns(t *testing.T) {
	o := newObs(t)
	o.post(t, "resp_1", "", "completed", 12381, 9472, 60)
	got := o.turns(t)
	want := turnRow{Turn: 0, MessageID: "resp_1", Tokens: 12381, Input: 2909, CacheRead: 9472}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("turnos = %+v, quer %+v", got, want)
	}

	// Subagente: uso sim, turno de contexto não.
	o.post(t, "resp_sub", "agent-1", "completed", 50000, 0, 10)
	if ids := o.usageIDs(t); len(ids) != 2 {
		t.Fatalf("uso do subagente = %v", ids)
	}
	if got := o.turns(t); len(got) != 1 {
		t.Fatalf("subagente mexeu no contexto: %+v", got)
	}

	o.post(t, "resp_2", "", "completed", 20000, 12000, 5)
	got = o.turns(t)
	if len(got) != 2 || got[1].Turn != 1 || got[1].Segment != 0 || got[1].MessageID != "resp_2" {
		t.Fatalf("segundo turno = %+v", got)
	}

	// Queda para menos da metade: compactação, novo segmento.
	o.post(t, "resp_3", "", "completed", 6000, 0, 5)
	got = o.turns(t)
	if len(got) != 3 || got[2].Turn != 2 || got[2].Segment != 1 {
		t.Fatalf("turno após compactação = %+v", got)
	}
	o.post(t, "resp_4", "", "completed", 7000, 0, 5)
	if got = o.turns(t); got[3].Segment != 1 || got[3].Turn != 3 {
		t.Fatalf("turno seguinte = %+v", got)
	}
}

func TestObservePublishesUsage(t *testing.T) {
	o := newObs(t)
	o.post(t, "resp_1", "", "completed", 100, 0, 5)
	if len(*o.published) != 1 || (*o.published)[0] != "usage" {
		t.Fatalf("publicações = %v", *o.published)
	}
	o.post(t, "resp_f", "", "failed", 100, 0, 5)
	if len(*o.published) != 1 {
		t.Fatalf("chamada sem uso publicou: %v", *o.published)
	}
}

// Num mesmo lote, a chamada que falhou é ignorada e a completa vale.
func TestObserveMixedBatch(t *testing.T) {
	o := newObs(t)
	o.a.queueUsage(providerID, modelUsage{ResponseID: "bad", Model: "m", Kind: "sampling", Status: "failed", Input: 900, Output: 1})
	o.a.queueUsage(providerID, modelUsage{ResponseID: "ok", Model: "m", Kind: "sampling", Status: "completed", Input: 100, Output: 1})
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.Other, ProviderSessionID: providerID, TranscriptPath: testTranscript})
	if ids := o.usageIDs(t); len(ids) != 1 || ids[0] != "ok" {
		t.Fatalf("uso = %v", ids)
	}
	if got := o.turns(t); len(got) != 1 || got[0].MessageID != "ok" || got[0].Turn != 0 {
		t.Fatalf("turnos = %+v", got)
	}
}

// Chamada de compactação conta no uso, mas não vira turno de contexto.
func TestObserveCompactionKind(t *testing.T) {
	o := newObs(t)
	o.a.queueUsage(providerID, modelUsage{ResponseID: "cmp", Model: "m", Kind: "compaction", Status: "completed", Input: 5000, Output: 10})
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.Other, ProviderSessionID: providerID, TranscriptPath: testTranscript})
	if ids := o.usageIDs(t); len(ids) != 1 {
		t.Fatalf("uso = %v", ids)
	}
	if got := o.turns(t); len(got) != 0 {
		t.Fatalf("compactação virou turno: %+v", got)
	}
}

func TestObserveUsageWithoutTranscript(t *testing.T) {
	o := newObs(t)
	o.a.queueUsage(providerID, modelUsage{ResponseID: "resp_x", Model: "m", Kind: "sampling", Status: "completed", Input: 10, Output: 1})
	o.a.Observe(o.sess, agentcore.Event{Kind: agentcore.Other, ProviderSessionID: providerID})
	if ids := o.usageIDs(t); len(ids) != 1 {
		t.Fatalf("uso = %v", ids)
	}
}

func TestObserveWithoutStore(t *testing.T) {
	a := New(nil, adapter.Deps{})
	a.queueUsage(providerID, modelUsage{ResponseID: "r", Status: "completed", Input: 1})
	a.Observe(domain.Session{ID: "x"}, agentcore.Event{ProviderSessionID: providerID})
}

// Enfileirar e consumir o uso da mesma sessão em paralelo (rodar com -race):
// nada se perde nem se repete.
func TestUsageQueueConcurrent(t *testing.T) {
	a := New(nil, adapter.Deps{})
	const writers, per = 4, 50 // 200 < maxQueuedUsage: nada é descartado pelo limite
	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < per; i++ {
				a.queueUsage(providerID, modelUsage{ResponseID: "r", Input: 1})
			}
		}()
	}
	taken := make(chan int, 1)
	done := make(chan struct{})
	go func() {
		<-start
		n := 0
		for {
			n += len(a.takeUsage(providerID))
			select {
			case <-done:
				n += len(a.takeUsage(providerID))
				taken <- n
				return
			default:
			}
		}
	}()
	close(start)
	wg.Wait()
	close(done)
	if n := <-taken; n != writers*per {
		t.Fatalf("consumiu %d, quer %d", n, writers*per)
	}
}

// queued devolve os response_id guardados na fila da sessão.
func (o *obs) queued() []string {
	o.a.usageMu.Lock()
	defer o.a.usageMu.Unlock()
	var ids []string
	for _, u := range o.a.usage[providerID] {
		ids = append(ids, u.ResponseID)
	}
	return ids
}

// Gravação do uso que falha (banco ocupado, por exemplo): o lote volta para a
// fila e o próximo Observe grava, sem repetir linha nem turno.
func TestObserveRequeuesUsageWhenWriteFails(t *testing.T) {
	o := newObs(t)
	if _, err := o.st.DB.Exec(`CREATE TRIGGER falha_uso BEFORE INSERT ON usage BEGIN SELECT RAISE(ABORT, 'falha simulada'); END`); err != nil {
		t.Fatal(err)
	}
	o.post(t, "resp_a", "", "completed", 12381, 9472, 60)
	if ids := o.usageIDs(t); len(ids) != 0 {
		t.Fatalf("gravou com o banco falhando: %v", ids)
	}
	if q := o.queued(); len(q) != 1 || q[0] != "resp_a" {
		t.Fatalf("fila depois da falha = %v, quer [resp_a]", q)
	}
	// Ainda falhando: a chamada nova entra atrás da que voltou.
	o.post(t, "resp_b", "", "completed", 13000, 9472, 80)
	if q := o.queued(); len(q) != 2 || q[0] != "resp_a" || q[1] != "resp_b" {
		t.Fatalf("fila = %v, quer [resp_a resp_b]", q)
	}
	if len(*o.published) != 0 {
		t.Fatalf("publicou sem gravar: %v", *o.published)
	}

	if _, err := o.st.DB.Exec(`DROP TRIGGER falha_uso`); err != nil {
		t.Fatal(err)
	}
	// O Codex manda de novo o resp_b (gancho repetido): continua uma linha só.
	o.post(t, "resp_b", "", "completed", 13000, 9472, 80)
	if ids := o.usageIDs(t); len(ids) != 2 || ids[0] != "resp_a" || ids[1] != "resp_b" {
		t.Fatalf("uso depois da volta = %v", ids)
	}
	got := o.turns(t)
	if len(got) != 2 || got[0].MessageID != "resp_a" || got[1].MessageID != "resp_b" || got[0].Turn != 0 || got[1].Turn != 1 {
		t.Fatalf("turnos = %+v", got)
	}
	if q := o.queued(); len(q) != 0 {
		t.Fatalf("fila depois de gravar = %v", q)
	}
}

// A volta para a fila respeita o limite: passando dele, saem os mais antigos.
func TestRequeueUsageKeepsCap(t *testing.T) {
	a := New(nil, adapter.Deps{})
	for i := 0; i < maxQueuedUsage; i++ {
		a.queueUsage(providerID, modelUsage{ResponseID: "novo"})
	}
	a.requeueUsage(providerID, []modelUsage{{ResponseID: "velho1"}, {ResponseID: "velho2"}})
	q := a.takeUsage(providerID)
	if len(q) != maxQueuedUsage || q[0].ResponseID != "novo" {
		t.Fatalf("fila com %d, primeiro %q", len(q), q[0].ResponseID)
	}
	a.queueUsage(providerID, modelUsage{ResponseID: "c"})
	a.requeueUsage(providerID, []modelUsage{{ResponseID: "a"}, {ResponseID: "b"}})
	q = a.takeUsage(providerID)
	if len(q) != 3 || q[0].ResponseID != "a" || q[1].ResponseID != "b" || q[2].ResponseID != "c" {
		t.Fatalf("ordem = %+v", q)
	}
}
