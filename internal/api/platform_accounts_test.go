package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/secrets"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Tokens e chaves falsos: nenhum teste fala com o GitHub ou o Trello reais.
const (
	fakeGitHubToken  = "ghp_FAKE1234abcd"
	fakeGitHubToken2 = "ghp_FAKE5678wxyz"
	fakeGitHubBad    = "ghp_FAKErecusado9"
	fakeTrelloToken  = "trello-FAKE-token-0042"
	fakeTrelloKey    = "trello-FAKE-key-0099"
)

// countingSecrets embrulha o secrets.Store real e conta os Put por chave.
// afterPut e beforeGet simulam o que outra requisição faz no meio.
type countingSecrets struct {
	secrets.Store
	mu        sync.Mutex
	puts      map[string]int
	afterPut  func(key string)
	beforeGet func(key string)
}

func (c *countingSecrets) Put(key, value string) (secrets.Kind, error) {
	c.mu.Lock()
	c.puts[key]++
	c.mu.Unlock()
	kind, err := c.Store.Put(key, value)
	if c.afterPut != nil {
		c.afterPut(key)
	}
	return kind, err
}

func (c *countingSecrets) Get(key string, kind secrets.Kind) (string, error) {
	if c.beforeGet != nil {
		c.beforeGet(key)
	}
	return c.Store.Get(key, kind)
}

func (c *countingSecrets) entries() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.puts)
}

// fakePlatforms são o GitHub e o Trello falsos, contando as requisições.
type fakePlatforms struct {
	github, trello *httptest.Server
	githubHits     atomic.Int32
	trelloHits     atomic.Int32
}

func newFakePlatforms(t *testing.T) *fakePlatforms {
	t.Helper()
	f := &fakePlatforms{}
	f.github = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.githubHits.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer " + fakeGitHubToken:
			_, _ = w.Write([]byte(`{"login":"octo"}`))
		case "Bearer " + fakeGitHubToken2:
			_, _ = w.Write([]byte(`{"login":"octo2"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(f.github.Close)
	f.trello = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.trelloHits.Add(1)
		q := r.URL.Query()
		if q.Get("key") == fakeTrelloKey && q.Get("token") == fakeTrelloToken {
			_, _ = w.Write([]byte(`{"username":"nobre"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(f.trello.Close)
	return f
}

type platformAPI struct {
	*testAPI
	dbPath  string
	secrets *countingSecrets
	fake    *fakePlatforms
}

// newPlatformAPI monta a API com o chaveiro falso (MockInit, salvo se o teste
// já trocou o mock antes), a pasta de reserva num TempDir e as plataformas
// falsas. PlatformHTTP fica nil: vale o cliente padrão do servidor.
func newPlatformAPI(t *testing.T, mock bool) *platformAPI {
	t.Helper()
	if mock {
		keyring.MockInit()
	}
	t.Cleanup(keyring.MockInit)
	dbPath := filepath.Join(t.TempDir(), "cockpit.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	fake := newFakePlatforms(t)
	sec := &countingSecrets{Store: secrets.New(filepath.Join(t.TempDir(), "secrets")), puts: map[string]int{}}
	h := New(st, Deps{Now: func() time.Time { return testNow }, Hub: hub, Secrets: sec,
		PlatformBases: platform.Bases{GitHub: fake.github.URL, Trello: fake.trello.URL}})
	return &platformAPI{testAPI: &testAPI{st: st, h: h, hub: hub}, dbPath: dbPath, secrets: sec, fake: fake}
}

func (a *platformAPI) createGitHub(t *testing.T, name, token string) domain.PlatformAccount {
	t.Helper()
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": name, "token": token}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST github = %d %s", rec.Code, rec.Body)
	}
	return decode[domain.PlatformAccount](t, rec)
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return decode[map[string]string](t, rec)["error"]
}

func TestPlatformCriaEListaSemSegredo(t *testing.T) {
	a := newPlatformAPI(t, true)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": "pessoal", "token": fakeGitHubToken}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), fakeGitHubToken) {
		t.Fatalf("a resposta do POST traz o token: %s", rec.Body)
	}
	acc := decode[domain.PlatformAccount](t, rec)
	if acc.Hint != "abcd" || acc.Login != "octo" || acc.Storage != "keychain" || acc.Provider != "github" || acc.Name != "pessoal" {
		t.Fatalf("conta = %+v", acc)
	}
	if acc.CheckedAt == nil || acc.CheckError != "" {
		t.Fatalf("conferência = %v %q", acc.CheckedAt, acc.CheckError)
	}
	if acc.Companies == nil || acc.Projects == nil {
		t.Fatalf("atribuições nil: %+v", acc)
	}

	rec = a.do(t, "GET", "/api/platform-accounts", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), fakeGitHubToken) {
		t.Fatalf("o GET traz o token: %s", rec.Body)
	}
	list := decode[[]domain.PlatformAccount](t, rec)
	if len(list) != 1 || list[0].ID != acc.ID || list[0].Hint != "abcd" {
		t.Fatalf("lista = %+v", list)
	}

	// O segredo foi para o chaveiro falso, na chave platform:<id>.
	raw, err := a.secrets.Get(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain)
	if err != nil {
		t.Fatal(err)
	}
	var cred platform.Cred
	if err := json.Unmarshal([]byte(raw), &cred); err != nil || cred.Token != fakeGitHubToken {
		t.Fatalf("segredo guardado = %v (%v)", cred.Token == fakeGitHubToken, err)
	}
}

// Token colado com quebra de linha: vai limpo ao GitHub e ao chaveiro.
func TestPlatformTokenComEspacos(t *testing.T) {
	a := newPlatformAPI(t, true)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": " github ", "name": "  pessoal \n", "token": fakeGitHubToken + "\n"}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	acc := decode[domain.PlatformAccount](t, rec)
	if acc.Name != "pessoal" || acc.Login != "octo" || acc.Hint != "abcd" {
		t.Fatalf("conta = %+v", acc)
	}
	raw, err := a.secrets.Get(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain)
	if err != nil || !strings.Contains(raw, `"`+fakeGitHubToken+`"`) {
		t.Fatalf("segredo sem o token limpo (%v)", err)
	}
}

func TestPlatformTokenNaoVaza(t *testing.T) {
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	prev := log.Writer()
	log.SetOutput(lockedWriter{&logMu, &logBuf})
	t.Cleanup(func() { log.SetOutput(prev) })

	a := newPlatformAPI(t, true)

	// Assina o Hub antes da primeira requisição e esvazia o canal sempre.
	ch, cancel := a.hub.Subscribe()
	var events []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for k := range ch {
			events = append(events, k)
		}
	}()

	var bodies []string
	keep := func(rec *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		bodies = append(bodies, rec.Body.String())
		return rec
	}

	created := keep(a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": "conta-secreta", "token": fakeGitHubToken}, 0))
	if created.Code != http.StatusCreated {
		t.Fatalf("POST github = %d %s", created.Code, created.Body)
	}
	acc := decode[domain.PlatformAccount](t, created)
	keep(a.do(t, "GET", "/api/platform-accounts", nil, 0))
	path := fmt.Sprintf("/api/platform-accounts/%d", acc.ID)
	// Troca recusada: caminho de erro.
	if rec := keep(a.do(t, "PUT", path+"/secret", map[string]any{"token": fakeGitHubBad}, 0)); rec.Code != http.StatusBadRequest {
		t.Fatalf("troca recusada = %d %s", rec.Code, rec.Body)
	}
	if rec := keep(a.do(t, "PUT", path+"/secret", map[string]any{"token": fakeGitHubToken2}, 0)); rec.Code != http.StatusOK {
		t.Fatalf("troca = %d %s", rec.Code, rec.Body)
	}
	if rec := keep(a.do(t, "POST", path+"/check", nil, 0)); rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	tr := keep(a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "trello", "name": "quadro-secreto", "token": fakeTrelloToken, "key": fakeTrelloKey}, 0))
	if tr.Code != http.StatusCreated {
		t.Fatalf("POST trello = %d %s", tr.Code, tr.Body)
	}
	trAcc := decode[domain.PlatformAccount](t, tr)
	if rec := keep(a.do(t, "POST", fmt.Sprintf("/api/platform-accounts/%d/check", trAcc.ID), nil, 0)); rec.Code != http.StatusOK {
		t.Fatalf("check trello = %d %s", rec.Code, rec.Body)
	}
	// Conferência que falha: o segredo some do chaveiro.
	if err := a.secrets.Delete(fmt.Sprintf("platform:%d", trAcc.ID), secrets.KindKeychain); err != nil {
		t.Fatal(err)
	}
	if rec := keep(a.do(t, "POST", fmt.Sprintf("/api/platform-accounts/%d/check", trAcc.ID), nil, 0)); rec.Code != http.StatusOK {
		t.Fatalf("check sem segredo = %d %s", rec.Code, rec.Body)
	}
	keep(a.do(t, "GET", "/api/platform-accounts", nil, 0))

	cancel()
	<-done

	secretsAll := []string{fakeGitHubToken, fakeGitHubToken2, fakeGitHubBad, fakeTrelloToken, fakeTrelloKey}
	check := func(where, text string) {
		t.Helper()
		for _, s := range secretsAll {
			if strings.Contains(text, s) {
				t.Errorf("%s contém um segredo (%s…)", where, s[:6])
			}
		}
	}
	for i, b := range bodies {
		check(fmt.Sprintf("resposta %d", i), b)
	}

	// (a) config_log.
	es, err := a.st.RecentConfigLog(500)
	if err != nil {
		t.Fatal(err)
	}
	logJSON, _ := json.Marshal(es)
	check("config_log", string(logJSON))
	if !strings.Contains(string(logJSON), "conta-secreta") || !strings.Contains(string(logJSON), domain.LogPlatformSecret) {
		t.Fatalf("config_log sem as mudanças esperadas: %s", logJSON)
	}

	// (b) os bytes do SQLite e do -wal (e do -shm, se existir).
	matches, err := filepath.Glob(a.dbPath + "*")
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	sawWAL := false
	for _, m := range matches {
		b, err := os.ReadFile(m)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(m, "-wal") {
			sawWAL = true
		}
		check(filepath.Base(m), string(b))
		all = append(all, b...)
	}
	if !sawWAL {
		t.Fatalf("esperava um -wal entre %v", matches)
	}
	if !bytes.Contains(all, []byte("conta-secreta")) {
		t.Fatal("controle: o nome da conta deveria estar nos arquivos do banco")
	}

	// (c) a saída do log.
	logMu.Lock()
	check("log", logBuf.String())
	logMu.Unlock()

	// (d) as mensagens do Hub.
	check("hub", strings.Join(events, "\n"))
	if !slices.Contains(events, "accounts") {
		t.Fatalf("o Hub deveria ter recebido accounts: %v", events)
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func TestPlatformTrelloSemChave(t *testing.T) {
	a := newPlatformAPI(t, true)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "trello", "name": "quadro", "token": fakeTrelloToken}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != "informe a chave da API do Trello" {
		t.Fatalf("sem chave = %d %s", rec.Code, rec.Body)
	}
	if n := a.fake.trelloHits.Load(); n != 0 {
		t.Fatalf("o Trello falso recebeu %d requisições", n)
	}
	if a.secrets.entries() != 0 {
		t.Fatal("nenhum segredo deveria ser gravado")
	}
}

func TestPlatformTokenRecusado(t *testing.T) {
	a := newPlatformAPI(t, true)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": "pessoal", "token": fakeGitHubBad}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != "token recusado pelo GitHub" {
		t.Fatalf("recusado = %d %s", rec.Code, rec.Body)
	}
	list, err := a.st.ListPlatformAccounts()
	if err != nil || len(list) != 0 {
		t.Fatalf("nenhuma linha deveria existir: %+v %v", list, err)
	}
	if a.secrets.entries() != 0 {
		t.Fatal("nenhum segredo deveria ser gravado")
	}
	if _, err := a.secrets.Get("platform:1", secrets.KindKeychain); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("Get = %v; quero ErrNotFound", err)
	}
}

func TestPlatformNomeRepetido(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": " pessoal ", "token": fakeGitHubToken2}, 0)
	if rec.Code != http.StatusConflict {
		t.Fatalf("repetido = %d %s", rec.Code, rec.Body)
	}
	if a.secrets.entries() != 1 {
		t.Fatalf("o chaveiro falso deveria ter uma entrada só, tem %d", a.secrets.entries())
	}
	if n := a.fake.githubHits.Load(); n != 1 {
		t.Fatalf("o nome repetido não deveria ir ao GitHub (%d requisições)", n)
	}
	raw, err := a.secrets.Get(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain)
	if err != nil || !strings.Contains(raw, fakeGitHubToken) {
		t.Fatalf("o segredo da primeira conta mudou (%v)", err)
	}
	// O mesmo nome em outro provider pode.
	rec = a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "trello", "name": "pessoal", "token": fakeTrelloToken, "key": fakeTrelloKey}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mesmo nome no Trello = %d %s", rec.Code, rec.Body)
	}
}

func TestPlatformSemChaveiroUsaArquivo(t *testing.T) {
	keyring.MockInitWithError(dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"})
	a := newPlatformAPI(t, false)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	if acc.Storage != "file" {
		t.Fatalf("storage = %q; quero file", acc.Storage)
	}
	// A conferência lê do arquivo.
	rec := a.do(t, "POST", fmt.Sprintf("/api/platform-accounts/%d/check", acc.ID), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	if got := decode[domain.PlatformAccount](t, rec); got.CheckError != "" || got.Storage != "file" {
		t.Fatalf("check = %+v", got)
	}
}

func TestPlatformRemoveSemSegredo(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	if err := a.secrets.Delete(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", acc.ID), nil, 0)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE sem segredo = %d %s", rec.Code, rec.Body)
	}
	if list, _ := a.st.ListPlatformAccounts(); len(list) != 0 {
		t.Fatalf("a conta deveria ter saído: %+v", list)
	}
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", acc.ID), nil, 0); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE de novo = %d %s", rec.Code, rec.Body)
	}

	// Chaveiro bloqueado: 500 e a conta fica.
	acc = a.createGitHub(t, "trabalho", fakeGitHubToken)
	keyring.MockInitWithError(errors.New("locked"))
	rec = a.do(t, "POST", fmt.Sprintf("/api/platform-accounts/%d/check", acc.ID), nil, 0)
	if got := decode[domain.PlatformAccount](t, rec); got.CheckError != "não consegui ler o token: desbloqueie o chaveiro do sistema e tente de novo" {
		t.Fatalf("check com chaveiro bloqueado = %d %+v", rec.Code, got)
	}
	rec = a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", acc.ID), nil, 0)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("DELETE com chaveiro bloqueado = %d %s", rec.Code, rec.Body)
	}
	if msg := errorOf(t, rec); msg != "não consegui apagar o token: desbloqueie o chaveiro do sistema e tente de novo" {
		t.Fatalf("mensagem do DELETE = %q", msg)
	}
	list := decode[[]domain.PlatformAccount](t, a.do(t, "GET", "/api/platform-accounts", nil, 0))
	if len(list) != 1 || list[0].ID != acc.ID {
		t.Fatalf("a conta deveria continuar na lista: %+v", list)
	}
}

// Chaveiro bloqueado no POST: 500 sem o token, e a linha provisória sai.
func TestPlatformChaveiroBloqueadoNaoCria(t *testing.T) {
	keyring.MockInitWithError(errors.New("locked"))
	a := newPlatformAPI(t, false)
	rec := a.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": "pessoal", "token": fakeGitHubToken}, 0)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if msg := errorOf(t, rec); msg != "não consegui guardar o token: desbloqueie o chaveiro do sistema e tente de novo" {
		t.Fatalf("mensagem = %q", msg)
	}
	if list, _ := a.st.ListPlatformAccounts(); len(list) != 0 {
		t.Fatalf("a linha provisória deveria ter saído: %+v", list)
	}
}

func TestPlatformTrocaEConfere(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	path := fmt.Sprintf("/api/platform-accounts/%d", acc.ID)

	rec := a.do(t, "PUT", path+"/secret", map[string]any{"token": fakeGitHubToken2}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("troca = %d %s", rec.Code, rec.Body)
	}
	got := decode[domain.PlatformAccount](t, rec)
	if got.Login != "octo2" || got.Hint != "wxyz" || got.Storage != "keychain" || got.Name != "pessoal" {
		t.Fatalf("depois da troca = %+v", got)
	}

	// Troca recusada não mexe na conta nem no segredo.
	rec = a.do(t, "PUT", path+"/secret", map[string]any{"token": fakeGitHubBad}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != "token recusado pelo GitHub" {
		t.Fatalf("troca recusada = %d %s", rec.Code, rec.Body)
	}
	raw, _ := a.secrets.Get(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain)
	if !strings.Contains(raw, fakeGitHubToken2) {
		t.Fatal("o segredo deveria continuar o da troca boa")
	}

	rec = a.do(t, "POST", path+"/check", nil, 0)
	if got := decode[domain.PlatformAccount](t, rec); rec.Code != http.StatusOK || got.CheckError != "" || got.CheckedAt == nil || got.Login != "octo2" {
		t.Fatalf("check = %d %+v", rec.Code, got)
	}

	// Sem o segredo, a conferência grava o erro e devolve 200.
	if err := a.secrets.Delete(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain); err != nil {
		t.Fatal(err)
	}
	rec = a.do(t, "POST", path+"/check", nil, 0)
	got = decode[domain.PlatformAccount](t, rec)
	if rec.Code != http.StatusOK || got.CheckError == "" || got.Hint != "wxyz" || got.Storage != "keychain" {
		t.Fatalf("check sem segredo = %d %+v", rec.Code, got)
	}

	if rec := a.do(t, "POST", "/api/platform-accounts/999/check", nil, 0); rec.Code != http.StatusNotFound {
		t.Fatalf("check inexistente = %d", rec.Code)
	}
	if rec := a.do(t, "PUT", "/api/platform-accounts/999/secret", map[string]any{"token": fakeGitHubToken}, 0); rec.Code != http.StatusNotFound {
		t.Fatalf("troca inexistente = %d", rec.Code)
	}
}

// Trocar o token quando o arquivo de reserva deu lugar ao chaveiro apaga a
// cópia antiga do arquivo.
func TestPlatformTrocaApagaCopiaAntiga(t *testing.T) {
	keyring.MockInitWithError(dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"})
	a := newPlatformAPI(t, false)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	if acc.Storage != "file" {
		t.Fatalf("storage = %q", acc.Storage)
	}
	key := fmt.Sprintf("platform:%d", acc.ID)
	keyring.MockInit()
	rec := a.do(t, "PUT", fmt.Sprintf("/api/platform-accounts/%d/secret", acc.ID), map[string]any{"token": fakeGitHubToken2}, 0)
	if rec.Code != http.StatusOK || decode[domain.PlatformAccount](t, rec).Storage != "keychain" {
		t.Fatalf("troca = %d %s", rec.Code, rec.Body)
	}
	if _, err := a.secrets.Get(key, secrets.KindFile); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("a cópia em arquivo deveria ter saído: %v", err)
	}
}

func TestPlatformLinks(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	co, err := a.st.CreateCompany(domain.Company{Name: "Bravonix"})
	if err != nil {
		t.Fatal(err)
	}
	p := a.project(t)
	path := fmt.Sprintf("/api/platform-accounts/%d/links", acc.ID)

	rec := a.do(t, "PUT", path, map[string]any{"companies": []int64{co.ID}, "projects": []int64{p.ID}}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("links = %d %s", rec.Code, rec.Body)
	}
	got := decode[domain.PlatformAccount](t, rec)
	if !slices.Equal(got.Companies, []int64{co.ID}) || !slices.Equal(got.Projects, []int64{p.ID}) {
		t.Fatalf("atribuições = %+v", got)
	}
	es, _ := a.st.RecentConfigLog(10)
	if len(es) == 0 || es[0].Kind != domain.LogPlatformLinks {
		t.Fatalf("config_log = %+v", es)
	}

	if rec := a.do(t, "PUT", path, map[string]any{"companies": []int64{co.ID, 9999}}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("empresa inexistente = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "PUT", path, map[string]any{"projects": []int64{9999}}, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("projeto inexistente = %d %s", rec.Code, rec.Body)
	}
	// O pedido recusado não mexeu nas atribuições.
	cur, _ := a.st.GetPlatformAccount(acc.ID)
	if !slices.Equal(cur.Companies, []int64{co.ID}) || !slices.Equal(cur.Projects, []int64{p.ID}) {
		t.Fatalf("atribuições mudaram: %+v", cur)
	}

	// Lista vazia limpa.
	rec = a.do(t, "PUT", path, map[string]any{"companies": []int64{}, "projects": []int64{}}, 0)
	if got := decode[domain.PlatformAccount](t, rec); rec.Code != http.StatusOK || len(got.Companies) != 0 || len(got.Projects) != 0 {
		t.Fatalf("limpar = %d %+v", rec.Code, got)
	}
	if rec := a.do(t, "PUT", "/api/platform-accounts/999/links", map[string]any{}, 0); rec.Code != http.StatusNotFound {
		t.Fatalf("links inexistente = %d", rec.Code)
	}
}

func TestPlatformValidaEntrada(t *testing.T) {
	a := newPlatformAPI(t, true)
	cases := []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"provider": "gitlab", "name": "x", "token": fakeGitHubToken}, "plataforma desconhecida"},
		{map[string]any{"provider": "github", "name": "  ", "token": fakeGitHubToken}, "informe o nome da conta"},
		{map[string]any{"provider": "github", "name": "x", "token": " \n"}, "informe o token"},
	}
	for _, c := range cases {
		rec := a.do(t, "POST", "/api/platform-accounts", c.body, 0)
		if rec.Code != http.StatusBadRequest || errorOf(t, rec) != c.want {
			t.Errorf("%v = %d %s", c.body, rec.Code, rec.Body)
		}
	}
	if n := a.fake.githubHits.Load(); n != 0 {
		t.Fatalf("entrada inválida não deveria ir ao GitHub (%d)", n)
	}
}

// O cliente padrão não segue redirecionamento: a chave e o token do Trello
// na query não podem ir para outro endereço.
func TestPlatformNaoSegueRedirecionamento(t *testing.T) {
	a := newPlatformAPI(t, true)
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write([]byte(`{"username":"nobre"}`))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.RequestURI(), http.StatusFound)
	}))
	defer redir.Close()
	h := New(a.st, Deps{Now: func() time.Time { return testNow }, Hub: a.hub, Secrets: a.secrets,
		PlatformBases: platform.Bases{GitHub: redir.URL, Trello: redir.URL}})
	b := &testAPI{st: a.st, h: h, hub: a.hub}
	rec := b.do(t, "POST", "/api/platform-accounts", map[string]any{"provider": "trello", "name": "q", "token": fakeTrelloToken, "key": fakeTrelloKey}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != "o Trello respondeu 302" {
		t.Fatalf("redirecionamento = %d %s", rec.Code, rec.Body)
	}
	if n := targetHits.Load(); n != 0 {
		t.Fatalf("o destino do redirecionamento recebeu %d requisições", n)
	}
}

func TestPlatformSemAreaSegura(t *testing.T) {
	a := newTestAPI(t) // sem Secrets
	reqs := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/platform-accounts", nil},
		{"POST", "/api/platform-accounts", map[string]any{"provider": "github", "name": "x", "token": fakeGitHubToken}},
		{"PUT", "/api/platform-accounts/1/secret", map[string]any{"token": fakeGitHubToken}},
		{"POST", "/api/platform-accounts/1/check", nil},
		{"PUT", "/api/platform-accounts/1/links", map[string]any{}},
		{"DELETE", "/api/platform-accounts/1", nil},
	}
	for _, r := range reqs {
		rec := a.do(t, r.method, r.path, r.body, 0)
		if rec.Code != http.StatusServiceUnavailable || errorOf(t, rec) != "área segura indisponível" {
			t.Errorf("%s %s = %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
}

func TestPlatformPublicaEMudancas(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", acc.ID), nil, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}
	es, _ := a.st.RecentConfigLog(10)
	var kinds []string
	for _, e := range es {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Contains(kinds, domain.LogPlatformCreated) || !slices.Contains(kinds, domain.LogPlatformDeleted) {
		t.Fatalf("config_log = %v", kinds)
	}
	var data map[string]any
	for _, e := range es {
		if e.Kind == domain.LogPlatformDeleted {
			_ = json.Unmarshal(e.Data, &data)
		}
	}
	if data["provider"] != "github" || data["name"] != "pessoal" {
		t.Fatalf("dados do registro = %v", data)
	}
	if _, err := a.secrets.Get(fmt.Sprintf("platform:%d", acc.ID), secrets.KindKeychain); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("o segredo deveria ter saído: %v", err)
	}
}

// Conferir não devolve a dica e o lugar do segredo lidos antes da conferência:
// uma troca de token no meio (aqui simulada no Get) prevalece.
func TestPlatformConferirNaoDesfazTrocaConcorrente(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	a.secrets.beforeGet = func(string) {
		a.secrets.beforeGet = nil
		now := testNow
		if err := a.st.UpdatePlatformCheck(acc.ID, "octo2", "wxyz", "file", &now, ""); err != nil {
			t.Error(err)
		}
	}
	rec := a.do(t, "POST", fmt.Sprintf("/api/platform-accounts/%d/check", acc.ID), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	got, err := a.st.GetPlatformAccount(acc.ID)
	if err != nil || got.Hint != "wxyz" || got.Storage != "file" {
		t.Fatalf("a troca concorrente foi desfeita: %+v %v", got, err)
	}
}

// Conta apagada durante a troca de token: a cópia recém-gravada sai do
// chaveiro e a resposta é 404.
func TestPlatformTrocaEmContaApagadaNaoDeixaSegredo(t *testing.T) {
	a := newPlatformAPI(t, true)
	acc := a.createGitHub(t, "pessoal", fakeGitHubToken)
	key := fmt.Sprintf("platform:%d", acc.ID)
	a.secrets.afterPut = func(string) {
		a.secrets.afterPut = nil
		if err := a.st.DeletePlatformAccount(acc.ID); err != nil {
			t.Error(err)
		}
	}
	rec := a.do(t, "PUT", fmt.Sprintf("/api/platform-accounts/%d/secret", acc.ID), map[string]any{"token": fakeGitHubToken2}, 0)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("troca = %d %s", rec.Code, rec.Body)
	}
	if _, err := a.secrets.Get(key, secrets.KindKeychain); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("o segredo da conta apagada ficou no chaveiro: %v", err)
	}
}
