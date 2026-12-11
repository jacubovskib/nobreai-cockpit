package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// bancoNaVersao abre um banco com as migrações até a versão v, com o mesmo
// DSN do Open.
func bancoNaVersao(t *testing.T, v int) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "team.db")
	dsn := "file:" + path + "?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	t.Cleanup(func() { s.Close() })
	if err := s.migrateUpTo(v); err != nil {
		t.Fatal(err)
	}
	return s
}

func contaSQL(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestMigration006PreservaMembrosEFKs(t *testing.T) {
	s := bancoNaVersao(t, 5)
	db := s.DB
	ts := fmtTime(t0)
	baseAntes(t, db, ts)
	execOK(t, db, `UPDATE members SET removed_at = ? WHERE id = 2`, ts)
	execOK(t, db, `INSERT INTO invites(email, role, token_hash, created_by, created_at, expires_at) VALUES ('c@x.com','membro','tk',1,?,?)`, ts, ts)
	execOK(t, db, `INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES ('sess',1,?,?)`, ts, ts)
	execOK(t, db, insCard, "APP-1", "card", ts, ts, ts, 1, ts)

	if err := s.migrate(); err != nil {
		t.Fatalf("migrar: %v", err)
	}

	var email, role, created string
	var removed sql.NullString
	if err := db.QueryRow(`SELECT email, role, created_at, removed_at FROM members WHERE id = 2`).Scan(&email, &role, &created, &removed); err != nil {
		t.Fatal(err)
	}
	if email != "b@x.com" || role != "membro" || created != ts || !removed.Valid || removed.String != ts {
		t.Errorf("membro 2 mudou: %s %s %s %v", email, role, created, removed)
	}
	for tabela, esperado := range map[string]int{"members": 2, "invites": 1, "login_sessions": 1, "devices": 1, "cards": 1} {
		if n := contaSQL(t, db, `SELECT COUNT(*) FROM `+tabela); n != esperado {
			t.Errorf("%s tem %d linhas, esperava %d", tabela, n, esperado)
		}
	}
	if n := contaSQL(t, db, `SELECT COUNT(*) FROM cards WHERE created_by = 1`); n != 1 {
		t.Errorf("card perdeu o autor")
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Error("foreign_key_check devolveu linhas")
	}
	rows.Close()
	if n := contaSQL(t, db, `SELECT COUNT(*) FROM user_identities WHERE provider = 'local' AND subject = CAST(member_id AS TEXT)`); n != 2 {
		t.Errorf("identidades locais = %d, esperava 2 (uma por membro)", n)
	}
	if n := contaSQL(t, db, `SELECT COUNT(*) FROM user_identities i JOIN members m ON m.id = i.member_id AND m.email = i.email AND m.created_at = i.created_at`); n != 2 {
		t.Errorf("identidades não copiam e-mail/created_at do membro")
	}
	// O CHECK de role e o UNIQUE de e-mail seguem valendo.
	if _, err := db.Exec(`INSERT INTO members(email, name, role, created_at) VALUES ('d@x.com','D','dono',?)`, ts); err == nil {
		t.Error("role inválido foi aceito")
	}
	if _, err := db.Exec(`INSERT INTO members(email, name, role, created_at) VALUES ('a@x.com','A2','membro',?)`, ts); err == nil {
		t.Error("e-mail duplicado foi aceito")
	}
}

func TestMemberSemSenha(t *testing.T) {
	s := novo(t)
	res, err := s.DB.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES ('sso@x.com','Sem Senha','membro',NULL,?)`, fmtTime(t0))
	if err != nil {
		t.Fatalf("senha NULL deveria ser aceita: %v", err)
	}
	id, _ := res.LastInsertId()
	m, err := s.MemberByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if m.PasswordHash != "" {
		t.Errorf("PasswordHash = %q, esperava vazio", m.PasswordHash)
	}
	if _, err := s.ListMembers(); err != nil {
		t.Fatalf("ListMembers com senha NULL: %v", err)
	}
}

func identidadesLocais(t *testing.T, s *Store, memberID int64) (n int, email string) {
	t.Helper()
	n = contaSQL(t, s.DB, `SELECT COUNT(*) FROM user_identities WHERE member_id = ? AND provider = 'local' AND subject = CAST(? AS TEXT)`, memberID, memberID)
	s.DB.QueryRow(`SELECT COALESCE(MAX(email),'') FROM user_identities WHERE member_id = ?`, memberID).Scan(&email)
	return
}

func TestCreateMemberCriaIdentidadeLocal(t *testing.T) {
	s := novo(t)
	m, err := s.CreateMember(" Ana@X.com ", "Ana", "admin", "h", t0)
	if err != nil {
		t.Fatal(err)
	}
	if n, email := identidadesLocais(t, s, m.ID); n != 1 || email != "ana@x.com" {
		t.Errorf("identidades locais = %d, e-mail %q", n, email)
	}
	if _, err := s.CreateMember("ana@x.com", "Outra", "membro", "h", t0); !errors.Is(err, ErrConflict) {
		t.Errorf("e-mail repetido: %v", err)
	}
	if n := contaSQL(t, s.DB, `SELECT COUNT(*) FROM user_identities`); n != 1 {
		t.Errorf("falha de CreateMember deixou identidade: %d", n)
	}
}

func TestAcceptInviteCriaIdentidadeLocal(t *testing.T) {
	s := novo(t)
	exp := t0.Add(time.Hour)
	execOK(t, s.DB, `INSERT INTO invites(email, role, token_hash, created_at, expires_at) VALUES ('novo@x.com','membro','t1',?,?)`, fmtTime(t0), fmtTime(exp))
	m, err := s.AcceptInvite("t1", "Novo", "h", "1.2.3.4", t0)
	if err != nil {
		t.Fatal(err)
	}
	if n, email := identidadesLocais(t, s, m.ID); n != 1 || email != "novo@x.com" {
		t.Errorf("identidades locais = %d, e-mail %q", n, email)
	}

	// Reativação de membro removido não duplica a identidade.
	adm, err := s.CreateMember("adm@x.com", "Adm", "admin", "h", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMember(m.ID, adm.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	execOK(t, s.DB, `INSERT INTO invites(email, role, token_hash, created_at, expires_at) VALUES ('novo@x.com','membro','t2',?,?)`, fmtTime(t0), fmtTime(exp))
	m2, err := s.AcceptInvite("t2", "Novo de novo", "h2", "1.2.3.4", t0)
	if err != nil {
		t.Fatal(err)
	}
	if m2.ID != m.ID {
		t.Fatalf("reativação mudou o id: %d -> %d", m.ID, m2.ID)
	}
	if n, _ := identidadesLocais(t, s, m.ID); n != 1 {
		t.Errorf("reativação deixou %d identidades locais, esperava 1", n)
	}
}
