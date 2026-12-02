-- Servidor do time: esquema inicial. Horários em TEXT UTC de largura fixa
-- (2006-01-02T15:04:05.000000000Z): a ordem do texto é a ordem cronológica.

CREATE TABLE settings (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  name       TEXT NOT NULL DEFAULT 'Time',
  key_prefix TEXT NOT NULL DEFAULT 'PRD'
);
INSERT INTO settings(id) VALUES (1);

-- Contador de chaves de card: sequencial por time, nunca reaproveitado.
CREATE TABLE key_counter (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  n  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO key_counter(id, n) VALUES (1, 0);

CREATE TABLE members (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  email         TEXT NOT NULL UNIQUE,
  name          TEXT NOT NULL,
  role          TEXT NOT NULL CHECK (role IN ('admin', 'membro')),
  password_hash TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  removed_at    TEXT
);

CREATE TABLE invites (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  email      TEXT NOT NULL,
  role       TEXT NOT NULL CHECK (role IN ('admin', 'membro')),
  token_hash TEXT NOT NULL UNIQUE,
  created_by INTEGER REFERENCES members(id), -- NULL: convite criado pela linha de comando
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at    TEXT
);

CREATE TABLE login_sessions (
  token_hash TEXT PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES members(id),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);

-- Tentativas de login por (e-mail, IP do cliente); linhas fora da janela são
-- apagadas a cada falha registrada.
CREATE TABLE login_failures (
  email TEXT NOT NULL,
  ip    TEXT NOT NULL,
  at    TEXT NOT NULL
);
CREATE INDEX idx_login_failures_email ON login_failures(email, ip, at);
CREATE INDEX idx_login_failures_at ON login_failures(at);

-- IPs de onde cada membro já entrou com a senha certa (IPv6 por /64). Daqui
-- o login não esbarra no teto por e-mail. Só cresce com login certo; pares
-- sem uso há 90 dias são podados, e remover o membro ou usar um link de
-- redefinição apaga os dele.
CREATE TABLE login_known_ips (
  member_id INTEGER NOT NULL REFERENCES members(id),
  ip        TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  PRIMARY KEY (member_id, ip)
);
CREATE INDEX idx_login_known_ips_seen ON login_known_ips(last_seen);

-- Links de redefinição de senha (nobre-team reset-password): só o hash do
-- token, uso único.
CREATE TABLE password_resets (
  token_hash TEXT PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES members(id),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at    TEXT
);

CREATE TABLE projects (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  repo_url   TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);

CREATE TABLE cards (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  key            TEXT NOT NULL UNIQUE,
  project_id     INTEGER NOT NULL REFERENCES projects(id),
  title          TEXT NOT NULL DEFAULT '',
  title_at       TEXT NOT NULL,
  title_by       INTEGER NOT NULL REFERENCES members(id),
  title_origin   TEXT NOT NULL,
  goal           TEXT NOT NULL DEFAULT '',
  goal_at        TEXT NOT NULL,
  goal_by        INTEGER NOT NULL REFERENCES members(id),
  goal_origin    TEXT NOT NULL,
  done_when      TEXT NOT NULL DEFAULT '',
  done_when_at   TEXT NOT NULL,
  done_when_by   INTEGER NOT NULL REFERENCES members(id),
  done_when_origin TEXT NOT NULL,
  assignee_id    INTEGER REFERENCES members(id),
  assigned_by    INTEGER REFERENCES members(id),
  assigned_at    TEXT,
  col            TEXT NOT NULL DEFAULT 'backlog'
                 CHECK (col IN ('backlog', 'em_andamento', 'pausado', 'revisao', 'concluido')),
  created_by     INTEGER NOT NULL REFERENCES members(id),
  created_origin TEXT NOT NULL,
  created_at     TEXT NOT NULL,
  canceled_at    TEXT,
  dev_json       TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_cards_project ON cards(project_id);
CREATE INDEX idx_cards_assignee ON cards(assignee_id);

CREATE TABLE card_changes (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  card_id   INTEGER NOT NULL REFERENCES cards(id),
  member_id INTEGER NOT NULL REFERENCES members(id),
  field     TEXT NOT NULL,
  old       TEXT NOT NULL,
  new       TEXT NOT NULL,
  origin    TEXT NOT NULL,
  at        TEXT NOT NULL
);
CREATE INDEX idx_card_changes_card ON card_changes(card_id, id);

CREATE TABLE questions (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  card_id        INTEGER NOT NULL REFERENCES cards(id),
  author_id      INTEGER NOT NULL REFERENCES members(id),
  text           TEXT NOT NULL,
  origin         TEXT NOT NULL,
  asked_by_side  TEXT NOT NULL CHECK (asked_by_side IN ('product', 'dev')),
  addressed_to   TEXT NOT NULL CHECK (addressed_to IN ('product', 'dev')),
  created_at     TEXT NOT NULL,
  answer         TEXT NOT NULL DEFAULT '',
  answered_by    INTEGER REFERENCES members(id),
  answered_at    TEXT,
  answer_origin  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_questions_card ON questions(card_id, id);
