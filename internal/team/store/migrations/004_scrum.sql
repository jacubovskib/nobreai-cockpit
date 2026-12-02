-- nobre:foreign_keys=off
-- Camada Scrum: backlog, sprints, critérios de aceite e marcos. cards é
-- recriada (project_id passa a aceitar NULL para item sem projeto), com os
-- mesmos ids; por isso roda com FK desligada.

ALTER TABLE settings ADD COLUMN po_member_id INTEGER REFERENCES members(id);
ALTER TABLE settings ADD COLUMN timezone TEXT NOT NULL DEFAULT 'America/Sao_Paulo';
ALTER TABLE settings ADD COLUMN sprint_days INTEGER NOT NULL DEFAULT 14;
ALTER TABLE settings ADD COLUMN forecast_mode TEXT NOT NULL DEFAULT 'nenhuma'
  CHECK (forecast_mode IN ('nenhuma', 'pontos', 'ai_first'));

-- Hora local da pergunta, vinda do retrato.
ALTER TABLE questions ADD COLUMN asked_at TEXT;

CREATE TABLE cards_new (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  key            TEXT NOT NULL UNIQUE,
  project_id     INTEGER REFERENCES projects(id),
  title          TEXT NOT NULL DEFAULT '',
  title_at       TEXT NOT NULL,
  title_by       INTEGER NOT NULL REFERENCES members(id),
  title_origin   TEXT NOT NULL,
  goal           TEXT NOT NULL DEFAULT '',
  goal_at        TEXT NOT NULL,
  goal_by        INTEGER NOT NULL REFERENCES members(id),
  goal_origin    TEXT NOT NULL,
  done_when      TEXT NOT NULL DEFAULT '',
  done_when_at   TEXT NOT NULL,
  done_when_by   INTEGER NOT NULL REFERENCES members(id),
  done_when_origin TEXT NOT NULL,
  assignee_id    INTEGER REFERENCES members(id),
  assigned_by    INTEGER REFERENCES members(id),
  assigned_at    TEXT,
  col            TEXT NOT NULL DEFAULT 'backlog'
                 CHECK (col IN ('backlog', 'em_andamento', 'pausado', 'revisao', 'concluido')),
  created_by     INTEGER NOT NULL REFERENCES members(id),
  created_origin TEXT NOT NULL,
  created_at     TEXT NOT NULL,
  canceled_at    TEXT,
  dev_json       TEXT NOT NULL DEFAULT '{}',
  -- 002
  owner_device_id  INTEGER REFERENCES devices(id),
  local_card_id    INTEGER,
  live             INTEGER NOT NULL DEFAULT 0,
  synced_at        TEXT,
  sync_stopped_at  TEXT,
  server_move_from TEXT NOT NULL DEFAULT '',
  -- 003
  type      TEXT NOT NULL DEFAULT 'tarefa'
            CHECK (type IN ('epico', 'historia', 'tarefa', 'bug')),
  parent_id INTEGER REFERENCES cards(id),
  priority  TEXT NOT NULL DEFAULT 'media'
            CHECK (priority IN ('mais_alta', 'alta', 'media', 'baixa', 'mais_baixa')),
  points    REAL,
  -- Scrum. Item = backlog_at não nulo e sem story_id.
  backlog_at    TEXT,
  backlog_by    INTEGER REFERENCES members(id),
  backlog_rank  REAL,
  story_id      INTEGER REFERENCES cards(id),
  local_key     TEXT NOT NULL DEFAULT '',
  accepted_at   TEXT,
  accepted_by   INTEGER REFERENCES members(id),
  created_via   TEXT NOT NULL DEFAULT '',
  epic_color    TEXT NOT NULL DEFAULT '',
  target_sprint INTEGER
);
INSERT INTO cards_new (id, key, project_id, title, title_at, title_by, title_origin,
  goal, goal_at, goal_by, goal_origin, done_when, done_when_at, done_when_by, done_when_origin,
  assignee_id, assigned_by, assigned_at, col, created_by, created_origin, created_at, canceled_at, dev_json,
  owner_device_id, local_card_id, live, synced_at, sync_stopped_at, server_move_from,
  type, parent_id, priority, points)
  SELECT id, key, project_id, title, title_at, title_by, title_origin,
  goal, goal_at, goal_by, goal_origin, done_when, done_when_at, done_when_by, done_when_origin,
  assignee_id, assigned_by, assigned_at, col, created_by, created_origin, created_at, canceled_at, dev_json,
  owner_device_id, local_card_id, live, synced_at, sync_stopped_at, server_move_from,
  type, parent_id, priority, points
  FROM cards;
DROP TABLE cards;
ALTER TABLE cards_new RENAME TO cards;
CREATE INDEX idx_cards_project ON cards(project_id);
CREATE INDEX idx_cards_assignee ON cards(assignee_id);
CREATE UNIQUE INDEX idx_cards_device_local ON cards(owner_device_id, local_card_id)
  WHERE owner_device_id IS NOT NULL;
CREATE INDEX idx_cards_parent ON cards(parent_id);
CREATE INDEX idx_cards_story ON cards(story_id);

-- Cards da web já existentes (não cancelados, fora épicos) viram itens no fim
-- do backlog, pela ordem de criação.
UPDATE cards SET
  backlog_at = created_at,
  backlog_by = created_by,
  backlog_rank = (
    SELECT COUNT(*) FROM cards o
    WHERE o.owner_device_id IS NULL AND o.canceled_at IS NULL AND o.type <> 'epico'
      AND (o.created_at < cards.created_at OR (o.created_at = cards.created_at AND o.id <= cards.id)))
WHERE owner_device_id IS NULL AND canceled_at IS NULL AND type <> 'epico';

-- Sprints: no máximo um planejado e um ativo.
CREATE TABLE sprints (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  number                INTEGER NOT NULL UNIQUE,
  name                  TEXT NOT NULL,
  goal                  TEXT NOT NULL DEFAULT '',
  state                 TEXT NOT NULL CHECK (state IN ('planejado', 'ativo', 'encerrado')),
  scrum_master_id       INTEGER REFERENCES members(id),
  ai_budget_usd         REAL,
  started_at            TEXT,
  ended_at              TEXT,
  start_date            TEXT,
  end_date              TEXT,
  committed_points      REAL,
  committed_unestimated INTEGER,
  delivered_points      REAL,
  created_at            TEXT NOT NULL,
  created_by            INTEGER NOT NULL REFERENCES members(id)
);
CREATE UNIQUE INDEX idx_sprints_planejado ON sprints(state) WHERE state = 'planejado';
CREATE UNIQUE INDEX idx_sprints_ativo ON sprints(state) WHERE state = 'ativo';

-- Histórico de escopo: uma linha por passagem do item pelo sprint.
CREATE TABLE sprint_items (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  sprint_id      INTEGER NOT NULL REFERENCES sprints(id),
  card_id        INTEGER NOT NULL REFERENCES cards(id),
  added_at       TEXT NOT NULL,
  added_by       INTEGER NOT NULL REFERENCES members(id),
  removed_at     TEXT,
  removed_by     INTEGER REFERENCES members(id),
  removed_reason TEXT NOT NULL DEFAULT '',
  committed      INTEGER NOT NULL DEFAULT 0,
  carried_from   INTEGER REFERENCES sprints(id)
);
CREATE INDEX idx_sprint_items_sprint ON sprint_items(sprint_id);
-- Um item está em no máximo um sprint por vez.
CREATE UNIQUE INDEX idx_sprint_items_open ON sprint_items(card_id) WHERE removed_at IS NULL;

-- Critérios de aceite do item; remover é lógico.
CREATE TABLE criteria (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  card_id        INTEGER NOT NULL REFERENCES cards(id),
  pos            INTEGER NOT NULL,
  text           TEXT NOT NULL,
  checked_at     TEXT,
  checked_by     INTEGER REFERENCES members(id),
  checked_origin TEXT NOT NULL DEFAULT '',
  note           TEXT NOT NULL DEFAULT '',
  note_card_id   INTEGER REFERENCES cards(id),
  created_at     TEXT NOT NULL,
  removed_at     TEXT
);
CREATE INDEX idx_criteria_card ON criteria(card_id, pos);

-- O item não usa o pronto quando em texto (D17): o texto dos cards que viraram
-- itens acima passa a ser o primeiro critério, e o campo fica vazio.
INSERT INTO criteria (card_id, pos, text, created_at)
  SELECT id, 0, TRIM(done_when), created_at FROM cards
  WHERE backlog_at IS NOT NULL AND story_id IS NULL AND TRIM(done_when) <> '';
UPDATE cards SET done_when = ''
  WHERE backlog_at IS NOT NULL AND story_id IS NULL AND done_when <> '';

-- Marcos do roadmap; o sprint do marco é calculado.
CREATE TABLE milestones (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE milestone_epics (
  milestone_id INTEGER NOT NULL REFERENCES milestones(id),
  card_id      INTEGER NOT NULL REFERENCES cards(id),
  PRIMARY KEY (milestone_id, card_id)
);
