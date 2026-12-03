-- Centro de conhecimento, fatia 1 (NAC-78): curadoria do Confluence, registro
-- das varreduras e das perguntas. Tudo é local: nenhuma tabela knowledge_* tem
-- gatilho do servidor do time.

CREATE TABLE knowledge_sources (            -- Fonte
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL CHECK (kind IN ('confluence')),
  site TEXT NOT NULL,                        -- forma normalizada https://host, ex. https://empresa.atlassian.net
  created_at TEXT NOT NULL,
  UNIQUE (kind, site)
);

CREATE TABLE knowledge_interests (          -- itens da base, links e sugestões
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id INTEGER NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
  project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE,  -- NULL = global
  kind TEXT NOT NULL CHECK (kind IN ('espaco','arvore','label','pagina')),
  value TEXT NOT NULL,                       -- chave do espaço, id da página ou label
  space_key TEXT NOT NULL DEFAULT '',        -- label presa a um espaço
  origin TEXT NOT NULL CHECK (origin IN ('base','link','sugestao')),
  status TEXT NOT NULL CHECK (status IN ('ativo','sugerido','recusado')),
  title TEXT NOT NULL DEFAULT '',            -- nome para a tela
  reason TEXT NOT NULL DEFAULT '',           -- por que foi sugerido (fatia 2)
  page_count INTEGER NOT NULL DEFAULT 0,
  over_limit INTEGER NOT NULL DEFAULT 0,     -- páginas que ficaram de fora pelo limite
  last_full_at TEXT,                         -- última reconciliação completa
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
-- IFNULL: no SQLite, NULLs não se repetem num UNIQUE; sem ele, o mesmo item
-- global poderia entrar duas vezes.
CREATE UNIQUE INDEX idx_kinterests_uniq
  ON knowledge_interests(source_id, kind, value, space_key, IFNULL(project_id, 0));

CREATE TABLE knowledge_documents (          -- Documento (página)
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id INTEGER NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,                 -- id da página no Confluence
  title TEXT NOT NULL,
  space_key TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,                         -- link da página, sem âncora
  version INTEGER NOT NULL,                  -- versão guardada
  modified_at TEXT NOT NULL,                 -- data de modificação na origem
  status TEXT NOT NULL CHECK (status IN ('verificado','para_revisar','recusado','sumiu')),
  review_reason TEXT NOT NULL DEFAULT '' CHECK (review_reason IN ('','mudou_muito','fora_da_base')),
  origin TEXT NOT NULL CHECK (origin IN ('base','link','busca')),  -- sugestão aceita é base
  ref_version INTEGER,                       -- versão de referência
  ref_title TEXT NOT NULL DEFAULT '',
  ref_hashes TEXT NOT NULL DEFAULT '[]',     -- [{hash, chars}] dos blocos da referência
  pending TEXT NOT NULL DEFAULT '',          -- versão nova (JSON) enquanto em revisão
  pending_version INTEGER,
  truncated INTEGER NOT NULL DEFAULT 0,
  gone_at TEXT,                              -- quando sumiu da origem
  gone_reason TEXT NOT NULL DEFAULT '' CHECK (gone_reason IN ('','nao_existe','sem_permissao')),  -- 404 ou 403 na leitura
  fetched_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (source_id, external_id)
);

CREATE TABLE knowledge_document_interests ( -- quais itens cobrem a página
  document_id INTEGER NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
  interest_id INTEGER NOT NULL REFERENCES knowledge_interests(id) ON DELETE CASCADE,
  PRIMARY KEY (document_id, interest_id)
);

CREATE TABLE knowledge_blocks (             -- Bloco
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  document_id INTEGER NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
  section_n INTEGER NOT NULL,                -- ordem da seção na página
  section_path TEXT NOT NULL DEFAULT '',     -- Seção: "Arquitetura › Limites"
  section_anchor TEXT NOT NULL DEFAULT '',
  ordinal INTEGER NOT NULL,                  -- posição do bloco na seção
  text TEXT NOT NULL,
  hash TEXT NOT NULL,                        -- sha256 do texto normalizado
  archived INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (document_id, section_n, ordinal)
);

-- Mantido pelo store, na mesma transação que grava os blocos (sem gatilho).
-- Tabela virtual: não sai por cascata, quem apaga blocos apaga antes estas linhas.
CREATE VIRTUAL TABLE knowledge_fts USING fts5(
  title, section, text,                      -- rowid = knowledge_blocks.id
  tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TABLE knowledge_sweeps (             -- registro das varreduras (50 últimas)
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  scope TEXT NOT NULL DEFAULT '',            -- '' = tudo; senão o id do item
  status TEXT NOT NULL CHECK (status IN ('rodando','ok','parcial','erro','sem_conexao','sem_credencial')),
  checked INTEGER NOT NULL DEFAULT 0,
  fetched INTEGER NOT NULL DEFAULT 0,
  added INTEGER NOT NULL DEFAULT 0,
  updated INTEGER NOT NULL DEFAULT 0,
  to_review INTEGER NOT NULL DEFAULT 0,
  removed INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  finished_at TEXT
);

CREATE TABLE knowledge_asks (               -- perguntas (30 últimas)
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
  question TEXT NOT NULL,
  only_verified INTEGER NOT NULL DEFAULT 0,
  agent TEXT NOT NULL,                       -- claude | kiro
  went_to_source INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('buscando','pronta','erro','cancelada')),
  answer TEXT NOT NULL DEFAULT '',
  citations TEXT NOT NULL DEFAULT '[]',      -- [{n, block_id}] validado
  block_ids TEXT NOT NULL DEFAULT '[]',      -- blocos mandados ao agente
  error TEXT NOT NULL DEFAULT '',
  cost TEXT NOT NULL DEFAULT '',             -- "12.340 tokens" ou "0,4 crédito"
  started_at TEXT NOT NULL,
  finished_at TEXT
);

-- knowledge_blocks não precisa de índice próprio: o UNIQUE (document_id,
-- section_n, ordinal) já serve. A ligação tem a chave por document_id; a
-- busca por item (cascata, RemoveInterest, UnlinkMissing) usa este.
CREATE INDEX idx_kdocint_interest ON knowledge_document_interests(interest_id);
CREATE INDEX idx_kdocs_status ON knowledge_documents(status);
