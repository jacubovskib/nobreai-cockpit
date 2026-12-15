package store

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestCreateFirstAdminCriaAdmin(t *testing.T) {
	s := novo(t)
	if ok, err := s.HasActiveAdmin(); err != nil || ok {
		t.Fatalf("HasActiveAdmin = %v, %v; quer false", ok, err)
	}
	m, err := s.CreateFirstAdmin("Ana@X.com", "Ana", "hash", "198.51.100.1", t0)
	if err != nil {
		t.Fatal(err)
	}
	if m.Role != "admin" || m.Email != "ana@x.com" || m.PasswordHash != "hash" {
		t.Fatalf("membro = %+v", m)
	}
	if ok, _ := s.HasActiveAdmin(); !ok {
		t.Fatal("HasActiveAdmin deveria ser true")
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM user_identities WHERE member_id = ? AND provider = 'local'`, m.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("identidades locais = %d", n)
	}
	s.DB.QueryRow(`SELECT COUNT(*) FROM login_known_ips WHERE member_id = ? AND ip = ?`, m.ID, "198.51.100.1").Scan(&n)
	if n != 1 {
		t.Fatalf("IPs conhecidos = %d", n)
	}
}

func TestCreateFirstAdminNomeInvalido(t *testing.T) {
	s := novo(t)
	if _, err := s.CreateFirstAdmin("a@x.com", "  ", "hash", "", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, quer ErrInvalid", err)
	}
}

func TestCreateFirstAdminRecusaSegundo(t *testing.T) {
	s := novo(t)
	if _, err := s.CreateFirstAdmin("a@x.com", "Ana", "h", "", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstAdmin("b@x.com", "Bia", "h", "", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, quer ErrConflict", err)
	}
}

func TestCreateFirstAdminComAdminRemovido(t *testing.T) {
	s := novo(t)
	m, err := s.CreateFirstAdmin("a@x.com", "Ana", "h", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, fmtTime(t0), m.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasActiveAdmin(); ok {
		t.Fatal("removido não conta como admin ativo")
	}
	if _, err := s.CreateFirstAdmin("b@x.com", "Bia", "h", "", t0.Add(time.Hour)); err != nil {
		t.Fatalf("setup deveria reabrir: %v", err)
	}
}

func TestCreateFirstAdminConcorrente(t *testing.T) {
	s := novo(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = s.CreateFirstAdmin([]string{"a@x.com", "b@x.com"}[i], "N", "h", "", t0)
		}(i)
	}
	wg.Wait()
	ok, conf := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrConflict):
			conf++
		default:
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if ok != 1 || conf != 1 {
		t.Fatalf("sucessos=%d conflitos=%d", ok, conf)
	}
}

// E-mail de membro que já existe (removido ou comum) não é corrida perdida:
// é dado incorreto (ErrInvalid). Com admin ativo continua ErrConflict.
func TestCreateFirstAdminEmailExistente(t *testing.T) {
	s := novo(t)
	m, err := s.CreateMember("ana@x.com", "Ana", "membro", "h", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstAdmin("Ana@X.com", "Outra", "h", "", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("membro comum: err = %v, quer ErrInvalid", err)
	}
	if _, err := s.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, fmtTime(t0), m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstAdmin("ana@x.com", "Outra", "h", "", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("membro removido: err = %v, quer ErrInvalid", err)
	}
	if _, err := s.CreateFirstAdmin("novo@x.com", "Novo", "h", "", t0); err != nil {
		t.Fatalf("e-mail novo: %v", err)
	}
	if _, err := s.CreateFirstAdmin("ana@x.com", "Outra", "h", "", t0); !errors.Is(err, ErrConflict) {
		t.Fatalf("com admin ativo: err = %v, quer ErrConflict", err)
	}
}
