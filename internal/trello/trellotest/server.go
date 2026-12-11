// Package trellotest simula a API do Trello para os testes. Ele exige key e
// token iguais aos do fixture e guarda os caminhos chamados.
package trellotest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/trello"
)

// Cred é a credencial que o servidor simulado aceita.
const (
	Key   = "chave-simulada"
	Token = "token-simulado"
)

// Fixture é o conteúdo do Trello simulado. Fail força um código HTTP por
// caminho (sem a query), por exemplo "/1/boards/b1/cards": 429.
type Fixture struct {
	Boards  []trello.Board
	Lists   map[string][]trello.List
	Members map[string][]trello.Member
	Cards   map[string][]trello.Card
	Fail    map[string]int
}

type Server struct {
	URL string

	mu    sync.Mutex
	calls []string
}

// New sobe o servidor e o derruba no fim do teste. As credenciais aceitas são
// as constantes Key e Token deste pacote.
func New(t *testing.T, f Fixture) *Server {
	t.Helper()
	s := &Server{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handle(w, r, f)
	}))
	t.Cleanup(ts.Close)
	s.URL = ts.URL
	return s
}

// Calls devolve os caminhos chamados, na ordem, sem a query.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request, f Fixture) {
	s.mu.Lock()
	s.calls = append(s.calls, r.URL.Path)
	s.mu.Unlock()

	q := r.URL.Query()
	if q.Get("key") != Key || q.Get("token") != Token {
		http.Error(w, "invalid key", http.StatusUnauthorized)
		return
	}
	if code, ok := f.Fail[r.URL.Path]; ok {
		http.Error(w, "falha forçada", code)
		return
	}
	var out any
	switch {
	case r.URL.Path == "/1/members/me/boards":
		out = f.Boards
	case strings.HasPrefix(r.URL.Path, "/1/boards/"):
		partes := strings.Split(strings.TrimPrefix(r.URL.Path, "/1/boards/"), "/")
		if len(partes) != 2 {
			http.NotFound(w, r)
			return
		}
		id := partes[0]
		switch partes[1] {
		case "lists":
			out = f.Lists[id]
		case "members":
			out = f.Members[id]
		case "cards":
			out = jsonCards(f.Cards[id])
		default:
			http.NotFound(w, r)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// jsonCards usa os nomes de campo da API real (idList, idMembers...).
func jsonCards(cards []trello.Card) []map[string]any {
	out := make([]map[string]any, 0, len(cards))
	for _, c := range cards {
		labels := make([]map[string]string, 0, len(c.Labels))
		for _, l := range c.Labels {
			labels = append(labels, map[string]string{"name": l.Name, "color": l.Color})
		}
		ids := c.MemberIDs
		if ids == nil {
			ids = []string{}
		}
		var due any
		if c.Due != "" {
			due = c.Due
		}
		out = append(out, map[string]any{
			"id": c.ID, "name": c.Name, "desc": c.Desc, "idList": c.ListID,
			"shortLink": c.ShortLink, "due": due, "idMembers": ids,
			"labels": labels, "dateLastActivity": c.LastActivity,
		})
	}
	return out
}
