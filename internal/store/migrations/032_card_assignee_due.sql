-- Responsável (pessoa) e prazo (YYYY-MM-DD) nos cards.
ALTER TABLE cards ADD COLUMN assignee TEXT NOT NULL DEFAULT '';
ALTER TABLE cards ADD COLUMN due_at TEXT NOT NULL DEFAULT '';
