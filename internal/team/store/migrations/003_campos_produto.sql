-- Campos de produto: tipo, épico (parent_id), prioridade, pontos e labels.
-- Só ADD COLUMN e tabelas novas: a tabela cards não é recriada aqui.

ALTER TABLE cards ADD COLUMN type TEXT NOT NULL DEFAULT 'tarefa'
  CHECK (type IN ('epico', 'historia', 'tarefa', 'bug'));
ALTER TABLE cards ADD COLUMN parent_id INTEGER REFERENCES cards(id);
ALTER TABLE cards ADD COLUMN priority TEXT NOT NULL DEFAULT 'media'
  CHECK (priority IN ('mais_alta', 'alta', 'media', 'baixa', 'mais_baixa'));
ALTER TABLE cards ADD COLUMN points REAL;
CREATE INDEX idx_cards_parent ON cards(parent_id);

CREATE TABLE card_labels (
  card_id INTEGER NOT NULL REFERENCES cards(id),
  label   TEXT NOT NULL,
  UNIQUE(card_id, label)
);
