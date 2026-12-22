// Package syncproto define o protocolo de sincronização entre o nobred (lado
// do dev) e o servidor do time. O retrato do card é montado campo a campo a
// partir destes tipos, nunca serializando os tipos internos de cada lado.
package syncproto

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Limites do retrato, em caracteres (runes). O servidor do time recusa o que
// passar daqui e o nobred corta antes de enviar: a fonte é uma só.
const (
	MaxTitle     = 200  // título (uma linha só)
	MaxText      = 4000 // objetivo, critério de pronto, onde parei, como testar, decisão, pendência
	MaxQuestion  = 2000 // pergunta e resposta
	MaxShort     = 200  // branch, motivo da pausa, bloqueado por
	MaxPath      = 500  // caminho de arquivo essencial
	MaxLines     = 120  // linhas de arquivo essencial
	MaxLabel     = 120  // agente e modelo da sessão
	MaxListItems = 200  // itens de cada lista (decisões, arquivos, pendências, sessões, perguntas)
)

// MaxPlanTasks é o teto de tarefas do plano de um card.
const MaxPlanTasks = MaxListItems

// MaxSnapshotBytes é o teto do corpo de um envio de card. Cobre o pior caso:
// todas as listas cheias e todo texto no limite, com cada caractere virando 6
// bytes no JSON (\u003c, \u0001). Ver TestMaxSnapshotBytesCobreOPiorCaso.
const MaxSnapshotBytes = 32 << 20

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
// ServerID, quando preenchido, aponta para uma pergunta que nasceu no servidor
// do time (produto -> dev) e foi respondida localmente.
type Question struct {
	LocalID  int64  `json:"local_id"`
	ServerID int64  `json:"server_id,omitempty"`
	Text     string `json:"text"`
	Answer   string `json:"answer"`
	// Campos novos, todos opcionais: um nobred antigo não manda.
	AddressedTo string     `json:"addressed_to,omitempty"` // "" = dev
	AskedAt     *time.Time `json:"asked_at,omitempty"`
	AnsweredAt  *time.Time `json:"answered_at,omitempty"`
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
	ActiveS    *int64     `json:"active_s,omitempty"` // nil = não medido
}

// PlanTask é uma tarefa do plano do card.
type PlanTask struct {
	N      int    `json:"n"`
	Title  string `json:"title"`  // até MaxTitle
	Status string `json:"status"` // a_fazer | em_andamento | em_revisao | concluida
}

// Plan é o plano do card: contagem e tarefas.
type Plan struct {
	Done  int        `json:"done"`
	Total int        `json:"total"`
	Risk  string     `json:"risk,omitempty"` // baixo | medio | alto | ""
	Tasks []PlanTask `json:"tasks"`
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
	Plan              *Plan      `json:"plan,omitempty"` // nil = card sem plano
}

// Snapshot é o retrato de um card local. Title, Goal e DoneWhen nil = não
// mudaram no local desde o último envio. TeamKey é a chave do time que o
// nobred já conhece para o card (vazia no primeiro envio): com ela, um
// dispositivo novo do mesmo membro assume o card em vez de criar outro.
type Snapshot struct {
	ProjectID int64         `json:"project_id"`
	LocalKey  string        `json:"local_key"`
	TeamKey   string        `json:"team_key,omitempty"`
	Title     *ProductField `json:"title,omitempty"`
	Goal      *ProductField `json:"goal,omitempty"`
	DoneWhen  *ProductField `json:"done_when,omitempty"`
	Column    domain.Column `json:"column"`
	Live      bool          `json:"live"`
	Dev       Dev           `json:"dev"`
	Questions []Question    `json:"questions"`
	// Campos de produto: nil (ou Points sem Set) = o nobred não mandou, e o
	// servidor não muda nada. EpicKey "" = sem épico.
	Type     *string   `json:"type,omitempty"`
	EpicKey  *string   `json:"epic_key,omitempty"`
	Priority *string   `json:"priority,omitempty"`
	Points   OptPoints `json:"points,omitzero"`
	Labels   *[]string `json:"labels,omitempty"`
	// ColumnAt é a hora local em que o card entrou na coluna atual.
	ColumnAt *time.Time `json:"column_at,omitempty"`
	// ServerMoveSeen é o ServerMoveID do último movimento do servidor (aprovar
	// ou devolver) que este dispositivo já aplicou; 0 = nenhum. nil = nobred
	// antigo, que não conhece a confirmação: o servidor segue a regra antiga.
	ServerMoveSeen *int64 `json:"server_move_seen,omitempty"`
}

// OptPoints distingue pontos ausentes, null ("sem pontos") e número no JSON.
type OptPoints struct {
	Set   bool     // o campo veio no JSON
	Value *float64 // nil = "sem pontos"
}

// MarshalJSON escreve null para "sem pontos" e o número nos demais casos.
func (p OptPoints) MarshalJSON() ([]byte, error) {
	if p.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*p.Value)
}

// UnmarshalJSON marca o campo como enviado; null vira Value nil.
func (p *OptPoints) UnmarshalJSON(b []byte) error {
	p.Set = true
	if string(b) == "null" {
		p.Value = nil
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	p.Value = &v
	return nil
}

// IsZero faz o omitzero esconder o campo quando não foi enviado.
func (p OptPoints) IsZero() bool { return !p.Set }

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

// NormalizeServerURL dá a forma única da URL do servidor do time, para dizer se
// duas URLs são o mesmo servidor: esquema e host em minúsculas, sem a porta
// padrão (80 em http, 443 em https), localhost como 127.0.0.1 (só em http),
// sem barra final, sem query e sem fragmento. Recusa o que CheckServerURL
// recusa e URL com usuário ou senha.
func NormalizeServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if err := CheckServerURL(raw); err != nil {
		return "", err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.User != nil {
		return "", errors.New("tire usuário e senha da URL")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "localhost" && scheme == "http" {
		// Só em http: em https o host fica como está, para a verificação TLS
		// bater com um certificado emitido para localhost.
		host = "127.0.0.1"
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	hostport := host
	switch {
	case port != "":
		hostport = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		hostport = "[" + host + "]" // IPv6
	}
	out := url.URL{Scheme: scheme, Host: hostport, Path: strings.TrimRight(u.Path, "/"),
		RawPath: strings.TrimRight(u.RawPath, "/")}
	return out.String(), nil
}

// ServerKey é a chave para comparar servidores: a URL normalizada ou, se ela
// não normaliza (ex.: gravada por versão antiga), o texto sem espaços nem
// barra final.
func ServerKey(raw string) string {
	if u, err := NormalizeServerURL(raw); err == nil {
		return u
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}
