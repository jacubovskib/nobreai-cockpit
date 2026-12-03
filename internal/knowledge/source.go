package knowledge

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Account é a conta que o login validou.
type Account struct {
	ID, Name string
}

// Space é um espaço que a conta pode ler.
type Space struct {
	Key, Name string
}

// PageRef é uma página como a busca devolve: sem o corpo.
type PageRef struct {
	ID, Title, SpaceKey string
	Version             int
	ModifiedAt          time.Time
}

// Page é uma página lida inteira. URL é absoluta e sem âncora; Body é o ADF
// (JSON), como o blocks.Split lê.
type Page struct {
	PageRef
	URL  string
	Body []byte
}

// SearchPage é uma página de resultados da busca CQL. Next é o cursor da
// próxima página, vazio na última.
type SearchPage struct {
	Results []PageRef
	Next    string
}

// Source é a fonte dos documentos (hoje só o Confluence Cloud, em
// internal/knowledge/confluence). Os erros são os deste arquivo, e nenhuma
// mensagem leva URL com query, cabeçalho ou token.
type Source interface {
	Account(ctx context.Context) (Account, error)
	Search(ctx context.Context, cql, cursor string) (SearchPage, error)
	Page(ctx context.Context, id string) (Page, error)
	Spaces(ctx context.Context) ([]Space, error)
	ResolveShort(ctx context.Context, link string) (pageID string, err error)
}

// ErrAuth é o 401: e-mail ou token recusado.
var ErrAuth = errors.New("o Confluence recusou o e-mail ou o token")

// ErrTransient é falha de rede, tempo esgotado ou 5xx: vale tentar de novo
// mais tarde. O cliente devolve um erro com o motivo na mensagem que
// embrulha este; confira com errors.Is.
var ErrTransient = errors.New("sem conexão com o Confluence")

// GoneError é o 403 ou o 404 ao ler uma página: ela não existe mais ou a
// conta perdeu a permissão. Use errors.As com um GoneError (valor, não
// ponteiro).
type GoneError struct {
	Status int
}

func (e GoneError) Error() string {
	if e.Status == 403 {
		return "sem permissão para ler a página"
	}
	return "a página não existe mais"
}

// RateLimitError é o 429. After vem do Retry-After, em segundos; zero quando
// o Confluence não disse quanto esperar.
type RateLimitError struct {
	After time.Duration
}

func (e RateLimitError) Error() string {
	if e.After <= 0 {
		return "o Confluence pediu para esperar"
	}
	return fmt.Sprintf("o Confluence pediu para esperar %s", e.After)
}

// RequestError é outro 4xx (ou resposta fora do formato). Msg é um texto
// fixo do cliente, nunca o corpo da resposta, que pode repetir a busca ou o
// cabeçalho.
type RequestError struct {
	Status int
	Msg    string
}

func (e RequestError) Error() string {
	if e.Status == 0 {
		return e.Msg
	}
	return fmt.Sprintf("o Confluence respondeu %d: %s", e.Status, e.Msg)
}
