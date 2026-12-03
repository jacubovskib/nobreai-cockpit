package knowledge

import (
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Store são os métodos de *store.Store que o pacote usa. Quem precisar de
// mais (o Service, a pergunta) acrescenta aqui.
type Store interface {
	GetSettings() (domain.Settings, error)

	// Fonte, conexão e registro das varreduras.
	EnsureKnowledgeSource(site string, now time.Time) (int64, error)
	GetKnowledgeConnection() (domain.KnowledgeConnection, error)
	PutKnowledgeConnection(c domain.KnowledgeConnection) error
	StartSweep(scope string, now time.Time) (sw domain.KnowledgeSweep, running bool, err error)
	FinishSweep(sw domain.KnowledgeSweep, now time.Time) error
	FailRunningSweeps(now time.Time) error
	ListSweeps(n int) ([]domain.KnowledgeSweep, error)

	// Itens da base e documentos da curadoria.
	ListInterests() ([]domain.KnowledgeInterest, error)
	SetInterestStats(id int64, pageCount, overLimit int, lastFullAt *time.Time, lastErr string) error
	DocStates(externalIDs []string) (map[string]store.DocState, error)
	GetDocument(id int64) (doc domain.KnowledgeDocument, current, pending []domain.KnowledgeBlock, err error)
	ApplyPage(in store.PageInput, now time.Time) (docID int64, res store.ApplyResult, err error)
	LinkInterest(docID, interestID int64) error
	UnlinkMissing(interestID int64, keep []string) (unlinked []int64, err error)
	DropUncovered(docIDs []int64) (removed int, err error)
	MarkGone(docID int64, reason string, now time.Time) error
	PurgeKnowledge(now time.Time) (removed int, err error)
	KnowledgeCounts() (pages, toReview int, err error)

	// Do Service: os itens que o usuário põe e tira, e o estado.
	AddInterest(in domain.KnowledgeInterest, now time.Time) (domain.KnowledgeInterest, error)
	RemoveInterest(id int64, dry bool) (pagesOut int, err error)
	LastSweep(okOnly bool) (*domain.KnowledgeSweep, error)
	WipeKnowledge() error
}

var _ Store = (*store.Store)(nil)
