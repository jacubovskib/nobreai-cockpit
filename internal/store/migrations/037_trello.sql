-- Vínculo de um projeto com um quadro do Trello (fatia 1: importar o quadro).
-- Um projeto liga a um quadro e um quadro liga a um projeto. O token fica no
-- chaveiro da conta de plataforma; aqui só entram metadados e mapas.
CREATE TABLE trello_boards (
  project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  account_id INTEGER NOT NULL REFERENCES platform_accounts(id),
  board_id TEXT NOT NULL,
  board_name TEXT NOT NULL DEFAULT '',
  send_enabled INTEGER NOT NULL DEFAULT 0,
  dry_run INTEGER NOT NULL DEFAULT 1,
  conflict_default TEXT NOT NULL DEFAULT 'cockpit',
  conflict_column TEXT NOT NULL DEFAULT '',
  conflict_text TEXT NOT NULL DEFAULT '',
  conflict_people TEXT NOT NULL DEFAULT '',
  imported_at TEXT,
  created_at TEXT NOT NULL,
  UNIQUE(board_id)
);

-- Listas do quadro; col NULL = pendente (os cartões dela não entram).
CREATE TABLE trello_lists (
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  list_id TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  col TEXT,
  is_primary INTEGER NOT NULL DEFAULT 0,
  closed INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(project_id, list_id)
);

-- Membros do quadro e a pessoa do Cockpit que cada um representa.
CREATE TABLE trello_members (
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  member_id TEXT NOT NULL,
  username TEXT NOT NULL DEFAULT '',
  full_name TEXT NOT NULL DEFAULT '',
  assignee TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(project_id, member_id)
);

-- Cartão do Trello ligado a um card; snapshot guarda o último estado visto.
CREATE TABLE trello_cards (
  card_id INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  trello_card_id TEXT NOT NULL UNIQUE,
  list_id TEXT NOT NULL DEFAULT '',
  short_link TEXT NOT NULL DEFAULT '',
  snapshot TEXT NOT NULL DEFAULT '',
  synced_at TEXT NOT NULL
);
CREATE INDEX idx_trello_cards_project ON trello_cards(project_id);
