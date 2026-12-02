package store

import (
	"errors"
	"testing"
	"time"
)

func TestDeviceCode_Fluxo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if err := s.StartDeviceCode("dh1", "BCDF-GHJK", "notebook", t0, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	name, err := s.DeviceCodeInfo("bcdf-ghjk", t0.Add(time.Minute))
	if err != nil || name != "notebook" {
		t.Fatalf("info = %q %v", name, err)
	}
	if _, _, err := s.ExchangeDeviceCode("dh1", "th1", t0.Add(time.Minute)); !errors.Is(err, ErrPending) {
		t.Fatalf("exchange pendente = %v", err)
	}
	if err := s.ApproveDeviceCode("BCDF-GHJK", m.ID, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveDeviceCode("BCDF-GHJK", m.ID, t0.Add(2*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("segundo approve = %v", err)
	}
	d, mem, err := s.ExchangeDeviceCode("dh1", "th1", t0.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if d.MemberID != m.ID || d.MemberName != "Ana" || d.Name != "notebook" || d.ID == 0 || mem.ID != m.ID {
		t.Fatalf("device = %+v member = %+v", d, mem)
	}
	if _, _, err := s.ExchangeDeviceCode("dh1", "th2", t0.Add(4*time.Minute)); !errors.Is(err, ErrGone) {
		t.Fatalf("segundo exchange = %v", err)
	}
	if _, _, err := s.ExchangeDeviceCode("nenhum", "th3", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hash desconhecido = %v", err)
	}
	if _, err := s.DeviceCodeInfo("BCDF-GHJK", t0.Add(4*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("info de código já aprovado = %v", err)
	}
	if err := s.StartDeviceCode("dh2", "curto", "x", t0, t0.Add(time.Minute)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("código malformado = %v", err)
	}
}

func TestDeviceCode_Vence(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if err := s.StartDeviceCode("dh1", "BCDF-GHJK", "n", t0, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ExchangeDeviceCode("dh1", "th1", t0.Add(11*time.Minute)); !errors.Is(err, ErrGone) {
		t.Fatalf("exchange vencido = %v", err)
	}
	if err := s.ApproveDeviceCode("BCDF-GHJK", m.ID, t0.Add(11*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("approve vencido = %v", err)
	}
	if _, err := s.DeviceCodeInfo("BCDF-GHJK", t0.Add(11*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("info vencido = %v", err)
	}
}

func TestDeviceCode_LimitePendentes(t *testing.T) {
	s := novo(t)
	const letras = "BCDFGHJKLMNPQRSTVWXZ"
	codigo := func(i int) string {
		return string([]byte{letras[i/400%20], letras[i/20%20], letras[i%20], 'B'}) + "-BBBB"
	}
	for i := 0; i < 50; i++ {
		if err := s.StartDeviceCode("h"+codigo(i), codigo(i), "n", t0, t0.Add(10*time.Minute)); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	if err := s.StartDeviceCode("hx", codigo(60), "n", t0.Add(time.Minute), t0.Add(11*time.Minute)); !errors.Is(err, ErrConflict) {
		t.Fatalf("51º = %v", err)
	}
	// Depois de vencerem, aceita (e os vencidos são apagados).
	if err := s.StartDeviceCode("hx", codigo(60), "n", t0.Add(11*time.Minute), t0.Add(21*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM device_codes`).Scan(&n)
	if n != 1 {
		t.Fatalf("restaram %d códigos", n)
	}
}

// codigoDe devolve um user_code derivado do último caractere do hash (10 códigos).
func codigoDe(hash string) string {
	return "BCDF-GHJ" + string("KLMNPQRSTV"[hash[len(hash)-1]%10])
}

func aprovado(t *testing.T, s *Store, m Member, tokenHash string) Device {
	t.Helper()
	// código distinto por token (o último caractere do hash é um dígito)
	uc, dh := codigoDe(tokenHash), "dh-"+tokenHash
	if err := s.StartDeviceCode(dh, uc, "notebook", t0, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveDeviceCode(uc, m.ID, t0); err != nil {
		t.Fatal(err)
	}
	d, _, err := s.ExchangeDeviceCode(dh, tokenHash, t0)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDeviceByToken_RevogadoERemovido(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	d := aprovado(t, s, m, "tk1")
	if _, _, err := s.DeviceByToken("tk1", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeDevice(d.ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DeviceByToken("tk1", t0.Add(2*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revogado = %v", err)
	}
	if err := s.RevokeDevice(999, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revogar inexistente = %v", err)
	}
	// RemoveMember revoga todos os dispositivos do membro.
	outro, _ := s.CreateMember("beto@x.com", "Beto", "membro", "h", t0)
	d2 := aprovado(t, s, outro, "tk2")
	if err := s.RemoveMember(outro.ID, m.ID, "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DeviceByToken("tk2", t0.Add(2*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("membro removido = %v", err)
	}
	var rev *string
	s.DB.QueryRow(`SELECT revoked_at FROM devices WHERE id = ?`, d2.ID).Scan(&rev)
	if rev == nil {
		t.Fatal("RemoveMember não revogou o dispositivo")
	}
	if _, _, err := s.DeviceByToken("desconhecido", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token desconhecido = %v", err)
	}
}

func TestDeviceByToken_GravaUltimaNoticia(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	aprovado(t, s, m, "tk1")
	at := t0.Add(5 * time.Minute)
	d, mem, err := s.DeviceByToken("tk1", at)
	if err != nil || mem.ID != m.ID {
		t.Fatal(err)
	}
	if d.LastSeenAt == nil || !d.LastSeenAt.Equal(at) {
		t.Fatalf("last_seen devolvido = %v", d.LastSeenAt)
	}
	list, err := s.ListDevices()
	if err != nil || len(list) != 1 || list[0].LastSeenAt == nil || !list[0].LastSeenAt.Equal(at) || list[0].MemberName != "Ana" {
		t.Fatalf("lista = %+v %v", list, err)
	}
}
