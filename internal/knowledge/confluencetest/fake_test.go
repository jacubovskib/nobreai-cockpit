package confluencetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluence"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

var t0 = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func adf(text string) []byte {
	return []byte(`{"version":1,"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`)
}

// fixture: uma árvore em ENG (10 > 11 > 12), uma página solta em ENG com
// label, e uma em OPS com a mesma label.
func fixture(t *testing.T) (*confluencetest.Fake, *confluence.Client) {
	t.Helper()
	f := confluencetest.New(t)
	f.AddPage(confluencetest.FakePage{ID: "10", Title: "Arquitetura", SpaceKey: "ENG", Modified: t0})
	f.AddPage(confluencetest.FakePage{ID: "11", Title: "Serviços", SpaceKey: "ENG", Ancestors: []string{"10"}, Modified: t0.Add(time.Hour)})
	f.AddPage(confluencetest.FakePage{ID: "12", Title: "Guia de deploy", SpaceKey: "ENG", Ancestors: []string{"10", "11"},
		Modified: t0.Add(2 * time.Hour), ADF: adf("Publique pelo Pipeline de exemplo")})
	f.AddPage(confluencetest.FakePage{ID: "13", Title: "ADR 1", SpaceKey: "ENG", Labels: []string{"adr"}, Modified: t0.Add(-time.Hour)})
	f.AddPage(confluencetest.FakePage{ID: "20", Title: "ADR de operações", SpaceKey: "OPS", Labels: []string{"adr"}, Modified: t0.Add(3 * time.Hour)})
	c := confluence.New(knowledge.Creds{Site: f.URL(), Email: "pessoa@exemplo.com", Token: "tok"})
	c.MinGap = 0
	c.AllowLoopbackHTTP = true
	return f, c
}

// all segue o Next até o fim.
func all(t *testing.T, c *confluence.Client, cql string) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for i := 0; ; i++ {
		sp, err := c.Search(context.Background(), cql, cursor)
		if err != nil {
			t.Fatalf("Search(%q): %v", cql, err)
		}
		for _, r := range sp.Results {
			ids = append(ids, r.ID)
		}
		if sp.Next == "" || i > 50 {
			return ids
		}
		cursor = sp.Next
	}
}

func TestFakeUnderstandsGeneratedCQL(t *testing.T) {
	_, c := fixture(t)
	since := t0.Add(30 * time.Minute)
	cases := []struct {
		cql  string
		want string
	}{
		{knowledge.InterestCQL("espaco", "ENG", "", nil), "10 11 12 13"},
		{knowledge.InterestCQL("espaco", "OPS", "", nil), "20"},
		{knowledge.InterestCQL("arvore", "10", "", nil), "10 11 12"},
		{knowledge.InterestCQL("arvore", "11", "", nil), "11 12"},
		{knowledge.InterestCQL("label", "adr", "ENG", nil), "13"},
		{knowledge.InterestCQL("label", "adr", "", nil), "13 20"},
		{knowledge.InterestCQL("pagina", "12", "", nil), "12"},
		{knowledge.InterestCQL("espaco", "ENG", "", &since), "11 12"},
		{knowledge.InterestCQL("arvore", "10", "", &since), "11 12"},
		{knowledge.IDsCQL([]string{"13", "20", "99"}), "13 20"},
		{knowledge.TextCQL([]string{"pipeline", "publique"}), "12"},
		{knowledge.TextCQL([]string{"pipeline", "ausente"}), ""},
		{knowledge.TextCQL([]string{"guia"}), "12"}, // o título também conta
		{knowledge.TitleCQL("adr"), "13 20"},
		{knowledge.TitleCQL("DE DEP"), "12"},
		{knowledge.InterestCQL("espaco", "ENG", "", nil) + " order by lastmodified desc", "12 11 10 13"},
		{knowledge.IDsCQL([]string{"10", "20", "13"}) + " ORDER BY lastmodified DESC", "20 10 13"},
	}
	for _, cs := range cases {
		if got := strings.Join(all(t, c, cs.cql), " "); got != cs.want {
			t.Errorf("%s\n  = %q, quer %q", cs.cql, got, cs.want)
		}
	}
}

func TestFakeUnknownCQLIs400(t *testing.T) {
	_, c := fixture(t)
	for _, cql := range []string{
		`creator = "x" AND type = page`,
		`space = "ENG" AND`,
		`space = "ENG" OR type = page`, // OR só entre parênteses, como o cql.go gera
		`space = "ENG" AND type = blogpost`,
		`(id = 1 OR ancestor = 1 AND type = page`,
		`lastmodified >= "ontem" AND type = page`,
	} {
		_, err := c.Search(context.Background(), cql, "")
		var re knowledge.RequestError
		if !errors.As(err, &re) || re.Status != 400 {
			t.Errorf("%s: %v, quer RequestError{400}", cql, err)
		}
	}
}

func TestFakePaginatesAndRecordsCQL(t *testing.T) {
	f, c := fixture(t)
	f.SetLimit(1)
	cql := knowledge.InterestCQL("espaco", "ENG", "", nil)
	if got := strings.Join(all(t, c, cql), " "); got != "10 11 12 13" {
		t.Errorf("com Limit 1 = %q", got)
	}
	cqls := f.CQLs()
	if len(cqls) != 4 {
		t.Fatalf("CQLs = %d, quer 4 (uma por página)", len(cqls))
	}
	for _, q := range cqls {
		if q != cql {
			t.Errorf("CQL recebido = %q, quer %q", q, cql)
		}
	}
	reqs := f.Requests()
	if len(reqs) != 4 || reqs[0] != "GET /wiki/rest/api/content/search" {
		t.Errorf("Requests = %v", reqs)
	}
	if len(f.RequestTimes()) != 4 {
		t.Errorf("RequestTimes = %d", len(f.RequestTimes()))
	}
}

func TestFakeControls(t *testing.T) {
	f, c := fixture(t)
	ctx := context.Background()
	now := t0.Add(48 * time.Hour)
	f.SetClock(func() time.Time { return now })

	p, err := c.Page(ctx, "12")
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 1 || p.SpaceKey != "ENG" || !strings.Contains(string(p.Body), "Pipeline") {
		t.Errorf("Page = %+v", p.PageRef)
	}
	if !strings.HasPrefix(p.URL, f.URL()+"/wiki/spaces/ENG/pages/12/") {
		t.Errorf("URL = %q", p.URL)
	}

	f.Bump("12", adf("Texto todo novo"))
	p, _ = c.Page(ctx, "12")
	if p.Version != 2 || !p.ModifiedAt.Equal(now) || !strings.Contains(string(p.Body), "todo novo") {
		t.Errorf("depois do Bump: versão %d, data %v, corpo %s", p.Version, p.ModifiedAt, p.Body)
	}
	// O Bump aparece na busca incremental.
	since := now.Add(-time.Minute)
	if got := strings.Join(all(t, c, knowledge.InterestCQL("espaco", "ENG", "", &since)), " "); got != "12" {
		t.Errorf("incremental depois do Bump = %q", got)
	}
	if f.PageReads() != 2 {
		t.Errorf("PageReads = %d, quer 2", f.PageReads())
	}

	f.Delete("11")
	f.Forbid("13")
	if got := strings.Join(all(t, c, knowledge.InterestCQL("espaco", "ENG", "", nil)), " "); got != "10 12" {
		t.Errorf("busca com apagada e proibida = %q", got)
	}

	// FailNext vale para uma requisição só.
	f.FailNext(503, 0)
	if _, err := c.Account(ctx); !errors.Is(err, knowledge.ErrTransient) {
		t.Errorf("FailNext(503): %v", err)
	}
	if _, err := c.Account(ctx); err != nil {
		t.Errorf("depois do FailNext: %v", err)
	}

	f.Close()
	f.Close() // duas vezes não é problema
	if _, err := c.Account(ctx); !errors.Is(err, knowledge.ErrTransient) {
		t.Errorf("simulado fechado: %v", err)
	}
}

func TestFakeWithoutAuthAcceptsAnyBasic(t *testing.T) {
	f, c := fixture(t)
	if _, err := c.Account(context.Background()); err != nil {
		t.Errorf("sem Auth, qualquer Basic passa: %v", err)
	}
	resp, err := http.Get(f.URL() + "/wiki/rest/api/user/current")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sem Authorization: %d, quer 401", resp.StatusCode)
	}
}

func post(t *testing.T, url string) int {
	t.Helper()
	resp, err := http.Post(url, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// O controle por HTTP é o que o binário fakeconfluence (Tarefa 20) expõe ao
// roteiro. Ele não precisa de login e não entra em Requests nem CQLs.
func TestFakeHTTPControls(t *testing.T) {
	f := confluencetest.NewServer()
	f.Auth("pessoa@exemplo.com", "tok")
	f.AddPage(confluencetest.FakePage{ID: "12", Title: "Guia de deploy", SpaceKey: "ENG", ADF: adf("Texto antigo")})
	if err := f.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := confluence.New(knowledge.Creds{Site: f.URL(), Email: "pessoa@exemplo.com", Token: "tok"})
	c.MinGap = 0
	c.AllowLoopbackHTTP = true
	ctx := context.Background()

	if s := post(t, f.URL()+"/_fake/bump?id=12"); s != http.StatusOK {
		t.Fatalf("bump: %d", s)
	}
	p, err := c.Page(ctx, "12")
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 2 || strings.Contains(string(p.Body), "antigo") {
		t.Errorf("bump sem corpo deveria trocar o texto todo: versão %d, %s", p.Version, p.Body)
	}
	resp, err := http.Post(f.URL()+"/_fake/bump?id=12", "application/json", strings.NewReader(string(adf("Corpo enviado"))))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	p, _ = c.Page(ctx, "12")
	if p.Version != 3 || !strings.Contains(string(p.Body), "Corpo enviado") {
		t.Errorf("bump com corpo: versão %d, %s", p.Version, p.Body)
	}
	if s := post(t, f.URL()+"/_fake/bump?id=99"); s != http.StatusNotFound {
		t.Errorf("bump de página que não existe: %d", s)
	}

	if s := post(t, f.URL()+"/_fake/forbid?id=12"); s != http.StatusOK {
		t.Fatalf("forbid: %d", s)
	}
	var g knowledge.GoneError
	if _, err := c.Page(ctx, "12"); !errors.As(err, &g) || g.Status != 403 {
		t.Errorf("depois do forbid: %v", err)
	}
	if s := post(t, f.URL()+"/_fake/delete?id=12"); s != http.StatusOK {
		t.Fatalf("delete: %d", s)
	}
	if _, err := c.Page(ctx, "12"); !errors.As(err, &g) || g.Status != 404 {
		t.Errorf("depois do delete: %v", err)
	}
	if s := post(t, f.URL()+"/_fake/fail?status=429&retry_after=7"); s != http.StatusOK {
		t.Fatalf("fail: %d", s)
	}
	var rl knowledge.RateLimitError
	if _, err := c.Account(ctx); !errors.As(err, &rl) || rl.After != 7*time.Second {
		t.Errorf("depois do fail: %v", err)
	}

	for _, r := range f.Requests() {
		if strings.Contains(r, "_fake") {
			t.Errorf("controle registrado em Requests: %s", r)
		}
	}
	if f.PageReads() != 4 {
		t.Errorf("PageReads = %d, quer 4", f.PageReads())
	}

	if s := post(t, f.URL()+"/_fake/close"); s != http.StatusOK {
		t.Fatalf("close: %d", s)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, err := c.Account(ctx)
		if errors.Is(err, knowledge.ErrTransient) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("o simulado não fechou: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Aspas e barras invertidas escapadas pelo cql.go chegam certas ao
// simulado.
func TestFakeEscapedValues(t *testing.T) {
	f, c := fixture(t)
	f.AddPage(confluencetest.FakePage{ID: "30", Title: `Caminho C:\dados "novo"`, SpaceKey: "ENG", Labels: []string{`a"b`}})
	for _, cql := range []string{
		knowledge.InterestCQL("label", `a"b`, "ENG", nil),
		knowledge.TitleCQL(`C:\dados "novo"`),
		knowledge.TextCQL([]string{`c:\dados`}),
	} {
		if got := strings.Join(all(t, c, cql), " "); got != "30" {
			t.Errorf("%s = %q, quer 30", cql, got)
		}
	}
}

// Os campos que o simulado monta na busca passam pelo decodificador do
// cliente.
func TestFakeSearchFieldsDecode(t *testing.T) {
	f, c := fixture(t)
	f.Bump("20", nil)
	sp, err := c.Search(context.Background(), knowledge.IDsCQL([]string{"12", "20"}), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Results) != 2 {
		t.Fatalf("resultados = %+v", sp.Results)
	}
	r0, r1 := sp.Results[0], sp.Results[1]
	if r0.ID != "12" || r0.Title != "Guia de deploy" || r0.SpaceKey != "ENG" || r0.Version != 1 || !r0.ModifiedAt.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("página 12 = %+v", r0)
	}
	if r1.ID != "20" || r1.Title != "ADR de operações" || r1.SpaceKey != "OPS" || r1.Version != 2 || r1.ModifiedAt.IsZero() {
		t.Errorf("página 20 = %+v", r1)
	}
}

// rawGet lê uma rota do simulado sem o cliente.
func rawGet(t *testing.T, url string) []byte {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.SetBasicAuth("pessoa@exemplo.com", "tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %v", url, resp.StatusCode, err)
	}
	return b
}

func recordedFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := confluencetest.Recorded.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// As respostas do simulado têm a forma das gravadas, nos mesmos caminhos
// que a conferência ao vivo usa.
func TestFakeShapeMatchesRecorded(t *testing.T) {
	f, _ := fixture(t)
	f.SetLimit(1)
	base := f.URL()
	cql := url.QueryEscape(knowledge.InterestCQL("espaco", "ENG", "", nil))
	cases := []struct {
		name, want, path string
		paths            []string
	}{
		{"page", "page.json", "/wiki/api/v2/pages/12?body-format=atlas_doc_format", confluence.PagePaths},
		{"search", "search.json", "/wiki/rest/api/content/search?limit=50&expand=version,space&cql=" + cql, confluence.SearchPaths},
		{"search next", "search.json", "/wiki/rest/api/content/search?limit=50&expand=version,space&cql=" + cql, confluence.SearchNextPaths},
		{"account", "account.json", "/wiki/rest/api/user/current", confluence.AccountPaths},
		{"spaces", "spaces.json", "/wiki/api/v2/spaces?limit=250", confluence.SpacesPaths},
	}
	for _, cs := range cases {
		got := rawGet(t, base+cs.path)
		if diff := confluence.ShapeDiff(recordedFile(t, cs.want), got, cs.paths); diff != nil {
			t.Errorf("%s: %v", cs.name, diff)
		}
	}

	// O ADF dentro do texto também tem a forma gravada.
	var page struct {
		Body struct {
			ADF struct {
				Value string `json:"value"`
			} `json:"atlas_doc_format"`
		} `json:"body"`
	}
	json.Unmarshal(rawGet(t, base+"/wiki/api/v2/pages/12?body-format=atlas_doc_format"), &page)
	var rec struct {
		Body struct {
			ADF struct {
				Value string `json:"value"`
			} `json:"atlas_doc_format"`
		} `json:"body"`
	}
	json.Unmarshal(recordedFile(t, "page.json"), &rec)
	if diff := confluence.ShapeDiff([]byte(rec.Body.ADF.Value), []byte(page.Body.ADF.Value), confluence.ADFPaths); diff != nil {
		t.Errorf("ADF: %v", diff)
	}
}
