-- nobre:foreign_keys=off
-- Second Brain 2.0 (NAC-100): fontes multi-origem, metadados ricos,
-- visibilidade para agentes, grafo de conexões e pastas monitoradas de repo.

CREATE TABLE knowledge_sources_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL CHECK (kind IN ('confluence','native','file','repo_folder','web_clip','cockpit_card','notion','drive','fireflies')),
  site TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (kind, site)
);
INSERT INTO knowledge_sources_new(id, kind, site, created_at)
  SELECT id, kind, site, created_at FROM knowledge_sources;
DROP TABLE knowledge_sources;
ALTER TABLE knowledge_sources_new RENAME TO knowledge_sources;

CREATE TABLE knowledge_documents_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id INTEGER NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,
  title TEXT NOT NULL,
  space_key TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,
  version INTEGER NOT NULL,
  modified_at TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('verificado','para_revisar','recusado','sumiu')),
  review_reason TEXT NOT NULL DEFAULT '' CHECK (review_reason IN ('','mudou_muito','fora_da_base','importado','conflito','destilado')),
  origin TEXT NOT NULL CHECK (origin IN ('base','link','busca','native','file','repo_folder','web_clip','cockpit_card')),
  ref_version INTEGER,
  ref_title TEXT NOT NULL DEFAULT '',
  ref_hashes TEXT NOT NULL DEFAULT '[]',
  pending TEXT NOT NULL DEFAULT '',
  pending_version INTEGER,
  truncated INTEGER NOT NULL DEFAULT 0,
  gone_at TEXT,
  gone_reason TEXT NOT NULL DEFAULT '' CHECK (gone_reason IN ('','nao_existe','sem_permissao')),
  fetched_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  doc_kind TEXT NOT NULL DEFAULT 'externo' CHECK (doc_kind IN ('adr','reuniao','spec','regra','externo','card','nota')),
  agent_visibility TEXT NOT NULL DEFAULT 'rag' CHECK (agent_visibility IN ('auto','rag','human')),
  path_glob TEXT NOT NULL DEFAULT '',
  sync_scope TEXT NOT NULL DEFAULT 'local' CHECK (sync_scope IN ('local','git_repo','team')),
  project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
  summary TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  origin_ref TEXT NOT NULL DEFAULT '',
  metadata_json TEXT NOT NULL DEFAULT '{}',
  used_sessions INTEGER NOT NULL DEFAULT 0,
  used_cards INTEGER NOT NULL DEFAULT 0,
  UNIQUE (source_id, external_id)
);
INSERT INTO knowledge_documents_new(
  id, source_id, external_id, title, space_key, url, version, modified_at, status,
  review_reason, origin, ref_version, ref_title, ref_hashes, pending, pending_version,
  truncated, gone_at, gone_reason, fetched_at, created_at
)
SELECT
  id, source_id, external_id, title, space_key, url, version, modified_at, status,
  review_reason, origin, ref_version, ref_title, ref_hashes, pending, pending_version,
  truncated, gone_at, gone_reason, fetched_at, created_at
FROM knowledge_documents;
DROP TABLE knowledge_documents;
ALTER TABLE knowledge_documents_new RENAME TO knowledge_documents;

CREATE INDEX idx_kdocs_status ON knowledge_documents(status);
CREATE INDEX idx_kdocs_project ON knowledge_documents(project_id);
CREATE INDEX idx_kdocs_kind ON knowledge_documents(doc_kind);
CREATE INDEX idx_kdocs_vis ON knowledge_documents(agent_visibility);

CREATE TABLE knowledge_links (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  from_doc_id INTEGER NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
  to_doc_id INTEGER REFERENCES knowledge_documents(id) ON DELETE CASCADE,
  to_card_key TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'relates_to' CHECK (kind IN ('relates_to','supersedes','linked_card')),
  created_at TEXT NOT NULL,
  CHECK ((to_doc_id IS NOT NULL AND to_card_key = '') OR (to_doc_id IS NULL AND to_card_key <> ''))
);
CREATE INDEX idx_klinks_from ON knowledge_links(from_doc_id);
CREATE INDEX idx_klinks_to_doc ON knowledge_links(to_doc_id);
CREATE INDEX idx_klinks_to_card ON knowledge_links(to_card_key);

CREATE TABLE knowledge_repo_folders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  rel_path TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  doc_count INTEGER NOT NULL DEFAULT 0,
  last_synced_at TEXT,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE (project_id, rel_path)
);
CREATE INDEX idx_krepofolders_project ON knowledge_repo_folders(project_id);
