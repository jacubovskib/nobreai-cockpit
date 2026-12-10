package domain

import "time"

// ConflictRule diz quem vence quando o card do Cockpit e o cartão do Trello
// mudaram os dois desde a última sincronização.
type ConflictRule string

const (
	ConflictCockpit ConflictRule = "cockpit" // vale o que está no Cockpit
	ConflictTrello  ConflictRule = "trello"  // vale o que está no Trello
	ConflictRecent  ConflictRule = "recent"  // vale a mudança mais recente
)

// ValidConflictRule diz se r é uma das regras conhecidas.
func ValidConflictRule(r ConflictRule) bool {
	switch r {
	case ConflictCockpit, ConflictTrello, ConflictRecent:
		return true
	}
	return false
}

// TrelloBoard é o vínculo de um projeto com um quadro do Trello. Os três
// grupos de conflito vazios significam "usar Conflict".
type TrelloBoard struct {
	ProjectID      int64        `json:"project_id"`
	AccountID      int64        `json:"account_id"`
	BoardID        string       `json:"board_id"`
	BoardName      string       `json:"board_name"`
	SendEnabled    bool         `json:"send_enabled"`
	DryRun         bool         `json:"dry_run"`
	Conflict       ConflictRule `json:"conflict"`
	ConflictColumn ConflictRule `json:"conflict_column"`
	ConflictText   ConflictRule `json:"conflict_text"`
	ConflictPeople ConflictRule `json:"conflict_people"`
	ImportedAt     *time.Time   `json:"imported_at"`
	CreatedAt      time.Time    `json:"-"`
}

// TrelloList é uma lista do quadro e a coluna do Cockpit que ela alimenta
// (Column == nil: pendente, os cartões dela não entram).
type TrelloList struct {
	ProjectID int64   `json:"project_id"`
	ListID    string  `json:"list_id"`
	Name      string  `json:"name"`
	Column    *Column `json:"column"`
	Primary   bool    `json:"primary"`
	Closed    bool    `json:"closed"`
}

// TrelloMember é um membro do quadro e a pessoa do Cockpit que ele representa.
type TrelloMember struct {
	ProjectID int64  `json:"project_id"`
	MemberID  string `json:"member_id"`
	Username  string `json:"username"`
	FullName  string `json:"full_name"`
	Assignee  string `json:"assignee"`
}
