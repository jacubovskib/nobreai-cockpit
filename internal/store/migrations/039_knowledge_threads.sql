-- Second Brain 2.0 (Fatia 2): threads multi-turno para a aba Conversar.

CREATE TABLE IF NOT EXISTS knowledge_threads (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER REFERENCES projects(id) ON DELETE SET NULL,
    title       TEXT NOT NULL,
    agent       TEXT NOT NULL DEFAULT 'local',
    scopes_json TEXT NOT NULL DEFAULT '{}',
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_knowledge_threads_updated
    ON knowledge_threads(updated_at DESC);

CREATE TABLE IF NOT EXISTS knowledge_thread_messages (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    thread_id      INTEGER NOT NULL REFERENCES knowledge_threads(id) ON DELETE CASCADE,
    role           TEXT NOT NULL CHECK (role IN ('user','assistant')),
    content        TEXT NOT NULL,
    citations_json TEXT NOT NULL DEFAULT '[]',
    block_ids_json TEXT NOT NULL DEFAULT '[]',
    agent          TEXT NOT NULL DEFAULT '',
    cost           TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'pronta',
    error          TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_knowledge_thread_messages_thread
    ON knowledge_thread_messages(thread_id, id);
