-- Caixa de entrada por pessoa: avisos entre produto e engenharia (NAC-146).
-- seq é o cursor de sincronização: sobe a cada linha criada, agrupada ou lida,
-- e vem de inbox_counter para nunca repetir um valor, mesmo com linhas apagadas.

CREATE TABLE inbox (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  seq        INTEGER NOT NULL,
  member_id  INTEGER NOT NULL REFERENCES members(id),
  kind       TEXT NOT NULL,
  card_id    INTEGER NOT NULL REFERENCES cards(id),
  card_key   TEXT NOT NULL,
  title      TEXT NOT NULL DEFAULT '',
  actor_id   INTEGER REFERENCES members(id), -- NULL: o Cockpit local
  ref        INTEGER,                        -- id da pergunta ou da triagem
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  read_at    TEXT
);
CREATE INDEX idx_inbox_member_read ON inbox(member_id, read_at, created_at);
CREATE INDEX idx_inbox_member_seq ON inbox(member_id, seq);

CREATE TABLE inbox_counter (
  id  INTEGER PRIMARY KEY CHECK (id = 1),
  seq INTEGER NOT NULL
);
INSERT INTO inbox_counter(id, seq) VALUES (1, 0);
