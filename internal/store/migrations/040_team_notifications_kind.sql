-- Avisos da caixa de entrada do servidor do time passam a morar em
-- team_notifications, ao lado das triagens: triage_id deixa de ser obrigatório
-- (SQLite não relaxa NOT NULL com ALTER, então a tabela é recriada) e entram
-- kind, server_id/server_seq (cursor da busca) e read_pushed (leitura local
-- ainda não enviada ao servidor).

CREATE TABLE team_notifications_new (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  triage_id    INTEGER UNIQUE,
  kind         TEXT NOT NULL DEFAULT 'triage',
  server_id    INTEGER UNIQUE,
  server_seq   INTEGER NOT NULL DEFAULT 0,
  read_pushed  INTEGER NOT NULL DEFAULT 1,
  card_key     TEXT NOT NULL,
  project_path TEXT NOT NULL DEFAULT '',
  project_name TEXT NOT NULL DEFAULT '',
  title        TEXT NOT NULL,
  goal         TEXT NOT NULL DEFAULT '',
  done_when    TEXT NOT NULL DEFAULT '',
  requested_by TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'pending'
               CHECK (status IN ('pending', 'summarizing', 'done', 'error')),
  summary      TEXT NOT NULL DEFAULT '',
  error        TEXT NOT NULL DEFAULT '',
  received_at  TEXT NOT NULL,
  completed_at TEXT,
  read_at      TEXT
);

INSERT INTO team_notifications_new
  (id, triage_id, card_key, project_path, project_name, title, goal, done_when, requested_by,
   status, summary, error, received_at, completed_at, read_at)
SELECT id, triage_id, card_key, project_path, project_name, title, goal, done_when, requested_by,
       status, summary, error, received_at, completed_at, read_at
  FROM team_notifications;

DROP TABLE team_notifications;
ALTER TABLE team_notifications_new RENAME TO team_notifications;

CREATE INDEX idx_team_notifications_received ON team_notifications(received_at DESC);
