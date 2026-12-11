package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// setupTTL é a validade do token de boot do primeiro admin.
const setupTTL = 30 * time.Minute

// Limite por IP do CompleteSetup: 5 tentativas erradas a cada 10 min (uma
// ficha a cada 2 min); no IPv6, 20 por /48. A ficha só é devolvida no
// sucesso (e quando o operador erra só a senha ou o nome, com o token certo).
var (
	regraSetup      = regra{5, 2 * time.Minute}
	regraSetupBloco = regra{20, 30 * time.Second}
)

func (a *Auth) devolveSetup(ip string) {
	now := a.now()
	a.porIPSetup.porChave.devolve(regraSetup, chaveIP(ip), now)
	if b := blocoIP(ip); b != "" {
		a.porIPSetup.porBloco.devolve(regraSetupBloco, b, now)
	}
}

// newToken256 gera 256 bits aleatórios em hex (64 caracteres).
func newToken256() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// SetupOpen diz se o servidor ainda não tem admin ativo (setup aberto).
func (a *Auth) SetupOpen() (bool, error) {
	tem, err := a.St.HasActiveAdmin()
	return !tem, err
}

// StartSetup gera o token de boot do primeiro admin (256 bits, hex), válido
// por setupTTL, e o substitui se já havia um. Só o hash SHA-256 fica na
// memória; o token nunca vai a arquivo ou banco. Devolve "" se já há admin
// ativo.
func (a *Auth) StartSetup() (string, error) {
	aberto, err := a.SetupOpen()
	if err != nil || !aberto {
		return "", err
	}
	tok, err := newToken256()
	if err != nil {
		return "", err
	}
	a.setupMu.Lock()
	a.setupHash = hashToken(tok)
	a.setupExpira = a.now().Add(setupTTL)
	a.setupMu.Unlock()
	return tok, nil
}

// CompleteSetup cria o primeiro admin com o token de boot. Token errado ou
// inexistente, setup fechado, e-mail implausível, nome vazio e corrida perdida
// → ErrInvalid; token vencido → ErrExpired; IP estourado → ErrTooMany; senha
// fraca → ErrWeakPassword (sem consumir o token nem gastar ficha, para o
// operador corrigir e reenviar). O token só é consumido no sucesso.
func (a *Auth) CompleteSetup(token, name, email, password, ip string) (store.Member, error) {
	if aberto, err := a.SetupOpen(); err != nil {
		return store.Member{}, err
	} else if !aberto {
		return store.Member{}, ErrInvalid
	}
	now := a.now()
	if !a.porIPSetup.tiraCom(regraSetup, regraSetupBloco, ip, now) {
		return store.Member{}, ErrTooMany
	}
	hash := hashToken(token)
	a.setupMu.Lock()
	igual := a.setupHash != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(a.setupHash)) == 1
	vencido := igual && now.After(a.setupExpira)
	a.setupMu.Unlock()
	if !igual {
		return store.Member{}, ErrInvalid
	}
	if vencido {
		return store.Member{}, ErrExpired
	}
	// Token certo: erros de preenchimento não gastam ficha.
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	if name == "" || !emailPlausivel(email) {
		a.devolveSetup(ip)
		return store.Member{}, ErrInvalid
	}
	h, err := HashPassword(password)
	if err != nil {
		a.devolveSetup(ip)
		return store.Member{}, err
	}
	m, err := a.St.CreateFirstAdmin(email, name, h, ip, now)
	switch {
	case errors.Is(err, store.ErrConflict):
		return store.Member{}, ErrInvalid // outro admin nasceu antes
	case errors.Is(err, store.ErrInvalid):
		a.devolveSetup(ip)
		return store.Member{}, ErrInvalid
	case err != nil:
		a.devolveSetup(ip)
		return store.Member{}, err
	}
	a.setupMu.Lock()
	if a.setupHash == hash {
		a.setupHash = ""
	}
	a.setupMu.Unlock()
	a.devolveSetup(ip)
	return m, nil
}
