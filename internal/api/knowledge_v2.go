package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/paths"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const maxImportBytes = 10 << 20 // 10 MB

func slugifyFilename(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "documento"
	}
	return out
}

// POST /api/knowledge/documents — cria nota nativa, ADR, ata ou regra.
// Com save_to_repo=true e project_id, grava o .md numa pasta segura do repo
// (sem commit automático) e registra sync_scope='git_repo'.
func (s *server) knowledgeCreateDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title           string   `json:"title"`
		DocKind         string   `json:"doc_kind"`
		AgentVisibility string   `json:"agent_visibility"`
		PathGlob        string   `json:"path_glob"`
		ProjectID       *int64   `json:"project_id"`
		Summary         string   `json:"summary"`
		Body            string   `json:"body"`
		Tags            []string `json:"tags"`
		LinkToDocIDs    []int64  `json:"link_to_doc_ids"`
		LinkToCards     []string `json:"link_to_cards"`
		SaveToRepo      bool     `json:"save_to_repo"`
		RepoRelPath     string   `json:"repo_rel_path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		writeError(w, http.StatusBadRequest, "informe um título")
		return
	}

	now := time.Now().UTC()
	bs, trunc := blocks.SplitMarkdown(in.Body)
	if len(bs) == 0 && strings.TrimSpace(in.Summary) != "" {
		bs, trunc = blocks.SplitPlainText(in.Summary)
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" && len(bs) > 0 {
		summary = bs[0].Text
		if len(summary) > 260 {
			summary = strings.TrimSpace(summary[:257]) + "…"
		}
	}

	origin := domain.OriginNative
	syncScope := "local"
	originRef := "Second Brain local"
	filePath := ""
	docURL := ""
	sourceSite := "native"
	externalID := ""

	if in.SaveToRepo {
		if in.ProjectID == nil {
			writeError(w, http.StatusBadRequest, "para salvar no repositório, escolha um projeto")
			return
		}
		p, err := s.st.ProjectByID(*in.ProjectID)
		if err != nil {
			writeStoreError(w, err, "projeto não encontrado")
			return
		}
		rel := strings.TrimSpace(in.RepoRelPath)
		if rel == "" {
			dir := "docs/notes"
			if in.DocKind == domain.DocKindADR {
				dir = "docs/adr"
			}
			rel = dir + "/" + now.Format("2006-01-02") + "-" + slugifyFilename(in.Title) + ".md"
		}
		if !strings.HasSuffix(strings.ToLower(rel), ".md") {
			rel += ".md"
		}
		full, err := knowledge.SafeRepoPath(p.Path, rel)
		if err != nil {
			writeKnowledgeError(w, err)
			return
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			writeError(w, http.StatusInternalServerError, "criar pasta no repositório: "+err.Error())
			return
		}
		content := in.Body
		if !strings.HasPrefix(strings.TrimSpace(content), "#") {
			content = "# " + in.Title + "\n\n" + content
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			writeError(w, http.StatusInternalServerError, "gravar arquivo no repositório: "+err.Error())
			return
		}
		origin = domain.OriginRepoFolder
		syncScope = "git_repo"
		originRef = filepath.ToSlash(rel)
		filePath = full
		docURL = "file://" + filepath.ToSlash(full)
		sourceSite = fmt.Sprintf("repo:%d:%s", p.ID, filepath.ToSlash(filepath.Dir(rel)))
		externalID = filepath.ToSlash(rel)
	}

	doc, err := s.st.CreateKnowledgeDocument(store.NativeDocInput{
		SourceKind:      origin,
		SourceSite:      sourceSite,
		ExternalID:      externalID,
		Title:           in.Title,
		URL:             docURL,
		DocKind:         in.DocKind,
		AgentVisibility: in.AgentVisibility,
		PathGlob:        in.PathGlob,
		SyncScope:       syncScope,
		ProjectID:       in.ProjectID,
		Summary:         summary,
		Body:            in.Body,
		OriginRef:       originRef,
		Status:          domain.DocVerificado,
		Tags:            in.Tags,
		FilePath:        filePath,
		LinkToDocIDs:    in.LinkToDocIDs,
		LinkToCards:     in.LinkToCards,
		Blocks:          bs,
		Truncated:       trunc,
	}, now)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, doc)
}

// PATCH /api/knowledge/documents/{id} — edita metadados, visibilidade ou corpo.
func (s *server) knowledgeUpdateDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title           *string  `json:"title"`
		DocKind         *string  `json:"doc_kind"`
		AgentVisibility *string  `json:"agent_visibility"`
		PathGlob        *string  `json:"path_glob"`
		ProjectID       *int64   `json:"project_id"`
		ClearProject    bool     `json:"clear_project"`
		Summary         *string  `json:"summary"`
		Body            *string  `json:"body"`
		Tags            []string `json:"tags"`
		SetTags         bool     `json:"set_tags"`
		StaleNote       *string  `json:"stale_note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	patch := store.KnowledgeDocPatch{
		Title:           in.Title,
		DocKind:         in.DocKind,
		AgentVisibility: in.AgentVisibility,
		PathGlob:        in.PathGlob,
		ProjectID:       in.ProjectID,
		ClearProject:    in.ClearProject,
		Summary:         in.Summary,
		Body:            in.Body,
		Tags:            in.Tags,
		SetTags:         in.SetTags,
		StaleNote:       in.StaleNote,
	}
	if in.Body != nil {
		patch.Blocks, patch.Truncated = blocks.SplitMarkdown(*in.Body)
	}
	doc, err := s.st.UpdateKnowledgeDocument(id, patch, time.Now().UTC())
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	// Write-back seguro no .md do repositório Git quando o documento mora no repo (sem commit automático).
	if in.Body != nil && doc.SyncScope == "git_repo" && doc.ProjectID != nil && doc.OriginRef != "" {
		if p, perr := s.st.ProjectByID(*doc.ProjectID); perr == nil {
			if full, serr := knowledge.SafeRepoPath(p.Path, doc.OriginRef); serr == nil {
				_ = os.WriteFile(full, []byte(*in.Body), 0o644)
			}
		}
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, doc)
}

// DELETE /api/knowledge/documents/{id}
func (s *server) knowledgeDeleteDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteKnowledgeDocument(id); err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/knowledge/import — importa arquivo (.md, .txt, .vtt, .srt, .docx)
// ou texto/URL colado, guarda o original localmente e cria o item no Inbox
// (status='para_revisar', review_reason='importado') pré-classificado.
func (s *server) knowledgeImport(w http.ResponseWriter, r *http.Request) {
	var filename string
	var data []byte
	var rawURL string
	var projectID *int64
	origin := domain.OriginFile

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxImportBytes); err != nil {
			writeError(w, http.StatusBadRequest, "arquivo grande demais ou formulário inválido")
			return
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "envie o campo file")
			return
		}
		defer f.Close()
		filename = hdr.Filename
		data, err = io.ReadAll(io.LimitReader(f, maxImportBytes+1))
		if err != nil || len(data) > maxImportBytes {
			writeError(w, http.StatusBadRequest, "arquivo excede o limite de 10 MB")
			return
		}
		if rawProj := strings.TrimSpace(r.FormValue("project_id")); rawProj != "" {
			if v, err := strconv.ParseInt(rawProj, 10, 64); err == nil && v > 0 {
				projectID = &v
			}
		}
	} else {
		var in struct {
			Filename      string `json:"filename"`
			ContentBase64 string `json:"content_base64"`
			Text          string `json:"text"`
			URL           string `json:"url"`
			ProjectID     *int64 `json:"project_id"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		projectID = in.ProjectID
		rawURL = strings.TrimSpace(in.URL)
		filename = strings.TrimSpace(in.Filename)
		switch {
		case in.ContentBase64 != "":
			dec, err := base64.StdEncoding.DecodeString(in.ContentBase64)
			if err != nil {
				writeError(w, http.StatusBadRequest, "content_base64 inválido")
				return
			}
			data = dec
		case strings.TrimSpace(in.Text) != "":
			data = []byte(in.Text)
			if filename == "" {
				filename = "texto-colado.md"
			}
			if rawURL != "" {
				origin = domain.OriginWebClip
			}
		case rawURL != "":
			origin = domain.OriginWebClip
			filename = "link-web.txt"
			data = []byte(rawURL)
		default:
			writeError(w, http.StatusBadRequest, "envie um arquivo, texto ou url")
			return
		}
		if len(data) > maxImportBytes {
			writeError(w, http.StatusBadRequest, "arquivo excede o limite de 10 MB")
			return
		}
	}

	if filename == "" {
		filename = "documento.txt"
	}
	analysis, err := blocks.SplitFile(filename, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	now := time.Now().UTC()
	savedPath := ""
	if origin == domain.OriginFile && len(data) > 0 {
		dir := paths.DataDir(filepath.Join("knowledge", "files"))
		if err := os.MkdirAll(dir, 0o700); err == nil {
			safeBase := fmt.Sprintf("%d-%s%s", now.UnixMilli(), slugifyFilename(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))), strings.ToLower(filepath.Ext(filename)))
			p := filepath.Join(dir, safeBase)
			if os.WriteFile(p, data, 0o600) == nil {
				savedPath = p
			}
		}
	}

	bodyText := ""
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".docx" && ext != ".pdf" {
		bodyText = string(data)
	}
	doc, err := s.st.CreateKnowledgeDocument(store.NativeDocInput{
		SourceKind:      origin,
		SourceSite:      origin,
		Title:           analysis.Title,
		URL:             rawURL,
		DocKind:         analysis.DocKind,
		AgentVisibility: domain.VisRAG,
		SyncScope:       "local",
		ProjectID:       projectID,
		Summary:         analysis.Summary,
		Body:            bodyText,
		OriginRef:       filepath.Base(filename),
		Status:          domain.DocParaRevisar,
		ReviewReason:    domain.ReviewImportado,
		Tags:            analysis.Tags,
		Participants:    analysis.Participants,
		Decisions:       analysis.Decisions,
		FilePath:        savedPath,
		Blocks:          analysis.Blocks,
		Truncated:       analysis.Truncated,
	}, now)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	if err := s.st.DetectInboxInsights(doc.ID); err == nil {
		if updated, _, _, gerr := s.st.GetDocument(doc.ID); gerr == nil {
			doc = updated
		}
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, doc)
}

// POST /api/knowledge/documents/{id}/approve — aprova item do Inbox com os
// campos editados no formulário de triagem (e opcionalmente cria Regra/Memória).
func (s *server) knowledgeApproveInbox(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title           *string  `json:"title"`
		DocKind         *string  `json:"doc_kind"`
		AgentVisibility *string  `json:"agent_visibility"`
		PathGlob        *string  `json:"path_glob"`
		ProjectID       *int64   `json:"project_id"`
		ClearProject    bool     `json:"clear_project"`
		Summary         *string  `json:"summary"`
		Tags            []string `json:"tags"`
		SetTags         bool     `json:"set_tags"`
		LinkToDocIDs    []int64  `json:"link_to_doc_ids"`
		SupersedeDocID  *int64   `json:"supersede_doc_id"`
		CreateRule      *struct {
			Rule     string `json:"rule"`
			Do       string `json:"do"`
			Category string `json:"category"`
		} `json:"create_rule"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	now := time.Now().UTC()
	doc, err := s.st.ApproveInboxDocument(id, store.KnowledgeDocPatch{
		Title:           in.Title,
		DocKind:         in.DocKind,
		AgentVisibility: in.AgentVisibility,
		PathGlob:        in.PathGlob,
		ProjectID:       in.ProjectID,
		ClearProject:    in.ClearProject,
		Summary:         in.Summary,
		Tags:            in.Tags,
		SetTags:         in.SetTags,
		LinkToDocIDs:    in.LinkToDocIDs,
		SupersedeDocID:  in.SupersedeDocID,
	}, now)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	if in.CreateRule != nil && strings.TrimSpace(in.CreateRule.Rule) != "" {
		cat := strings.TrimSpace(in.CreateRule.Category)
		switch cat {
		case "execucao", "shell", "dominio", "diretiva":
		default:
			cat = "diretiva"
		}
		doText := strings.TrimSpace(in.CreateRule.Do)
		if doText == "" {
			doText = strings.TrimSpace(in.CreateRule.Rule)
		}
		if _, err := s.st.CreateMemory(domain.Memory{
			ProjectID: doc.ProjectID,
			Category:  cat,
			Rule:      strings.TrimSpace(in.CreateRule.Rule),
			Do:        doText,
			Status:    "ativa",
			Source:    "usuario",
			SourceRef: doc.Title,
		}); err == nil {
			s.publish("memories")
		}
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, doc)
}

// GET /api/knowledge/graph — devolve nós e arestas do Grafo de Conhecimento.
func (s *server) knowledgeGraph(w http.ResponseWriter, r *http.Request) {
	all, ids, ok := s.knowledgeScope(w, r)
	if !ok {
		return
	}
	g, err := s.st.GetKnowledgeGraph(all, ids)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// GET /api/knowledge/briefing — gera Briefing Executivo ao vivo para o projeto ou geral.
func (s *server) knowledgeBriefing(w http.ResponseWriter, r *http.Request) {
	var pid *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("project")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeError(w, http.StatusBadRequest, "project inválido")
			return
		}
		pid = &v
	}
	b, err := s.st.GetKnowledgeBriefing(pid)
	if err != nil {
		writeStoreError(w, err, "projeto não encontrado")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// POST /api/knowledge/links
func (s *server) knowledgeAddLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FromDocID int64  `json:"from_doc_id"`
		ToDocID   *int64 `json:"to_doc_id"`
		ToCardKey string `json:"to_card_key"`
		Kind      string `json:"kind"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	link, err := s.st.AddKnowledgeLink(in.FromDocID, in.ToDocID, in.ToCardKey, in.Kind, time.Now().UTC())
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, link)
}

// DELETE /api/knowledge/links/{id}
func (s *server) knowledgeDeleteLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteKnowledgeLink(id); err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/knowledge/repo-folders
func (s *server) knowledgeListRepoFolders(w http.ResponseWriter, r *http.Request) {
	var pid *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("project")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeError(w, http.StatusBadRequest, "project inválido")
			return
		}
		pid = &v
	}
	list, err := s.st.ListRepoFolders(pid)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/knowledge/repo-folders — cadastra e sincroniza imediatamente a pasta.
func (s *server) knowledgeAddRepoFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID int64  `json:"project_id"`
		RelPath   string `json:"rel_path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	now := time.Now().UTC()
	folder, err := s.st.AddRepoFolder(in.ProjectID, in.RelPath, now)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	syncRes, syncErr := knowledge.SyncRepoFolder(s.st, folder.ID, now)
	// Recarrega folder atualizado com doc_count/last_error
	if updated, err := s.st.GetRepoFolder(folder.ID); err == nil {
		folder = updated
	}
	s.publish("knowledge")
	resp := map[string]any{"folder": folder, "sync": syncRes}
	if syncErr != nil && !errors.Is(syncErr, knowledge.ErrInput) {
		resp["sync_error"] = syncErr.Error()
	}
	writeJSON(w, http.StatusCreated, resp)
}

// DELETE /api/knowledge/repo-folders/{id}
func (s *server) knowledgeDeleteRepoFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteRepoFolder(id); err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/knowledge/repo-folders/{id}/sync
func (s *server) knowledgeSyncRepoFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	res, err := knowledge.SyncRepoFolder(s.st, id, time.Now().UTC())
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, res)
}

// POST /api/cards/{key}/promote-brain — promove um card (decisões, objetivo,
// plano) para o Inbox do Second Brain sob demanda.
func (s *server) knowledgePromoteCard(w http.ResponseWriter, r *http.Request) {
	key := s.localKey(r.PathValue("key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, "chave do card obrigatória")
		return
	}
	c, err := s.st.GetCard(key)
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return
	}
	doc, err := s.st.DistillCardToInbox(c, true, time.Now().UTC())
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	if doc == nil {
		writeError(w, http.StatusBadRequest, "o card não tem conteúdo suficiente para promover")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, doc)
}
