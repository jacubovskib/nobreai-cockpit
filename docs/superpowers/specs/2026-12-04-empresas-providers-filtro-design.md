# Empresas, providers permitidos e filtro global — design

Card: NAC-104 (épico) · Histórias: NAC-105, NAC-106, NAC-107 · Data: 2026-12-04

## Intenção

Com o suporte a múltiplas contas do mesmo provider (como as contas do Claude em NAC-101), o próximo passo é organizar o Cockpit em torno de **Empresas**:
- deixar os projetos abaixo da sua empresa;
- escolher **quais providers** (e qual conta do Claude) cada empresa pode usar, bloqueando usos indevidos na plataforma e no terminal;
- **filtrar toda a plataforma** pela empresa selecionada, isolando a visão entre empresas e projetos pessoais.

## Objetivos

- Criar a entidade **Empresa** acima de projetos e grupos (`Empresa → Projeto/Grupo → Sub-projeto/App`), preservando integralmente as regras atuais de sub-projetos e grupos com pasta.
- Criar automaticamente uma empresa inicial **`Pessoal`** na migração (todos os providers permitidos, conta padrão `~/.claude`) e associar a ela os projetos de topo existentes, evitando projetos soltos sem classificação.
- Configurar por empresa quais providers são permitidos (`claude`, `kiro`, `agy`, `codex`) e qual conta do Claude ela usa; projetos da empresa herdam a conta, com opção de sobrescrever num projeto específico.
- Aplicar a restrição de providers/contas em **3 camadas**: UI da plataforma, API do daemon e hooks dos agentes no terminal (`agentcore` para Claude, Kiro e Antigravity).
- Adicionar um seletor de **Empresa** no topo da barra lateral (acima de `Projeto` e `App`), persistido entre aberturas e refletido na URL (`?empresa=`), filtrando **todas** as telas da plataforma (incluindo Sala de controle, Projetos, Terminais, Board, Cards, Worktrees, Analytics, Second Brain e Limites do plano).

## Fora do escopo (desta entrega)

- `company_id` próprio em Prompts, Memórias e Second Brain (itens globais sem projeto continuam visíveis quando uma empresa está selecionada; isolamento estrito de itens sem projeto fica para uma etapa futura).
- Múltiplas contas para Kiro, Codex ou Antigravity (o modelo de empresa guarda `allowed_providers` e `claude_account`, deixando espaço para evoluir para mapa `provider → account` quando outro provider ganhar multi-conta).
- Sincronização de empresas com o servidor do time (`nobre-team`).

## O que não pode acontecer (anti-objetivos)

- Um agente de um provider proibido pela empresa ler, editar arquivos ou rodar comandos no repositório dela — nem pela plataforma, nem pelo terminal do usuário (com hooks ativos).
- Quebrar a hierarquia atual de 2 níveis (`projeto/grupo → sub-projeto/app`), o cálculo de `ProjectForLocation` / worktrees ou o `contas.map` do gancho do zsh.
- Perder histórico (cards, sessões, uso) ao mover um projeto de uma empresa para outra.
- Apagar projetos ou pastas no disco ao excluir uma empresa.

---

## Modelo de Dados

### Migração `029_companies.sql`

> **Atenção na implementação:** confirmar o próximo número livre de migração depois que `028_plan_limits_account.sql` (atual na `main`) e eventuais worktrees forem mesclados.

```sql
CREATE TABLE companies (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  name              TEXT    NOT NULL,
  color             TEXT    NOT NULL DEFAULT '',
  allowed_providers TEXT    NOT NULL DEFAULT '', -- JSON array, ex. ["claude","kiro"]; vazio = todos permitidos
  claude_account    TEXT    NOT NULL DEFAULT '', -- nome em accounts.Registry; vazio = conta padrão (~/.claude)
  created_at        TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE UNIQUE INDEX idx_companies_name_ci ON companies(lower(name));

ALTER TABLE projects ADD COLUMN company_id INTEGER REFERENCES companies(id) ON DELETE SET NULL;
CREATE INDEX idx_projects_company ON projects(company_id);

-- Empresa inicial Pessoal: todos os providers permitidos, conta padrão.
INSERT INTO companies(name, allowed_providers, claude_account) VALUES ('Pessoal', '', '');

-- Projetos existentes passam a pertencer à empresa Pessoal (mantendo company_id anulável no schema).
UPDATE projects SET company_id = (SELECT id FROM companies WHERE lower(name) = 'pessoal') WHERE company_id IS NULL;
```

### Regras de hierarquia (`internal/store`)

- `domain.Company`: `{ ID, Name, Color, AllowedProviders []string, ClaudeAccount string, CreatedAt }`.
  - `AllowedProviders` vazio/nil significa **todos os providers permitidos**.
- `domain.Project` ganha `CompanyID *int64`.
- **Invariante pai → filhos** (mesma regra aplicada a `capture` em `internal/store/projects.go` e `family.go`):
  - Somente projetos de topo (`parent_id IS NULL`) têm `company_id` editável diretamente.
  - Ao alterar `company_id` de um projeto de topo, todos os seus sub-projetos (`parent_id = p.id`) recebem o mesmo `company_id` na mesma transação.
  - Ao ligar um projeto a um pai (`MoveProject`, `CreateBatch`, `AddSubproject`), ele herda automaticamente o `company_id` do pai.
  - Ao desligar um sub-projeto do pai, ele mantém o `company_id` que já tinha (podendo depois ser movido para outra empresa).
- **Exclusão segura:**
  - `DeleteCompany(id)` recusa se ainda houver projetos com `company_id = id` (`409 Conflict`, explicando quantos projetos precisam ser movidos ou desligados antes).
  - `accounts.Registry.Remove(name)` também recusa se alguma empresa usar `claude_account == name`.

### Herança da conta do Claude (`internal/accounts`)

Ordem de precedência para resolver a conta efetiva do Claude de um projeto:
1. Override explícito no projeto (`Registry.Projects[projectID]`);
2. Override explícito no projeto pai (`parent_id`);
3. `company.ClaudeAccount` da empresa do projeto;
4. Conta padrão (`~/.claude`).

Mudanças necessárias:
- `accounts.ProjectRef` ganha `CompanyAccount string`.
- `Registry.Effective(id, byID)` consulta o projeto, o pai, depois `CompanyAccount`, depois `DefaultName`.
- `server.RefreshAccountMap()` e `writeMap()` populam `CompanyAccount` a partir de `ListCompanies()`.
- Toda alteração em `company.claude_account` ou `project.company_id` dispara `RefreshAccountMap()` para regerar `~/.config/nobreai-cockpit/contas.map` (mantendo o gancho do zsh sincronizado).

---

## Política de Providers e Bloqueio em 3 Camadas

Função pura de domínio `domain.ResolveCompanyPolicy(projectID, projects, companies, reg)` retorna:
- `Company *domain.Company`
- `AllowedProviders []string` (vazio = todos permitidos)
- `Allows(agent string) bool`
- `ClaudeAccount string`

### Camada 1 — UI da Plataforma

- **Novo terminal (`web/src/pages/terminals/NewTerminal.tsx`):**
  - Ao selecionar um projeto, verifica os providers permitidos pela empresa dele.
  - Providers não permitidos ficam desabilitados com indicação clara (`não permitido em <Empresa>`); nunca são pré-selecionados.
  - Quando `claude` está selecionado, mostra qual conta será usada (ex.: `conta: empresa-x`).
- **Continuar card (`web/src/pages/card/ContinuePanel.tsx`):**
  - Desabilita agentes não permitidos pela empresa do card e escolhe como padrão o primeiro permitido + instalado (respeitando `lastAgent` somente se ainda for permitido).
- **Second Brain — Pergunte (`web/src/pages/knowledge/Ask.tsx`):**
  - Quando o escopo aponta para projeto/empresa, respeita os providers permitidos e usa a conta do Claude da empresa.
- **Limites do plano (`web/src/pages/PlanLimits.tsx`, `web/src/pages/terminals/PlanStrip.tsx`):**
  - Com uma empresa selecionada no filtro, mostra apenas as contas do Claude usadas por ela (empresa + eventuais overrides de projetos dela); oculta a faixa de limites do Claude se a empresa não permite Claude.

### Camada 2 — API do Daemon

- `POST /api/terminals` (`internal/api/terminals.go`): resolve o projeto por `card_key`/`resume_key` ou `dir`; se pertence a empresa e `!policy.Allows(in.Agent)`, responde `403 Forbidden` com mensagem clara (`"A empresa <X> não permite o provider <agente>. Permitidos: ..."`).
- `POST /api/cards/{key}/continue` (`internal/api/continue.go`): mesma verificação antes de iniciar terminal ou processo em segundo plano.
- `POST /api/knowledge/ask` (`internal/api/knowledge.go`): valida o provider escolhido contra a empresa do projeto e aplica a conta do Claude no `AgentEnv`.

### Camada 3 — Hooks no Terminal (`internal/agentcore`)

Centralizado em `internal/agentcore/core.go` para cobrir **Claude Code**, **Kiro** e **Antigravity (`agy`)** de uma vez:

1. `cmd/nobre/hook.go` garante que `CLAUDE_CONFIG_DIR` chegue em `HookCall.Env`.
2. Quando o evento ocorre dentro de um projeto cadastrado cuja empresa restringe providers ou define conta do Claude:
   - **Violação de provider:** `c.d.Name()` não está em `company.AllowedProviders`.
   - **Violação de conta (Claude):** `c.d.Name() == "claude"` e a pasta `CLAUDE_CONFIG_DIR` da sessão não corresponde à conta efetiva do projeto/empresa (respeitando o comportamento atual quando nenhuma conta extra está cadastrada).
3. **Resposta do hook:**
   - `Started` / `Prompt`: injeta aviso claro no contexto com o motivo e como corrigir; no `claude` (`UserPromptSubmit`), retorna bloqueio direto (`decision: "block"`).
   - `ToolBefore` (`PreToolUse`): retorna `r.Block` — negação dura de toda ferramenta em **todos os 3 adaptadores** (`claude` → `permissionDecision: deny`, `kiro` → `exit 2`, `agy` → `decision: deny`).
   - Em falha de comunicação com o daemon, o hook falha aberto (nunca trava o CLI do usuário).

---

## Filtro Global por Empresa na Plataforma

### Barra lateral (`web/src/app/Layout.tsx`)

Seletor de **Empresa** no topo, acima de `Projeto` e `App`:
- Opções: `Todas as empresas`, cada empresa ordenada por nome (com `Pessoal` disponível desde o início) e `Sem empresa` (exibida quando existir algum projeto com `company_id == null`).
- **Cascata:** escolher uma empresa filtra o dropdown `Projeto` apenas para os projetos raiz daquela empresa e limpa `?projeto=`/`?app=` se o projeto atual for de outra empresa.
- **URL + persistência:** usa `?empresa=<id>` (ou `?empresa=none` para Sem empresa) preservada em todos os links (`withProject` / `useWithProject`), e salva a última seleção no `localStorage` (`nobre.company`) para restaurar ao abrir a raiz `/` sem query string.

### Hook de escopo (`web/src/app/project.ts`)

`useProjectFilter()` (mantendo compatibilidade de assinatura e ampliando o retorno) passa a devolver:
- `companyId: number | 'none' | null`, `company: Company | null`, `setCompanyId(...)`
- `visibleProjects: Project[]`
- `ids: number[] | null`:
  - Com projeto/app selecionado → `effectiveIds(list, root, app)` (como hoje);
  - Sem projeto, mas com empresa selecionada → todos os IDs de projetos (e sub-projetos) pertencentes àquela empresa;
  - Em `Todas as empresas` + `Todos os projetos` → `null`.

### Cobertura tela por tela

- **Sala de controle (`ControlRoom.tsx` + `internal/api/overview.go`):** `GET /api/overview` passa a aceitar `?company_id=` e `?project_id=`, filtrando `Active`, `Today` (custos, tokens, créditos, cards em andamento, agentes ativos), `Alerts`, `NoCard` e `Events` pelo escopo. Alertas globais de sistema/integração aparecem em "Todas" ou quando dizem respeito a um provider/conta da empresa.
- **Limites do plano (`PlanLimits.tsx`, `PlanStrip.tsx`):** filtrados pelas contas da empresa ativa.
- **Projetos (`Projects.tsx`):** filtra pela empresa selecionada (em "Todas", exibe o selo/nome da empresa de cada projeto).
- **Board, Cards, NewTask:** filtrados via `ids`; `NewTask` limita projetos e épicos ao escopo da empresa selecionada.
- **Terminais (`Terminals.tsx`):** filtra grade de tiles, abas de projetos e projetos selecionáveis em `NewTerminal` pela empresa selecionada.
- **Worktrees:** filtrado via `ids`.
- **Analytics (`Analytics.tsx` + `internal/api/usage.go`):** suporta filtro por `company_id` (além de `project_id`) nas agregações de custo/uso.
- **Prompts & Memórias:** filtram itens de projetos da empresa + mantêm itens globais (`project_id == null`) visíveis.
- **Second Brain (`Ask`, `Base`, `Curation`, `Review`):** todas as 4 abas respeitam o filtro por empresa (`ids` + itens globais), incluindo `Review.tsx`.
- **Configuração (`Config.tsx`):**
  - Nova seção **Empresas** (criar/editar/excluir empresa, marcar providers permitidos, escolher conta padrão do Claude, ver contagem e projetos ligados).
  - Seção **Projetos** mostra/edita a empresa de cada projeto raiz (e permite filtrar ou agrupar por empresa).
  - `AddProject` permite escolher a empresa já no cadastro do projeto/grupo (padrão: empresa ativa no filtro ou `Pessoal`).

---

## Quebra em Histórias (Fatias)

1. **História 1 — Empresas e projetos abaixo da empresa (banco, API e Configuração)**
   - Migração `029_companies.sql` (com empresa inicial `Pessoal` e backfill de projetos existentes), store, propagação pai→filho, API `/api/companies` e `company_id` em projetos, seção **Configuração › Empresas** e associação em Projetos/`AddProject`.
2. **História 2 — Providers e contas permitidos por empresa (UI, API e Hooks)**
   - `ResolveCompanyPolicy`, herança de conta da empresa em `accounts.Registry` e `contas.map`, validação `403` em `terminals`/`continue`/`knowledge`, bloqueio em `agentcore` (Claude, Kiro e Antigravity) e adaptação da UI (`NewTerminal`, `ContinuePanel`, `Ask`, `PlanLimits`/`PlanStrip`).
3. **História 3 — Filtro global por empresa em toda a plataforma**
   - Seletor em cascata na barra lateral (`Empresa → Projeto → App`) com persistência, evolução de `useProjectFilter`, suporte a `company_id` em `/api/overview` e Analytics, e filtro aplicado em todas as telas (`ControlRoom`, `Projects`, `Terminals`, `Board`, `Cards`, `Worktrees`, `Analytics`, `Prompts`, `Memories`, `Second Brain` incluindo `Review`, e `PlanLimits`).

## Decisões do usuário

- Hierarquia `Empresa → Projeto/Grupo → App` (mantendo grupos com pasta e sub-projetos).
- Por empresa: lista de providers permitidos + conta padrão do Claude (projetos herdam, podendo sobrescrever).
- Bloqueio nas 3 camadas: UI, API e hooks no terminal.
- Filtro de empresa cobre tudo que tem projeto; itens globais (Prompts, Memórias, Second Brain sem projeto) seguem visíveis por enquanto; seleção de empresa persistida entre aberturas.
- Migração já cria a empresa inicial `Pessoal`.
- Organização no board: 1 épico + 3 histórias; aguardar commit das mudanças locais de `028_plan_limits_account.sql` na `main` antes de iniciar a implementação.
