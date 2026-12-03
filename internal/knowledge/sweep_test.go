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
	shared    *knowledge.SharedSource

	mu        sync.Mutex
	failPage  map[string]error // Page desses ids falha assim, antes de ir ao simulado
	onPage    func(id string)  // chamado antes de cada leitura de página
	onPageCtx func(ctx context.Context, id string)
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
	e.shared = &knowledge.SharedSource{CredsPath: e.credsPath, NewSource: func(c knowledge.Creds) knowledge.Source {
		cl := confluence.New(c)
		cl.MinGap = 0
		cl.AllowLoopbackHTTP = true
		cl.Logf = e.logf
		return flaky{cl, e}
	}}
	e.sw = &knowledge.Sweeper{St: st, Source: e.shared.Get, IfCurrent: e.shared.IfCurrent, Now: e.clk.Now, Sleep: e.sleep,
		Publish: e.publish, Logf: e.logf}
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
	hook, hookCtx := f.e.onPage, f.e.onPageCtx
	f.e.mu.Unlock()
	if hook != nil {
		hook(id)
	}
	if hookCtx != nil {
		hookCtx(ctx, id)
	}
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

func TestSweepPublishesAtStartAndEnd(t *testing.T) {
	e, _ := engEnv(t)
	during := -1
	e.onPage = func(string) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if during < 0 {
			during = e.publishes
		}
	}
	e.sweepOnce("")
	if during != 1 {
		t.Fatalf("publicações antes da primeira leitura = %d, quer 1 (a linha rodando)", during)
	}
	if e.publishes != 2 {
		t.Fatalf("publicações no fim = %d, quer 2 (início e fim)", e.publishes)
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

// TestSweepUndoBringsOldPageBack: uma página antiga (fora da janela da
// incremental) tirada da curadoria e desfeita volta na próxima varredura, sem
// esperar a conferência completa do dia (FullEvery).
func TestSweepUndoBringsOldPageBack(t *testing.T) {
	e, _ := engEnv(t)
	e.page("9", "Manual antigo", "ENG", 90*24*time.Hour)
	e.sweepOnce("")
	d := e.docs()["9"]
	if d.Status != domain.DocVerificado {
		t.Fatalf("página 9 = %+v, quer verificada na primeira varredura", d)
	}
	for _, action := range []string{"tirar", "desfazer"} {
		if err := e.st.ReviewDocument(d.ID, action, nil, t0); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	e.clk.Add(time.Hour)
	sw := e.sweepOnce("")
	got, ok := e.docs()["9"]
	if !ok || got.Status != domain.DocVerificado {
		t.Fatalf("depois de desfazer, a página 9 não voltou (%+v, varredura %+v)", got, sw)
	}
	if cql := e.f.CQLs()[len(e.f.CQLs())-1]; strings.Contains(cql, "lastmodified >=") {
		t.Errorf("a conferência depois de desfazer precisa ser completa: %s", cql)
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

// Uma parcial que não andou (as 500 leituras falharam) não recomeça na
// hora: espera o intervalo, não relê as que falharam, e os itens de depois
// são conferidos.
func TestSweepPartialNoProgress(t *testing.T) {
	cases := map[string]error{
		"pedido recusado": knowledge.RequestError{Status: 400, Msg: "teste"},
		"sumida na busca": knowledge.GoneError{Status: 404},
		"sem permissão":   knowledge.GoneError{Status: 403},
	}
	for name, failure := range cases {
		t.Run(name, func(t *testing.T) {
			e := newSweepEnv(t)
			e.failPage = map[string]error{}
			for i := range 501 {
				id := strconv.Itoa(1000 + i)
				e.page(id, fmt.Sprintf("Página %d", i), "ENG", time.Duration(i+1)*time.Minute)
				e.failPage[id] = failure
			}
			e.page("9", "Plantão", "OPS", time.Hour)
			e.space("ENG")
			e.space("OPS")
			e.runUntil(func() bool { return e.finished() >= 2 })
			l := e.sweeps()
			if len(l) != 2 {
				t.Fatalf("varreduras = %+v, quer 2", l)
			}
			first, second := l[1], l[0]
			if first.Status != "parcial" || first.Fetched != knowledge.MaxReadsPerSweep || first.Added != 0 {
				t.Fatalf("primeira = %+v, quer parcial sem nada novo", first)
			}
			if wait := second.StartedAt.Sub(*first.FinishedAt); wait < time.Hour {
				t.Errorf("a parcial sem avanço recomeçou %v depois, quer o intervalo (1 h)", wait)
			}
			if second.Status != "ok" || second.Fetched != 2 || second.Added != 1 {
				t.Errorf("segunda = %+v, quer ok lendo só a que faltava e a do OPS", second)
			}
			if _, ok := e.docs()["9"]; !ok {
				t.Error("o item OPS, depois do ENG, não foi conferido")
			}
		})
	}
}

// A sumida que a busca ainda lista, na mesma versão, é relida no máximo
// uma vez por dia.
func TestSweepGoneListedReadOncePerDay(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	d := e.docs()["1"]
	if err := e.st.MarkGone(d.ID, domain.GoneNaoExiste, t0); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.failPage = map[string]error{"1": knowledge.GoneError{Status: 404}}
	e.mu.Unlock()
	for i, step := range []struct {
		after time.Duration
		reads int
	}{{time.Hour, 1}, {time.Hour, 0}, {25 * time.Hour, 1}} {
		e.clk.Add(step.after)
		if sw := e.sweepOnce(""); sw.Status != "ok" || sw.Fetched != step.reads {
			t.Errorf("varredura %d = %+v, quer ok com %d leitura(s)", i+2, sw, step.reads)
		}
	}
	if d := e.docs()["1"]; d.Status != domain.DocSumiu || len(d.Origins) == 0 {
		t.Errorf("página 1 = %+v, quer sumiu e ligada", d)
	}
}

// Uma de item só, ok, não muda a base do since das completas.
func TestSweepSinceIgnoresItemSweep(t *testing.T) {
	e, in := engEnv(t)
	e.sweepOnce("")
	e.clk.Add(2 * time.Hour)
	e.sweepOnce(strconv.FormatInt(in.ID, 10))
	e.clk.Add(time.Hour)
	e.sweepOnce("")
	cqls := e.f.CQLs()
	if last := cqls[len(cqls)-1]; !strings.Contains(last, `lastmodified >= "2026-11-30 10:00"`) {
		t.Errorf("CQL = %s, quer o since da completa (início − 24 h)", last)
	}
}

// Ao subir depois de um "o Cockpit reiniciou", varre na hora (Review Focus 3).
func TestRunResumesAfterRestart(t *testing.T) {
	e, _ := engEnv(t)
	e.sweepOnce("")
	e.clk.Add(5 * time.Minute)
	if _, _, err := e.st.StartSweep("", e.clk.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.st.FailRunningSweeps(e.clk.Now()); err != nil {
		t.Fatal(err)
	}
	restartAt := e.clk.Now()
	e.runUntil(func() bool { return e.finished() >= 3 })
	l := e.sweeps()
	if len(l) != 3 || l[1].Status != "erro" || l[0].Status != "ok" {
		t.Fatalf("varreduras = %+v, quer a ok, a do reinício e uma ok nova", l)
	}
	if !l[0].StartedAt.Equal(restartAt) {
		t.Errorf("a nova começou em %v, quer na subida (%v)", l[0].StartedAt, restartAt)
	}
}

// Sem login, o laço não gira: uma linha sem_credencial por intervalo e uma
// espera por minuto.
func TestRunNoCredsDoesNotSpin(t *testing.T) {
	e, _ := engEnv(t)
	if err := os.Remove(e.credsPath); err != nil {
		t.Fatal(err)
	}
	end := t0.Add(3 * time.Hour)
	e.runUntil(func() bool { return !e.clk.Now().Before(end) })
	l := e.sweeps()
	if len(l) < 3 || len(l) > 4 {
		t.Errorf("em 3 h sem login, %d varreduras; quer uma por hora", len(l))
	}
	for _, sw := range l {
		if sw.Status != "sem_credencial" {
			t.Errorf("varredura = %+v, quer sem_credencial", sw)
		}
	}
	if n := len(e.sleepsSeen()); n > 185 {
		t.Errorf("%d esperas em 3 h, quer uma por minuto", n)
	}
}

// finishFails é o store com o FinishSweep falhando nas primeiras n vezes.
type finishFails struct {
	knowledge.Store
	n int
}

func (f *finishFails) FinishSweep(sw domain.KnowledgeSweep, now time.Time) error {
	if f.n > 0 {
		f.n--
		return errors.New("teste: banco ocupado")
	}
	return f.Store.FinishSweep(sw, now)
}

// Se gravar o fim falha duas vezes, a linha fecha com erro numa chamada à
// parte e não prende as próximas.
func TestSweepFinishFailsNeverStuck(t *testing.T) {
	e, _ := engEnv(t)
	e.sw.St = &finishFails{Store: e.st, n: 1}
	if sw := e.sweepOnce(""); sw.Status != "ok" {
		t.Errorf("com uma falha ao gravar: %+v, quer ok (a segunda tentativa grava)", sw)
	}
	if l := e.sweeps(); l[0].Status != "ok" {
		t.Errorf("linha = %+v, quer ok", l[0])
	}
	e.sw.St = &finishFails{Store: e.st, n: 2}
	e.clk.Add(time.Hour)
	e.sweepOnce("")
	if l := e.sweeps(); l[0].Status != "erro" {
		t.Errorf("linha = %+v, quer erro (nunca rodando)", l[0])
	}
	e.sw.St = e.st
	e.clk.Add(time.Hour)
	if sw := e.sweepOnce(""); sw.Status != "ok" {
		t.Errorf("a seguinte = %+v, quer ok", sw)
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

// waitSweep espera a varredura que match escolhe terminar, com o laço
// rodando em outra goroutine.
func (e *sweepEnv) waitSweep(what string, match func(domain.KnowledgeSweep) bool) domain.KnowledgeSweep {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, sw := range e.sweeps() {
			if match(sw) && sw.Status != "rodando" {
				return sw
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatalf("%s não terminou: %+v", what, e.sweeps())
	return domain.KnowledgeSweep{}
}

func (e *sweepEnv) setOnPage(f func(string)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onPage = f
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
	// Pedido de um item com a completa na fila, antes de ela ler os itens:
	// devolve a completa, que já vai conferir o item.
	b, err := e.sw.Trigger(item)
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != a.ID || b.Scope != "" {
		t.Fatalf("Trigger com uma rodando = %+v, quer a %d", b, a.ID)
	}

	// Um link colado no meio da completa (ela já leu os itens): o Trigger
	// devolve a completa, e a do link roda logo depois dela.
	var link domain.KnowledgeInterest
	var during domain.KnowledgeSweep
	var duringErr error
	var once sync.Once
	e.setOnPage(func(string) {
		once.Do(func() {
			link = e.interest(domain.KnowledgeInterest{Kind: "pagina", Value: "1", Origin: "link"})
			during, duringErr = e.sw.Trigger(strconv.FormatInt(link.ID, 10))
		})
	})

	// O laço dorme de verdade (até o ctx acabar): se esperasse o intervalo
	// entre uma e outra, a do link não rodaria.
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

	if got := e.waitSweep("a completa", func(sw domain.KnowledgeSweep) bool { return sw.ID == a.ID }); got.Status != "ok" || got.Added != 3 {
		t.Fatalf("a da fila terminou %+v, quer ok", got)
	}
	if duringErr != nil || during.ID != a.ID {
		t.Fatalf("Trigger do link durante a completa = %+v, %v; quer a %d", during, duringErr, a.ID)
	}
	linkScope := strconv.FormatInt(link.ID, 10)
	if got := e.waitSweep("a do link", func(sw domain.KnowledgeSweep) bool { return sw.Scope == linkScope }); got.Status != "ok" || got.Checked != 1 {
		t.Fatalf("a do link terminou %+v, quer ok", got)
	}
	if d := e.docs()["1"]; len(d.Origins) != 2 {
		t.Errorf("origens da página 1 = %v, quer o espaço e o link", d.Origins)
	}
	if l := e.sweeps(); len(l) != 2 {
		t.Errorf("varreduras = %+v, quer a completa e a do link (o pedido coberto pela completa não roda)", l)
	}

	// O contrário: tudo pedido durante a de um item roda logo depois dela.
	e.clk.Add(time.Minute)
	e.f.Bump("2", adf("Conteúdo da página Arquitetura.", "Mais uma linha."))
	var full domain.KnowledgeSweep
	var fullErr error
	once = sync.Once{}
	e.setOnPage(func(string) {
		once.Do(func() { full, fullErr = e.sw.Trigger("") })
	})
	x, err := e.sw.Trigger(item)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.waitSweep("a do item", func(sw domain.KnowledgeSweep) bool { return sw.ID == x.ID }); got.Status != "ok" || got.Updated != 1 {
		t.Fatalf("a do item terminou %+v, quer ok com a página 2 atualizada", got)
	}
	if fullErr != nil || full.ID != x.ID {
		t.Fatalf("Trigger de tudo durante a do item = %+v, %v; quer a %d", full, fullErr, x.ID)
	}
	if got := e.waitSweep("a completa pedida", func(sw domain.KnowledgeSweep) bool { return sw.ID > x.ID && sw.Scope == "" }); got.Status != "ok" {
		t.Errorf("a completa pedida terminou %+v, quer ok", got)
	}
	e.setOnPage(nil)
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

// Rede de segurança do fim da varredura: a página da base que ficou sem item
// nenhum (por um caminho que não passou pelo DropUncovered) sai da curadoria;
// a da busca sem item segue o próprio ciclo.
func TestSweepFinishDropsOrphanPages(t *testing.T) {
	e, in := engEnv(t)
	e.sweepOnce("")
	// Uma página da base que ficou sem item: não está mais no espaço, então a
	// varredura incremental não a lista de novo.
	page := func(ext, origin string, interests ...int64) int64 {
		id, _, err := e.st.ApplyPage(store.PageInput{SourceID: e.src, ExternalID: ext, Title: "Página " + ext, SpaceKey: "ENG",
			URL: e.f.URL() + "/wiki/spaces/ENG/pages/" + ext, Version: 1, ModifiedAt: t0, Origin: origin,
			InterestIDs: interests}, t0)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	lost := page("50", "base", in.ID)
	if _, err := e.st.DB.Exec(`DELETE FROM knowledge_document_interests WHERE document_id = ?`, lost); err != nil {
		t.Fatal(err)
	}
	search := page("99", "busca")
	e.clk.Add(time.Minute)
	sw := e.sweepOnce("")
	if sw.Removed != 1 {
		t.Errorf("varredura saíram = %d, quer 1", sw.Removed)
	}
	docs := e.docs()
	if _, ok := docs["50"]; ok {
		t.Error("a página sem item ficou na curadoria")
	}
	if d, ok := docs["99"]; !ok || d.ID != search {
		t.Error("a página da busca sem item saiu")
	}
	if len(docs) != 4 {
		t.Errorf("documentos = %d, quer 4", len(docs))
	}
}
