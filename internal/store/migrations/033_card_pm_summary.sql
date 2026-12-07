-- Resumo técnico gerado por agente (ex.: card vindo de PM no modo time).
ALTER TABLE cards ADD COLUMN pm_summary TEXT NOT NULL DEFAULT '';
ALTER TABLE cards ADD COLUMN pm_summary_at TEXT;
