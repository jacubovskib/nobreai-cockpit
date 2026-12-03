package knowledge

import (
	"context"
	"errors"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/memory"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// A ida à fonte da pergunta: quando a curadoria tem pouco (ou o usuário
// pede), o Asker busca as palavras da pergunta no Confluence, aplica até 5
// páginas que a curadoria ainda não tem e refaz a busca local antes de
// chamar o agente.

// wantSource diz se a pergunta vai à fonte: nunca com OnlyVerified nem sem
// login (Source dá erro); com ForceSource, sempre que o token não está
// recusado; sozinha, com knowledge_go_to_source, a conexão ok e menos de 3
// blocos na busca local.
func (a *Asker) wantSource(job askJob) bool {
	if job.onlyVerified || a.Source == nil || (!job.forceSource && (!job.goToSource || len(job.hits) >= sourceMinHits)) {
		return false
	}
	if !memory.Significant(job.question) {
		// Só símbolos ou só palavras vazias ("de a o"): não há o que buscar
		// no site inteiro.
		return false
	}
	c, err := a.St.GetKnowledgeConnection()
	if err != nil {
		a.logf("conhecimento: lendo a conexão: %v", err)
		return false
	}
	if c.State == connRefused || (!job.forceSource && c.State != connOK) {
		return false
	}
	if _, _, err := a.Source(); err != nil {
		return false
	}
	return true
}

// goToSource é a ida à fonte: marca a pergunta (went_to_source), lê no
// Confluence até 5 páginas que a curadoria ainda não tem (readSource) e
// refaz a busca local em job.hits. Qualquer falha deixa a pergunta seguir só
// com a curadoria; refused diz que o Confluence recusou o token, e aí a
// conexão fica token_recusado (se a credencial ainda é a do arquivo).
func (a *Asker) goToSource(ctx context.Context, ask *domain.KnowledgeAsk, job *askJob) (refused bool) {
	// A ida à fonte fica presa aos Halts do começo da pergunta: um logout ou
	// um Apagar a curadoria desde então cancela a leitura em curso e impede as
	// seguintes.
	a.mu.Lock()
	guard := sourceGuard{a: a, halts: job.halts}
	srcCtx, cancel := context.WithCancel(ctx)
	a.srcCancel = cancel
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.srcCancel = nil
		a.mu.Unlock()
		cancel()
	}()
	if !guard.live() {
		a.logf("conhecimento: pergunta %d: %s; a resposta usa só a curadoria", ask.ID, errSourceHalted)
		return false
	}
	src, cr, err := a.Source()
	if err != nil {
		a.logf("conhecimento: pergunta %d, ida à fonte: %s", ask.ID, a.clean(err.Error()))
		return false
	}
	if err := a.St.SetAskSource(ask.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		a.logf("conhecimento: marcando a ida à fonte da pergunta %d: %v", ask.ID, err)
	}
	ask.WentToSource = true
	a.publish() // a página troca para "Buscando no Confluence…"
	applied, err := a.readSource(srcCtx, guard, ask.ID, src, cr, job.question)
	if applied > 0 {
		a.publish() // a curadoria mudou
	}
	if ctx.Err() != nil {
		return false // answer fecha pela causa
	}
	switch {
	case !guard.live():
		a.logf("conhecimento: pergunta %d: %s; a resposta usa só a curadoria", ask.ID, errSourceHalted)
	case errors.Is(err, ErrAuth):
		refused = true
		a.refuseConn(cr)
		a.logf("conhecimento: pergunta %d: o Confluence recusou o token na ida à fonte; a resposta usa só a curadoria", ask.ID)
	case err != nil:
		a.logf("conhecimento: pergunta %d, ida à fonte: %s", ask.ID, scrubText(err.Error(), cr))
	}
	hits, err := a.St.SearchKnowledge(job.query)
	if err != nil {
		a.logf("conhecimento: pergunta %d, busca depois da ida à fonte: %v", ask.ID, err)
		return refused
	}
	job.hits = hits
	return refused
}

// readSource busca as palavras da pergunta no site inteiro (TextCQL), escolhe
// até 5 páginas que a curadoria ainda não tem, primeiro as cobertas por um
// item ativo da base, e as aplica. Devolve quantas aplicou. Página que não
// abre ou não se lê fica de fora; o token recusado, a falta de rede e o
// pedido de espera encerram a leitura (o erro volta).
func (a *Asker) readSource(ctx context.Context, guard sourceGuard, askID int64, src Source, cr Creds, question string) (applied int, err error) {
	cql := TextCQL(blocks.Terms(question))
	if cql == "" {
		return 0, nil
	}
	if !guard.live() {
		return 0, errSourceHalted
	}
	res, err := src.Search(ctx, cql, "")
	if err != nil {
		return 0, err
	}
	var sourceID int64
	if err := guard.write(func() (err error) {
		sourceID, err = a.St.EnsureKnowledgeSource(cr.Site, a.now())
		return err
	}); err != nil {
		return 0, err
	}
	interests, err := a.St.ListInterests()
	if err != nil {
		return 0, err
	}
	ids := make([]string, len(res.Results))
	for i, ref := range res.Results {
		ids[i] = ref.ID
	}
	known, err := a.St.DocStates(sourceID, ids)
	if err != nil {
		return 0, err
	}
	var covered, other []PageRef
	seen := map[string]bool{}
	for _, ref := range res.Results {
		if _, ok := known[ref.ID]; ok || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if ins, _ := coveredBy(interests, sourceID, ref.ID, ref.SpaceKey); len(ins) > 0 {
			covered = append(covered, ref)
		} else {
			other = append(other, ref)
		}
	}
	picks := append(covered, other...)
	if len(picks) > sourceMaxPages {
		picks = picks[:sourceMaxPages]
	}
	for _, ref := range picks {
		if !guard.live() {
			return applied, errSourceHalted
		}
		p, err := src.Page(ctx, ref.ID)
		var gone GoneError
		var rq RequestError
		var rl RateLimitError
		switch {
		case ctx.Err() != nil:
			return applied, ctx.Err()
		case errors.Is(err, ErrAuth), errors.Is(err, ErrTransient), errors.As(err, &rl):
			return applied, err
		case errors.As(err, &gone), errors.As(err, &rq):
			a.logf("conhecimento: pergunta %d, página %s: %s", askID, ref.ID, scrubText(err.Error(), cr))
			continue
		case err != nil:
			return applied, err
		}
		bs, truncated, err := blocks.Split(p.Body)
		if err != nil {
			a.logf("conhecimento: pergunta %d, página %s: o conteúdo veio num formato que o Cockpit não lê", askID, ref.ID)
			continue
		}
		space := p.SpaceKey
		if space == "" {
			space = ref.SpaceKey
		}
		ins, origin := coveredBy(interests, sourceID, ref.ID, space)
		err = guard.write(func() error {
			_, _, err := a.St.ApplyPage(store.PageInput{
				SourceID: sourceID, ExternalID: ref.ID, Title: p.Title, SpaceKey: space, URL: p.URL,
				Version: p.Version, ModifiedAt: p.ModifiedAt, Blocks: bs, Truncated: truncated,
				InterestIDs: ins, Origin: origin,
			}, a.now())
			return err
		})
		if errors.Is(err, errSourceHalted) {
			return applied, err
		}
		if err != nil {
			a.logf("conhecimento: pergunta %d, gravando a página %s: %v", askID, ref.ID, err)
			continue
		}
		applied++
	}
	return applied, nil
}

// coveredBy são os itens ativos da fonte que cobrem a página sem precisar
// do Confluence (R16): o espaco da mesma chave ou a pagina do mesmo id. A
// origem é link se algum deles é um link colado, base se há algum, e busca
// sem nenhum. Página de arvore ou label entra como busca, e a varredura
// seguinte a promove.
func coveredBy(interests []domain.KnowledgeInterest, sourceID int64, pageID, spaceKey string) (ids []int64, origin string) {
	origin = "busca"
	for _, in := range interests {
		if in.SourceID != sourceID || in.Status != "ativo" {
			continue
		}
		if (in.Kind == "espaco" && spaceKey != "" && in.Value == spaceKey) || (in.Kind == "pagina" && in.Value == pageID) {
			ids = append(ids, in.ID)
			if in.Origin == "link" {
				origin = "link"
			} else if origin == "busca" {
				origin = "base"
			}
		}
	}
	return ids, origin
}

// refuseConn grava token_recusado na conexão, só se cr ainda é o login do
// arquivo: um login feito durante a pergunta vale mais.
func (a *Asker) refuseConn(cr Creds) {
	write := func() { writeConn(a.St, a.logf, connRefused, cr, a.now()) }
	if a.IfCurrent == nil {
		write()
		return
	}
	if !a.IfCurrent(cr, write) {
		a.logf("conhecimento: o login mudou durante a pergunta; a conexão fica como o login novo deixou")
	}
}
