package syncproto

import (
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// RemoteCard é o retrato de um card do servidor do time que desce para o
// Cockpit local do engenheiro (GET /api/sync/v1/cards).
type RemoteCard struct {
	Key            string        `json:"key"`
	ProjectID      int64         `json:"project_id"`
	Title          ProductField  `json:"title"`
	Goal           ProductField  `json:"goal"`
	DoneWhen       ProductField  `json:"done_when"`
	Column         domain.Column `json:"column"`
	ServerMoveFrom string        `json:"server_move_from,omitempty"`
	// ServerMoveID identifica o movimento do servidor ainda não confirmado pelo
	// dispositivo (só vem com ServerMoveFrom); 0 = servidor antigo.
	ServerMoveID  int64             `json:"server_move_id,omitempty"`
	Type          string            `json:"type"`
	Priority      string            `json:"priority"`
	Points        *float64          `json:"points"`
	Labels        []string          `json:"labels"`
	EpicKey       string            `json:"epic_key,omitempty"`
	AssigneeID    *int64            `json:"assignee_id,omitempty"`
	AssigneeName  string            `json:"assignee_name,omitempty"`
	OwnerDeviceID *int64            `json:"owner_device_id,omitempty"`
	LocalCardID   *int64            `json:"local_card_id,omitempty"`
	IsItem        bool              `json:"is_item,omitempty"`
	CanceledAt    *time.Time        `json:"canceled_at,omitempty"`
	Criteria      []RemoteCriterion `json:"criteria,omitempty"`
	Questions     []RemoteQuestion  `json:"questions,omitempty"`
}

// RemoteCriterion é um critério de aceite do card no servidor do time.
type RemoteCriterion struct {
	Pos       int        `json:"pos"`
	Text      string     `json:"text"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

// RemoteQuestion é uma pergunta do card no servidor do time. LocalID só vem
// preenchido quando a pergunta nasceu neste dispositivo.
type RemoteQuestion struct {
	ServerID    int64      `json:"server_id"`
	LocalID     *int64     `json:"local_id,omitempty"`
	Text        string     `json:"text"`
	AddressedTo string     `json:"addressed_to"`
	AskedBySide string     `json:"asked_by_side"`
	AskedAt     *time.Time `json:"asked_at,omitempty"`
	Answer      string     `json:"answer"`
	AnsweredAt  *time.Time `json:"answered_at,omitempty"`
}
