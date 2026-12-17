package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestSecondBrain2_APIEndToEnd(t *testing.T) {
	a := newTestAPI(t)
	repoDir := t.TempDir()
	p, err := a.st.CreateProject("cockpit", repoDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Criar ADR nativa salvando .md no repositório Git (sem commit automático).
	res := a.do(t, "POST", "/api/knowledge/documents", map[string]any{
		"title":            "ADR-014 Cache Local",
		"doc_kind":         "adr",
		"agent_visibility": "rag",
		"project_id":       p.ID,
		"body":             "## Decisão\nUsar SQLite WAL com índice FTS5 local.",
		"tags":             []string{"sqlite", "arquitetura"},
		"link_to_cards":    []string{"NAC-100"},
		"save_to_repo":     true,
		"repo_rel_path":    "docs/adr/0014-cache-local.md",
	}, http.StatusCreated)
	var adr domain.KnowledgeDocument
	if err := json.Unmarshal(res.Body.Bytes(), &adr); err != nil {
		t.Fatal(err)
	}
	if adr.SyncScope != "git_repo" || adr.Origin != domain.OriginRepoFolder {
		t.Fatalf("esperava git_repo, veio scope=%s origin=%s", adr.SyncScope, adr.Origin)
	}
	diskData, err := os.ReadFile(filepath.Join(repoDir, "docs/adr/0014-cache-local.md"))
	if err != nil || !strings.Contains(string(diskData), "FTS5 local") {
		t.Fatalf("arquivo ADR não gravado no repo: err=%v data=%q", err, string(diskData))
	}

	// 2. Criar documento 'Só humano' e garantir que NÃO vaza na busca nem no briefing.
	a.do(t, "POST", "/api/knowledge/documents", map[string]any{
		"title":            "Rascunho Secreto",
		"doc_kind":         "nota",
		"agent_visibility": "human",
		"project_id":       p.ID,
		"body":             "PalavraChaveSecreta999 nunca deve sair.",
	}, http.StatusCreated)
	resBlocks := a.do(t, "GET", "/api/knowledge/blocks?q=PalavraChaveSecreta999", nil, http.StatusOK)
	if strings.Contains(resBlocks.Body.String(), "PalavraChaveSecreta999") {
		t.Fatalf("VAZAMENTO em /api/knowledge/blocks: %s", resBlocks.Body.String())
	}

	// 3. Importar transcrição .vtt → entra no Inbox (para_revisar/importado).
	vtt := "WEBVTT\n\n00:05:10.000 --> 00:05:20.000\n<v Bruno>Definido usar Órbita Focal como tela principal do grafo.</v>\n"
	resImp := a.do(t, "POST", "/api/knowledge/import", map[string]any{
		"filename":   "call-second-brain.vtt",
		"text":       vtt,
		"project_id": p.ID,
	}, http.StatusCreated)
	var imported domain.KnowledgeDocument
	if err := json.Unmarshal(resImp.Body.Bytes(), &imported); err != nil {
		t.Fatal(err)
	}
	if imported.Status != domain.DocParaRevisar || imported.ReviewReason != domain.ReviewImportado || imported.DocKind != domain.DocKindReuniao {
		t.Fatalf("importado inesperado: status=%s reason=%s kind=%s", imported.Status, imported.ReviewReason, imported.DocKind)
	}

	// Antes da aprovação não aparece em /api/knowledge/blocks.
	resBefore := a.do(t, "GET", "/api/knowledge/blocks?q=Orbita", nil, http.StatusOK)
	if strings.Contains(resBefore.Body.String(), "Órbita Focal") {
		t.Fatalf("item no Inbox não deveria estar disponível antes da aprovação: %s", resBefore.Body.String())
	}

	// 4. Aprovar item do Inbox + criar Regra de Agente (Memória) junto.
	a.do(t, "POST", "/api/knowledge/documents/"+itoa(imported.ID)+"/approve", map[string]any{
		"title":            "Call Second Brain — Órbita Focal",
		"agent_visibility": "rag",
		"create_rule": map[string]any{
			"rule":     "Sempre usar Órbita Focal como entrada do grafo",
			"do":       "Abrir /conhecimento direto em Graph.tsx",
			"category": "diretiva",
		},
	}, http.StatusOK)

	// Agora aparece na busca!
	resAfter := a.do(t, "GET", "/api/knowledge/blocks?q=Orbita", nil, http.StatusOK)
	if !strings.Contains(resAfter.Body.String(), "Órbita Focal") {
		t.Fatalf("esperava achar bloco aprovado: %s", resAfter.Body.String())
	}

	// 5. Ligar ADR e Reunião no Grafo e consultar GET /api/knowledge/graph + /briefing.
	a.do(t, "POST", "/api/knowledge/links", map[string]any{
		"from_doc_id": imported.ID,
		"to_doc_id":   adr.ID,
		"kind":        "relates_to",
	}, http.StatusCreated)

	resGraph := a.do(t, "GET", "/api/knowledge/graph", nil, http.StatusOK)
	var graph domain.KnowledgeGraph
	if err := json.Unmarshal(resGraph.Body.Bytes(), &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) < 6 || len(graph.Edges) < 4 {
		t.Fatalf("grafo incompleto: %d nós, %d arestas", len(graph.Nodes), len(graph.Edges))
	}

	resBrief := a.do(t, "GET", "/api/knowledge/briefing?project="+itoa(p.ID), nil, http.StatusOK)
	if strings.Contains(resBrief.Body.String(), "PalavraChaveSecreta999") {
		t.Fatalf("VAZAMENTO no briefing: %s", resBrief.Body.String())
	}
	if !strings.Contains(resBrief.Body.String(), "ADR-014 Cache Local") {
		t.Fatalf("briefing sem ADR: %s", resBrief.Body.String())
	}

	// 6. Cadastrar e sincronizar pasta de repositório.
	a.do(t, "POST", "/api/knowledge/repo-folders", map[string]any{
		"project_id": p.ID,
		"rel_path":   "docs/adr",
	}, http.StatusCreated)
}

func TestSecondBrain2_Fatia2_ThreadsConflictsWritebackAndPromote(t *testing.T) {
	a := newTestAPI(t)
	repoDir := t.TempDir()
	p, err := a.st.CreateProject("cockpit", repoDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Criar ADR no repo Git e validar write-back no PATCH.
	resADR := a.do(t, "POST", "/api/knowledge/documents", map[string]any{
		"title":            "ADR-010 Polling de Eventos",
		"doc_kind":         "adr",
		"agent_visibility": "rag",
		"project_id":       p.ID,
		"body":             "Usar polling HTTP para atualizar eventos de pagamento.",
		"save_to_repo":     true,
		"repo_rel_path":    "docs/adr/0010-polling.md",
	}, http.StatusCreated)
	var oldADR domain.KnowledgeDocument
	if err := json.Unmarshal(resADR.Body.Bytes(), &oldADR); err != nil {
		t.Fatal(err)
	}
	a.do(t, "PATCH", "/api/knowledge/documents/"+itoa(oldADR.ID), map[string]any{
		"body": "# ADR-010 Polling de Eventos\n\nUsar polling HTTP de 30s para eventos de pagamento.",
	}, http.StatusOK)
	disk, err := os.ReadFile(filepath.Join(repoDir, "docs/adr/0010-polling.md"))
	if err != nil || !strings.Contains(string(disk), "30s") {
		t.Fatalf("write-back no repo falhou: err=%v disk=%q", err, string(disk))
	}

	// 2. Criar doc 'Só humano' e validar que NÃO vaza em Conversar 2.0 (threads).
	a.do(t, "POST", "/api/knowledge/documents", map[string]any{
		"title":            "Anotação Pessoal",
		"doc_kind":         "nota",
		"agent_visibility": "human",
		"project_id":       p.ID,
		"body":             "SegredoHumanoPolling42 eventos de pagamento.",
	}, http.StatusCreated)

	// 3. Importar novo doc com intenção de substituição → deve detectar conflito + auto_links.
	resImp := a.do(t, "POST", "/api/knowledge/import", map[string]any{
		"filename":   "adr-020-webhooks.md",
		"text":       "# ADR-020 Webhooks Assíncronos\n\nDecisão: substituir polling HTTP por webhooks assíncronos para eventos de pagamento.",
		"project_id": p.ID,
	}, http.StatusCreated)
	var impDoc domain.KnowledgeDocument
	if err := json.Unmarshal(resImp.Body.Bytes(), &impDoc); err != nil {
		t.Fatal(err)
	}
	if impDoc.Conflict == nil || impDoc.Conflict.DocID != oldADR.ID {
		t.Fatalf("esperava conflito com oldADR (%d), veio %+v", oldADR.ID, impDoc.Conflict)
	}
	if len(impDoc.AutoLinks) == 0 {
		t.Fatalf("esperava auto_links sugeridos no Inbox")
	}

	// Aprovar com supersede_doc_id → marca oldADR como substituída e cria aresta supersedes.
	a.do(t, "POST", "/api/knowledge/documents/"+itoa(impDoc.ID)+"/approve", map[string]any{
		"title":            "ADR-020 Webhooks Assíncronos",
		"doc_kind":         "adr",
		"agent_visibility": "rag",
		"supersede_doc_id": oldADR.ID,
	}, http.StatusOK)
	updatedOld, _, _, err := a.st.GetDocument(oldADR.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updatedOld.StaleNote, "ADR-020") {
		t.Fatalf("esperava stale_note de substituição em oldADR, veio %q", updatedOld.StaleNote)
	}

	// 4. Conversar 2.0: criar thread, enviar pergunta com @Tipo:adr, verificar citações e zero vazamento de 'human'.
	resThread := a.do(t, "POST", "/api/knowledge/threads", map[string]any{
		"project_id": p.ID,
		"title":      "Arquitetura de eventos",
		"agent":      "local",
		"scopes":     map[string]any{"kinds": []string{"adr"}},
	}, http.StatusCreated)
	var th domain.KnowledgeThread
	if err := json.Unmarshal(resThread.Body.Bytes(), &th); err != nil {
		t.Fatal(err)
	}
	resMsg := a.do(t, "POST", "/api/knowledge/threads/"+itoa(th.ID)+"/messages", map[string]any{
		"content": "Como funcionam eventos de pagamento e webhooks?",
	}, http.StatusCreated)
	bodyStr := resMsg.Body.String()
	if strings.Contains(bodyStr, "SegredoHumanoPolling42") {
		t.Fatalf("VAZAMENTO de Só humano em Conversar: %s", bodyStr)
	}
	if !strings.Contains(bodyStr, "[1]") {
		t.Fatalf("esperava citação [1] na resposta de Conversar: %s", bodyStr)
	}
	// Telemetria de uso deve ter incrementado used_sessions no documento citado.
	afterChatDoc, _, _, err := a.st.GetDocument(impDoc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterChatDoc.UsedSessions < 1 {
		t.Fatalf("esperava used_sessions >= 1 após citação em Conversar, veio %d", afterChatDoc.UsedSessions)
	}

	// 5. Promover card para o Second Brain sob demanda (POST /api/cards/{key}/promote-brain).
	card, err := a.st.CreateCard(domain.Card{
		Title:     "Migrar webhooks de pagamento",
		Goal:      "Trocar polling por webhook",
		Column:    domain.EmAndamento,
		ProjectID: p.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	resProm := a.do(t, "POST", "/api/cards/"+card.Key+"/promote-brain", map[string]any{}, http.StatusCreated)
	var promoted domain.KnowledgeDocument
	if err := json.Unmarshal(resProm.Body.Bytes(), &promoted); err != nil {
		t.Fatal(err)
	}
	if promoted.ReviewReason != domain.ReviewDestilado || promoted.Status != domain.DocParaRevisar {
		t.Fatalf("card promovido inesperado: status=%s reason=%s", promoted.Status, promoted.ReviewReason)
	}
}
