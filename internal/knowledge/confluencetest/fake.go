package confluencetest

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// FakePage é uma página do Confluence simulado. Version 0 vira 1, e
// Modified zero vira a hora do AddPage. ADF nil ganha um parágrafo com o
// título. Ancestors são os ids de cima, da raiz até o pai.
type FakePage struct {
	ID, Title, SpaceKey string
	Version             int
	Modified            time.Time
	Labels              []string
	Ancestors           []string
	ADF                 []byte
}

type fakePage struct {
	FakePage
	deleted, forbidden bool
}

type fakeSpace struct {
	id        int
	key, name string
}

type failure struct {
	status     int
	retryAfter time.Duration
}

type request struct {
	line string // "GET /caminho"
	cql  string // só na busca
	at   time.Time
}

// Fake é o Confluence Cloud simulado: as rotas que o cliente usa, com as
// respostas montadas a partir de Recorded (a mesma forma que o
// decodificador lê). Entende só o CQL que internal/knowledge/cql.go gera e
// responde 400 ao resto, para que uma mudança lá não passe calada.
//
// Sem Auth, aceita qualquer Basic auth; sem Authorization, sempre 401.
//
// O corpo das respostas de erro repete o Authorization e a query recebidos,
// de propósito: o teste de vazamento só prova alguma coisa se o corpo tiver
// o que não pode vazar.
//
// O controle por HTTP fica em /_fake/ (só do próprio computador, sem login,
// fora de Requests, CQLs e PageReads): POST /_fake/bump?id= (corpo = ADF
// novo, ou vazio para um texto todo novo), /_fake/delete?id=,
// /_fake/forbid?id=, /_fake/fail?status=&retry_after=<segundos> e
// /_fake/close.
type Fake struct {
	mu        sync.Mutex
	srv       *http.Server
	url       string
	closed    bool
	email     string
	token     string
	authSet   bool
	limit     int
	now       func() time.Time
	pages     map[string]*fakePage
	order     []string
	spaces    []fakeSpace
	fails     []failure
	reqs      []request
	pageReads int
}

// NewServer monta o simulado sem subir; Start sobe. É o construtor do
// binário fakeconfluence (sem *testing.T). Vem com os espaços ENG e OPS de
// spaces.json.
func NewServer() *Fake {
	f := &Fake{pages: map[string]*fakePage{}}
	for _, s := range tmpl.spaces {
		f.spaces = append(f.spaces, s)
	}
	return f
}

// New sobe o simulado num endereço livre do 127.0.0.1 e o fecha no fim do
// teste.
func New(t testing.TB) *Fake {
	t.Helper()
	f := NewServer()
	if err := f.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("subindo o Confluence simulado: %v", err)
	}
	t.Cleanup(f.Close)
	return f
}

// Start escuta em addr ("" = 127.0.0.1 numa porta livre) e atende em
// segundo plano.
func (f *Fake) Start(addr string) error {
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second}
	f.mu.Lock()
	f.srv, f.url, f.closed = srv, "http://"+ln.Addr().String(), false
	f.mu.Unlock()
	go srv.Serve(ln)
	return nil
}

// Close derruba o servidor, como um Confluence fora do ar: a próxima
// requisição dá conexão recusada. Pode ser chamado mais de uma vez.
func (f *Fake) Close() {
	f.mu.Lock()
	srv := f.srv
	done := f.closed
	f.closed = true
	f.mu.Unlock()
	if srv != nil && !done {
		srv.Close()
	}
}

// URL é o endereço do simulado (http://127.0.0.1:porta), o "site" da
// credencial.
func (f *Fake) URL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.url
}

// Auth fixa o único login aceito; o resto recebe 401.
func (f *Fake) Auth(email, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.email, f.token, f.authSet = email, token, true
}

// SetLimit põe um teto de resultados por página na busca e na lista de
// espaços (0 = o limit pedido), para testar a paginação.
func (f *Fake) SetLimit(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limit = n
}

// SetClock troca o relógio do AddPage e do Bump (nil = time.Now).
func (f *Fake) SetClock(now func() time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

func (f *Fake) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// AddPage põe (ou troca) uma página. Um espaço novo entra na lista de
// espaços com o nome igual à chave.
func (f *Fake) AddPage(p FakePage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Modified.IsZero() {
		p.Modified = f.clock()
	}
	if p.ADF == nil {
		p.ADF = paragraphs("Conteúdo da página " + p.Title + ".")
	}
	p.Labels = append([]string(nil), p.Labels...)
	p.Ancestors = append([]string(nil), p.Ancestors...)
	if _, ok := f.pages[p.ID]; !ok {
		f.order = append(f.order, p.ID)
	}
	f.pages[p.ID] = &fakePage{FakePage: p}
	f.spaceID(p.SpaceKey)
}

// spaceID dá o id do espaço, criando-o se preciso. Chame com f.mu.
func (f *Fake) spaceID(key string) int {
	next := 1
	for _, s := range f.spaces {
		if strings.EqualFold(s.key, key) {
			return s.id
		}
		next = max(next, s.id+1)
	}
	f.spaces = append(f.spaces, fakeSpace{id: next, key: key, name: key})
	return next
}

func (f *Fake) mustPage(op, id string) *fakePage {
	p := f.pages[id]
	if p == nil {
		panic(fmt.Sprintf("confluencetest: %s de uma página que não existe: %s", op, id))
	}
	return p
}

// Bump sobe a versão da página em 1, com o ADF novo (nil = um texto todo
// novo, grande o bastante para contar como "mudou muito") e a data
// avançada.
func (f *Fake) Bump(id string, adf []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bump(f.mustPage("Bump", id), adf)
}

func (f *Fake) bump(p *fakePage, adf []byte) {
	p.Version++
	if adf == nil {
		adf = rewritten(p.Title, p.Version)
	}
	p.ADF = adf
	now := f.clock()
	if floor := p.Modified.Add(time.Minute); now.Before(floor) {
		now = floor
	}
	p.Modified = now
}

// Delete faz a página sumir: 404 na leitura e fora da busca.
func (f *Fake) Delete(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mustPage("Delete", id).deleted = true
}

// Forbid tira a permissão da conta: 403 na leitura e fora da busca.
func (f *Fake) Forbid(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mustPage("Forbid", id).forbidden = true
}

// FailNext faz a próxima requisição (qualquer rota) responder status. Com
// retryAfter > 0 vai o Retry-After em segundos; o 429 leva também os
// cabeçalhos de 429.txt. Chamadas seguidas enfileiram.
func (f *Fake) FailNext(status int, retryAfter time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails = append(f.fails, failure{status, retryAfter})
}

// Requests são as requisições recebidas, em ordem, como "GET /caminho"
// (sem query).
func (f *Fake) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.reqs))
	for i, r := range f.reqs {
		out[i] = r.line
	}
	return out
}

// CQLs são os CQL de todas as buscas recebidas, em ordem.
func (f *Fake) CQLs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.reqs {
		if r.cql != "" {
			out = append(out, r.cql)
		}
	}
	return out
}

// RequestTimes é a hora de chegada de cada requisição, na ordem de
// Requests.
func (f *Fake) RequestTimes() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]time.Time, len(f.reqs))
	for i, r := range f.reqs {
		out[i] = r.at
	}
	return out
}

// PageReads conta as leituras de página (GET /wiki/api/v2/pages/{id}),
// inclusive as que deram 403 ou 404.
func (f *Fake) PageReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pageReads
}

// ShortLink é o link curto da página, no código do Data Center (id em 4
// bytes little-endian, base64 sem "=", com / → - e + → _), o mesmo do
// _links.tinyui de page.json.
func (f *Fake) ShortLink(id string) string {
	return f.URL() + "/wiki/x/" + shortCode(id)
}

func shortCode(id string) string {
	n, _ := strconv.ParseUint(id, 10, 64)
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, n)
	if n <= 0xFFFFFFFF {
		b = b[:4]
	}
	s := strings.TrimRight(base64.StdEncoding.EncodeToString(b), "=")
	return strings.NewReplacer("/", "-", "+", "_").Replace(s)
}

func shortID(code string) (string, bool) {
	s := strings.NewReplacer("-", "/", "_", "+").Replace(code)
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) == 0 || len(b) > 8 {
		return "", false
	}
	full := make([]byte, 8)
	copy(full, b)
	return strconv.FormatUint(binary.LittleEndian.Uint64(full), 10), true
}

// ServeHTTP atende as rotas da API e o controle /_fake/.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/_fake/") {
		f.control(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	req := request{line: r.Method + " " + r.URL.Path, at: time.Now()}
	if r.URL.Path == "/wiki/rest/api/content/search" {
		req.cql = r.URL.Query().Get("cql")
	}
	f.reqs = append(f.reqs, req)

	if len(f.fails) > 0 {
		fl := f.fails[0]
		f.fails = f.fails[1:]
		if fl.status == http.StatusTooManyRequests {
			for k, v := range tmpl.rateHeaders {
				w.Header()[k] = v
			}
			w.Header().Del("Retry-After")
		}
		if fl.retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int((fl.retryAfter+time.Second-1)/time.Second)))
		}
		f.writeError(w, r, fl.status, "falha pedida pelo teste")
		return
	}
	if user, pass, ok := r.BasicAuth(); !ok || (f.authSet && (user != f.email || pass != f.token)) {
		f.writeError(w, r, http.StatusUnauthorized, "login recusado")
		return
	}
	if r.Method != http.MethodGet {
		f.writeError(w, r, http.StatusMethodNotAllowed, "só GET")
		return
	}
	path := r.URL.Path
	switch {
	case path == "/wiki/rest/api/user/current":
		f.account(w)
	case path == "/wiki/api/v2/spaces":
		f.spacesList(w, r)
	case strings.HasPrefix(path, "/wiki/api/v2/pages/"):
		f.page(w, r, strings.TrimPrefix(path, "/wiki/api/v2/pages/"))
	case path == "/wiki/rest/api/content/search":
		f.search(w, r)
	case strings.HasPrefix(path, "/wiki/x/"):
		f.short(w, r, strings.TrimPrefix(path, "/wiki/x/"))
	default:
		f.writeError(w, r, http.StatusNotFound, "rota que o simulado não tem")
	}
}

// writeError responde no formato de erro da API v1, repetindo o que o
// cliente mandou (veja o comentário do Fake).
func (f *Fake) writeError(w http.ResponseWriter, r *http.Request, status int, why string) {
	msg := fmt.Sprintf("%s: %s (Authorization: %s; query: %s)", http.StatusText(status), why,
		r.Header.Get("Authorization"), r.URL.RawQuery)
	writeJSON(w, status, map[string]any{"statusCode": status, "message": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (f *Fake) account(w http.ResponseWriter) {
	m := tmpl.object("account.json")
	if f.authSet {
		m["email"] = f.email
	}
	writeJSON(w, http.StatusOK, m)
}

// window aplica o limit e o cursor de uma lista de n itens. O cursor é o
// deslocamento, em base64.
func (f *Fake) window(q url.Values, n int) (start, end, limit int, err error) {
	limit = 25
	if s := q.Get("limit"); s != "" {
		if limit, err = strconv.Atoi(s); err != nil || limit < 1 {
			return 0, 0, 0, errors.New("limit inválido")
		}
	}
	if f.limit > 0 && limit > f.limit {
		limit = f.limit
	}
	if c := q.Get("cursor"); c != "" {
		raw, derr := base64.RawURLEncoding.DecodeString(c)
		if derr != nil {
			return 0, 0, 0, errors.New("cursor inválido")
		}
		if start, err = strconv.Atoi(strings.TrimPrefix(string(raw), "offset=")); err != nil || start < 0 {
			return 0, 0, 0, errors.New("cursor inválido")
		}
	}
	start = min(start, n)
	end = min(start+limit, n)
	return start, end, limit, nil
}

func cursorFor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("offset=" + strconv.Itoa(offset)))
}

func (f *Fake) spacesList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	start, end, limit, err := f.window(q, len(f.spaces))
	if err != nil {
		f.writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	m := tmpl.object("spaces.json")
	var results []any
	for _, s := range f.spaces[start:end] {
		it := tmpl.spaceItem()
		it["id"] = strconv.Itoa(s.id)
		it["key"] = s.key
		it["name"] = s.name
		it["_links"] = map[string]any{"webui": "/spaces/" + s.key}
		results = append(results, it)
	}
	m["results"] = nonNil(results)
	links := map[string]any{"base": f.url + "/wiki"}
	if end < len(f.spaces) {
		links["next"] = "/api/v2/spaces?limit=" + strconv.Itoa(limit) + "&cursor=" + cursorFor(end)
	}
	m["_links"] = links
	writeJSON(w, http.StatusOK, m)
}

func (f *Fake) visible(id string) (*fakePage, int) {
	p := f.pages[id]
	switch {
	case p == nil || p.deleted:
		return nil, http.StatusNotFound
	case p.forbidden:
		return nil, http.StatusForbidden
	}
	return p, http.StatusOK
}

func (f *Fake) webui(p *fakePage) string {
	return "/spaces/" + p.SpaceKey + "/pages/" + p.ID + "/" + url.QueryEscape(p.Title)
}

func fmtTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (f *Fake) page(w http.ResponseWriter, r *http.Request, id string) {
	f.pageReads++
	if bf := r.URL.Query().Get("body-format"); bf != "atlas_doc_format" {
		f.writeError(w, r, http.StatusBadRequest, "body-format diferente de atlas_doc_format")
		return
	}
	p, status := f.visible(id)
	if p == nil {
		f.writeError(w, r, status, "página")
		return
	}
	m := tmpl.object("page.json")
	m["id"] = p.ID
	m["title"] = p.Title
	m["spaceId"] = strconv.Itoa(f.spaceID(p.SpaceKey))
	m["parentId"] = nil
	if n := len(p.Ancestors); n > 0 {
		m["parentId"] = p.Ancestors[n-1]
	}
	v := m["version"].(map[string]any)
	v["number"] = p.Version
	v["createdAt"] = fmtTime(p.Modified)
	adf := m["body"].(map[string]any)["atlas_doc_format"].(map[string]any)
	adf["value"] = string(p.ADF)
	m["_links"] = map[string]any{
		"webui":  f.webui(p),
		"editui": "/pages/resumedraft.action?draftId=" + p.ID,
		"tinyui": "/x/" + shortCode(p.ID),
		"base":   f.url + "/wiki",
	}
	writeJSON(w, http.StatusOK, m)
}

func (f *Fake) short(w http.ResponseWriter, r *http.Request, code string) {
	id, ok := shortID(code)
	if !ok {
		f.writeError(w, r, http.StatusNotFound, "link curto")
		return
	}
	p, status := f.visible(id)
	if p == nil {
		f.writeError(w, r, status, "link curto")
		return
	}
	w.Header().Set("Location", "/wiki"+f.webui(p))
	w.WriteHeader(http.StatusFound)
}

func (f *Fake) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cql := q.Get("cql")
	match, byModified, err := parseCQL(cql)
	if err != nil {
		f.writeError(w, r, http.StatusBadRequest, "CQL que o simulado não entende: "+err.Error())
		return
	}
	var found []*fakePage
	for _, id := range f.order {
		if p := f.pages[id]; !p.deleted && !p.forbidden && match(p) {
			found = append(found, p)
		}
	}
	if byModified {
		sort.SliceStable(found, func(i, j int) bool { return found[i].Modified.After(found[j].Modified) })
	}
	start, end, limit, err := f.window(q, len(found))
	if err != nil {
		f.writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	expand := "," + q.Get("expand") + ","
	var results []any
	for _, p := range found[start:end] {
		it := tmpl.searchItem()
		it["id"] = p.ID
		it["title"] = p.Title
		// Sem o expand, version e space ficam de fora, como na API.
		if strings.Contains(expand, ",space,") {
			sp := it["space"].(map[string]any)
			sp["id"] = f.spaceID(p.SpaceKey)
			sp["key"] = p.SpaceKey
			sp["name"] = f.spaceName(p.SpaceKey)
		} else {
			delete(it, "space")
		}
		if strings.Contains(expand, ",version,") {
			v := it["version"].(map[string]any)
			v["number"] = p.Version
			v["when"] = fmtTime(p.Modified)
		} else {
			delete(it, "version")
		}
		results = append(results, it)
	}
	m := tmpl.object("search.json")
	m["results"] = nonNil(results)
	m["start"] = start
	m["limit"] = limit
	m["size"] = end - start
	links := map[string]any{"base": f.url + "/wiki", "context": "/wiki"}
	if end < len(found) {
		nq := url.Values{}
		nq.Set("cql", cql)
		nq.Set("limit", strconv.Itoa(limit))
		nq.Set("expand", q.Get("expand"))
		nq.Set("cursor", cursorFor(end))
		// Sem /wiki, como no exemplo da documentação.
		links["next"] = "/rest/api/content/search?" + nq.Encode()
	}
	m["_links"] = links
	writeJSON(w, http.StatusOK, m)
}

func (f *Fake) spaceName(key string) string {
	for _, s := range f.spaces {
		if strings.EqualFold(s.key, key) {
			return s.name
		}
	}
	return key
}

func nonNil(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

// control atende /_fake/: só POST, só do próprio computador.
func (f *Fake) control(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		http.Error(w, "só do próprio computador", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	if r.URL.Path == "/_fake/close" {
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		go f.Close()
		return
	}
	if r.URL.Path == "/_fake/fail" {
		status, err := strconv.Atoi(q.Get("status"))
		if err != nil || status < 100 || status > 599 {
			http.Error(w, "status inválido", http.StatusBadRequest)
			return
		}
		secs, _ := strconv.Atoi(q.Get("retry_after"))
		f.FailNext(status, time.Duration(secs)*time.Second)
		w.WriteHeader(http.StatusOK)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, "corpo ilegível", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.pages[q.Get("id")]
	if p == nil {
		http.Error(w, "página que não existe", http.StatusNotFound)
		return
	}
	switch r.URL.Path {
	case "/_fake/bump":
		var adf []byte
		if len(bytes.TrimSpace(body)) > 0 {
			if !json.Valid(body) {
				http.Error(w, "o corpo precisa ser o ADF em JSON", http.StatusBadRequest)
				return
			}
			adf = body
		}
		f.bump(p, adf)
	case "/_fake/delete":
		p.deleted = true
	case "/_fake/forbid":
		p.forbidden = true
	default:
		http.Error(w, "controle que o simulado não tem", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "version": p.Version})
}

// paragraphs monta um ADF com um parágrafo por texto.
func paragraphs(texts ...string) []byte {
	var content []any
	for _, t := range texts {
		content = append(content, map[string]any{
			"type":    "paragraph",
			"content": []any{map[string]any{"type": "text", "text": t}},
		})
	}
	b, _ := json.Marshal(map[string]any{"version": 1, "type": "doc", "content": content})
	return b
}

// rewritten é o texto todo novo do Bump sem ADF: mais de 600 caracteres
// sem nada do texto anterior, para passar da regra do "mudou muito".
func rewritten(title string, version int) []byte {
	var texts []string
	for i := 1; i <= 4; i++ {
		texts = append(texts, fmt.Sprintf(
			"Revisão %d, parte %d, de %s: este trecho foi reescrito do zero no Confluence simulado, "+
				"com instruções novas que substituem tudo o que a versão anterior dizia sobre o assunto, "+
				"inclusive responsáveis, prazos, exceções e o passo a passo completo.", version, i, title))
	}
	return paragraphs(texts...)
}

// Moldes tirados de Recorded.
var tmpl = loadTemplates()

type templates struct {
	raw           map[string][]byte
	searchItemRaw []byte
	spaceItemRaw  []byte
	spaces        []fakeSpace
	rateHeaders   http.Header
}

func loadTemplates() *templates {
	t := &templates{raw: map[string][]byte{}}
	for _, name := range []string{"page.json", "search.json", "account.json", "spaces.json"} {
		b, err := Recorded.ReadFile("testdata/" + name)
		if err != nil {
			panic("confluencetest: " + err.Error())
		}
		t.raw[name] = b
	}
	var s struct {
		Results []json.RawMessage `json:"results"`
	}
	json.Unmarshal(t.raw["search.json"], &s)
	t.searchItemRaw = s.Results[0]
	var sp struct {
		Results []json.RawMessage `json:"results"`
	}
	json.Unmarshal(t.raw["spaces.json"], &sp)
	t.spaceItemRaw = sp.Results[0]
	for _, r := range sp.Results {
		var v struct{ ID, Key, Name string }
		json.Unmarshal(r, &v)
		id, _ := strconv.Atoi(v.ID)
		t.spaces = append(t.spaces, fakeSpace{id: id, key: v.Key, name: v.Name})
	}
	b, err := Recorded.ReadFile("testdata/429.txt")
	if err != nil {
		panic("confluencetest: " + err.Error())
	}
	t.rateHeaders = http.Header{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Scan() // linha de status
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok {
			t.rateHeaders.Add(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	return t
}

func decodeObject(b []byte) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		panic("confluencetest: molde inválido: " + err.Error())
	}
	return m
}

// object é uma cópia nova da resposta gravada.
func (t *templates) object(name string) map[string]any { return decodeObject(t.raw[name]) }
func (t *templates) searchItem() map[string]any        { return decodeObject(t.searchItemRaw) }
func (t *templates) spaceItem() map[string]any         { return decodeObject(t.spaceItemRaw) }

// O CQL que o simulado entende é o que internal/knowledge/cql.go gera:
//
//	consulta := e [order by lastmodified desc]
//	e        := termo (AND termo)*
//	termo    := "(" termo (OR termo)* ")" | condição
//	condição := space = "X" | label = "X" | ancestor = N | id = N
//	          | id in (N, …) | lastmodified >= "yyyy-MM-dd HH:mm"
//	          | text ~ "palavras" | title ~ "trecho" | type = page
//
// OR só entre parênteses, como o cql.go gera. As palavras-chave não ligam
// para maiúsculas. O lastmodified é lido em UTC (o Confluence real usa o
// fuso da conta; a folga de um dia do agendador cobre a diferença). text ~
// exige todas as palavras no título ou no texto, sem ligar para
// maiúsculas; title ~ é um trecho do título, também sem ligar para
// maiúsculas. Nenhuma das duas regras foi conferida contra um site real.

type pred func(p *fakePage) bool

type token struct {
	kind string // word, num, str, op, punct
	val  string
}

func tokenize(s string) ([]token, error) {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			i++
		case c == '(' || c == ')' || c == ',':
			out = append(out, token{"punct", string(c)})
			i++
		case c == '=' || c == '~':
			out = append(out, token{"op", string(c)})
			i++
		case c == '>' && i+1 < len(s) && s[i+1] == '=':
			out = append(out, token{"op", ">="})
			i += 2
		case c == '"':
			var b strings.Builder
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' {
					j++
					if j >= len(s) {
						return nil, errors.New("barra no fim do texto")
					}
				}
				b.WriteByte(s[j])
			}
			if j >= len(s) {
				return nil, errors.New("aspas sem fechar")
			}
			out = append(out, token{"str", b.String()})
			i = j + 1
		case c >= '0' && c <= '9':
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			out = append(out, token{"num", s[i:j]})
			i = j
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_':
			j := i
			for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] == '_' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			out = append(out, token{"word", s[i:j]})
			i = j
		default:
			return nil, fmt.Errorf("caractere %q", c)
		}
	}
	return out, nil
}

type cqlParser struct {
	toks []token
	pos  int
}

func (p *cqlParser) peek() token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return token{}
}

func (p *cqlParser) next() token {
	t := p.peek()
	p.pos++
	return t
}

func (p *cqlParser) keyword(w string) bool {
	if t := p.peek(); t.kind == "word" && strings.EqualFold(t.val, w) {
		p.pos++
		return true
	}
	return false
}

func (p *cqlParser) expect(kind, val string) error {
	t := p.next()
	if t.kind != kind || (val != "" && t.val != val) {
		return fmt.Errorf("esperava %s %q, veio %q", kind, val, t.val)
	}
	return nil
}

// parseCQL devolve o filtro e se a ordem é por lastmodified desc.
func parseCQL(s string) (pred, bool, error) {
	toks, err := tokenize(s)
	if err != nil {
		return nil, false, err
	}
	p := &cqlParser{toks: toks}
	match, err := p.and()
	if err != nil {
		return nil, false, err
	}
	byModified := false
	if p.keyword("order") {
		if !p.keyword("by") || !p.keyword("lastmodified") || !p.keyword("desc") {
			return nil, false, errors.New("só order by lastmodified desc")
		}
		byModified = true
	}
	if p.pos != len(p.toks) {
		return nil, false, fmt.Errorf("sobrou %q", p.peek().val)
	}
	return match, byModified, nil
}

func (p *cqlParser) and() (pred, error) {
	first, err := p.term()
	if err != nil {
		return nil, err
	}
	all := []pred{first}
	for p.keyword("and") {
		t, err := p.term()
		if err != nil {
			return nil, err
		}
		all = append(all, t)
	}
	return func(pg *fakePage) bool {
		for _, m := range all {
			if !m(pg) {
				return false
			}
		}
		return true
	}, nil
}

func (p *cqlParser) term() (pred, error) {
	if t := p.peek(); t.kind == "punct" && t.val == "(" {
		p.pos++
		first, err := p.term()
		if err != nil {
			return nil, err
		}
		alts := []pred{first}
		for p.keyword("or") {
			t, err := p.term()
			if err != nil {
				return nil, err
			}
			alts = append(alts, t)
		}
		if err := p.expect("punct", ")"); err != nil {
			return nil, err
		}
		return func(pg *fakePage) bool {
			for _, m := range alts {
				if m(pg) {
					return true
				}
			}
			return false
		}, nil
	}
	return p.cond()
}

func (p *cqlParser) value(kind string) (string, error) {
	t := p.next()
	if t.kind != kind {
		return "", fmt.Errorf("esperava %s, veio %q", kind, t.val)
	}
	return t.val, nil
}

func (p *cqlParser) cond() (pred, error) {
	field := p.next()
	if field.kind != "word" {
		return nil, fmt.Errorf("esperava um campo, veio %q", field.val)
	}
	name := strings.ToLower(field.val)
	if name == "id" && p.keyword("in") {
		if err := p.expect("punct", "("); err != nil {
			return nil, err
		}
		ids := map[string]bool{}
		for {
			id, err := p.value("num")
			if err != nil {
				return nil, err
			}
			ids[id] = true
			if t := p.next(); t.kind == "punct" && t.val == ")" {
				break
			} else if t.kind != "punct" || t.val != "," {
				return nil, fmt.Errorf("esperava , ou ), veio %q", t.val)
			}
		}
		return func(pg *fakePage) bool { return ids[pg.ID] }, nil
	}
	op := p.next()
	if op.kind != "op" {
		return nil, fmt.Errorf("esperava um operador depois de %s", name)
	}
	switch name + " " + op.val {
	case "space =":
		v, err := p.value("str")
		return func(pg *fakePage) bool { return strings.EqualFold(pg.SpaceKey, v) }, err
	case "label =":
		v, err := p.value("str")
		return func(pg *fakePage) bool {
			for _, l := range pg.Labels {
				if strings.EqualFold(l, v) {
					return true
				}
			}
			return false
		}, err
	case "ancestor =":
		v, err := p.value("num")
		return func(pg *fakePage) bool {
			for _, a := range pg.Ancestors {
				if a == v {
					return true
				}
			}
			return false
		}, err
	case "id =":
		v, err := p.value("num")
		return func(pg *fakePage) bool { return pg.ID == v }, err
	case "type =":
		v, err := p.value("word")
		if err == nil && v != "page" {
			err = fmt.Errorf("só type = page, veio %q", v)
		}
		return func(*fakePage) bool { return true }, err
	case "lastmodified >=":
		v, err := p.value("str")
		if err != nil {
			return nil, err
		}
		at, err := time.Parse("2006-01-02 15:04", v)
		if err != nil {
			if at, err = time.Parse("2006-01-02", v); err != nil {
				return nil, fmt.Errorf("data %q fora do formato yyyy-MM-dd HH:mm", v)
			}
		}
		return func(pg *fakePage) bool { return !pg.Modified.Before(at) }, nil
	case "text ~":
		v, err := p.value("str")
		words := strings.Fields(strings.ToLower(v))
		if err == nil && len(words) == 0 {
			err = errors.New("text ~ sem palavras")
		}
		return func(pg *fakePage) bool {
			hay := strings.ToLower(pg.Title + " " + adfText(pg.ADF))
			for _, w := range words {
				if !strings.Contains(hay, w) {
					return false
				}
			}
			return true
		}, err
	case "title ~":
		v, err := p.value("str")
		v = strings.ToLower(v)
		return func(pg *fakePage) bool { return strings.Contains(strings.ToLower(pg.Title), v) }, err
	}
	return nil, fmt.Errorf("%s %s", name, op.val)
}

// adfText junta todos os "text" do ADF.
func adfText(adf []byte) string {
	var doc any
	if json.Unmarshal(adf, &doc) != nil {
		return ""
	}
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if s, ok := x["text"].(string); ok {
				b.WriteString(s)
				b.WriteByte(' ')
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	return b.String()
}
