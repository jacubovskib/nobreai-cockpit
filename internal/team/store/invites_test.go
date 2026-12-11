package store

import (
	"errors"
	"testing"
	"time"
)

func TestListPendingInvitesIgnoraUsadosEExpirados(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	exp := t0.Add(7 * 24 * time.Hour)
	if err := s.CreateInvite("velho@x.com", "membro", "h-velho", m.ID, t0, exp); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateInvite("novo@x.com", "admin", "h-novo", 0, t0.Add(time.Hour), exp); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateInvite("usado@x.com", "membro", "h-usado", m.ID, t0, exp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvite("h-usado", "Usado", "hash", "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateInvite("vencido@x.com", "membro", "h-vencido", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(2 * time.Hour)
	got, err := s.ListPendingInvites(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Email != "novo@x.com" || got[1].Email != "velho@x.com" {
		t.Fatalf("pendentes = %+v, quero [novo velho]", got)
	}
	if got[0].Role != "admin" || !got[0].CreatedAt.Equal(t0.Add(time.Hour)) || !got[0].ExpiresAt.Equal(exp) {
		t.Fatalf("campos = %+v", got[0])
	}
}

func TestRevokeInvite(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	exp := t0.Add(7 * 24 * time.Hour)
	for _, h := range []string{"h-a", "h-usado"} {
		if err := s.CreateInvite(h+"@x.com", "membro", h, m.ID, t0, exp); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.InviteByHash("h-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeInvite(a.ID, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteByHash("h-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revogado: err = %v, quero ErrNotFound", err)
	}
	if err := s.RevokeInvite(a.ID, t0.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revogar de novo: err = %v", err)
	}
	if _, err := s.AcceptInvite("h-usado", "U", "hash", "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	u, _ := s.InviteByHash("h-usado")
	if err := s.RevokeInvite(u.ID, t0.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("usado: err = %v, quero ErrNotFound", err)
	}
	if err := s.CreateInvite("exp@x.com", "membro", "h-exp", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	e, _ := s.InviteByHash("h-exp")
	if err := s.RevokeInvite(e.ID, t0.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expirado: err = %v, quero ErrNotFound", err)
	}
}

func TestRevokeInvitePreservaOsOutros(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	exp := t0.Add(7 * 24 * time.Hour)
	for _, h := range []string{"h-a", "h-b"} {
		if err := s.CreateInvite(h+"@x.com", "membro", h, m.ID, t0, exp); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.InviteByHash("h-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeInvite(a.ID, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteByHash("h-b"); err != nil {
		t.Fatalf("o outro convite deveria continuar valendo: %v", err)
	}
}
