// Package trello lê quadros, listas, membros e cartões da API do Trello. Nenhum
// erro devolvido aqui carrega o token, a chave ou a URL: o erro do net/http
// cita a URL inteira (com key= e token=), então ele nunca é devolvido nem
// embrulhado.
package trello

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/platform"
)

const baseReal = "https://api.trello.com"

// prazoPadrao é o tempo limite de cada chamada ao Trello.
const prazoPadrao = 10 * time.Second

// maxCorpo limita o que lemos de uma resposta.
const maxCorpo = 4 << 20

// Erros fixos, seguros para mostrar ao usuário.
var (
	ErrUnauthorized = errors.New("token recusado pelo Trello")
	ErrNotFound     = errors.New("quadro não encontrado no Trello")
	ErrRateLimited  = errors.New("o Trello pediu para esperar; tente de novo em instantes")
	errRede         = errors.New("não consegui falar com o Trello")
)

type Board struct{ ID, Name string }

type List struct {
	ID, Name string
	Closed   bool
}

type Member struct{ ID, Username, FullName string }

type Label struct{ Name, Color string }

type Card struct {
	ID, Name, Desc, ListID, ShortLink, Due string
	MemberIDs                              []string
	Labels                                 []Label
	LastActivity                           string
}

// clienteSemRedirecionamento é o padrão quando HTTP é nil: nunca segue
// redirecionamento, para que key e token não vão parar em outro host.
var clienteSemRedirecionamento = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Client fala com a API do Trello. O HTTP deve ser o cliente sem
// redirecionamento (api.PlatformHTTPClient); se for nil, usa um cliente
// equivalente. O tempo limite de cada chamada é o campo Prazo (padrão 10 s),
// somado ao cancelamento do ctx de quem chama.
type Client struct {
	HTTP *http.Client
	Base string
	Cred platform.Cred
	// Prazo é o tempo limite de cada chamada; zero usa 10 s. Os testes o encurtam.
	Prazo time.Duration
}

// NewClient monta o cliente; base vazia usa a API real.
func NewClient(h *http.Client, base string, c platform.Cred) *Client {
	if base == "" {
		base = baseReal
	}
	return &Client{HTTP: h, Base: base, Cred: c}
}

func (c *Client) Boards(ctx context.Context) ([]Board, error) {
	var raw []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.get(ctx, "/1/members/me/boards", url.Values{"filter": {"open"}, "fields": {"id,name"}}, &raw); err != nil {
		return nil, err
	}
	out := make([]Board, 0, len(raw))
	for _, b := range raw {
		out = append(out, Board{ID: b.ID, Name: b.Name})
	}
	return out, nil
}

func (c *Client) Lists(ctx context.Context, boardID string) ([]List, error) {
	var raw []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Closed bool   `json:"closed"`
	}
	if err := c.get(ctx, "/1/boards/"+url.PathEscape(boardID)+"/lists", url.Values{"filter": {"all"}, "fields": {"id,name,closed"}}, &raw); err != nil {
		return nil, err
	}
	out := make([]List, 0, len(raw))
	for _, l := range raw {
		out = append(out, List{ID: l.ID, Name: l.Name, Closed: l.Closed})
	}
	return out, nil
}

func (c *Client) Members(ctx context.Context, boardID string) ([]Member, error) {
	var raw []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		FullName string `json:"fullName"`
	}
	if err := c.get(ctx, "/1/boards/"+url.PathEscape(boardID)+"/members", url.Values{"fields": {"id,username,fullName"}}, &raw); err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(raw))
	for _, m := range raw {
		out = append(out, Member{ID: m.ID, Username: m.Username, FullName: m.FullName})
	}
	return out, nil
}

func (c *Client) Cards(ctx context.Context, boardID string) ([]Card, error) {
	var raw []struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Desc         string   `json:"desc"`
		ListID       string   `json:"idList"`
		ShortLink    string   `json:"shortLink"`
		Due          string   `json:"due"`
		MemberIDs    []string `json:"idMembers"`
		LastActivity string   `json:"dateLastActivity"`
		Labels       []struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"labels"`
	}
	q := url.Values{
		"filter": {"open"},
		"fields": {"id,name,desc,idList,shortLink,due,idMembers,labels,dateLastActivity"},
	}
	if err := c.get(ctx, "/1/boards/"+url.PathEscape(boardID)+"/cards", q, &raw); err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(raw))
	for _, r := range raw {
		card := Card{
			ID: r.ID, Name: r.Name, Desc: r.Desc, ListID: r.ListID, ShortLink: r.ShortLink,
			Due: r.Due, MemberIDs: r.MemberIDs, LastActivity: r.LastActivity,
		}
		for _, l := range r.Labels {
			card.Labels = append(card.Labels, Label{Name: l.Name, Color: l.Color})
		}
		out = append(out, card)
	}
	return out, nil
}

// get faz o GET, acrescenta key e token e decodifica o JSON em dst. Só devolve
// os erros fixos do pacote.
func (c *Client) get(ctx context.Context, path string, q url.Values, dst any) error {
	q.Set("key", c.Cred.Key)
	q.Set("token", c.Cred.Token)
	endpoint := strings.TrimRight(c.Base, "/") + path + "?" + q.Encode()
	prazo := c.Prazo
	if prazo <= 0 {
		prazo = prazoPadrao
	}
	ctx, cancel := context.WithTimeout(ctx, prazo)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errRede
	}
	h := c.HTTP
	if h == nil {
		h = clienteSemRedirecionamento
	}
	resp, err := h.Do(req)
	if err != nil {
		return errRede
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("o Trello respondeu %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCorpo)).Decode(dst); err != nil {
		return errRede
	}
	return nil
}
