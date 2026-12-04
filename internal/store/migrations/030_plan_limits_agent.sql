-- Separa os limites do plano por agente/provider (claude, agy, ...) e grupo
-- (ex.: "Gemini Models", "Claude and GPT models" no Antigravity).
-- Leituras existentes são todas do Claude Code (agent = 'claude', group_name = '').
ALTER TABLE plan_limits ADD COLUMN agent TEXT NOT NULL DEFAULT 'claude';
ALTER TABLE plan_limits ADD COLUMN group_name TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_plan_limits_agent_account_group_window
  ON plan_limits(agent, account, group_name, window, id);
CREATE INDEX idx_plan_limits_agent_account_group_received
  ON plan_limits(agent, account, group_name, window, julianday(received_at));
