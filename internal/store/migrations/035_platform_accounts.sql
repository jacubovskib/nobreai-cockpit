-- Contas de plataforma (GitHub/Trello): só metadados; o token fica no chaveiro do sistema.
CREATE TABLE platform_accounts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  provider TEXT NOT NULL CHECK(provider IN ('github','trello')),
  name TEXT NOT NULL,
  login TEXT NOT NULL DEFAULT '',
  hint TEXT NOT NULL DEFAULT '',
  storage TEXT NOT NULL CHECK(storage IN ('keychain','file')),
  checked_at TEXT,
  check_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(provider, name)
);

-- Atribuição de uma conta a uma empresa ou a um projeto (exatamente um dos dois).
CREATE TABLE platform_account_links (
  account_id INTEGER NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE,
  company_id INTEGER REFERENCES companies(id) ON DELETE CASCADE,
  project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE,
  CHECK((company_id IS NULL) <> (project_id IS NULL))
);
CREATE UNIQUE INDEX idx_platform_links_company ON platform_account_links(account_id, company_id) WHERE company_id IS NOT NULL;
CREATE UNIQUE INDEX idx_platform_links_project ON platform_account_links(account_id, project_id) WHERE project_id IS NOT NULL;
