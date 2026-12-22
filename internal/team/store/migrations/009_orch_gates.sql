-- Decisões pendentes do orquestrador, enviadas pelo nobred no retrato do card
-- (NAC-158). Guarda só o necessário para decidir. Uma linha por execução,
-- etapa e hash da entrega; version e pending acompanham as aprovações parciais.

CREATE TABLE orch_gates (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  card_id    INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
  run_id     INTEGER NOT NULL,
  step       TEXT NOT NULL,
  title      TEXT NOT NULL DEFAULT '',
  version    INTEGER NOT NULL,
  digest     TEXT NOT NULL,
  roles      TEXT NOT NULL,
  pending    TEXT NOT NULL,
  summary    TEXT NOT NULL DEFAULT '',
  state      TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'closed')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (card_id, run_id, step, digest)
);

CREATE INDEX idx_orch_gates_state ON orch_gates(state, card_id);
