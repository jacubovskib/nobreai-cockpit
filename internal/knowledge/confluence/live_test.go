//go:build confluence_live

// Conferência ao vivo das respostas gravadas em
// internal/knowledge/confluencetest/testdata contra um Confluence Cloud real.
// Não roda por padrão: precisa da tag confluence_live e das variáveis
// CONFLUENCE_*. O jeito de rodar é scripts/conferir-confluence.sh.
//
// A saída mostra só caminhos de campo, tipos JSON, códigos de status, ids e
// nomes de cabeçalho. Nunca mostra o token, o cabeçalho Authorization, a
// query string (o CQL) nem o corpo ou o título das páginas.

package confluence

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

type liveEnv struct {
	base                      *url.URL // https://<site>, sem caminho
	email, token, page, space string
	short                     string
}

func readLiveEnv(t *testing.T) liveEnv {
	t.Helper()
	get := os.Getenv
	e := liveEnv{
		email: get("CONFLUENCE_EMAIL"),
		token: get("CONFLUENCE_TOKEN"),
		page:  strings.TrimSpace(get("CONFLUENCE_PAGE")),
		space: strings.TrimSpace(get("CONFLUENCE_SPACE")),
		short: strings.TrimSpace(get("CONFLUENCE_SHORT")),
	}
	site := strings.TrimSpace(get("CONFLUENCE_SITE"))
	if site == "" || e.email == "" || e.token == "" || e.page == "" || e.space == "" {
		t.Skip("defina CONFLUENCE_SITE, CONFLUENCE_EMAIL, CONFLUENCE_TOKEN, CONFLUENCE_PAGE e CONFLUENCE_SPACE (use scripts/conferir-confluence.sh)")
	}
	if !regexp.MustCompile(`^\d+$`).MatchString(e.page) {
		t.Fatalf("CONFLUENCE_PAGE precisa ser o id numérico da página (o número depois de /pages/ no link)")
	}
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(strings.TrimRight(site, "/"))
	if err != nil || u.Host == "" {
		t.Fatalf("CONFLUENCE_SITE inválido; use algo como exemplo.atlassian.net")
	}
	// http só no próprio computador; fora dele o token iria sem criptografia.
	if h := u.Hostname(); u.Scheme != "https" && !(u.Scheme == "http" && (h == "127.0.0.1" || h == "localhost")) {
		t.Fatalf("CONFLUENCE_SITE precisa ser https")
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	e.base = u
	return e
}

type liveClient struct {
	env     liveEnv
	hc      *http.Client
	limits  map[string][]string // cabeçalhos de limite vistos, por nome
	last    time.Time
	headers http.Header // cabeçalhos da última resposta
}

func newLiveClient(env liveEnv) *liveClient {
	return &liveClient{
		env: env,
		hc: &http.Client{
			Timeout: 20 * time.Second,
			// Nunca segue redirecionamento: o link curto é lido pelo
			// Location, e o Authorization não vai para outro host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		limits: map[string][]string{},
	}
}

// get faz um GET autenticado em base+path (path pode ter query). Devolve o
// status e o corpo. O erro nunca leva a URL nem a query.
func (c *liveClient) get(path string) (int, []byte, error) {
	if wait := 200*time.Millisecond - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	defer func() { c.last = time.Now() }()
	ref, err := url.Parse(path)
	if err != nil {
		return 0, nil, fmt.Errorf("caminho inválido")
	}
	u := c.env.base.ResolveReference(ref)
	if u.Host != c.env.base.Host || u.Scheme != c.env.base.Scheme {
		return 0, nil, fmt.Errorf("o link aponta para outro site; o login não vai para lá")
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, fmt.Errorf("requisição inválida")
	}
	req.SetBasicAuth(c.env.email, c.env.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // sem a URL, que tem o CQL
		}
		return 0, nil, fmt.Errorf("falha de rede: %v", err)
	}
	defer resp.Body.Close()
	c.headers = resp.Header
	for name, vals := range resp.Header {
		l := strings.ToLower(name)
		if l == "retry-after" || strings.HasPrefix(l, "x-ratelimit-") || strings.HasPrefix(l, "ratelimit-") ||
			strings.HasPrefix(l, "beta-ratelimit") || strings.HasPrefix(l, "beta-retry-after") || strings.HasPrefix(l, "x-beta-ratelimit-") {
			c.limits[name] = vals
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("falha lendo a resposta")
	}
	return resp.StatusCode, body, nil
}

// onlyPath tira a query de um caminho, para o log.
func onlyPath(p string) string {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		return p[:i]
	}
	return p
}

func statusHint(code int) string {
	switch code {
	case http.StatusUnauthorized:
		return " (e-mail ou token recusado)"
	case http.StatusForbidden:
		return " (sem permissão)"
	case http.StatusNotFound:
		return " (não achou; confira o id ou a chave)"
	case http.StatusTooManyRequests:
		return " (limite de taxa; espere e rode de novo)"
	}
	return ""
}

func TestLive(t *testing.T) {
	env := readLiveEnv(t)
	c := newLiveClient(env)
	failed := []string{}

	report := func(item string, lines []string) {
		if len(lines) == 0 {
			t.Logf("item %s: ok", item)
			return
		}
		for _, l := range lines {
			t.Logf("item %s: %s", item, l)
		}
		failed = append(failed, item)
	}
	fetch := func(path string) ([]byte, []string) {
		code, body, err := c.get(path)
		if err != nil {
			return nil, []string{"GET " + onlyPath(path) + ": " + err.Error()}
		}
		if code != http.StatusOK {
			return nil, []string{fmt.Sprintf("GET %s: status %d%s", onlyPath(path), code, statusHint(code))}
		}
		return body, nil
	}
	rec := func(name string) []byte {
		b, err := confluencetest.Recorded.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatalf("lendo %s: %v", name, err)
		}
		return b
	}

	// Item 3 primeiro: sem login válido, o resto não diz nada.
	if body, errs := fetch("/wiki/rest/api/user/current"); errs != nil {
		report("3 (conta)", errs)
		t.Fatalf("o login falhou; confira site, e-mail e token")
	} else {
		report("3 (conta)", ShapeDiff(rec("account.json"), body, AccountPaths))
		var acc map[string]any
		if json.Unmarshal(body, &acc) == nil {
			k := "ausente"
			if v, ok := acc["displayName"]; ok {
				k = kind(v)
			}
			t.Logf("item 3 (conta): displayName veio como %s (informativo; sem ele o nome é o publicName)", k)
		}
	}

	// Item 1: leitura da página em ADF pela API v2.
	pagePath := "/wiki/api/v2/pages/" + url.PathEscape(env.page) + "?body-format=atlas_doc_format"
	if body, errs := fetch(pagePath); errs != nil {
		report("1 (página)", errs)
	} else {
		lines := ShapeDiff(rec("page.json"), body, PagePaths)
		var got struct {
			ID   string `json:"id"`
			Body struct {
				ADF struct {
					Representation string `json:"representation"`
					Value          string `json:"value"`
				} `json:"atlas_doc_format"`
			} `json:"body"`
			Links struct {
				WebUI string `json:"webui"`
				Base  string `json:"base"`
			} `json:"_links"`
		}
		if json.Unmarshal(body, &got) == nil {
			if got.ID != "" && got.ID != env.page {
				lines = append(lines, "diferente: id (a resposta veio com outro id)")
			}
			if r := got.Body.ADF.Representation; r != "" && r != "atlas_doc_format" {
				lines = append(lines, "diferente: body.atlas_doc_format.representation (veio "+r+")")
			}
			if v := got.Body.ADF.Value; v != "" {
				var wantPage struct {
					Body struct {
						ADF struct {
							Value string `json:"value"`
						} `json:"atlas_doc_format"`
					} `json:"body"`
				}
				_ = json.Unmarshal(rec("page.json"), &wantPage)
				for _, l := range ShapeDiff([]byte(wantPage.Body.ADF.Value), []byte(v), ADFPaths) {
					lines = append(lines, "no ADF: "+l)
				}
			}
			// Formato do link: só o que ajuda o decodificador, sem o título.
			t.Logf("item 1 (página): _links.base termina em /wiki: %v; _links.webui começa com /spaces/: %v",
				strings.HasSuffix(got.Links.Base, "/wiki"), strings.HasPrefix(got.Links.WebUI, "/spaces/"))
		}
		report("1 (página)", lines)
	}

	// Item 2: busca CQL pela API v1, com paginação.
	cql := fmt.Sprintf(`space = "%s" AND type = page`, cqlEscape(env.space))
	q := url.Values{"cql": {cql}, "limit": {"1"}, "expand": {"version,space"}}
	searchPath := "/wiki/rest/api/content/search?" + q.Encode()
	if body, errs := fetch(searchPath); errs != nil {
		report("2 (busca)", errs)
	} else {
		lines := ShapeDiff(rec("search.json"), body, SearchPaths)
		var got struct {
			Size  int            `json:"size"`
			Limit int            `json:"limit"`
			Links map[string]any `json:"_links"`
		}
		_ = json.Unmarshal(body, &got)
		next, _ := got.Links["next"].(string)
		if got.Size < got.Limit || got.Size == 0 {
			lines = append(lines, "ausente: _links.next (o espaço precisa de pelo menos duas páginas para conferir a paginação)")
		} else {
			lines = append(lines, ShapeDiff(rec("search.json"), body, SearchNextPaths)...)
		}
		if next != "" {
			nu, err := url.Parse(next)
			cursor := ""
			if err == nil {
				cursor = nu.Query().Get("cursor")
			}
			t.Logf("item 2 (busca): _links.next começa com /rest/: %v; com /wiki/rest/: %v; mantém expand: %v; tem cursor: %v",
				strings.HasPrefix(next, "/rest/"), strings.HasPrefix(next, "/wiki/rest/"),
				err == nil && nu.Query().Get("expand") != "", cursor != "")
			if cursor == "" {
				lines = append(lines, "ausente: cursor em _links.next")
			} else {
				q2 := url.Values{"cql": {cql}, "limit": {"1"}, "expand": {"version,space"}, "cursor": {cursor}}
				if body2, errs := fetch("/wiki/rest/api/content/search?" + q2.Encode()); errs != nil {
					lines = append(lines, errs...)
				} else {
					for _, l := range ShapeDiff(rec("search_page2.json"), body2, SearchPaths) {
						lines = append(lines, "na segunda página: "+l)
					}
				}
			}
		}
		// As formas de CQL que o cql.go gera: id in (…) e lastmodified >= "yyyy-MM-dd HH:mm".
		forms := []string{
			fmt.Sprintf(`id in (%s) AND type = page`, env.page),
			fmt.Sprintf(`space = "%s" AND type = page AND lastmodified >= "2000-01-01 00:00"`, cqlEscape(env.space)),
		}
		for i, f := range forms {
			qf := url.Values{"cql": {f}, "limit": {"1"}, "expand": {"version,space"}}
			b, errs := fetch("/wiki/rest/api/content/search?" + qf.Encode())
			name := []string{"id in (…)", "lastmodified >="}[i]
			if errs != nil {
				lines = append(lines, "CQL com "+name+": "+strings.Join(errs, "; "))
				continue
			}
			var r struct {
				Size int `json:"size"`
			}
			if json.Unmarshal(b, &r) != nil || r.Size == 0 {
				lines = append(lines, "ausente: resultado do CQL com "+name)
			}
		}
		report("2 (busca)", lines)
	}

	// Item 6: lista de espaços pela API v2.
	if body, errs := fetch("/wiki/api/v2/spaces?limit=1"); errs != nil {
		report("6 (espaços)", errs)
	} else {
		lines := ShapeDiff(rec("spaces.json"), body, SpacesPaths)
		var got struct {
			Links map[string]any `json:"_links"`
		}
		_ = json.Unmarshal(body, &got)
		_, hasNext := got.Links["next"]
		t.Logf("item 6 (espaços): _links.next no corpo: %v; cabeçalho Link: %v", hasNext, c.headers.Get("Link") != "")
		q := url.Values{"keys": {env.space}}
		if b, errs := fetch("/wiki/api/v2/spaces?" + q.Encode()); errs != nil {
			lines = append(lines, errs...)
		} else {
			var r struct {
				Results []struct {
					Key string `json:"key"`
				} `json:"results"`
			}
			if json.Unmarshal(b, &r) != nil || len(r.Results) != 1 || r.Results[0].Key != env.space {
				lines = append(lines, "diferente: o filtro keys não devolveu o espaço "+env.space)
			}
		}
		report("6 (espaços)", lines)
	}

	// Item 4: link curto, sem seguir o redirecionamento.
	if env.short == "" {
		t.Logf("item 4 (link curto): pulado; defina CONFLUENCE_SHORT com o link curto da página de teste")
	} else {
		report("4 (link curto)", checkShort(c, env))
	}

	// Item 5: só registra os cabeçalhos de limite que vieram.
	if len(c.limits) == 0 {
		t.Logf("item 5 (limites): nenhum cabeçalho Retry-After, X-RateLimit-* ou RateLimit-* veio (normal longe do limite)")
	} else {
		names := make([]string, 0, len(c.limits))
		for n := range c.limits {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			t.Logf("item 5 (limites): %s: %s", n, strings.Join(c.limits[n], ", "))
		}
	}

	if len(failed) > 0 {
		t.Errorf("itens com diferença: %s", strings.Join(failed, ", "))
	}
}

var pagesID = regexp.MustCompile(`/pages/(\d+)(/|$)`)

func checkShort(c *liveClient, env liveEnv) []string {
	u, err := url.Parse(env.short)
	if err != nil {
		return []string{"CONFLUENCE_SHORT inválido"}
	}
	if u.Host != "" && u.Host != env.base.Host {
		return []string{"CONFLUENCE_SHORT é de outro site"}
	}
	if !strings.HasPrefix(u.Path, "/wiki/x/") {
		return []string{"CONFLUENCE_SHORT precisa ter o caminho /wiki/x/<código>"}
	}
	code, _, err := c.get(u.EscapedPath())
	if err != nil {
		return []string{"GET /wiki/x/…: " + err.Error()}
	}
	if code < 300 || code > 399 {
		return []string{fmt.Sprintf("diferente: o link curto não redireciona (status %d%s)", code, statusHint(code))}
	}
	loc := c.headers.Get("Location")
	if loc == "" {
		return []string{fmt.Sprintf("ausente: Location (status %d)", code)}
	}
	lu, err := url.Parse(loc)
	if err != nil {
		return []string{"diferente: Location não é uma URL"}
	}
	m := pagesID.FindStringSubmatch(lu.Path)
	if m == nil {
		// Não mostra o caminho: pode ter o título da página.
		return []string{fmt.Sprintf("ausente: /pages/<id> no Location (status %d, Location relativo: %v)", code, lu.Host == "")}
	}
	if m[1] != env.page {
		return []string{fmt.Sprintf("diferente: o Location dá o id %s, e a página de teste é %s", m[1], env.page)}
	}
	return nil
}

// cqlEscape escapa aspas e barras invertidas de um valor entre aspas no CQL.
func cqlEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
