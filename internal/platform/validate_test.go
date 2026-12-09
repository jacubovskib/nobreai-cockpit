package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHubOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			t.Errorf("caminho = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer ghp_FAKE1234abcd" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "nobreai-cockpit" {
			t.Errorf("User-Agent = %q", got)
		}
		_, _ = w.Write([]byte(`{"login":"octo"}`))
	}))
	defer srv.Close()

	login, err := Validate(context.Background(), srv.Client(), Bases{GitHub: srv.URL}, GitHub, Cred{Token: "ghp_FAKE1234abcd"})
	if err != nil || login != "octo" {
		t.Fatalf("login = %q, err = %v", login, err)
	}
}

func TestTrelloOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/1/members/me" {
			t.Errorf("caminho = %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("key") != "trello-FAKE-key" || q.Get("token") != "trello-FAKE-token" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"username":"nobre"}`))
	}))
	defer srv.Close()

	login, err := Validate(context.Background(), srv.Client(), Bases{Trello: srv.URL}, Trello,
		Cred{Token: "trello-FAKE-token", Key: "trello-FAKE-key"})
	if err != nil || login != "nobre" {
		t.Fatalf("login = %q, err = %v", login, err)
	}
}

func TestRecusado(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	b := Bases{GitHub: srv.URL, Trello: srv.URL}

	casos := []struct {
		nome, provider, want string
		cred                 Cred
	}{
		{"github", GitHub, "token recusado pelo GitHub", Cred{Token: "ghp_FAKE1234abcd"}},
		{"trello", Trello, "token recusado pelo Trello", Cred{Token: "trello-FAKE-token", Key: "trello-FAKE-key"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, err := Validate(context.Background(), srv.Client(), b, c.provider, c.cred)
			if err == nil || err.Error() != c.want {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestOutroCodigo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	b := Bases{GitHub: srv.URL, Trello: srv.URL}

	_, err := Validate(context.Background(), srv.Client(), b, GitHub, Cred{Token: "ghp_FAKE1234abcd"})
	if err == nil || err.Error() != "o GitHub respondeu 502" {
		t.Errorf("github err = %v", err)
	}
	_, err = Validate(context.Background(), srv.Client(), b, Trello, Cred{Token: "trello-FAKE-token", Key: "trello-FAKE-key"})
	if err == nil || err.Error() != "o Trello respondeu 502" {
		t.Errorf("trello err = %v", err)
	}
}

func TestErroDeRedeNaoVazaToken(t *testing.T) {
	b := Bases{GitHub: "http://127.0.0.1:1", Trello: "http://127.0.0.1:1"}
	casos := []struct {
		provider, want string
		cred           Cred
	}{
		{GitHub, "não consegui falar com o GitHub", Cred{Token: "ghp_FAKE1234abcd"}},
		{Trello, "não consegui falar com o Trello", Cred{Token: "trello-FAKE-token", Key: "trello-FAKE-key"}},
	}
	for _, c := range casos {
		_, err := Validate(context.Background(), http.DefaultClient, b, c.provider, c.cred)
		if err == nil {
			t.Fatalf("%s: esperava erro", c.provider)
		}
		msg := err.Error()
		if msg != c.want {
			t.Errorf("%s: msg = %q, want %q", c.provider, msg, c.want)
		}
		for _, proibido := range []string{c.cred.Token, c.cred.Key, "?key=", "token=", "127.0.0.1"} {
			if proibido != "" && strings.Contains(msg, proibido) {
				t.Errorf("%s: a mensagem vaza %q: %s", c.provider, proibido, msg)
			}
		}
	}
}

func TestSemTokenSemChave(t *testing.T) {
	chamou := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { chamou = true }))
	defer srv.Close()
	b := Bases{GitHub: srv.URL, Trello: srv.URL}

	_, err := Validate(context.Background(), srv.Client(), b, GitHub, Cred{})
	if err == nil || err.Error() != "informe o token" {
		t.Errorf("github err = %v", err)
	}
	_, err = Validate(context.Background(), srv.Client(), b, Trello, Cred{})
	if err == nil || err.Error() != "informe o token" {
		t.Errorf("trello sem token err = %v", err)
	}
	_, err = Validate(context.Background(), srv.Client(), b, Trello, Cred{Token: "trello-FAKE-token"})
	if err == nil || err.Error() != "informe a chave da API do Trello" {
		t.Errorf("trello sem chave err = %v", err)
	}
	if chamou {
		t.Error("não devia haver chamada de rede")
	}
}

func TestProviderDesconhecido(t *testing.T) {
	_, err := Validate(context.Background(), http.DefaultClient, DefaultBases(), "gitlab", Cred{Token: "x"})
	if err == nil {
		t.Error("esperava erro")
	}
	if !ValidProvider(GitHub) || !ValidProvider(Trello) || ValidProvider("gitlab") {
		t.Error("ValidProvider errado")
	}
}

func TestDefaultBases(t *testing.T) {
	b := DefaultBases()
	if b.GitHub != "https://api.github.com" || b.Trello != "https://api.trello.com" {
		t.Errorf("bases = %+v", b)
	}
}

func TestHint(t *testing.T) {
	if got := Hint("ghp_FAKE1234abcd"); got != "abcd" {
		t.Errorf("Hint = %q", got)
	}
	if got := Hint("curto"); got != "" {
		t.Errorf("Hint curto = %q", got)
	}
}
