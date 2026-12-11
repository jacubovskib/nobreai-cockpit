package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

var custoPadrao = bcryptCost

// TestMain baixa o custo do bcrypt para os testes não levarem minutos com -race.
func TestMain(m *testing.M) {
	bcryptCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func TestCustoPadrao(t *testing.T) {
	if custoPadrao != 12 {
		t.Fatalf("custo padrão = %d, quer 12", custoPadrao)
	}
}

// ipA é o IP de cliente padrão dos testes.
const ipA = "198.51.100.1"

var t0 = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

type env struct {
	a     *Auth
	now   time.Time
	admin store.Member
}

func novo(t *testing.T) *env {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	e := &env{now: t0}
	e.a = &Auth{St: s, Now: func() time.Time { return e.now }}
	h, err := HashPassword("senha-do-admin")
	if err != nil {
		t.Fatal(err)
	}
	e.admin, err = s.CreateMember("Ana@X.com", "Ana", "admin", h, t0)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) convida(t *testing.T, email, role string) string {
	t.Helper()
	tok, err := e.a.Invite(email, role, e.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (e *env) aceita(t *testing.T, email, name, pw string) store.Member {
	t.Helper()
	m, err := e.a.AcceptInvite(e.convida(t, email, "membro"), name, pw, ipA)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (e *env) entra(t *testing.T, email, pw string) string {
	t.Helper()
	tok, _, err := e.a.Login(email, pw, ipA)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func reqCom(tok string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: tok})
	return r
}

func TestHashPassword_Curta(t *testing.T) {
	_, err := HashPassword("123456789")
	if err == nil || err.Error() != "a senha precisa de ao menos 10 caracteres" {
		t.Fatalf("err = %v", err)
	}
}

func TestLogin(t *testing.T) {
	e := novo(t)
	tok, m, err := e.a.Login("ana@x.com", "senha-do-admin", ipA)
	if err != nil || tok == "" || m.ID != e.admin.ID {
		t.Fatalf("login: %v %v", tok, err)
	}
	if got, ok := e.a.Member(reqCom(tok)); !ok || got.ID != m.ID {
		t.Fatal("sessão não reconhecida")
	}
	// e-mail comparado sem diferenciar maiúsculas
	if _, _, err := e.a.Login("  ANA@x.com ", "senha-do-admin", ipA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.a.Login("ana@x.com", "errada", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("errada: %v", err)
	}
	// sucesso zera as falhas: mais 4 erradas ainda não bloqueiam
	for i := 0; i < 3; i++ {
		e.a.Login("ana@x.com", "errada", ipA)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); err != nil {
		t.Fatalf("4 falhas não bloqueiam: %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, _, err := e.a.Login("ana@x.com", "errada", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); !errors.Is(err, ErrTooMany) {
		t.Fatalf("6ª: %v", err)
	}
	e.now = e.now.Add(16 * time.Minute)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); err != nil {
		t.Fatalf("depois de 15 min: %v", err)
	}
}

func TestLogin_EmailDesconhecido(t *testing.T) {
	e := novo(t)
	_, _, err := e.a.Login("ninguem@x.com", "qualquer-coisa-longa", ipA)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	for i := 0; i < 4; i++ {
		e.a.Login("ninguem@x.com", "x", ipA)
	}
	if _, _, err := e.a.Login("ninguem@x.com", "x", ipA); !errors.Is(err, ErrTooMany) {
		t.Fatalf("falhas de e-mail desconhecido também contam: %v", err)
	}
}

func TestLogin_Removido(t *testing.T) {
	e := novo(t)
	tok := e.convida(t, "bia@x.com", "membro")
	m, err := e.a.AcceptInvite(tok, "Bia", "senha-da-bia-123", ipA)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.St.RemoveMember(m.ID, e.admin.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-da-bia-123", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("removido: %v", err)
	}
}

func TestInvite_Aceitar(t *testing.T) {
	e := novo(t)
	tok := e.convida(t, "Bia@X.com", "membro")
	email, role, err := e.a.InviteInfo(tok)
	if err != nil || email != "bia@x.com" || role != "membro" {
		t.Fatalf("info: %q %q %v", email, role, err)
	}
	m, err := e.a.AcceptInvite(tok, "Bia", "senha-da-bia-123", ipA)
	if err != nil || m.Email != "bia@x.com" || m.Role != "membro" || m.Name != "Bia" {
		t.Fatalf("aceitar: %+v %v", m, err)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-da-bia-123", ipA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.a.InviteInfo(tok); !errors.Is(err, ErrInvalid) {
		t.Fatalf("info de convite usado: %v", err)
	}
}

func TestInvite_Rejections(t *testing.T) {
	e := novo(t)
	tok := e.convida(t, "bia@x.com", "membro")
	if _, err := e.a.AcceptInvite(tok, "Bia", "curta", ipA); err == nil {
		t.Fatal("senha curta aceita")
	}
	if _, err := e.a.AcceptInvite(tok, "", "senha-da-bia-123", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nome vazio: %v", err)
	}
	if _, err := e.a.AcceptInvite(tok, "Bia", "senha-da-bia-123", ipA); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.AcceptInvite(tok, "Bia", "senha-da-bia-123", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("segunda vez: %v", err)
	}
	if _, err := e.a.AcceptInvite("token-que-nao-existe", "X", "senha-longa-123", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("token desconhecido: %v", err)
	}
	// expirado depois de 7 dias
	tok2 := e.convida(t, "caio@x.com", "membro")
	e.now = e.now.Add(7*24*time.Hour + time.Second)
	if _, err := e.a.AcceptInvite(tok2, "Caio", "senha-do-caio-1", ipA); !errors.Is(err, ErrExpired) {
		t.Fatalf("expirado: %v", err)
	}
	if _, _, err := e.a.InviteInfo(tok2); !errors.Is(err, ErrExpired) {
		t.Fatalf("info expirado: %v", err)
	}
	// e-mail já membro
	if _, err := e.a.Invite("ANA@x.com", "membro", e.admin.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("e-mail já membro: %v", err)
	}
	if _, err := e.a.Invite("novo@x.com", "chefe", e.admin.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("papel inválido: %v", err)
	}
	if _, err := e.a.Invite("sem-arroba", "membro", e.admin.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("e-mail inválido: %v", err)
	}
}

func TestInvite_ReativaRemovido(t *testing.T) {
	e := novo(t)
	m := e.aceita(t, "bia@x.com", "Bia", "senha-da-bia-123")
	// convite pendente para Dud emitido antes da remoção dele (direto no store:
	// a API recusa convite para e-mail ativo)
	d := e.aceita(t, "dud@x.com", "Dud", "senha-do-dud-123")
	const pendente = "tok-pendente"
	if err := e.a.St.CreateInvite("dud@x.com", "membro", hashToken(pendente), e.admin.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := e.a.St.RemoveMember(m.ID, e.admin.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if err := e.a.St.RemoveMember(d.ID, e.admin.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// o convite antigo foi anulado na remoção: não reativa ninguém
	if _, err := e.a.AcceptInvite(pendente, "Dud", "senha-do-dud-123", ipA); !errors.Is(err, ErrExpired) {
		t.Fatalf("convite de antes da remoção: %v", err)
	}
	// convite novo para o e-mail removido reativa o mesmo membro
	tok, err := e.a.Invite("BIA@x.com", "admin", e.admin.ID)
	if err != nil {
		t.Fatalf("convite p/ removido: %v", err)
	}
	r, err := e.a.AcceptInvite(tok, "Bia Souza", "outra-senha-da-bia", ipA)
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != m.ID || r.RemovedAt != nil || r.Name != "Bia Souza" || r.Role != "admin" {
		t.Fatalf("reativada = %+v", r)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-da-bia-123", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("senha antiga: %v", err)
	}
	if _, _, err := e.a.Login("bia@x.com", "outra-senha-da-bia", ipA); err != nil {
		t.Fatalf("senha nova: %v", err)
	}
	// ativa de novo: não pode ser convidada
	if _, err := e.a.Invite("bia@x.com", "membro", e.admin.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("convite p/ ativa: %v", err)
	}
}

func contaFalhas(t *testing.T, e *env) int {
	t.Helper()
	var n int
	if err := e.a.St.DB.QueryRow(`SELECT COUNT(*) FROM login_failures`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLogin_EmailImplausivelNaoGrava(t *testing.T) {
	e := novo(t)
	for _, email := range []string{
		strings.Repeat("a", 1<<20) + "@x.com",
		strings.Repeat("a", 250) + "@x.com", // 256 > 254
		"sem-arroba",
		"ana @x.com",
		"ana@x.com\tx",
	} {
		if _, _, err := e.a.Login(email, "qualquer-senha", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%.30q: %v", email, err)
		}
	}
	if n := contaFalhas(t, e); n != 0 {
		t.Fatalf("e-mail implausível gravou %d linhas", n)
	}
	// 254 caracteres ainda é tentativa normal (gravada)
	e.a.Login(strings.Repeat("a", 248)+"@x.com", "x", ipA)
	if n := contaFalhas(t, e); n != 1 {
		t.Fatalf("linhas = %d", n)
	}
}

func TestLogin_SemaforoLimitaBcrypt(t *testing.T) {
	e := novo(t)
	e.a.MaxConcurrent = 2
	e.a.BusyTimeout = time.Minute
	// Cada bcrypt fica preso até solta: o teste não depende de dois deles
	// coincidirem por tempo (o banco antes do bcrypt é lento no CI do Windows).
	entrou, solta := make(chan struct{}, 8), make(chan struct{})
	e.a.compare = func(hash, pw []byte) error {
		entrou <- struct{}{}
		<-solta
		return bcrypt.ErrMismatchedHashAndPassword
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// e-mails existentes e desconhecidos: os dois caminhos passam pelo semáforo
			email := "ana@x.com"
			if i%2 == 1 {
				email = "ninguem@x.com"
			}
			e.a.Login(email, "errada", "203.0.113."+strconv.Itoa(i))
		}(i)
	}
	defer wg.Wait()
	defer close(solta)
	for i := 0; i < 2; i++ {
		select {
		case <-entrou:
		case <-time.After(time.Minute):
			t.Fatalf("só %d bcrypt(s) entraram, quero 2", i)
		}
	}
	select {
	case <-entrou:
		t.Fatal("um terceiro bcrypt entrou com as 2 vagas ocupadas")
	case <-time.After(500 * time.Millisecond):
	}
}

func TestLogin_OcupadoNaoGrava(t *testing.T) {
	e := novo(t)
	e.a.MaxConcurrent = 1
	e.a.BusyTimeout = 50 * time.Millisecond
	entrou, solta := make(chan struct{}), make(chan struct{})
	e.a.compare = func(hash, pw []byte) error {
		close(entrou)
		<-solta
		return bcrypt.ErrMismatchedHashAndPassword
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := e.a.Login("ana@x.com", "errada", ipA)
		done <- err
	}()
	<-entrou
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "203.0.113.9"); !errors.Is(err, ErrBusy) {
		t.Fatalf("sem vaga: %v", err)
	}
	if n := contaFalhas(t, e); n != 1 {
		t.Fatalf("login recusado por falta de vaga gravou: %d linhas", n)
	}
	close(solta)
	if err := <-done; !errors.Is(err, ErrInvalid) {
		t.Fatalf("primeiro login: %v", err)
	}
}

// Sem vaga não rodou bcrypt: as fichas do /64 e do /48 voltam, e quem
// esbarra no 503 não acaba barrado por 429.
func TestLogin_OcupadoDevolveFichas(t *testing.T) {
	e := novo(t)
	e.a.MaxConcurrent = 1
	e.a.BusyTimeout = time.Millisecond
	entrou, solta := make(chan struct{}), make(chan struct{})
	e.a.compare = func(hash, pw []byte) error {
		if string(pw) == "segura" {
			close(entrou)
			<-solta
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return bcrypt.CompareHashAndPassword(hash, pw)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := e.a.Login("ana@x.com", "segura", ipA)
		done <- err
	}()
	<-entrou
	const ip = "2001:db8:9:1::1"
	for i := 0; i < 2*blocoBurst; i++ {
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ip); !errors.Is(err, ErrBusy) {
			t.Fatalf("tentativa %d sem vaga: %v", i, err)
		}
	}
	close(solta)
	if err := <-done; !errors.Is(err, ErrInvalid) {
		t.Fatalf("login que segurava a vaga: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ip); err != nil {
		t.Fatalf("depois de liberar: %v", err)
	}
}

func TestLogin_BloqueioPorIP(t *testing.T) {
	e := novo(t)
	for i := 0; i < 5; i++ {
		if _, _, err := e.a.Login("ana@x.com", "errada", "203.0.113.1"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "203.0.113.1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("mesmo IP: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "203.0.113.2"); err != nil {
		t.Fatalf("outro IP com a senha certa: %v", err)
	}
	// o sucesso de B não zera as falhas de A
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "203.0.113.1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("A continua bloqueado: %v", err)
	}
}

func TestLogin_TetoPorEmail(t *testing.T) {
	e := novo(t)
	for i := 0; i < 30; i++ {
		ip := "203.0.113." + strconv.Itoa(i/5)
		if _, _, err := e.a.Login("ana@x.com", "errada", ip); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "192.0.2.77"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("teto de 30: %v", err)
	}
	e.now = e.now.Add(15 * time.Minute)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "192.0.2.77"); err != nil {
		t.Fatalf("depois da janela: %v", err)
	}
}

func TestPasswordReset(t *testing.T) {
	e := novo(t)
	if _, err := e.a.CreatePasswordReset("ninguem@x.com"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("e-mail desconhecido: %v", err)
	}
	b := e.aceita(t, "bia@x.com", "Bia", "senha-da-bia-123")
	if err := e.a.St.RemoveMember(b.ID, e.admin.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.CreatePasswordReset("bia@x.com"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("removido: %v", err)
	}
	velha := e.entra(t, "ana@x.com", "senha-do-admin")
	tok, err := e.a.CreatePasswordReset(" ANA@x.com ")
	if err != nil {
		t.Fatal(err)
	}
	if m, err := e.a.ResetInfo(tok); err != nil || m.ID != e.admin.ID {
		t.Fatalf("info: %+v %v", m, err)
	}
	if _, _, err := e.a.ResetPassword(tok, "curta", ipA); !errors.Is(err, ErrWeakPassword) || err.Error() != "a senha precisa de ao menos 10 caracteres" {
		t.Fatalf("senha fraca: %v", err)
	}
	sess, m, err := e.a.ResetPassword(tok, "senha-nova-da-ana", ipA)
	if err != nil || m.ID != e.admin.ID {
		t.Fatalf("reset: %v", err)
	}
	if got, ok := e.a.Member(reqCom(sess)); !ok || got.ID != e.admin.ID {
		t.Fatal("o reset deveria logar")
	}
	if _, ok := e.a.Member(reqCom(velha)); ok {
		t.Fatal("sessão antiga continua valendo")
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("senha antiga: %v", err)
	}
	e.entra(t, "ana@x.com", "senha-nova-da-ana")
	if _, _, err := e.a.ResetPassword(tok, "mais-uma-senha-1", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("segundo uso: %v", err)
	}
	if _, err := e.a.ResetInfo(tok); !errors.Is(err, ErrInvalid) {
		t.Fatalf("info de link usado: %v", err)
	}
	// vence em 24 h
	tok2, _ := e.a.CreatePasswordReset("ana@x.com")
	e.now = e.now.Add(24 * time.Hour)
	if _, err := e.a.ResetInfo(tok2); !errors.Is(err, ErrExpired) {
		t.Fatalf("vencido: %v", err)
	}
	if _, _, err := e.a.ResetPassword(tok2, "senha-depois-de-vencer", ipA); !errors.Is(err, ErrExpired) {
		t.Fatalf("reset vencido: %v", err)
	}
}

func TestRemoveMember_KillsSessions(t *testing.T) {
	e := novo(t)
	m := e.aceita(t, "bia@x.com", "Bia", "senha-da-bia-123")
	st := e.entra(t, "bia@x.com", "senha-da-bia-123")
	if _, ok := e.a.Member(reqCom(st)); !ok {
		t.Fatal("deveria estar logada")
	}
	if err := e.a.St.RemoveMember(m.ID, e.admin.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.a.Member(reqCom(st)); ok {
		t.Fatal("membro removido ainda autenticado")
	}
}

func TestMember_RemovidoMesmoComLinhaDeSessao(t *testing.T) {
	e := novo(t)
	m := e.aceita(t, "bia@x.com", "Bia", "senha-da-bia-123")
	st := e.entra(t, "bia@x.com", "senha-da-bia-123")
	// remove direto no banco, sem apagar a sessão
	if _, err := e.a.St.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, "2026-11-19T10:00:00.000000000Z", m.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.a.Member(reqCom(st)); ok {
		t.Fatal("sessão de removido aceita")
	}
}

func TestSessao_Expira(t *testing.T) {
	e := novo(t)
	st := e.entra(t, "ana@x.com", "senha-do-admin")
	e.now = e.now.Add(29 * 24 * time.Hour)
	if _, ok := e.a.Member(reqCom(st)); !ok {
		t.Fatal("aos 29 dias ainda vale")
	}
	e.now = e.now.Add(2 * 24 * time.Hour)
	if _, ok := e.a.Member(reqCom(st)); ok {
		t.Fatal("aos 31 dias deveria ter expirado")
	}
	var n int
	if err := e.a.St.DB.QueryRow(`SELECT COUNT(*) FROM login_sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("sessão expirada não foi apagada: %d", n)
	}
}

func TestLogout(t *testing.T) {
	e := novo(t)
	st := e.entra(t, "ana@x.com", "senha-do-admin")
	if err := e.a.Logout(st); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.a.Member(reqCom(st)); ok {
		t.Fatal("logout não encerrou a sessão")
	}
	if _, ok := e.a.Member(httptest.NewRequest("GET", "/", nil)); ok {
		t.Fatal("sem cookie deveria ser false")
	}
}

func TestCookie(t *testing.T) {
	e := novo(t)
	// padrão: Secure=false
	w := httptest.NewRecorder()
	e.a.SetCookie(w, "abc")
	if c := w.Result().Cookies()[0]; c.Secure {
		t.Fatal("Secure deveria ser falso por padrão")
	}
	e.a.Secure = true
	w = httptest.NewRecorder()
	e.a.SetCookie(w, "abc")
	c := w.Result().Cookies()[0]
	if c.Name != CookieName || c.Value != "abc" || !c.HttpOnly || !c.Secure ||
		c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*24*3600 || c.Path != "/" {
		t.Fatalf("cookie: %+v", c)
	}
	if want := t0.Add(30 * 24 * time.Hour); !c.Expires.Equal(want) {
		t.Fatalf("Expires = %v, quer %v", c.Expires, want)
	}
	w = httptest.NewRecorder()
	e.a.ClearCookie(w)
	c = w.Result().Cookies()[0]
	if c.MaxAge >= 0 || c.Value != "" || c.Path != "/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("limpar: %+v", c)
	}
}

func TestTokensHashed(t *testing.T) {
	e := novo(t)
	inv := e.convida(t, "bia@x.com", "membro")
	sess := e.entra(t, "ana@x.com", "senha-do-admin")
	reset, err := e.a.CreatePasswordReset("ana@x.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(inv) < 43 {
		t.Fatalf("token curto: %d", len(inv))
	}
	// varre toda coluna TEXT de toda tabela atrás do token em claro
	tabs, err := e.a.St.DB.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var nomes []string
	for tabs.Next() {
		var n string
		if err := tabs.Scan(&n); err != nil {
			t.Fatal(err)
		}
		nomes = append(nomes, n)
	}
	if err := tabs.Err(); err != nil {
		t.Fatal(err)
	}
	tabs.Close()
	for _, tb := range nomes {
		cols, err := e.a.St.DB.Query(`SELECT name FROM pragma_table_info('` + tb + `') WHERE type = 'TEXT'`)
		if err != nil {
			t.Fatal(err)
		}
		var cs []string
		for cols.Next() {
			var c string
			if err := cols.Scan(&c); err != nil {
				t.Fatal(err)
			}
			cs = append(cs, c)
		}
		if err := cols.Err(); err != nil {
			t.Fatal(err)
		}
		cols.Close()
		for _, c := range cs {
			for _, tok := range []string{inv, sess, reset} {
				var n int
				q := `SELECT COUNT(*) FROM ` + tb + ` WHERE instr(` + c + `, ?) > 0`
				if err := e.a.St.DB.QueryRow(q, tok).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n != 0 {
					t.Fatalf("token em claro em %s.%s", tb, c)
				}
			}
		}
	}
	// e o que está nas colunas de token é sha256 hex
	for _, q := range []string{`SELECT token_hash FROM invites`, `SELECT token_hash FROM login_sessions`, `SELECT token_hash FROM password_resets`} {
		rows, err := e.a.St.DB.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			if len(v) != 64 {
				t.Fatalf("esperava sha256 hex: %q", v)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
}

func TestLogin_Concorrente(t *testing.T) {
	e := novo(t)
	const n = 10
	res := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := e.a.Login("ana@x.com", "errada", ipA)
			res <- err
		}()
	}
	wg.Wait()
	close(res)
	inv, many := 0, 0
	for err := range res {
		switch {
		case errors.Is(err, ErrInvalid):
			inv++
		case errors.Is(err, ErrTooMany):
			many++
		default:
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if inv > 5 || inv+many != n {
		t.Fatalf("ErrInvalid=%d ErrTooMany=%d", inv, many)
	}
}

func TestHashPassword_Longa(t *testing.T) {
	_, err := HashPassword(strings.Repeat("a", 73))
	if err == nil || err.Error() != "a senha pode ter no máximo 72 bytes" {
		t.Fatalf("err = %v", err)
	}
	if _, err := HashPassword(strings.Repeat("a", 72)); err != nil {
		t.Fatal(err)
	}
}

func TestNewAuth(t *testing.T) {
	e := novo(t)
	a := NewAuth(e.a.St, nil, true)
	if a.St == nil || !a.Secure || a.now().IsZero() {
		t.Fatal("NewAuth mal montado")
	}
}

func TestLogin_BloqueioNaoSeEstende(t *testing.T) {
	e := novo(t)
	for i := 0; i < 5; i++ {
		if _, _, err := e.a.Login("ana@x.com", "errada", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	for _, min := range []int{1, 5, 10, 14} {
		e.now = t0.Add(time.Duration(min) * time.Minute)
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); !errors.Is(err, ErrTooMany) {
			t.Fatalf("aos %d min: %v", min, err)
		}
	}
	e.now = t0.Add(15 * time.Minute)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); err != nil {
		t.Fatalf("aos 15 min deveria liberar: %v", err)
	}
}

// Uma enxurrada de um IP só, com e-mails aleatórios, não chega ao bcrypt além
// da rajada do balde e não impede o login de outro IP.
func TestLogin_EnxurradaDeUmIPNaoBarraOutro(t *testing.T) {
	e := novo(t)
	var mu sync.Mutex
	chamadas := 0
	e.a.compare = func(hash, pw []byte) error {
		if string(pw) == "errada" {
			mu.Lock()
			chamadas++
			mu.Unlock()
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return bcrypt.CompareHashAndPassword(hash, pw)
	}
	const n, ipX = 50, "203.0.113.50"
	res := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, err := e.a.Login("x"+strconv.Itoa(i)+"@x.com", "errada", ipX)
			res <- err
		}(i)
	}
	wg.Wait()
	close(res)
	many := 0
	for err := range res {
		switch {
		case errors.Is(err, ErrTooMany):
			many++
		case !errors.Is(err, ErrInvalid):
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if chamadas > ipBurst || many != n-chamadas {
		t.Fatalf("bcrypts do IP = %d (máx. %d), ErrTooMany = %d", chamadas, ipBurst, many)
	}
	if n := contaFalhas(t, e); n != chamadas {
		t.Fatalf("barrado pelo limite por IP gravou: %d linhas para %d bcrypts", n, chamadas)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "198.51.100.7"); err != nil {
		t.Fatalf("outro IP: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipX); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP da enxurrada, e-mail novo: %v", err)
	}
	// uma ficha nova a cada ipRefill
	e.now = e.now.Add(ipRefill)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipX); err != nil {
		t.Fatalf("depois de %v: %v", ipRefill, err)
	}
}

// Uma enxurrada de muitos /64 dentro de um só /48 esbarra no balde do /48:
// chega ao bcrypt no máximo a rajada dele, e outro /48 continua entrando.
func TestLogin_EnxurradaDeUmBloco48NaoBarraOutro(t *testing.T) {
	e := novo(t)
	chamadas := 0
	e.a.compare = func(hash, pw []byte) error {
		if string(pw) == "errada" {
			chamadas++
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return bcrypt.CompareHashAndPassword(hash, pw)
	}
	const n, rajada48 = 300, blocoBurst
	many := 0
	for i := 0; i < n; i++ {
		ip := "2001:db8:7:" + strconv.FormatInt(int64(i), 16) + "::1" // um /64 por tentativa
		_, _, err := e.a.Login("x"+strconv.Itoa(i)+"@x.com", "errada", ip)
		switch {
		case errors.Is(err, ErrTooMany):
			many++
		case !errors.Is(err, ErrInvalid):
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if chamadas > rajada48 || many != n-chamadas {
		t.Fatalf("bcrypts do /48 = %d (máx. %d), ErrTooMany = %d", chamadas, rajada48, many)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:8::1"); err != nil {
		t.Fatalf("outro /48: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:7:ffff::1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("/64 novo no /48 da enxurrada: %v", err)
	}
	// uma ficha nova no /48 a cada blocoRefill
	e.now = e.now.Add(blocoRefill)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:7:ffff::1"); err != nil {
		t.Fatalf("depois de %v: %v", blocoRefill, err)
	}
}

// Login certo devolve a ficha: quem acerta a senha não esgota o balde.
func TestLogin_AcertoDevolveFicha(t *testing.T) {
	e := novo(t)
	for i := 0; i < 3*ipBurst; i++ {
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
	}
}

// O par (membro, IP) de um login certo pula o teto por e-mail; IP nunca visto
// continua barrado pelo teto, e o limite de 5 do par continua valendo.
func TestLogin_ParConhecidoPulaTeto(t *testing.T) {
	e := novo(t)
	const casa = "192.0.2.10"
	e.entraDe(t, "ana@x.com", "senha-do-admin", casa)
	e.esgotaTeto(t, "ana@x.com")
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "192.0.2.77"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP nunca visto: %v", err)
	}
	e.entraDe(t, "ana@x.com", "senha-do-admin", casa)
	for i := 0; i < 5; i++ {
		if _, _, err := e.a.Login("ana@x.com", "errada", casa); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", casa); !errors.Is(err, ErrTooMany) {
		t.Fatalf("par conhecido com 5 falhas: %v", err)
	}
}

// Usar um link de redefinição esquece os IPs conhecidos do membro e guarda o
// IP de onde o link foi usado.
func TestLogin_ResetTrocaParesConhecidos(t *testing.T) {
	e := novo(t)
	const casa, celular = "192.0.2.10", "192.0.2.20"
	e.entraDe(t, "ana@x.com", "senha-do-admin", casa)
	tok, err := e.a.CreatePasswordReset("ana@x.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.a.ResetPassword(tok, "senha-nova-da-ana", celular); err != nil {
		t.Fatal(err)
	}
	e.esgotaTeto(t, "ana@x.com")
	if _, _, err := e.a.Login("ana@x.com", "senha-nova-da-ana", casa); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP de antes do reset: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-nova-da-ana", celular); err != nil {
		t.Fatalf("IP do reset: %v", err)
	}
}

// Quem aceita o convite com o teto do e-mail cheio entra depois do mesmo /64;
// de IP nunca visto continua barrado.
func TestLogin_ConviteGravaParConhecido(t *testing.T) {
	e := novo(t)
	e.esgotaTeto(t, "bia@x.com") // antes de a Bia existir
	tok := e.convida(t, "bia@x.com", "membro")
	if _, err := e.a.AcceptInvite(tok, "Bia", "senha-da-bia-123", "2001:db8:5:6::1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-da-bia-123", "2001:db8:5:6::99"); err != nil {
		t.Fatalf("mesmo /64 do aceite: %v", err)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-da-bia-123", "192.0.2.77"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP nunca visto: %v", err)
	}
}

// IPv6 conta por /64; IPv4 por endereço.
func TestLogin_IPv6PorBloco64(t *testing.T) {
	e := novo(t)
	for i := 1; i <= 5; i++ {
		ip := "2001:db8:1:2::" + strconv.Itoa(i)
		if _, _, err := e.a.Login("ana@x.com", "errada", ip); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:1:2:ffff::99"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("mesmo /64: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:1:3::1"); err != nil {
		t.Fatalf("outro /64: %v", err)
	}
}

func TestChaveIP(t *testing.T) {
	for in, quer := range map[string]string{
		"198.51.100.1":         "198.51.100.1",
		"::ffff:198.51.100.1":  "198.51.100.1",
		"2001:db8:1:2:aaaa::1": "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::9": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":      "2001:db8:1:3::/64",
		"fe80::1%eth0":         "fe80::/64",
		"não-é-ip":             "não-é-ip",
	} {
		if got := chaveIP(in); got != quer {
			t.Errorf("chaveIP(%q) = %q, quer %q", in, got, quer)
		}
	}
}

func (e *env) entraDe(t *testing.T, email, pw, ip string) {
	t.Helper()
	if _, _, err := e.a.Login(email, pw, ip); err != nil {
		t.Fatalf("login de %s: %v", ip, err)
	}
}

// esgotaTeto gasta as 30 tentativas do e-mail vindas de 6 IPs de atacante.
func (e *env) esgotaTeto(t *testing.T, email string) {
	t.Helper()
	for i := 0; i < maxFailuresAll; i++ {
		ip := "203.0.113." + strconv.Itoa(100+i/maxFailuresIP)
		if _, _, err := e.a.Login(email, "errada", ip); !errors.Is(err, ErrInvalid) {
			t.Fatalf("atacante %d: %v", i, err)
		}
	}
}

// Baldes parados há um minuto (cheios de novo) saem do mapa: a memória
// acompanha só os IPs recentes.
func TestBaldes_Poda(t *testing.T) {
	for _, r := range []regra{regraIP, regraBloco} {
		var bs baldes
		for i := 0; i < 50; i++ {
			bs.tira(r, "203.0.113."+strconv.Itoa(i), t0)
		}
		bs.tira(r, "198.51.100.1", t0.Add(ipPruneEvery/2))
		bs.tira(r, "198.51.100.2", t0.Add(time.Duration(r.rajada)*r.recarga))
		if len(bs.m) != 2 {
			t.Fatalf("%+v: chaves = %d, quero só as 2 recentes", r, len(bs.m))
		}
	}
}

// Quem acerta a senha também não esgota o balde do /48.
func TestLogin_AcertoDevolveFichaDoBloco48(t *testing.T) {
	e := novo(t)
	for i := 0; i < 3*blocoBurst; i++ {
		ip := "2001:db8:7:" + strconv.FormatInt(int64(i), 16) + "::1"
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ip); err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
	}
}

// Com o /48 vazio, a ficha tirada do /64 volta: um /64 não perde a vez por
// causa dos vizinhos.
func TestLimiteIP_BlocoVazioDevolveChave(t *testing.T) {
	var l limiteIP
	for i := 0; i < blocoBurst; i++ {
		if !l.tira("2001:db8:7:"+strconv.FormatInt(int64(i), 16)+"::1", t0) {
			t.Fatalf("tentativa %d barrada antes da rajada do /48", i)
		}
	}
	const x = "2001:db8:7:ffff::1"
	for i := 0; i < 2*ipBurst; i++ {
		if l.tira(x, t0) {
			t.Fatal("/48 vazio deixou passar")
		}
	}
	if f := l.porChave.m[chaveIP(x)].fichas; f != ipBurst {
		t.Fatalf("fichas do /64 = %v, quero %d", f, ipBurst)
	}
	// IPv4 não usa o balde do /48
	if !l.tira("198.51.100.1", t0) || len(l.porBloco.m) != 1 {
		t.Fatalf("IPv4 no balde do /48: %d chaves", len(l.porBloco.m))
	}
}

func TestBlocoIP(t *testing.T) {
	for in, quer := range map[string]string{
		"198.51.100.1":         "",
		"::ffff:198.51.100.1":  "",
		"2001:db8:1:2:aaaa::1": "2001:db8:1::/48",
		"2001:db8:1:ffff::9":   "2001:db8:1::/48",
		"2001:db8:2::1":        "2001:db8:2::/48",
		"fe80::1%eth0":         "fe80::/48",
		"não-é-ip":             "",
	} {
		if got := blocoIP(in); got != quer {
			t.Errorf("blocoIP(%q) = %q, quer %q", in, got, quer)
		}
	}
}

// Com ipMaxKeys chaves recentes (a poda não tira nenhuma), o mapa recomeça
// vazio: falha aberta, e a chave nova passa.
func TestBaldes_TetoDeChavesRecomeca(t *testing.T) {
	var bs baldes
	bs.m = make(map[string]*balde, ipMaxKeys)
	for i := 0; i < ipMaxKeys; i++ {
		bs.m[strconv.Itoa(i)] = &balde{fichas: 0, em: t0}
	}
	bs.podado = t0
	if !bs.tira(regraIP, "198.51.100.1", t0) {
		t.Fatal("chave nova barrada")
	}
	if len(bs.m) != 1 {
		t.Fatalf("chaves = %d, quero só a nova", len(bs.m))
	}
}

// Par bloqueado recusa antes do bcrypt e devolve a ficha: o IP continua
// podendo tentar outros e-mails.
func TestLogin_BloqueadoDevolveFicha(t *testing.T) {
	e := novo(t)
	for i := 0; i < maxFailuresIP; i++ {
		if _, _, err := e.a.Login("ana@x.com", "errada", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("errada %d: %v", i, err)
		}
	}
	for i := 0; i < 2*ipBurst; i++ {
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipA); !errors.Is(err, ErrTooMany) {
			t.Fatalf("bloqueada %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("ninguem@x.com", "errada", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("outro e-mail do mesmo IP: %v", err)
	}
}

// Senha errada (ou e-mail desconhecido) rodou bcrypt: a ficha fica gasta nos
// dois baldes.
func TestLogin_ErradaGastaFicha(t *testing.T) {
	e := novo(t)
	const ip = "2001:db8:4:1::1"
	if _, _, err := e.a.Login("ana@x.com", "errada", ip); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, _, err := e.a.Login("ninguem@x.com", "errada", ip); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if f := e.a.porIP.porChave.m[chaveIP(ip)].fichas; f != ipBurst-2 {
		t.Fatalf("fichas do /64 = %v, quero %d", f, ipBurst-2)
	}
	if f := e.a.porIP.porBloco.m[blocoIP(ip)].fichas; f != blocoBurst-2 {
		t.Fatalf("fichas do /48 = %v, quero %d", f, blocoBurst-2)
	}
}

// Par conhecido no IPv6 vale para o /64 inteiro, não para o /48.
func TestLogin_ParConhecidoIPv6PorBloco64(t *testing.T) {
	e := novo(t)
	e.entraDe(t, "ana@x.com", "senha-do-admin", "2001:db8:3:1::1")
	e.esgotaTeto(t, "ana@x.com")
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:3:1:ffff::7"); err != nil {
		t.Fatalf("mesmo /64: %v", err)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "2001:db8:3:2::1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("outro /64 do mesmo /48: %v", err)
	}
}

// ipDoBloco48 devolve um IPv6 num /48 próprio para cada i (um /32 inteiro dá
// 65.536 desses).
func ipDoBloco48(i int) string {
	return "2001:db8:" + strconv.FormatInt(int64(i), 16) + "::1"
}

// ipv4N devolve um IPv4 distinto para cada i (até 65.536).
func ipv4N(i int) string {
	return "10.9." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256)
}

// Uma enxurrada de muitos /48 (um /32 inteiro) passa pelos baldes por IP, mas
// esbarra no limite global: chega ao bcrypt no máximo a rajada global, IP
// nunca visto fica barrado e, a cada globalRefill, entra mais um.
func TestLogin_EnxurradaDeMuitosBlocos48EsbarraNoGlobal(t *testing.T) {
	e := novo(t)
	chamadas := 0
	e.a.compare = func(hash, pw []byte) error {
		if string(pw) == "errada" {
			chamadas++
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return bcrypt.CompareHashAndPassword(hash, pw)
	}
	const n = 3 * globalBurst
	many := 0
	for i := 0; i < n; i++ {
		_, _, err := e.a.Login("x"+strconv.Itoa(i)+"@x.com", "errada", ipDoBloco48(i))
		switch {
		case errors.Is(err, ErrTooMany):
			many++
		case !errors.Is(err, ErrInvalid):
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if chamadas > globalBurst || many != n-chamadas {
		t.Fatalf("bcrypts = %d (máx. %d), ErrTooMany = %d", chamadas, globalBurst, many)
	}
	if n := contaFalhas(t, e); n != chamadas {
		t.Fatalf("barrado pelo limite global gravou: %d linhas para %d bcrypts", n, chamadas)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "198.51.100.7"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP nunca visto com o global vazio: %v", err)
	}
	e.now = e.now.Add(globalRefill)
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "198.51.100.7"); err != nil {
		t.Fatalf("depois de %v: %v", globalRefill, err)
	}
}

// Com o limite global vazio, o par conhecido (login certo antes, ou convite)
// continua entrando, sem gastar ficha global; o mesmo membro de IP nunca
// visto fica barrado.
func TestLogin_GlobalVazioDeixaParConhecido(t *testing.T) {
	e := novo(t)
	const casa = "2001:db8:ffff:1::1"
	e.entraDe(t, "ana@x.com", "senha-do-admin", casa)
	bia := e.aceita(t, "bia@x.com", "Bia", "senha-da-bia-123") // aceite grava ipA
	esgotaGlobal(t, e)
	for i := 0; i < 3; i++ {
		e.entraDe(t, "ana@x.com", "senha-do-admin", "2001:db8:ffff:1::99") // mesmo /64
		e.entraDe(t, bia.Email, "senha-da-bia-123", ipA)
	}
	if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", "192.0.2.77"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("IP nunca visto: %v", err)
	}
	// par conhecido não abre a porta para outro e-mail do mesmo IP
	if _, _, err := e.a.Login("ninguem@x.com", "errada", ipA); !errors.Is(err, ErrTooMany) {
		t.Fatalf("outro e-mail do IP conhecido: %v", err)
	}
}

// Com o global vazio, a recusa do par desconhecido gasta a ficha do IP (não
// devolve): sondar quais pares são conhecidos custa o mesmo que tentar uma
// senha, 10 por minuto por IP.
func TestLogin_GlobalVazioGastaFichaDoIP(t *testing.T) {
	e := novo(t)
	esgotaGlobal(t, e)
	const ip = "2001:db8:eeee:1::1"
	for i := 0; i < 2*ipBurst; i++ {
		if _, _, err := e.a.Login("x"+strconv.Itoa(i)+"@x.com", "errada", ip); !errors.Is(err, ErrTooMany) {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
	if f := e.a.porIP.porChave.m[chaveIP(ip)].fichas; f != 0 {
		t.Fatalf("fichas do /64 = %v, quero 0", f)
	}
	if f := e.a.porIP.porBloco.m[blocoIP(ip)].fichas; f != blocoBurst-ipBurst {
		t.Fatalf("fichas do /48 = %v, quero %d", f, blocoBurst-ipBurst)
	}
}

// O global esvaziando avisa no log, no máximo uma vez por minuto.
func TestLogin_GlobalVazioAvisaNoLog(t *testing.T) {
	e := novo(t)
	var avisos []string
	e.a.logf = func(format string, args ...any) { avisos = append(avisos, fmt.Sprintf(format, args...)) }
	esgotaGlobal(t, e) // a última tentativa já esbarra no global vazio
	for i := 0; i < 5; i++ {
		e.a.Login("y"+strconv.Itoa(i)+"@x.com", "errada", ipv4N(i))
	}
	if len(avisos) != 1 || !strings.Contains(avisos[0], "reset-password") {
		t.Fatalf("avisos = %q, quero um só, citando reset-password", avisos)
	}
	e.now = e.now.Add(avisoGlobalCada - time.Second)
	esgotaGlobalDe(t, e, 1000)
	if len(avisos) != 1 {
		t.Fatalf("aviso repetido antes de %v: %q", avisoGlobalCada, avisos)
	}
	e.now = e.now.Add(time.Second)
	esgotaGlobalDe(t, e, 2000)
	if len(avisos) != 2 {
		t.Fatalf("depois de %v, avisos = %d, quero 2", avisoGlobalCada, len(avisos))
	}
}

// Erro de banco depois de ocupar a vaga, mas antes do bcrypt (ao registrar a
// tentativa ou ao ler o membro), devolve as fichas do IP e a global.
func TestLogin_ErroDeBancoAntesDoBcryptDevolveFichas(t *testing.T) {
	for _, c := range []struct {
		nome, sql string
	}{
		// a leitura (LoginBlocked) passa; a gravação da tentativa falha
		{"RegisterLoginAttempt", `CREATE TRIGGER falha BEFORE INSERT ON login_failures BEGIN SELECT RAISE(ABORT, 'falha de teste'); END`},
		// nada antes do MemberByEmail lê members (global cheio, teto do e-mail longe)
		{"MemberByEmail", `ALTER TABLE members RENAME TO members_sumida`},
	} {
		t.Run(c.nome, func(t *testing.T) {
			e := novo(t)
			if _, err := e.a.St.DB.Exec(c.sql); err != nil {
				t.Fatal(err)
			}
			const ip = "2001:db8:dddd:1::1"
			_, _, err := e.a.Login("ana@x.com", "senha-do-admin", ip)
			if err == nil || errors.Is(err, ErrInvalid) || errors.Is(err, ErrTooMany) {
				t.Fatalf("queria erro de banco: %v", err)
			}
			if f := e.a.porIP.porChave.m[chaveIP(ip)].fichas; f != ipBurst {
				t.Fatalf("fichas do /64 = %v, quero %d", f, ipBurst)
			}
			if f := e.a.porIP.porBloco.m[blocoIP(ip)].fichas; f != blocoBurst {
				t.Fatalf("fichas do /48 = %v, quero %d", f, blocoBurst)
			}
			if f := e.a.global.m[chaveGlobal].fichas; f != globalBurst {
				t.Fatalf("fichas globais = %v, quero %d", f, globalBurst)
			}
		})
	}
}

// Login certo devolve a ficha global: muitos membros entrando de IPs novos
// não esgotam o limite.
func TestLogin_AcertoDevolveFichaGlobal(t *testing.T) {
	e := novo(t)
	for i := 0; i < 3*globalBurst; i++ {
		e.entraDe(t, "ana@x.com", "senha-do-admin", ipv4N(i))
	}
}

// Recusas antes do bcrypt (par bloqueado, sem vaga no semáforo) devolvem a
// ficha global.
func TestLogin_RecusaSemBcryptDevolveFichaGlobal(t *testing.T) {
	e := novo(t)
	e.a.MaxConcurrent = 1 // antes do primeiro login: o semáforo nasce nele
	e.a.BusyTimeout = time.Millisecond
	e.esgotaTeto(t, "ana@x.com")
	for i := 0; i < 2*globalBurst; i++ {
		if _, _, err := e.a.Login("ana@x.com", "senha-do-admin", ipv4N(i)); !errors.Is(err, ErrTooMany) {
			t.Fatalf("bloqueada %d: %v", i, err)
		}
	}
	entrou, solta := make(chan struct{}), make(chan struct{})
	e.a.compare = func(hash, pw []byte) error {
		if string(pw) == "segura" {
			close(entrou)
			<-solta
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return bcrypt.CompareHashAndPassword(hash, pw)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := e.a.Login("bia@x.com", "segura", "192.0.2.1")
		done <- err
	}()
	<-entrou
	for i := 0; i < 2*globalBurst; i++ {
		if _, _, err := e.a.Login("bia@x.com", "errada", ipv4N(1000+i)); !errors.Is(err, ErrBusy) {
			t.Fatalf("sem vaga %d: %v", i, err)
		}
	}
	close(solta)
	if err := <-done; !errors.Is(err, ErrInvalid) {
		t.Fatalf("login que segurava a vaga: %v", err)
	}
	// 30 bcrypts do teto + 1 do que segurava a vaga: o global ainda tem fichas
	if _, _, err := e.a.Login("ninguem@x.com", "errada", "192.0.2.200"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("IP novo depois das recusas: %v", err)
	}
}

// esgotaGlobal gasta as fichas globais com senhas erradas de /48 distintos.
func esgotaGlobal(t *testing.T, e *env) {
	t.Helper()
	for i := 0; i < globalBurst; i++ {
		if _, _, err := e.a.Login("x"+strconv.Itoa(i)+"@x.com", "errada", ipDoBloco48(i)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("atacante %d: %v", i, err)
		}
	}
	if _, _, err := e.a.Login("x@x.com", "errada", ipDoBloco48(globalBurst)); !errors.Is(err, ErrTooMany) {
		t.Fatalf("global deveria estar vazio: %v", err)
	}
}

// esgotaGlobalDe gasta as fichas globais que houver (com o relógio parado),
// a partir do /48 número base, e termina com uma tentativa barrada.
func esgotaGlobalDe(t *testing.T, e *env, base int) {
	t.Helper()
	for i := base; ; i++ {
		_, _, err := e.a.Login("z"+strconv.Itoa(i)+"@x.com", "errada", ipDoBloco48(i))
		if errors.Is(err, ErrTooMany) {
			return
		}
		if !errors.Is(err, ErrInvalid) || i > base+globalBurst {
			t.Fatalf("atacante %d: %v", i, err)
		}
	}
}
