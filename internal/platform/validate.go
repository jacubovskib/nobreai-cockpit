// Package platform valida as credenciais do GitHub e do Trello uma vez, na
// hora em que o usuário as salva. Nenhum erro devolvido aqui carrega o token,
// a chave ou a URL.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	GitHub = "github"
	Trello = "trello"
)

// Cred é o que o usuário informa. O Key só vale para o Trello.
type Cred struct {
	Token string `json:"token"`
	Key   string `json:"key,omitempty"`
}

// Bases são as URLs base das APIs; os testes apontam para httptest.
type Bases struct {
	GitHub, Trello string
}

// DefaultBases devolve as APIs reais.
func DefaultBases() Bases {
	return Bases{GitHub: "https://api.github.com", Trello: "https://api.trello.com"}
}

// ValidProvider diz se p é uma plataforma conhecida.
func ValidProvider(p string) bool {
	return p == GitHub || p == Trello
}

// Hint devolve os 4 últimos caracteres do token, para o usuário reconhecer
// qual token está salvo. Token com menos de 8 caracteres não dá dica.
func Hint(token string) string {
	if len(token) < 8 {
		return ""
	}
	return token[len(token)-4:]
}

// Validate confere a credencial na API da plataforma e devolve o login da
// conta. O ctx vem de quem chama, com tempo limite. Os erros são mensagens
// fixas: o *url.Error do net/http cita a URL inteira (com key= e token= no
// Trello), então ele nunca é devolvido nem embrulhado.
func Validate(ctx context.Context, c *http.Client, b Bases, provider string, cred Cred) (string, error) {
	if cred.Token == "" {
		return "", errors.New("informe o token")
	}
	if c == nil {
		c = http.DefaultClient
	}
	var (
		nome, endpoint, campo string
		header                http.Header
	)
	switch provider {
	case GitHub:
		nome, campo = "GitHub", "login"
		endpoint = strings.TrimRight(b.GitHub, "/") + "/user"
		header = http.Header{
			"Authorization": {"Bearer " + cred.Token},
			"Accept":        {"application/vnd.github+json"},
			"User-Agent":    {"nobreai-cockpit"},
		}
	case Trello:
		if cred.Key == "" {
			return "", errors.New("informe a chave da API do Trello")
		}
		nome, campo = "Trello", "username"
		q := url.Values{"key": {cred.Key}, "token": {cred.Token}}
		endpoint = strings.TrimRight(b.Trello, "/") + "/1/members/me?" + q.Encode()
	default:
		return "", errors.New("plataforma desconhecida")
	}

	falha := fmt.Errorf("não consegui falar com o %s", nome)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", falha
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", falha
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", fmt.Errorf("token recusado pelo %s", nome)
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("o %s respondeu %d", nome, resp.StatusCode)
	}
	var corpo map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&corpo); err != nil {
		return "", falha
	}
	login, _ := corpo[campo].(string)
	if login == "" {
		return "", fmt.Errorf("o %s respondeu sem o login", nome)
	}
	return login, nil
}
