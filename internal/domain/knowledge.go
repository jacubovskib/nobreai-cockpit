package domain

import "time"

// Estados de um Documento da curadoria (knowledge_documents.status).
const (
	DocVerificado  = "verificado"
	DocParaRevisar = "para_revisar"
	DocRecusado    = "recusado"
	DocSumiu       = "sumiu"
)

// Motivos de um Documento estar Para revisar (knowledge_documents.review_reason).
const (
	ReviewMudouMuito = "mudou_muito"
	ReviewForaDaBase = "fora_da_base"
	ReviewImportado  = "importado"
	ReviewConflito   = "conflito"
	ReviewDestilado  = "destilado"
)

// Tipos de documento do Second Brain 2.0 (knowledge_documents.doc_kind).
const (
	DocKindADR     = "adr"
	DocKindReuniao = "reuniao"
	DocKindSpec    = "spec"
	DocKindRegra   = "regra"
	DocKindExterno = "externo"
	DocKindCard    = "card"
	DocKindNota    = "nota"
)

// Níveis de visibilidade para agentes (knowledge_documents.agent_visibility).
const (
	VisAuto  = "auto"
	VisRAG   = "rag"
	VisHuman = "human"
)

// Origens diretas de documentos (além de base/link/busca do Confluence).
const (
	OriginNative      = "native"
	OriginFile        = "file"
	OriginRepoFolder  = "repo_folder"
	OriginWebClip     = "web_clip"
	OriginCockpitCard = "cockpit_card"
)

// Motivos de um Documento ter sumido da origem (knowledge_documents.gone_reason):
// a leitura deu 404 ou 403.
const (
	GoneNaoExiste    = "nao_existe"
	GoneSemPermissao = "sem_permissao"
)

// KnowledgeInterest é um item da base (espaço, árvore, label ou página), um
// link colado ou uma sugestão. ProjectID nil = item global.
type KnowledgeInterest struct {
	ID         int64      `json:"id"`
	SourceID   int64      `json:"source_id"`
	ProjectID  *int64     `json:"project_id"`
	Kind       string     `json:"kind"`      // espaco, arvore, label ou pagina
	Value      string     `json:"value"`     // chave do espaço, id da página ou label
	SpaceKey   string     `json:"space_key"` // label presa a um espaço
	Origin     string     `json:"origin"`    // base, link ou sugestao
	Status     string     `json:"status"`    // ativo, sugerido ou recusado
	Title      string     `json:"title"`
	Reason     string     `json:"reason"`
	PageCount  int        `json:"page_count"`
	OverLimit  int        `json:"over_limit"` // páginas que ficaram de fora pelo limite
	LastFullAt *time.Time `json:"last_full_at"`
	LastError  string     `json:"last_error"`
	CreatedAt  time.Time  `json:"created_at"`
}

// KnowledgeDocument é uma página da curadoria. Blocks, Origins, Global e
// ProjectIDs são calculados na leitura: Origins traz textos prontos ("espaço
// ENG", "página Arquitetura e filhas", "label adr", "link colado"). ChangePct
// só vem no GetDocument, com versão pendente: quanto do texto mudou desde a
// referência (o pct de blocks.ChangedALot); senão 0.
type KnowledgeDocument struct {
	ID             int64      `json:"id"`
	SourceID       int64      `json:"source_id"`
	ExternalID     string     `json:"external_id"` // id da página no Confluence
	Title          string     `json:"title"`
	SpaceKey       string     `json:"space_key"`
	URL            string     `json:"url"`
	Version        int        `json:"version"`
	ModifiedAt     time.Time  `json:"modified_at"`
	Status         string     `json:"status"`        // Doc*
	ReviewReason   string     `json:"review_reason"` // Review* ou ""
	Origin         string     `json:"origin"`        // base, link ou busca
	RefVersion     *int       `json:"ref_version"`
	PendingVersion *int       `json:"pending_version"`
	Truncated      bool       `json:"truncated"`
	GoneAt         *time.Time `json:"gone_at"`
	GoneReason     string     `json:"gone_reason"` // Gone* ou ""
	FetchedAt      time.Time  `json:"fetched_at"`
	CreatedAt      time.Time  `json:"created_at"`
	Blocks         int        `json:"blocks"`
	Origins        []string   `json:"origins"`
	Global         bool       `json:"global"`
	ProjectIDs     []int64    `json:"project_ids"`
	ChangePct      int        `json:"change_pct"`
	// Campos do Second Brain 2.0
	DocKind         string   `json:"doc_kind"`
	AgentVisibility string   `json:"agent_visibility"`
	PathGlob        string   `json:"path_glob"`
	SyncScope       string   `json:"sync_scope"`
	ProjectID       *int64   `json:"project_id"`
	Summary         string   `json:"summary"`
	Body            string   `json:"body"`
	OriginRef       string   `json:"origin_ref"`
	Tags            []string `json:"tags"`
	Participants    []string `json:"participants"`
	Decisions       []string `json:"decisions"`
	Cards           []string `json:"cards"`
	StaleNote       string              `json:"stale_note"`
	UsedSessions    int                 `json:"used_sessions"`
	UsedCards       int                 `json:"used_cards"`
	Tokens          int                 `json:"tokens"`
	AutoLinks       []KnowledgeAutoLink `json:"auto_links"`
	Conflict        *KnowledgeConflict  `json:"conflict,omitempty"`
}

// KnowledgeAutoLink é uma conexão sugerida automaticamente pela triagem do Inbox.
type KnowledgeAutoLink struct {
	DocID int64  `json:"doc_id"`
	Title string `json:"title"`
}

// KnowledgeConflict indica possível contradição com um documento já ativo.
type KnowledgeConflict struct {
	DocID  int64  `json:"doc_id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// KnowledgeLink é uma aresta explícita no Grafo de Conhecimento.
type KnowledgeLink struct {
	ID        int64     `json:"id"`
	FromDocID int64     `json:"from_doc_id"`
	ToDocID   *int64    `json:"to_doc_id,omitempty"`
	ToCardKey string    `json:"to_card_key,omitempty"`
	Kind      string    `json:"kind"` // relates_to, supersedes, linked_card
	CreatedAt time.Time `json:"created_at"`
}

// KnowledgeRepoFolder é uma pasta de repositório monitorada pelo Second Brain.
type KnowledgeRepoFolder struct {
	ID           int64      `json:"id"`
	ProjectID    int64      `json:"project_id"`
	ProjectName  string     `json:"project_name"`
	RelPath      string     `json:"rel_path"`
	Enabled      bool       `json:"enabled"`
	DocCount     int        `json:"doc_count"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	LastError    string     `json:"last_error"`
	CreatedAt    time.Time  `json:"created_at"`
}

// KnowledgeGraphNode é um nó no Grafo de Conhecimento (doc, projeto, card ou memória/regra).
type KnowledgeGraphNode struct {
	ID           string   `json:"id"` // "doc:12", "proj:3", "card:NAC-158", "mem:4"
	NodeType     string   `json:"node_type"`
	DocID        *int64   `json:"doc_id,omitempty"`
	MemoryID     *int64   `json:"memory_id,omitempty"`
	ProjectID    *int64   `json:"project_id,omitempty"`
	CardKey      string   `json:"card_key,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Title        string   `json:"title"`
	Origin       string   `json:"origin,omitempty"`
	OriginRef    string   `json:"origin_ref,omitempty"`
	Visibility   string   `json:"visibility,omitempty"`
	PathGlob     string   `json:"path_glob,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	Rule         string   `json:"rule,omitempty"`
	DoText       string   `json:"do_text,omitempty"`
	ProjectName  string   `json:"project_name,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Tokens       int      `json:"tokens,omitempty"`
	DocCount     int      `json:"doc_count,omitempty"`
	UsedSessions int      `json:"used_sessions,omitempty"`
	UsedCards    int      `json:"used_cards,omitempty"`
	StaleNote    string   `json:"stale_note,omitempty"`
	UpdatedAt    string   `json:"updated_at,omitempty"`
}

// KnowledgeGraphEdge é uma aresta entre dois nós do Grafo de Conhecimento.
type KnowledgeGraphEdge struct {
	ID     int64  `json:"id,omitempty"`
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"` // project, relates_to, supersedes, card, tag
	Label  string `json:"label"`
}

// KnowledgeGraph é o grafo completo devolvido para a tela Grafo (Órbita Focal e Fluxo & Linhagem).
type KnowledgeGraph struct {
	Nodes []KnowledgeGraphNode `json:"nodes"`
	Edges []KnowledgeGraphEdge `json:"edges"`
}

// KnowledgeBriefing é o resumo executivo 1-clique gerado ao vivo para um projeto ou escopo.
type KnowledgeBriefing struct {
	ScopeName  string              `json:"scope_name"`
	TotalItems int                 `json:"total_items"`
	Decisions  []KnowledgeDocument `json:"decisions"`
	Meetings   []KnowledgeDocument `json:"meetings"`
	Rules      []Memory            `json:"rules"`
	DocRules   []KnowledgeDocument `json:"doc_rules"`
	Stale      []KnowledgeDocument `json:"stale"`
	Markdown   string              `json:"markdown"`
}

// KnowledgeBlock é um Bloco, com o endereço do documento de onde veio.
type KnowledgeBlock struct {
	ID            int64  `json:"id"`
	DocumentID    int64  `json:"document_id"`
	SectionN      int    `json:"section_n"`
	SectionPath   string `json:"section_path"` // Seção: "Arquitetura › Limites"
	SectionAnchor string `json:"section_anchor"`
	Ordinal       int    `json:"ordinal"`
	Text          string `json:"text"`
	Hash          string `json:"hash"`
	Archived      bool   `json:"archived"`
	DocTitle      string `json:"doc_title"`
	SpaceKey      string `json:"space_key"`
	URL           string `json:"url"`
	DocStatus     string `json:"doc_status"`
	ReviewReason  string `json:"review_reason"`
	Version       int    `json:"version"`
}

// KnowledgeSweep é uma linha do registro das varreduras. Scope "" = tudo;
// senão, o id do item. Status: rodando, ok, parcial, erro, sem_conexao ou
// sem_credencial.
type KnowledgeSweep struct {
	ID         int64      `json:"id"`
	Scope      string     `json:"scope"`
	Status     string     `json:"status"`
	Checked    int        `json:"checked"`
	Fetched    int        `json:"fetched"`
	Added      int        `json:"added"`
	Updated    int        `json:"updated"`
	ToReview   int        `json:"to_review"`
	Removed    int        `json:"removed"`
	Error      string     `json:"error"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// AskCitation liga o número [N] da resposta a um bloco.
type AskCitation struct {
	N       int   `json:"n"`
	BlockID int64 `json:"block_id"`
}

// KnowledgeAsk é uma pergunta ao Second Brain. Status: buscando, pronta, erro
// ou cancelada. BlockIDs são os blocos mandados ao agente.
type KnowledgeAsk struct {
	ID           int64         `json:"id"`
	ProjectID    *int64        `json:"project_id"`
	Question     string        `json:"question"`
	OnlyVerified bool          `json:"only_verified"`
	Agent        string        `json:"agent"` // claude ou kiro
	WentToSource bool          `json:"went_to_source"`
	Status       string        `json:"status"`
	Answer       string        `json:"answer"`
	Citations    []AskCitation `json:"citations"`
	BlockIDs     []int64       `json:"block_ids"`
	Error        string        `json:"error"`
	Cost         string        `json:"cost"` // "12.340 tokens" ou "0,4 crédito"
	StartedAt    time.Time     `json:"started_at"`
	FinishedAt   *time.Time    `json:"finished_at"`
}

// KnowledgeConnection é o estado da conexão com o Confluence, sem segredo.
// Site guarda a forma normalizada https://host (ex. https://empresa.atlassian.net).
// State é ok, token_recusado, sem_conexao ou sem_credencial; Since é desde
// quando o estado vale.
type KnowledgeConnection struct {
	Site    string     `json:"site"`
	Account string     `json:"account"`
	State   string     `json:"state"`
	Since   *time.Time `json:"since"`
}

// KnowledgeThreadScopes guarda filtros ativos de escopo numa thread de Conversar.
type KnowledgeThreadScopes struct {
	Kinds        []string `json:"kinds,omitempty"`
	DocIDs       []int64  `json:"doc_ids,omitempty"`
	OnlyVerified bool     `json:"only_verified,omitempty"`
}

// KnowledgeThread é uma conversa multi-turno persistida na aba Conversar 2.0.
type KnowledgeThread struct {
	ID           int64                 `json:"id"`
	ProjectID    *int64                `json:"project_id"`
	Title        string                `json:"title"`
	Agent        string                `json:"agent"` // local, claude, codex, kiro, agy
	Scopes       KnowledgeThreadScopes `json:"scopes"`
	MessageCount int                   `json:"message_count"`
	CreatedAt    time.Time             `json:"created_at"`
	UpdatedAt    time.Time             `json:"updated_at"`
}

// KnowledgeThreadMessage é uma mensagem (user ou assistant) com citações verificáveis.
type KnowledgeThreadMessage struct {
	ID        int64         `json:"id"`
	ThreadID  int64         `json:"thread_id"`
	Role      string        `json:"role"` // user | assistant
	Content   string        `json:"content"`
	Citations []AskCitation `json:"citations"`
	BlockIDs  []int64       `json:"block_ids"`
	Agent     string        `json:"agent"`
	Cost      string        `json:"cost"`
	Status    string        `json:"status"`
	Error     string        `json:"error"`
	CreatedAt time.Time     `json:"created_at"`
}
