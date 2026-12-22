package teamsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// HTTPError é uma resposta de erro do servidor do time.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("servidor do time respondeu %d", e.Status)
	}
	return e.Message
}

// Final diz se repetir o envio não adianta: 4xx, exceto 401 (revogado), 408 e 429.
func (e *HTTPError) Final() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != 401 && e.Status != 408 && e.Status != 429
}

// retryable diz se vale tentar de novo mais tarde: falha de rede, 5xx, 408 ou 429.
func retryable(err error) bool {
	var he *HTTPError
	if !errors.As(err, &he) {
		return true
	}
	return he.Status >= 500 || he.Status == http.StatusRequestTimeout || he.Status == http.StatusTooManyRequests
}

// DeviceStart é a resposta de /api/device/start.
type DeviceStart struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	VerifyURL  string `json:"verify_url"`
	Interval   int    `json:"interval"`
	ExpiresIn  int    `json:"expires_in"`
}

// DeviceToken é a resposta de /api/device/token já aprovado.
type DeviceToken struct {
	Token    string `json:"token"`
	DeviceID int64  `json:"device_id"`
	Member   Member `json:"member"`
}

// Client fala com o servidor do time.
type Client struct {
	URL, Token string
	HC         *http.Client // nil: timeout de 15 s
}

var defaultHC = &http.Client{Timeout: 15 * time.Second}

func (c *Client) do(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Nobre-Team", "1")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HC
	if hc == nil {
		hc = defaultHC
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return resp.StatusCode, &HTTPError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("resposta inválida do servidor do time")
		}
	}
	return resp.StatusCode, nil
}

// StartDevice abre o pedido de login do dispositivo.
func (c *Client) StartDevice(ctx context.Context, name string) (DeviceStart, error) {
	var out DeviceStart
	_, err := c.do(ctx, http.MethodPost, "/api/device/start", map[string]string{"name": name}, &out)
	return out, err
}

// PollDevice consulta o pedido: pending enquanto o membro não aprovou.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (tok *DeviceToken, pending bool, err error) {
	var out DeviceToken
	status, err := c.do(ctx, http.MethodPost, "/api/device/token", map[string]string{"device_code": deviceCode}, &out)
	if err != nil {
		return nil, false, err
	}
	if status == http.StatusAccepted {
		return nil, true, nil
	}
	return &out, false, nil
}

// Projects lista os projetos do servidor do time.
func (c *Client) Projects(ctx context.Context) ([]syncproto.TeamProject, error) {
	var out []syncproto.TeamProject
	_, err := c.do(ctx, http.MethodGet, "/api/sync/v1/projects", nil, &out)
	return out, err
}

// PushCard envia o retrato do card e devolve a chave dele no time.
func (c *Client) PushCard(ctx context.Context, localID int64, s syncproto.Snapshot) (string, error) {
	var out syncproto.PushResult
	_, err := c.do(ctx, http.MethodPut, "/api/sync/v1/cards/"+strconv.FormatInt(localID, 10), s, &out)
	return out.Key, err
}

// PullCards busca os cards do servidor do time atribuídos ao membro ou já
// sincronizados por este dispositivo nos projetos informados.
func (c *Client) PullCards(ctx context.Context, projectIDs []int64) ([]syncproto.RemoteCard, error) {
	path := "/api/sync/v1/cards"
	if len(projectIDs) > 0 {
		parts := make([]string, len(projectIDs))
		for i, id := range projectIDs {
			parts[i] = strconv.FormatInt(id, 10)
		}
		path += "?projects=" + strings.Join(parts, ",")
	}
	var out []syncproto.RemoteCard
	_, err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Heartbeat é o sinal de vida do dispositivo.
func (c *Client) Heartbeat(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodPost, "/api/sync/v1/heartbeat", nil, nil)
	return err
}

// Unlink avisa que o dispositivo parou de sincronizar o projeto do time.
func (c *Client) Unlink(ctx context.Context, teamProjectID int64) error {
	_, err := c.do(ctx, http.MethodPost, "/api/sync/v1/unlink", map[string]int64{"project_id": teamProjectID}, nil)
	return err
}

// PullDecisions busca as decisões de gate ainda não confirmadas por este dispositivo.
func (c *Client) PullDecisions(ctx context.Context) ([]syncproto.GateDecision, error) {
	var out []syncproto.GateDecision
	_, err := c.do(ctx, http.MethodGet, "/api/sync/v1/decisions", nil, &out)
	return out, err
}

// AckDecision confirma o que o nobred fez com a decisão: applied ou stale.
func (c *Client) AckDecision(ctx context.Context, id int64, outcome string) error {
	_, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/sync/v1/decisions/%d", id), syncproto.GateDecisionAck{Outcome: outcome}, nil)
	return err
}

// Logout revoga o próprio dispositivo no servidor.
func (c *Client) Logout(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodPost, "/api/sync/v1/logout", nil, nil)
	return err
}

// PendingTriages busca os cards atribuídos ao membro dono do dispositivo que
// aguardam resumo técnico pelo agente local.
func (c *Client) PendingTriages(ctx context.Context) ([]syncproto.TriageTask, error) {
	var out []syncproto.TriageTask
	_, err := c.do(ctx, http.MethodGet, "/api/sync/v1/triages", nil, &out)
	return out, err
}

// UpdateTriage reporta o progresso ou resumo técnico da triagem ao servidor.
func (c *Client) UpdateTriage(ctx context.Context, triageID int64, upd syncproto.TriageUpdate) error {
	_, err := c.do(ctx, http.MethodPost, "/api/sync/v1/triages/"+strconv.FormatInt(triageID, 10), upd, nil)
	return err
}

// PullInbox busca os avisos da caixa de entrada do membro com seq > after.
// O servidor já deixa de fora as triagens, que o nobred recebe pelo caminho próprio.
func (c *Client) PullInbox(ctx context.Context, after int64) ([]syncproto.InboxItem, error) {
	var out []syncproto.InboxItem
	_, err := c.do(ctx, http.MethodGet, "/api/sync/v1/inbox?after="+strconv.FormatInt(after, 10), nil, &out)
	return out, err
}

// MarkInboxRead avisa o servidor que o aviso foi lido neste dispositivo.
func (c *Client) MarkInboxRead(ctx context.Context, serverID int64) error {
	_, err := c.do(ctx, http.MethodPost, "/api/sync/v1/inbox/"+strconv.FormatInt(serverID, 10)+"/read", nil, nil)
	return err
}
