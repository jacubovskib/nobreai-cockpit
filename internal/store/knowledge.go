package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

// ErrKnowledge é a base dos erros de validação da curadoria (400 na API).
var ErrKnowledge = errors.New("curadoria")

// ErrInterestExists é o item repetido na base (409 na API).
var ErrInterestExists = errors.New("isso já está na base")

// ErrDocChanged: a página mudou de versão desde que o usuário a abriu (409 na
// API); a ação não foi aplicada.
var ErrDocChanged = errors.New("a página mudou desde que você a abriu; abra de novo antes de decidir")

func knowledgeErr(msg string) error { return fmt.Errorf("%w: %s", ErrKnowledge, msg) }

// knowledgeKeepDays é quanto uma página sumida, ou achada fora da base sem
// resposta, fica na curadoria.
const knowledgeKeepDays = 30

// --- Fonte -------------------------------------------------------------------

// EnsureKnowledgeSource devolve o id da fonte do site (forma normalizada
// https://host), criando-a se não existe.
func (s *Store) EnsureKnowledgeSource(site string, now time.Time) (int64, error) {
	if strings.TrimSpace(site) == "" {
		return 0, knowledgeErr("site vazio")
	}
	if _, err := s.DB.Exec(`INSERT INTO knowledge_sources(kind, site, created_at) VALUES ('confluence', ?, ?)
		ON CONFLICT(kind, site) DO NOTHING`, site, fmtTime(now)); err != nil {
		return 0, err
	}
	var id int64
	err := s.DB.QueryRow(`SELECT id FROM knowledge_sources WHERE kind = 'confluence' AND site = ?`, site).Scan(&id)
	return id, err
}

// KnowledgeSource devolve a fonte do Confluence. Havendo mais de uma (login em
// outro site), vale a mais nova.
func (s *Store) KnowledgeSource() (id int64, site string, ok bool, err error) {
	err = s.DB.QueryRow(`SELECT id, site FROM knowledge_sources WHERE kind = 'confluence' ORDER BY id DESC LIMIT 1`).Scan(&id, &site)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return id, site, err == nil, err
}

// --- Itens da base -------------------------------------------------------------

const interestCols = `id, source_id, project_id, kind, value, space_key, origin, status, title, reason,
	page_count, over_limit, last_full_at, last_error, created_at`

func scanInterest(sc interface{ Scan(...any) error }) (domain.KnowledgeInterest, error) {
	var in domain.KnowledgeInterest
	var lastFull sql.NullString
	var created string
	if err := sc.Scan(&in.ID, &in.SourceID, &in.ProjectID, &in.Kind, &in.Value, &in.SpaceKey, &in.Origin, &in.Status,
		&in.Title, &in.Reason, &in.PageCount, &in.OverLimit, &lastFull, &in.LastError, &created); err != nil {
		return in, err
	}
	var err error
	if in.LastFullAt, err = parseNullTime(lastFull); err != nil {
		return in, err
	}
	in.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return in, err
}

func getInterestTx(q querier, id int64) (domain.KnowledgeInterest, error) {
	in, err := scanInterest(q.QueryRow(`SELECT `+interestCols+` FROM knowledge_interests WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return in, ErrNotFound
	}
	return in, err
}

// findInterestTx acha o item igual (mesma chave do índice único), ou 0.
func findInterestTx(q querier, in domain.KnowledgeInterest) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT id FROM knowledge_interests WHERE source_id = ? AND kind = ? AND value = ? AND space_key = ?
		AND IFNULL(project_id, 0) = IFNULL(?, 0)`, in.SourceID, in.Kind, in.Value, in.SpaceKey, in.ProjectID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// cleanInterest limpa os textos, põe os padrões (origem base, estado ativo) e
// valida tipo, origem e estado.
func cleanInterest(in domain.KnowledgeInterest) (domain.KnowledgeInterest, error) {
	in.Value = strings.TrimSpace(in.Value)
	in.SpaceKey = strings.TrimSpace(in.SpaceKey)
	in.Title = strings.TrimSpace(in.Title)
	if in.Origin == "" {
		in.Origin = "base"
	}
	if in.Status == "" {
		in.Status = "ativo"
	}
	switch in.Kind {
	case "espaco", "arvore", "label", "pagina":
	default:
		return in, knowledgeErr("tipo de item desconhecido")
	}
	switch in.Origin {
	case "base", "link", "sugestao":
	default:
		return in, knowledgeErr("origem de item desconhecida")
	}
	switch in.Status {
	case "ativo", "sugerido", "recusado":
	default:
		return in, knowledgeErr("estado de item desconhecido")
	}
	if in.Value == "" {
		return in, knowledgeErr("o item precisa de um valor")
	}
	return in, nil
}

func insertInterestTx(q querier, in domain.KnowledgeInterest, now time.Time) (int64, error) {
	res, err := q.Exec(`INSERT INTO knowledge_interests(source_id, project_id, kind, value, space_key, origin, status, title, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.SourceID, in.ProjectID, in.Kind, in.Value, in.SpaceKey, in.Origin, in.Status, in.Title, in.Reason, fmtTime(now))
	if err != nil {
		return 0, fmt.Errorf("criar item da base: %w", err)
	}
	return res.LastInsertId()
}

// AddInterest grava um item da base. Origem vazia vira base e estado vazio
// vira ativo. Fonte ou projeto inexistente dá ErrKnowledge; o mesmo item no
// mesmo escopo dá ErrInterestExists.
func (s *Store) AddInterest(in domain.KnowledgeInterest, now time.Time) (domain.KnowledgeInterest, error) {
	in, err := cleanInterest(in)
	if err != nil {
		return in, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return in, err
	}
	defer tx.Rollback()
	var ok bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM knowledge_sources WHERE id = ?)`, in.SourceID).Scan(&ok); err != nil {
		return in, err
	}
	if !ok {
		return in, knowledgeErr("fonte não encontrada")
	}
	if in.ProjectID != nil {
		if _, err := getProjectTx(tx, *in.ProjectID); errors.Is(err, ErrNotFound) {
			return in, knowledgeErr("projeto não encontrado")
		} else if err != nil {
			return in, err
		}
	}
	dup, err := findInterestTx(tx, in)
	if err != nil {
		return in, err
	}
	if dup != 0 {
		return in, ErrInterestExists
	}
	id, err := insertInterestTx(tx, in, now)
	if err != nil {
		return in, err
	}
	got, err := getInterestTx(tx, id)
	if err != nil {
		return in, err
	}
	return got, tx.Commit()
}

// ListInterests devolve os itens da base por id.
func (s *Store) ListInterests() ([]domain.KnowledgeInterest, error) {
	rows, err := s.DB.Query(`SELECT ` + interestCols + ` FROM knowledge_interests ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeInterest{}
	for rows.Next() {
		in, err := scanInterest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// GetInterest lê um item da base; ErrNotFound se não existe.
func (s *Store) GetInterest(id int64) (domain.KnowledgeInterest, error) {
	return getInterestTx(s.DB, id)
}

// SetInterestStats grava as contagens, a última reconciliação completa e o
// último erro do item.
func (s *Store) SetInterestStats(id int64, pageCount, overLimit int, lastFullAt *time.Time, lastErr string) error {
	res, err := s.DB.Exec(`UPDATE knowledge_interests SET page_count = ?, over_limit = ?, last_full_at = ?, last_error = ? WHERE id = ?`,
		pageCount, overLimit, nullTime(lastFullAt), lastErr, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// RemoveInterest conta (dry) ou apaga as páginas que só esse item cobria, e
// depois o item. As recusadas não entram na conta, mas a linha delas sai junto.
func (s *Store) RemoveInterest(id int64, dry bool) (pagesOut int, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := getInterestTx(tx, id); err != nil {
		return 0, err
	}
	rows, err := tx.Query(`SELECT d.id, d.status FROM knowledge_documents d
		JOIN knowledge_document_interests di ON di.document_id = d.id
		WHERE di.interest_id = ? AND NOT EXISTS (
			SELECT 1 FROM knowledge_document_interests o WHERE o.document_id = d.id AND o.interest_id <> ?)`, id, id)
	if err != nil {
		return 0, err
	}
	var only []int64
	for rows.Next() {
		var docID int64
		var status string
		if err := rows.Scan(&docID, &status); err != nil {
			rows.Close()
			return 0, err
		}
		only = append(only, docID)
		if status != domain.DocRecusado {
			pagesOut++
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if dry {
		return pagesOut, nil
	}
	for _, docID := range only {
		if err := deleteDocTx(tx, docID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_interests WHERE id = ?`, id); err != nil {
		return 0, err
	}
	return pagesOut, tx.Commit()
}

// --- Documentos ----------------------------------------------------------------

// DocState é o que a varredura precisa saber de um documento já guardado.
// Version é a última versão vista: a pendente, quando há uma em revisão.
type DocState struct {
	ID      int64
	Version int
	Status  string
}

// PageInput é uma versão lida de uma página. Origin é base, link ou busca.
type PageInput struct {
	SourceID                         int64
	ExternalID, Title, SpaceKey, URL string
	Version                          int
	ModifiedAt                       time.Time
	Blocks                           []blocks.Block
	Truncated                        bool
	InterestIDs                      []int64
	Origin                           string
}

// ApplyResult diz o que o ApplyPage fez com a página.
type ApplyResult string

const (
	ApplyNovo        ApplyResult = "novo"         // entrou Verificada (nova, ou da busca agora coberta)
	ApplyAtualizado  ApplyResult = "atualizado"   // mudança pequena, ou voltou de sumiu
	ApplyParaRevisar ApplyResult = "para_revisar" // mudou muito, ou é da busca
	ApplyIgual       ApplyResult = "igual"        // versão já vista: só liga os itens
	ApplyRecusado    ApplyResult = "recusado"     // recusada: o estado não muda, só liga os itens
)

// pageVersion é uma versão da página guardada à parte (knowledge_documents.pending)
// enquanto espera a revisão de "mudou muito". O JSON guardado é o de
// pageVersionJSON.
type pageVersion struct {
	Title, SpaceKey, URL string
	Version              int
	ModifiedAt           time.Time
	Truncated            bool
	Blocks               []blocks.Block
}

// pageVersionJSON e pendingBlock fixam os nomes do JSON do pending: o formato
// guardado não depende dos nomes dos campos de blocks.Block.
type pageVersionJSON struct {
	Title      string         `json:"title"`
	SpaceKey   string         `json:"space_key"`
	URL        string         `json:"url"`
	Version    int            `json:"version"`
	ModifiedAt time.Time      `json:"modified_at"`
	Truncated  bool           `json:"truncated"`
	Blocks     []pendingBlock `json:"blocks"`
}

type pendingBlock struct {
	SectionN      int    `json:"section_n"`
	SectionPath   string `json:"section_path"`
	SectionAnchor string `json:"section_anchor"`
	Ordinal       int    `json:"ordinal"`
	Text          string `json:"text"`
	Hash          string `json:"hash"`
}

func (v pageVersion) MarshalJSON() ([]byte, error) {
	w := pageVersionJSON{Title: v.Title, SpaceKey: v.SpaceKey, URL: v.URL, Version: v.Version,
		ModifiedAt: v.ModifiedAt, Truncated: v.Truncated, Blocks: make([]pendingBlock, len(v.Blocks))}
	for i, b := range v.Blocks {
		w.Blocks[i] = pendingBlock{SectionN: b.SectionN, SectionPath: b.SectionPath, SectionAnchor: b.SectionAnchor,
			Ordinal: b.Ordinal, Text: b.Text, Hash: b.Hash}
	}
	return json.Marshal(w)
}

func (v *pageVersion) UnmarshalJSON(data []byte) error {
	var w pageVersionJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*v = pageVersion{Title: w.Title, SpaceKey: w.SpaceKey, URL: w.URL, Version: w.Version,
		ModifiedAt: w.ModifiedAt, Truncated: w.Truncated, Blocks: make([]blocks.Block, len(w.Blocks))}
	for i, b := range w.Blocks {
		v.Blocks[i] = blocks.Block{SectionN: b.SectionN, SectionPath: b.SectionPath, SectionAnchor: b.SectionAnchor,
			Ordinal: b.Ordinal, Text: b.Text, Hash: b.Hash}
	}
	return nil
}

func versionOf(in PageInput) pageVersion {
	return pageVersion{Title: in.Title, SpaceKey: in.SpaceKey, URL: in.URL, Version: in.Version,
		ModifiedAt: in.ModifiedAt, Truncated: in.Truncated, Blocks: in.Blocks}
}

const docCols = `d.id, d.source_id, d.external_id, d.title, d.space_key, d.url, d.version, d.modified_at, d.status,
	d.review_reason, d.origin, d.ref_version, d.pending_version, d.truncated, d.gone_at, d.gone_reason, d.fetched_at, d.created_at,
	d.doc_kind, d.agent_visibility, d.path_glob, d.sync_scope, d.project_id, d.summary, d.body, d.origin_ref, d.metadata_json,
	d.used_sessions, d.used_cards`

type docMeta struct {
	Tags         []string                   `json:"tags,omitempty"`
	Participants []string                   `json:"participants,omitempty"`
	Decisions    []string                   `json:"decisions,omitempty"`
	StaleNote    string                     `json:"stale_note,omitempty"`
	FilePath     string                     `json:"file_path,omitempty"`
	AutoLinks    []domain.KnowledgeAutoLink `json:"auto_links,omitempty"`
	Conflict     *domain.KnowledgeConflict  `json:"conflict,omitempty"`
}

func scanDocument(sc interface{ Scan(...any) error }) (domain.KnowledgeDocument, error) {
	var d domain.KnowledgeDocument
	var modified, fetched, created, metaJSON string
	var ref, pending, projID sql.NullInt64
	var gone sql.NullString
	if err := sc.Scan(&d.ID, &d.SourceID, &d.ExternalID, &d.Title, &d.SpaceKey, &d.URL, &d.Version, &modified, &d.Status,
		&d.ReviewReason, &d.Origin, &ref, &pending, &d.Truncated, &gone, &d.GoneReason, &fetched, &created,
		&d.DocKind, &d.AgentVisibility, &d.PathGlob, &d.SyncScope, &projID, &d.Summary, &d.Body, &d.OriginRef, &metaJSON,
		&d.UsedSessions, &d.UsedCards); err != nil {
		return d, err
	}
	if ref.Valid {
		v := int(ref.Int64)
		d.RefVersion = &v
	}
	if pending.Valid {
		v := int(pending.Int64)
		d.PendingVersion = &v
	}
	if projID.Valid {
		v := projID.Int64
		d.ProjectID = &v
	}
	var err error
	if d.ModifiedAt, err = time.Parse(time.RFC3339Nano, modified); err != nil {
		return d, err
	}
	if d.FetchedAt, err = time.Parse(time.RFC3339Nano, fetched); err != nil {
		return d, err
	}
	if d.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return d, err
	}
	d.GoneAt, err = parseNullTime(gone)
	d.Origins, d.ProjectIDs = []string{}, []int64{}
	d.Tags, d.Participants, d.Decisions, d.Cards = []string{}, []string{}, []string{}, []string{}
	d.AutoLinks = []domain.KnowledgeAutoLink{}
	if metaJSON != "" && metaJSON != "{}" {
		var m docMeta
		if json.Unmarshal([]byte(metaJSON), &m) == nil {
			if m.Tags != nil {
				d.Tags = m.Tags
			}
			if m.Participants != nil {
				d.Participants = m.Participants
			}
			if m.Decisions != nil {
				d.Decisions = m.Decisions
			}
			d.StaleNote = m.StaleNote
			if m.AutoLinks != nil {
				d.AutoLinks = m.AutoLinks
			}
			d.Conflict = m.Conflict
		}
	}
	return d, err
}

func getDocTx(q querier, id int64) (domain.KnowledgeDocument, error) {
	d, err := scanDocument(q.QueryRow(`SELECT `+docCols+` FROM knowledge_documents d WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// docReview lê a referência e a versão pendente do documento.
func docReview(q querier, id int64) (refTitle string, ref []blocks.RefBlock, pending *pageVersion, err error) {
	var refJSON, pendingJSON string
	if err := q.QueryRow(`SELECT ref_title, ref_hashes, pending FROM knowledge_documents WHERE id = ?`, id).
		Scan(&refTitle, &refJSON, &pendingJSON); err != nil {
		return "", nil, nil, err
	}
	if err := json.Unmarshal([]byte(refJSON), &ref); err != nil {
		return "", nil, nil, err
	}
	if pendingJSON != "" {
		pending = &pageVersion{}
		if err := json.Unmarshal([]byte(pendingJSON), pending); err != nil {
			return "", nil, nil, err
		}
	}
	return refTitle, ref, pending, nil
}

// DocStates devolve, pelo id da página no Confluence, o estado dos documentos
// já guardados da fonte sourceID. Status sumiu pede uma leitura nova mesmo
// com a versão igual.
func (s *Store) DocStates(sourceID int64, externalIDs []string) (map[string]DocState, error) {
	out := map[string]DocState{}
	const chunk = 500
	for start := 0; start < len(externalIDs); start += chunk {
		part := externalIDs[start:min(start+chunk, len(externalIDs))]
		args := make([]any, 0, len(part)+1)
		args = append(args, sourceID)
		for _, id := range part {
			args = append(args, id)
		}
		rows, err := s.DB.Query(`SELECT external_id, id, COALESCE(pending_version, version), status FROM knowledge_documents
			WHERE source_id = ? AND external_id IN (`+placeholders(len(part))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var ext string
			var st DocState
			if err := rows.Scan(&ext, &st.ID, &st.Version, &st.Status); err != nil {
				rows.Close()
				return nil, err
			}
			out[ext] = st
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// --- Blocos e FTS ----------------------------------------------------------------

func currentBlocksTx(q querier, docID int64) ([]blocks.Current, error) {
	rows, err := q.Query(`SELECT id, section_path, section_n, ordinal, hash, text FROM knowledge_blocks
		WHERE document_id = ? ORDER BY section_n, ordinal`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []blocks.Current
	for rows.Next() {
		var c blocks.Current
		if err := rows.Scan(&c.ID, &c.SectionPath, &c.SectionN, &c.Ordinal, &c.Hash, &c.Text); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// refsOfCurrent resume os blocos guardados para servirem de referência.
func refsOfCurrent(cur []blocks.Current) []blocks.RefBlock {
	bs := make([]blocks.Block, len(cur))
	for i, c := range cur {
		bs[i] = blocks.Block{Text: c.Text, Hash: c.Hash}
	}
	return blocks.Refs(bs)
}

// replaceBlocksTx troca os blocos do documento por next. ids[i] é o id que
// next[i] herda (0 = bloco novo; ids nil = todos novos); o bloco atual que
// não está em ids é apagado. O FTS acompanha na mesma transação: as linhas do
// documento saem e voltam com o título dado. Os mantidos são atualizados no
// lugar e guardam archived e created_at.
func replaceBlocksTx(tx querier, docID int64, title string, next []blocks.Block, ids []int64, now time.Time) error {
	if ids == nil {
		ids = make([]int64, len(next))
	}
	if len(ids) != len(next) {
		return fmt.Errorf("replaceBlocksTx: %d ids para %d blocos", len(ids), len(next))
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_fts WHERE rowid IN (SELECT id FROM knowledge_blocks WHERE document_id = ?)`, docID); err != nil {
		return err
	}
	cur, err := currentBlocksTx(tx, docID)
	if err != nil {
		return err
	}
	kept := make(map[int64]bool, len(ids))
	for _, id := range ids {
		kept[id] = true
	}
	for _, c := range cur {
		if !kept[c.ID] {
			if _, err := tx.Exec(`DELETE FROM knowledge_blocks WHERE id = ?`, c.ID); err != nil {
				return err
			}
		}
	}
	// UNIQUE(document_id, section_n, ordinal): os mantidos vão antes para
	// ordinais negativos (únicos, pelo id) e só então para o lugar novo.
	if _, err := tx.Exec(`UPDATE knowledge_blocks SET ordinal = -id WHERE document_id = ?`, docID); err != nil {
		return err
	}
	ts := fmtTime(now)
	for i, b := range next {
		id := ids[i]
		if id != 0 {
			res, err := tx.Exec(`UPDATE knowledge_blocks SET section_n = ?, section_path = ?, section_anchor = ?, ordinal = ?,
				text = ?, hash = ?, updated_at = CASE WHEN text <> ? THEN ? ELSE updated_at END
				WHERE id = ? AND document_id = ?`,
				b.SectionN, b.SectionPath, b.SectionAnchor, b.Ordinal, b.Text, b.Hash, b.Text, ts, id, docID)
			if err != nil {
				return err
			}
			if err := requireAffected(res); err != nil {
				return fmt.Errorf("replaceBlocksTx: bloco %d não é do documento %d", id, docID)
			}
		} else {
			res, err := tx.Exec(`INSERT INTO knowledge_blocks(document_id, section_n, section_path, section_anchor, ordinal,
				text, hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				docID, b.SectionN, b.SectionPath, b.SectionAnchor, b.Ordinal, b.Text, b.Hash, ts, ts)
			if err != nil {
				return err
			}
			if id, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO knowledge_fts(rowid, title, section, text) VALUES (?, ?, ?, ?)`,
			id, title, b.SectionPath, b.Text); err != nil {
			return err
		}
	}
	return nil
}

// deleteDocTx apaga o documento; as linhas do FTS saem antes, porque a tabela
// virtual não sai por cascata.
func deleteDocTx(tx querier, docID int64) error {
	if _, err := tx.Exec(`DELETE FROM knowledge_fts WHERE rowid IN (SELECT id FROM knowledge_blocks WHERE document_id = ?)`, docID); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM knowledge_documents WHERE id = ?`, docID)
	return err
}

func linkTx(tx querier, docID int64, interestIDs []int64) error {
	for _, id := range interestIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO knowledge_document_interests(document_id, interest_id) VALUES (?, ?)`, docID, id); err != nil {
			return err
		}
	}
	return nil
}

// writeVersionTx grava a versão como a atual: troca os blocos casando os ids
// (MatchIDs) e atualiza título, endereço, versão e datas.
func writeVersionTx(tx querier, docID int64, v pageVersion, now time.Time) error {
	cur, err := currentBlocksTx(tx, docID)
	if err != nil {
		return err
	}
	if err := replaceBlocksTx(tx, docID, v.Title, v.Blocks, blocks.MatchIDs(cur, v.Blocks), now); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE knowledge_documents SET title = ?, space_key = ?, url = ?, version = ?, modified_at = ?,
		truncated = ?, fetched_at = ? WHERE id = ?`,
		v.Title, v.SpaceKey, v.URL, v.Version, fmtTime(v.ModifiedAt), v.Truncated, fmtTime(now), docID)
	return err
}

// setRefTx faz da versão dada a referência do "mudou muito".
func setRefTx(tx querier, docID int64, version int, title string, refs []blocks.RefBlock) error {
	b, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE knowledge_documents SET ref_version = ?, ref_title = ?, ref_hashes = ? WHERE id = ?`,
		version, title, string(b), docID)
	return err
}

// setStateTx muda o estado e limpa a versão pendente e o "sumiu".
func setStateTx(tx querier, docID int64, status, reason string) error {
	_, err := tx.Exec(`UPDATE knowledge_documents SET status = ?, review_reason = ?, pending = '', pending_version = NULL,
		gone_at = NULL, gone_reason = '' WHERE id = ?`, status, reason, docID)
	return err
}

func insertDocTx(tx querier, in PageInput, now time.Time) (int64, ApplyResult, error) {
	status, reason, res := domain.DocVerificado, "", ApplyNovo
	var refVersion any = in.Version
	refTitle, refs := in.Title, blocks.Refs(in.Blocks)
	if in.Origin == "busca" {
		status, reason, res = domain.DocParaRevisar, domain.ReviewForaDaBase, ApplyParaRevisar
		refVersion, refTitle, refs = nil, "", []blocks.RefBlock{}
	}
	refJSON, err := json.Marshal(refs)
	if err != nil {
		return 0, "", err
	}
	r, err := tx.Exec(`INSERT INTO knowledge_documents(source_id, external_id, title, space_key, url, version, modified_at,
		status, review_reason, origin, ref_version, ref_title, ref_hashes, truncated, fetched_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.SourceID, in.ExternalID, in.Title, in.SpaceKey, in.URL, in.Version, fmtTime(in.ModifiedAt),
		status, reason, in.Origin, refVersion, refTitle, string(refJSON), in.Truncated, fmtTime(now), fmtTime(now))
	if err != nil {
		return 0, "", fmt.Errorf("criar documento: %w", err)
	}
	id, err := r.LastInsertId()
	if err != nil {
		return 0, "", err
	}
	return id, res, replaceBlocksTx(tx, id, in.Title, in.Blocks, nil, now)
}

// ApplyPage aplica uma versão lida da página, numa transação só (FTS
// incluído), pelas regras de "Aprovação e mudou muito":
//
//   - nova de base/link: verificado, e esta versão é a referência; nova da
//     busca: para_revisar/fora_da_base, com os blocos;
//   - recusada: o estado não muda, só liga os itens;
//   - da busca e agora coberta (Origin base/link): verificado, com a origem
//     dada e esta versão como referência;
//   - versão já vista (a guardada, ou a pendente em revisão): só liga os itens;
//   - versão nova, ou de volta de sumiu: mudança pequena contra a referência
//     troca os blocos (MatchIDs) e mantém a referência; mudança grande guarda
//     a versão à parte (pending) e vai para para_revisar/mudou_muito. A página
//     da busca ainda em revisão só troca os blocos.
//
// Uma página já guardada nunca passa a ter origem busca.
func (s *Store) ApplyPage(in PageInput, now time.Time) (docID int64, res ApplyResult, err error) {
	in.ExternalID = strings.TrimSpace(in.ExternalID)
	if in.ExternalID == "" {
		return 0, "", knowledgeErr("página sem id")
	}
	switch in.Origin {
	case "base", "link", "busca":
	default:
		return 0, "", knowledgeErr("origem de página desconhecida")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()

	d, err := scanDocument(tx.QueryRow(`SELECT `+docCols+` FROM knowledge_documents d WHERE d.source_id = ? AND d.external_id = ?`,
		in.SourceID, in.ExternalID))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if docID, res, err = insertDocTx(tx, in, now); err != nil {
			return 0, "", err
		}
		if err := linkTx(tx, docID, in.InterestIDs); err != nil {
			return 0, "", err
		}
		return docID, res, tx.Commit()
	case err != nil:
		return 0, "", err
	}
	if d.Status == domain.DocRecusado {
		// O estado não muda, mas o item novo fica ligado: assim, tirar um
		// outro item não apaga a linha recusada que este ainda cobre.
		if err := linkTx(tx, d.ID, in.InterestIDs); err != nil {
			return 0, "", err
		}
		return d.ID, ApplyRecusado, tx.Commit()
	}

	seen := d.Version
	if d.PendingVersion != nil {
		seen = *d.PendingVersion
	}
	v := versionOf(in)
	switch {
	case d.Origin == "busca" && in.Origin != "busca":
		if err := writeVersionTx(tx, d.ID, v, now); err != nil {
			return 0, "", err
		}
		if err := setRefTx(tx, d.ID, v.Version, v.Title, blocks.Refs(v.Blocks)); err != nil {
			return 0, "", err
		}
		if err := setStateTx(tx, d.ID, domain.DocVerificado, ""); err != nil {
			return 0, "", err
		}
		if _, err := tx.Exec(`UPDATE knowledge_documents SET origin = ? WHERE id = ?`, in.Origin, d.ID); err != nil {
			return 0, "", err
		}
		res = ApplyNovo
	case in.Version == seen && d.Status != domain.DocSumiu:
		res = ApplyIgual
	case d.Origin == "busca":
		if err := writeVersionTx(tx, d.ID, v, now); err != nil {
			return 0, "", err
		}
		if err := setStateTx(tx, d.ID, domain.DocParaRevisar, domain.ReviewForaDaBase); err != nil {
			return 0, "", err
		}
		res = ApplyParaRevisar
	default:
		refTitle, ref, _, err := docReview(tx, d.ID)
		if err != nil {
			return 0, "", err
		}
		if big, _ := blocks.ChangedALot(refTitle, ref, in.Title, in.Blocks); !big {
			if err := writeVersionTx(tx, d.ID, v, now); err != nil {
				return 0, "", err
			}
			if err := setStateTx(tx, d.ID, domain.DocVerificado, ""); err != nil {
				return 0, "", err
			}
			res = ApplyAtualizado
			break
		}
		pending, err := json.Marshal(v)
		if err != nil {
			return 0, "", err
		}
		if _, err := tx.Exec(`UPDATE knowledge_documents SET status = ?, review_reason = ?, pending = ?, pending_version = ?,
			gone_at = NULL, gone_reason = '', fetched_at = ? WHERE id = ?`,
			domain.DocParaRevisar, domain.ReviewMudouMuito, string(pending), v.Version, fmtTime(now), d.ID); err != nil {
			return 0, "", err
		}
		res = ApplyParaRevisar
	}
	if err := linkTx(tx, d.ID, in.InterestIDs); err != nil {
		return 0, "", err
	}
	return d.ID, res, tx.Commit()
}

// promoteTx faz da página da busca em revisão uma página Verificada da base:
// a origem vem do item (link colado ou base) e os blocos guardados viram a
// referência.
func promoteTx(tx querier, d domain.KnowledgeDocument, in domain.KnowledgeInterest) error {
	cur, err := currentBlocksTx(tx, d.ID)
	if err != nil {
		return err
	}
	if err := setRefTx(tx, d.ID, d.Version, d.Title, refsOfCurrent(cur)); err != nil {
		return err
	}
	if err := setStateTx(tx, d.ID, domain.DocVerificado, ""); err != nil {
		return err
	}
	origin := "base"
	if in.Origin == "link" {
		origin = "link"
	}
	_, err = tx.Exec(`UPDATE knowledge_documents SET origin = ? WHERE id = ?`, origin, d.ID)
	return err
}

// LinkInterest liga o documento ao item. Uma página da busca ainda em revisão
// ligada a um item ativo vira Verificada (promoteTx), sem ler a página de novo.
func (s *Store) LinkInterest(docID, interestID int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := getDocTx(tx, docID)
	if err != nil {
		return err
	}
	in, err := getInterestTx(tx, interestID)
	if err != nil {
		return err
	}
	if err := linkTx(tx, docID, []int64{interestID}); err != nil {
		return err
	}
	if d.Origin == "busca" && d.Status == domain.DocParaRevisar && in.Status == "ativo" {
		if err := promoteTx(tx, d, in); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UnlinkMissing tira a ligação dos documentos do item cujo id na origem não
// está em keep, e devolve os ids deles.
func (s *Store) UnlinkMissing(interestID int64, keep []string) (unlinked []int64, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	keepSet := make(map[string]bool, len(keep))
	for _, k := range keep {
		keepSet[k] = true
	}
	rows, err := tx.Query(`SELECT d.id, d.external_id FROM knowledge_documents d
		JOIN knowledge_document_interests di ON di.document_id = d.id WHERE di.interest_id = ? ORDER BY d.id`, interestID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var ext string
		if err := rows.Scan(&id, &ext); err != nil {
			rows.Close()
			return nil, err
		}
		if !keepSet[ext] {
			unlinked = append(unlinked, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range unlinked {
		if _, err := tx.Exec(`DELETE FROM knowledge_document_interests WHERE document_id = ? AND interest_id = ?`, id, interestID); err != nil {
			return nil, err
		}
	}
	return unlinked, tx.Commit()
}

// DropUncovered apaga, dentre os dados, os documentos verificado ou
// para_revisar que ficaram sem nenhuma ligação, menos os de origem busca. O
// sumido fica: só o PurgeKnowledge o tira, depois de 30 dias; o recusado fica
// para a página não voltar.
func (s *Store) DropUncovered(docIDs []int64) (removed int, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if removed, err = dropUncoveredTx(tx, docIDs); err != nil {
		return 0, err
	}
	return removed, tx.Commit()
}

// DropOrphans é a rede de segurança do fim da varredura: apaga todo documento
// verificado ou para_revisar, fora da busca, que não tem mais nenhum item (a
// regra do DropUncovered, sobre a curadoria inteira).
func (s *Store) DropOrphans() (removed int, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ids, err := orphanDocsTx(tx)
	if err != nil {
		return 0, err
	}
	if removed, err = dropUncoveredTx(tx, ids); err != nil {
		return 0, err
	}
	return removed, tx.Commit()
}

// orphanDocsTx lista os documentos do Confluence (base/link) verificado ou
// para_revisar sem nenhum item. Documentos locais (native/file/repo_folder/etc.)
// não dependem de knowledge_document_interests e nunca são removidos aqui.
func orphanDocsTx(q querier) ([]int64, error) {
	rows, err := q.Query(`SELECT d.id FROM knowledge_documents d
		WHERE d.status IN ('verificado', 'para_revisar') AND d.origin IN ('base', 'link')
		AND NOT EXISTS (SELECT 1 FROM knowledge_document_interests WHERE document_id = d.id) ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// projectDocsTx lista os documentos ligados a algum item do projeto.
func projectDocsTx(q querier, projectID int64) ([]int64, error) {
	rows, err := q.Query(`SELECT DISTINCT di.document_id FROM knowledge_document_interests di
		JOIN knowledge_interests i ON i.id = di.interest_id WHERE i.project_id = ? ORDER BY di.document_id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// dropUnlinkedTx apaga, dentre os dados, os documentos do Confluence (base/link)
// que ficaram sem nenhum item, em qualquer estado.
func dropUnlinkedTx(tx querier, docIDs []int64) error {
	for _, id := range docIDs {
		var drop bool
		err := tx.QueryRow(`SELECT origin IN ('base', 'link')
			AND NOT EXISTS (SELECT 1 FROM knowledge_document_interests WHERE document_id = d.id)
			FROM knowledge_documents d WHERE id = ?`, id).Scan(&drop)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !drop {
			continue
		}
		if err := deleteDocTx(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// dropUncoveredTx é o DropUncovered dentro de uma transação.
func dropUncoveredTx(tx querier, docIDs []int64) (removed int, err error) {
	for _, id := range docIDs {
		var drop bool
		err := tx.QueryRow(`SELECT status IN ('verificado', 'para_revisar') AND origin IN ('base', 'link')
			AND NOT EXISTS (SELECT 1 FROM knowledge_document_interests WHERE document_id = d.id)
			FROM knowledge_documents d WHERE id = ?`, id).Scan(&drop)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if !drop {
			continue
		}
		if err := deleteDocTx(tx, id); err != nil {
			return 0, err
		}
		removed++
	}
	return removed, nil
}

// MarkGone marca a página como sumida da origem (reason é domain.GoneNaoExiste
// ou domain.GoneSemPermissao). A data do sumiço é a primeira: marcar de novo
// não reinicia os 30 dias. Os blocos ficam, para a página poder voltar, e a
// revisão pendente sai. Uma recusada continua recusada.
func (s *Store) MarkGone(docID int64, reason string, now time.Time) error {
	if reason != domain.GoneNaoExiste && reason != domain.GoneSemPermissao {
		return knowledgeErr("motivo de sumiço desconhecido")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := getDocTx(tx, docID)
	if err != nil {
		return err
	}
	if d.Status == domain.DocRecusado {
		return nil
	}
	if _, err := tx.Exec(`UPDATE knowledge_documents SET status = ?, gone_at = COALESCE(gone_at, ?), gone_reason = ?,
		review_reason = '', pending = '', pending_version = NULL WHERE id = ?`,
		domain.DocSumiu, fmtTime(now), reason, docID); err != nil {
		return err
	}
	return tx.Commit()
}

// PurgeKnowledge apaga o que está sumido há mais de 30 dias e o que foi achado
// fora da base (para_revisar/fora_da_base) há mais de 30 dias sem resposta.
func (s *Store) PurgeKnowledge(now time.Time) (removed int, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, CASE WHEN status = 'sumiu' THEN gone_at ELSE created_at END FROM knowledge_documents
		WHERE status = 'sumiu' OR (status = 'para_revisar' AND review_reason = 'fora_da_base')`)
	if err != nil {
		return 0, err
	}
	// As datas são comparadas em Go: o texto RFC3339Nano não ordena bem
	// quando a fração de segundo tem tamanhos diferentes.
	cutoff := now.AddDate(0, 0, -knowledgeKeepDays)
	var old []int64
	for rows.Next() {
		var id int64
		var since sql.NullString
		if err := rows.Scan(&id, &since); err != nil {
			rows.Close()
			return 0, err
		}
		t, err := parseNullTime(since)
		if err != nil {
			rows.Close()
			return 0, err
		}
		if t != nil && t.Before(cutoff) {
			old = append(old, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range old {
		if err := deleteDocTx(tx, id); err != nil {
			return 0, err
		}
	}
	return len(old), tx.Commit()
}

// ReviewDocument aplica a ação do usuário na página:
//   - aceitar (só mudou_muito): a versão pendente vira a atual e a referência;
//   - tirar (qualquer estado menos recusado): recusado, sem blocos;
//   - aprovar (só fora_da_base): cria o item pagina/link/ativo global da
//     página (um igual que já existe passa a link e ativo), liga e volta para
//     verificado com a referência;
//   - recusar (só fora_da_base): recusado, sem blocos;
//   - desfazer (só recusado): apaga a linha e limpa o last_full_at dos itens
//     que cobriam a página. A próxima varredura confere esses itens por
//     inteiro e lê a página de novo, mesmo uma antiga, que a incremental não
//     lista. A página de busca sem item não volta sozinha.
//
// Ação desconhecida ou fora do estado dá ErrKnowledge. expectVersion, quando
// não é nil, é a versão que o usuário viu (a pendente, quando há uma; senão a
// atual): se a página já está em outra, dá ErrDocChanged sem mudar nada.
func (s *Store) ReviewDocument(id int64, action string, expectVersion *int, now time.Time) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := getDocTx(tx, id)
	if err != nil {
		return err
	}
	if expectVersion != nil {
		shown := d.Version
		if d.PendingVersion != nil {
			shown = *d.PendingVersion
		}
		if shown != *expectVersion {
			return ErrDocChanged
		}
	}
	review := func(reason string) bool { return d.Status == domain.DocParaRevisar && d.ReviewReason == reason }
	switch action {
	case "aceitar":
		if !review(domain.ReviewMudouMuito) {
			return knowledgeErr("só uma página que mudou muito pode ser aceita")
		}
		_, _, pending, err := docReview(tx, id)
		if err != nil {
			return err
		}
		if pending == nil {
			return knowledgeErr("a página não tem versão nova para aceitar")
		}
		if err := writeVersionTx(tx, id, *pending, now); err != nil {
			return err
		}
		if err := setRefTx(tx, id, pending.Version, pending.Title, blocks.Refs(pending.Blocks)); err != nil {
			return err
		}
		if err := setStateTx(tx, id, domain.DocVerificado, ""); err != nil {
			return err
		}
	case "tirar", "recusar":
		if action == "tirar" && d.Status == domain.DocRecusado {
			return knowledgeErr("a página já foi tirada da curadoria")
		}
		if action == "recusar" && !review(domain.ReviewForaDaBase) {
			return knowledgeErr("só uma página achada fora da base pode ser recusada")
		}
		if err := replaceBlocksTx(tx, id, d.Title, nil, nil, now); err != nil {
			return err
		}
		if err := setStateTx(tx, id, domain.DocRecusado, ""); err != nil {
			return err
		}
	case "aprovar":
		if !review(domain.ReviewForaDaBase) {
			return knowledgeErr("só uma página achada fora da base pode ser aprovada")
		}
		in := domain.KnowledgeInterest{SourceID: d.SourceID, Kind: "pagina", Value: d.ExternalID, Origin: "link", Status: "ativo", Title: d.Title}
		interestID, err := findInterestTx(tx, in)
		if err != nil {
			return err
		}
		if interestID == 0 {
			if interestID, err = insertInterestTx(tx, in, now); err != nil {
				return err
			}
		} else if _, err := tx.Exec(`UPDATE knowledge_interests SET status = 'ativo', origin = 'link' WHERE id = ?`, interestID); err != nil {
			return err
		}
		if err := linkTx(tx, id, []int64{interestID}); err != nil {
			return err
		}
		if err := promoteTx(tx, d, in); err != nil {
			return err
		}
	case "desfazer":
		if d.Status != domain.DocRecusado {
			return knowledgeErr("só uma página tirada da curadoria pode ser desfeita")
		}
		if _, err := tx.Exec(`UPDATE knowledge_interests SET last_full_at = NULL
			WHERE id IN (SELECT interest_id FROM knowledge_document_interests WHERE document_id = ?)`, id); err != nil {
			return err
		}
		if err := deleteDocTx(tx, id); err != nil {
			return err
		}
	default:
		return knowledgeErr("ação desconhecida")
	}
	return tx.Commit()
}

// ArchiveBlock arquiva ou desarquiva um bloco. O arquivado fica fora de tudo o
// que vai para agentes enquanto o id dele sobreviver às versões.
func (s *Store) ArchiveBlock(id int64, archived bool) error {
	res, err := s.DB.Exec(`UPDATE knowledge_blocks SET archived = ? WHERE id = ?`, archived, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// --- Leitura e escopo --------------------------------------------------------------

// DocFilter filtra a lista da curadoria. Status vazio = todos. AllScopes é a
// web sem filtro de projeto (tudo); sem ele, valem os itens globais mais os
// dos ProjectIDs (nil = só os globais).
type DocFilter struct {
	Status, Term string
	AllScopes    bool
	ProjectIDs   []int64
}

// docScopeCond é a condição de escopo sobre o documento d: um item ligado é
// global ou de um dos projetos, ou o documento é da busca sem item (global),
// ou é um documento direto (native/file/repo_folder/web_clip/cockpit_card)
// global (project_id IS NULL) ou de um dos projetos. projectIDs vazio = só os globais.
func docScopeCond(projectIDs []int64) (string, []any) {
	inScope := "i.project_id IS NULL"
	directScope := "d.project_id IS NULL"
	var args []any
	if len(projectIDs) > 0 {
		ph := placeholders(len(projectIDs))
		inScope += " OR i.project_id IN (" + ph + ")"
		directScope += " OR d.project_id IN (" + ph + ")"
		for _, id := range projectIDs {
			args = append(args, id)
		}
		for _, id := range projectIDs {
			args = append(args, id)
		}
	}
	return `(EXISTS (SELECT 1 FROM knowledge_document_interests di JOIN knowledge_interests i ON i.id = di.interest_id
			WHERE di.document_id = d.id AND (` + inScope + `))
		OR (d.origin = 'busca' AND NOT EXISTS (SELECT 1 FROM knowledge_document_interests di WHERE di.document_id = d.id))
		OR (d.origin IN ('native','file','repo_folder','web_clip','cockpit_card') AND (` + directScope + `)))`, args
}

// interestOrigin é o texto da origem na tela ("espaço ENG", "link colado").
func interestOrigin(in domain.KnowledgeInterest) string {
	name := in.Title
	if name == "" {
		name = in.Value
	}
	switch in.Kind {
	case "espaco":
		return "espaço " + in.Value
	case "arvore":
		return "página " + name + " e filhas"
	case "label":
		if in.SpaceKey != "" {
			return "label " + in.Value + " em " + in.SpaceKey
		}
		return "label " + in.Value
	default: // pagina
		if in.Origin == "link" {
			return "link colado"
		}
		return "página " + name
	}
}

// decorateDocs preenche Blocks, Origins, Global e ProjectIDs. one > 0 lê só
// as ligações e blocos desse documento.
func decorateDocs(q querier, docs []domain.KnowledgeDocument, one int64) error {
	if len(docs) == 0 {
		return nil
	}
	where, args := "", []any{}
	if one > 0 {
		where, args = " WHERE document_id = ?", []any{one}
	}
	counts := map[int64]int{}
	chars := map[int64]int{}
	rows, err := q.Query(`SELECT document_id, count(*), COALESCE(SUM(length(text)), 0) FROM knowledge_blocks`+where+` GROUP BY document_id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var n, ch int
		if err := rows.Scan(&id, &n, &ch); err != nil {
			rows.Close()
			return err
		}
		counts[id] = n
		chars[id] = ch
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	cardLinks := map[int64][]string{}
	cWhere := ""
	var cArgs []any
	if one > 0 {
		cWhere, cArgs = " AND from_doc_id = ?", []any{one}
	}
	rows, err = q.Query(`SELECT from_doc_id, to_card_key FROM knowledge_links WHERE to_card_key <> ''`+cWhere+` ORDER BY id`, cArgs...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var docID int64
		var key string
		if err := rows.Scan(&docID, &key); err != nil {
			rows.Close()
			return err
		}
		if !slices.Contains(cardLinks[docID], key) {
			cardLinks[docID] = append(cardLinks[docID], key)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	links := map[int64][]domain.KnowledgeInterest{}
	rows, err = q.Query(`SELECT di.document_id, i.kind, i.value, i.space_key, i.origin, i.title, i.project_id
		FROM knowledge_document_interests di JOIN knowledge_interests i ON i.id = di.interest_id`+
		strings.Replace(where, "document_id", "di.document_id", 1)+` ORDER BY i.id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var in domain.KnowledgeInterest
		if err := rows.Scan(&id, &in.Kind, &in.Value, &in.SpaceKey, &in.Origin, &in.Title, &in.ProjectID); err != nil {
			rows.Close()
			return err
		}
		links[id] = append(links[id], in)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range docs {
		d := &docs[i]
		d.Blocks = counts[d.ID]
		if ch := chars[d.ID]; ch > 0 {
			d.Tokens = max(1, (ch+3)/4)
		} else if len(d.Body) > 0 {
			d.Tokens = max(1, (len(d.Body)+3)/4)
		}
		if len(cardLinks[d.ID]) > 0 {
			d.Cards = cardLinks[d.ID]
		}
		ls := links[d.ID]
		isDirect := d.Origin == domain.OriginNative || d.Origin == domain.OriginFile ||
			d.Origin == domain.OriginRepoFolder || d.Origin == domain.OriginWebClip || d.Origin == domain.OriginCockpitCard
		d.Global = (len(ls) == 0 && d.Origin == "busca") || (isDirect && d.ProjectID == nil)
		if isDirect {
			if d.ProjectID != nil && !slices.Contains(d.ProjectIDs, *d.ProjectID) {
				d.ProjectIDs = append(d.ProjectIDs, *d.ProjectID)
			}
			label := directOriginLabel(d.Origin, d.OriginRef)
			if label != "" && !slices.Contains(d.Origins, label) {
				d.Origins = append(d.Origins, label)
			}
		}
		for _, in := range ls {
			if o := interestOrigin(in); !slices.Contains(d.Origins, o) {
				d.Origins = append(d.Origins, o)
			}
			if in.ProjectID == nil {
				d.Global = true
			} else if !slices.Contains(d.ProjectIDs, *in.ProjectID) {
				d.ProjectIDs = append(d.ProjectIDs, *in.ProjectID)
			}
		}
		slices.Sort(d.ProjectIDs)
	}
	return nil
}

// ListDocuments lista a curadoria por título. Term busca no título
// (normalizado). O resultado nunca é nil.
func (s *Store) ListDocuments(f DocFilter) ([]domain.KnowledgeDocument, error) {
	var conds []string
	var args []any
	if f.Status != "" {
		conds = append(conds, "d.status = ?")
		args = append(args, f.Status)
	}
	if !f.AllScopes {
		cond, scopeArgs := docScopeCond(f.ProjectIDs)
		conds = append(conds, cond)
		args = append(args, scopeArgs...)
	}
	q := `SELECT ` + docCols + ` FROM knowledge_documents d`
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, " AND ")
	}
	rows, err := s.DB.Query(q+` ORDER BY d.title COLLATE NOCASE, d.id`, args...)
	if err != nil {
		return nil, err
	}
	term := memory.Normalize(f.Term)
	out := []domain.KnowledgeDocument{}
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if term != "" && !strings.Contains(memory.Normalize(d.Title), term) {
			continue
		}
		out = append(out, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, decorateDocs(s.DB, out, 0)
}

// kBlockCols são as colunas de um bloco com o endereço do documento (b e d).
const kBlockCols = `b.id, b.document_id, b.section_n, b.section_path, b.section_anchor, b.ordinal, b.text, b.hash, b.archived,
	d.title, d.space_key, d.url, d.status, d.review_reason, d.version`

func scanKBlock(sc interface{ Scan(...any) error }) (domain.KnowledgeBlock, error) {
	var b domain.KnowledgeBlock
	err := sc.Scan(&b.ID, &b.DocumentID, &b.SectionN, &b.SectionPath, &b.SectionAnchor, &b.Ordinal, &b.Text, &b.Hash,
		&b.Archived, &b.DocTitle, &b.SpaceKey, &b.URL, &b.DocStatus, &b.ReviewReason, &b.Version)
	return b, err
}

// GetDocument lê a página, os blocos atuais em ordem e os da versão pendente
// (sem id), quando há uma em revisão, com doc.ChangePct comparando essa
// versão à referência. As listas nunca são nil.
func (s *Store) GetDocument(id int64) (doc domain.KnowledgeDocument, current, pending []domain.KnowledgeBlock, err error) {
	doc, err = getDocTx(s.DB, id)
	if err != nil {
		return doc, nil, nil, err
	}
	docs := []domain.KnowledgeDocument{doc}
	if err := decorateDocs(s.DB, docs, id); err != nil {
		return doc, nil, nil, err
	}
	doc = docs[0]
	rows, err := s.DB.Query(`SELECT `+kBlockCols+` FROM knowledge_blocks b JOIN knowledge_documents d ON d.id = b.document_id
		WHERE b.document_id = ? ORDER BY b.section_n, b.ordinal`, id)
	if err != nil {
		return doc, nil, nil, err
	}
	defer rows.Close()
	current = []domain.KnowledgeBlock{}
	for rows.Next() {
		b, err := scanKBlock(rows)
		if err != nil {
			return doc, nil, nil, err
		}
		current = append(current, b)
	}
	if err := rows.Err(); err != nil {
		return doc, nil, nil, err
	}
	refTitle, ref, pv, err := docReview(s.DB, id)
	if err != nil {
		return doc, nil, nil, err
	}
	pending = []domain.KnowledgeBlock{}
	if pv != nil {
		_, doc.ChangePct = blocks.ChangedALot(refTitle, ref, pv.Title, pv.Blocks)
		for _, b := range pv.Blocks {
			pending = append(pending, domain.KnowledgeBlock{
				DocumentID: id, SectionN: b.SectionN, SectionPath: b.SectionPath, SectionAnchor: b.SectionAnchor,
				Ordinal: b.Ordinal, Text: b.Text, Hash: b.Hash, DocTitle: pv.Title, SpaceKey: pv.SpaceKey, URL: pv.URL,
				DocStatus: doc.Status, ReviewReason: doc.ReviewReason, Version: pv.Version,
			})
		}
	}
	return doc, current, pending, nil
}

// KnowledgeScope devolve os projetos cujo item a sessão do projeto vê: o
// próprio e a raiz da família, sem repetir. nil dá nil (só os globais); quem
// quer tudo usa DocFilter.AllScopes, nunca nil.
func (s *Store) KnowledgeScope(projectID *int64) ([]int64, error) {
	if projectID == nil {
		return nil, nil
	}
	p, err := getProjectTx(s.DB, *projectID)
	if err != nil {
		return nil, err
	}
	out := []int64{p.ID}
	if root := RootID(p); root != p.ID {
		out = append(out, root)
	}
	return out, nil
}

// KnowledgeCounts conta as páginas da curadoria (todas menos as recusadas) e
// as que estão para revisar.
func (s *Store) KnowledgeCounts() (pages, toReview int, err error) {
	err = s.DB.QueryRow(`SELECT COALESCE(SUM(status <> 'recusado'), 0), COALESCE(SUM(status = 'para_revisar'), 0)
		FROM knowledge_documents`).Scan(&pages, &toReview)
	return pages, toReview, err
}

// WipeKnowledge apaga a curadoria inteira: o FTS (que não sai por cascata),
// as fontes (itens, documentos, ligações e blocos vão em cascata) e os
// registros de varreduras e perguntas. A conexão (knowledge_connection) fica,
// porque o arquivo de login não é apagado.
func (s *Store) WipeKnowledge() error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM knowledge_fts`,
		`DELETE FROM knowledge_sources`,
		`DELETE FROM knowledge_sweeps`,
		`DELETE FROM knowledge_asks`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}
