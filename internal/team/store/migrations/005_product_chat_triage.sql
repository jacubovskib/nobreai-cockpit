-- Fila de triagem/resumo pelo agente do engenheiro atribuído ao card.
-- Criada quando produto dispara um card pelo chat (ou pede triagem) e
-- atualizada pelo nobred do engenheiro ao concluir o resumo técnico.

CREATE TABLE card_triages (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  card_id            INTEGER NOT NULL UNIQUE REFERENCES cards(id) ON DELETE CASCADE,
  assignee_id        INTEGER NOT NULL REFERENCES members(id),
  status             TEXT NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'summarizing', 'done', 'error')),
  summary            TEXT NOT NULL DEFAULT '',
  error              TEXT NOT NULL DEFAULT '',
  requested_by       INTEGER NOT NULL REFERENCES members(id),
  requested_at       TEXT NOT NULL,
  started_at         TEXT,
  completed_at       TEXT,
  seen_by_product_at TEXT
);

CREATE INDEX idx_card_triages_assignee_status ON card_triages(assignee_id, status);
CREATE INDEX idx_card_triages_requested_at ON card_triages(requested_at DESC);
