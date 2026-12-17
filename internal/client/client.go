// Package client é o cliente HTTP do nobred usado pelo CLI `nobre`.
package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/proc"
	"github.com/nobretech/nobreai-cockpit/internal/teamsync"
	"github.com/nobretech/nobreai-cockpit/internal/workspaces"
)

// Timeout é o prazo de cada chamada.
const Timeout = 2 * time.Second

// AgentPIDHeader identifica o processo do agente nas rotas /api/me.
const AgentPIDHeader = "X-Nobre-Agent-PID"

// AgentSessionHeader leva `<agente>:<id>` da variável de sessão do agente,
// para quando o PID não acha a sessão.
const AgentSessionHeader = "X-Nobre-Agent-Session"

// agentSessionFromEnv devolve `<agente>:<valor>` da primeira variável de
// sessão presente (agentes em ordem alfabética, para ser determinístico).
func agentSessionFromEnv() string {
	envs := agents.SessionEnvs()
	names := make([]string, 0, len(envs))
	for n := range envs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if v := os.Getenv(envs[n]); v != "" {
			return n + ":" + v
		}
	}
	return ""
}

// Client fala com o nobred. PID é o processo do agente (0 = desconhecido).
type Client struct {
	base string
	hc   *http.Client
	PID  int
}

// New cria um cliente para addr (host:porta). O PID do agente vem de
// NOBRE_AGENT_PID ou da árvore de processos (DetectAgentPID).
func New(addr string) *Client {
	return &Client{base: "http://" + addr, hc: &http.Client{Timeout: Timeout}, PID: DetectAgentPID()}
}

// NewBare é New sem a detecção do PID do agente (que percorre /proc): para
// chamadas com prazo curto, como a da status line.
func NewBare(addr string) *Client {
	return &Client{base: "http://" + addr, hc: &http.Client{Timeout: Timeout}}
}

// PlanLimits envia ao daemon o JSON {session_id, rate_limits} da status line.
func (c *Client) PlanLimits(ctx context.Context, body any) error {
	return c.Do(ctx, "POST", "/api/plan-limits", body, nil)
}

// DetectAgentPID: NOBRE_AGENT_PID tem prioridade; senão sobe a árvore de
// processos a partir do pai atual procurando os nomes de todos os adaptadores.
// Não achar devolve 0.
func DetectAgentPID() int {
	if v := os.Getenv("NOBRE_AGENT_PID"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return findAgentPID(proc.Root, os.Getppid(), agents.Static())
}

// findAgentPID sobe a árvore de processos de root a partir de start.
func findAgentPID(root string, start int, names []string) int {
	pid, err := proc.FindAgentAncestor(root, start, names)
	if err != nil {
		return 0
	}
	return pid
}

// APIError é uma resposta de erro do daemon.
type APIError struct {
	Status  int
	Message string
	// Code identifica a recusa quando o cliente precisa distingui-la
	// (ex.: domain.CodeCardArchived); vazio nas demais.
	Code string
}

func (e *APIError) Error() string { return e.Message }

// Do chama a API: in vira o corpo JSON (se não nil) e a resposta 2xx é
// decodificada em out (se não nil).
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.PID > 0 {
		req.Header.Set(AgentPIDHeader, strconv.Itoa(c.PID))
	}
	if v := agentSessionFromEnv(); v != "" {
		req.Header.Set(AgentSessionHeader, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("não consegui falar com o nobred em %s (ele está rodando?): %w", req.URL.Host, errors.Unwrap(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		msg := http.StatusText(resp.StatusCode)
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return &APIError{Status: resp.StatusCode, Message: msg, Code: e.Code}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Hook envia um HookCall ao adaptador do agente.
func (c *Client) Hook(ctx context.Context, agent string, call adapter.HookCall) (adapter.HookReply, error) {
	var r adapter.HookReply
	err := c.Do(ctx, "POST", "/api/hooks/"+url.PathEscape(agent), call, &r)
	return r, err
}

// StatusCard é o card do agente em `nobre status`.
type StatusCard struct {
	domain.Card
	ProjectName string `json:"project_name"`
	ParentKey   string `json:"parent_key"`
	ParentTitle string `json:"parent_title"`
	Children    *struct {
		Total int `json:"total"`
		Done  int `json:"done"`
	} `json:"children"`
	Readiness domain.ReadinessResult `json:"readiness"`
	Content   domain.Content         `json:"content"`
}

// Status é a resposta de GET /api/me/status.
type Status struct {
	Session domain.Session `json:"session"`
	Card    *StatusCard    `json:"card"`
}

// Status devolve a sessão do agente e o card ligado a ela (nil se não houver).
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	return s, c.Do(ctx, "GET", "/api/me/status", nil, &s)
}

// CardFields são os campos de tipo, pai, prioridade, labels e points de um card.
// Campo vazio não vai no corpo (o servidor não muda); ParentKey "" tira o pai;
// ClearLabels esvazia a lista de labels; ClearPoints tira a estimativa.
type CardFields struct {
	Type, Priority string
	ParentKey      *string
	Labels         []string
	Points         *float64
	ClearLabels    bool
	ClearPoints    bool
}

func (f CardFields) body() map[string]any {
	b := map[string]any{}
	if f.Type != "" {
		b["type"] = f.Type
	}
	if f.Priority != "" {
		b["priority"] = f.Priority
	}
	if f.ParentKey != nil {
		b["parent_key"] = *f.ParentKey
	}
	switch {
	case f.ClearLabels:
		b["labels"] = []string{}
	case len(f.Labels) > 0:
		b["labels"] = f.Labels
	}
	switch {
	case f.ClearPoints:
		b["points"] = nil
	case f.Points != nil:
		b["points"] = *f.Points
	}
	return b
}

// CreatedCard é o card criado por nobre start ou nobre card add. ProjectLabel
// vem preenchido quando o projeto não é o da sessão; LinkedRepo e LinkedGroup,
// quando o comando cadastrou o repositório no grupo (LinkedDir é o nome da
// pasta, se o projeto entrou com outro nome); LinkRefused é o repositório que
// o grupo LinkedGroup recusou (o card ficou no grupo).
type CreatedCard struct {
	domain.Card
	ProjectLabel string `json:"project_label"`
	LinkedRepo   string `json:"linked_repo"`
	LinkedGroup  string `json:"linked_group"`
	LinkedDir    string `json:"linked_dir"`
	LinkRefused  string `json:"link_refused"`
}

// Start cria um card e liga a sessão a ele. cwd é a pasta onde o comando
// rodou (o daemon escolhe o projeto por ela); vazio não vai no corpo e vale o
// projeto da sessão.
func (c *Client) Start(ctx context.Context, title, goal, doneWhen, cwd string, f CardFields) (CreatedCard, error) {
	var card CreatedCard
	body := f.body()
	body["title"], body["goal"], body["done_when"] = title, goal, doneWhen
	if cwd != "" {
		body["cwd"] = cwd
	}
	err := c.Do(ctx, "POST", "/api/me/start", body, &card)
	return card, err
}

// CardSetResult é o card depois de `nobre card set`, com a chave do épico pai.
type CardSetResult struct {
	domain.Card
	ParentKey string `json:"parent_key"`
}

// CardSet muda tipo, pai, prioridade, labels e points do card key (vazio = o
// card da sessão).
func (c *Client) CardSet(ctx context.Context, key string, f CardFields) (CardSetResult, error) {
	var out CardSetResult
	body := f.body()
	if key != "" {
		body["key"] = key
	}
	return out, c.Do(ctx, "POST", "/api/me/card-set", body, &out)
}

// Resume liga a sessão ao card e devolve o pacote em markdown.
func (c *Client) Resume(ctx context.Context, key string, force bool) (string, error) {
	var out struct {
		Markdown string `json:"markdown"`
	}
	err := c.Do(ctx, "POST", "/api/me/resume", map[string]any{"key": key, "force": force}, &out)
	return out.Markdown, err
}

// Me faz uma escrita simples numa rota /api/me/<action>.
func (c *Client) Me(ctx context.Context, action string, body any) error {
	return c.Do(ctx, "POST", "/api/me/"+action, body, nil)
}

// Ask registra uma pergunta em aberto e devolve a pergunta criada; toProduct a endereça a produto.
func (c *Client) Ask(ctx context.Context, text string, toProduct bool) (domain.Question, error) {
	var q domain.Question
	body := map[string]string{"text": text}
	if toProduct {
		body["to"] = "product"
	}
	err := c.Do(ctx, "POST", "/api/me/ask", body, &q)
	return q, err
}

// AnswerQuestion registra a resposta de uma pergunta do card da sessão e
// devolve o destino da pergunta ("dev" ou "product"; vazio num daemon antigo).
func (c *Client) AnswerQuestion(ctx context.Context, id int64, answer string) (addressedTo string, err error) {
	var out struct {
		AddressedTo string `json:"addressed_to"`
	}
	err = c.Do(ctx, "POST", "/api/me/answer", map[string]any{"id": id, "answer": answer}, &out)
	return out.AddressedTo, err
}

// Block marca o card que bloqueia o card da sessão (key vazia limpa) e devolve o card.
func (c *Client) Block(ctx context.Context, key, why string) (domain.Card, error) {
	body := map[string]string{"key": key}
	if why != "" {
		body["why"] = why
	}
	var card domain.Card
	err := c.Do(ctx, "POST", "/api/me/block", body, &card)
	return card, err
}

// IntegrationRemoved avisa o daemon de que a integração foi removida de
// propósito (o monitor não deve alertar).
func (c *Client) IntegrationRemoved(ctx context.Context, keys []string, origin string) error {
	return c.Do(ctx, "POST", "/api/integration/removed", map[string]any{"keys": keys, "origin": origin}, nil)
}

// SetBranch informa o branch de trabalho do card da sessão.
func (c *Client) SetBranch(ctx context.Context, branch string) error {
	return c.Do(ctx, "POST", "/api/me/branch", map[string]string{"branch": branch}, nil)
}

// SetApp move o card da sessão para um app (sub-projeto) ou, com geral, de volta ao projeto principal.
func (c *Client) SetApp(ctx context.Context, app string, geral bool) (domain.Card, error) {
	var card domain.Card
	body := map[string]any{"app": app, "geral": geral}
	err := c.Do(ctx, "POST", "/api/me/app", body, &card)
	return card, err
}

// SetProjectBase grava o branch base de um projeto.
func (c *Client) SetProjectBase(ctx context.Context, id int64, base string) error {
	return c.Do(ctx, "PATCH", "/api/projects/"+strconv.FormatInt(id, 10), map[string]string{"base_branch": base}, nil)
}

// AddProject cadastra um projeto.
// Reassigned é quantas sessões abertas foram religadas ao projeto.
func (c *Client) AddProject(ctx context.Context, name, path string) (AddedProject, error) {
	var p AddedProject
	err := c.Do(ctx, "POST", "/api/projects", map[string]string{"name": name, "path": path}, &p)
	return p, err
}

// Moved é o histórico que passou do pai para o filho ao ligar os dois.
type Moved struct {
	Sessions int `json:"sessions"`
	Cards    int `json:"cards"`
}

// AddChildProject cadastra um sub-projeto de parentID.
func (c *Client) AddChildProject(ctx context.Context, name, path string, parentID int64) (AddedProject, error) {
	var p AddedProject
	err := c.Do(ctx, "POST", "/api/projects", map[string]any{"name": name, "path": path, "parent_id": parentID}, &p)
	return p, err
}

// AddGroup cadastra um grupo: projeto principal sem pasta.
func (c *Client) AddGroup(ctx context.Context, name string) (AddedProject, error) {
	var p AddedProject
	err := c.Do(ctx, "POST", "/api/projects", map[string]string{"name": name}, &p)
	return p, err
}

// FolderScan espelha GET /api/fs/scan: o que a pasta é e os repositórios dentro.
type FolderScan struct {
	Path string `json:"path"`
	Git  bool   `json:"git"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Registered é o projeto já cadastrado nessa pasta (nil se não há).
	Registered  *domain.Project `json:"registered"`
	Suggestions []struct {
		workspaces.Suggestion
		Registered *domain.Project `json:"registered"`
		Blocked    string          `json:"blocked"`
	} `json:"suggestions"`
}

// ScanFolder pergunta ao daemon o que há na pasta path.
func (c *Client) ScanFolder(ctx context.Context, path string) (FolderScan, error) {
	var s FolderScan
	return s, c.Do(ctx, "GET", "/api/fs/scan?path="+url.QueryEscape(path), nil, &s)
}

// BatchResult é a resposta de POST /api/projects/batch.
type BatchResult struct {
	Project  domain.Project   `json:"project"`
	Children []domain.Project `json:"children"`
	Moved    Moved            `json:"moved"`
}

// BatchChild é um filho do lote: a pasta e o nome. AutoName, sem nome, deixa
// o daemon usar o da pasta e trocá-lo por um distinto se já existe no grupo
// (o daemon antigo ignora o campo e recusa o lote com nome repetido).
type BatchChild struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	AutoName bool   `json:"auto_name,omitempty"`
}

// ProjectsBatch cadastra o principal de path (grupo, se a pasta não é git; o
// que já existe é reaproveitado) e liga os filhos; é o que o nobre project add
// faz numa pasta de repositórios.
func (c *Client) ProjectsBatch(ctx context.Context, name, path string, children []BatchChild) (BatchResult, error) {
	var r BatchResult
	if children == nil {
		children = []BatchChild{}
	}
	err := c.Do(ctx, "POST", "/api/projects/batch", map[string]any{"name": name, "path": path, "children": children}, &r)
	return r, err
}

// SetProjectParent liga o projeto id ao pai (nil desliga).
func (c *Client) SetProjectParent(ctx context.Context, id int64, parentID *int64) (Moved, error) {
	var out struct {
		Moved Moved `json:"moved"`
	}
	err := c.Do(ctx, "PATCH", "/api/projects/"+strconv.FormatInt(id, 10), map[string]any{"parent_id": parentID}, &out)
	return out.Moved, err
}

// Projects lista os projetos.
func (c *Client) Projects(ctx context.Context) ([]domain.Project, error) {
	var ps []domain.Project
	return ps, c.Do(ctx, "GET", "/api/projects", nil, &ps)
}

// ScanBranch, ScanPlan, ScanSession e ScanCard espelham GET /api/projects/{id}/scan.
type ScanBranch struct {
	Name       string    `json:"name"`
	Subject    string    `json:"subject"`
	Worktree   string    `json:"worktree"`
	LastCommit time.Time `json:"last_commit"`
	Ahead      int       `json:"ahead"`
	Recent     bool      `json:"recent"`
}

type ScanPlan struct {
	Path     string    `json:"path"`
	Open     int       `json:"open"`
	Done     int       `json:"done"`
	Modified time.Time `json:"modified"`
}

type ScanSession struct {
	ID        string     `json:"id"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	Branch    string     `json:"branch"`
	Cwd       string     `json:"cwd"`
	CostUSD   float64    `json:"cost_usd"`
}

type ScanCard struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Column string `json:"column"`
	Branch string `json:"branch"`
}

// Scan é o levantamento do histórico de um projeto.
type Scan struct {
	Repo     string        `json:"repo"`
	Base     string        `json:"base"`
	Branches []ScanBranch  `json:"branches"`
	Plans    []ScanPlan    `json:"plans"`
	Sessions []ScanSession `json:"sessions"`
	Cards    []ScanCard    `json:"cards"`

	Suggestions []workspaces.Suggestion `json:"suggestions"`
}

// ScanProject pede o levantamento só de leitura do projeto.
func (c *Client) ScanProject(ctx context.Context, id int64) (Scan, error) {
	var s Scan
	return s, c.Do(ctx, "GET", "/api/projects/"+strconv.FormatInt(id, 10)+"/scan", nil, &s)
}

// DismissSuggestions recusa sugestões de sub-projeto (rels relativos à raiz).
func (c *Client) DismissSuggestions(ctx context.Context, id int64, rels []string) error {
	return c.Do(ctx, "POST", "/api/projects/"+strconv.FormatInt(id, 10)+"/suggestions/dismiss", map[string][]string{"rels": rels}, nil)
}

// AddCard cria um card sem ligar a sessão a ele: no projeto da pasta
// in["cwd"] (onde o comando rodou), se ela veio; senão, no da sessão.
func (c *Client) AddCard(ctx context.Context, in map[string]string, f CardFields) (CreatedCard, error) {
	var card CreatedCard
	body := f.body()
	for k, v := range in {
		body[k] = v
	}
	return card, c.Do(ctx, "POST", "/api/me/cards", body, &card)
}

// Prompts lista os prompts.
func (c *Client) Prompts(ctx context.Context) ([]domain.Prompt, error) {
	var ps []domain.Prompt
	return ps, c.Do(ctx, "GET", "/api/prompts", nil, &ps)
}

// RenderPrompt renderiza o prompt (com as variáveis do card, se informado) e marca o uso.
func (c *Client) RenderPrompt(ctx context.Context, slug, card string) (string, error) {
	var out struct {
		Text string `json:"text"`
	}
	err := c.Do(ctx, "POST", "/api/prompts/"+url.PathEscape(slug)+"/render", map[string]any{"card": card, "use": true}, &out)
	return out.Text, err
}

// SavePrompt cria um prompt.
func (c *Client) SavePrompt(ctx context.Context, p domain.Prompt) (domain.Prompt, error) {
	var out domain.Prompt
	err := c.Do(ctx, "POST", "/api/prompts", p, &out)
	return out, err
}

// AddedProject é a resposta de AddProject: o projeto e as sessões religadas.
type AddedProject struct {
	domain.Project
	Reassigned  int                     `json:"reassigned"`
	Moved       Moved                   `json:"moved"`
	Suggestions []workspaces.Suggestion `json:"suggestions"`
	// AttachedTo é o grupo a que o daemon ligou o projeto por conta própria
	// (a pasta fica dentro da pasta do grupo e nenhum pai foi informado).
	AttachedTo string `json:"attached_to"`
	// NotAttached é o grupo da pasta a que o projeto não foi ligado porque o
	// nome escolhido já existe nele.
	NotAttached string `json:"not_attached"`
}

// RememberResult é a memória gravada por `nobre lembrar` e as parecidas que já existiam.
type RememberResult struct {
	domain.Memory
	Scope   string `json:"scope"` // app, raiz ou global
	Similar []struct {
		ID   int64  `json:"id"`
		Rule string `json:"rule"`
	} `json:"similar"`
}

// Remember grava uma memória para a sessão: ativa no escopo projeto ou raiz;
// global vira candidata, à espera da aprovação do usuário.
func (c *Client) Remember(ctx context.Context, rule, do, category, scope string) (RememberResult, error) {
	var r RememberResult
	err := c.Do(ctx, "POST", "/api/me/remember", map[string]string{"rule": rule, "do": do, "category": category, "scope": scope}, &r)
	return r, err
}

// SessionMemory é uma memória que vale para a sessão, com o escopo (app, raiz ou global).
type SessionMemory struct {
	domain.Memory
	Scope string `json:"scope"`
}

// Memories lista as memórias ativas da sessão, filtradas por termo (vazio = todas).
func (c *Client) Memories(ctx context.Context, term string) ([]SessionMemory, error) {
	var out []SessionMemory
	err := c.Do(ctx, "GET", "/api/me/memories?q="+url.QueryEscape(term), nil, &out)
	return out, err
}

// TeamTimeout é o prazo das chamadas /api/team*: o nobred conversa com o
// servidor do time (até 15 s) antes de responder.
const TeamTimeout = 20 * time.Second

// teamClient devolve uma cópia com o prazo maior das rotas do time.
func (c *Client) teamClient() *Client {
	cc := *c
	cc.hc = &http.Client{Timeout: TeamTimeout}
	return &cc
}

// TeamLink é um projeto ligado ao time, como o /api/team devolve.
type TeamLink struct {
	ProjectID       int64     `json:"project_id"`
	TeamProjectID   int64     `json:"team_project_id"`
	TeamProjectName string    `json:"team_project_name"`
	RepoURL         string    `json:"repo_url"`
	LinkedAt        time.Time `json:"linked_at"`
}

// TeamStatusResp é a resposta de GET /api/team.
type TeamStatusResp struct {
	Status    teamsync.Status `json:"status"`
	Links     []TeamLink      `json:"links"`
	ShareCost bool            `json:"share_cost"`
}

// TeamLinkPreview é a prévia de POST /api/team/link sem confirmação.
type TeamLinkPreview struct {
	ProjectName string `json:"project_name"`
	TeamProject struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"team_project"`
	OpenCards int `json:"open_cards"`
}

// TeamStatus lê o estado da sincronização com o time.
func (c *Client) TeamStatus(ctx context.Context) (TeamStatusResp, error) {
	var r TeamStatusResp
	err := c.teamClient().Do(ctx, "GET", "/api/team", nil, &r)
	return r, err
}

// TeamLogin inicia o login por código no servidor do time.
func (c *Client) TeamLogin(ctx context.Context, url string) (teamsync.LoginState, error) {
	var r teamsync.LoginState
	err := c.teamClient().Do(ctx, "POST", "/api/team/login", map[string]string{"url": url}, &r)
	return r, err
}

// TeamLogout desconecta do servidor do time.
func (c *Client) TeamLogout(ctx context.Context) error {
	return c.teamClient().Do(ctx, "POST", "/api/team/logout", nil, nil)
}

// TeamLinkPreview pede a prévia da ligação do projeto em path.
func (c *Client) TeamLinkPreview(ctx context.Context, path string) (TeamLinkPreview, error) {
	var r TeamLinkPreview
	err := c.teamClient().Do(ctx, "POST", "/api/team/link", map[string]any{"path": path}, &r)
	return r, err
}

// TeamLink confirma a ligação e devolve quantos cards entraram na fila.
func (c *Client) TeamLink(ctx context.Context, path string, uploadOpen bool) (int, error) {
	var r struct {
		Queued int `json:"queued"`
	}
	err := c.teamClient().Do(ctx, "POST", "/api/team/link",
		map[string]any{"path": path, "confirm": true, "upload_open": uploadOpen}, &r)
	return r.Queued, err
}

// TeamUnlink desliga o projeto em path do time.
func (c *Client) TeamUnlink(ctx context.Context, path string) error {
	return c.teamClient().Do(ctx, "POST", "/api/team/unlink", map[string]string{"path": path}, nil)
}

// KnowledgeTimeout é o prazo das chamadas /api/knowledge* que vão ao
// Confluence: o nobred espera até 25 s, inclusive a vez atrás da varredura.
const KnowledgeTimeout = 30 * time.Second

// knowledgeClient devolve uma cópia com o prazo das rotas do Second Brain.
func (c *Client) knowledgeClient() *Client {
	cc := *c
	cc.hc = &http.Client{Timeout: KnowledgeTimeout}
	return &cc
}

// KnowledgeLoginResult é a resposta do login no Confluence: o site
// normalizado (https://host) e o nome da conta.
type KnowledgeLoginResult struct {
	Site    string `json:"site"`
	Account string `json:"account"`
}

// KnowledgeStatus é a resposta de GET /api/knowledge/status.
type KnowledgeStatus struct {
	Agent      string                     `json:"agent"`
	AgentBin   string                     `json:"agent_bin"`
	Installed  []string                   `json:"installed"`
	KiroAsks   bool                       `json:"kiro_asks"`
	Connection domain.KnowledgeConnection `json:"connection"`
	LastSweep  *domain.KnowledgeSweep     `json:"last_sweep"`
	Pages      int                        `json:"pages"`
	ToReview   int                        `json:"to_review"`
}

// KnowledgeSweep é uma atualização da curadoria, como a API devolve.
type KnowledgeSweep = domain.KnowledgeSweep

// KnowledgeLogin manda o site, o e-mail e o token ao nobred, que valida no
// Confluence e grava confluence.json. O token só vai no corpo.
func (c *Client) KnowledgeLogin(ctx context.Context, site, email, token string) (KnowledgeLoginResult, error) {
	var r KnowledgeLoginResult
	err := c.knowledgeClient().Do(ctx, "POST", "/api/knowledge/login",
		map[string]string{"site": site, "email": email, "token": token}, &r)
	return r, err
}

// KnowledgeLogout apaga a credencial do Confluence (a curadoria fica).
func (c *Client) KnowledgeLogout(ctx context.Context) error {
	return c.Do(ctx, "POST", "/api/knowledge/logout", nil, nil)
}

// KnowledgeStatus lê o estado do Second Brain.
func (c *Client) KnowledgeStatus(ctx context.Context) (KnowledgeStatus, error) {
	var r KnowledgeStatus
	err := c.Do(ctx, "GET", "/api/knowledge/status", nil, &r)
	return r, err
}

// KnowledgeSweep pede a atualização da curadoria agora e devolve a linha
// dela (ou a que já rodava).
func (c *Client) KnowledgeSweep(ctx context.Context) (KnowledgeSweep, error) {
	var r KnowledgeSweep
	err := c.Do(ctx, "POST", "/api/knowledge/sweeps", nil, &r)
	return r, err
}

// MeBlock é um bloco Verificado como o nobre blocos o recebe: a linha que o
// agente lê e a linha curta da lista.
type MeBlock struct {
	ID       int64  `json:"id"`
	Line     string `json:"line"`
	ListLine string `json:"list_line"`
}

// MeBlocks é a resposta de GET /api/me/blocks. Text é o pacote pronto
// (Contexto: ... e uma linha por bloco), só para id e page.
type MeBlocks struct {
	Blocks []MeBlock `json:"blocks"`
	Text   string    `json:"text"`
}

// MeBlocks lê os blocos Verificados do escopo da sessão: pelos termos q, um
// bloco pelo id, ou a página do bloco page (só um dos três).
func (c *Client) MeBlocks(ctx context.Context, q string, id, page int64) (MeBlocks, error) {
	return c.MeBlocksFiltered(ctx, q, "", id, page)
}

// MeBlocksFiltered lê os blocos Verificados com filtro opcional de doc_kind.
func (c *Client) MeBlocksFiltered(ctx context.Context, q, kind string, id, page int64) (MeBlocks, error) {
	v := url.Values{}
	switch {
	case id > 0:
		v.Set("id", strconv.FormatInt(id, 10))
	case page > 0:
		v.Set("page", strconv.FormatInt(page, 10))
	default:
		v.Set("q", q)
		if kind != "" {
			v.Set("kind", kind)
		}
	}
	var out MeBlocks
	err := c.Do(ctx, "GET", "/api/me/blocks?"+v.Encode(), nil, &out)
	return out, err
}

// KnowledgeImportFile importa um arquivo local para o Inbox do Second Brain.
func (c *Client) KnowledgeImportFile(ctx context.Context, filename string, data []byte, projectID *int64) (domain.KnowledgeDocument, error) {
	body := map[string]any{
		"filename":       filename,
		"content_base64": base64.StdEncoding.EncodeToString(data),
	}
	if projectID != nil {
		body["project_id"] = *projectID
	}
	var out domain.KnowledgeDocument
	err := c.Do(ctx, "POST", "/api/knowledge/import", body, &out)
	return out, err
}

// KnowledgeBriefing gera o briefing executivo ao vivo do Second Brain.
func (c *Client) KnowledgeBriefing(ctx context.Context, projectID *int64) (domain.KnowledgeBriefing, error) {
	path := "/api/knowledge/briefing"
	if projectID != nil {
		path += "?project=" + strconv.FormatInt(*projectID, 10)
	}
	var out domain.KnowledgeBriefing
	err := c.Do(ctx, "GET", path, nil, &out)
	return out, err
}
