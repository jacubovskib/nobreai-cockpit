-- Coleta local da previsão do Scrum (NAC-53): destino e horas da pergunta,
-- risco do plano, hora da mudança de coluna e medida do tempo ativo da sessão.
ALTER TABLE questions ADD COLUMN addressed_to TEXT NOT NULL DEFAULT 'dev' CHECK (addressed_to IN ('dev','product'));
ALTER TABLE questions ADD COLUMN asked_at TEXT;
ALTER TABLE questions ADD COLUMN answered_at TEXT;
ALTER TABLE cards ADD COLUMN plan_risk TEXT NOT NULL DEFAULT '' CHECK (plan_risk IN ('','baixo','medio','alto'));
ALTER TABLE cards ADD COLUMN col_at TEXT;
ALTER TABLE sessions ADD COLUMN turn_started_at TEXT;
ALTER TABLE sessions ADD COLUMN active_s INTEGER;

-- Cards que já existem: a melhor hora que se tem da última mudança de coluna.
UPDATE cards SET col_at = updated_at;

-- Hora da mudança de coluna, no mesmo padrão do title_at (024): só quando a
-- coluna muda, com o updated_at gravado na mesma escrita. Assim os pontos que
-- movem o card não precisam saber da coluna.
CREATE TRIGGER cards_col_at AFTER UPDATE OF col ON cards
WHEN OLD.col IS NOT NEW.col
BEGIN
  UPDATE cards SET col_at = NEW.updated_at WHERE id = NEW.id;
END;

-- O plano sobe no retrato do time: tarefas e risco sujam a fila. Mesmo corpo
-- de team_sujo_cards_classe (025).
CREATE TRIGGER team_sujo_plano_i AFTER INSERT ON plan_tasks
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_plano_u AFTER UPDATE ON plan_tasks
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_plano_d AFTER DELETE ON plan_tasks
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_plano_risco AFTER UPDATE OF plan_risk ON cards
WHEN OLD.plan_risk IS NOT NEW.plan_risk
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

-- O tempo ativo da sessão sobe no retrato: fechar um turno suja a fila. O
-- team_sujo_sessions_u (024) só olha card_id, ended_at e pid_dead_at.
CREATE TRIGGER team_sujo_sessions_ativo AFTER UPDATE OF active_s ON sessions
WHEN OLD.active_s IS NOT NEW.active_s
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;
