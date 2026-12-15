package trello_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/trello"
	"github.com/nobretech/nobreai-cockpit/internal/trello/trellotest"
)

// Credencial que o Trello simulado aceita.
const (
	tokenSecreto = trellotest.Token
	chaveSecreta = trellotest.Key
)

var cred = platform.Cred{Token: tokenSecreto, Key: chaveSecreta}

func fixture() trellotest.Fixture {
	return trellotest.Fixture{
		Boards:  []trello.Board{{ID: "b1", Name: "Quadro ação"}},
		Lists:   map[string][]trello.List{"b1": {{ID: "l1", Name: "A fazer 🚀"}, {ID: "l2", Name: "Feito", Closed: true}}},
		Members: map[string][]trello.Member{"b1": {{ID: "m1", Username: "ana", FullName: "Ana Souza"}}},
		Cards: map[string][]trello.Card{"b1": {{
			ID: "c1", Name: "Cartão", Desc: "descrição", ListID: "l1", ShortLink: "abc",
			Due: "2026-12-31T10:00:00.000Z", MemberIDs: []string{"m1"},
			Labels:       []trello.Label{{Name: "Tipo: bug", Color: "red"}},
			LastActivity: "2026-12-01T10:00:00.000Z",
		}}},
	}
}

func novo(t *testing.T, f trellotest.Fixture) (*trellotest.Server, *trello.Client) {
	t.Helper()
	srv := trellotest.New(t, f)
	return srv, trello.NewClient(http.DefaultClient, srv.URL, cred)
}

func TestListsCardsMembersBoardsDecodificam(t *testing.T) {
	f := fixture()
	_, c := novo(t, f)
	ctx := context.Background()

	boards, err := c.Boards(ctx)
	if err != nil || !reflect.DeepEqual(boards, f.Boards) {
		t.Fatalf("Boards = %+v, %v", boards, err)
	}
	lists, err := c.Lists(ctx, "b1")
	if err != nil || !reflect.DeepEqual(lists, f.Lists["b1"]) {
		t.Fatalf("Lists = %+v, %v", lists, err)
	}
	members, err := c.Members(ctx, "b1")
	if err != nil || !reflect.DeepEqual(members, f.Members["b1"]) {
		t.Fatalf("Members = %+v, %v", members, err)
	}
	cards, err := c.Cards(ctx, "b1")
	if err != nil || !reflect.DeepEqual(cards, f.Cards["b1"]) {
		t.Fatalf("Cards = %+v, %v", cards, err)
	}
}

func TestCardsPedeSoAbertosEOsCamposMinimos(t *testing.T) {
	var query url.Values
	var path string
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.Query()
		_, _ = w.Write([]byte("[]"))
	}))
	defer h.Close()
	c := trello.NewClient(http.DefaultClient, h.URL, cred)
	if _, err := c.Cards(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	if path != "/1/boards/b1/cards" {
		t.Errorf("caminho = %q", path)
	}
	if query.Get("filter") != "open" {
		t.Errorf("filter = %q", query.Get("filter"))
	}
	if got, want := query.Get("fields"), "id,name,desc,idList,shortLink,due,idMembers,labels,dateLastActivity"; got != want {
		t.Errorf("fields = %q, quero %q", got, want)
	}
	if query.Get("key") != chaveSecreta || query.Get("token") != tokenSecreto {
		t.Errorf("credencial não foi enviada: %v", query)
	}
}

func TestErroNaoCitaTokenNemChave(t *testing.T) {
	casos := []struct {
		nome  string
		code  int
		quero string
	}{
		{"401", 401, "token recusado pelo Trello"},
		{"403", 403, "token recusado pelo Trello"},
		{"404", 404, "quadro não encontrado no Trello"},
		{"429", 429, "o Trello pediu para esperar; tente de novo em instantes"},
		{"500", 500, "o Trello respondeu 500"},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			f := fixture()
			f.Fail = map[string]int{"/1/boards/b1/cards": tc.code}
			_, c := novo(t, f)
			_, err := c.Cards(context.Background(), "b1")
			if err == nil {
				t.Fatal("esperava erro")
			}
			if err.Error() != tc.quero {
				t.Errorf("erro = %q, quero %q", err, tc.quero)
			}
			semSegredo(t, err)
		})
	}
	t.Run("servidor fechado", func(t *testing.T) {
		h := httptest.NewServer(http.NotFoundHandler())
		base := h.URL
		h.Close()
		c := trello.NewClient(http.DefaultClient, base, cred)
		_, err := c.Boards(context.Background())
		if err == nil || err.Error() != "não consegui falar com o Trello" {
			t.Fatalf("erro = %v", err)
		}
		semSegredo(t, err)
	})
	t.Run("corpo ilegível", func(t *testing.T) {
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("{não é json"))
		}))
		defer h.Close()
		c := trello.NewClient(http.DefaultClient, h.URL, cred)
		_, err := c.Boards(context.Background())
		if err == nil || err.Error() != "não consegui falar com o Trello" {
			t.Fatalf("erro = %v", err)
		}
	})
}

func semSegredo(t *testing.T, err error) {
	t.Helper()
	for _, proibido := range []string{tokenSecreto, chaveSecreta, "key=", "token="} {
		if strings.Contains(err.Error(), proibido) {
			t.Errorf("o erro %q cita %q", err, proibido)
		}
	}
}

func TestNaoSegueRedirecionamento(t *testing.T) {
	var destino atomic.Int32
	alvo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destino.Add(1)
		_, _ = w.Write([]byte("[]"))
	}))
	defer alvo.Close()
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, alvo.URL+"/roubado", http.StatusFound)
	}))
	defer origem.Close()

	// Cliente como o PlatformHTTPClient: nunca segue redirecionamento.
	h := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := trello.NewClient(h, origem.URL, cred)
	_, err := c.Boards(context.Background())
	if err == nil || err.Error() != "o Trello respondeu 302" {
		t.Fatalf("erro = %v", err)
	}
	if destino.Load() != 0 {
		t.Error("o destino do redirecionamento foi chamado")
	}
}

func TestRespeitaContextoCancelado(t *testing.T) {
	_, c := novo(t, fixture())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := c.Boards(ctx)
	if err == nil || err.Error() != "não consegui falar com o Trello" {
		t.Fatalf("erro = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("demorou mesmo com o contexto cancelado")
	}
}

func TestServidorSimuladoExigeCredencialEGuardaChamadas(t *testing.T) {
	srv := trellotest.New(t, fixture())
	ruim := trello.NewClient(http.DefaultClient, srv.URL, platform.Cred{Token: "outro", Key: chaveSecreta})
	if _, err := ruim.Boards(context.Background()); err != trello.ErrUnauthorized {
		t.Fatalf("erro = %v, quero ErrUnauthorized", err)
	}
	bom := trello.NewClient(http.DefaultClient, srv.URL, cred)
	if _, err := bom.Lists(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	if got := srv.Calls(); !reflect.DeepEqual(got, []string{"/1/members/me/boards", "/1/boards/b1/lists"}) {
		t.Errorf("Calls = %v", got)
	}
}

func TestBaseVaziaUsaOTrelloReal(t *testing.T) {
	if c := trello.NewClient(nil, "", cred); c.Base != "https://api.trello.com" {
		t.Errorf("Base = %q", c.Base)
	}
}

func TestCortaChamadaLentaNoPrazo(t *testing.T) {
	liberar := make(chan struct{})
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-liberar:
		case <-r.Context().Done():
		}
	}))
	defer h.Close()
	defer close(liberar)
	c := trello.NewClient(http.DefaultClient, h.URL, cred)
	c.Prazo = 100 * time.Millisecond
	start := time.Now()
	_, err := c.Boards(context.Background())
	if err == nil || err.Error() != "não consegui falar com o Trello" {
		t.Fatalf("erro = %v", err)
	}
	semSegredo(t, err)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("o prazo não cortou a chamada: %v", d)
	}
}

// HTTP nil (por NewClient ou por Client{} montado direto) não segue
// redirecionamento e não entra em pânico.
func TestHTTPNilNaoSegueRedirecionamento(t *testing.T) {
	var destino atomic.Int32
	alvo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destino.Add(1)
		_, _ = w.Write([]byte("[]"))
	}))
	defer alvo.Close()
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, alvo.URL+"/roubado", http.StatusFound)
	}))
	defer origem.Close()

	clientes := map[string]*trello.Client{
		"NewClient(nil)": trello.NewClient(nil, origem.URL, cred),
		"Client{}":       {Base: origem.URL, Cred: cred},
	}
	for nome, c := range clientes {
		_, err := c.Boards(context.Background())
		if err == nil || err.Error() != "o Trello respondeu 302" {
			t.Errorf("%s: erro = %v", nome, err)
		}
		semSegredo(t, err)
	}
	if destino.Load() != 0 {
		t.Error("o destino do redirecionamento foi chamado")
	}
}
