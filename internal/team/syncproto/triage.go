package syncproto

import "time"

// TriageTask é um card atribuído a um engenheiro no servidor do time que
// aguarda resumo técnico pelo agente local do dispositivo (nobred).
type TriageTask struct {
	TriageID        int64     `json:"triage_id"`
	CardKey         string    `json:"card_key"`
	ProjectID       int64     `json:"project_id"`
	ProjectName     string    `json:"project_name"`
	RepoURL         string    `json:"repo_url"`
	Title           string    `json:"title"`
	Goal            string    `json:"goal"`
	DoneWhen        string    `json:"done_when"`
	Criteria        []string  `json:"criteria"`
	RequestedByName string    `json:"requested_by_name"`
	RequestedAt     time.Time `json:"requested_at"`
}

// TriageUpdate é o relatório que o nobred envia ao servidor do time durante e
// ao concluir o resumo técnico.
type TriageUpdate struct {
	Status  string `json:"status"` // summarizing | done | error
	Summary string `json:"summary,omitempty"`
	Error   string `json:"error,omitempty"`
}
