package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
)

func directOriginLabel(origin, ref string) string {
	switch origin {
	case domain.OriginNative:
		return "Escrito aqui"
	case domain.OriginFile:
		if ref != "" {
			return "Arquivo · " + ref
		}
		return "Arquivo importado"
	case domain.OriginRepoFolder:
		if ref != "" {
			return "Repositório · " + ref
		}
		return "Repositório · Git"
	case domain.OriginWebClip:
		return "Link Web"
	case domain.OriginCockpitCard:
		if ref != "" {
			return "Cockpit · " + ref
		}
		return "Cockpit"
	default:
		return ""
	}
}

func validDocKind(k string) string {
	switch k {
	case domain.DocKindADR, domain.DocKindReuniao, domain.DocKindSpec, domain.DocKindRegra,
		domain.DocKindExterno, domain.DocKindCard, domain.DocKindNota:
		return k
	default:
		return domain.DocKindNota
	}
}

func validVisibility(v string) string {
	switch v {
	case domain.VisAuto, domain.VisRAG, domain.VisHuman:
		return v
	default:
		return domain.VisRAG
	}
}

func validSyncScope(sc string) string {
	switch sc {
	case "local", "git_repo", "team":
		return sc
	default:
		return "local"
	}
}

func cleanStringList(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func randomExternalID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func encodeDocMeta(m docMeta) string {
	m.Tags = cleanStringList(m.Tags)
	m.Participants = cleanStringList(m.Participants)
	m.Decisions = cleanStringList(m.Decisions)
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// EnsureSource devolve o id da fonte (kind, site), criando-a se não existir.
func (s *Store) EnsureSource(kind, site string, now time.Time) (int64, error) {
	kind = strings.TrimSpace(kind)
	site = strings.TrimSpace(site)
	if kind == "" || site == "" {
		return 0, knowledgeErr("fonte precisa de tipo e identificador")
	}
	if _, err := s.DB.Exec(`INSERT INTO knowledge_sources(kind, site, created_at) VALUES (?, ?, ?)
		ON CONFLICT(kind, site) DO NOTHING`, kind, site, fmtTime(now)); err != nil {
		return 0, err
	}
	var id int64
	err := s.DB.QueryRow(`SELECT id FROM knowledge_sources WHERE kind = ? AND site = ?`, kind, site).Scan(&id)
	return id, err
}

// NativeDocInput cria um documento direto no Second Brain 2.0 (nota nativa,
// ADR, transcrição importada, pasta de repo ou link web).
type NativeDocInput struct {
	SourceKind      string // native, file, repo_folder, web_clip, cockpit_card
	SourceSite      string // ex.: "local", "repo:3", "files"
	ExternalID      string // vazio = gerado automaticamente
	Title           string
	URL             string
	DocKind         string // adr, reuniao, spec, regra, externo, card, nota
	AgentVisibility string // auto, rag, human
	PathGlob        string
	SyncScope       string // local, git_repo, team
	ProjectID       *int64
	Summary         string
	Body            string
	OriginRef       string
	Status          string // verificado (padrão) ou para_revisar (inbox)
	ReviewReason    string // "", importado, conflito, destilado
	Tags            []string
	Participants    []string
	Decisions       []string
	StaleNote       string
	FilePath        string
	LinkToDocIDs    []int64
	LinkToCards     []string
	Blocks          []blocks.Block
	Truncated       bool
}

// CreateKnowledgeDocument cria um documento multi-fonte, indexa seus blocos no
// FTS5 e registra as ligações iniciais do grafo.
func (s *Store) CreateKnowledgeDocument(in NativeDocInput, now time.Time) (domain.KnowledgeDocument, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return domain.KnowledgeDocument{}, knowledgeErr("o documento precisa de um título")
	}
	if in.SourceKind == "" {
		in.SourceKind = domain.OriginNative
	}
	if in.SourceSite == "" {
		in.SourceSite = in.SourceKind
	}
	if in.ExternalID == "" {
		in.ExternalID = randomExternalID(in.SourceKind)
	}
	in.DocKind = validDocKind(in.DocKind)
	in.AgentVisibility = validVisibility(in.AgentVisibility)
	in.SyncScope = validSyncScope(in.SyncScope)
	if in.Status == "" {
		in.Status = domain.DocVerificado
	}
	if in.Status == domain.DocParaRevisar && in.ReviewReason == "" {
		in.ReviewReason = domain.ReviewImportado
	}
	if in.URL == "" {
		in.URL = "cockpit://knowledge/" + in.ExternalID
	}

	sourceID, err := s.EnsureSource(in.SourceKind, in.SourceSite, now)
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	defer tx.Rollback()

	if in.ProjectID != nil {
		if _, err := getProjectTx(tx, *in.ProjectID); errors.Is(err, ErrNotFound) {
			return domain.KnowledgeDocument{}, knowledgeErr("projeto não encontrado")
		} else if err != nil {
			return domain.KnowledgeDocument{}, err
		}
	}

	ts := fmtTime(now)
	metaJSON := encodeDocMeta(docMeta{
		Tags:         in.Tags,
		Participants: in.Participants,
		Decisions:    in.Decisions,
		StaleNote:    strings.TrimSpace(in.StaleNote),
		FilePath:     strings.TrimSpace(in.FilePath),
	})
	refs, err := json.Marshal(blocks.Refs(in.Blocks))
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}

	res, err := tx.Exec(`INSERT INTO knowledge_documents(
		source_id, external_id, title, space_key, url, version, modified_at, status, review_reason, origin,
		ref_version, ref_title, ref_hashes, truncated, fetched_at, created_at,
		doc_kind, agent_visibility, path_glob, sync_scope, project_id, summary, body, origin_ref, metadata_json
	) VALUES (?, ?, ?, '', ?, 1, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sourceID, in.ExternalID, in.Title, in.URL, ts, in.Status, in.ReviewReason, in.SourceKind,
		in.Title, string(refs), in.Truncated, ts, ts,
		in.DocKind, in.AgentVisibility, strings.TrimSpace(in.PathGlob), in.SyncScope, in.ProjectID,
		strings.TrimSpace(in.Summary), in.Body, strings.TrimSpace(in.OriginRef), metaJSON,
	)
	if err != nil {
		return domain.KnowledgeDocument{}, fmt.Errorf("criar documento: %w", err)
	}
	docID, err := res.LastInsertId()
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	if err := replaceBlocksTx(tx, docID, in.Title, in.Blocks, nil, now); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	for _, targetID := range in.LinkToDocIDs {
		if targetID <= 0 || targetID == docID {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO knowledge_links(from_doc_id, to_doc_id, to_card_key, kind, created_at)
			SELECT ?, ?, '', 'relates_to', ? WHERE EXISTS (SELECT 1 FROM knowledge_documents WHERE id = ?)`,
			docID, targetID, ts, targetID); err != nil {
			return domain.KnowledgeDocument{}, err
		}
	}
	for _, key := range cleanStringList(in.LinkToCards) {
		if _, err := tx.Exec(`INSERT INTO knowledge_links(from_doc_id, to_doc_id, to_card_key, kind, created_at)
			VALUES (?, NULL, ?, 'linked_card', ?)`, docID, strings.ToUpper(key), ts); err != nil {
			return domain.KnowledgeDocument{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	doc, _, _, err := s.GetDocument(docID)
	return doc, err
}

// UpsertRepoDocument grava ou atualiza um documento vindo de uma pasta
// monitorada do repositório Git. Documentos novos entram direto Verificados.
func (s *Store) UpsertRepoDocument(in NativeDocInput, now time.Time) (int64, bool, error) {
	in.SourceKind = domain.OriginRepoFolder
	if in.SourceSite == "" {
		in.SourceSite = "repo_folder"
	}
	sourceID, err := s.EnsureSource(in.SourceKind, in.SourceSite, now)
	if err != nil {
		return 0, false, err
	}
	var existingID int64
	var existingVer int
	err = s.DB.QueryRow(`SELECT id, version FROM knowledge_documents WHERE source_id = ? AND external_id = ?`,
		sourceID, in.ExternalID).Scan(&existingID, &existingVer)
	if errors.Is(err, sql.ErrNoRows) {
		doc, err := s.CreateKnowledgeDocument(in, now)
		return doc.ID, true, err
	}
	if err != nil {
		return 0, false, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	cur, err := currentBlocksTx(tx, existingID)
	if err != nil {
		return 0, false, err
	}
	if err := replaceBlocksTx(tx, existingID, in.Title, in.Blocks, blocks.MatchIDs(cur, in.Blocks), now); err != nil {
		return 0, false, err
	}
	ts := fmtTime(now)
	metaJSON := encodeDocMeta(docMeta{
		Tags:      in.Tags,
		Decisions: in.Decisions,
		StaleNote: in.StaleNote,
		FilePath:  in.FilePath,
	})
	if _, err := tx.Exec(`UPDATE knowledge_documents SET
		title = ?, version = ?, modified_at = ?, fetched_at = ?, doc_kind = ?,
		summary = CASE WHEN ? <> '' THEN ? ELSE summary END,
		body = ?, origin_ref = ?, metadata_json = ?, truncated = ?
		WHERE id = ?`,
		in.Title, existingVer+1, ts, ts, validDocKind(in.DocKind),
		strings.TrimSpace(in.Summary), strings.TrimSpace(in.Summary),
		in.Body, strings.TrimSpace(in.OriginRef), metaJSON, in.Truncated, existingID,
	); err != nil {
		return 0, false, err
	}
	return existingID, false, tx.Commit()
}

// PruneRepoFolderDocs apaga documentos de uma pasta monitorada cujos arquivos
// saíram do disco.
func (s *Store) PruneRepoFolderDocs(sourceSite string, keepExternalIDs []string) (int, error) {
	var sourceID int64
	err := s.DB.QueryRow(`SELECT id FROM knowledge_sources WHERE kind = ? AND site = ?`, domain.OriginRepoFolder, sourceSite).Scan(&sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	keep := make(map[string]bool, len(keepExternalIDs))
	for _, k := range keepExternalIDs {
		keep[k] = true
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, external_id FROM knowledge_documents WHERE source_id = ?`, sourceID)
	if err != nil {
		return 0, err
	}
	var drop []int64
	for rows.Next() {
		var id int64
		var ext string
		if err := rows.Scan(&id, &ext); err != nil {
			rows.Close()
			return 0, err
		}
		if !keep[ext] {
			drop = append(drop, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range drop {
		if err := deleteDocTx(tx, id); err != nil {
			return 0, err
		}
	}
	return len(drop), tx.Commit()
}

// KnowledgeDocPatch atualiza campos de um documento do Second Brain 2.0.
type KnowledgeDocPatch struct {
	Title           *string
	DocKind         *string
	AgentVisibility *string
	PathGlob        *string
	ProjectID       *int64
	ClearProject    bool
	Summary         *string
	Body            *string
	Tags            []string
	SetTags         bool
	Participants    []string
	SetParticipants bool
	Decisions       []string
	SetDecisions    bool
	StaleNote       *string
	LinkToDocIDs    []int64
	SupersedeDocID  *int64
	Blocks          []blocks.Block // quando Body muda, os blocos recalculados
	Truncated       bool
}

// UpdateKnowledgeDocument aplica edições num documento e reindexa blocos/FTS5
// quando o conteúdo ou título muda.
func (s *Store) UpdateKnowledgeDocument(id int64, p KnowledgeDocPatch, now time.Time) (domain.KnowledgeDocument, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	defer tx.Rollback()
	d, err := getDocTx(tx, id)
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}

	title := d.Title
	if p.Title != nil {
		title = strings.TrimSpace(*p.Title)
		if title == "" {
			return domain.KnowledgeDocument{}, knowledgeErr("o documento precisa de um título")
		}
	}
	kind := d.DocKind
	if p.DocKind != nil {
		kind = validDocKind(*p.DocKind)
	}
	vis := d.AgentVisibility
	if p.AgentVisibility != nil {
		vis = validVisibility(*p.AgentVisibility)
	}
	pathGlob := d.PathGlob
	if p.PathGlob != nil {
		pathGlob = strings.TrimSpace(*p.PathGlob)
	}
	projID := d.ProjectID
	if p.ClearProject {
		projID = nil
	} else if p.ProjectID != nil {
		if _, err := getProjectTx(tx, *p.ProjectID); errors.Is(err, ErrNotFound) {
			return domain.KnowledgeDocument{}, knowledgeErr("projeto não encontrado")
		} else if err != nil {
			return domain.KnowledgeDocument{}, err
		}
		v := *p.ProjectID
		projID = &v
	}
	summary := d.Summary
	if p.Summary != nil {
		summary = strings.TrimSpace(*p.Summary)
	}
	body := d.Body
	bodyChanged := false
	if p.Body != nil {
		body = *p.Body
		bodyChanged = true
	}

	var curMeta docMeta
	var rawMeta string
	if err := tx.QueryRow(`SELECT metadata_json FROM knowledge_documents WHERE id = ?`, id).Scan(&rawMeta); err == nil && rawMeta != "" {
		_ = json.Unmarshal([]byte(rawMeta), &curMeta)
	}
	if p.SetTags {
		curMeta.Tags = p.Tags
	}
	if p.SetParticipants {
		curMeta.Participants = p.Participants
	}
	if p.SetDecisions {
		curMeta.Decisions = p.Decisions
	}
	if p.StaleNote != nil {
		curMeta.StaleNote = strings.TrimSpace(*p.StaleNote)
	}

	ts := fmtTime(now)
	if _, err := tx.Exec(`UPDATE knowledge_documents SET
		title = ?, doc_kind = ?, agent_visibility = ?, path_glob = ?, project_id = ?,
		summary = ?, body = ?, metadata_json = ?, modified_at = ?, version = version + 1
		WHERE id = ?`,
		title, kind, vis, pathGlob, projID, summary, body, encodeDocMeta(curMeta), ts, id,
	); err != nil {
		return domain.KnowledgeDocument{}, err
	}

	if bodyChanged {
		cur, err := currentBlocksTx(tx, id)
		if err != nil {
			return domain.KnowledgeDocument{}, err
		}
		if err := replaceBlocksTx(tx, id, title, p.Blocks, blocks.MatchIDs(cur, p.Blocks), now); err != nil {
			return domain.KnowledgeDocument{}, err
		}
	} else if title != d.Title {
		// Atualiza o título no FTS5 mantendo os mesmos blocos.
		if _, err := tx.Exec(`DELETE FROM knowledge_fts WHERE rowid IN (SELECT id FROM knowledge_blocks WHERE document_id = ?)`, id); err != nil {
			return domain.KnowledgeDocument{}, err
		}
		if _, err := tx.Exec(`INSERT INTO knowledge_fts(rowid, title, section, text)
			SELECT id, ?, section_path, text FROM knowledge_blocks WHERE document_id = ?`, title, id); err != nil {
			return domain.KnowledgeDocument{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	doc, _, _, err := s.GetDocument(id)
	return doc, err
}

// ApproveInboxDocument aprova um item em revisão do Inbox (importado, destilado
// ou conflito), aplicando edições de metadados, auto-conexões, eventual
// substituição de ADR anterior (supersedes) e movendo o status para verificado.
func (s *Store) ApproveInboxDocument(id int64, p KnowledgeDocPatch, now time.Time) (domain.KnowledgeDocument, error) {
	if _, err := s.UpdateKnowledgeDocument(id, p, now); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	defer tx.Rollback()
	d, err := getDocTx(tx, id)
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	cur, err := currentBlocksTx(tx, id)
	if err != nil {
		return domain.KnowledgeDocument{}, err
	}
	if err := setRefTx(tx, id, d.Version, d.Title, refsOfCurrent(cur)); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	if err := setStateTx(tx, id, domain.DocVerificado, ""); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	ts := fmtTime(now)
	// Aplica auto-conexões escolhidas (ou todas as sugeridas se LinkToDocIDs não foi filtrado).
	linkIDs := p.LinkToDocIDs
	if len(linkIDs) == 0 && len(d.AutoLinks) > 0 {
		for _, al := range d.AutoLinks {
			linkIDs = append(linkIDs, al.DocID)
		}
	}
	for _, tid := range linkIDs {
		if tid <= 0 || tid == id {
			continue
		}
		_, _ = tx.Exec(`INSERT INTO knowledge_links(from_doc_id, to_doc_id, to_card_key, kind, created_at)
			SELECT ?, ?, '', 'relates_to', ? WHERE EXISTS (SELECT 1 FROM knowledge_documents WHERE id = ?)
			AND NOT EXISTS (SELECT 1 FROM knowledge_links WHERE (from_doc_id = ? AND to_doc_id = ?) OR (from_doc_id = ? AND to_doc_id = ?))`,
			id, tid, ts, tid, id, tid, tid, id)
	}
	// Se houver conflito confirmado, cria aresta supersedes e marca o anterior como substituído.
	if p.SupersedeDocID != nil && *p.SupersedeDocID > 0 && *p.SupersedeDocID != id {
		supID := *p.SupersedeDocID
		_, _ = tx.Exec(`INSERT INTO knowledge_links(from_doc_id, to_doc_id, to_card_key, kind, created_at)
			SELECT ?, ?, '', 'supersedes', ? WHERE EXISTS (SELECT 1 FROM knowledge_documents WHERE id = ?)`,
			id, supID, ts, supID)
		var oldMetaRaw string
		if err := tx.QueryRow(`SELECT metadata_json FROM knowledge_documents WHERE id = ?`, supID).Scan(&oldMetaRaw); err == nil {
			var om docMeta
			_ = json.Unmarshal([]byte(oldMetaRaw), &om)
			om.StaleNote = "Substituído por: " + d.Title
			_, _ = tx.Exec(`UPDATE knowledge_documents SET metadata_json = ? WHERE id = ?`, encodeDocMeta(om), supID)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.KnowledgeDocument{}, err
	}
	doc, _, _, err := s.GetDocument(id)
	return doc, err
}

// DetectInboxInsights cruza um documento recém-chegado no Inbox contra os
// documentos ativos do mesmo escopo via FTS5, preenchendo auto_links (até 3)
// e um eventual alerta de contradição (conflict) com ADR/Spec existente.
func (s *Store) DetectInboxInsights(docID int64) error {
	d, _, _, err := s.GetDocument(docID)
	if err != nil {
		return err
	}
	queryText := d.Title + " " + d.Summary
	fts := blocks.FTSQuery(queryText)
	if fts == "" {
		return nil
	}
	var scope []int64
	allScopes := true
	if d.ProjectID != nil {
		allScopes = false
		scope, _ = s.KnowledgeScope(d.ProjectID)
	}
	hits, err := s.SearchKnowledge(KnowledgeQuery{FTS: fts, AllScopes: allScopes, ProjectIDs: scope, Limit: 10, PerDoc: 1})
	if err != nil || len(hits) == 0 {
		return err
	}

	var autoLinks []domain.KnowledgeAutoLink
	var conflict *domain.KnowledgeConflict
	low := strings.ToLower(d.Title + " " + d.Summary + " " + d.Body)
	hasChangeIntent := strings.Contains(low, "em vez de") || strings.Contains(low, "substitu") ||
		strings.Contains(low, "trocar") || strings.Contains(low, "somente") ||
		strings.Contains(low, "deixa de") || strings.Contains(low, "migrar") || strings.Contains(low, "mudou")

	seen := map[int64]bool{docID: true}
	for _, h := range hits {
		if seen[h.DocumentID] {
			continue
		}
		seen[h.DocumentID] = true
		if len(autoLinks) < 3 {
			autoLinks = append(autoLinks, domain.KnowledgeAutoLink{DocID: h.DocumentID, Title: h.DocTitle})
		}
		if conflict == nil && hasChangeIntent {
			target, err := getDocTx(s.DB, h.DocumentID)
			if err == nil && (target.DocKind == domain.DocKindADR || target.DocKind == domain.DocKindSpec || target.DocKind == domain.DocKindExterno) {
				conflict = &domain.KnowledgeConflict{
					DocID:  target.ID,
					Title:  target.Title,
					Detail: "Este item sugere mudança ou substituição em tema já documentado em \"" + target.Title + "\".",
				}
			}
		}
	}
	if len(autoLinks) == 0 && conflict == nil {
		return nil
	}
	var rawMeta string
	if err := s.DB.QueryRow(`SELECT metadata_json FROM knowledge_documents WHERE id = ?`, docID).Scan(&rawMeta); err != nil {
		return err
	}
	var m docMeta
	_ = json.Unmarshal([]byte(rawMeta), &m)
	m.AutoLinks = autoLinks
	m.Conflict = conflict
	_, err = s.DB.Exec(`UPDATE knowledge_documents SET metadata_json = ? WHERE id = ?`, encodeDocMeta(m), docID)
	return err
}

// DistillCardToInbox destila decisões de um card concluído (ou promovido
// manualmente) em uma entrada pronta para triagem no Inbox. Idempotente por
// external_id = "card:<KEY>": se já existe, devolve sem duplicar.
func (s *Store) DistillCardToInbox(card domain.Card, force bool, now time.Time) (*domain.KnowledgeDocument, error) {
	rows, err := s.DB.Query(`SELECT what, why FROM decisions WHERE card_id = ? ORDER BY id`, card.ID)
	if err != nil {
		return nil, err
	}
	var decs []string
	var decLines []string
	for rows.Next() {
		var what, why string
		if err := rows.Scan(&what, &why); err != nil {
			rows.Close()
			return nil, err
		}
		decs = append(decs, what)
		if strings.TrimSpace(why) != "" {
			decLines = append(decLines, fmt.Sprintf("- **%s** — %s", what, why))
		} else {
			decLines = append(decLines, fmt.Sprintf("- **%s**", what))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !force && len(decs) == 0 {
		return nil, nil
	}

	extID := "card:" + strings.ToUpper(card.Key)
	var existingID int64
	if err := s.DB.QueryRow(`SELECT id FROM knowledge_documents WHERE origin = ? AND external_id = ?`,
		domain.OriginCockpitCard, extID).Scan(&existingID); err == nil {
		d, _, _, err := s.GetDocument(existingID)
		return &d, err
	}

	var md strings.Builder
	fmt.Fprintf(&md, "# %s · %s\n\n", card.Key, card.Title)
	if strings.TrimSpace(card.Goal) != "" {
		fmt.Fprintf(&md, "## Objetivo\n%s\n\n", strings.TrimSpace(card.Goal))
	}
	if len(decLines) > 0 {
		md.WriteString("## Decisões registradas\n")
		md.WriteString(strings.Join(decLines, "\n"))
		md.WriteString("\n\n")
	}
	if strings.TrimSpace(card.WhereStopped) != "" {
		fmt.Fprintf(&md, "## Síntese final\n%s\n", strings.TrimSpace(card.WhereStopped))
	}
	body := strings.TrimSpace(md.String())
	bs, trunc := blocks.SplitMarkdown(body)
	summary := strings.TrimSpace(card.Goal)
	if summary == "" && len(decs) > 0 {
		summary = strings.Join(decs, "; ")
	}
	if len(summary) > 300 {
		summary = strings.TrimSpace(summary[:297]) + "…"
	}
	var pid *int64
	if card.ProjectID > 0 {
		v := card.ProjectID
		pid = &v
	}
	doc, err := s.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginCockpitCard,
		SourceSite:      "cockpit_card",
		ExternalID:      extID,
		Title:           fmt.Sprintf("Decisões %s · %s", card.Key, card.Title),
		DocKind:         domain.DocKindCard,
		AgentVisibility: domain.VisRAG,
		ProjectID:       pid,
		Summary:         summary,
		Body:            body,
		OriginRef:       "card " + card.Key,
		Status:          domain.DocParaRevisar,
		ReviewReason:    domain.ReviewDestilado,
		Tags:            []string{"card", "decisao"},
		Decisions:       decs,
		LinkToCards:     []string{card.Key},
		Blocks:          bs,
		Truncated:       trunc,
	}, now)
	if err != nil {
		return nil, err
	}
	_ = s.DetectInboxInsights(doc.ID)
	full, _, _, err := s.GetDocument(doc.ID)
	return &full, err
}

// MatchPathGlob confere se relPath casa com o padrão glob (suporta "dir/**",
// "dir/*", "*.ext" e path.Match padrão).
func MatchPathGlob(pattern, relPath string) bool {
	pattern = strings.Trim(strings.ReplaceAll(strings.TrimSpace(pattern), `\`, "/"), "/")
	relPath = strings.Trim(strings.ReplaceAll(strings.TrimSpace(relPath), `\`, "/"), "/")
	if pattern == "" || pattern == "*" || pattern == "**" {
		return true
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		return relPath == prefix || strings.HasPrefix(relPath, prefix+"/")
	}
	if ok, _ := path.Match(pattern, relPath); ok {
		return true
	}
	if ok, _ := path.Match(pattern, path.Base(relPath)); ok {
		return true
	}
	return false
}

// MatchingAutoRules devolve documentos Verificados com agent_visibility='auto'
// no escopo do projeto que se aplicam aos caminhos ativos (path_glob vazio
// sempre entra; com path_glob só entra quando algum caminho em relPaths casa).
func (s *Store) MatchingAutoRules(projectIDs []int64, relPaths []string) ([]domain.KnowledgeDocument, error) {
	docs, err := s.ListDocuments(DocFilter{Status: domain.DocVerificado, ProjectIDs: projectIDs})
	if err != nil {
		return nil, err
	}
	var out []domain.KnowledgeDocument
	for _, d := range docs {
		if d.AgentVisibility != domain.VisAuto {
			continue
		}
		if strings.TrimSpace(d.PathGlob) == "" {
			out = append(out, d)
			continue
		}
		for _, rp := range relPaths {
			if MatchPathGlob(d.PathGlob, rp) {
				out = append(out, d)
				break
			}
		}
	}
	return out, nil
}

// DeleteKnowledgeDocument apaga o documento, blocos e FTS5.
func (s *Store) DeleteKnowledgeDocument(id int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := getDocTx(tx, id); err != nil {
		return err
	}
	if err := deleteDocTx(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Ligações do Grafo -------------------------------------------------------

// AddKnowledgeLink cria uma ligação entre dois documentos ou entre um documento e um card.
func (s *Store) AddKnowledgeLink(fromDocID int64, toDocID *int64, toCardKey, kind string, now time.Time) (domain.KnowledgeLink, error) {
	if fromDocID <= 0 {
		return domain.KnowledgeLink{}, knowledgeErr("documento de origem inválido")
	}
	toCardKey = strings.ToUpper(strings.TrimSpace(toCardKey))
	if (toDocID == nil && toCardKey == "") || (toDocID != nil && toCardKey != "") {
		return domain.KnowledgeLink{}, knowledgeErr("informe to_doc_id ou to_card_key")
	}
	if toDocID != nil && *toDocID == fromDocID {
		return domain.KnowledgeLink{}, knowledgeErr("um documento não pode ligar a si mesmo")
	}
	if kind == "" {
		if toCardKey != "" {
			kind = "linked_card"
		} else {
			kind = "relates_to"
		}
	}
	if kind != "relates_to" && kind != "supersedes" && kind != "linked_card" {
		return domain.KnowledgeLink{}, knowledgeErr("tipo de ligação desconhecido")
	}
	if _, err := getDocTx(s.DB, fromDocID); err != nil {
		return domain.KnowledgeLink{}, err
	}
	if toDocID != nil {
		if _, err := getDocTx(s.DB, *toDocID); err != nil {
			return domain.KnowledgeLink{}, err
		}
	}
	res, err := s.DB.Exec(`INSERT INTO knowledge_links(from_doc_id, to_doc_id, to_card_key, kind, created_at) VALUES (?, ?, ?, ?, ?)`,
		fromDocID, toDocID, toCardKey, kind, fmtTime(now))
	if err != nil {
		return domain.KnowledgeLink{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.KnowledgeLink{}, err
	}
	return domain.KnowledgeLink{ID: id, FromDocID: fromDocID, ToDocID: toDocID, ToCardKey: toCardKey, Kind: kind, CreatedAt: now}, nil
}

// DeleteKnowledgeLink remove uma ligação do grafo.
func (s *Store) DeleteKnowledgeLink(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM knowledge_links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// --- Pastas de Repositório ---------------------------------------------------

func scanRepoFolder(sc interface{ Scan(...any) error }) (domain.KnowledgeRepoFolder, error) {
	var f domain.KnowledgeRepoFolder
	var enabled int
	var lastSynced sql.NullString
	var created string
	if err := sc.Scan(&f.ID, &f.ProjectID, &f.ProjectName, &f.RelPath, &enabled, &f.DocCount, &lastSynced, &f.LastError, &created); err != nil {
		return f, err
	}
	f.Enabled = enabled != 0
	var err error
	if f.LastSyncedAt, err = parseNullTime(lastSynced); err != nil {
		return f, err
	}
	f.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return f, err
}

// ListRepoFolders lista as pastas monitoradas, opcionalmente filtradas por projeto.
func (s *Store) ListRepoFolders(projectID *int64) ([]domain.KnowledgeRepoFolder, error) {
	q := `SELECT f.id, f.project_id, p.name, f.rel_path, f.enabled, f.doc_count, f.last_synced_at, f.last_error, f.created_at
		FROM knowledge_repo_folders f JOIN projects p ON p.id = f.project_id`
	var args []any
	if projectID != nil {
		q += ` WHERE f.project_id = ?`
		args = append(args, *projectID)
	}
	rows, err := s.DB.Query(q+` ORDER BY p.name COLLATE NOCASE, f.rel_path`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeRepoFolder{}
	for rows.Next() {
		f, err := scanRepoFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ProjectByID devolve um projeto pelo id; ErrNotFound se não existe.
func (s *Store) ProjectByID(id int64) (domain.Project, error) {
	return getProjectTx(s.DB, id)
}

// GetRepoFolder lê uma pasta monitorada por id.
func (s *Store) GetRepoFolder(id int64) (domain.KnowledgeRepoFolder, error) {
	f, err := scanRepoFolder(s.DB.QueryRow(`SELECT f.id, f.project_id, p.name, f.rel_path, f.enabled, f.doc_count, f.last_synced_at, f.last_error, f.created_at
		FROM knowledge_repo_folders f JOIN projects p ON p.id = f.project_id WHERE f.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// AddRepoFolder cadastra uma pasta relativa de um projeto para sincronização.
func (s *Store) AddRepoFolder(projectID int64, relPath string, now time.Time) (domain.KnowledgeRepoFolder, error) {
	relPath = strings.Trim(strings.TrimSpace(strings.ReplaceAll(relPath, `\`, "/")), "/")
	if relPath == "" || strings.Contains(relPath, "..") {
		return domain.KnowledgeRepoFolder{}, knowledgeErr("caminho relativo de pasta inválido")
	}
	if _, err := getProjectTx(s.DB, projectID); errors.Is(err, ErrNotFound) {
		return domain.KnowledgeRepoFolder{}, knowledgeErr("projeto não encontrado")
	} else if err != nil {
		return domain.KnowledgeRepoFolder{}, err
	}
	res, err := s.DB.Exec(`INSERT INTO knowledge_repo_folders(project_id, rel_path, enabled, created_at) VALUES (?, ?, 1, ?)`,
		projectID, relPath, fmtTime(now))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return domain.KnowledgeRepoFolder{}, ErrInterestExists
		}
		return domain.KnowledgeRepoFolder{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.KnowledgeRepoFolder{}, err
	}
	return s.GetRepoFolder(id)
}

// DeleteRepoFolder remove uma pasta monitorada e os documentos sincronizados por ela.
func (s *Store) DeleteRepoFolder(id int64) error {
	f, err := s.GetRepoFolder(id)
	if err != nil {
		return err
	}
	site := fmt.Sprintf("repo:%d:%s", f.ProjectID, f.RelPath)
	if _, err := s.PruneRepoFolderDocs(site, nil); err != nil {
		return err
	}
	_, _ = s.DB.Exec(`DELETE FROM knowledge_sources WHERE kind = ? AND site = ?`, domain.OriginRepoFolder, site)
	res, err := s.DB.Exec(`DELETE FROM knowledge_repo_folders WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// SetRepoFolderStats atualiza contagem e data da última sincronização da pasta.
func (s *Store) SetRepoFolderStats(id int64, docCount int, syncedAt time.Time, lastErr string) error {
	res, err := s.DB.Exec(`UPDATE knowledge_repo_folders SET doc_count = ?, last_synced_at = ?, last_error = ? WHERE id = ?`,
		docCount, fmtTime(syncedAt), lastErr, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// --- Grafo de Conhecimento & Briefing ----------------------------------------

// GetKnowledgeGraph monta o Grafo de Conhecimento unificado (documentos ativos,
// memórias ativas como Regras de Agente, projetos hub, cards vinculados e arestas).
func (s *Store) GetKnowledgeGraph(allScopes bool, projectIDs []int64) (domain.KnowledgeGraph, error) {
	out := domain.KnowledgeGraph{
		Nodes: []domain.KnowledgeGraphNode{},
		Edges: []domain.KnowledgeGraphEdge{},
	}
	docs, err := s.ListDocuments(DocFilter{Status: domain.DocVerificado, AllScopes: allScopes, ProjectIDs: projectIDs})
	if err != nil {
		return out, err
	}
	projects, err := s.ListProjects()
	if err != nil {
		return out, err
	}
	projByID := make(map[int64]domain.Project, len(projects))
	for _, p := range projects {
		projByID[p.ID] = p
	}

	edgeSeen := map[string]bool{}
	addEdge := func(id int64, a, b, kind, label string) {
		if a == "" || b == "" || a == b {
			return
		}
		k := a + "|" + b + "|" + kind
		if a > b {
			k = b + "|" + a + "|" + kind
		}
		if edgeSeen[k] {
			return
		}
		edgeSeen[k] = true
		out.Edges = append(out.Edges, domain.KnowledgeGraphEdge{ID: id, Source: a, Target: b, Kind: kind, Label: label})
	}

	projDocCounts := map[int64]int{}
	docIDSet := map[int64]bool{}
	cardSeen := map[string]string{} // cardKey -> projectName

	for _, d := range docs {
		docIDSet[d.ID] = true
		nodeID := "doc:" + strconv.FormatInt(d.ID, 10)
		var pid *int64
		pName := "Global"
		if d.ProjectID != nil {
			pid = d.ProjectID
			if p, ok := projByID[*d.ProjectID]; ok {
				pName = p.Name
				projDocCounts[p.ID]++
			}
		} else if len(d.ProjectIDs) > 0 {
			v := d.ProjectIDs[0]
			pid = &v
			if p, ok := projByID[v]; ok {
				pName = p.Name
				projDocCounts[p.ID]++
			}
		}
		origin := directOriginLabel(d.Origin, d.OriginRef)
		if origin == "" && len(d.Origins) > 0 {
			origin = d.Origins[0]
		}
		if origin == "" {
			origin = "Confluence"
		}
		docIDCopy := d.ID
		out.Nodes = append(out.Nodes, domain.KnowledgeGraphNode{
			ID:           nodeID,
			NodeType:     "doc",
			DocID:        &docIDCopy,
			ProjectID:    pid,
			Kind:         d.DocKind,
			Title:        d.Title,
			Origin:       origin,
			OriginRef:    d.OriginRef,
			Visibility:   d.AgentVisibility,
			PathGlob:     d.PathGlob,
			Summary:      d.Summary,
			ProjectName:  pName,
			Tags:         d.Tags,
			Tokens:       d.Tokens,
			UsedSessions: d.UsedSessions,
			UsedCards:    d.UsedCards,
			StaleNote:    d.StaleNote,
			UpdatedAt:    d.ModifiedAt.Format(time.RFC3339),
		})
		if pid != nil {
			addEdge(0, nodeID, "proj:"+strconv.FormatInt(*pid, 10), "project", "projeto")
		}
		for _, ck := range d.Cards {
			cardSeen[ck] = pName
			addEdge(0, nodeID, "card:"+ck, "card", "card")
		}
	}

	// Unifica Memórias ativas como nós 'regra' no Grafo!
	memFilter := MemoryFilter{Status: "ativa"}
	if !allScopes {
		memFilter.Global = true
		memFilter.ProjectIDs = projectIDs
	}
	mems, err := s.ListMemories(memFilter)
	if err == nil {
		for _, m := range mems {
			memID := m.ID
			nodeID := "mem:" + strconv.FormatInt(m.ID, 10)
			pName := "Global"
			if m.ProjectID != nil {
				if p, ok := projByID[*m.ProjectID]; ok {
					pName = p.Name
					projDocCounts[p.ID]++
				}
			}
			out.Nodes = append(out.Nodes, domain.KnowledgeGraphNode{
				ID:          nodeID,
				NodeType:    "memory",
				MemoryID:    &memID,
				ProjectID:   m.ProjectID,
				Kind:        domain.DocKindRegra,
				Title:       m.Rule,
				Origin:      "Regra de Agente · " + m.Source,
				OriginRef:   m.SourceRef,
				Visibility:  domain.VisAuto,
				Rule:        m.Rule,
				DoText:      m.Do,
				ProjectName: pName,
				Tags:        []string{m.Category},
				Tokens:      max(1, (len(m.Rule)+len(m.Do)+3)/4),
				UpdatedAt:   m.UpdatedAt.Format(time.RFC3339),
			})
			if m.ProjectID != nil {
				addEdge(0, nodeID, "proj:"+strconv.FormatInt(*m.ProjectID, 10), "project", "projeto")
			}
			if m.Source == "card" && m.SourceRef != "" {
				ck := strings.ToUpper(strings.TrimSpace(m.SourceRef))
				cardSeen[ck] = pName
				addEdge(0, nodeID, "card:"+ck, "card", "card")
			}
		}
	}

	// Adiciona nós de Projetos que possuem conhecimento no escopo
	for pid, cnt := range projDocCounts {
		p := projByID[pid]
		pCopy := pid
		out.Nodes = append(out.Nodes, domain.KnowledgeGraphNode{
			ID:          "proj:" + strconv.FormatInt(pid, 10),
			NodeType:    "project",
			ProjectID:   &pCopy,
			Title:       p.Name,
			ProjectName: p.Name,
			DocCount:    cnt,
		})
	}

	// Adiciona nós de Cards vinculados
	for ck, pName := range cardSeen {
		out.Nodes = append(out.Nodes, domain.KnowledgeGraphNode{
			ID:          "card:" + ck,
			NodeType:    "card",
			CardKey:     ck,
			Title:       ck,
			ProjectName: pName,
		})
	}

	// Arestas explícitas entre documentos (knowledge_links)
	rows, err := s.DB.Query(`SELECT id, from_doc_id, to_doc_id, to_card_key, kind FROM knowledge_links ORDER BY id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, fromID int64
		var toDoc sql.NullInt64
		var toCard, kind string
		if err := rows.Scan(&id, &fromID, &toDoc, &toCard, &kind); err != nil {
			return out, err
		}
		if !docIDSet[fromID] {
			continue
		}
		if toDoc.Valid && docIDSet[toDoc.Int64] {
			lbl := "relaciona"
			if kind == "supersedes" {
				lbl = "substitui"
			}
			addEdge(id, "doc:"+strconv.FormatInt(fromID, 10), "doc:"+strconv.FormatInt(toDoc.Int64, 10), kind, lbl)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	// Arestas leves por tag compartilhada entre documentos
	for i := 0; i < len(docs); i++ {
		for j := i + 1; j < len(docs); j++ {
			for _, t := range docs[i].Tags {
				if slices.Contains(docs[j].Tags, t) {
					addEdge(0, "doc:"+strconv.FormatInt(docs[i].ID, 10), "doc:"+strconv.FormatInt(docs[j].ID, 10), "tag", "#"+t)
					break
				}
			}
		}
	}

	return out, nil
}

// RecordBlockUsage incrementa a telemetria de utilidade (used_sessions ou
// used_cards) nos documentos dos blocos efetivamente entregues.
func (s *Store) RecordBlockUsage(blockIDs []int64, kind string) error {
	if len(blockIDs) == 0 {
		return nil
	}
	col := "used_sessions"
	if kind == "card" {
		col = "used_cards"
	}
	args := make([]any, 0, len(blockIDs))
	for _, id := range blockIDs {
		args = append(args, id)
	}
	_, err := s.DB.Exec(`UPDATE knowledge_documents SET `+col+` = `+col+` + 1
		WHERE id IN (SELECT DISTINCT document_id FROM knowledge_blocks WHERE id IN (`+placeholders(len(blockIDs))+`))`, args...)
	return err
}

// GetKnowledgeBriefing gera um Briefing Executivo estruturado ao vivo para um
// projeto ou para todo o Second Brain (excluindo sempre itens 'human').
func (s *Store) GetKnowledgeBriefing(projectID *int64) (domain.KnowledgeBriefing, error) {
	scopeName := "Todos os projetos"
	var allScopes = true
	var scopeIDs []int64
	if projectID != nil {
		p, err := getProjectTx(s.DB, *projectID)
		if err != nil {
			return domain.KnowledgeBriefing{}, err
		}
		scopeName = p.Name
		allScopes = false
		scopeIDs, err = s.KnowledgeScope(projectID)
		if err != nil {
			return domain.KnowledgeBriefing{}, err
		}
	}
	docs, err := s.ListDocuments(DocFilter{Status: domain.DocVerificado, AllScopes: allScopes, ProjectIDs: scopeIDs})
	if err != nil {
		return domain.KnowledgeBriefing{}, err
	}
	memFilter := MemoryFilter{Status: "ativa"}
	if !allScopes {
		memFilter.Global = true
		memFilter.ProjectIDs = scopeIDs
	}
	mems, err := s.ListMemories(memFilter)
	if err != nil {
		return domain.KnowledgeBriefing{}, err
	}

	b := domain.KnowledgeBriefing{
		ScopeName: scopeName,
		Decisions: []domain.KnowledgeDocument{},
		Meetings:  []domain.KnowledgeDocument{},
		Rules:     mems,
		DocRules:  []domain.KnowledgeDocument{},
		Stale:     []domain.KnowledgeDocument{},
	}
	for _, d := range docs {
		if d.AgentVisibility == domain.VisHuman {
			continue
		}
		b.TotalItems++
		switch d.DocKind {
		case domain.DocKindADR, domain.DocKindCard:
			b.Decisions = append(b.Decisions, d)
		case domain.DocKindReuniao:
			b.Meetings = append(b.Meetings, d)
		case domain.DocKindRegra:
			b.DocRules = append(b.DocRules, d)
		}
		if d.StaleNote != "" {
			b.Stale = append(b.Stale, d)
		}
	}
	b.TotalItems += len(mems)

	var md strings.Builder
	fmt.Fprintf(&md, "# Briefing Second Brain — %s\n\n", scopeName)
	fmt.Fprintf(&md, "Itens ativos considerados: %d (itens privados excluídos).\n\n", b.TotalItems)
	if len(b.Decisions) > 0 {
		md.WriteString("## Decisões e ADRs\n")
		for _, d := range b.Decisions {
			fmt.Fprintf(&md, "- **%s**", d.Title)
			if d.Summary != "" {
				fmt.Fprintf(&md, ": %s", d.Summary)
			}
			md.WriteString("\n")
		}
		md.WriteString("\n")
	}
	if len(b.Meetings) > 0 {
		md.WriteString("## Reuniões recentes\n")
		for _, d := range b.Meetings {
			fmt.Fprintf(&md, "- **%s**", d.Title)
			if d.Summary != "" {
				fmt.Fprintf(&md, ": %s", d.Summary)
			}
			md.WriteString("\n")
		}
		md.WriteString("\n")
	}
	if len(b.Rules) > 0 || len(b.DocRules) > 0 {
		md.WriteString("## Regras de Agente\n")
		for _, r := range b.Rules {
			fmt.Fprintf(&md, "- %s → %s\n", r.Rule, r.Do)
		}
		for _, d := range b.DocRules {
			fmt.Fprintf(&md, "- **%s**", d.Title)
			if d.PathGlob != "" {
				fmt.Fprintf(&md, " (`%s`)", d.PathGlob)
			}
			if d.Summary != "" {
				fmt.Fprintf(&md, ": %s", d.Summary)
			}
			md.WriteString("\n")
		}
		md.WriteString("\n")
	}
	b.Markdown = strings.TrimSpace(md.String())
	return b, nil
}
