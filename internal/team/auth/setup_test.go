package auth

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// novoSemAdmin é um Auth sobre um banco sem nenhum membro.
func novoSemAdmin(t *testing.T) *env {
	t.Helper()
	e := novo(t)
	if _, err := e.a.St.DB.Exec(`UPDATE members SET removed_at = ?`, t0.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSetupSucesso(t *testing.T) {
	e := novoSemAdmin(t)
	if ok, err := e.a.SetupOpen(); err != nil || !ok {
		t.Fatalf("SetupOpen = %v, %v", ok, err)
	}
	tok, err := e.a.StartSetup()
	if err != nil || len(tok) != 64 {
		t.Fatalf("token = %q, %v", tok, err)
	}
	m, err := e.a.CompleteSetup(tok, "Bia", "Bia@X.com", "senha-bem-longa", ipA)
	if err != nil {
		t.Fatal(err)
	}
	if m.Role != "admin" || m.Email != "bia@x.com" {
		t.Fatalf("membro = %+v", m)
	}
	if _, err := e.a.CompleteSetup(tok, "Cia", "cia@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("segundo uso: %v, quer ErrInvalid", err)
	}
	if _, _, err := e.a.Login("bia@x.com", "senha-bem-longa", ipA); err != nil {
		t.Fatalf("login do primeiro admin: %v", err)
	}
}

func TestSetupTokenErrado(t *testing.T) {
	e := novoSemAdmin(t)
	_, errSem := e.a.CompleteSetup("qualquer", "Bia", "b@x.com", "senha-bem-longa", ipA)
	if !errors.Is(errSem, ErrInvalid) {
		t.Fatalf("sem StartSetup: %v", errSem)
	}
	if _, err := e.a.StartSetup(); err != nil {
		t.Fatal(err)
	}
	_, err := e.a.CompleteSetup("errado", "Bia", "b@x.com", "senha-bem-longa", ipA)
	if !errors.Is(err, ErrInvalid) || err.Error() != errSem.Error() {
		t.Fatalf("token errado: %v, quer o mesmo erro do inexistente (%v)", err, errSem)
	}
}

func TestSetupExpirado(t *testing.T) {
	e := novoSemAdmin(t)
	tok, _ := e.a.StartSetup()
	e.now = e.now.Add(31 * time.Minute)
	if _, err := e.a.CompleteSetup(tok, "Bia", "b@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrExpired) {
		t.Fatalf("err = %v, quer ErrExpired", err)
	}
}

func TestSetupSenhaFracaNaoQueimaToken(t *testing.T) {
	e := novoSemAdmin(t)
	tok, _ := e.a.StartSetup()
	for i := 0; i < 8; i++ { // não gasta ficha do IP
		if _, err := e.a.CompleteSetup(tok, "Bia", "b@x.com", "curta", ipA); !errors.Is(err, ErrWeakPassword) {
			t.Fatalf("err = %v, quer ErrWeakPassword", err)
		}
	}
	if _, err := e.a.CompleteSetup(tok, "Bia", "b@x.com", "senha-bem-longa", ipA); err != nil {
		t.Fatalf("mesmo token deveria funcionar: %v", err)
	}
}

func TestSetupLimitaTentativas(t *testing.T) {
	e := novoSemAdmin(t)
	if _, err := e.a.StartSetup(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := e.a.CompleteSetup("errado", "Bia", "b@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("tentativa %d: %v", i+1, err)
		}
	}
	if _, err := e.a.CompleteSetup("errado", "Bia", "b@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrTooMany) {
		t.Fatalf("6ª: %v, quer ErrTooMany", err)
	}
}

func TestSetupFechadoComAdmin(t *testing.T) {
	e := novo(t) // já tem admin ativo
	if ok, _ := e.a.SetupOpen(); ok {
		t.Fatal("SetupOpen deveria ser false")
	}
	tok, err := e.a.StartSetup()
	if err != nil || tok != "" {
		t.Fatalf("StartSetup = %q, %v", tok, err)
	}
	if _, err := e.a.CompleteSetup("x", "Bia", "b@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, quer ErrInvalid", err)
	}
}

func TestSetupCorridaPerdida(t *testing.T) {
	e := novoSemAdmin(t)
	tok, _ := e.a.StartSetup()
	h, _ := HashPassword("outra-senha-longa")
	if _, err := e.a.St.CreateFirstAdmin("z@x.com", "Zed", h, "", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.CompleteSetup(tok, "Bia", "b@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, quer ErrInvalid", err)
	}
}

func TestLoginSemSenhaRecusa(t *testing.T) {
	e := novo(t)
	if _, err := e.a.St.DB.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES ('sso@x.com','Sso','membro',NULL,?)`, t0.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	chamadas := 0
	e.a.compare = func(hash, pw []byte) error {
		chamadas++
		if len(hash) == 0 { // bcrypt devolveria na hora: oráculo de tempo
			t.Error("conferência com hash vazio; deveria usar o hash fantasma (gastaTempo)")
		}
		return bcrypt.ErrMismatchedHashAndPassword
	}
	_, _, err := e.a.Login("sso@x.com", "qualquer-senha-aqui", ipA)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, quer ErrInvalid", err)
	}
	if chamadas != 1 {
		t.Fatalf("conferências = %d, quer 1 (gastaTempo, igual ao e-mail inexistente)", chamadas)
	}
	chamadas = 0
	_, _, err2 := e.a.Login("naoexiste@x.com", "qualquer-senha-aqui", ipA)
	if err2 == nil || err.Error() != err2.Error() || chamadas != 1 {
		t.Fatalf("inexistente: err=%v chamadas=%d", err2, chamadas)
	}
}

// E-mail que já pertence a um membro (aqui, removido) é dado incorreto, não
// corrida perdida: devolve a ficha do IP e o token segue valendo.
func TestSetupEmailExistenteDevolveFicha(t *testing.T) {
	e := novoSemAdmin(t) // ana@x.com existe, removida
	tok, _ := e.a.StartSetup()
	for i := 0; i < 8; i++ {
		if _, err := e.a.CompleteSetup(tok, "Bia", "ana@x.com", "senha-bem-longa", ipA); !errors.Is(err, ErrInvalid) {
			t.Fatalf("tentativa %d: %v, quer ErrInvalid", i+1, err)
		}
	}
	if _, err := e.a.CompleteSetup(tok, "Bia", "bia@x.com", "senha-bem-longa", ipA); err != nil {
		t.Fatalf("token deveria seguir válido: %v", err)
	}
}
