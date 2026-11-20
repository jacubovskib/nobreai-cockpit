// Package auth implementa login por e-mail e senha, convites e sessões por
// cookie do servidor do time (nobre-team).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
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
	failWindow     = 15 * time.Minute
	maxFailures    = 5
)

var (
	// ErrInvalid: credencial, convite ou entrada inválida (mensagem única,
	// para não revelar se o e-mail existe).
	ErrInvalid = errors.New("credenciais ou convite inválidos")
	// ErrTooMany: tentativas de login demais.
	ErrTooMany = errors.New("muitas tentativas; tente de novo em alguns minutos")
	// ErrExpired: convite vencido.
	ErrExpired = errors.New("convite expirado")
)

// Auth reúne login, convites e sessões.
type Auth struct {
	St     *store.Store
	Now    func() time.Time // relógio injetável; nil usa time.Now
	Secure bool             // cookie Secure (--public-url https)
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

func gastaTempo(pw string) {
	iniciaDummy()
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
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
// hash vai para o banco. Recusa e-mail que já é de um membro, mesmo removido.
func (a *Auth) Invite(email, role string, by int64) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if _, err := mail.ParseAddress(email); err != nil || strings.ContainsAny(email, " <>") {
		return "", ErrInvalid
	}
	if role != "admin" && role != "membro" {
		return "", ErrInvalid
	}
	if _, err := a.St.MemberByEmail(email); err == nil {
		return "", ErrInvalid
	} else if !errors.Is(err, store.ErrNotFound) {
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

// AcceptInvite consome o convite e cria o membro.
func (a *Auth) AcceptInvite(token, name, password string) (store.Member, error) {
	inv, err := a.pendente(token)
	if err != nil {
		return store.Member{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Member{}, ErrInvalid
	}
	// e-mail de membro (removido ou não) continua ocupado
	if _, err := a.St.MemberByEmail(inv.Email); err == nil {
		return store.Member{}, ErrInvalid
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Member{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return store.Member{}, err
	}
	m, err := a.St.AcceptInvite(hashToken(token), name, hash, a.now())
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrNotFound) {
		return store.Member{}, ErrInvalid
	}
	return m, err
}

// Login confere e-mail e senha e abre uma sessão de 30 dias. A tentativa é
// registrada ANTES do bcrypt, numa transação; com 5 tentativas na janela de 15
// minutos recusa com ErrTooMany sem rodar bcrypt e sem gravar (o bloqueio não se
// prolonga; termina 15 min depois da tentativa mais antiga contada). O sucesso apaga as tentativas.
func (a *Auth) Login(email, password string) (string, store.Member, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	now := a.now()
	ok, err := a.St.RegisterLoginAttempt(email, now, now.Add(-failWindow), maxFailures)
	if err != nil {
		return "", store.Member{}, err
	}
	if !ok {
		return "", store.Member{}, ErrTooMany
	}
	m, err := a.St.MemberByEmail(email)
	switch {
	case errors.Is(err, store.ErrNotFound):
		gastaTempo(password)
		return "", store.Member{}, ErrInvalid
	case err != nil:
		return "", store.Member{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(m.PasswordHash), []byte(password)) != nil || m.RemovedAt != nil {
		return "", store.Member{}, ErrInvalid
	}
	tok, err := newToken()
	if err != nil {
		return "", store.Member{}, err
	}
	if err := a.St.CompleteLogin(email, hashToken(tok), m.ID, now, now.Add(sessionTTL)); err != nil {
		return "", store.Member{}, err
	}
	return tok, m, nil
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
