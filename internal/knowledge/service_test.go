package knowledge_test

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const newToken = "tok-NOVO-TAMBEM-NAO-8c1d"

// service monta o Service sobre o mesmo SharedSource do Sweeper do ambiente.
func (e *sweepEnv) service(withSweeper bool) *knowledge.Service {
	svc := &knowledge.Service{St: e.st, Shared: e.shared, AllowLoopbackHTTP: true, Now: e.clk.Now, Logf: e.logf}
	if withSweeper {
		svc.Sweeper = e.sw
	}
	return svc
}

func TestServiceLoginValidatesThenSaves(t *testing.T) {
	e := newSweepEnv(t)
	if err := knowledge.DeleteCreds(e.credsPath); err != nil {
		t.Fatal(err)
	}
	svc := e.service(false)

	if _, err := svc.Login(context.Background(), e.f.URL(), sEmail, "errado"); !errors.Is(err, knowledge.ErrLoginRejected) {
		t.Fatalf("token errado: err = %v", err)
	}
	if _, err := os.Stat(e.credsPath); !os.IsNotExist(err) {
		t.Fatalf("o login recusado não pode gravar o arquivo: %v", err)
	}
	if _, err := svc.Login(context.Background(), "ftp://exemplo", sEmail, sToken); !errors.Is(err, knowledge.ErrInput) {
		t.Fatalf("site inválido: err = %v", err)
	}
	// http só com a exceção do loopback.
	strict := *svc
	strict.AllowLoopbackHTTP = false
	if _, err := strict.Login(context.Background(), e.f.URL(), sEmail, sToken); !errors.Is(err, knowledge.ErrInput) {
		t.Fatalf("http sem a exceção: err = %v", err)
	}

	// O token recusado antes só sai com um login novo.
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: e.f.URL(), State: "token_recusado"}); err != nil {
		t.Fatal(err)
	}
	c, err := svc.Login(context.Background(), " "+e.f.URL()+"/ ", sEmail, sToken)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != "ok" || c.Site != e.f.URL() || c.Account == "" || c.Since == nil {
		t.Fatalf("conexão = %+v", c)
	}
	if got := e.conn(); got.State != "ok" || got.Account != c.Account {
		t.Fatalf("conexão gravada = %+v", got)
	}
	info, err := os.Stat(e.credsPath)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("arquivo: %v %v", info, err)
	}
	cr, err := knowledge.LoadCreds(e.credsPath)
	if err != nil || cr.Token != sToken || cr.AccountName != c.Account || cr.Site != e.f.URL() {
		t.Fatalf("credencial = %+v, %v", cr, err)
	}
	// A fonte do site existe: o item novo já tem onde cair.
	if _, err := e.st.EnsureKnowledgeSource(e.f.URL(), t0); err != nil {
		t.Fatal(err)
	}

	if err := svc.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.credsPath); !os.IsNotExist(err) {
		t.Fatalf("logout deixou o arquivo: %v", err)
	}
	if got := e.conn(); got.State != "sem_credencial" || got.Site != e.f.URL() {
		t.Fatalf("depois do logout: %+v", got)
	}
}

// Uma varredura que começou com o token velho termina recusada depois de um
// login novo: o estado ok do login fica, e a conferência com o login novo
// vem na hora (o pedido do login foi dado como coberto pela que rodava).
func TestSweepWithOldTokenKeepsNewLogin(t *testing.T) {
	e := newSweepEnv(t)
	e.space("ENG")
	e.page("1", "Um", "ENG", time.Hour)
	e.page("2", "Dois", "ENG", 2*time.Hour)
	svc := e.service(true)
	var once sync.Once
	var loginErr error
	e.onPage = func(string) {
		once.Do(func() {
			e.f.Auth(sEmail, newToken) // o token velho passa a dar 401
			_, loginErr = svc.Login(context.Background(), e.f.URL(), sEmail, newToken)
		})
	}
	e.runUntil(func() bool { return e.finished() >= 2 })
	if loginErr != nil {
		t.Fatal(loginErr)
	}
	l := e.sweeps()
	if len(l) != 2 {
		t.Fatalf("varreduras = %+v", l)
	}
	first, second := l[1], l[0]
	if first.Status != "erro" || !strings.Contains(first.Error, "recusou") {
		t.Fatalf("a do token velho = %+v", first)
	}
	if second.Status != "ok" || second.Added != 2 || !second.StartedAt.Equal(*first.FinishedAt) {
		t.Fatalf("a do login novo = %+v, quer ok, 2 novas e na hora (%v)", second, *first.FinishedAt)
	}
	if c := e.conn(); c.State != "ok" {
		t.Fatalf("a varredura velha sobrescreveu o login novo: %+v", c)
	}
}

// hookStore chama before antes da limpeza dos 30 dias, que o fim da
// varredura roda antes de gravar a conexão.
type hookStore struct {
	*store.Store
	before func()
}

func (h hookStore) PurgeKnowledge(now time.Time) (int, error) {
	if h.before != nil {
		h.before()
	}
	return h.Store.PurgeKnowledge(now)
}

// Uma varredura que começou sem login não grava sem_credencial por cima do
// login feito enquanto ela terminava.
func TestSweepWithoutCredsKeepsNewLogin(t *testing.T) {
	e := newSweepEnv(t)
	if err := knowledge.DeleteCreds(e.credsPath); err != nil {
		t.Fatal(err)
	}
	svc := e.service(false)
	var loginErr error
	e.sw.St = hookStore{Store: e.st, before: func() {
		_, loginErr = svc.Login(context.Background(), e.f.URL(), sEmail, sToken)
	}}
	sw := e.sweepOnce("")
	if loginErr != nil {
		t.Fatal(loginErr)
	}
	if sw.Status != "sem_credencial" {
		t.Fatalf("varredura = %+v", sw)
	}
	if c := e.conn(); c.State != "ok" || c.Site != e.f.URL() {
		t.Fatalf("a varredura sem login sobrescreveu o login novo: %+v", c)
	}
	// Sem login nenhum, a varredura grava sem_credencial normalmente.
	if err := svc.Logout(); err != nil {
		t.Fatal(err)
	}
	e.sw.St = e.st
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{State: "ok"}); err != nil {
		t.Fatal(err)
	}
	e.sweepOnce("")
	if c := e.conn(); c.State != "sem_credencial" {
		t.Fatalf("sem login: %+v", c)
	}
}

func TestSharedSourceIfCurrent(t *testing.T) {
	e := newSweepEnv(t)
	cur, err := knowledge.LoadCreds(e.credsPath)
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	write := func() { ran++ }
	if !e.shared.IfCurrent(cur, write) || ran != 1 {
		t.Fatal("a credencial do arquivo tem de valer")
	}
	other := cur
	other.Token = newToken
	if e.shared.IfCurrent(other, write) || e.shared.IfCurrent(knowledge.Creds{}, write) || ran != 1 {
		t.Fatal("outra credencial não pode gravar")
	}
	// O nome da conta não conta: é o mesmo login.
	renamed := cur
	renamed.AccountName = "Outro nome"
	if !e.shared.IfCurrent(renamed, write) || ran != 2 {
		t.Fatal("o mesmo login com outro nome tem de valer")
	}
	if err := knowledge.DeleteCreds(e.credsPath); err != nil {
		t.Fatal(err)
	}
	if e.shared.IfCurrent(cur, write) || !e.shared.IfCurrent(knowledge.Creds{}, write) || ran != 3 {
		t.Fatal("sem arquivo, só a varredura sem login grava")
	}
}

func TestServiceFindPagesByTitle(t *testing.T) {
	e := newSweepEnv(t)
	for i := range 12 {
		e.f.AddPage(confluencetest.FakePage{ID: strconv.Itoa(100 + i), Title: "Arquitetura parte " + strconv.Itoa(i), SpaceKey: "ENG"})
	}
	e.page("200", "Outra coisa", "OPS", time.Hour)
	svc := e.service(false)
	got, err := svc.FindPages(context.Background(), "arquitetura")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("achou %d, quer 10", len(got))
	}
	for _, p := range got {
		if !strings.HasPrefix(p.Title, "Arquitetura") || p.SpaceKey != "ENG" || p.ID == "" {
			t.Fatalf("página = %+v", p)
		}
	}
	if _, err := svc.FindPages(context.Background(), "  "); !errors.Is(err, knowledge.ErrInput) {
		t.Fatalf("título vazio: err = %v", err)
	}
	if err := knowledge.DeleteCreds(e.credsPath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FindPages(context.Background(), "arquitetura"); !errors.Is(err, knowledge.ErrNoCreds) {
		t.Fatalf("sem login: err = %v", err)
	}
}

func TestServiceRefusedTokenGoesNowhere(t *testing.T) {
	e := newSweepEnv(t)
	svc := e.service(false)
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: e.f.URL(), State: "token_recusado"}); err != nil {
		t.Fatal(err)
	}
	before := len(e.f.Requests())
	if _, err := svc.Spaces(context.Background()); !errors.Is(err, knowledge.ErrAuth) {
		t.Fatalf("token recusado: err = %v", err)
	}
	if _, err := svc.AddInterest(context.Background(), knowledge.AddInput{Kind: "espaco", Value: "ENG"}); !errors.Is(err, knowledge.ErrAuth) {
		t.Fatalf("item com token recusado: err = %v", err)
	}
	if n := len(e.f.Requests()); n != before {
		t.Fatalf("com o token recusado nada vai ao Confluence: %d pedidos", n-before)
	}
}

func TestServiceAddInterestKinds(t *testing.T) {
	e := newSweepEnv(t)
	e.page("12", "Arquitetura", "ENG", time.Hour)
	svc := e.service(false)
	ctx := context.Background()
	long := e.f.URL() + "/wiki/spaces/ENG/pages/12/Arquitetura"

	in, err := svc.AddInterest(ctx, knowledge.AddInput{Link: long})
	if err != nil || in.Kind != "pagina" || in.Value != "12" || in.Origin != "link" || in.SourceID != e.src {
		t.Fatalf("link colado: %+v, %v", in, err)
	}
	tree, err := svc.AddInterest(ctx, knowledge.AddInput{Kind: "arvore", Link: e.f.ShortLink("12")})
	if err != nil || tree.Kind != "arvore" || tree.Value != "12" || tree.Origin != "base" {
		t.Fatalf("árvore pelo link curto: %+v, %v", tree, err)
	}
	if _, err := svc.AddInterest(ctx, knowledge.AddInput{Link: long}); !errors.Is(err, store.ErrInterestExists) {
		t.Fatalf("repetido: err = %v", err)
	}
	for _, bad := range []knowledge.AddInput{
		{Kind: "espaco"},
		{Kind: "arvore", Value: "abc"},
		{Kind: "nada", Value: "x"},
		{Kind: "label", Link: long},
	} {
		if _, err := svc.AddInterest(ctx, bad); !errors.Is(err, knowledge.ErrInput) {
			t.Errorf("%+v: err = %v", bad, err)
		}
	}
	label, err := svc.AddInterest(ctx, knowledge.AddInput{Kind: "label", Value: "adr", SpaceKey: "ENG"})
	if err != nil || label.SpaceKey != "ENG" || label.Origin != "base" {
		t.Fatalf("label: %+v, %v", label, err)
	}
}

// Sem confluence.json, o estado diz sem_credencial mesmo que a última
// conexão gravada diga ok (o arquivo apagado à mão).
func TestServiceStatusWithoutFile(t *testing.T) {
	e := newSweepEnv(t)
	svc := e.service(false)
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: e.f.URL(), Account: "Pessoa", State: "ok"}); err != nil {
		t.Fatal(err)
	}
	st, err := svc.Status()
	if err != nil || st.Connection.State != "ok" || st.Installed == nil || st.LastSweep != nil {
		t.Fatalf("com o arquivo: %+v, %v", st, err)
	}
	if err := knowledge.DeleteCreds(e.credsPath); err != nil {
		t.Fatal(err)
	}
	st, err = svc.Status()
	if err != nil || st.Connection.State != "sem_credencial" || st.Connection.Site != e.f.URL() || st.Connection.Account != "" {
		t.Fatalf("sem o arquivo: %+v, %v", st.Connection, err)
	}
	if c := e.conn(); c.State != "ok" {
		t.Fatalf("o Status não grava: %+v", c)
	}
}

func TestServiceAddTreeWithTitle(t *testing.T) {
	e := newSweepEnv(t)
	e.page("12", "Arquitetura", "ENG", time.Hour)
	e.f.AddPage(confluencetest.FakePage{ID: "13", Title: "Limites", SpaceKey: "ENG", Ancestors: []string{"12"}})
	svc := e.service(false)
	in, err := svc.AddInterest(context.Background(), knowledge.AddInput{Kind: "arvore", Value: "12", Title: " Arquitetura "})
	if err != nil || in.Title != "Arquitetura" {
		t.Fatalf("item = %+v, %v", in, err)
	}
	if l, _ := e.st.ListInterests(); len(l) != 1 || l[0].Title != "Arquitetura" {
		t.Fatalf("Base = %+v", l)
	}
	e.sweepOnce("")
	docs := e.docs()
	if len(docs) != 2 {
		t.Fatalf("documentos = %v", docs)
	}
	for _, d := range docs {
		if len(d.Origins) != 1 || d.Origins[0] != "página Arquitetura e filhas" {
			t.Fatalf("origens de %s = %v", d.Title, d.Origins)
		}
	}
}

// startBlocked roda uma varredura de tudo num goroutine; ela para na leitura
// da página n e espera o ctx dela ser cancelado (até 5 s). Devolve quando
// ela parou, com o canal do resultado.
func (e *sweepEnv) startBlocked(n int) <-chan domain.KnowledgeSweep {
	e.t.Helper()
	reading := make(chan struct{})
	reads := 0
	e.mu.Lock()
	e.onPageCtx = func(ctx context.Context, id string) {
		if reads++; reads == n {
			close(reading)
			select { // sem o cancelamento, segue: o teste vê os pedidos a mais
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}
	e.mu.Unlock()
	done := make(chan domain.KnowledgeSweep, 1)
	go func() {
		sw, err := e.sw.SweepOnce(context.Background(), "")
		if err != nil {
			e.t.Error(err)
		}
		done <- sw
	}()
	select {
	case <-reading:
	case <-time.After(10 * time.Second):
		e.t.Fatal("a varredura não chegou à leitura")
	}
	return done
}

// O logout para a varredura rodando: nenhum pedido sai com o token apagado.
func TestLogoutStopsRunningSweep(t *testing.T) {
	e := newSweepEnv(t)
	e.space("ENG")
	for i := range 5 {
		e.page(strconv.Itoa(i+1), "Página "+strconv.Itoa(i), "ENG", time.Duration(i+1)*time.Minute)
	}
	svc := e.service(true)
	done := e.startBlocked(2)
	before := len(e.f.Requests())
	if err := svc.Logout(); err != nil {
		t.Fatal(err)
	}
	sw := <-done
	if got := len(e.f.Requests()); got != before {
		t.Fatalf("%d pedidos ao Confluence depois do logout: %v", got-before, e.f.Requests()[before:])
	}
	if sw.Status != "erro" || sw.Error != knowledge.HaltLogout {
		t.Fatalf("varredura = %+v", sw)
	}
	if l := e.sweeps(); l[0].Status != "erro" || l[0].Error != knowledge.HaltLogout {
		t.Fatalf("gravada = %+v", l[0])
	}
	if c := e.conn(); c.State != "sem_credencial" {
		t.Fatalf("conexão = %+v", c)
	}
	// O agendador segue: a próxima roda (e fica sem credencial).
	if sw := e.sweepOnce(""); sw.Status != "sem_credencial" {
		t.Fatalf("depois do logout: %+v", sw)
	}
}

// Apagar a curadoria para a varredura rodando, e ela não grava nada depois.
func TestWipeStopsRunningSweep(t *testing.T) {
	e := newSweepEnv(t)
	e.space("ENG")
	for i := range 5 {
		e.page(strconv.Itoa(i+1), "Página "+strconv.Itoa(i), "ENG", time.Duration(i+1)*time.Minute)
	}
	svc := e.service(true)
	done := e.startBlocked(3) // duas páginas já gravadas
	if n := len(e.docs()); n != 2 {
		t.Fatalf("antes de apagar: %d documentos", n)
	}
	if err := svc.Wipe(); err != nil {
		t.Fatal(err)
	}
	if sw := <-done; sw.Error != knowledge.HaltWipe {
		t.Fatalf("varredura = %+v", sw)
	}
	var n int
	for _, tb := range []string{"knowledge_sources", "knowledge_interests", "knowledge_documents", "knowledge_blocks",
		"knowledge_document_interests", "knowledge_sweeps", "knowledge_fts"} {
		if err := e.st.DB.QueryRow(`SELECT count(*) FROM ` + tb).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s com %d linhas depois de apagar", tb, n)
		}
	}
	// O login fica.
	if _, err := knowledge.LoadCreds(e.credsPath); err != nil {
		t.Fatalf("apagar a curadoria tirou o login: %v", err)
	}
}

// Tirar um item no meio da varredura dele: o erro é o da base que mudou (nunca
// o texto do SQLite), e os outros itens são conferidos na hora.
func TestSweepItemRemovedMidway(t *testing.T) {
	e := newSweepEnv(t)
	eng := e.space("ENG")
	e.space("OPS")
	e.page("1", "Um", "ENG", time.Hour)
	e.page("2", "Dois", "ENG", 2*time.Hour)
	e.page("9", "Plantão", "OPS", time.Hour)
	var once sync.Once
	e.onPage = func(string) {
		once.Do(func() {
			if _, err := e.st.RemoveInterest(eng.ID, false); err != nil {
				t.Error(err)
			}
		})
	}
	e.runUntil(func() bool { return e.finished() >= 2 })
	l := e.sweeps()
	first, second := l[len(l)-1], l[len(l)-2]
	if first.Status != "parcial" || first.Error != "a base mudou durante a atualização" {
		t.Fatalf("primeira = %+v", first)
	}
	if second.Status != "ok" || !second.StartedAt.Equal(*first.FinishedAt) {
		t.Fatalf("segunda = %+v, quer ok e na hora (%v)", second, *first.FinishedAt)
	}
	if _, ok := e.docs()["9"]; !ok {
		t.Fatalf("o OPS não foi conferido: %v", e.docs())
	}
}

// Com o confluence.json aberto, o estado não mostra um ok velho: dá o erro
// do arquivo, com o chmod.
func TestServiceStatusLoosePerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("o Windows não tem bits de permissão do Unix (a proteção é a ACL do perfil)")
	}
	e := newSweepEnv(t)
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: e.f.URL(), State: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.credsPath, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := e.service(false).Status()
	if !errors.Is(err, knowledge.ErrNoCreds) || !strings.Contains(err.Error(), "rode chmod 600 "+e.credsPath) {
		t.Fatalf("err = %v", err)
	}
}
