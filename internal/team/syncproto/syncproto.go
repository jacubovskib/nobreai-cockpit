// Package syncproto define o protocolo de sincronização entre o nobred (lado
// do dev) e o servidor do time. O retrato do card é montado campo a campo a
// partir destes tipos, nunca serializando os tipos internos de cada lado.
package syncproto

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// ProductField é um campo de produto com a data da última edição local.
type ProductField struct {
	Value string    `json:"value"`
	At    time.Time `json:"at"`
}

// Decision é uma decisão registrada no card.
type Decision struct {
	What string    `json:"what"`
	Why  string    `json:"why"`
	At   time.Time `json:"at"`
}

// File é um arquivo essencial do card.
type File struct {
	Path  string `json:"path"`
	Lines string `json:"lines"`
	Why   string `json:"why"`
}

// Todo é uma pendência do card.
type Todo struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Question é uma pergunta do dev; LocalID é o id dela no nobred.
type Question struct {
	LocalID int64  `json:"local_id"`
	Text    string `json:"text"`
	Answer  string `json:"answer"`
}

// Session resume uma sessão. Ponteiros nil nos tokens e no custo significam
// "não compartilhado".
type Session struct {
	Agent      string     `json:"agent"`
	Model      string     `json:"model"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	DurationS  int64      `json:"duration_s"`
	Input      *int64     `json:"input"`
	Output     *int64     `json:"output"`
	CacheRead  *int64     `json:"cache_read"`
	CacheWrite *int64     `json:"cache_write"`
	CostUSD    *float64   `json:"cost_usd"`
}

// Dev são os campos cujo dono é o nobred do dispositivo dono do card.
type Dev struct {
	WhereStopped      string     `json:"where_stopped"`
	WhereStoppedAt    *time.Time `json:"where_stopped_at"`
	HowToTest         string     `json:"how_to_test"`
	Branch            string     `json:"branch"`
	PauseReason       string     `json:"pause_reason"`
	BlockedBy         string     `json:"blocked_by"`
	HandoffIncomplete bool       `json:"handoff_incomplete"`
	Decisions         []Decision `json:"decisions"`
	Files             []File     `json:"files"`
	Todos             []Todo     `json:"todos"`
	Sessions          []Session  `json:"sessions"`
	CostUSD           *float64   `json:"cost_usd"`
}

// Snapshot é o retrato de um card local. Title, Goal e DoneWhen nil = não
// mudaram no local desde o último envio.
type Snapshot struct {
	ProjectID int64         `json:"project_id"`
	LocalKey  string        `json:"local_key"`
	Title     *ProductField `json:"title,omitempty"`
	Goal      *ProductField `json:"goal,omitempty"`
	DoneWhen  *ProductField `json:"done_when,omitempty"`
	Column    domain.Column `json:"column"`
	Live      bool          `json:"live"`
	Dev       Dev           `json:"dev"`
	Questions []Question    `json:"questions"`
}

// TeamProject é um projeto do servidor do time.
type TeamProject struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	RepoURL string `json:"repo_url"`
}

// PushResult é a resposta de um envio: a chave do card no time.
type PushResult struct {
	Key string `json:"key"`
}

// CheckServerURL aceita https, ou http só em loopback (testes locais).
func CheckServerURL(raw string) error {
	erro := errors.New("use https (ou localhost para testes)")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return erro
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
	}
	return erro
}

// isLoopbackHost diz se o host é local (localhost, 127.0.0.0/8 ou ::1).
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
