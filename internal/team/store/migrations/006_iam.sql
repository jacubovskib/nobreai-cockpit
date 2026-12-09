-- nobre:foreign_keys=off
-- IAM, fatia 1: senha opcional (membro que entra por provedor externo não
-- tem senha) e identidades de login. members é recriada com os mesmos ids,
-- CHECK de role, UNIQUE de e-mail e datas, só com password_hash aceitando
-- NULL; por isso roda com FK desligada.

CREATE TABLE members_new (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  email         TEXT NOT NULL UNIQUE,
  name          TEXT NOT NULL,
  role          TEXT NOT NULL CHECK (role IN ('admin', 'membro')),
  password_hash TEXT,
  created_at    TEXT NOT NULL,
  removed_at    TEXT
);
INSERT INTO members_new(id, email, name, role, password_hash, created_at, removed_at)
  SELECT id, email, name, role, password_hash, created_at, removed_at FROM members;
DROP TABLE members;
ALTER TABLE members_new RENAME TO members;

-- Uma pessoa pode ter várias formas de entrar: (provider, subject) é único.
-- A identidade 'local' (e-mail e senha) usa o id do membro como subject.
CREATE TABLE user_identities (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  member_id     INTEGER NOT NULL REFERENCES members(id),
  provider      TEXT NOT NULL,
  subject       TEXT NOT NULL,
  email         TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  last_login_at TEXT,
  UNIQUE (provider, subject)
);

INSERT INTO user_identities(member_id, provider, subject, email, created_at)
  SELECT id, 'local', CAST(id AS TEXT), email, created_at FROM members
  WHERE password_hash IS NOT NULL;
