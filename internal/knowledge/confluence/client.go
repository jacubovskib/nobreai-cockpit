package confluence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
)

// Client fala com a API REST do Confluence Cloud com Basic auth
// (e-mail:token). Faz uma requisição por vez, com pelo menos MinGap entre o
// fim de uma e o começo da próxima, e nunca segue redirecionamento (o
// Authorization não vai para outro endereço). O decodificador segue os
// "Achados da Tarefa 1" do plano e lê os caminhos listados em shape.go.
//
// O log (Logf) registra método, caminho sem query, status e duração. Os
// erros nunca levam a URL com query, cabeçalhos, o token ou o corpo da
// resposta.
type Client struct {
	Base, Email, Token string // Base = https://host, como o knowledge.ValidSite devolve
	HC                 *http.Client
	MinGap             time.Duration
	Logf               func(string, ...any)
	// AllowLoopbackHTTP aceita link de página em http://127.0.0.1 ou
	// localhost (NOBRE_CONFLUENCE_INSECURE_LOOPBACK=1, o simulado).
	AllowLoopbackHTTP bool

	now func() time.Time // relógio do cache de espaços; nil = time.Now

	semOnce sync.Once
	sem     chan struct{} // uma requisição por vez; a espera respeita o ctx
	last    time.Time     // fim da última requisição (protegido pelo sem)

	cacheMu  sync.Mutex
	spaceKey map[string]string // spaceId → chave
	spacesAt time.Time
}

const (
	searchLimit = 50
	spacesLimit = 250
	// spacesTTL é por quanto tempo a lista de espaços (id → chave) vale.
	spacesTTL = time.Hour
	// spacesRetry: um spaceId fora da lista faz ler a lista de novo, mas
	// não mais que uma vez por minuto.
	spacesRetry = time.Minute
	maxBody     = 32 << 20
	maxSpaces   = 200 // páginas da lista de espaços, por segurança
)

var _ knowledge.Source = (*Client)(nil)

// New monta o cliente da credencial, com tempo limite de 20 s e 200 ms
// entre requisições. Zerar MinGap depois vale (os testes que fazem muitas
// leituras usam isso).
func New(c knowledge.Creds) *Client {
	return &Client{
		Base:   strings.TrimRight(c.Site, "/"),
		Email:  c.Email,
		Token:  c.Token,
		HC:     &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect},
		MinGap: 200 * time.Millisecond,
	}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Client) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

// response é o que o get devolve: o corpo já lido.
type response struct {
	status int
	header http.Header
	body   []byte
}

// get faz um GET autenticado em Base+path (path pode ter query). O erro é
// só de transporte (ErrTransient ou o do ctx); o status fica para quem
// chama, pelo statusError.
func (c *Client) get(ctx context.Context, path string) (response, error) {
	c.semOnce.Do(func() { c.sem = make(chan struct{}, 1) })
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return response{}, ctx.Err()
	}
	defer func() { <-c.sem }()
	logPath := pathOnly(path)
	if err := c.waitGap(ctx); err != nil {
		return response{}, err
	}
	defer func() { c.last = time.Now() }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		// O erro do net/url traz a URL inteira; não sai daqui.
		return response{}, knowledge.RequestError{Msg: "endereço do Confluence inválido"}
	}
	req.SetBasicAuth(c.Email, c.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "nobreai-cockpit")

	hc := http.Client{Timeout: 20 * time.Second}
	if c.HC != nil {
		hc = *c.HC
	}
	hc.CheckRedirect = noRedirect

	start := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			c.logf("confluence: GET %s cancelado", logPath)
			return response{}, ctx.Err()
		}
		reason := netReason(err)
		c.logf("confluence: GET %s falhou (%s)", logPath, reason)
		return response{}, transientError("sem conexão com o Confluence (" + reason + ")")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		if ctx.Err() != nil {
			return response{}, ctx.Err()
		}
		c.logf("confluence: GET %s → %d, resposta interrompida", logPath, resp.StatusCode)
		return response{}, transientError("sem conexão com o Confluence (resposta interrompida)")
	}
	c.logf("confluence: GET %s → %d (%s)", logPath, resp.StatusCode, time.Since(start).Round(time.Millisecond))
	return response{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

// waitGap espera o MinGap desde o fim da última requisição.
func (c *Client) waitGap(ctx context.Context) error {
	if c.MinGap <= 0 || c.last.IsZero() {
		return ctx.Err()
	}
	wait := time.Until(c.last.Add(c.MinGap))
	if wait <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// pathOnly tira a query (o CQL) do caminho, para o log.
func pathOnly(p string) string {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		return p[:i]
	}
	return p
}

// netReason dá um motivo curto para a falha de rede, sem a URL que o
// *url.Error carrega.
func netReason(err error) string {
	var ne net.Error
	var dns *net.DNSError
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "tempo esgotado"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "conexão recusada"
	case errors.As(err, &dns):
		return "site não encontrado"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return "conexão interrompida"
	}
	return "falha de rede"
}

// transientError é um ErrTransient com o motivo próprio na mensagem
// (errors.Is(err, knowledge.ErrTransient) vale).
type transientError string

func (e transientError) Error() string { return string(e) }
func (e transientError) Unwrap() error { return knowledge.ErrTransient }

// lenientTime lê uma data RFC 3339, com ou sem fração de segundo. Uma data
// fora do formato não derruba a resposta inteira: fica zero, com bad, e
// quem lê registra só o caminho do campo.
type lenientTime struct {
	t   time.Time
	bad bool
}

func (l *lenientTime) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		l.bad = true
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			l.t = t
			return nil
		}
	}
	l.bad = s != ""
	return nil
}

// statusError traduz o status para os erros de knowledge. page diz se o
// pedido é de uma página (403 e 404 viram GoneError).
func statusError(r response, page bool) error {
	s := r.status
	switch {
	case s >= 200 && s < 300:
		return nil
	case s == http.StatusUnauthorized:
		return knowledge.ErrAuth
	case page && (s == http.StatusForbidden || s == http.StatusNotFound):
		return knowledge.GoneError{Status: s}
	case s == http.StatusTooManyRequests:
		return knowledge.RateLimitError{After: retryAfter(r.header)}
	case s == http.StatusRequestTimeout:
		return transientError(fmt.Sprintf("o Confluence demorou demais para responder (respondeu %d)", s))
	case s >= 500:
		return transientError(fmt.Sprintf("o Confluence está fora do ar (respondeu %d)", s))
	}
	return knowledge.RequestError{Status: s, Msg: requestMsg(s)}
}

// requestMsg é o texto fixo de um RequestError. O corpo da resposta não
// entra: um 400 pode repetir o CQL, e um servidor qualquer pode repetir o
// cabeçalho.
func requestMsg(s int) string {
	switch {
	case s >= 300 && s < 400:
		return "redirecionamento inesperado"
	case s == http.StatusBadRequest:
		return "pedido recusado (busca ou parâmetro inválido)"
	case s == http.StatusForbidden:
		return "sem permissão"
	case s == http.StatusNotFound:
		return "não encontrado"
	}
	return "pedido recusado"
}

// retryAfter lê o Retry-After em segundos; zero se não houver.
func retryAfter(h http.Header) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

func badShape(status int) error {
	return knowledge.RequestError{Status: status, Msg: "resposta fora do formato esperado"}
}

// getJSON faz o GET, confere o status e decodifica o corpo em v.
func (c *Client) getJSON(ctx context.Context, path string, page bool, v any) error {
	r, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	if err := statusError(r, page); err != nil {
		return err
	}
	if err := json.Unmarshal(r.body, v); err != nil {
		return badShape(r.status)
	}
	return nil
}

// cursorOf tira o cursor de um _links.next. O caminho do next não é pedido
// como vem: a documentação mostra o next sem /wiki (Achados da Tarefa 1,
// itens 2 e 6).
func cursorOf(next string) (string, error) {
	u, err := url.Parse(next)
	if err != nil {
		return "", badShape(http.StatusOK)
	}
	cur := u.Query().Get("cursor")
	if cur == "" {
		return "", badShape(http.StatusOK)
	}
	return cur, nil
}

// Account lê a conta do login: GET /wiki/rest/api/user/current. O nome é o
// displayName, ou o publicName quando a privacidade da conta o esconde.
func (c *Client) Account(ctx context.Context) (knowledge.Account, error) {
	var r struct {
		AccountID   string  `json:"accountId"`
		PublicName  string  `json:"publicName"`
		DisplayName *string `json:"displayName"`
	}
	if err := c.getJSON(ctx, "/wiki/rest/api/user/current", false, &r); err != nil {
		return knowledge.Account{}, err
	}
	name := r.PublicName
	if r.DisplayName != nil && strings.TrimSpace(*r.DisplayName) != "" {
		name = *r.DisplayName
	}
	return knowledge.Account{ID: r.AccountID, Name: name}, nil
}

// Search roda o CQL: GET /wiki/rest/api/content/search, com
// expand=version,space. A próxima página repete o mesmo cql, limit e expand
// com o cursor.
func (c *Client) Search(ctx context.Context, cql, cursor string) (knowledge.SearchPage, error) {
	q := url.Values{}
	q.Set("cql", cql)
	q.Set("limit", strconv.Itoa(searchLimit))
	q.Set("expand", "version,space")
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var r struct {
		Results []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Space struct {
				Key string `json:"key"`
			} `json:"space"`
			Version struct {
				Number int         `json:"number"`
				When   lenientTime `json:"when"`
			} `json:"version"`
		} `json:"results"`
		Links struct {
			Next string `json:"next"`
		} `json:"_links"`
	}
	if err := c.getJSON(ctx, "/wiki/rest/api/content/search?"+q.Encode(), false, &r); err != nil {
		return knowledge.SearchPage{}, err
	}
	var out knowledge.SearchPage
	for i, it := range r.Results {
		if it.ID == "" {
			continue
		}
		if it.Version.When.bad {
			c.logf("confluence: busca com data fora do formato em results[%d].version.when", i)
		}
		out.Results = append(out.Results, knowledge.PageRef{
			ID: it.ID, Title: it.Title, SpaceKey: it.Space.Key,
			Version: it.Version.Number, ModifiedAt: it.Version.When.t,
		})
	}
	if r.Links.Next != "" {
		cur, err := cursorOf(r.Links.Next)
		if err != nil {
			return knowledge.SearchPage{}, err
		}
		out.Next = cur
	}
	return out, nil
}

func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Page lê a página inteira: GET /wiki/api/v2/pages/{id}?body-format=atlas_doc_format.
// O corpo é o ADF de body.atlas_doc_format.value; a URL é _links.base +
// _links.webui; a chave do espaço sai da lista de espaços (o v2 só dá o
// spaceId), guardada por 1 h.
func (c *Client) Page(ctx context.Context, id string) (knowledge.Page, error) {
	if !validID(id) {
		return knowledge.Page{}, knowledge.RequestError{Msg: "id de página inválido"}
	}
	var r struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		SpaceID string `json:"spaceId"`
		Version struct {
			Number    int         `json:"number"`
			CreatedAt lenientTime `json:"createdAt"`
		} `json:"version"`
		Body struct {
			ADF struct {
				Value string `json:"value"`
			} `json:"atlas_doc_format"`
		} `json:"body"`
		Links struct {
			Base  string `json:"base"`
			WebUI string `json:"webui"`
		} `json:"_links"`
	}
	if err := c.getJSON(ctx, "/wiki/api/v2/pages/"+id+"?body-format=atlas_doc_format", true, &r); err != nil {
		return knowledge.Page{}, err
	}
	if r.Version.CreatedAt.bad {
		c.logf("confluence: página com data fora do formato em version.createdAt")
	}
	link, err := c.pageURL(r.Links.Base, r.Links.WebUI)
	if err != nil {
		return knowledge.Page{}, err
	}
	key, err := c.spaceKeyFor(ctx, r.SpaceID)
	if err != nil {
		return knowledge.Page{}, err
	}
	pid := r.ID
	if pid == "" {
		pid = id
	}
	return knowledge.Page{
		PageRef: knowledge.PageRef{
			ID: pid, Title: r.Title, SpaceKey: key,
			Version: r.Version.Number, ModifiedAt: r.Version.CreatedAt.t,
		},
		URL:  link,
		Body: []byte(r.Body.ADF.Value),
	}, nil
}

// pageURL junta _links.base e _links.webui numa URL absoluta, sem âncora.
// Sem base, usa o site + /wiki. Só vale link do próprio site (siteLink): fora
// disso a página entra sem link (""), porque a web e os agentes abririam o
// endereço como veio.
func (c *Client) pageURL(base, webui string) (string, error) {
	if webui == "" {
		return "", badShape(http.StatusOK)
	}
	if base == "" {
		base = c.Base + "/wiki"
	}
	s := strings.TrimRight(base, "/") + webui
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = s[:i]
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return "", badShape(http.StatusOK)
	}
	if !c.siteLink(u) {
		c.logf("confluence: link de página fora do site; a página fica sem link")
		return "", nil
	}
	return s, nil
}

// siteLink: o host (com a porta) é o do site configurado, e o esquema é
// https, ou http em 127.0.0.1/localhost com AllowLoopbackHTTP.
func (c *Client) siteLink(u *url.URL) bool {
	site, err := url.Parse(c.Base)
	if err != nil || !strings.EqualFold(u.Host, site.Host) {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return c.AllowLoopbackHTTP && (h == "127.0.0.1" || strings.EqualFold(h, "localhost"))
	}
	return false
}

// spaceKeyFor dá a chave do spaceId pela lista de espaços em memória. Lê a
// lista de novo quando ela passou de 1 h, ou quando o id não está nela e a
// última leitura tem mais de um minuto.
func (c *Client) spaceKeyFor(ctx context.Context, spaceID string) (string, error) {
	if spaceID == "" {
		return "", nil
	}
	c.cacheMu.Lock()
	key, ok := c.spaceKey[spaceID]
	at := c.spacesAt
	c.cacheMu.Unlock()
	age := c.clock().Sub(at)
	fresh := !at.IsZero() && age < spacesTTL
	if fresh && (ok || age < spacesRetry) {
		return key, nil
	}
	if _, err := c.Spaces(ctx); err != nil {
		return "", err
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	return c.spaceKey[spaceID], nil
}

// Spaces lista os espaços que a conta pode ler: GET /wiki/api/v2/spaces,
// seguindo o cursor do _links.next. Também renova o cache id → chave.
func (c *Client) Spaces(ctx context.Context) ([]knowledge.Space, error) {
	var out []knowledge.Space
	keys := map[string]string{}
	path := "/wiki/api/v2/spaces?limit=" + strconv.Itoa(spacesLimit)
	for i := 0; i < maxSpaces; i++ {
		var r struct {
			Results []struct {
				ID   string `json:"id"`
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"results"`
			Links struct {
				Next string `json:"next"`
			} `json:"_links"`
		}
		if err := c.getJSON(ctx, path, false, &r); err != nil {
			return nil, err
		}
		for _, s := range r.Results {
			out = append(out, knowledge.Space{Key: s.Key, Name: s.Name})
			keys[s.ID] = s.Key
		}
		if r.Links.Next == "" {
			break
		}
		cur, err := cursorOf(r.Links.Next)
		if err != nil {
			return nil, err
		}
		path = "/wiki/api/v2/spaces?limit=" + strconv.Itoa(spacesLimit) + "&cursor=" + url.QueryEscape(cur)
	}
	c.cacheMu.Lock()
	c.spaceKey, c.spacesAt = keys, c.clock()
	c.cacheMu.Unlock()
	return out, nil
}

var (
	shortLinkPath  = regexp.MustCompile(`^/wiki/x/[A-Za-z0-9_-]+$`)
	locationPageID = regexp.MustCompile(`/pages/(\d+)(/|$)`)
)

// ResolveShort abre o link curto (/wiki/x/<código>) sem seguir o
// redirecionamento e lê o id de /pages/<id> no Location, relativo ou
// absoluto (Achados da Tarefa 1, item 4). Link de outro site nem é pedido.
func (c *Client) ResolveShort(ctx context.Context, link string) (string, error) {
	base, err := url.Parse(c.Base)
	if err != nil {
		return "", knowledge.RequestError{Msg: "endereço do Confluence inválido"}
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) || !shortLinkPath.MatchString(u.Path) {
		return "", knowledge.RequestError{Msg: "o link curto precisa ser /wiki/x/<código> de " + base.Host}
	}
	r, err := c.get(ctx, u.Path)
	if err != nil {
		return "", err
	}
	notPage := knowledge.RequestError{Status: r.status, Msg: "o link curto não levou a uma página"}
	if r.status < 300 || r.status >= 400 {
		if err := statusError(r, true); err != nil {
			return "", err
		}
		return "", notPage
	}
	loc, err := url.Parse(r.header.Get("Location"))
	if err != nil {
		return "", notPage
	}
	if loc.Host != "" && !strings.EqualFold(loc.Host, base.Host) {
		return "", knowledge.RequestError{Status: r.status, Msg: "o link curto levou a outro site"}
	}
	m := locationPageID.FindStringSubmatch(loc.Path)
	if m == nil {
		return "", notPage
	}
	return m[1], nil
}
