package knowledge_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluence"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const (
	sEmail = "pessoa@exemplo.com"
	sToken = "tok-NUNCA-NO-LOG-9f3a"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// clock é o relógio falso dividido entre o Sweeper e o Confluence simulado.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type sweepEnv struct {
	t         *testing.T
	st        *store.Store
	f         *confluencetest.Fake
	clk       *clock
	sw        *knowledge.Sweeper
	src       int64
	credsPath string

	mu        sync.Mutex
	failPage  map[string]error // Page desses ids falha assim, antes de ir ao simulado
	sleeps    []time.Duration
	logs      []string
	publishes int
	onSleep   func(d time.Duration)
}

func newSweepEnv(t *testing.T) *sweepEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &sweepEnv{t: t, st: st, clk: &clock{t: t0}}
	e.f = confluencetest.New(t)
	e.f.Auth(sEmail, sToken)
	e.f.SetClock(e.clk.Now)
	e.credsPath = filepath.Join(t.TempDir(), "nobreai-cockpit", "confluence.json")
	if err := knowledge.SaveCreds(e.credsPath, knowledge.Creds{Site: e.f.URL(), Email: sEmail, Token: sToken,
		AccountName: "Pessoa"}); err != nil {
		t.Fatal(err)
	}
	shared := &knowledge.SharedSource{CredsPath: e.credsPath, NewSource: func(c knowledge.Creds) knowledge.Source {
		cl := confluence.New(c)
		cl.MinGap = 0
		cl.Logf = e.logf
		return flaky{cl, e}
	}}
	e.sw = &knowledge.Sweeper{St: st, Source: shared.Get, Now: e.clk.Now, Sleep: e.sleep, Publish: e.publish, Logf: e.logf}
	if e.src, err = st.EnsureKnowledgeSource(e.f.URL(), t0); err != nil {
		t.Fatal(err)
	}
	return e
}

// flaky é o cliente de verdade com falhas de leitura escolhidas pelo teste.
type flaky struct {
	knowledge.Source
	e *sweepEnv
}

func (f flaky) Page(ctx context.Context, id string) (knowledge.Page, error) {
	f.e.mu.Lock()
	err := f.e.failPage[id]
	f.e.mu.Unlock()
	if err != nil {
		return knowledge.Page{}, err
	}
	return f.Source.Page(ctx, id)
}

func (e *sweepEnv) logf(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logs = append(e.logs, fmt.Sprintf(format, args...))
}

func (e *sweepEnv) publish(topic string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if topic == "knowledge" {
		e.publishes++
	}
}

// sleep anota a espera e avança o relógio falso por ela.
func (e *sweepEnv) sleep(ctx context.Context, d time.Duration) error {
	e.mu.Lock()
	e.sleeps = append(e.sleeps, d)
	hook := e.onSleep
	e.mu.Unlock()
	e.clk.Add(d)
	if hook != nil {
		hook(d)
	}
	return ctx.Err()
}

func (e *sweepEnv) sleepsSeen() []time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]time.Duration(nil), e.sleeps...)
}

func (e *sweepEnv) interest(in domain.KnowledgeInterest) domain.KnowledgeInterest {
	e.t.Helper()
	in.SourceID = e.src
	got, err := e.st.AddInterest(in, t0)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *sweepEnv) space(key string) domain.KnowledgeInterest {
	return e.interest(domain.KnowledgeInterest{Kind: "espaco", Value: key})
}

// page põe uma página modificada ago antes de t0.
func (e *sweepEnv) page(id, title, space string, ago time.Duration) {
	e.f.AddPage(confluencetest.FakePage{ID: id, Title: title, SpaceKey: space, Modified: t0.Add(-ago)})
}

func (e *sweepEnv) sweepOnce(scope string) domain.KnowledgeSweep {
	e.t.Helper()
	sw, err := e.sw.SweepOnce(context.Background(), scope)
	if err != nil {
		e.t.Fatalf("SweepOnce: %v", err)
	}
	if sw.Status == "rodando" {
		e.t.Fatalf("SweepOnce devolveu uma rodando: %+v", sw)
	}
	return sw
}

// runUntil roda o laço com o relógio falso até stop dar true numa espera.
func (e *sweepEnv) runUntil(stop func() bool) {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.mu.Lock()
	e.onSleep = func(time.Duration) {
		if stop() || len(e.sleepsSeen()) > 5000 {
			cancel()
		}
	}
	e.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.sw.Run(ctx)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		cancel()
		e.t.Fatal("o laço não parou")
	}
	e.mu.Lock()
	e.onSleep = nil
	e.mu.Unlock()
	if len(e.sleepsSeen()) > 5000 {
		e.t.Fatal("o laço girou sem parar")
	}
}

func (e *sweepEnv) sweeps() []domain.KnowledgeSweep {
	e.t.Helper()
	l, err := e.st.ListSweeps(50)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func (e *sweepEnv) finished() int {
	n := 0
	for _, sw := range e.sweeps() {
		if sw.Status != "rodando" {
			n++
		}
	}
	return n
}

func (e *sweepEnv) docs() map[string]domain.KnowledgeDocument {
	e.t.Helper()
	ds, err := e.st.ListDocuments(store.DocFilter{AllScopes: true})
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]domain.KnowledgeDocument{}
	for _, d := range ds {
		out[d.ExternalID] = d
	}
	return out
}

func (e *sweepEnv) getInterest(id int64) domain.KnowledgeInterest {
	e.t.Helper()
	in, err := e.st.GetInterest(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return in
}

func (e *sweepEnv) conn() domain.KnowledgeConnection {
	e.t.Helper()
	c, err := e.st.GetKnowledgeConnection()
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func adf(texts ...string) []byte {
	var content []any
	for _, t := range texts {
		content = append(content, map[string]any{"type": "paragraph",
			"content": []any{map[string]any{"type": "text", "text": t}}})
	}
	b, _ := json.Marshal(map[string]any{"version": 1, "type": "doc", "content": content})
	return b
}

// engEnv: o espaço ENG com três páginas e o item dele.
func engEnv(t *testing.T) (*sweepEnv, domain.KnowledgeInterest) {
	e := newSweepEnv(t)
	e.page("1", "Guia de deploy", "ENG", 3*time.Hour)
	e.page("2", "Arquitetura", "ENG", 2*time.Hour)
	e.page("3", "Plantão", "ENG", time.Hour)
	return e, e.space("ENG")
}

func TestSweepFirstLoadVerified(t *testing.T) {
	e, in := engEnv(t)
	sw := e.sweepOnce("")
	if sw.Status != "ok" || sw.Added != 3 || sw.Fetched != 3 || sw.Checked != 3 || sw.FinishedAt == nil {
		t.Fatalf("varredura = %+v, quer ok com added=3, fetched=3, checked=3", sw)
	}
	docs := e.docs()
	if len(docs) != 3 {
		t.Fatalf("documentos = %d, quer 3", len(docs))
	}
	for id, d := range docs {
		if d.Status != domain.DocVerificado || d.Origin != "base" || d.Blocks == 0 || len(d.Origins) == 0 {
			t.Errorf("página %s = %+v, quer verificada, da base, com blocos e ligada ao item", id, d)
		}
	}
	got := e.getInterest(in.ID)
	if got.PageCount != 3 || got.OverLimit != 0 || got.LastFullAt == nil || !got.LastFullAt.Equal(t0) || got.LastError != "" {
		t.Errorf("item = %+v, quer page_count=3 e last_full_at=t0", got)
	}
	if c := e.conn(); c.State != "ok" || c.Site != e.f.URL() || c.Since == nil {
		t.Errorf("conexão = %+v, quer ok com o site", c)
	}
	if e.publishes == 0 {
		t.Error("a varredura não publicou knowledge")
	}
}

func TestSweepIncrementalReadsOnlyChanged(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	reads := e.f.PageReads()

	e.clk.Add(time.Hour)
	sw := e.sweepOnce("")
	if n := e.f.PageReads() - reads; n != 0 || sw.Fetched != 0 {
		t.Fatalf("sem mudança: %d leituras (fetched=%d), quer 0", n, sw.Fetched)
	}
	if sw.Checked != 3 {
		t.Errorf("checked = %d, quer as 3 páginas conferidas pela versão", sw.Checked)
	}

	e.clk.Add(time.Hour)
	e.f.Bump("1", adf("Conteúdo da página Guia de deploy.", "Um parágrafo novo e curto."))
	reads = e.f.PageReads()
	sw = e.sweepOnce("")
	if n := e.f.PageReads() - reads; n != 1 || sw.Fetched != 1 || sw.Updated != 1 || sw.ToReview != 0 {
		t.Fatalf("depois do Bump: %d leituras, varredura %+v; quer 1 leitura e updated=1", n, sw)
	}
	if d := e.docs()["1"]; d.Version != 2 || d.Status != domain.DocVerificado {
		t.Errorf("página 1 = %+v, quer versão 2 verificada", d)
	}
}

func TestSweepSinceHasOneDaySlack(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	if cql := e.f.CQLs()[0]; strings.Contains(cql, "lastmodified >=") {
		t.Errorf("a primeira varredura do item é completa, sem lastmodified: %s", cql)
	}
	e.clk.Add(2 * time.Hour)
	e.sweepOnce("")
	cqls := e.f.CQLs()
	last := cqls[len(cqls)-1]
	want := `space = "ENG" AND type = page AND lastmodified >= "2026-11-30 10:00" order by lastmodified desc`
	if last != want {
		t.Errorf("CQL = %s\nquer %s", last, want)
	}
}

func TestSweepBigChangeToReview(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	e.clk.Add(time.Hour)
	e.f.Bump("2", nil)
	sw := e.sweepOnce("")
	if sw.ToReview != 1 || sw.Updated != 0 || sw.Fetched != 1 {
		t.Fatalf("varredura = %+v, quer to_review=1", sw)
	}
	d := e.docs()["2"]
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewMudouMuito {
		t.Errorf("página 2 = %+v, quer para_revisar/mudou_muito", d)
	}
}

func TestSweepFullDailyRemovesAndGone(t *testing.T) {
	e, in := engEnv(t)
	e.sweepOnce("")

	e.clk.Add(25 * time.Hour)
	e.f.Delete("2")
	e.page("3", "Plantão", "OPS", time.Hour) // mudou de espaço: 200 na leitura
	sw := e.sweepOnce("")
	if sw.Status != "ok" || sw.Removed != 1 {
		t.Fatalf("varredura = %+v, quer ok com removed=1", sw)
	}
	if cql := e.f.CQLs()[len(e.f.CQLs())-1]; strings.Contains(cql, "lastmodified >=") {
		t.Errorf("depois de 25 h a conferência é completa, sem lastmodified: %s", cql)
	}
	docs := e.docs()
	gone, ok := docs["2"]
	if !ok || gone.Status != domain.DocSumiu || gone.GoneReason != domain.GoneNaoExiste {
		t.Errorf("página 2 = %+v, quer sumiu/nao_existe", gone)
	}
	if len(gone.Origins) == 0 {
		t.Errorf("a sumida perdeu a ligação com o item: %+v", gone)
	}
	if _, ok := docs["3"]; ok {
		t.Error("a página que mudou de espaço continua na curadoria")
	}
	if d := docs["1"]; d.Status != domain.DocVerificado {
		t.Errorf("página 1 = %+v, quer verificada", d)
	}
	// Nas completas seguintes, a sumida não é lida de novo e continua ligada.
	e.clk.Add(25 * time.Hour)
	reads := e.f.PageReads()
	if sw := e.sweepOnce(""); sw.Status != "ok" || sw.Fetched != 0 {
		t.Errorf("terceira varredura = %+v, quer ok sem leituras", sw)
	}
	if n := e.f.PageReads() - reads; n != 0 {
		t.Errorf("a sumida foi lida de novo: %d leituras", n)
	}
	if d := e.docs()["2"]; d.Status != domain.DocSumiu || len(d.Origins) == 0 {
		t.Errorf("página 2 = %+v, quer sumiu e ligada", d)
	}
	got := e.getInterest(in.ID)
	// A sumida continua na curadoria, ligada ao item, e entra na conta.
	if got.LastFullAt == nil || !got.LastFullAt.Equal(t0.Add(50*time.Hour)) || got.PageCount != 2 {
		t.Errorf("item = %+v, quer last_full_at=agora e page_count=2 (a 1 e a sumida)", got)
	}
}

// Se a conferência para no meio da reconciliação, o desligado volta a ficar
// ligado e a próxima completa confere de novo.
func TestSweepReconcileCutRelinks(t *testing.T) {
	e, in := engEnv(t)
	e.sweepOnce("")
	e.clk.Add(25 * time.Hour)
	e.f.Delete("2")
	e.mu.Lock()
	e.failPage = map[string]error{"2": fmt.Errorf("teste: %w", knowledge.ErrTransient)}
	e.mu.Unlock()
	if sw := e.sweepOnce(""); sw.Status != "sem_conexao" {
		t.Fatalf("varredura = %+v, quer sem_conexao", sw)
	}
	if d := e.docs()["2"]; d.Status != domain.DocVerificado || len(d.Origins) == 0 {
		t.Errorf("página 2 = %+v, quer ainda verificada e ligada ao item", d)
	}
	if got := e.getInterest(in.ID); got.LastFullAt == nil || !got.LastFullAt.Equal(t0) {
		t.Errorf("item = %+v, quer o last_full_at de antes", got)
	}

	e.mu.Lock()
	e.failPage = nil
	e.mu.Unlock()
	e.clk.Add(time.Minute)
	if sw := e.sweepOnce(""); sw.Status != "ok" {
		t.Fatalf("varredura = %+v, quer ok", sw)
	}
	if d := e.docs()["2"]; d.Status != domain.DocSumiu || len(d.Origins) == 0 {
		t.Errorf("página 2 = %+v, quer sumiu e ligada", d)
	}
}

func TestSweepRereadsGone(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	d := e.docs()["1"]
	if err := e.st.MarkGone(d.ID, domain.GoneSemPermissao, t0); err != nil {
		t.Fatal(err)
	}
	e.clk.Add(time.Hour)
	reads := e.f.PageReads()
	sw := e.sweepOnce("")
	if n := e.f.PageReads() - reads; n != 1 || sw.Updated != 1 {
		t.Fatalf("a sumida com a mesma versão não foi lida de novo: %d leituras, %+v", n, sw)
	}
	if d := e.docs()["1"]; d.Status != domain.DocVerificado {
		t.Errorf("página 1 = %+v, quer de volta a verificada", d)
	}
}

func TestSweepNewItemLinksStoredPages(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	link := e.interest(domain.KnowledgeInterest{Kind: "pagina", Value: "1", Origin: "link"})
	reads := e.f.PageReads()
	sw := e.sweepOnce(strconv.FormatInt(link.ID, 10))
	if sw.Scope != strconv.FormatInt(link.ID, 10) || sw.Fetched != 0 || e.f.PageReads() != reads {
		t.Fatalf("varredura do item = %+v, quer só ligar sem ler", sw)
	}
	d := e.docs()["1"]
	if len(d.Origins) != 2 {
		t.Errorf("origens = %v, quer o espaço e o link", d.Origins)
	}
	if got := e.getInterest(link.ID); got.PageCount != 1 {
		t.Errorf("item = %+v, quer page_count=1", got)
	}
}

func TestSweepPastedLink(t *testing.T) {
	e := newSweepEnv(t)
	e.page("12", "Guia de deploy", "ENG", time.Hour)
	e.interest(domain.KnowledgeInterest{Kind: "pagina", Value: "12", Origin: "link"})
	sw := e.sweepOnce("")
	if sw.Added != 1 {
		t.Fatalf("varredura = %+v, quer added=1", sw)
	}
	want := "id in (12) AND type = page order by lastmodified desc"
	if cqls := e.f.CQLs(); len(cqls) != 1 || cqls[0] != want {
		t.Errorf("CQL = %v, quer [%s]", cqls, want)
	}
	if d := e.docs()["12"]; d.Origin != "link" || d.Status != domain.DocVerificado {
		t.Errorf("página 12 = %+v, quer link colado verificado", d)
	}
}

func TestSweepMaxPages(t *testing.T) {
	e, in := engEnv(t)
	set, err := e.st.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	set.KnowledgeMaxPages = 2
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	sw := e.sweepOnce("")
	if sw.Added != 2 || sw.Fetched != 2 {
		t.Fatalf("varredura = %+v, quer added=2", sw)
	}
	docs := e.docs()
	if _, ok := docs["1"]; ok || len(docs) != 2 {
		t.Errorf("documentos = %v, quer só as 2 mais recentes (2 e 3)", docs)
	}
	if got := e.getInterest(in.ID); got.OverLimit != 1 || got.PageCount != 2 {
		t.Errorf("item = %+v, quer page_count=2 e over_limit=1", got)
	}
}

func TestSweepMaxReads(t *testing.T) {
	e := newSweepEnv(t)
	for i := range 501 {
		e.page(strconv.Itoa(1000+i), fmt.Sprintf("Página %d", i), "ENG", time.Duration(i+1)*time.Minute)
	}
	e.space("ENG")
	e.runUntil(func() bool { return e.finished() >= 2 })
	l := e.sweeps()
	if len(l) != 2 {
		t.Fatalf("varreduras = %+v, quer 2", l)
	}
	first, second := l[1], l[0]
	if first.Status != "parcial" || first.Fetched != knowledge.MaxReadsPerSweep {
		t.Fatalf("primeira = %+v, quer parcial com fetched=500", first)
	}
	if second.Status != "ok" || second.Fetched != 1 || second.Added != 1 {
		t.Fatalf("segunda = %+v, quer ok com a página que faltou", second)
	}
	if !second.StartedAt.Equal(*first.FinishedAt) {
		t.Errorf("a segunda começou em %v, quer na hora (%v)", second.StartedAt, *first.FinishedAt)
	}
	if n := len(e.docs()); n != 501 {
		t.Errorf("documentos = %d, quer 501", n)
	}
}

func TestSweep429Waits(t *testing.T) {
	e, _ := engEnv(t)
	e.f.FailNext(429, 7*time.Second)
	sw := e.sweepOnce("")
	if sw.Status != "ok" || sw.Added != 3 {
		t.Fatalf("varredura = %+v, quer ok", sw)
	}
	if s := e.sleepsSeen(); len(s) != 1 || s[0] != 7*time.Second {
		t.Errorf("esperas = %v, quer [7s]", s)
	}
}

func TestSweep429Long(t *testing.T) {
	e, _ := engEnv(t)
	e.f.FailNext(429, 600*time.Second)
	e.runUntil(func() bool { return e.finished() >= 2 })
	l := e.sweeps()
	if len(l) != 2 {
		t.Fatalf("varreduras = %+v, quer 2", l)
	}
	first, second := l[1], l[0]
	if first.Status != "parcial" {
		t.Fatalf("primeira = %+v, quer parcial", first)
	}
	if second.Status != "ok" || second.Added != 3 {
		t.Fatalf("segunda = %+v, quer ok", second)
	}
	if wait := second.StartedAt.Sub(*first.FinishedAt); wait < 600*time.Second {
		t.Errorf("a segunda veio %v depois, quer pelo menos 600 s", wait)
	}
	for _, d := range e.sleepsSeen() {
		if d > time.Minute {
			t.Errorf("o laço dormiu %v de uma vez, quer acordar a cada minuto", d)
		}
	}
}

func TestSweep401Stops(t *testing.T) {
	e, _ := engEnv(t)
	e.f.Auth(sEmail, "outro-token")
	sw := e.sweepOnce("")
	if sw.Status != "erro" || sw.Error == "" {
		t.Fatalf("varredura = %+v, quer erro", sw)
	}
	if c := e.conn(); c.State != "token_recusado" {
		t.Fatalf("conexão = %+v, quer token_recusado", c)
	}
	reqs := len(e.f.Requests())

	if _, err := e.sw.SweepOnce(context.Background(), ""); !errors.Is(err, knowledge.ErrAuth) {
		t.Errorf("SweepOnce com o token recusado = %v, quer ErrAuth", err)
	}
	if _, err := e.sw.Trigger(""); !errors.Is(err, knowledge.ErrAuth) {
		t.Errorf("Trigger com o token recusado = %v, quer ErrAuth", err)
	}
	e.clk.Add(3 * time.Hour)
	e.runUntil(func() bool { return len(e.sleepsSeen()) >= 5 })
	if n := len(e.f.Requests()); n != reqs {
		t.Errorf("o Confluence recebeu %d pedidos depois do 401, quer 0", n-reqs)
	}
	if l := e.sweeps(); len(l) != 1 {
		t.Errorf("varreduras = %+v, quer só a do 401", l)
	}
}

func TestSweepNoNetworkKeepsCuration(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	pages, _, err := e.st.KnowledgeCounts()
	if err != nil {
		t.Fatal(err)
	}
	e.f.Close()
	e.clk.Add(61 * time.Minute)
	failedAt := e.clk.Now()
	e.runUntil(func() bool { return len(e.sleepsSeen()) >= 2 })

	if s := e.sleepsSeen(); len(s) != 2 || s[0] != 30*time.Second || s[1] != 60*time.Second {
		t.Errorf("esperas = %v, quer [30s 1m0s]", s)
	}
	l := e.sweeps()
	if len(l) != 3 || l[0].Status != "sem_conexao" || l[1].Status != "sem_conexao" || l[0].Error == "" {
		t.Fatalf("varreduras = %+v, quer duas sem_conexao depois da ok", l)
	}
	if c := e.conn(); c.State != "sem_conexao" || c.Since == nil || !c.Since.Equal(failedAt) {
		t.Errorf("conexão = %+v, quer sem_conexao desde a primeira falha (%v)", c, failedAt)
	}
	after, _, err := e.st.KnowledgeCounts()
	if err != nil {
		t.Fatal(err)
	}
	if after != pages || pages != 3 {
		t.Errorf("páginas = %d, quer as %d de antes", after, pages)
	}
}

func TestSweepNoCreds(t *testing.T) {
	e, _ := engEnv(t)
	if err := os.Remove(e.credsPath); err != nil {
		t.Fatal(err)
	}
	sw := e.sweepOnce("")
	if sw.Status != "sem_credencial" {
		t.Fatalf("varredura = %+v, quer sem_credencial", sw)
	}
	if c := e.conn(); c.State != "sem_credencial" {
		t.Errorf("conexão = %+v, quer sem_credencial", c)
	}
	if n := len(e.f.Requests()); n != 0 {
		t.Errorf("o Confluence recebeu %d pedidos sem credencial", n)
	}
}

func TestTriggerReturnsRunning(t *testing.T) {
	e, in := engEnv(t)
	item := strconv.FormatInt(in.ID, 10)
	a, err := e.sw.Trigger("")
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "rodando" || a.Scope != "" {
		t.Fatalf("Trigger = %+v, quer a nova rodando", a)
	}
	// Pedido de um item com a completa na fila: devolve a completa.
	b, err := e.sw.Trigger(item)
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != a.ID || b.Scope != "" {
		t.Fatalf("Trigger com uma rodando = %+v, quer a %d", b, a.ID)
	}

	// O laço dorme de verdade (até o ctx acabar); só o Trigger o acorda.
	e.sw.Sleep = func(ctx context.Context, d time.Duration) error {
		<-ctx.Done()
		return ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.sw.Run(ctx)
	}()
	defer func() { cancel(); <-done }()

	waitFinished := func(id int64) domain.KnowledgeSweep {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			for _, sw := range e.sweeps() {
				if sw.ID == id && sw.Status != "rodando" {
					return sw
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("a varredura %d não terminou", id)
		return domain.KnowledgeSweep{}
	}
	if got := waitFinished(a.ID); got.Status != "ok" || got.Added != 3 {
		t.Fatalf("a da fila terminou %+v, quer ok", got)
	}
	c, err := e.sw.Trigger(item)
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == a.ID || c.Scope != item {
		t.Fatalf("Trigger do item = %+v, quer uma nova do item", c)
	}
	if got := waitFinished(c.ID); got.Status != "ok" || got.Checked != 3 {
		t.Errorf("a do item terminou %+v, quer ok", got)
	}
	if l := e.sweeps(); len(l) != 2 {
		t.Errorf("varreduras = %+v, quer 2 (o pedido do item durante a completa não entra na fila)", l)
	}
}

func TestSweepErrorsNoToken(t *testing.T) {
	e, in := engEnv(t)
	e.f.FailNext(500, 0)
	if sw := e.sweepOnce(""); sw.Status != "sem_conexao" {
		t.Errorf("com 500: %+v, quer sem_conexao", sw)
	}
	e.f.FailNext(400, 0)
	if sw := e.sweepOnce(""); sw.Status != "ok" {
		t.Errorf("com 400 no item: %+v, quer ok (o erro fica no item)", sw)
	}
	if got := e.getInterest(in.ID); got.LastError == "" {
		t.Errorf("item = %+v, quer o last_error do 400", got)
	}
	e.f.Auth(sEmail, "outro-token")
	if sw := e.sweepOnce(""); sw.Status != "erro" {
		t.Errorf("com 401: %+v, quer erro", sw)
	}

	secrets := []string{sToken, base64.StdEncoding.EncodeToString([]byte(sEmail + ":" + sToken)), "Authorization"}
	check := func(where, s string) {
		for _, sec := range secrets {
			if strings.Contains(s, sec) {
				t.Errorf("%s leva %q: %s", where, sec, s)
			}
		}
	}
	for _, sw := range e.sweeps() {
		check("knowledge_sweeps.error", sw.Error)
	}
	ins, err := e.st.ListInterests()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range ins {
		check("knowledge_interests.last_error", in.LastError)
	}
	e.mu.Lock()
	logs := append([]string(nil), e.logs...)
	e.mu.Unlock()
	if len(logs) == 0 {
		t.Fatal("nenhum log capturado")
	}
	for _, l := range logs {
		check("log", l)
	}
}
