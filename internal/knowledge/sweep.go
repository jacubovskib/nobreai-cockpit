package knowledge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Números fixos do agendador (spec, "O agendador").
const (
	MaxReadsPerSweep = 500
	FullEvery        = 24 * time.Hour
	BackoffMin       = 30 * time.Second
	BackoffMax       = 30 * time.Minute
	MaxRetryWait     = time.Minute
)

const (
	tickEvery = time.Minute
	// sinceSlack é a folga do lastmodified: cobre o fuso do Confluence.
	sinceSlack = 24 * time.Hour
	// idsBatch é o tamanho do lote de "id in (…)" dos itens pagina.
	idsBatch = 50
	// maxRateTries é quantos 429 curtos seguidos o mesmo pedido aguenta antes
	// de a varredura fechar parcial.
	maxRateTries = 3
	// sweepsLookback é quantas varreduras o laço olha para achar a última
	// completa (o store guarda 50).
	sweepsLookback = 50
)

// Estados da varredura (knowledge_sweeps.status) e da conexão.
const (
	sweepRunning   = "rodando"
	sweepOK        = "ok"
	sweepPartial   = "parcial"
	sweepError     = "erro"
	sweepOffline   = "sem_conexao"
	sweepNoCreds   = "sem_credencial"
	connOK         = "ok"
	connRefused    = "token_recusado"
	connOffline    = "sem_conexao"
	connNoCreds    = "sem_credencial"
	stoppedMessage = "o Cockpit parou antes do fim"
)

// Sweeper é o agendador da curadoria: confere os itens ativos da base no
// Confluence e aplica o que mudou. Uma varredura por vez (o StartSweep do
// store garante).
//
// Source é a fonte compartilhada do daemon (SharedSource.Get): o Sweeper
// nunca monta um cliente. Sem login, Source devolve ErrNoCreds. IfCurrent é
// o SharedSource.IfCurrent: o estado da conexão do fim da varredura só é
// gravado se a credencial com que ela começou ainda é a do arquivo (um login
// feito no meio vale mais); nil = grava sempre. Sleep é a
// única espera do pacote (o minuto do laço, o backoff e o Retry-After),
// para o teste trocar pelo relógio falso; nil = espera de verdade,
// respeitando o ctx. Now nil = time.Now.
type Sweeper struct {
	St        Store
	Source    func() (Source, Creds, error)
	IfCurrent func(cr Creds, write func()) bool
	Now       func() time.Time
	Sleep     func(ctx context.Context, d time.Duration) error
	Publish   func(string)
	Logf      func(string, ...any)

	mu       sync.Mutex
	pending  *domain.KnowledgeSweep // criada pelo Trigger, esperando o laço
	queued   map[string]bool        // pedidos feitos com outra rodando; "" = tudo
	listed   int64                  // a varredura rodando que já leu a lista de itens
	wake     context.CancelFunc     // acorda o laço da espera do minuto
	failures int                    // sem_conexao seguidas
	retryAt  *time.Time             // próxima completa antes do intervalo (parcial ou backoff)
	failed   map[string]failedRead  // id@versão cuja leitura falhou (só na memória)

	// gate: cada varredura roda com o RLock; o Halt pega o Lock, o que
	// espera a que roda terminar e segura as próximas até o fim dele.
	gate      sync.RWMutex
	runCancel context.CancelFunc // cancela a varredura rodando
	halt      string             // motivo do Halt em curso ("" = nenhum)
}

// failedRead é uma leitura que falhou. A de erro de pedido (ou de conteúdo
// ilegível) não se repete na mesma versão até o daemon reiniciar; a da
// página sumida que a busca ainda lista, só uma vez por dia.
type failedRead struct {
	at   time.Time
	gone bool
}

func readKey(id string, version int) string { return id + "@" + strconv.Itoa(version) }

func (s *Sweeper) noteFailed(ref PageRef, gone bool) {
	at := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil {
		s.failed = map[string]failedRead{}
	}
	s.failed[readKey(ref.ID, ref.Version)] = failedRead{at: at, gone: gone}
}

// skipRead diz se a leitura desta versão já falhou e não vale repetir agora.
func (s *Sweeper) skipRead(ref PageRef) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	key := readKey(ref.ID, ref.Version)
	f, ok := s.failed[key]
	if !ok {
		return false
	}
	if f.gone && now.Sub(f.at) >= FullEvery {
		delete(s.failed, key)
		return false
	}
	return true
}

func (s *Sweeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Sweeper) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Sweeper) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

func (s *Sweeper) publish() {
	if s.Publish != nil {
		s.Publish("knowledge")
	}
}

func (s *Sweeper) source() (Source, Creds, error) {
	if s.Source == nil {
		return nil, Creds{}, ErrNoCreds
	}
	return s.Source()
}

// --- Uma varredura ---------------------------------------------------------------

// errReadCap: a varredura chegou às 500 leituras; o resto fica para a
// próxima (na hora, se esta andou).
var errReadCap = errors.New("limite de leituras da varredura")

// rateWait: o Confluence pediu para esperar mais que MaxRetryWait.
type rateWait struct{ after time.Duration }

func (e rateWait) Error() string {
	return fmt.Sprintf("o Confluence pediu para esperar %s", e.after)
}

// noCreds embrulha o erro do Source (sem login, arquivo aberto ou ilegível).
type noCreds struct{ err error }

func (e noCreds) Error() string { return e.err.Error() }

// sweepRun é o estado de uma varredura rodando.
type sweepRun struct {
	s        *Sweeper
	ctx      context.Context
	sw       *domain.KnowledgeSweep
	src      Source
	creds    Creds
	sourceID int64
	start    time.Time
	since    *time.Time // início da última completa ok − 24 h; nil = toda conferência é completa
	maxPages int
	total    int     // páginas na curadoria (menos as recusadas)
	drop     []int64 // desligados que a leitura confirmou fora do item
	newGone  int     // páginas que sumiram nesta varredura
}

// progressed diz se a varredura mudou alguma coisa na curadoria. Uma parcial
// que não andou não recomeça na hora: gastaria o limite nas mesmas leituras.
func (r *sweepRun) progressed() bool {
	return r.sw.Added+r.sw.Updated+r.sw.ToReview+r.newGone > 0
}

// itemRun é a conta de um item nesta varredura.
type itemRun struct {
	in      domain.KnowledgeInterest
	full    bool
	seen    []string // ids da listagem
	pages   int      // páginas do item na curadoria
	added   int
	over    int // ficaram de fora pelo limite de páginas
	lastErr string
	cut     bool // a listagem parou no meio: sem reconciliação
}

func (s *Sweeper) run(ctx context.Context, sw domain.KnowledgeSweep) domain.KnowledgeSweep {
	s.gate.RLock()
	defer s.gate.RUnlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	if s.halt != "" {
		cancel() // um Halt está esperando: esta nem começa
	}
	s.runCancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.runCancel = nil
		s.mu.Unlock()
	}()
	// A linha já está rodando: a web mostra o "lendo agora" na hora, e não só
	// no fim (finish publica de novo).
	s.publish()
	r := &sweepRun{s: s, ctx: ctx, sw: &sw, start: s.now()}
	err := r.do()
	s.finish(r, err)
	return sw
}

// Motivos do Halt, gravados como o erro da varredura interrompida.
const (
	HaltLogout = "a atualização parou: o login do Confluence foi apagado"
	HaltWipe   = "a atualização parou: a curadoria foi apagada"
)

// Halt para a varredura rodando (o ctx dela é cancelado e ela fecha com
// reason), espera ela terminar e roda fn sem nenhuma varredura no ar: o
// logout apaga a credencial e o "Apagar a curadoria" apaga as tabelas sem
// que uma varredura continue lendo com o token velho ou grave por cima. A
// pedida e ainda não rodada fecha com reason, e a fila se perde. Depois do
// Halt, o laço segue normalmente.
func (s *Sweeper) Halt(reason string, fn func() error) error {
	s.mu.Lock()
	s.halt = reason
	if s.runCancel != nil {
		s.runCancel()
	}
	pending := s.pending
	s.pending, s.queued = nil, nil
	s.mu.Unlock()
	s.gate.Lock()
	defer func() {
		s.mu.Lock()
		s.halt = ""
		s.mu.Unlock()
		s.gate.Unlock()
	}()
	if pending != nil {
		now := s.now()
		pending.Status, pending.Error = sweepError, reason
		s.store(pending, now)
	}
	return fn()
}

// haltReason é o motivo do Halt em curso, ou "".
func (s *Sweeper) haltReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.halt
}

func (r *sweepRun) do() error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	st := r.s.St
	src, creds, err := r.s.source()
	if err != nil {
		return noCreds{err}
	}
	r.src, r.creds = src, creds
	if c, err := st.GetKnowledgeConnection(); err != nil {
		return err
	} else if c.State == connRefused {
		return ErrAuth
	}
	if r.sourceID, err = st.EnsureKnowledgeSource(creds.Site, r.start); err != nil {
		return err
	}
	set, err := st.GetSettings()
	if err != nil {
		return err
	}
	r.maxPages = set.KnowledgeMaxPages
	if r.maxPages <= 0 {
		r.maxPages = domain.DefaultSettings().KnowledgeMaxPages
	}
	if r.total, _, err = st.KnowledgeCounts(); err != nil {
		return err
	}
	// A base do since é a última completa ok: a de um item só não conferiu
	// os outros.
	lastOK, err := r.s.lastFull(true)
	if err != nil {
		return err
	}
	if lastOK != nil {
		t := lastOK.StartedAt.Add(-sinceSlack)
		r.since = &t
	}
	r.s.listing(*r.sw)
	items, err := r.items()
	if err != nil {
		return err
	}
	var byID, others []*itemRun
	for _, in := range items {
		ir := &itemRun{in: in, full: r.since == nil || in.LastFullAt == nil || r.start.Sub(*in.LastFullAt) >= FullEvery}
		if in.Kind == "pagina" {
			byID = append(byID, ir)
		} else {
			others = append(others, ir)
		}
	}
	// Os links colados e as páginas soltas vêm primeiro: foram escolhidos
	// um a um, e passam na frente no limite de páginas.
	for start := 0; start < len(byID); start += idsBatch {
		if err := r.pageBatch(byID[start:min(start+idsBatch, len(byID))]); err != nil {
			return err
		}
	}
	for _, ir := range others {
		if err := r.item(ir); err != nil {
			return err
		}
	}
	return nil
}

// items são os itens ativos da fonte do login, só o do escopo quando há um.
func (r *sweepRun) items() ([]domain.KnowledgeInterest, error) {
	all, err := r.s.St.ListInterests()
	if err != nil {
		return nil, err
	}
	var want int64
	if r.sw.Scope != "" {
		if want, err = strconv.ParseInt(r.sw.Scope, 10, 64); err != nil {
			return nil, fmt.Errorf("escopo inválido: %q", r.sw.Scope)
		}
	}
	var out []domain.KnowledgeInterest
	for _, in := range all {
		if in.SourceID != r.sourceID || in.Status != "ativo" || (want != 0 && in.ID != want) {
			continue
		}
		out = append(out, in)
	}
	if want != 0 && len(out) == 0 {
		return nil, errors.New("esse item não está ativo na base")
	}
	return out, nil
}

// item confere um item espaco, arvore ou label.
func (r *sweepRun) item(ir *itemRun) error {
	var since *time.Time
	if !ir.full {
		since = r.since
	}
	cql := InterestCQL(ir.in.Kind, ir.in.Value, ir.in.SpaceKey, since)
	if cql == "" {
		ir.lastErr, ir.cut = "o item não forma uma busca válida", true
		return r.close(ir)
	}
	err := r.list(cql, func(ref PageRef, st store.DocState, known bool) error {
		return r.seen(ref, st, known, []*itemRun{ir})
	})
	if err != nil && !r.itemFailed(err, []*itemRun{ir}) {
		return err
	}
	return r.close(ir)
}

// pageBatch confere itens pagina com um "id in (…)". A listagem não tem
// lastmodified (o IDsCQL não leva), então é sempre inteira; a reconciliação
// só roda na conferência completa do item, como nos outros tipos.
func (r *sweepRun) pageBatch(batch []*itemRun) error {
	byID := map[string][]*itemRun{}
	var ids []string
	for _, ir := range batch {
		v := strings.TrimSpace(ir.in.Value)
		if !isID(v) {
			ir.lastErr, ir.cut = "o item não é o id de uma página", true
			continue
		}
		if _, ok := byID[v]; !ok {
			ids = append(ids, v)
		}
		byID[v] = append(byID[v], ir)
	}
	if len(ids) > 0 {
		err := r.list(IDsCQL(ids), func(ref PageRef, st store.DocState, known bool) error {
			if irs := byID[ref.ID]; len(irs) > 0 {
				return r.seen(ref, st, known, irs)
			}
			return nil
		})
		if err != nil && !r.itemFailed(err, batch) {
			return err
		}
	}
	for _, ir := range batch {
		if err := r.close(ir); err != nil {
			return err
		}
	}
	return nil
}

// itemFailed trata o erro que fica só no item (RequestError na busca): grava
// no item, que perde a reconciliação desta vez, e a varredura segue.
func (r *sweepRun) itemFailed(err error, irs []*itemRun) bool {
	var rq RequestError
	if r.ctx.Err() != nil || !errors.As(err, &rq) {
		return false
	}
	for _, ir := range irs {
		ir.lastErr, ir.cut = rq.Error(), true
	}
	return true
}

// list roda o CQL, da página modificada mais recente para a mais antiga,
// seguindo o Next, e chama each com o estado guardado de cada resultado.
func (r *sweepRun) list(cql string, each func(ref PageRef, st store.DocState, known bool) error) error {
	q := cql + " order by lastmodified desc"
	cursor := ""
	for {
		var pg SearchPage
		err := r.call(func() (err error) {
			pg, err = r.src.Search(r.ctx, q, cursor)
			return err
		})
		if err != nil {
			return err
		}
		ids := make([]string, len(pg.Results))
		for i, ref := range pg.Results {
			ids[i] = ref.ID
		}
		states, err := r.s.St.DocStates(r.sourceID, ids)
		if err != nil {
			return err
		}
		for _, ref := range pg.Results {
			st, known := states[ref.ID]
			if err := each(ref, st, known); err != nil {
				return err
			}
		}
		if pg.Next == "" {
			return nil
		}
		if pg.Next == cursor {
			return RequestError{Msg: "a busca do Confluence repetiu a mesma página de resultados"}
		}
		cursor = pg.Next
	}
}

// seen decide o que fazer com um resultado da busca: página nova entra (se
// cabe no limite); versão nova ou página sumida é lida de novo; a recusada e
// a de versão já vista só ficam ligadas aos itens que a viram (assim um item
// novo liga as páginas já guardadas, e a página da busca vira Verificada).
func (r *sweepRun) seen(ref PageRef, st store.DocState, known bool, irs []*itemRun) error {
	r.sw.Checked++
	for _, ir := range irs {
		ir.seen = append(ir.seen, ref.ID)
	}
	switch {
	case known && st.Status == domain.DocRecusado:
		return r.link(st.ID, irs)
	case known && st.Status != domain.DocSumiu && ref.Version == st.Version:
		return r.keep(st.ID, irs)
	case !known && r.total >= r.maxPages:
		for _, ir := range irs {
			ir.over++
		}
		return nil
	case r.s.skipRead(ref):
		// A leitura desta versão já falhou: não gasta o limite de novo.
		if !known {
			return nil
		}
		return r.keep(st.ID, irs)
	case known:
		return r.read(ref, &st, irs)
	}
	return r.read(ref, nil, irs)
}

// keep conta a página guardada nos itens e a deixa ligada a eles.
func (r *sweepRun) keep(docID int64, irs []*itemRun) error {
	for _, ir := range irs {
		ir.pages++
	}
	return r.link(docID, irs)
}

func (r *sweepRun) link(docID int64, irs []*itemRun) error {
	for _, ir := range irs {
		if err := r.s.St.LinkInterest(docID, ir.in.ID); err != nil {
			return err
		}
	}
	return nil
}

// fetch lê a página, contando no limite de leituras da varredura.
func (r *sweepRun) fetch(id string) (Page, error) {
	if r.sw.Fetched >= MaxReadsPerSweep {
		return Page{}, errReadCap
	}
	r.sw.Fetched++
	var p Page
	err := r.call(func() (err error) {
		p, err = r.src.Page(r.ctx, id)
		return err
	})
	return p, err
}

// read lê a página e a aplica. st é o estado guardado (nil = página nova).
func (r *sweepRun) read(ref PageRef, st *store.DocState, irs []*itemRun) error {
	id := ref.ID
	p, err := r.fetch(id)
	var gone GoneError
	var rq RequestError
	switch {
	case r.ctx.Err() != nil:
		return r.ctx.Err()
	case errors.As(err, &gone):
		// A busca listou, mas a página não abre: não lê de novo hoje.
		r.s.noteFailed(ref, true)
		if st == nil {
			return nil // nova que não abre: não há o que marcar
		}
		if st.Status != domain.DocSumiu {
			r.newGone++
		}
		if err := r.markGone(st.ID, gone); err != nil {
			return err
		}
		return r.keep(st.ID, irs)
	case errors.As(err, &rq):
		return r.pageFailed(ref, rq.Error(), st, irs)
	case err != nil:
		return err
	}
	bs, truncated, err := blocks.Split(p.Body)
	if err != nil {
		return r.pageFailed(ref, "o conteúdo veio num formato que o Cockpit não lê", st, irs)
	}
	origin := "base"
	ids := make([]int64, len(irs))
	for i, ir := range irs {
		ids[i] = ir.in.ID
		if ir.in.Origin == "link" {
			origin = "link"
		}
	}
	_, res, err := r.s.St.ApplyPage(store.PageInput{
		SourceID: r.sourceID, ExternalID: id, Title: p.Title, SpaceKey: p.SpaceKey, URL: p.URL,
		Version: p.Version, ModifiedAt: p.ModifiedAt, Blocks: bs, Truncated: truncated,
		InterestIDs: ids, Origin: origin,
	}, r.s.now())
	if err != nil {
		return err
	}
	switch res {
	case store.ApplyNovo:
		r.sw.Added++
	case store.ApplyAtualizado:
		r.sw.Updated++
	case store.ApplyParaRevisar:
		r.sw.ToReview++
	}
	if res == store.ApplyRecusado {
		return nil
	}
	if st == nil {
		r.total++
	}
	for _, ir := range irs {
		ir.pages++
		if st == nil {
			ir.added++
		}
	}
	return nil
}

// pageFailed: a leitura de uma página deu um erro que não para a varredura.
// Fica no item, a versão não é lida de novo até mudar (ou o daemon
// reiniciar), e a página guardada continua ligada.
func (r *sweepRun) pageFailed(ref PageRef, msg string, st *store.DocState, irs []*itemRun) error {
	r.s.noteFailed(ref, false)
	r.s.logf("conhecimento: página %s: %s", ref.ID, r.clean(msg))
	for _, ir := range irs {
		ir.lastErr = "página " + ref.ID + ": " + msg
	}
	if st == nil {
		return nil
	}
	return r.keep(st.ID, irs)
}

func (r *sweepRun) markGone(docID int64, gone GoneError) error {
	reason := domain.GoneNaoExiste
	if gone.Status == 403 {
		reason = domain.GoneSemPermissao
	}
	return r.s.St.MarkGone(docID, reason, r.s.now())
}

// close fecha o item: na conferência completa que listou tudo, reconcilia e
// grava last_full_at; senão guarda o last_full_at e o over_limit de antes,
// e soma ao page_count só as páginas novas.
func (r *sweepRun) close(ir *itemRun) error {
	in := ir.in
	lastFull, pages, over := in.LastFullAt, in.PageCount+ir.added, in.OverLimit
	if ir.full && !ir.cut {
		if err := r.reconcile(ir); err != nil {
			return err
		}
		now := r.s.now()
		lastFull, pages, over = &now, ir.pages, ir.over
	}
	return r.s.St.SetInterestStats(in.ID, pages, over, lastFull, r.clean(ir.lastErr))
}

// reconcile desliga do item as páginas que a listagem completa não trouxe e
// lê cada uma: 403/404 vira sumiu e continua ligada (aparece na Curadoria
// com o motivo); 200 quer dizer que saiu do item, e ela sai da curadoria no
// fim da varredura se nenhum outro item a cobrir. Se a varredura parar no
// meio, as que faltam voltam a ficar ligadas, e a próxima completa confere
// de novo.
func (r *sweepRun) reconcile(ir *itemRun) error {
	unlinked, err := r.s.St.UnlinkMissing(ir.in.ID, ir.seen)
	if err != nil {
		return err
	}
	for i, docID := range unlinked {
		if err := r.recheck(ir, docID); err != nil {
			for _, id := range unlinked[i:] {
				if lerr := r.s.St.LinkInterest(id, ir.in.ID); lerr != nil {
					r.s.logf("conhecimento: religando o documento %d: %v", id, lerr)
				}
			}
			return err
		}
	}
	return nil
}

// recheck lê um documento desligado (a leitura conta no limite).
func (r *sweepRun) recheck(ir *itemRun, docID int64) error {
	doc, _, _, err := r.s.St.GetDocument(docID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch doc.Status {
	case domain.DocRecusado:
		return nil // fica, desligada, para não voltar
	case domain.DocSumiu:
		// Já confirmada sumida: continua ligada, sem ler de novo a cada
		// completa (centenas delas prenderiam a varredura no limite de
		// leituras). Se voltar ao item, a listagem a traz e ela é lida.
		ir.pages++
		return r.s.St.LinkInterest(docID, ir.in.ID)
	}
	_, err = r.fetch(doc.ExternalID)
	var gone GoneError
	var rq RequestError
	switch {
	case r.ctx.Err() != nil:
		return r.ctx.Err()
	case errors.As(err, &gone):
		r.newGone++
		if err := r.markGone(docID, gone); err != nil {
			return err
		}
		ir.pages++
		return r.s.St.LinkInterest(docID, ir.in.ID)
	case errors.As(err, &rq):
		// Sem certeza de que saiu: continua ligada.
		ir.lastErr = "página " + doc.ExternalID + ": " + rq.Error()
		ir.pages++
		return r.s.St.LinkInterest(docID, ir.in.ID)
	case err != nil:
		return err
	}
	if ir.in.Kind == "pagina" {
		// A página do item existe: a busca é que não a trouxe.
		ir.pages++
		return r.s.St.LinkInterest(docID, ir.in.ID)
	}
	r.drop = append(r.drop, docID)
	return nil
}

// call faz o pedido, esperando os 429 curtos (até MaxRetryWait, no máximo
// maxRateTries vezes seguidas). Um 429 sem Retry-After espera BackoffMin.
func (r *sweepRun) call(fn func() error) error {
	for tries := 1; ; tries++ {
		err := fn()
		if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		var rl RateLimitError
		if !errors.As(err, &rl) {
			return err
		}
		wait := rl.After
		if wait <= 0 {
			wait = BackoffMin
		}
		if wait > MaxRetryWait {
			return rateWait{wait}
		}
		if tries >= maxRateTries {
			return rateWait{MaxRetryWait}
		}
		r.s.logf("conhecimento: o Confluence pediu para esperar %s", wait)
		if err := r.s.sleep(r.ctx, wait); err != nil {
			return err
		}
	}
}

// clean tira o token (e o Basic dele) de um texto que vai para o banco ou o
// log. Os erros do cliente já não levam nada disso; aqui é a segunda trava.
func (r *sweepRun) clean(s string) string {
	if r.creds.Token == "" || s == "" {
		return s
	}
	basic := base64.StdEncoding.EncodeToString([]byte(r.creds.Email + ":" + r.creds.Token))
	return strings.NewReplacer(basic, "***", r.creds.Token, "***").Replace(s)
}

// finish fecha a varredura: estado e erro pela causa, as saídas confirmadas,
// as páginas sem item, a limpeza dos 30 dias, a linha, o tópico knowledge, a conexão e a agenda.
func (s *Sweeper) finish(r *sweepRun, err error) {
	sw := r.sw
	var nc noCreds
	var rw rateWait
	var retryIn *time.Duration
	conn := ""
	switch {
	case err == nil:
		sw.Status, conn = sweepOK, connOK
	case r.ctx.Err() != nil:
		sw.Status, sw.Error = sweepError, stoppedMessage
		if why := s.haltReason(); why != "" {
			sw.Error = why
		}
	case errors.As(err, &nc):
		sw.Status, sw.Error, conn = sweepNoCreds, nc.Error(), connNoCreds
	case errors.Is(err, errReadCap):
		sw.Status, conn = sweepPartial, connOK
		if r.progressed() {
			d := time.Duration(0)
			retryIn = &d
			sw.Error = fmt.Sprintf("passou de %d leituras; o resto vem na próxima", MaxReadsPerSweep)
		} else {
			sw.Error = fmt.Sprintf("passou de %d leituras sem nenhuma mudança; o resto vem no horário de sempre", MaxReadsPerSweep)
		}
	case errors.As(err, &rw):
		sw.Status, sw.Error, conn, retryIn = sweepPartial, rw.Error(), connOK, &rw.after
	case errors.Is(err, ErrAuth):
		sw.Status, sw.Error, conn = sweepError, ErrAuth.Error(), connRefused
	case errors.Is(err, ErrTransient):
		sw.Status, sw.Error, conn = sweepOffline, err.Error(), connOffline
	case baseChanged(err):
		// Um item ou a página saiu enquanto a varredura gravava: os itens que
		// faltaram são conferidos na próxima, que vem na hora.
		sw.Status, sw.Error = sweepPartial, msgBaseChanged
		d := time.Duration(0)
		retryIn = &d
	default:
		sw.Status, sw.Error = sweepError, err.Error()
	}
	sw.Error = r.clean(sw.Error)

	now := s.now()
	if len(r.drop) > 0 {
		n, derr := s.St.DropUncovered(r.drop)
		if derr != nil {
			s.logf("conhecimento: tirando as páginas fora da base: %v", derr)
		}
		sw.Removed += n
	}
	// Rede de segurança: página da base ou de link que ficou sem item nenhum
	// (o item ou o projeto saiu por outro caminho) sai da curadoria.
	if n, oerr := s.St.DropOrphans(); oerr != nil {
		s.logf("conhecimento: tirando as páginas sem item: %v", oerr)
	} else {
		sw.Removed += n
	}
	if n, perr := s.St.PurgeKnowledge(now); perr != nil {
		s.logf("conhecimento: limpeza dos 30 dias: %v", perr)
	} else {
		sw.Removed += n
	}
	sw.FinishedAt = &now
	s.store(sw, now)
	if conn != "" && !s.connAfter(sw, conn, r.creds, now) && sw.Scope == "" {
		// O login mudou no meio: a conferência foi com o velho, e o pedido de
		// tudo do login novo foi dado como coberto por esta. Confere de novo.
		d := time.Duration(0)
		retryIn = &d
	}
	s.reschedule(sw, retryIn, now)
	s.publish()
	msg := fmt.Sprintf("conhecimento: varredura %d (%s): %s; conferidas %d, lidas %d, novas %d, atualizadas %d, para revisar %d, saíram %d",
		sw.ID, scopeName(sw.Scope), sw.Status, sw.Checked, sw.Fetched, sw.Added, sw.Updated, sw.ToReview, sw.Removed)
	if sw.Error != "" {
		msg += "; " + sw.Error
	}
	s.logf("%s", msg)
}

// store grava o fim da varredura, com uma segunda tentativa. Se as duas
// falharem, fecha a linha com erro numa chamada à parte, para ela nunca
// ficar rodando (o que travaria as próximas).
func (s *Sweeper) store(sw *domain.KnowledgeSweep, now time.Time) {
	err := s.St.FinishSweep(*sw, now)
	if err == nil {
		return
	}
	s.logf("conhecimento: gravando a varredura %d: %v; tentando de novo", sw.ID, err)
	if err = s.St.FinishSweep(*sw, now); err == nil {
		return
	}
	s.logf("conhecimento: gravando a varredura %d: %v; fechando como erro", sw.ID, err)
	if err := s.St.FailRunningSweeps(now); err != nil {
		s.logf("conhecimento: fechando a varredura %d: %v", sw.ID, err)
	}
	sw.Status = sweepError
}

func scopeName(scope string) string {
	if scope == "" {
		return "tudo"
	}
	return "item " + scope
}

// msgBaseChanged é o erro da varredura que achou a base mudada no meio (item
// tirado, curadoria apagada): nunca o texto cru do SQLite.
const msgBaseChanged = "a base mudou durante a atualização"

// baseChanged diz se o erro é da base que mudou no meio da varredura: o item
// ou o documento sumiu (ErrNotFound) ou a ligação apontou para o que já não
// existe (FOREIGN KEY).
func baseChanged(err error) bool {
	return errors.Is(err, store.ErrNotFound) || strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

// connAfter grava o estado da conexão do fim da varredura, se a credencial
// dela ainda é a do arquivo, e diz se gravou.
func (s *Sweeper) connAfter(sw *domain.KnowledgeSweep, state string, cr Creds, now time.Time) bool {
	write := func() { s.setConn(state, cr, now) }
	if s.IfCurrent == nil {
		write()
		return true
	}
	if !s.IfCurrent(cr, write) {
		s.logf("conhecimento: o login mudou durante a varredura %d; a conexão fica como o login novo deixou", sw.ID)
		return false
	}
	return true
}

// setConn grava o estado da conexão quando ele muda (writeConn).
func (s *Sweeper) setConn(state string, cr Creds, now time.Time) {
	writeConn(s.St, s.logf, state, cr, now)
}

// writeConn grava o estado da conexão quando ele muda; Since é desde quando o
// estado vale, e fica o mesmo enquanto ele se repete. É da varredura e da ida
// à fonte de uma pergunta (o token recusado), sempre por dentro do IfCurrent
// quando há um.
func writeConn(st Store, logf func(string, ...any), state string, cr Creds, now time.Time) {
	cur, err := st.GetKnowledgeConnection()
	if err != nil {
		logf("conhecimento: lendo a conexão: %v", err)
		return
	}
	next := domain.KnowledgeConnection{Site: cr.Site, Account: cr.AccountName, State: state, Since: cur.Since}
	if cur.State != state || cur.Since == nil {
		next.Since = &now
	}
	if next.Site == cur.Site && next.Account == cur.Account && next.State == cur.State && next.Since == cur.Since {
		return
	}
	if err := st.PutKnowledgeConnection(next); err != nil {
		logf("conhecimento: gravando a conexão: %v", err)
	}
}
