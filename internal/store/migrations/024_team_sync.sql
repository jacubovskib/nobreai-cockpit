-- Sincronização de subida: ligação de projetos ao servidor do time, chave do
-- time por card e fila de saída. Os gatilhos marcam o card como sujo (fila)
-- a cada escrita que muda o que o servidor do time mostra.
CREATE TABLE team_links (
  project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  team_project_id INTEGER NOT NULL,
  team_project_name TEXT NOT NULL DEFAULT '',
  repo_url TEXT NOT NULL DEFAULT '',
  linked_at TEXT NOT NULL
);

-- title_at, goal_at e done_when_at: quando o campo mudou no local (mesmo
-- formato de cards.updated_at). "O último a escrever vence" compara essas
-- datas, não o updated_at do card, que anda com qualquer escrita.
CREATE TABLE team_cards (
  card_id INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
  team_key TEXT NOT NULL DEFAULT '',
  sent_title TEXT,
  sent_goal TEXT,
  sent_done_when TEXT,
  pushed_at INTEGER, -- milissegundos Unix
  error TEXT NOT NULL DEFAULT '',
  title_at TEXT,
  goal_at TEXT,
  done_when_at TEXT
);
CREATE UNIQUE INDEX idx_team_cards_key ON team_cards(team_key) WHERE team_key <> '';

CREATE TABLE team_outbox (
  card_id INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
  rev INTEGER NOT NULL DEFAULT 1,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_try_ms INTEGER NOT NULL DEFAULT 0, -- milissegundos Unix, sem depender de formato de data
  last_error TEXT NOT NULL DEFAULT ''
);

-- Cards que sincronizam: têm team_cards e o projeto (ou o pai dele) está
-- ligado agora. Desligar o projeto mantém team_cards, mas tira da sincronização.
CREATE VIEW team_synced_cards AS
  SELECT c.id AS card_id
    FROM cards c
    JOIN team_cards tc ON tc.card_id = c.id
    JOIN projects p ON p.id = c.project_id
   WHERE EXISTS (SELECT 1 FROM team_links l WHERE l.project_id = p.id OR l.project_id = p.parent_id);

-- Card novo em projeto ligado (ou filho de projeto ligado) entra na sincronização.
CREATE TRIGGER team_card_novo AFTER INSERT ON cards
WHEN EXISTS (SELECT 1 FROM projects p JOIN team_links l ON l.project_id = p.id OR l.project_id = p.parent_id WHERE p.id = NEW.project_id)
BEGIN
  INSERT OR IGNORE INTO team_cards(card_id, title_at, goal_at, done_when_at)
    VALUES (NEW.id, NEW.updated_at, NEW.updated_at, NEW.updated_at);
  INSERT OR IGNORE INTO team_outbox(card_id) VALUES (NEW.id);
END;

-- Data de cada campo de produto: muda só quando o próprio campo muda.
CREATE TRIGGER team_campos_at AFTER UPDATE OF title, goal, done_when ON cards
WHEN OLD.title IS NOT NEW.title OR OLD.goal IS NOT NEW.goal OR OLD.done_when IS NOT NEW.done_when
BEGIN
  UPDATE team_cards SET
    title_at = CASE WHEN OLD.title IS NOT NEW.title THEN NEW.updated_at ELSE title_at END,
    goal_at = CASE WHEN OLD.goal IS NOT NEW.goal THEN NEW.updated_at ELSE goal_at END,
    done_when_at = CASE WHEN OLD.done_when IS NOT NEW.done_when THEN NEW.updated_at ELSE done_when_at END
  WHERE card_id = NEW.id;
END;

-- Só suja quando muda um campo que sobe no retrato (syncproto.Snapshot). A
-- atualização que grava a chave NAC-n logo após o insert não conta, e
-- branch_head, branch_diverged, branch_merged_at, plan_path e updated_at
-- sozinhos também não: o monitoramento reescreve isso a cada ciclo.
CREATE TRIGGER team_sujo_cards AFTER UPDATE ON cards
WHEN OLD.key <> '' AND (
     OLD.title IS NOT NEW.title OR OLD.goal IS NOT NEW.goal OR OLD.done_when IS NOT NEW.done_when
  OR OLD.col IS NOT NEW.col OR OLD.where_stopped IS NOT NEW.where_stopped
  OR OLD.where_stopped_at IS NOT NEW.where_stopped_at OR OLD.how_to_test IS NOT NEW.how_to_test
  OR OLD.branch IS NOT NEW.branch OR OLD.pause_reason IS NOT NEW.pause_reason
  OR OLD.blocked_by IS NOT NEW.blocked_by OR OLD.handoff_incomplete IS NOT NEW.handoff_incomplete
  OR OLD.project_id IS NOT NEW.project_id)
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_decisions_i AFTER INSERT ON decisions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_decisions_u AFTER UPDATE ON decisions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_decisions_d AFTER DELETE ON decisions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_essential_files_i AFTER INSERT ON essential_files
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_essential_files_u AFTER UPDATE ON essential_files
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_essential_files_d AFTER DELETE ON essential_files
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_todos_i AFTER INSERT ON todos
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_todos_u AFTER UPDATE ON todos
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_todos_d AFTER DELETE ON todos
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_questions_i AFTER INSERT ON questions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_questions_u AFTER UPDATE ON questions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_questions_d AFTER DELETE ON questions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_sessions_i AFTER INSERT ON sessions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_sessions_u AFTER UPDATE OF card_id, ended_at, pid_dead_at ON sessions
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_sessions_u_antigo AFTER UPDATE OF card_id ON sessions
WHEN OLD.card_id IS NOT NEW.card_id
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_usage_i AFTER INSERT ON usage
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_usage_u AFTER UPDATE ON usage
WHEN OLD.input IS NOT NEW.input OR OLD.output IS NOT NEW.output OR OLD.cache_write IS NOT NEW.cache_write OR OLD.cache_read IS NOT NEW.cache_read OR OLD.credits IS NOT NEW.credits OR OLD.card_id IS NOT NEW.card_id
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_usage_u_antigo AFTER UPDATE OF card_id ON usage
WHEN OLD.card_id IS NOT NEW.card_id
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

