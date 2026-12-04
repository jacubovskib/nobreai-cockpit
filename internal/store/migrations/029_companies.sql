-- Empresas: agrupa projetos raiz (sub-projetos herdam a empresa do pai) e
-- define os providers permitidos e a conta do Claude da empresa.
CREATE TABLE companies (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  name              TEXT    NOT NULL,
  color             TEXT    NOT NULL DEFAULT '',
  allowed_providers TEXT    NOT NULL DEFAULT '',
  claude_account    TEXT    NOT NULL DEFAULT '',
  created_at        TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE UNIQUE INDEX idx_companies_name_ci ON companies(lower(name));

ALTER TABLE projects ADD COLUMN company_id INTEGER REFERENCES companies(id) ON DELETE SET NULL;
CREATE INDEX idx_projects_company ON projects(company_id);

-- Empresa inicial Pessoal: todos os providers permitidos, conta padrão (~/.claude).
INSERT INTO companies(name, allowed_providers, claude_account) VALUES ('Pessoal', '', '');

-- Projetos existentes passam a pertencer à empresa Pessoal.
UPDATE projects
   SET company_id = (SELECT id FROM companies WHERE lower(name) = 'pessoal')
 WHERE company_id IS NULL;
