package store

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
)

func TestSecondBrain2_MultiSourceAndHumanZeroLeak(t *testing.T) {
	s, err := Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC)

	p, err := s.CreateProject("cockpit", t.TempDir())
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	pid := p.ID

	// 1. Documento ativo (RAG) entra na busca e no grafo.
	bsPub, _ := blocks.SplitMarkdown("# ADR-012 Orquestrador\n\n## Decisão\nAutonomia selecionável N1/N2/N3.")
	pubDoc, err := s.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginNative,
		Title:           "ADR-012 Orquestrador",
		DocKind:         domain.DocKindADR,
		AgentVisibility: domain.VisRAG,
		ProjectID:       &pid,
		Summary:         "Define autonomia N1/N2/N3.",
		Body:            "# ADR-012 Orquestrador\n\n## Decisão\nAutonomia selecionável N1/N2/N3.",
		Tags:            []string{"orquestrador"},
		LinkToCards:     []string{"NAC-158"},
		Blocks:          bsPub,
	}, now)
	if err != nil {
		t.Fatalf("CreateKnowledgeDocument pub: %v", err)
	}

	// 2. Documento 'Só humano' (agent_visibility='human') NUNCA pode vazar para agentes.
	bsPriv, _ := blocks.SplitMarkdown("# Rascunho Confidencial\n\nSegredo comercial ultrasecreto 2027.")
	privDoc, err := s.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginNative,
		Title:           "Rascunho Confidencial",
		DocKind:         domain.DocKindNota,
		AgentVisibility: domain.VisHuman,
		ProjectID:       &pid,
		Body:            "# Rascunho Confidencial\n\nSegredo comercial ultrasecreto 2027.",
		Blocks:          bsPriv,
	}, now)
	if err != nil {
		t.Fatalf("CreateKnowledgeDocument priv: %v", err)
	}

	// 3. Documento no Inbox (para_revisar) não entra em busca de agente até aprovar.
	bsInbox, _ := blocks.SplitMarkdown("# Ata OIDC\n\nLogin somente com Google Internal.")
	inboxDoc, err := s.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginFile,
		Title:           "Ata OIDC",
		DocKind:         domain.DocKindReuniao,
		AgentVisibility: domain.VisRAG,
		ProjectID:       &pid,
		Status:          domain.DocParaRevisar,
		ReviewReason:    domain.ReviewImportado,
		OriginRef:       "oidc.vtt",
		LinkToDocIDs:    []int64{pubDoc.ID},
		Blocks:          bsInbox,
	}, now)
	if err != nil {
		t.Fatalf("CreateKnowledgeDocument inbox: %v", err)
	}

	// Busca de agente acha pubDoc, mas NÃO acha privDoc nem inboxDoc.
	gotPub, err := s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("autonomia"), ProjectIDs: []int64{pid}})
	if err != nil || len(gotPub) != 1 || gotPub[0].DocumentID != pubDoc.ID {
		t.Fatalf("esperava achar pubDoc, veio %+v (err=%v)", gotPub, err)
	}
	gotPriv, err := s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("ultrasecreto"), AllScopes: true, IncludeReview: true})
	if err != nil || len(gotPriv) != 0 {
		t.Fatalf("VAZAMENTO: documento Só humano apareceu na busca: %+v", gotPriv)
	}
	_, privBlocks, _, err := s.GetDocument(privDoc.ID)
	if err != nil || len(privBlocks) == 0 {
		t.Fatalf("GetDocument priv: %v", err)
	}
	vb, err := s.VerifiedBlocks([]int64{privBlocks[0].ID})
	if err != nil || len(vb) != 0 {
		t.Fatalf("VAZAMENTO: VerifiedBlocks devolveu bloco Só humano: %+v", vb)
	}
	gotInbox, err := s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("Google"), ProjectIDs: []int64{pid}})
	if err != nil || len(gotInbox) != 0 {
		t.Fatalf("documento no Inbox não deve aparecer para agentes antes da aprovação: %+v", gotInbox)
	}

	// Aprovar o item do Inbox torna-o pesquisável e ligado no Grafo.
	newTitle := "Reunião OIDC Aprovada"
	if _, err := s.ApproveInboxDocument(inboxDoc.ID, KnowledgeDocPatch{Title: &newTitle}, now.Add(time.Minute)); err != nil {
		t.Fatalf("ApproveInboxDocument: %v", err)
	}
	gotAfter, err := s.SearchKnowledge(KnowledgeQuery{FTS: blocks.FTSQuery("Google"), ProjectIDs: []int64{pid}})
	if err != nil || len(gotAfter) != 1 || gotAfter[0].DocTitle != newTitle {
		t.Fatalf("esperava achar item aprovado, veio %+v (err=%v)", gotAfter, err)
	}

	// Grafo devolve nós (docs + projeto + card NAC-158) e arestas (relates_to + card + project).
	graph, err := s.GetKnowledgeGraph(true, nil)
	if err != nil {
		t.Fatalf("GetKnowledgeGraph: %v", err)
	}
	if len(graph.Nodes) < 4 || len(graph.Edges) < 3 {
		t.Fatalf("grafo incompleto: %d nós, %d arestas", len(graph.Nodes), len(graph.Edges))
	}

	// Briefing exclui documento Só humano!
	briefing, err := s.GetKnowledgeBriefing(&pid)
	if err != nil {
		t.Fatalf("GetKnowledgeBriefing: %v", err)
	}
	if len(briefing.Decisions) != 1 || len(briefing.Meetings) != 1 {
		t.Fatalf("briefing inesperado: %+v", briefing)
	}
}

func TestMatchPathGlobAndMatchingAutoRules(t *testing.T) {
	if !MatchPathGlob("", "anything/file.go") {
		t.Fatal("glob vazio deve casar sempre")
	}
	if !MatchPathGlob("internal/api/**", "internal/api/knowledge.go") {
		t.Fatal("internal/api/** deve casar internal/api/knowledge.go")
	}
	if MatchPathGlob("internal/api/**", "web/src/App.tsx") {
		t.Fatal("internal/api/** não deve casar web/src/App.tsx")
	}
	if !MatchPathGlob("*.sql", "migrations/039_threads.sql") {
		t.Fatal("*.sql deve casar pelo basename")
	}

	st, err := Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	now := time.Now().UTC()
	p, err := st.CreateProject("app", "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	// Regra condicional para internal/api/**
	_, err = st.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginNative,
		SourceSite:      "native",
		Title:           "Regra API",
		DocKind:         domain.DocKindRegra,
		AgentVisibility: domain.VisAuto,
		PathGlob:        "internal/api/**",
		ProjectID:       &p.ID,
		Summary:         "Sempre validar pathID",
		Status:          domain.DocVerificado,
		Blocks:          []blocks.Block{{SectionN: 1, SectionPath: "Regra", Ordinal: 1, Text: "Sempre validar pathID"}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	// Doc Só humano nunca deve entrar
	_, err = st.CreateKnowledgeDocument(NativeDocInput{
		SourceKind:      domain.OriginNative,
		SourceSite:      "native",
		Title:           "Segredo",
		DocKind:         domain.DocKindRegra,
		AgentVisibility: domain.VisHuman,
		ProjectID:       &p.ID,
		Summary:         "Não mostrar",
		Status:          domain.DocVerificado,
		Blocks:          []blocks.Block{{SectionN: 1, SectionPath: "Segredo", Ordinal: 1, Text: "Não mostrar"}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	got, err := st.MatchingAutoRules([]int64{p.ID}, []string{"internal/api/knowledge.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Regra API" {
		t.Fatalf("esperava [Regra API], veio %+v", got)
	}
	miss, err := st.MatchingAutoRules([]int64{p.ID}, []string{"web/src/App.tsx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(miss) != 0 {
		t.Fatalf("não esperava regra para web/src/App.tsx, veio %+v", miss)
	}
}
