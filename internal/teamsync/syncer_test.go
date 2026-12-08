package teamsync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	teamapi "github.com/nobretech/nobreai-cockpit/internal/team/api"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	teamstore "github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func TestMain(m *testing.M) {
	auth.SetCostForTest(bcrypt.MinCost)
	m.Run()
}

// teamEnv é um servidor do time real em httptest, com um membro e um projeto.
type teamEnv struct {
	t      *testing.T
	st     *teamstore.Store
	srv    *httptest.Server
	member teamstore.Member
	proj   teamstore.Project
	down   atomic.Bool // derruba a conexão (servidor fora do ar)
	mu     sync.Mutex
	hits   map[string]int
	forced map[string]int // rota → status forçado (servidor com defeito numa rota)
}

func newTeamEnv(t *testing.T) *teamEnv {
	t.Helper()
	st, err := teamstore.Open(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, err := auth.HashPassword("senha-segura-1")
	must(t, err)
	e := &teamEnv{t: t, st: st, hits: map[string]int{}, forced: map[string]int{}}
	if e.member, err = st.CreateMember("m@x.com", "Beto", "membro", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	if e.proj, err = st.CreateProject("Loja", "github.com/org/loja", time.Now()); err != nil {
		t.Fatal(err)
	}
	h := teamapi.New(st, auth.NewAuth(st, time.Now, false), teamapi.Deps{PublicURL: "http://t"})
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e.down.Load() {
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					c.Close()
					return
				}
			}
		}
		e.mu.Lock()
		e.hits[r.Method+" "+r.URL.Path]++
		code := e.forced[r.Method+" "+r.URL.Path]
		e.mu.Unlock()
		if code != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			w.Write([]byte(`{"error":"falha forçada"}`))
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

// force faz a rota responder com o status code (0 volta ao normal).
func (e *teamEnv) force(route string, code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if code == 0 {
		delete(e.forced, route)
		return
	}
	e.forced[route] = code
}

func (e *teamEnv) hit(k string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.hits[k]
}

// pareia faz o login do dispositivo direto no cliente e devolve a config.
func (e *teamEnv) pareia() Config {
	e.t.Helper()
	c := &Client{URL: e.srv.URL}
	ds, err := c.StartDevice(context.Background(), "teste")
	must(e.t, err)
	must(e.t, e.st.ApproveDeviceCode(ds.UserCode, e.member.ID, time.Now()))
	tok, pending, err := c.PollDevice(context.Background(), ds.DeviceCode)
	if err != nil || pending || tok == nil {
		e.t.Fatalf("poll: %v %v %v", tok, pending, err)
	}
	return Config{URL: e.srv.URL, Token: tok.Token, DeviceID: tok.DeviceID, Member: tok.Member}
}

type syncEnv struct {
	*teamEnv
	local   *store.Store
	sy      *Syncer
	cfgPath string
	clock   *fakeClock
	changes []string
	link    store.TeamLink
	proj    domain.Project
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newSyncEnv(t *testing.T) *syncEnv {
	t.Helper()
	te := newTeamEnv(t)
	local := openStore(t)
	p, err := local.CreateProject("loja", "/w/loja")
	must(t, err)
	e := &syncEnv{teamEnv: te, local: local, proj: p,
		cfgPath: filepath.Join(t.TempDir(), "team.json"),
		clock:   &fakeClock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}}
	e.link = store.TeamLink{ProjectID: p.ID, TeamProjectID: te.proj.ID, TeamProjectName: "Loja"}
	_, err = local.LinkTeamProject(e.link, false)
	must(t, err)
	e.sy = &Syncer{St: local, ConfigPath: e.cfgPath, Now: e.clock.Now, Logf: t.Logf, HC: te.srv.Client(),
		OnChange: func(k ...string) { e.changes = append(e.changes, k...) }}
	return e
}

func (e *syncEnv) login() {
	e.t.Helper()
	must(e.t, SaveConfig(e.cfgPath, e.pareia()))
}

func (e *syncEnv) card(title string) domain.Card {
	e.t.Helper()
	c, err := e.local.CreateCard(domain.Card{Title: title, ProjectID: e.proj.ID})
	must(e.t, err)
	return c
}

func (e *syncEnv) tick() { e.sy.tick(context.Background()) }

func (e *syncEnv) outbox(cardID int64) (attempts int, nextTry int64, lastErr string, ok bool) {
	err := e.local.DB.QueryRow(`SELECT attempts, next_try_ms, last_error FROM team_outbox WHERE card_id=?`, cardID).
		Scan(&attempts, &nextTry, &lastErr)
	return attempts, nextTry, lastErr, err == nil
}

func TestSyncer_SobeCardEGuardaChave(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	keys, err := e.local.TeamKeys()
	must(t, err)
	srvCards, err := e.st.ListCards(teamstore.CardFilter{})
	must(t, err)
	if len(srvCards) != 1 || srvCards[0].Title.Value != "Login" || keys[c.ID] != srvCards[0].Key || keys[c.ID] == "" {
		t.Fatalf("servidor=%+v chaves=%v", srvCards, keys)
	}
	if p, _, _ := e.local.OutboxStats(); p != 0 {
		t.Fatalf("fila = %d", p)
	}
	if len(e.changes) == 0 || e.changes[0] != "cards" {
		t.Fatalf("OnChange = %v", e.changes)
	}
	if !e.sy.Status().Connected || e.sy.Status().LastContact == nil {
		t.Fatalf("status = %+v", e.sy.Status())
	}
}

func TestSyncer_ServidorForaDoArGuardaFila(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.down.Store(true)
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}
	for i, w := range want {
		e.tick()
		att, next, msg, ok := e.outbox(c.ID)
		if !ok || att != i+1 || msg == "" {
			t.Fatalf("tentativa %d: att=%d ok=%v msg=%q", i+1, att, ok, msg)
		}
		if got := time.UnixMilli(next).Sub(e.clock.Now()); got != w {
			t.Fatalf("tentativa %d: espera %v, quer %v", i+1, got, w)
		}
		// antes do prazo não tenta de novo
		e.tick()
		if a2, _, _, _ := e.outbox(c.ID); a2 != att {
			t.Fatalf("tentou antes do prazo: %d", a2)
		}
		e.clock.Add(w)
	}
	// teto de 10 min
	must(t, e.local.MarkPushFailed(c.ID, 20, e.clock.Now().Add(-time.Second), "x"))
	e.tick()
	_, next, _, _ := e.outbox(c.ID)
	if got := time.UnixMilli(next).Sub(e.clock.Now()); got != 10*time.Minute {
		t.Fatalf("teto = %v", got)
	}
	if st := e.sy.Status(); st.Failing != 1 || st.Pending != 1 || st.LastError == "" || !st.Connected {
		t.Fatalf("status = %+v", st)
	}
	e.down.Store(false)
	e.clock.Add(11 * time.Minute)
	e.tick()
	if p, f, _ := e.local.OutboxStats(); p != 0 || f != 0 {
		t.Fatalf("fila depois da volta = %d/%d", p, f)
	}
	if e.sy.Status().LastError != "" {
		t.Fatalf("erro não limpou: %q", e.sy.Status().LastError)
	}
}

func TestSyncer_RecusaDefinitivaNaoTravaFila(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	ruim := e.card("Ruim")
	bom := e.card("Bom")
	// título em branco: o servidor recusa com 400
	_, err := e.local.DB.Exec(`UPDATE cards SET title='   ' WHERE id=?`, ruim.ID)
	must(t, err)
	e.tick()
	if _, _, _, ok := e.outbox(ruim.ID); ok {
		t.Fatal("card recusado continua na fila")
	}
	if _, _, _, ok := e.outbox(bom.ID); ok {
		t.Fatal("o próximo card não subiu")
	}
	st, err := e.local.TeamCard(ruim.ID)
	must(t, err)
	if st.Error == "" {
		t.Fatal("sem error no card recusado")
	}
	if keys, _ := e.local.TeamKeys(); keys[bom.ID] == "" || keys[ruim.ID] != "" {
		t.Fatalf("chaves = %v", keys)
	}
	// a recusa aparece no status, mesmo depois de um envio bom
	if s := e.sy.Status(); s.Rejected != 1 || s.RejectedReason == "" {
		t.Fatalf("status = %+v", s)
	}
}

func TestSyncer_Revogado(t *testing.T) {
	e := newSyncEnv(t)
	cfg := e.pareia()
	must(t, SaveConfig(e.cfgPath, cfg))
	must(t, e.st.RevokeDevice(cfg.DeviceID, time.Now()))
	c := e.card("Login")
	e.tick()
	if s := e.sy.Status(); !s.Revoked || s.Connected {
		t.Fatalf("status = %+v", s)
	}
	n := e.hit("PUT /api/sync/v1/cards/" + itoa(c.ID))
	// para de enviar, mesmo com o prazo vencido
	e.clock.Add(time.Hour)
	e.tick()
	e.tick()
	if got := e.hit("PUT /api/sync/v1/cards/" + itoa(c.ID)); got != n {
		t.Fatalf("enviou depois de revogado: %d -> %d", n, got)
	}
	// novo login volta a enviar
	e.login()
	e.tick()
	if s := e.sy.Status(); s.Revoked || !s.Connected {
		t.Fatalf("status depois do novo login = %+v", s)
	}
	if p, _, _ := e.local.OutboxStats(); p != 0 {
		t.Fatalf("fila = %d", p)
	}
}

func TestSyncer_Heartbeat(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	const hb = "POST /api/sync/v1/heartbeat"
	e.tick()
	if e.hit(hb) != 1 {
		t.Fatalf("primeiro sinal = %d", e.hit(hb))
	}
	e.clock.Add(time.Minute)
	e.tick()
	if e.hit(hb) != 1 {
		t.Fatalf("sinal antes da hora = %d", e.hit(hb))
	}
	e.clock.Add(time.Minute)
	e.tick()
	if e.hit(hb) != 2 {
		t.Fatalf("sinal aos 2 min = %d", e.hit(hb))
	}
}

func TestSyncer_SemConfigNaoFazNada(t *testing.T) {
	e := newSyncEnv(t)
	e.card("Login")
	e.tick()
	if hits := e.snapshotHits(); len(hits) != 0 || e.sy.Status().Connected {
		t.Fatalf("hits=%v status=%+v", hits, e.sy.Status())
	}
}

func TestSyncer_CardSemLinkSaiDaFila(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	must(t, e.local.UnlinkTeamProject(e.proj.ID))
	// força o card de volta na fila, como num resto de versão antiga
	_, err := e.local.DB.Exec(`INSERT OR IGNORE INTO team_outbox(card_id) VALUES (?)`, c.ID)
	must(t, err)
	e.tick()
	if _, _, _, ok := e.outbox(c.ID); ok {
		t.Fatal("card sem link continua na fila")
	}
	if n := e.hit("PUT /api/sync/v1/cards/" + itoa(c.ID)); n != 0 {
		t.Fatalf("enviou card sem link: %d", n)
	}
}

func TestSyncer_MinGapEntreEnviosDoCard(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	must(t, e.local.SetWhereStopped(c.ID, "aqui", e.clock.Now()))
	e.tick()
	if p, _, _ := e.local.OutboxStats(); p != 1 {
		t.Fatalf("subiu antes de 10 s: fila = %d", p)
	}
	e.clock.Add(10 * time.Second)
	e.tick()
	if p, _, _ := e.local.OutboxStats(); p != 0 {
		t.Fatalf("não subiu depois de 10 s: fila = %d", p)
	}
}

func TestSyncer_ProjectsEUnlink(t *testing.T) {
	e := newSyncEnv(t)
	if _, err := e.sy.Projects(context.Background()); err == nil {
		t.Fatal("sem login deveria falhar")
	}
	e.login()
	ps, err := e.sy.Projects(context.Background())
	if err != nil || len(ps) != 1 || ps[0].Name != "Loja" {
		t.Fatalf("projetos = %+v %v", ps, err)
	}
	must(t, e.sy.Unlink(context.Background(), e.teamEnv.proj.ID))
}

func TestLogin_Fluxo(t *testing.T) {
	e := newSyncEnv(t)
	ls, err := e.sy.StartLogin(context.Background(), e.srv.URL)
	must(t, err)
	if ls.State != "pendente" || len(ls.UserCode) != 9 || ls.VerifyURL == "" {
		t.Fatalf("login = %+v", ls)
	}
	e.tick() // ainda não aprovado
	if s := e.sy.Status(); s.Connected || s.Login == nil || s.Login.State != "pendente" {
		t.Fatalf("status pendente = %+v", s)
	}
	must(t, e.st.ApproveDeviceCode(ls.UserCode, e.member.ID, time.Now()))
	e.clock.Add(5 * time.Second)
	e.tick()
	s := e.sy.Status()
	if !s.Connected || s.Member == nil || s.Member.Name != "Beto" || s.Login == nil || s.Login.State != "ok" {
		t.Fatalf("status = %+v", s)
	}
	cfg, err := LoadConfig(e.cfgPath)
	if err != nil || cfg == nil || cfg.Token == "" || cfg.URL != e.srv.URL || cfg.Member.Email != "m@x.com" {
		t.Fatalf("config = %+v %v", cfg, err)
	}
}

func TestLogin_Vencido(t *testing.T) {
	e := newSyncEnv(t)
	_, err := e.sy.StartLogin(context.Background(), e.srv.URL)
	must(t, err)
	e.clock.Add(11 * time.Minute)
	e.tick()
	if s := e.sy.Status(); s.Login == nil || s.Login.State != "vencido" || s.Connected {
		t.Fatalf("status = %+v", s)
	}
}

func TestLogin_URLRecusada(t *testing.T) {
	e := newSyncEnv(t)
	_, err := e.sy.StartLogin(context.Background(), "http://time.x.com")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("erro = %v", err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestSyncer_RunSobeEParaComOContexto(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.sy.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if keys, _ := e.local.TeamKeys(); keys[c.ID] != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run não parou")
	}
	if keys, _ := e.local.TeamKeys(); keys[c.ID] == "" {
		t.Fatal("Run não subiu o card")
	}
}

func (e *teamEnv) snapshotHits() map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]int{}
	for k, v := range e.hits {
		out[k] = v
	}
	return out
}

func TestSyncer_CardComErroLocalNaoTravaFila(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	a := e.card("A")
	b := e.card("B")
	// dado ilegível: o retrato de A falha sempre
	_, err := e.local.DB.Exec(`UPDATE cards SET updated_at='lixo' WHERE id=?`, a.ID)
	must(t, err)
	e.tick()
	att, next, msg, ok := e.outbox(a.ID)
	if !ok || att != 1 || msg == "" || time.UnixMilli(next).Sub(e.clock.Now()) != 5*time.Second {
		t.Fatalf("A: att=%d next=%d msg=%q ok=%v", att, next, msg, ok)
	}
	if _, _, _, ok := e.outbox(b.ID); ok {
		t.Fatal("B não subiu")
	}
	// na volta seguinte A espera o prazo e B não é atrapalhado
	e.tick()
	if a2, _, _, _ := e.outbox(a.ID); a2 != 1 {
		t.Fatalf("A tentou antes do prazo: %d", a2)
	}
}

func TestSyncer_Push404EhDefinitivo(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	p2, err := e.local.CreateProject("outro", "/w/outro")
	must(t, err)
	_, err = e.local.LinkTeamProject(store.TeamLink{ProjectID: p2.ID, TeamProjectID: 9999, TeamProjectName: "Sumiu"}, false)
	must(t, err)
	c, err := e.local.CreateCard(domain.Card{Title: "X", ProjectID: p2.ID})
	must(t, err)
	e.tick()
	if _, _, _, ok := e.outbox(c.ID); ok {
		t.Fatal("card com 404 continua na fila")
	}
	st, err := e.local.TeamCard(c.ID)
	must(t, err)
	if st.Error == "" {
		t.Fatal("sem error gravado")
	}
}

// loginWeb faz o login como o usuário faz: StartLogin, aprovar no navegador e
// o worker buscar o token.
func (e *syncEnv) loginWeb() {
	e.t.Helper()
	ls, err := e.sy.StartLogin(context.Background(), e.srv.URL)
	must(e.t, err)
	must(e.t, e.st.ApproveDeviceCode(ls.UserCode, e.member.ID, time.Now()))
	e.clock.Add(5 * time.Second)
	e.tick()
	if s := e.sy.Status(); s.Login == nil || s.Login.State != "ok" || !s.Connected {
		e.t.Fatalf("login = %+v", s)
	}
}

func (e *syncEnv) serverCards() []teamstore.Card {
	e.t.Helper()
	cs, err := e.st.ListCards(teamstore.CardFilter{})
	must(e.t, err)
	return cs
}

// Sair e entrar de novo (dispositivo novo, o antigo revogado pelo logout): o
// mesmo PRD-1 continua sendo atualizado, sem PRD-2, e editar o título segue valendo.
func TestSyncer_LoginDeNovoMesmoServidorContinuaOCard(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	c := e.card("Login")
	quieto := e.card("Sem mudança")
	e.tick()
	k1, _ := e.local.TeamKeys()
	must(t, e.sy.Logout(context.Background()))
	if s, _ := e.st.Card(k1[quieto.ID]); s.Synced {
		t.Fatal("logout não parou a sincronização no servidor")
	}
	e.loginWeb()
	must(t, e.local.SetWhereStopped(c.ID, "parei aqui", time.Now()))
	e.clock.Add(time.Minute)
	e.tick()
	srv := e.serverCards()
	tc, _ := e.local.TeamCard(c.ID)
	if len(srv) != 2 || tc.Error != "" {
		t.Fatalf("servidor = %+v, erro local = %q", srv, tc.Error)
	}
	if s, _ := e.st.Card(k1[c.ID]); s.Dev.WhereStopped != "parei aqui" || !s.Synced {
		t.Fatalf("card editado = %+v", s)
	}
	// o card que não mudou também volta a sincronizar com o dispositivo novo
	if s, _ := e.st.Card(k1[quieto.ID]); !s.Synced {
		t.Fatal("card sem mudança ficou parado")
	}
	cur, _ := e.local.GetCardByID(c.ID)
	cur.Title = "Login 2"
	must(t, e.local.UpdateCard(cur))
	e.clock.Add(time.Minute)
	e.tick()
	k2, _ := e.local.TeamKeys()
	if s, _ := e.st.Card(k1[c.ID]); s.Title.Value != "Login 2" || k2[c.ID] != k1[c.ID] || len(e.serverCards()) != 2 {
		t.Fatalf("depois do título: %+v chave %s -> %s", s.Title, k1[c.ID], k2[c.ID])
	}
}

// Login com dispositivo novo enquanto o antigo segue ativo: o servidor recusa
// assumir o card (409), nada duplica e a chave local não muda.
func TestSyncer_DispositivoAntigoAtivoNaoDuplica(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	k1, _ := e.local.TeamKeys()
	e.login()
	cur, _ := e.local.GetCardByID(c.ID)
	cur.Title = "Login 2"
	must(t, e.local.UpdateCard(cur))
	e.clock.Add(time.Minute)
	e.tick()
	srv := e.serverCards()
	k2, _ := e.local.TeamKeys()
	tc, _ := e.local.TeamCard(c.ID)
	if len(srv) != 1 || k2[c.ID] != k1[c.ID] || !strings.Contains(tc.Error, "outro dispositivo") {
		t.Fatalf("servidor=%d chave %s -> %s erro=%q", len(srv), k1[c.ID], k2[c.ID], tc.Error)
	}
	if s := e.sy.Status(); s.Rejected != 1 || !strings.Contains(s.RejectedReason, "outro dispositivo") {
		t.Fatalf("status = %+v", s)
	}
}

// Login noutro servidor: as ligações e chaves eram do antigo e somem.
func TestSyncer_LoginEmOutroServidorLimpaLigacoes(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	outro := newTeamEnv(t)
	must(t, SaveConfig(e.cfgPath, outro.pareia()))
	e.tick()
	if l, _ := e.local.TeamLinkFor(e.proj.ID); l != nil {
		t.Fatalf("ligação ficou: %+v", l)
	}
	if keys, _ := e.local.TeamKeys(); keys[c.ID] != "" {
		t.Fatalf("chave do servidor antigo ficou: %v", keys)
	}
	if n := outro.hit("PUT /api/sync/v1/cards/" + itoa(c.ID)); n != 0 {
		t.Fatalf("enviou ao servidor novo: %d", n)
	}
}

// O dev muda o título offline ANTES do PM e depois escreve "onde parei": o
// título do PM, mais novo, continua valendo.
func TestSyncer_TituloAntigoDoDevNaoVenceOPM(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Original")
	e.tick()
	key, _ := e.local.TeamKeys()
	e.down.Store(true)
	cur, _ := e.local.GetCardByID(c.ID)
	cur.Title = "Dev (antigo)"
	must(t, e.local.UpdateCard(cur))
	time.Sleep(20 * time.Millisecond)
	pm := "PM (novo)"
	if _, _, err := e.st.PatchCard(key[c.ID], teamstore.CardPatch{Title: &pm}, e.member.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	must(t, e.local.SetWhereStopped(c.ID, "parei", time.Now()))
	e.down.Store(false)
	e.clock.Add(time.Hour)
	e.tick()
	srv, err := e.st.Card(key[c.ID])
	must(t, err)
	if srv.Title.Value != pm || srv.Dev.WhereStopped != "parei" {
		t.Fatalf("título = %q, onde parei = %q", srv.Title.Value, srv.Dev.WhereStopped)
	}
}

// Texto além do limite sobe cortado em vez de ser recusado para sempre.
func TestSyncer_TextoLongoSobeCortado(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	must(t, e.local.SetWhereStopped(c.ID, strings.Repeat("x", 4001), time.Now()))
	e.tick()
	tc, _ := e.local.TeamCard(c.ID)
	srv := e.serverCards()
	if len(srv) != 1 || tc.Error != "" || len([]rune(srv[0].Dev.WhereStopped)) != 4000 {
		t.Fatalf("servidor=%d erro=%q", len(srv), tc.Error)
	}
}

// Desligar sem rede: o aviso fica pendente e o worker reenvia até o servidor confirmar.
func TestSyncer_DesligarSemRedeReenviaOAviso(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	key, _ := e.local.TeamKeys()
	e.down.Store(true)
	if err := e.sy.Unlink(context.Background(), e.teamEnv.proj.ID); err == nil {
		t.Fatal("sem rede deveria falhar")
	}
	if ids, _ := e.local.PendingUnlinks(); len(ids) != 1 || ids[0].TeamProjectID != e.teamEnv.proj.ID {
		t.Fatalf("pendentes = %v", ids)
	}
	e.clock.Add(time.Minute)
	e.tick()
	if ids, _ := e.local.PendingUnlinks(); len(ids) != 1 {
		t.Fatalf("pendentes com o servidor fora = %v", ids)
	}
	e.down.Store(false)
	e.clock.Add(time.Minute)
	e.tick()
	if ids, _ := e.local.PendingUnlinks(); len(ids) != 0 {
		t.Fatalf("pendentes depois da volta = %v", ids)
	}
	srv, err := e.st.Card(key[c.ID])
	must(t, err)
	if srv.Synced {
		t.Fatal("o servidor não soube do desligamento")
	}
}

// Sem login não há a quem avisar: nada fica pendente.
func TestSyncer_DesligarSemLoginNaoGuardaAviso(t *testing.T) {
	e := newSyncEnv(t)
	if err := e.sy.Unlink(context.Background(), 5); err == nil {
		t.Fatal("sem login deveria falhar")
	}
	if ids, _ := e.local.PendingUnlinks(); len(ids) != 0 {
		t.Fatalf("pendentes = %v", ids)
	}
}

// Login de novo não apaga a data de cada campo: o título antigo do dev, que
// volta a subir inteiro, não passa por cima do título mais novo do PM só
// porque o card teve outra escrita ("onde parei") depois.
func TestSyncer_LoginDeNovoMantemADataDosCampos(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	c := e.card("Original")
	e.tick()
	key, _ := e.local.TeamKeys()
	time.Sleep(20 * time.Millisecond)
	pm := "PM (novo)"
	if _, _, err := e.st.PatchCard(key[c.ID], teamstore.CardPatch{Title: &pm}, e.member.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	must(t, e.local.SetWhereStopped(c.ID, "parei", time.Now()))
	must(t, e.sy.Logout(context.Background()))
	e.loginWeb()
	e.clock.Add(time.Minute)
	e.tick()
	srv, err := e.st.Card(key[c.ID])
	must(t, err)
	if srv.Title.Value != pm || srv.Dev.WhereStopped != "parei" || !srv.Synced {
		t.Fatalf("título = %q, onde parei = %q, synced = %v", srv.Title.Value, srv.Dev.WhereStopped, srv.Synced)
	}
}

func (e *syncEnv) serverCard(key string) teamstore.Card {
	e.t.Helper()
	c, err := e.st.Card(key)
	must(e.t, err)
	return c
}

func TestSyncer_FilhaAntesDoEpico(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	// A filha tem id menor: sobe primeiro, quando o épico ainda não tem chave.
	kid := e.card("Filha")
	epic, err := e.local.CreateCard(domain.Card{Title: "Épico", ProjectID: e.proj.ID, Type: domain.TypeEpico})
	must(t, err)
	kid.ParentID = &epic.ID
	must(t, e.local.UpdateCard(kid))
	e.tick()
	keys, err := e.local.TeamKeys()
	must(t, err)
	if keys[epic.ID] == "" || keys[kid.ID] == "" {
		t.Fatalf("chaves: %v", keys)
	}
	if got := e.serverCard(keys[kid.ID]).ParentKey; got != "" {
		t.Fatalf("filha subiu antes do épico e já tem pai: %q", got)
	}
	if e.outbox2(kid.ID) == 0 {
		t.Fatal("filha deveria voltar à fila quando o épico ganha chave")
	}
	e.clock.Add(time.Minute)
	e.tick()
	if got := e.serverCard(keys[kid.ID]).ParentKey; got != keys[epic.ID] {
		t.Fatalf("parent_key = %q, quer %q", got, keys[epic.ID])
	}
}

func (e *syncEnv) outbox2(cardID int64) int {
	var n int
	e.local.DB.QueryRow(`SELECT count(*) FROM team_outbox WHERE card_id=?`, cardID).Scan(&n)
	return n
}

func TestSyncer_CamposChegamAoServidor(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Login")
	e.tick()
	keys, err := e.local.TeamKeys()
	must(t, err)
	c, err = e.local.GetCardByID(c.ID)
	must(t, err)
	pts := 5.0
	c.Priority, c.Type, c.Points, c.Labels = domain.PrioMaisAlta, domain.TypeBug, &pts, []string{"b", "a"}
	must(t, e.local.UpdateCard(c))
	e.clock.Add(time.Minute)
	e.tick()
	got := e.serverCard(keys[c.ID])
	if got.Priority != "mais_alta" || got.Type != "bug" || got.Points == nil || *got.Points != 5 || len(got.Labels) != 2 {
		t.Fatalf("servidor: %+v", got)
	}
}

// Card em andamento sem sessão (manual) sobe como qualquer outro, sem "ao vivo".
func TestPushManualCard(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Manual")
	must(t, e.local.MoveCard(c.Key, domain.EmAndamento))
	e.tick()
	pending, failing, err := e.local.OutboxStats()
	must(t, err)
	if pending != 0 || failing != 0 {
		t.Fatalf("fila = %d pendentes, %d com falha", pending, failing)
	}
	keys, err := e.local.TeamKeys()
	must(t, err)
	got := e.serverCard(keys[c.ID])
	if got.Column != domain.EmAndamento || got.Live {
		t.Fatalf("servidor = coluna %q, live %v", got.Column, got.Live)
	}
}

func TestDeleteSyncedCardLeavesQueueClean(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Criado por engano")
	e.tick()
	_, err := e.local.AddTodo(domain.Todo{CardID: c.ID, Text: "p"})
	must(t, err)
	if p, _, err := e.local.OutboxStats(); err != nil || p != 1 {
		t.Fatalf("fila antes = %d, %v", p, err)
	}
	must(t, e.local.DeleteCard(c.Key))
	e.clock.Add(minGap + time.Second) // um item que sobrasse já estaria vencido
	e.tick()
	if p, f, err := e.local.OutboxStats(); err != nil || p != 0 || f != 0 {
		t.Fatalf("fila = %d, %d, %v", p, f, err)
	}
	if st := e.sy.Status(); st.LastError != "" || st.Rejected != 0 {
		t.Fatalf("status = %+v", st)
	}
	srvCards, err := e.st.ListCards(teamstore.CardFilter{})
	must(t, err)
	if len(srvCards) != 1 || srvCards[0].Title.Value != "Criado por engano" {
		t.Fatalf("servidor = %+v", srvCards)
	}
}
