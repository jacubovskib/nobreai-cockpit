-- Separa as leituras dos limites do plano por conta do Claude (pasta do
-- CLAUDE_CONFIG_DIR; vazio = conta padrão do ~/.claude, compatível com as
-- leituras anteriores).
ALTER TABLE plan_limits ADD COLUMN account TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_plan_limits_account_window ON plan_limits(account, window, id);
CREATE INDEX idx_plan_limits_account_window_received ON plan_limits(account, window, julianday(received_at));
