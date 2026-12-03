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
