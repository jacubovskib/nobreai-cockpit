package store

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func contaLinhas(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRemoveMember_GravaMudancaEAnulaConvites(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	b, _ := s.CreateMember("bia@x.com", "Bia", "admin", "h", t0)
	c1, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", AssigneeID: &b.ID}, m.ID, "web", t0)
	c2, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "B", AssigneeID: &b.ID}, m.ID, "web", t0)
	livre, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "C"}, m.ID, "web", t0)
	exp := t0.Add(7 * 24 * time.Hour)
	// convite criado por Bia, convite para o e-mail dela, convite de outro admin
	for _, inv := range []struct {
		email, hash string
		by          int64
	}{{"novo@x.com", "h-bia", b.ID}, {"bia@x.com", "h-para-bia", m.ID}, {"outro@x.com", "h-ana", m.ID}} {
		if err := s.CreateInvite(inv.email, "admin", inv.hash, inv.by, t0, exp); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreatePasswordReset("r-bia", b.ID, t0, t0.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	if err := s.RemoveMember(b.ID, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Card{c1, c2} {
		ch, _ := s.Changes(c.ID)
		if len(ch) != 1 || ch[0].Field != "assignee_id" || ch[0].Old != itoa(b.ID) || ch[0].New != "" ||
			ch[0].MemberID != m.ID || ch[0].Origin != "web" || !ch[0].At.Equal(at) {
			t.Fatalf("mudanças de %s = %+v", c.Key, ch)
		}
	}
	if ch, _ := s.Changes(livre.ID); len(ch) != 0 {
		t.Fatalf("card sem responsável ganhou mudança: %+v", ch)
	}
	for hash, vencido := range map[string]bool{"h-bia": true, "h-para-bia": true, "h-ana": false} {
		inv, err := s.InviteByHash(hash)
		if err != nil {
			t.Fatal(err)
		}
		if got := !inv.ExpiresAt.After(at); got != vencido {
			t.Fatalf("convite %s vencido = %v, quero %v", hash, got, vencido)
		}
	}
	if r, _ := s.PasswordResetByHash("r-bia"); r.ExpiresAt.After(at) {
		t.Fatalf("link de redefinição continua valendo: %+v", r)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestRegisterLoginAttempt_PorIPETeto(t *testing.T) {
	s := novo(t)
	since := t0.Add(-15 * time.Minute)
	for i := 0; i < 5; i++ {
		if ok, err := s.RegisterLoginAttempt("ana@x.com", "1.1.1.1", t0, since, 5, 30); !ok || err != nil {
			t.Fatalf("tentativa %d: %v %v", i, ok, err)
		}
	}
	if ok, _ := s.RegisterLoginAttempt("ana@x.com", "1.1.1.1", t0, since, 5, 30); ok {
		t.Fatal("6ª tentativa do mesmo IP deveria ser recusada")
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures`); n != 5 {
		t.Fatalf("tentativa recusada gravou: %d linhas", n)
	}
	if ok, _ := s.RegisterLoginAttempt("ana@x.com", "2.2.2.2", t0, since, 5, 30); !ok {
		t.Fatal("outro IP deveria poder tentar")
	}
	// teto por e-mail: 30 de IPs variados
	for i := 0; i < 24; i++ {
		ip := "10.0.0." + itoa(int64(i+1))
		if ok, _ := s.RegisterLoginAttempt("ana@x.com", ip, t0, since, 5, 30); !ok {
			t.Fatalf("IP %s recusado antes do teto", ip)
		}
	}
	if ok, _ := s.RegisterLoginAttempt("ana@x.com", "9.9.9.9", t0, since, 5, 30); ok {
		t.Fatal("31ª tentativa do e-mail deveria bater no teto")
	}
	if ok, _ := s.RegisterLoginAttempt("beto@x.com", "1.1.1.1", t0, since, 5, 30); !ok {
		t.Fatal("outro e-mail não é afetado")
	}
}

func TestRegisterLoginAttempt_LimpaAntigas(t *testing.T) {
	s := novo(t)
	velho := fmtTime(t0.Add(-time.Hour))
	borda := fmtTime(t0.Add(-15 * time.Minute))
	recente := fmtTime(t0.Add(-time.Minute))
	for _, at := range []string{velho, velho, borda, recente} {
		if _, err := s.DB.Exec(`INSERT INTO login_failures(email, ip, at) VALUES ('x@x.com', '1.1.1.1', ?)`, at); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := s.RegisterLoginAttempt("y@x.com", "2.2.2.2", t0, t0.Add(-15*time.Minute), 5, 30); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures WHERE at <= ?`, borda); n != 0 {
		t.Fatalf("linhas antigas ficaram: %d", n)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures`); n != 2 {
		t.Fatalf("linhas = %d, quero a recente e a nova", n)
	}
}

func TestCompleteLogin_SoApagaOParDoLogin(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	since := t0.Add(-15 * time.Minute)
	s.RegisterLoginAttempt("ana@x.com", "1.1.1.1", t0, since, 5, 30)
	s.RegisterLoginAttempt("ana@x.com", "2.2.2.2", t0, since, 5, 30)
	if err := s.CompleteLogin("ana@x.com", "2.2.2.2", "sess", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures WHERE ip = '1.1.1.1'`); n != 1 {
		t.Fatalf("falha de outro IP apagada: %d", n)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures WHERE ip = '2.2.2.2'`); n != 0 {
		t.Fatalf("falha do IP do login ficou: %d", n)
	}
}

func TestAcceptInvite_ReativaRemovido(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h-velho", t0)
	c, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "A", AssigneeID: &b.ID}, b.ID, "web", t0)
	if err := s.RemoveMember(b.ID, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	if err := s.CreateInvite("BIA@x.com", "admin", "inv", m.ID, at, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.AcceptInvite("inv", "Bia Nova", "h-novo", "1.1.1.1", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != b.ID || got.RemovedAt != nil || got.Name != "Bia Nova" || got.Role != "admin" || got.PasswordHash != "h-novo" {
		t.Fatalf("reativado = %+v", got)
	}
	if ch, _ := s.Changes(c.ID); len(ch) != 1 {
		t.Fatalf("histórico perdido: %+v", ch)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE member_id = ? AND ip = '1.1.1.1'`, b.ID); n != 1 {
		t.Fatalf("reativado sem par conhecido: %d", n)
	}
	if card, _ := s.Card(c.Key); card.CreatedBy != b.ID {
		t.Fatalf("autoria do card mudou: %+v", card)
	}
	// e-mail de membro ativo continua recusado
	if err := s.CreateInvite("bia@x.com", "membro", "inv2", m.ID, at, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvite("inv2", "Bia", "h", "1.1.1.1", at); !errors.Is(err, ErrConflict) {
		t.Fatalf("e-mail ativo: %v", err)
	}
	if inv, _ := s.InviteByHash("inv2"); inv.UsedAt != nil {
		t.Fatal("aceite recusado consumiu o convite")
	}
}

func TestPasswordReset(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	exp := t0.Add(24 * time.Hour)
	if err := s.CreatePasswordReset("r1", m.ID, t0, exp); err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePasswordReset("r2", m.ID, t0, exp); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.PasswordResetByHash("r1"); r.ExpiresAt.After(t0) {
		t.Fatal("link anterior deveria ter sido anulado")
	}
	if _, err := s.ResetPassword("r1", "h", "s0", "1.1.1.1", t0, exp); !errors.Is(err, ErrConflict) {
		t.Fatalf("link anulado: %v", err)
	}
	s.CreateSession("velha-1", m.ID, t0, exp)
	s.CreateSession("velha-2", m.ID, t0, exp)
	s.RegisterLoginAttempt("ana@x.com", "1.1.1.1", t0, t0.Add(-time.Minute), 5, 30)
	got, err := s.ResetPassword("r2", "h-novo", "s-nova", "1.1.1.1", t0, exp)
	if err != nil || got.ID != m.ID || got.PasswordHash != "h-novo" {
		t.Fatalf("reset: %+v %v", got, err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_sessions WHERE member_id = ?`, m.ID); n != 1 {
		t.Fatalf("sessões = %d, quero só a nova", n)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_sessions WHERE token_hash = 's-nova'`); n != 1 {
		t.Fatal("sessão nova não criada")
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures`); n != 0 {
		t.Fatalf("tentativas ficaram: %d", n)
	}
	if _, err := s.ResetPassword("r2", "h", "s3", "1.1.1.1", t0, exp); !errors.Is(err, ErrConflict) {
		t.Fatalf("segundo uso: %v", err)
	}
	if _, err := s.ResetPassword("nao-existe", "h", "s4", "1.1.1.1", t0, exp); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
	// vencido
	s.CreatePasswordReset("r3", m.ID, t0, t0.Add(time.Hour))
	if _, err := s.ResetPassword("r3", "h", "s5", "1.1.1.1", t0.Add(time.Hour), exp); !errors.Is(err, ErrConflict) {
		t.Fatalf("vencido: %v", err)
	}
	// membro removido (direto no banco, sem passar pelo RemoveMember)
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	s.CreatePasswordReset("r4", b.ID, t0, exp)
	s.DB.Exec(`UPDATE members SET removed_at = ? WHERE id = ?`, fmtTime(t0), b.ID)
	if _, err := s.ResetPassword("r4", "h", "s6", "1.1.1.1", t0, exp); !errors.Is(err, ErrConflict) {
		t.Fatalf("removido: %v", err)
	}
	if err := s.CreatePasswordReset("r5", b.ID, t0, exp); !errors.Is(err, ErrNotFound) {
		t.Fatalf("criar para removido: %v", err)
	}
}

func TestLimitesDeNome(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	longo := strings.Repeat("é", MaxName+1)
	for _, n := range []string{longo, "Ana\nForjada", "  "} {
		if _, err := s.CreateMember("n@x.com", n, "membro", "h", t0); !errors.Is(err, ErrInvalid) {
			t.Fatalf("nome %q: %v", n, err)
		}
	}
	if _, err := s.CreateMember("n@x.com", strings.Repeat("é", MaxName), "membro", "h", t0); err != nil {
		t.Fatalf("120 caracteres: %v", err)
	}
	s.CreateInvite("c@x.com", "membro", "inv", m.ID, t0, t0.Add(time.Hour))
	if _, err := s.AcceptInvite("inv", longo, "h", "1.1.1.1", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("aceite com nome longo: %v", err)
	}
	if err := s.SetSettings(longo, "PRD"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nome do time longo: %v", err)
	}
	if err := s.SetSettings(strings.Repeat("x", MaxName), "PRD"); err != nil {
		t.Fatal(err)
	}
}

// enche o teto do e-mail com 30 tentativas de IPs de atacante.
func encheTeto(t *testing.T, s *Store, email string, at time.Time) {
	t.Helper()
	since := at.Add(-15 * time.Minute)
	for i := 0; i < 30; i++ {
		ip := "10.9.0." + itoa(int64(i/5))
		if ok, err := s.RegisterLoginAttempt(email, ip, at, since, 5, 30); !ok || err != nil {
			t.Fatalf("tentativa %d: %v %v", i, ok, err)
		}
	}
}

func TestParConhecido_PulaTeto(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if err := s.CompleteLogin("ana@x.com", "1.1.1.1", "sess", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE member_id = ? AND ip = '1.1.1.1'`, m.ID); n != 1 {
		t.Fatalf("par conhecido não gravado: %d", n)
	}
	encheTeto(t, s, "ana@x.com", t0)
	since := t0.Add(-15 * time.Minute)
	if bloq, err := s.LoginBlocked("ana@x.com", "9.9.9.9", t0, since, 5, 30); !bloq || err != nil {
		t.Fatalf("IP desconhecido: %v %v", bloq, err)
	}
	if bloq, err := s.LoginBlocked("ana@x.com", "1.1.1.1", t0, since, 5, 30); bloq || err != nil {
		t.Fatalf("par conhecido: %v %v", bloq, err)
	}
	antes := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures`)
	if ok, err := s.RegisterLoginAttempt("ana@x.com", "1.1.1.1", t0, since, 5, 30); !ok || err != nil {
		t.Fatalf("par conhecido na transação: %v %v", ok, err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_failures`); n != antes+1 {
		t.Fatalf("LoginBlocked gravou ou a tentativa não gravou: %d → %d", antes, n)
	}
	// par conhecido vencido (mais de 90 dias) volta a obedecer o teto
	depois := t0.Add(KnownIPTTL + time.Minute)
	encheTeto(t, s, "ana@x.com", depois)
	if bloq, _ := s.LoginBlocked("ana@x.com", "1.1.1.1", depois, depois.Add(-15*time.Minute), 5, 30); !bloq {
		t.Fatal("par conhecido vencido deveria obedecer o teto")
	}
}

func TestParConhecido_PodaVencidos(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	at := t0.Add(KnownIPTTL + 30*time.Minute)
	for _, l := range []struct {
		ip, sess string
		at       time.Time
	}{{"1.1.1.1", "s1", t0}, {"2.2.2.2", "s2", t0.Add(time.Hour)}, {"3.3.3.3", "s3", at}} {
		if err := s.CompleteLogin("ana@x.com", l.ip, l.sess, m.ID, l.at, l.at.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE ip = '1.1.1.1'`); n != 0 {
		t.Fatal("par vencido não foi podado")
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips`); n != 2 {
		t.Fatalf("pares = %d, quero 2.2.2.2 e 3.3.3.3", n)
	}
	// novo login do mesmo par só atualiza a data
	if err := s.CompleteLogin("ana@x.com", "3.3.3.3", "s4", m.ID, at.Add(time.Minute), at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE ip = '3.3.3.3' AND last_seen = ?`, fmtTime(at.Add(time.Minute))); n != 1 {
		t.Fatal("last_seen não atualizado")
	}
}

func TestParConhecido_RemoverEResetLimpam(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	b, _ := s.CreateMember("bia@x.com", "Bia", "membro", "h", t0)
	if err := s.CompleteLogin("ana@x.com", "1.1.1.1", "s1", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteLogin("bia@x.com", "1.1.1.1", "s2", b.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips`); n != 2 {
		t.Fatalf("pares = %d, quero 2", n)
	}
	if err := s.RemoveMember(b.ID, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE member_id = ?`, b.ID); n != 0 {
		t.Fatalf("remover deixou %d pares", n)
	}
	if err := s.CreatePasswordReset("r1", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword("r1", "h2", "s3", "5.5.5.5", t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE member_id = ? AND ip <> '5.5.5.5'`, m.ID); n != 0 {
		t.Fatalf("reset deixou %d pares antigos", n)
	}
}

// Quem aceita o convite com o teto do e-mail cheio entra depois do mesmo IP;
// de IP nunca visto continua barrado.
func TestAcceptInvite_GravaParConhecido(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	encheTeto(t, s, "novo@x.com", t0)
	if err := s.CreateInvite("novo@x.com", "membro", "inv", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvite("inv", "Novo", "h", "7.7.7.7", t0); err != nil {
		t.Fatal(err)
	}
	since := t0.Add(-15 * time.Minute)
	if bloq, err := s.LoginBlocked("novo@x.com", "7.7.7.7", t0, since, 5, 30); bloq || err != nil {
		t.Fatalf("IP do aceite: %v %v", bloq, err)
	}
	if bloq, err := s.LoginBlocked("novo@x.com", "9.9.9.9", t0, since, 5, 30); !bloq || err != nil {
		t.Fatalf("IP nunca visto: %v %v", bloq, err)
	}
	// sem IP não grava par
	if err := s.CreateInvite("outro@x.com", "membro", "inv2", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	o, err := s.AcceptInvite("inv2", "Outro", "h", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM login_known_ips WHERE member_id = ?`, o.ID); n != 0 {
		t.Fatalf("aceite sem IP gravou %d pares", n)
	}
}

// O reset esquece os IPs antigos e guarda o do próprio reset.
func TestResetPassword_GravaParConhecido(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if err := s.CompleteLogin("ana@x.com", "1.1.1.1", "s1", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePasswordReset("r1", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword("r1", "h2", "s2", "7.7.7.7", t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	encheTeto(t, s, "ana@x.com", t0)
	since := t0.Add(-15 * time.Minute)
	for ip, quer := range map[string]bool{"7.7.7.7": false, "1.1.1.1": true, "9.9.9.9": true} {
		if bloq, err := s.LoginBlocked("ana@x.com", ip, t0, since, 5, 30); bloq != quer || err != nil {
			t.Fatalf("%s: bloqueado = %v (%v), quero %v", ip, bloq, err, quer)
		}
	}
}

// LoginKnownIP só lê: conhecido para o par do login certo (com o e-mail em
// qualquer caixa), não para outro IP, outro e-mail ou par vencido.
func TestLoginKnownIP(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if err := s.CompleteLogin("ana@x.com", "1.1.1.1", "sess", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		email, ip string
		at        time.Time
		quer      bool
	}{
		{"ana@x.com", "1.1.1.1", t0, true},
		{" ANA@x.com ", "1.1.1.1", t0, true},
		{"ana@x.com", "9.9.9.9", t0, false},
		{"bia@x.com", "1.1.1.1", t0, false},
		{"ana@x.com", "1.1.1.1", t0.Add(KnownIPTTL + time.Minute), false},
	} {
		if got, err := s.LoginKnownIP(c.email, c.ip, c.at); got != c.quer || err != nil {
			t.Errorf("%q %s %v: %v %v, quer %v", c.email, c.ip, c.at, got, err, c.quer)
		}
	}
}

// Quem redefine a senha sem identidade local passa a ter uma.
func TestResetPassword_GaranteIdentidadeLocal(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	if _, err := s.DB.Exec(`DELETE FROM user_identities WHERE member_id = ?`, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePasswordReset("r1", m.ID, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword("r1", "h2", "s2", "", t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contaLinhas(t, s, `SELECT COUNT(*) FROM user_identities WHERE member_id = ? AND provider = 'local'`, m.ID); n != 1 {
		t.Fatalf("identidades locais = %d, quer 1", n)
	}
}
