package confluence

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

const (
	testEmail = "pessoa@exemplo.com"
	testToken = "tok-NUNCA-NO-LOG"
)

var _ knowledge.Source = (*Client)(nil)

// newFake sobe o Confluence simulado com o login de teste e uma página.
func newFake(t *testing.T) *confluencetest.Fake {
	t.Helper()
	f := confluencetest.New(t)
	f.Auth(testEmail, testToken)
	f.AddPage(confluencetest.FakePage{ID: "12", Title: "Guia de deploy", SpaceKey: "ENG", Version: 2,
		Modified: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)})
	return f
}

func clientFor(base string) *Client {
	c := New(knowledge.Creds{Site: base, Email: testEmail, Token: testToken})
	c.MinGap = 0
	c.AllowLoopbackHTTP = true // o simulado e o servidor de teste são http://127.0.0.1
	return c
}

func TestNewDefaults(t *testing.T) {
	c := New(knowledge.Creds{Site: "https://exemplo.atlassian.net", Email: testEmail, Token: testToken})
	if c.MinGap != 200*time.Millisecond {
		t.Errorf("MinGap = %v, quer 200ms", c.MinGap)
	}
	if c.HC == nil || c.HC.Timeout != 20*time.Second {
		t.Errorf("HC sem o tempo limite de 20 s: %+v", c.HC)
	}
	if c.Base != "https://exemplo.atlassian.net" || c.Email != testEmail || c.Token != testToken {
		t.Errorf("New não copiou a credencial: %+v", c)
	}
}

func TestClientAuthHeader(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Write(recorded(t, "account.json"))
	}))
	defer srv.Close()
	if _, err := clientFor(srv.URL).Account(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(testEmail+":"+testToken))
	if got != want {
		t.Errorf("Authorization = %q, quer %q", got, want)
	}

	// O simulado aceita só o login do Auth.
	f := newFake(t)
	if _, err := clientFor(f.URL()).Account(context.Background()); err != nil {
		t.Errorf("login certo recusado pelo simulado: %v", err)
	}
	bad := New(knowledge.Creds{Site: f.URL(), Email: testEmail, Token: "outro"})
	bad.MinGap = 0
	if _, err := bad.Account(context.Background()); !errors.Is(err, knowledge.ErrAuth) {
		t.Errorf("token errado: %v, quer ErrAuth", err)
	}
}

// recordedServer serve os arquivos gravados como estão, sem passar pelo
// simulado, e guarda a query de cada busca.
func recordedServer(t *testing.T) (*httptest.Server, *[]url.Values) {
	t.Helper()
	var mu sync.Mutex
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/wiki/api/v2/pages/12" && r.URL.Query().Get("body-format") == "atlas_doc_format":
			// O link gravado é do site de exemplo; aqui o site é este servidor.
			w.Write(bytes.ReplaceAll(recorded(t, "page.json"), []byte("https://exemplo.atlassian.net"), []byte("http://"+r.Host)))
		case r.URL.Path == "/wiki/api/v2/spaces":
			w.Write(recorded(t, "spaces.json"))
		case r.URL.Path == "/wiki/rest/api/user/current":
			w.Write(recorded(t, "account.json"))
		case r.URL.Path == "/wiki/rest/api/content/search":
			mu.Lock()
			queries = append(queries, r.URL.Query())
			mu.Unlock()
			if r.URL.Query().Get("cursor") == "cursorExemplo2" {
				w.Write(recorded(t, "search_page2.json"))
			} else {
				w.Write(recorded(t, "search.json"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &queries
}

func TestClientDecodesRecorded(t *testing.T) {
	srv, queries := recordedServer(t)
	c := clientFor(srv.URL)
	ctx := context.Background()

	p, err := c.Page(ctx, "12")
	if err != nil {
		t.Fatal(err)
	}
	wantRef := knowledge.PageRef{ID: "12", Title: "Guia de deploy", SpaceKey: "ENG", Version: 2,
		ModifiedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}
	if !p.ModifiedAt.Equal(wantRef.ModifiedAt) {
		t.Errorf("ModifiedAt = %v", p.ModifiedAt)
	}
	p.PageRef.ModifiedAt = wantRef.ModifiedAt
	if p.PageRef != wantRef {
		t.Errorf("PageRef = %+v, quer %+v", p.PageRef, wantRef)
	}
	if p.URL != srv.URL+"/wiki/spaces/ENG/pages/12/Guia+de+deploy" {
		t.Errorf("URL = %q", p.URL)
	}
	var doc struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(p.Body, &doc); err != nil || doc.Type != "doc" || len(doc.Content) != 6 {
		t.Errorf("Body não é o ADF da página: type=%q nós=%d err=%v", doc.Type, len(doc.Content), err)
	}

	cql := `space = "ENG" AND type = page`
	s1, err := c.Search(ctx, cql, "")
	if err != nil {
		t.Fatal(err)
	}
	if s1.Next != "cursorExemplo2" {
		t.Errorf("Next = %q, quer cursorExemplo2", s1.Next)
	}
	if len(s1.Results) != 2 {
		t.Fatalf("resultados = %d, quer 2", len(s1.Results))
	}
	r0 := s1.Results[0]
	if r0.ID != "12" || r0.Title != "Guia de deploy" || r0.SpaceKey != "ENG" || r0.Version != 2 ||
		!r0.ModifiedAt.Equal(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("primeiro resultado = %+v", r0)
	}
	if r1 := s1.Results[1]; r1.ID != "13" || r1.Version != 5 || r1.SpaceKey != "ENG" {
		t.Errorf("segundo resultado = %+v", r1)
	}
	s2, err := c.Search(ctx, cql, s1.Next)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Next != "" || len(s2.Results) != 1 || s2.Results[0].ID != "14" {
		t.Errorf("segunda página = %+v", s2)
	}
	// A segunda página repete o CQL, o limit e o expand, só com o cursor.
	if len(*queries) != 2 {
		t.Fatalf("buscas = %d", len(*queries))
	}
	q1, q2 := (*queries)[0], (*queries)[1]
	if q1.Get("cql") != cql || q2.Get("cql") != cql {
		t.Errorf("cql = %q / %q", q1.Get("cql"), q2.Get("cql"))
	}
	if q1.Get("expand") != "version,space" || q2.Get("expand") != "version,space" {
		t.Errorf("expand = %q / %q", q1.Get("expand"), q2.Get("expand"))
	}
	if q1.Get("limit") == "" || q1.Get("limit") != q2.Get("limit") {
		t.Errorf("limit = %q / %q", q1.Get("limit"), q2.Get("limit"))
	}
	if q1.Has("cursor") || q2.Get("cursor") != "cursorExemplo2" {
		t.Errorf("cursor = %q / %q", q1.Get("cursor"), q2.Get("cursor"))
	}

	a, err := c.Account(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Pessoa Exemplo" || a.ID != "000000:00000000-0000-0000-0000-000000000001" {
		t.Errorf("Account = %+v", a)
	}

	sp, err := c.Spaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []knowledge.Space{{Key: "ENG", Name: "Engenharia"}, {Key: "OPS", Name: "Operações"}}
	if fmt.Sprint(sp) != fmt.Sprint(want) {
		t.Errorf("Spaces = %+v, quer %+v", sp, want)
	}
}

// displayName pode vir nulo pela privacidade da conta; o nome cai no
// publicName.
func TestClientAccountPublicNameFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.Unmarshal(recorded(t, "account.json"), &m)
		m["displayName"] = nil
		m["publicName"] = "Nome Público"
		json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()
	a, err := clientFor(srv.URL).Account(context.Background())
	if err != nil || a.Name != "Nome Público" {
		t.Errorf("Account = %+v, %v", a, err)
	}
}

func TestClientSpacesFollowCursor(t *testing.T) {
	f := newFake(t)
	f.SetLimit(1)
	sp, err := clientFor(f.URL()).Spaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(sp) != 2 || sp[0].Key != "ENG" || sp[1].Key != "OPS" {
		t.Errorf("Spaces = %+v", sp)
	}
	n := 0
	for _, r := range f.Requests() {
		if r == "GET /wiki/api/v2/spaces" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("leituras da lista de espaços = %d, quer 2 (uma por página)", n)
	}
}

func countReq(f *confluencetest.Fake, want string) int {
	n := 0
	for _, r := range f.Requests() {
		if r == want {
			n++
		}
	}
	return n
}

func TestClientPageSpaceCache(t *testing.T) {
	f := newFake(t)
	f.AddPage(confluencetest.FakePage{ID: "13", Title: "Plantão", SpaceKey: "OPS"})
	c := clientFor(f.URL())
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	ctx := context.Background()

	for _, id := range []string{"12", "13", "12"} {
		if _, err := c.Page(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if n := countReq(f, "GET /wiki/api/v2/spaces"); n != 1 {
		t.Errorf("lista de espaços lida %d vezes em três páginas, quer 1", n)
	}
	p, _ := c.Page(ctx, "13")
	if p.SpaceKey != "OPS" {
		t.Errorf("SpaceKey = %q, quer OPS", p.SpaceKey)
	}

	// Depois de 1 h, a lista é lida de novo.
	now = now.Add(61 * time.Minute)
	if _, err := c.Page(ctx, "12"); err != nil {
		t.Fatal(err)
	}
	if n := countReq(f, "GET /wiki/api/v2/spaces"); n != 2 {
		t.Errorf("lista de espaços lida %d vezes depois de 1 h, quer 2", n)
	}

	// Um espaço que apareceu depois da última leitura faz ler a lista de
	// novo uma vez.
	now = now.Add(2 * time.Minute)
	f.AddPage(confluencetest.FakePage{ID: "30", Title: "Novo", SpaceKey: "NOVO"})
	p, err := c.Page(ctx, "30")
	if err != nil {
		t.Fatal(err)
	}
	if p.SpaceKey != "NOVO" {
		t.Errorf("SpaceKey do espaço novo = %q", p.SpaceKey)
	}
	if n := countReq(f, "GET /wiki/api/v2/spaces"); n != 3 {
		t.Errorf("lista de espaços lida %d vezes, quer 3", n)
	}
}

// errorCases roda cada erro do cliente contra o simulado. Cada caso devolve
// o erro da chamada.
func errorCases(t *testing.T, logf func(string, ...any)) map[string]error {
	t.Helper()
	ctx := context.Background()
	out := map[string]error{}
	run := func(name string, setup func(f *confluencetest.Fake), call func(c *Client) error) {
		f := newFake(t)
		if setup != nil {
			setup(f)
		}
		c := clientFor(f.URL())
		c.Logf = logf
		out[name] = call(c)
	}
	page := func(c *Client) error { _, err := c.Page(ctx, "12"); return err }
	search := func(c *Client) error { _, err := c.Search(ctx, `space = "ENG" AND type = page`, ""); return err }

	run("401", nil, func(c *Client) error {
		c.Token = "errado-" + testToken
		_, err := c.Account(ctx)
		return err
	})
	run("404", func(f *confluencetest.Fake) { f.Delete("12") }, page)
	run("403", func(f *confluencetest.Fake) { f.Forbid("12") }, page)
	run("429", func(f *confluencetest.Fake) { f.FailNext(429, 7*time.Second) }, search)
	run("503", func(f *confluencetest.Fake) { f.FailNext(503, 0) }, search)
	run("fechado", func(f *confluencetest.Fake) { f.Close() }, search)
	run("400", func(f *confluencetest.Fake) { f.FailNext(400, 0) }, search)
	run("404 na busca", func(f *confluencetest.Fake) { f.FailNext(404, 0) }, search)
	run("cql desconhecido", nil, func(c *Client) error {
		_, err := c.Search(ctx, `creator = "x" AND type = page`, "")
		return err
	})

	// Conexão recusada numa porta sem ninguém.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	c := clientFor("http://" + addr)
	c.Logf = logf
	_, out["recusada"] = c.Search(ctx, `space = "ENG" AND type = page`, "")
	return out
}

func TestClientErrors(t *testing.T) {
	errs := errorCases(t, nil)

	if !errors.Is(errs["401"], knowledge.ErrAuth) {
		t.Errorf("401: %v, quer ErrAuth", errs["401"])
	}
	var g knowledge.GoneError
	if !errors.As(errs["404"], &g) || g.Status != 404 {
		t.Errorf("404 em Page: %v, quer GoneError{404}", errs["404"])
	}
	if !errors.As(errs["403"], &g) || g.Status != 403 {
		t.Errorf("403 em Page: %v, quer GoneError{403}", errs["403"])
	}
	var rl knowledge.RateLimitError
	if !errors.As(errs["429"], &rl) || rl.After != 7*time.Second {
		t.Errorf("429: %v, quer RateLimitError{7s}", errs["429"])
	}
	for _, k := range []string{"503", "fechado", "recusada"} {
		if !errors.Is(errs[k], knowledge.ErrTransient) {
			t.Errorf("%s: %v, quer ErrTransient", k, errs[k])
		}
	}
	var re knowledge.RequestError
	if !errors.As(errs["400"], &re) || re.Status != 400 {
		t.Errorf("400: %v, quer RequestError{400}", errs["400"])
	}
	if !errors.As(errs["cql desconhecido"], &re) || re.Status != 400 {
		t.Errorf("CQL que o simulado não entende: %v, quer RequestError{400}", errs["cql desconhecido"])
	}
	if errors.As(errs["404 na busca"], &g) || !errors.As(errs["404 na busca"], &re) || re.Status != 404 {
		t.Errorf("404 fora de Page: %v, quer RequestError{404}", errs["404 na busca"])
	}
}

func TestClient429WithoutRetryAfter(t *testing.T) {
	f := newFake(t)
	f.FailNext(429, 0)
	_, err := clientFor(f.URL()).Account(context.Background())
	var rl knowledge.RateLimitError
	if !errors.As(err, &rl) || rl.After != 0 {
		t.Errorf("429 sem Retry-After: %v, quer RateLimitError{0}", err)
	}
}

func TestClientCanceledContext(t *testing.T) {
	f := newFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := clientFor(f.URL()).Account(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("contexto cancelado: %v", err)
	}
}

func TestClientMinGap(t *testing.T) {
	f := newFake(t)
	c := New(knowledge.Creds{Site: f.URL(), Email: testEmail, Token: testToken})
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := c.Account(ctx); err != nil {
			t.Fatal(err)
		}
	}
	at := f.RequestTimes()
	if len(at) != 2 {
		t.Fatalf("requisições = %d", len(at))
	}
	if gap := at[1].Sub(at[0]); gap < 200*time.Millisecond {
		t.Errorf("intervalo entre requisições = %v, quer pelo menos 200ms", gap)
	}
}

// Várias goroutines usando o mesmo Client: uma requisição por vez.
func TestClientOneRequestAtATime(t *testing.T) {
	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		maxInFlight = max(maxInFlight, inFlight)
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		w.Write(recorded(t, "account.json"))
	}))
	defer srv.Close()
	c := clientFor(srv.URL)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.Account(context.Background()) }()
	}
	wg.Wait()
	if maxInFlight != 1 {
		t.Errorf("requisições ao mesmo tempo = %d, quer 1", maxInFlight)
	}
}

// Review Focus 4: nem a mensagem de erro nem o log levam o token, o
// cabeçalho Authorization ou a query da busca.
func TestClientErrorsNeverLeakToken(t *testing.T) {
	var mu sync.Mutex
	var logs strings.Builder
	logf := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(&logs, format+"\n", args...)
	}
	cred := base64.StdEncoding.EncodeToString([]byte(testEmail + ":" + testToken))
	forbidden := []string{testToken, cred, "Authorization", "authorization", "cql="}
	check := func(name, s string) {
		t.Helper()
		for _, f := range forbidden {
			if strings.Contains(s, f) {
				t.Errorf("%s: %q aparece em %q", name, f, s)
			}
		}
	}

	errs := errorCases(t, logf)
	if len(errs) < 10 {
		t.Fatalf("casos = %d", len(errs))
	}
	for name, err := range errs {
		if err == nil {
			t.Errorf("%s: sem erro", name)
			continue
		}
		check(name, err.Error())
	}

	// Um servidor que devolve no corpo do erro o token, o cabeçalho e a
	// query que recebeu (o simulado também faz isso).
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := http.StatusBadRequest
		if strings.Contains(r.URL.Path, "/pages/") {
			status = http.StatusInternalServerError
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"statusCode":%d,"message":"Authorization: %s token=%s url=%s"}`,
			status, r.Header.Get("Authorization"), testToken, r.URL.String())
	}))
	defer echo.Close()
	c := clientFor(echo.URL)
	c.Logf = logf
	_, err := c.Search(context.Background(), `space = "ENG" AND type = page`, "cur")
	if err == nil {
		t.Fatal("400 sem erro")
	}
	check("400 com eco", err.Error())
	_, err = c.Page(context.Background(), "12")
	if err == nil {
		t.Fatal("500 sem erro")
	}
	check("500 com eco", err.Error())

	if logs.Len() == 0 {
		t.Fatal("o Logf não foi chamado")
	}
	check("log", logs.String())
	if !strings.Contains(logs.String(), "/wiki/rest/api/content/search") {
		t.Errorf("o log não tem o caminho da busca:\n%s", logs.String())
	}
}

// O cliente nunca segue redirecionamento: o Authorization não vai para outro
// endereço.
func TestClientNeverFollowsRedirects(t *testing.T) {
	var hits int
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(recorded(t, "account.json"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/wiki/rest/api/user/current", http.StatusFound)
	}))
	defer srv.Close()
	c := clientFor(srv.URL)
	c.HC = &http.Client{Timeout: time.Second} // mesmo com um HC que seguiria
	_, err := c.Account(context.Background())
	var re knowledge.RequestError
	if !errors.As(err, &re) || re.Status != http.StatusFound {
		t.Errorf("redirecionamento: %v, quer RequestError{302}", err)
	}
	if hits != 0 {
		t.Errorf("o outro servidor recebeu %d requisições", hits)
	}
}

func TestClientPageRejectsBadID(t *testing.T) {
	f := newFake(t)
	for _, id := range []string{"", "12/../spaces", "12?x=1", "abc"} {
		if _, err := clientFor(f.URL()).Page(context.Background(), id); err == nil {
			t.Errorf("Page(%q) sem erro", id)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("ids inválidos fizeram %d requisições", n)
	}
}

func TestResolveShort(t *testing.T) {
	f := newFake(t)
	c := clientFor(f.URL())
	ctx := context.Background()
	link := f.ShortLink("12")
	if !strings.Contains(link, "/wiki/x/DAAAAA") {
		t.Errorf("ShortLink = %q, quer o código da documentação (DAAAAA)", link)
	}
	id, err := c.ResolveShort(ctx, link)
	if err != nil || id != "12" {
		t.Errorf("ResolveShort = %q, %v", id, err)
	}

	// Link de outro site nem é pedido.
	before := len(f.Requests())
	if _, err := c.ResolveShort(ctx, "https://outro.atlassian.net/wiki/x/DAAAAA"); err == nil {
		t.Error("link de outro site aceito")
	}
	if _, err := c.ResolveShort(ctx, f.URL()+"/wiki/spaces/ENG/pages/12"); err == nil {
		t.Error("link que não é curto aceito")
	}
	if len(f.Requests()) != before {
		t.Error("link recusado fez requisição")
	}

	// Página apagada: GoneError.
	f.Delete("12")
	var g knowledge.GoneError
	if _, err := c.ResolveShort(ctx, link); !errors.As(err, &g) || g.Status != 404 {
		t.Errorf("link curto de página apagada: %v", err)
	}
}

func TestResolveShortLocation(t *testing.T) {
	var loc string
	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", strings.ReplaceAll(loc, "SELF", "http://"+r.Host))
		w.WriteHeader(status)
	}))
	defer srv.Close()
	c := clientFor(srv.URL)
	cases := []struct {
		loc    string
		status int
		id     string
	}{
		{"/wiki/spaces/ENG/pages/77/Titulo", http.StatusFound, "77"},
		{"SELF/wiki/spaces/ENG/pages/78/Titulo", http.StatusMovedPermanently, "78"},
		{"/wiki/spaces/ENG/pages/79", http.StatusSeeOther, "79"},
		{"/wiki/spaces/ENG/overview", http.StatusFound, ""},
		{"https://outro.atlassian.net/wiki/spaces/ENG/pages/80/X", http.StatusFound, ""},
		{"", http.StatusOK, ""},
	}
	for _, cs := range cases {
		loc, status = cs.loc, cs.status
		id, err := c.ResolveShort(context.Background(), srv.URL+"/wiki/x/AbC-_1")
		if cs.id == "" {
			if err == nil {
				t.Errorf("Location %q (%d): id %q sem erro", cs.loc, cs.status, id)
			}
			continue
		}
		if err != nil || id != cs.id {
			t.Errorf("Location %q: %q, %v; quer %q", cs.loc, id, err, cs.id)
		}
	}
}

func TestClient5xxSaysOutOfService(t *testing.T) {
	f := newFake(t)
	f.FailNext(503, 0)
	_, err := clientFor(f.URL()).Account(context.Background())
	if !errors.Is(err, knowledge.ErrTransient) {
		t.Fatalf("503: %v, quer ErrTransient", err)
	}
	if want := "o Confluence está fora do ar (respondeu 503)"; err.Error() != want {
		t.Errorf("mensagem = %q, quer %q", err.Error(), want)
	}
	f.Close()
	_, err = clientFor(f.URL()).Account(context.Background())
	if !errors.Is(err, knowledge.ErrTransient) || !strings.HasPrefix(err.Error(), "sem conexão com o Confluence (") {
		t.Errorf("rede: %v", err)
	}
}

// Uma data fora do formato num resultado não derruba a busca: o resultado
// fica, com ModifiedAt zero, e o log registra só o caminho do campo.
func TestClientLenientDates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wiki/rest/api/content/search":
			var m map[string]any
			json.Unmarshal(recorded(t, "search.json"), &m)
			res := m["results"].([]any)
			res[0].(map[string]any)["version"].(map[string]any)["when"] = "20 de novembro"
			res[1].(map[string]any)["version"].(map[string]any)["when"] = "2026-11-18T09:30:00Z" // sem fração
			delete(m["_links"].(map[string]any), "next")
			json.NewEncoder(w).Encode(m)
		case "/wiki/api/v2/pages/12":
			var m map[string]any
			json.Unmarshal(recorded(t, "page.json"), &m)
			m["version"].(map[string]any)["createdAt"] = "ontem"
			json.NewEncoder(w).Encode(m)
		case "/wiki/api/v2/spaces":
			w.Write(recorded(t, "spaces.json"))
		}
	}))
	defer srv.Close()
	var logs strings.Builder
	c := clientFor(srv.URL)
	c.Logf = func(format string, args ...any) { fmt.Fprintf(&logs, format+"\n", args...) }

	sp, err := c.Search(context.Background(), `space = "ENG" AND type = page`, "")
	if err != nil {
		t.Fatalf("uma data ruim derrubou a busca: %v", err)
	}
	if len(sp.Results) != 2 || sp.Results[0].ID != "12" || !sp.Results[0].ModifiedAt.IsZero() {
		t.Errorf("resultados = %+v", sp.Results)
	}
	if want := time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC); !sp.Results[1].ModifiedAt.Equal(want) {
		t.Errorf("data sem fração = %v", sp.Results[1].ModifiedAt)
	}
	p, err := c.Page(context.Background(), "12")
	if err != nil || !p.ModifiedAt.IsZero() || p.Version != 2 {
		t.Errorf("página com data ruim: %+v, %v", p.PageRef, err)
	}
	out := logs.String()
	if !strings.Contains(out, "results[0].version.when") || !strings.Contains(out, "version.createdAt") {
		t.Errorf("o log não registra o campo:\n%s", out)
	}
	if strings.Contains(out, "20 de novembro") || strings.Contains(out, "ontem") {
		t.Errorf("o log leva o valor:\n%s", out)
	}
}

// Quem espera a vez (uma requisição por vez) desiste quando o ctx acaba.
func TestClientLockWaitHonorsContext(t *testing.T) {
	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-release
		w.Write(recorded(t, "account.json"))
	}))
	defer srv.Close()
	defer close(release)
	c := clientFor(srv.URL)
	first := make(chan error, 1)
	go func() { _, err := c.Account(context.Background()); first <- err }()
	<-arrived // a primeira segura a vez

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Account(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("espera pela vez: %v, quer DeadlineExceeded", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a espera durou %v", d)
	}
	release <- struct{}{}
	if err := <-first; err != nil {
		t.Errorf("a primeira falhou: %v", err)
	}
}

// TestPageURLOnlyFromSite: o link da página só vale com o host do site
// configurado e com https (ou http em 127.0.0.1/localhost, com
// AllowLoopbackHTTP). Fora disso a página fica sem link, sem erro.
func TestPageURLOnlyFromSite(t *testing.T) {
	cloud := New(knowledge.Creds{Site: "https://exemplo.atlassian.net"})
	loop := New(knowledge.Creds{Site: "http://127.0.0.1:8080"})
	loop.AllowLoopbackHTTP = true
	loopOff := New(knowledge.Creds{Site: "http://127.0.0.1:8080"})
	const webui = "/spaces/ENG/pages/12/Guia"
	cases := []struct {
		name string
		c    *Client
		base string
		want string
	}{
		{"https do site", cloud, "https://exemplo.atlassian.net/wiki", "https://exemplo.atlassian.net/wiki" + webui},
		{"host em maiúsculas", cloud, "https://EXEMPLO.atlassian.net/wiki", "https://EXEMPLO.atlassian.net/wiki" + webui},
		{"sem base usa o site", cloud, "", "https://exemplo.atlassian.net/wiki" + webui},
		{"outro host", cloud, "https://outro.atlassian.net/wiki", ""},
		{"host parecido", cloud, "https://exemplo.atlassian.net.mal.com/wiki", ""},
		{"http no site de nuvem", cloud, "http://exemplo.atlassian.net/wiki", ""},
		{"javascript", cloud, "javascript://exemplo.atlassian.net/wiki", ""},
		{"loopback com a opção", loop, "http://127.0.0.1:8080/wiki", "http://127.0.0.1:8080/wiki" + webui},
		{"loopback em outra porta", loop, "http://127.0.0.1:9090/wiki", ""},
		{"loopback sem a opção", loopOff, "http://127.0.0.1:8080/wiki", ""},
	}
	for _, tc := range cases {
		got, err := tc.c.pageURL(tc.base, webui)
		if err != nil {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: pageURL = %q, quer %q", tc.name, got, tc.want)
		}
	}
	// webui vazio continua sendo resposta fora do formato.
	if _, err := cloud.pageURL("", ""); err == nil {
		t.Error("webui vazio devia dar erro")
	}
}

// TestClientPageForeignLink: a página com link de outro host entra sem link.
func TestClientPageForeignLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.ReplaceAll(recorded(t, "page.json"), []byte("https://exemplo.atlassian.net"), []byte("https://outro.exemplo.com")))
	}))
	t.Cleanup(srv.Close)
	p, err := clientFor(srv.URL).Page(context.Background(), "12")
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != "" || p.Title != "Guia de deploy" {
		t.Errorf("página = %q com URL %q, quer sem link", p.Title, p.URL)
	}
}
