package store

import (
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/prompts"
)

// verifiedWhere é a regra Verificado sobre o bloco b e o documento d. É o
// único lugar da regra: toda consulta que serve a agentes passa por ela.
// Itens marcados como 'human' (Só humano) nunca entram.
const verifiedWhere = "d.status = 'verificado' AND b.archived = 0 AND d.agent_visibility <> 'human'"

// reviewWhere são os blocos Para revisar que a pergunta da web aceita quando
// não pede só Verificados (inclusive os da busca, que contam como globais).
const reviewWhere = "d.status = 'para_revisar' AND b.archived = 0 AND d.agent_visibility <> 'human'"

// Números da busca quando a consulta não diz: 20 blocos, até 5 por página.
const (
	searchLimit  = 20
	searchPerDoc = 5
)

// idBatch é o tamanho dos lotes de ids num IN (...), abaixo do limite de
// variáveis do SQLite.
const idBatch = 500

// BlockRule é a regra de documento de quem lê blocos para um agente: a
// Verificado (mais os Para revisar não arquivados com IncludeReview) e o
// escopo. AllScopes só é usado pela web sem filtro de projeto; a sessão e a
// pergunta com projeto passam ProjectIDs de KnowledgeScope, e sem projeto
// nil, que vale só os globais.
type BlockRule struct {
	AllScopes     bool
	ProjectIDs    []int64
	IncludeReview bool
}

// cond é a condição da regra sobre o bloco b e o documento d, com os
// argumentos dela.
func (r BlockRule) cond() (string, []any) {
	rule := "(" + verifiedWhere + ")"
	if r.IncludeReview {
		rule = "((" + verifiedWhere + ") OR (" + reviewWhere + "))"
	}
	if r.AllScopes {
		return rule, nil
	}
	scope, args := docScopeCond(r.ProjectIDs)
	return rule + " AND " + scope, args
}

// KnowledgeQuery é uma busca nos blocos. FTS é a consulta já montada por
// blocks.FTSQuery ("" dá lista vazia). AllScopes, ProjectIDs e IncludeReview
// são os da BlockRule. Limit e PerDoc ≤ 0 valem 20 e 5.
type KnowledgeQuery struct {
	FTS           string
	AllScopes     bool
	ProjectIDs    []int64
	DocKinds      []string
	DocIDs        []int64
	IncludeReview bool
	Limit, PerDoc int
}

func (q KnowledgeQuery) extraCond() (string, []any) {
	var conds []string
	var args []any
	if len(q.DocKinds) > 0 {
		ph := make([]string, len(q.DocKinds))
		for i, k := range q.DocKinds {
			ph[i] = "?"
			args = append(args, k)
		}
		conds = append(conds, "d.doc_kind IN ("+strings.Join(ph, ",")+")")
	}
	if len(q.DocIDs) > 0 {
		ph := make([]string, len(q.DocIDs))
		for i, id := range q.DocIDs {
			ph[i] = "?"
			args = append(args, id)
		}
		conds = append(conds, "d.id IN ("+strings.Join(ph, ",")+")")
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " AND " + strings.Join(conds, " AND "), args
}

// Rule é a regra de documento da busca, a mesma que os vizinhos dos blocos
// achados devem seguir (NeighborBlocks).
func (q KnowledgeQuery) Rule() BlockRule {
	return BlockRule{AllScopes: q.AllScopes, ProjectIDs: q.ProjectIDs, IncludeReview: q.IncludeReview}
}

const kBlockFrom = ` FROM knowledge_blocks b JOIN knowledge_documents d ON d.id = b.document_id`

// SearchKnowledge busca os blocos pela consulta FTS5, do mais relevante ao
// menos (bm25 com peso 3 no título, 2 na seção e 1 no texto), com no máximo
// PerDoc blocos por página e Limit no total. O corte por página é feito no
// SQL, antes do Limit: assim uma página cujo título casa (o título está na
// linha do FTS de todo bloco dela) não toma o lugar das outras. O resultado
// nunca é nil.
func (s *Store) SearchKnowledge(q KnowledgeQuery) ([]domain.KnowledgeBlock, error) {
	out := []domain.KnowledgeBlock{}
	if q.FTS == "" {
		return out, nil // MATCH '' é erro de sintaxe no FTS5: nenhuma palavra, nenhum bloco
	}
	limit, perDoc := q.Limit, q.PerDoc
	if limit <= 0 {
		limit = searchLimit
	}
	if perDoc <= 0 {
		perDoc = searchPerDoc
	}
	rule, ruleArgs := q.Rule().cond()
	extra, extraArgs := q.extraCond()
	args := append([]any{q.FTS}, ruleArgs...)
	args = append(args, extraArgs...)
	args = append(args, perDoc, limit)
	rows, err := s.DB.Query(`WITH hits AS (
			SELECT b.id AS id, b.document_id AS document_id, bm25(knowledge_fts, 3.0, 2.0, 1.0) AS rank
			FROM knowledge_fts
			JOIN knowledge_blocks b ON b.id = knowledge_fts.rowid
			JOIN knowledge_documents d ON d.id = b.document_id
			WHERE knowledge_fts MATCH ? AND `+rule+extra+`
		), ranked AS (
			SELECT id, rank, ROW_NUMBER() OVER (PARTITION BY document_id ORDER BY rank, id) AS rn FROM hits
		)
		SELECT `+kBlockCols+` FROM ranked r
		JOIN knowledge_blocks b ON b.id = r.id
		JOIN knowledge_documents d ON d.id = b.document_id
		WHERE r.rn <= ?
		ORDER BY r.rank, b.id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		b, err := scanKBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RecentVerifiedBlocks devolve blocos recentes respeitando a mesma BlockRule
// (nunca 'human') e filtros opcionais de doc_kind/doc_id. Usado como fallback
// contextual quando uma pergunta ampla em Conversar não traz termos exatos no FTS.
func (s *Store) RecentVerifiedBlocks(q KnowledgeQuery) ([]domain.KnowledgeBlock, error) {
	out := []domain.KnowledgeBlock{}
	limit, perDoc := q.Limit, q.PerDoc
	if limit <= 0 {
		limit = 8
	}
	if perDoc <= 0 {
		perDoc = 2
	}
	rule, ruleArgs := q.Rule().cond()
	extra, extraArgs := q.extraCond()
	args := append([]any{}, ruleArgs...)
	args = append(args, extraArgs...)
	args = append(args, perDoc, limit)
	rows, err := s.DB.Query(`WITH ranked AS (
			SELECT b.id AS id, d.updated_at AS doc_updated,
			       ROW_NUMBER() OVER (PARTITION BY b.document_id ORDER BY b.ordinal, b.id) AS rn
			FROM knowledge_blocks b
			JOIN knowledge_documents d ON d.id = b.document_id
			WHERE `+rule+extra+`
		)
		SELECT `+kBlockCols+` FROM ranked r
		JOIN knowledge_blocks b ON b.id = r.id
		JOIN knowledge_documents d ON d.id = b.document_id
		WHERE r.rn <= ?
		ORDER BY r.doc_updated DESC, b.id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		b, err := scanKBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// readBlocks lê os blocos dos ids (em lotes) que passam por where, com os
// argumentos extra depois dos ids, e chama each para cada um.
func (s *Store) readBlocks(ids []int64, where string, extra []any, each func(domain.KnowledgeBlock)) error {
	for start := 0; start < len(ids); start += idBatch {
		chunk := ids[start:min(start+idBatch, len(ids))]
		args := make([]any, 0, len(chunk)+len(extra))
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, extra...)
		q := `SELECT ` + kBlockCols + kBlockFrom + ` WHERE b.id IN (` + placeholders(len(chunk)) + `)`
		if where != "" {
			q += ` AND ` + where
		}
		rows, err := s.DB.Query(q, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			b, err := scanKBlock(rows)
			if err != nil {
				rows.Close()
				return err
			}
			each(b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) verifiedBlocks(ids []int64, where string, extra []any) (map[int64]domain.KnowledgeBlock, error) {
	out := map[int64]domain.KnowledgeBlock{}
	err := s.readBlocks(ids, where, extra, func(b domain.KnowledgeBlock) { out[b.ID] = b })
	return out, err
}

// VerifiedBlocks devolve, dos ids, só os blocos que passam pela regra
// Verificado. Não olha o escopo: é para o render e os prompts, em que o
// usuário escolheu o id. Na sessão de agente, use VerifiedBlocksInScope.
func (s *Store) VerifiedBlocks(ids []int64) (map[int64]domain.KnowledgeBlock, error) {
	return s.verifiedBlocks(ids, verifiedWhere, nil)
}

// VerifiedBlocksInScope é o VerifiedBlocks da sessão de agente, em que quem
// escolhe o id é o agente: só entram os blocos cujo documento está no escopo
// (os globais mais os dos projectIDs de KnowledgeScope; nil = só os globais).
func (s *Store) VerifiedBlocksInScope(ids []int64, projectIDs []int64) (map[int64]domain.KnowledgeBlock, error) {
	cond, args := BlockRule{ProjectIDs: projectIDs}.cond()
	return s.verifiedBlocks(ids, cond, args)
}

// BlocksByID lê os blocos dos ids na ordem pedida (os inexistentes ficam de
// fora), sem a regra Verificado: entram os Para revisar, os arquivados e os
// de página sumida. É só para a web (a pergunta com as citações) e nunca deve
// alimentar um agente. O resultado nunca é nil.
func (s *Store) BlocksByID(ids []int64) ([]domain.KnowledgeBlock, error) {
	found := map[int64]domain.KnowledgeBlock{}
	if err := s.readBlocks(ids, "", nil, func(b domain.KnowledgeBlock) { found[b.ID] = b }); err != nil {
		return nil, err
	}
	out := []domain.KnowledgeBlock{}
	for _, id := range ids {
		if b, ok := found[id]; ok {
			out = append(out, b)
			delete(found, id) // um id repetido sai uma vez só
		}
	}
	return out, nil
}

// Estados de um bloco citado num prompt (BlockStates).
const (
	BlockVerificado   = "verificado"
	BlockRevisao      = "revisao"      // a página está para revisar
	BlockIndisponivel = "indisponivel" // arquivado, sumido, recusado ou inexistente
)

// BlockStates diz o estado de cada id pedido: verificado, revisao ou
// indisponivel. Todo id pedido tem um valor. Sem escopo (a web).
func (s *Store) BlockStates(ids []int64) (map[int64]string, error) {
	return s.blockStates(ids, BlockRule{AllScopes: true})
}

// blockStates é o BlockStates no escopo da regra (AllScopes, ProjectIDs; o
// IncludeReview não conta): um bloco de página fora do escopo é
// indisponivel, sem dizer se está em revisão.
func (s *Store) blockStates(ids []int64, rule BlockRule) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = BlockIndisponivel
	}
	scope, scopeArgs := "", []any(nil)
	if !rule.AllScopes {
		cond, args := docScopeCond(rule.ProjectIDs)
		scope, scopeArgs = " AND "+cond, args
	}
	for start := 0; start < len(ids); start += idBatch {
		chunk := ids[start:min(start+idBatch, len(ids))]
		args := []any{BlockVerificado, BlockRevisao, BlockIndisponivel}
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, scopeArgs...)
		rows, err := s.DB.Query(`SELECT b.id, CASE WHEN `+verifiedWhere+` THEN ? WHEN `+reviewWhere+` THEN ? ELSE ? END`+
			kBlockFrom+` WHERE b.id IN (`+placeholders(len(chunk))+`)`+scope, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var st string
			if err := rows.Scan(&id, &st); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = st
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CardBlockRule é o escopo dos {{bloco.N}} de um texto que vai a um agente
// pelo card do projeto projectID: os globais mais o projeto e a raiz da
// família (KnowledgeScope). projectID 0 (sem projeto) vale só os globais.
func (s *Store) CardBlockRule(projectID int64) (BlockRule, error) {
	var pid *int64
	if projectID != 0 {
		pid = &projectID
	}
	ids, err := s.KnowledgeScope(pid)
	return BlockRule{ProjectIDs: ids}, err
}

// BlockVars resolve as referências {{bloco.N}} do corpo de um prompt (o
// render da API e o handoff do agentcore passam por aqui): o bloco
// Verificado vira a linha que o agente lê, com o texto atual; o da página Para
// revisar, "(bloco N fora: em revisão no Second Brain)"; o arquivado, o de
// página sumida ou recusada e o inexistente, "(bloco N não está disponível)".
// As chaves são as de prompts.BlockNames. rule dá o escopo (AllScopes e
// ProjectIDs; o IncludeReview não conta): o texto que vai a um agente pelo
// card (handoff, Continuar, render com card) usa KnowledgeScope do projeto
// do card, e um bloco fora dele é "não está disponível", como um
// inexistente; só a prévia do usuário sem card usa AllScopes. Sem
// referência, não consulta o banco.
func (s *Store) BlockVars(body string, rule BlockRule) (prompts.Vars, error) {
	names := prompts.BlockNames(body)
	out := make(prompts.Vars, len(names))
	if len(names) == 0 {
		return out, nil
	}
	ids := prompts.BlockRefs(body)
	rule.IncludeReview = false
	states, err := s.blockStates(ids, rule)
	if err != nil {
		return nil, err
	}
	cond, args := rule.cond()
	verified, err := s.verifiedBlocks(ids, cond, args)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		n := strings.TrimPrefix(name, "bloco.")
		out[name] = "(bloco " + n + " não está disponível)"
		id, err := strconv.ParseInt(n, 10, 64)
		if err != nil {
			continue // não cabe em int64: nenhum bloco tem esse id
		}
		// Entre as duas leituras o bloco pode ter saído da regra: só vira
		// linha o que a leitura dos Verificados devolveu.
		if b, ok := verified[id]; ok {
			out[name] = blocks.Line(CiteOf(b))
		} else if states[id] == BlockRevisao {
			out[name] = "(bloco " + n + " fora: em revisão no Second Brain)"
		}
	}
	return out, nil
}

// scanPlus lê colunas a mais depois das de kBlockCols.
type scanPlus struct {
	sc    interface{ Scan(...any) error }
	extra []any
}

func (p scanPlus) Scan(dest ...any) error { return p.sc.Scan(append(dest, p.extra...)...) }

// NeighborBlocks devolve os vizinhos de cima e de baixo do bloco: mesmo
// documento, mesma seção, ordinal exatamente ±1 e não arquivado (um vizinho
// arquivado fica nil, sem pular para o seguinte). O documento passa pela
// mesma regra da busca que achou o bloco (KnowledgeQuery.Rule): se a página
// já não passa (sumiu entre a busca e esta leitura, ou está fora do escopo),
// não há vizinhos. Um bloco inexistente dá nil, nil.
func (s *Store) NeighborBlocks(id int64, rule BlockRule) (prev, next *domain.KnowledgeBlock, err error) {
	cond, args := rule.cond()
	rows, err := s.DB.Query(`SELECT `+kBlockCols+`, b.ordinal < c.ordinal`+kBlockFrom+`
		JOIN knowledge_blocks c ON c.document_id = b.document_id AND c.section_n = b.section_n
		WHERE c.id = ? AND b.ordinal IN (c.ordinal - 1, c.ordinal + 1) AND `+cond, append([]any{id}, args...)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var above bool
		b, err := scanKBlock(scanPlus{rows, []any{&above}})
		if err != nil {
			return nil, nil, err
		}
		if above {
			prev = &b
		} else {
			next = &b
		}
	}
	return prev, next, rows.Err()
}

// DocumentVerifiedBlocks devolve os blocos Verificados da página do bloco, em
// ordem, para o "nobre blocos --pagina" da sessão de agente. A página precisa
// estar no escopo (os globais mais os projectIDs de KnowledgeScope; nil = só
// os globais). Sem a página, ou com ela fora da regra ou do escopo, a lista
// vem vazia (nunca nil).
func (s *Store) DocumentVerifiedBlocks(blockID int64, projectIDs []int64) ([]domain.KnowledgeBlock, error) {
	cond, args := BlockRule{ProjectIDs: projectIDs}.cond()
	rows, err := s.DB.Query(`SELECT `+kBlockCols+kBlockFrom+`
		WHERE b.document_id = (SELECT document_id FROM knowledge_blocks WHERE id = ?) AND `+cond+`
		ORDER BY b.section_n, b.ordinal`, append([]any{blockID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeBlock{}
	for rows.Next() {
		b, err := scanKBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// KnowledgeSummary conta as páginas Verificadas no escopo (os globais mais os
// projectIDs; nil = só os globais) e devolve as chaves de espaço delas em
// ordem alfabética. Uma página conta quando tem algum bloco que passa pela
// regra Verificado. A lista nunca é nil.
func (s *Store) KnowledgeSummary(projectIDs []int64) (pages int, spaces []string, err error) {
	cond, args := docScopeCond(projectIDs)
	rows, err := s.DB.Query(`SELECT d.space_key, count(*) FROM knowledge_documents d
		WHERE EXISTS (SELECT 1 FROM knowledge_blocks b WHERE b.document_id = d.id AND `+verifiedWhere+`) AND `+cond+`
		GROUP BY d.space_key ORDER BY d.space_key`, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	spaces = []string{}
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return 0, nil, err
		}
		pages += n
		if key != "" {
			spaces = append(spaces, key)
		}
	}
	return pages, spaces, rows.Err()
}

// CiteOf monta a citação que a linha do bloco mostra ao agente. Fica no
// store, e não como método do domain.KnowledgeBlock, porque o domain não
// importa nada do projeto.
func CiteOf(b domain.KnowledgeBlock) blocks.Cite {
	return blocks.Cite{
		Text: b.Text, DocTitle: b.DocTitle, SectionPath: b.SectionPath, URL: b.URL,
		Anchor: b.SectionAnchor, Version: b.Version,
	}
}
