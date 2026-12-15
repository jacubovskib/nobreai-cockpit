// Package auth implementa login por e-mail e senha, convites e sessões por
// cookie do servidor do time (nobre-team).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// CookieName é o nome do cookie de sessão.
const CookieName = "nobre_team_session"

// bcryptCost é variável só para os testes baixarem o custo; em produção é 12.
var bcryptCost = 12

const (
	minPasswordLen = 10
	inviteTTL      = 7 * 24 * time.Hour
	sessionTTL     = 30 * 24 * time.Hour
	resetTTL       = 24 * time.Hour
	failWindow     = 15 * time.Minute
	maxFailuresIP  = 5  // por (e-mail, IP do cliente) na janela
	maxFailuresAll = 30 // por e-mail, somando todos os IPs, na janela
	maxEmailLen    = 254

	// Padrões do semáforo de bcrypt do login.
	defaultMaxConcurrent = 4
	defaultBusyTimeout   = 3 * time.Second
)

var (
	// ErrInvalid: credencial, convite ou entrada inválida (mensagem única,
	// para não revelar se o e-mail existe).
	ErrInvalid = errors.New("credenciais ou convite inválidos")
	// ErrTooMany: tentativas de login demais.
	ErrTooMany = errors.New("muitas tentativas; tente de novo em alguns minutos")
	// ErrExpired: convite ou link de redefinição vencido.
	ErrExpired = errors.New("convite expirado")
	// ErrBusy: bcrypts simultâneos demais; o login esperou e desistiu.
	ErrBusy = errors.New("servidor ocupado, tente de novo")
)

// Auth reúne login, convites e sessões.
type Auth struct {
	St     *store.Store
	Now    func() time.Time // relógio injetável; nil usa time.Now
	Secure bool             // cookie Secure (--public-url https)

	// MaxConcurrent limita os logins que rodam bcrypt ao mesmo tempo (0 = 4);
	// BusyTimeout é quanto um login espera por uma vaga antes de ErrBusy (0 = 3 s).
	MaxConcurrent int
	BusyTimeout   time.Duration

	compare func(hash, pw []byte) error // nil usa bcrypt; os testes trocam
	semOnce sync.Once
	sem     chan struct{}
	porIP   limiteIP // limite por IP do cliente (limiteip.go)
	global  baldes   // limite de todas as origens, chave chaveGlobal (limiteip.go)

	logf      func(format string, args ...any) // nil usa log.Printf; os testes trocam
	avisoMu   sync.Mutex
	avisadoEm time.Time // último aviso de global vazio no log

	// Limite por IP do início do login de dispositivo, no mesmo esquema de
	// baldes do login, mas com as regras de regraInicioDispositivo.
	porIPDispositivo limiteIP

	// Primeiro admin (setup.go): token de boot só em memória e limite por IP.
	setupMu     sync.Mutex
	setupHash   string // SHA-256 (hex) do token vigente; "" = nenhum
	setupExpira time.Time
	porIPSetup  limiteIP
}

// Início do login de dispositivo: 10 pedidos por IP a cada 10 min (uma ficha
// por minuto); no IPv6, 40 por /48 (uma a cada 15 s).
var (
	regraInicioDispositivo      = regra{10, time.Minute}
	regraInicioDispositivoBloco = regra{40, 15 * time.Second}
)

// PermiteInicioDispositivo gasta uma ficha do limite por IP do início do login
// de dispositivo; false se o IP estourou (ip como vem de api.ClientIP).
func (a *Auth) PermiteInicioDispositivo(ip string) bool {
	return a.porIPDispositivo.tiraCom(regraInicioDispositivo, regraInicioDispositivoBloco, ip, a.now())
}

// avisaGlobalVazio registra no log que o limite global de logins esvaziou, no
// máximo uma vez por avisoGlobalCada.
func (a *Auth) avisaGlobalVazio(now time.Time) {
	a.avisoMu.Lock()
	if !a.avisadoEm.IsZero() && now.Sub(a.avisadoEm) < avisoGlobalCada {
		a.avisoMu.Unlock()
		return
	}
	a.avisadoEm = now
	a.avisoMu.Unlock()
	logf := a.logf
	if logf == nil {
		logf = log.Printf
	}
	logf("aviso: limite global de logins esgotado (muitas tentativas somando todas as origens); "+
		"até recarregar só entra quem já entrou do mesmo IP (rajada de %d, %v por ficha). "+
		"Quem ficar barrado pode entrar por um link de nobre-team reset-password", globalBurst, globalRefill)
}

// vaga ocupa uma vaga do semáforo de bcrypt; devolve a função que a libera.
func (a *Auth) vaga() (func(), error) {
	a.semOnce.Do(func() {
		n := a.MaxConcurrent
		if n <= 0 {
			n = defaultMaxConcurrent
		}
		a.sem = make(chan struct{}, n)
	})
	espera := a.BusyTimeout
	if espera <= 0 {
		espera = defaultBusyTimeout
	}
	t := time.NewTimer(espera)
	defer t.Stop()
	select {
	case a.sem <- struct{}{}:
		return func() { <-a.sem }, nil
	case <-t.C:
		return nil, ErrBusy
	}
}

// SetCompareForTest troca a conferência de senha (bcrypt); só para testes de
// outros pacotes.
func (a *Auth) SetCompareForTest(f func(hash, pw []byte) error) { a.compare = f }

func (a *Auth) confere(hash []byte, pw string) error {
	if a.compare != nil {
		return a.compare(hash, []byte(pw))
	}
	return bcrypt.CompareHashAndPassword(hash, []byte(pw))
}

func (a *Auth) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// ErrWeakPassword: senha curta demais ou longa demais; o texto do erro é a
// mensagem em português para mostrar ao usuário (errors.Is(err, ErrWeakPassword)).
var ErrWeakPassword = errors.New("senha inválida")

type weakPassword string

func (w weakPassword) Error() string        { return string(w) }
func (w weakPassword) Is(target error) bool { return target == ErrWeakPassword }

// SetCostForTest baixa o custo do bcrypt; só para testes de outros pacotes.
// Chame antes de criar o Auth (o hash fantasma usa o custo vigente).
func SetCostForTest(cost int) { bcryptCost = cost }

// OpenSession abre uma sessão de 30 dias para um membro já autenticado
// (por exemplo, recém-criado por convite), sem passar por senha nem limite de login.
func (a *Auth) OpenSession(m store.Member) (string, error) {
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	now := a.now()
	if err := a.St.CreateSession(hashToken(tok), m.ID, now, now.Add(sessionTTL)); err != nil {
		return "", err
	}
	return tok, nil
}

// HashPassword gera o hash bcrypt (custo 12); exige ao menos 10 caracteres.
func HashPassword(pw string) (string, error) {
	if utf8.RuneCountInString(pw) < minPasswordLen {
		return "", weakPassword("a senha precisa de ao menos 10 caracteres")
	}
	if len(pw) > 72 { // limite do bcrypt
		return "", weakPassword("a senha pode ter no máximo 72 bytes")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

// dummyHash serve para gastar o mesmo tempo de bcrypt quando o e-mail não existe.
var (
	dummyOnce sync.Once
	dummyHash []byte
)

func iniciaDummy() {
	dummyOnce.Do(func() { dummyHash, _ = bcrypt.GenerateFromPassword([]byte("senha-fantasma"), bcryptCost) })
}

func (a *Auth) gastaTempo(pw string) {
	iniciaDummy()
	_ = a.confere(dummyHash, pw)
}

// emailPlausivel barra, antes de gravar qualquer coisa, o que não pode ser
// e-mail de membro: longo demais, sem "@" ou com espaço.
func emailPlausivel(email string) bool {
	return len(email) <= maxEmailLen && strings.Contains(email, "@") && strings.IndexFunc(email, unicode.IsSpace) < 0
}

// NewAuth monta o Auth e já calcula o hash fantasma, para que o primeiro
// e-mail desconhecido não demore mais que os outros. A struct literal
// continua utilizável (o hash é calculado sob demanda nesse caso).
func NewAuth(st *store.Store, now func() time.Time, secure bool) *Auth {
	iniciaDummy()
	return &Auth{St: st, Now: now, Secure: secure}
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// Invite cria um convite (7 dias, uso único) e devolve o token em claro; só o
// hash vai para o banco. Recusa e-mail de membro ativo; o de membro removido
// pode ser convidado de novo, e o aceite o reativa.
func (a *Auth) Invite(email, role string, by int64) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if _, err := mail.ParseAddress(email); err != nil || strings.ContainsAny(email, " <>") {
		return "", ErrInvalid
	}
	if role != "admin" && role != "membro" {
		return "", ErrInvalid
	}
	if m, err := a.St.MemberByEmail(email); err == nil && m.RemovedAt == nil {
		return "", ErrInvalid
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	now := a.now()
	if err := a.St.CreateInvite(email, role, hashToken(tok), by, now, now.Add(inviteTTL)); err != nil {
		return "", err
	}
	return tok, nil
}

// pendente valida um convite: existe, não foi usado, não venceu.
func (a *Auth) pendente(token string) (store.Invite, error) {
	inv, err := a.St.InviteByHash(hashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return store.Invite{}, ErrInvalid
	}
	if err != nil {
		return store.Invite{}, err
	}
	if inv.UsedAt != nil {
		return store.Invite{}, ErrInvalid
	}
	if !inv.ExpiresAt.After(a.now()) {
		return store.Invite{}, ErrExpired
	}
	return inv, nil
}

// InviteInfo devolve e-mail e papel de um convite válido, para a tela de aceite.
func (a *Auth) InviteInfo(token string) (email, role string, err error) {
	inv, err := a.pendente(token)
	if err != nil {
		return "", "", err
	}
	return inv.Email, inv.Role, nil
}

// AcceptInvite consome o convite e cria o membro; se o e-mail é de um membro
// removido, reativa esse membro (mesmo id e histórico). ip é o IP do cliente
// (api.ClientIP): vira par conhecido, para o teto por e-mail não barrar o
// primeiro login dele.
func (a *Auth) AcceptInvite(token, name, password, ip string) (store.Member, error) {
	inv, err := a.pendente(token)
	if err != nil {
		return store.Member{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Member{}, ErrInvalid
	}
	// e-mail de membro ativo continua ocupado
	if m, err := a.St.MemberByEmail(inv.Email); err == nil && m.RemovedAt == nil {
		return store.Member{}, ErrInvalid
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Member{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return store.Member{}, err
	}
	m, err := a.St.AcceptInvite(hashToken(token), name, hash, chaveIP(ip), a.now())
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrNotFound) {
		return store.Member{}, ErrInvalid
	}
	return m, err
}

// Login confere e-mail e senha e abre uma sessão de 30 dias. ip é o IP do
// cliente (veja api.ClientIP); nos limites vale chaveIP (IPv6 por /64).
//
// Ordem, do mais barato ao mais caro, para que nada chegue ao bcrypt sem passar
// pelos limites: e-mail implausível → ErrInvalid sem gravar nada; balde do IP
// (ou, no IPv6, do /48) vazio → ErrTooMany (limiteip.go); balde global vazio
// e par (e-mail, ip) não conhecido → ErrTooMany, sem devolver a ficha do IP
// (o par conhecido passa sem ficha global); par já bloqueado (consulta só de leitura) → ErrTooMany. Só
// então o login ocupa uma vaga do semáforo de bcrypt (sem vaga a tempo →
// ErrBusy, sem gravar), registra a
// tentativa (a decisão que vale, em transação) e roda bcrypt. Toda recusa sem
// bcrypt devolve as fichas. Assim as linhas de login_failures crescem
// no máximo no ritmo do bcrypt. Com 5 tentativas do par (e-mail, ip) ou 30 do
// e-mail na janela de 15 minutos recusa com ErrTooMany sem rodar bcrypt e sem
// gravar (o bloqueio não se prolonga); o teto de 30 não vale para IP de onde o
// membro já entrou (par conhecido). O sucesso apaga as tentativas do par e
// devolve as fichas dos baldes.
func (a *Auth) Login(email, password, ip string) (string, store.Member, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !emailPlausivel(email) {
		return "", store.Member{}, ErrInvalid
	}
	chave := chaveIP(ip)
	now := a.now()
	if !a.porIP.tira(ip, now) {
		return "", store.Member{}, ErrTooMany
	}
	// global diz se este login gastou ficha global (o par conhecido com o
	// global vazio passa sem gastar); devolve repõe só o que foi gasto.
	global := a.global.tira(regraGlobal, chaveGlobal, now)
	devolve := func(now time.Time) {
		a.porIP.devolve(ip, now)
		if global {
			a.global.devolve(regraGlobal, chaveGlobal, now)
		}
	}
	if !global {
		a.avisaGlobalVazio(now)
		conhecido, err := a.St.LoginKnownIP(email, chave, now)
		if err != nil {
			devolve(now) // não rodou bcrypt
			return "", store.Member{}, err
		}
		if !conhecido {
			// A ficha do IP fica gasta: sem isso, sondar quais pares (e-mail,
			// IP) são conhecidos sairia de graça com o global vazio.
			return "", store.Member{}, ErrTooMany
		}
	}
	since := now.Add(-failWindow)
	bloq, err := a.St.LoginBlocked(email, chave, now, since, maxFailuresIP, maxFailuresAll)
	if err != nil || bloq {
		devolve(now) // não rodou bcrypt
		if err == nil {
			err = ErrTooMany
		}
		return "", store.Member{}, err
	}
	libera, err := a.vaga()
	if err != nil {
		devolve(now) // não rodou bcrypt
		return "", store.Member{}, err
	}
	defer libera()
	now = a.now()
	ok, err := a.St.RegisterLoginAttempt(email, chave, now, now.Add(-failWindow), maxFailuresIP, maxFailuresAll)
	if err != nil {
		devolve(now) // não rodou bcrypt
		return "", store.Member{}, err
	}
	if !ok {
		devolve(now)
		return "", store.Member{}, ErrTooMany
	}
	m, err := a.St.MemberByEmail(email)
	switch {
	case errors.Is(err, store.ErrNotFound):
		a.gastaTempo(password)
		return "", store.Member{}, ErrInvalid
	case err != nil:
		devolve(now) // não rodou bcrypt
		return "", store.Member{}, err
	}
	if m.PasswordHash == "" {
		// Membro sem senha (só SSO): gasta o mesmo tempo de bcrypt do e-mail
		// inexistente, para o tempo de resposta não revelar quem existe.
		a.gastaTempo(password)
		return "", store.Member{}, ErrInvalid
	}
	if a.confere([]byte(m.PasswordHash), password) != nil || m.RemovedAt != nil {
		return "", store.Member{}, ErrInvalid
	}
	tok, err := newToken()
	if err != nil {
		return "", store.Member{}, err
	}
	if err := a.St.CompleteLogin(email, chave, hashToken(tok), m.ID, now, now.Add(sessionTTL)); err != nil {
		return "", store.Member{}, err
	}
	devolve(now)
	return tok, m, nil
}

// CreatePasswordReset cria um link de redefinição de senha (24 h, uso único)
// para um membro ativo e devolve o token em claro; só o hash vai para o banco.
// E-mail inexistente ou de membro removido → ErrInvalid.
func (a *Auth) CreatePasswordReset(email string) (string, error) {
	m, err := a.St.MemberByEmail(email)
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrInvalid
	}
	if err != nil {
		return "", err
	}
	if m.RemovedAt != nil {
		return "", ErrInvalid
	}
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	now := a.now()
	err = a.St.CreatePasswordReset(hashToken(tok), m.ID, now, now.Add(resetTTL))
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrInvalid
	}
	if err != nil {
		return "", err
	}
	return tok, nil
}

// ResetInfo devolve o membro de um link de redefinição válido: existe, não foi
// usado, não venceu (senão ErrExpired) e o membro não foi removido.
func (a *Auth) ResetInfo(token string) (store.Member, error) {
	r, err := a.St.PasswordResetByHash(hashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return store.Member{}, ErrInvalid
	}
	if err != nil {
		return store.Member{}, err
	}
	if r.UsedAt != nil {
		return store.Member{}, ErrInvalid
	}
	if !r.ExpiresAt.After(a.now()) {
		return store.Member{}, ErrExpired
	}
	m, err := a.St.MemberByID(r.MemberID)
	if err != nil {
		return store.Member{}, err
	}
	if m.RemovedAt != nil {
		return store.Member{}, ErrInvalid
	}
	return m, nil
}

// ResetPassword troca a senha pelo link de redefinição (mesmas regras de senha
// do convite), derruba todas as sessões do membro e abre uma nova, que devolve.
// Os IPs conhecidos do membro são trocados pelo ip de quem usou o link.
func (a *Auth) ResetPassword(token, password, ip string) (string, store.Member, error) {
	if _, err := a.ResetInfo(token); err != nil {
		return "", store.Member{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", store.Member{}, err
	}
	sess, err := newToken()
	if err != nil {
		return "", store.Member{}, err
	}
	now := a.now()
	m, err := a.St.ResetPassword(hashToken(token), hash, hashToken(sess), chaveIP(ip), now, now.Add(sessionTTL))
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrNotFound) {
		return "", store.Member{}, ErrInvalid
	}
	if err != nil {
		return "", store.Member{}, err
	}
	return sess, m, nil
}

// Logout encerra a sessão.
func (a *Auth) Logout(sessionToken string) error {
	return a.St.DeleteSession(hashToken(sessionToken))
}

// Member lê o cookie e devolve o membro logado. Sessão inexistente, vencida
// ou de membro removido → false.
func (a *Auth) Member(r *http.Request) (store.Member, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return store.Member{}, false
	}
	m, err := a.St.SessionMember(hashToken(c.Value), a.now())
	if err != nil {
		return store.Member{}, false
	}
	return m, true
}

// SetCookie grava o cookie de sessão (HttpOnly, SameSite=Lax, 30 dias).
func (a *Auth) SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/",
		MaxAge:   int(sessionTTL / time.Second),
		Expires:  a.now().Add(sessionTTL),
		HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// ClearCookie apaga o cookie de sessão no navegador.
func (a *Auth) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode,
	})
}
