-- Notificações de cards enviados pelo servidor do time para este engenheiro,
-- com o resumo técnico gerado pelo agente local (somente leitura).

CREATE TABLE team_notifications (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  triage_id    INTEGER NOT NULL UNIQUE,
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

CREATE INDEX idx_team_notifications_received ON team_notifications(received_at DESC);
