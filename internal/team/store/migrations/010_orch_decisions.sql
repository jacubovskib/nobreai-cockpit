-- Decisões tomadas na web do time sobre um gate do orquestrador (NAC-158).
-- orch_gates segue sendo o espelho do que o nobred mandou; o que ainda falta é
-- o pendente do gate menos o que já foi decidido aqui. Uma decisão por papel.
-- delivered_at marca a confirmação do nobred, com o que ele fez (outcome).

CREATE TABLE orch_decisions (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  gate_id      INTEGER NOT NULL REFERENCES orch_gates(id) ON DELETE CASCADE,
  role         TEXT NOT NULL CHECK (role IN ('negocio', 'produto', 'tecnologia')),
  action       TEXT NOT NULL CHECK (action IN ('approve', 'adjust')),
  comment      TEXT NOT NULL DEFAULT '',
  member_id    INTEGER NOT NULL REFERENCES members(id),
  decided_at   TEXT NOT NULL,
  delivered_at TEXT,
  outcome      TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('', 'applied', 'stale')),
  UNIQUE (gate_id, role)
);

CREATE INDEX idx_orch_decisions_pending ON orch_decisions(delivered_at, gate_id);
