# Contas do Claude por projeto — plano de implementação

> **Para agentes:** SUB-SKILL OBRIGATÓRIA: use superpowers:subagent-driven-development (recomendado) ou superpowers:executing-plans para executar tarefa por tarefa. Os passos usam checkbox (`- [ ]`).

**Objetivo:** cadastrar N contas de assinatura do Claude, ligar cada projeto a uma conta e garantir que o Claude Code rode com a conta do projeto dentro e fora do Cockpit, recusando prompts quando a conta não for a do projeto.

**Arquitetura:** cada conta é uma pasta de configuração do Claude Code (`CLAUDE_CONFIG_DIR`). A conta padrão é sempre a do `~/.claude` e nunca recebe a variável. Um pacote novo, `internal/accounts`, concentra a regra pura: resolver a conta de uma pasta, o arquivo de mapa do zsh, a cópia seletiva e o bloco do `~/.zshrc`. O store guarda contas e ligações. O daemon aplica a conta nos terminais, recebe a pasta da conta pelo hook e pela status line e recusa prompts de conta errada. A web faz tudo, e o CLI chama as mesmas rotas.

**Stack:** Go (daemon `nobred`, CLI `nobre`, SQLite modernc), React 18 + TanStack Query + Vitest (web), zsh.

**Spec:** `docs/superpowers/specs/2026-12-04-contas-claude-por-projeto-design.md`. Leia junto com este plano.

## Restrições globais

- Projeto em pt-BR: código com comentários, mensagens, textos de UI e docs em português.
- **Sem nenhuma conta cadastrada, o comportamento é idêntico ao de hoje.** Nenhuma variável nova nos terminais, nenhuma recusa, medidor igual.
- A conta padrão é a do `~/.claude`. Não existe trocar a padrão. Ela nunca recebe `CLAUDE_CONFIG_DIR`.
- Credenciais do Claude nunca vão para o banco, os logs ou as respostas da API. O Cockpit guarda só o caminho da pasta e lê o status pelo `claude auth status --json` (só os campos `loggedIn`, `email`, `orgName` e `subscriptionType`).
- Pastas novas são criadas com permissão 0700 em `~/.nobre/contas/<nome>` (o usuário pode escolher outra).
- O nome da conta é único e casa com `^[a-z0-9][a-z0-9-]{0,31}$`.
- O hook continua falhando aberto: daemon fora, prazo estourado ou erro deixam o prompt passar.
- Migração: use o próximo número livre **depois** dos branches abertos. Hoje a 028 é do `feat/jira-fatia-1`, então esta é a `029_contas.sql`. Antes de criar, confira com `git worktree list` e `ls .worktrees/*/internal/store/migrations`.
- Só zsh. Só contas de assinatura (`kind = 'subscription'`). Kiro e Codex não são afetados.

## Foco da revisão

1. **Projeto sem conta, dentro de um grupo com conta:** herda a conta do grupo. Subir a árvore até achar uma conta, senão usar a padrão. Teste em `TestEffectiveAccountHerdaDoGrupo` (tarefa 2).
2. **Pasta com nome de prefixo parecido** (`/w/cliente` contra `/w/cliente-x`): não pode casar. O limite de diretório vale no Go e no zsh. Testes em `TestResolveLimiteDeDiretorio` (tarefa 3) e `TestShellInitPrefixoParecido` (tarefa 9).
3. **`CLAUDE_CONFIG_DIR` exportado à mão pelo usuário:** o gancho do zsh não mexe. Teste em `TestShellInitNaoMexeNoValorDoUsuario` (tarefa 9).
4. **Pasta da conta com barra final, `~` ou symlink** (`~/.nobre/contas/empresa/` contra o caminho absoluto que o hook manda): precisa ser normalizada nos dois lados, senão a conta não casa e o prompt é recusado. Teste em `TestAccountForDirNormaliza` (tarefa 2).
5. **Conta removida com sessão viva, ou daemon reiniciado no meio:** remover recusa quando há projeto ligado. Sessão de conta não cadastrada em projeto da conta padrão passa e gera alerta. Testes em `TestDeleteAccountRecusaComProjeto` (tarefa 2) e `TestPromptContaDesconhecidaEmProjetoPadraoPassa` (tarefa 5).

---

### Tarefa 1: verificar ao vivo que as pastas separam os logins

Esta tarefa vem antes do resto. Se a separação falhar, pare e avise o usuário (`nobre ask`).

**Arquivos:**
- Criar: `scripts/verificar-contas.sh`
- Modificar: `docs/superpowers/specs/2026-12-04-contas-claude-por-projeto-design.md` (seção nova "Resultado da verificação", no fim)

- [ ] **Passo 1: escrever `scripts/verificar-contas.sh`**

O script cria uma pasta temporária e roda `CLAUDE_CONFIG_DIR=<tmp> claude auth status --json` e `claude auth status --json`. Ele imprime só `loggedIn`, `configDirectory`, `orgName` e `subscriptionType` de cada um e sai com código diferente de zero se a pasta vazia responder `loggedIn: true`. Com `--com-login`, roda `CLAUDE_CONFIG_DIR=<tmp> claude auth login --claudeai` (interativo) e depois confirma que o `~/.claude` continua `loggedIn: true` com a mesma `orgName` de antes. Funciona igual no Linux e no macOS.

- [ ] **Passo 2: rodar sem `--com-login` no Linux**

Run: `sh scripts/verificar-contas.sh`
Esperado: pasta vazia com `loggedIn: false`, `~/.claude` com `loggedIn: true`, saída 0. (Isso já foi visto em 2026-12-04 com o Claude Code 2.1.336.)

- [ ] **Passo 3: registrar o resultado na spec e pedir a parte com login**

Escreva na seção "Resultado da verificação" a versão do Claude Code e a saída. Rode `nobre test "No Linux e no Mac: sh scripts/verificar-contas.sh --com-login (faça login com a outra conta) e confira que a conta original continua logada"`. A verificação com login é do usuário. O resto do plano segue, porque o status por pasta já é suportado pelo `claude auth status`.

- [ ] **Passo 4: commit**

```bash
git add scripts/verificar-contas.sh docs/superpowers/specs/2026-12-04-contas-claude-por-projeto-design.md
git commit -m "chore: script que verifica a separação dos logins por pasta (NAC-101)"
```

---

### Tarefa 2: conta no domínio e no banco

**Arquivos:**
- Criar: `internal/store/migrations/029_contas.sql`, `internal/store/accounts.go`, `internal/store/accounts_test.go`
- Modificar: `internal/domain/types.go` (tipo `Account`; `AccountID *int64` em `Project` e `Session`), `internal/store/projects.go` (`ListProjects`/`getProjectTx` leem `account_id`), `internal/store/sessions.go` (`sessionCols` com `account_id`)

**Interfaces:**
- Produz:
  - `domain.Account{ID int64; Name string; ConfigDir string; Default bool; Kind string; CreatedAt time.Time}` com tags JSON `id,name,config_dir,default,kind,created_at`.
  - `func NormalizeDir(dir string) string` em `internal/store/accounts.go`: expande `~`, `filepath.Clean`, tira a barra final e resolve symlinks quando o caminho existe.
  - `func (s *Store) EnsureDefaultAccount(name, configDir string) (domain.Account, error)`: cria a padrão se não existir e copia para ela todas as linhas de `plan_limits` e as sessões `agent='claude'` com `account_id IS NULL`. Se já existir, devolve a existente sem mudar nada.
  - `func (s *Store) CreateAccount(name, configDir string) (domain.Account, error)`: exige que a padrão exista (`ErrNoDefaultAccount`). Nome inválido dá `ErrAccountName`, e nome ou pasta repetidos dão `ErrAccountExists`.
  - `func (s *Store) ListAccounts() ([]domain.Account, error)`: a padrão primeiro, depois por nome.
  - `func (s *Store) GetAccount(id int64) (domain.Account, error)`
  - `func (s *Store) DeleteAccount(id int64) error`: `ErrAccountInUse` se algum projeto tem `account_id = id`. `ErrDefaultAccount` na padrão quando existem outras contas.
  - `func (s *Store) AccountForDir(configDir string) (*domain.Account, error)`: `""` = a padrão. Compara com `NormalizeDir` dos dois lados. nil quando não acha.
  - `func (s *Store) SetProjectAccount(projectID int64, accountID *int64) error`
  - `func (s *Store) EffectiveAccount(projectID *int64) (*domain.Account, error)`: sobe por `parent_id` até achar uma conta. Sem conta no caminho, devolve a padrão. Sem nenhuma conta cadastrada, devolve nil.
  - `func (s *Store) SetSessionAccount(sessionID string, accountID *int64) error`
  - Erros exportados: `ErrNoDefaultAccount`, `ErrAccountName`, `ErrAccountExists`, `ErrAccountInUse`, `ErrDefaultAccount`.

- [ ] **Passo 1: escrever os testes que falham** em `internal/store/accounts_test.go` (use `newTestStore`):
  - `TestEnsureDefaultAccountAdotaLeiturasAntigas`: grava uma leitura em `plan_limits` sem conta, chama `EnsureDefaultAccount("pessoal", home+"/.claude")`, e `LatestPlanLimitsFor(acc.ID)` (tarefa 4 cria essa função; aqui confira direto no SQL `SELECT COUNT(*) FROM plan_limits WHERE account_id=?`) dá 1.
  - `TestCreateAccountExigePadrao`: sem padrão, dá `ErrNoDefaultAccount`.
  - `TestCreateAccountNomeInvalido`: `"Empresa X"` dá `ErrAccountName`. `"empresa"` passa. Repetir `"empresa"` dá `ErrAccountExists`.
  - `TestAccountForDirNormaliza`: conta em `<tmp>/contas/empresa`. `AccountForDir(<tmp>/contas/empresa/)` e `AccountForDir` de um symlink para ela acham a conta. `AccountForDir("")` acha a padrão.
  - `TestEffectiveAccountHerdaDoGrupo`: grupo G com conta "empresa", filho F sem conta, então `EffectiveAccount(&F.ID)` dá "empresa". Projeto solto P dá "pessoal". Com zero contas, dá nil.
  - `TestDeleteAccountRecusaComProjeto`: dá `ErrAccountInUse`. Depois de `SetProjectAccount(p, nil)`, apaga.
- [ ] **Passo 2:** `go test ./internal/store -run 'Account' -count=1`. Esperado: FAIL (não compila).
- [ ] **Passo 3: migração `029_contas.sql`**

```sql
CREATE TABLE accounts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  config_dir TEXT NOT NULL UNIQUE,          -- caminho normalizado (NormalizeDir)
  is_default INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL DEFAULT 'subscription' CHECK (kind IN ('subscription')),
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX accounts_one_default ON accounts(is_default) WHERE is_default = 1;
ALTER TABLE projects ADD COLUMN account_id INTEGER REFERENCES accounts(id);
ALTER TABLE sessions ADD COLUMN account_id INTEGER REFERENCES accounts(id);
ALTER TABLE plan_limits ADD COLUMN account_id INTEGER REFERENCES accounts(id);
```

Confira se `plan_limits` tem um UNIQUE em `(window, resets_at)`. Se tiver, recrie a tabela com `account_id` na chave, porque duas contas podem ter o mesmo `resets_at`. Nenhuma tabela nova recebe gatilho do servidor do time: contas são locais.
- [ ] **Passo 4: implementar** as funções acima em `internal/store/accounts.go` e as colunas novas no domínio, em `projects.go` e em `sessions.go`.
- [ ] **Passo 5:** `go test ./internal/store -count=1`. Esperado: PASS (a suíte inteira do store, para pegar `sessionCols`).
- [ ] **Passo 6: commit** `feat(store): contas do Claude e ligação com projetos e sessões (NAC-101)`.

---

### Tarefa 3: pacote `internal/accounts` (resolução e mapa) e conta nos terminais

**Arquivos:**
- Criar: `internal/accounts/resolve.go`, `internal/accounts/resolve_test.go`, `internal/accounts/mapfile.go`, `internal/accounts/mapfile_test.go`
- Modificar: `internal/api/terminals.go` (`createTerminal`), `internal/api/continue.go` (segundo plano e Terminal externo), `internal/knowledge/runner.go` (`AgentEnv`) e o lugar onde a pergunta do Conhecimento monta o ambiente, `internal/api/server.go` (regravar o mapa)

**Interfaces:**
- Consome: `Store.EffectiveAccount`, `Store.ProjectForLocation`, `Store.ListAccounts` (tarefa 2).
- Produz:
  - `const EnvVar = "CLAUDE_CONFIG_DIR"`
  - `func EnvFor(acc *domain.Account) (value string, set bool)`: `set=false` para nil ou para a padrão.
  - `func DefaultMapPath() string` = `$XDG_CONFIG_HOME/nobreai-cockpit/contas.map` (padrão `~/.config`).
  - `type MapEntry struct{ ProjectDir, ConfigDir string }`: `ConfigDir` vazio = conta padrão.
  - `func WriteMap(path string, entries []MapEntry) error`: arquivo 0600 com uma linha `<ProjectDir>\t<ConfigDir>` por entrada, ordenado do caminho mais longo para o mais curto. Escrita atômica (temporário + rename). Sem contas, apaga o arquivo.
  - `func (s *server) accountFor(dir string) *domain.Account`: projeto pela localização (`ProjectForLocation` com `Locate`, igual ao hook), depois `EffectiveAccount`. Erro ou sem contas devolve nil.
  - `func (s *server) applyAccount(env []string, dir string) []string`: `setEnv(env, EnvVar, v)` quando `EnvFor` manda definir. Quando não manda, **tira** qualquer `CLAUDE_CONFIG_DIR` herdado.
  - `func (s *server) rewriteAccountMap()`: monta as entradas de todos os projetos com pasta (conta efetiva de cada um) e chama `WriteMap`. Erro só é logado. Chamada no início do daemon e depois de toda mudança em contas, projetos ou ligações.

- [ ] **Passo 1: testes que falham**
  - `TestEnvForPadraoNaoDefine` e `TestEnvForOutraDefine` em `resolve_test.go`.
  - `TestWriteMapOrdemEPermissao`: arquivo 0600, linha de `/w/a/b` antes de `/w/a`, e lista vazia apaga o arquivo.
  - Em `internal/api/terminals_test.go`: `TestCreateTerminalUsaContaDoProjeto` (o projeto em `<tmp>/repo` ligado a "empresa" faz o `Env` do `StartSpec` ter `CLAUDE_CONFIG_DIR=<pasta da empresa>`; use um `Terminals` falso ou leia o env do processo com `env` como agente). `TestCreateTerminalContaPadraoTiraVariavel` (a requisição com `env: {CLAUDE_CONFIG_DIR: "/x"}` num projeto da padrão termina sem a variável). `TestCreateTerminalSemContasIgualHoje` (sem contas, um `CLAUDE_CONFIG_DIR` vindo do `nobre run` continua passando como hoje).
  - `TestResolveLimiteDeDiretorio`: projeto `/w/cliente` com "empresa"; um terminal em `/w/cliente-x` não recebe a conta.
- [ ] **Passo 2:** `go test ./internal/accounts ./internal/api -run 'EnvFor|WriteMap|Terminal.*Conta|Limite' -count=1`. Esperado: FAIL.
- [ ] **Passo 3: implementar.** Precedência: a conta do projeto vence o `CLAUDE_CONFIG_DIR` da requisição (`applyAccount` roda depois do laço de `in.Env`), **mas só quando há contas cadastradas**. No Continuar externo, a variável entra no mapa `env` passado a `launch.TerminalArgvWith`, junto do `NOBRE_RESUME`. Para o Conhecimento, acrescente um parâmetro `configDir string` a `AgentEnv(environ []string, path, configDir string)`: com valor, define a variável; vazio, tira a herdada. Quem chama passa a conta do projeto da pergunta, ou a padrão.
- [ ] **Passo 4:** `go test ./internal/accounts ./internal/api ./internal/knowledge -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat: terminais, Continuar e Conhecimento abrem com a conta do projeto (NAC-101)`.

---

### Tarefa 4: conta da sessão e medidor por conta

**Arquivos:**
- Modificar: `cmd/nobre/hook.go`, `cmd/nobre/statusline.go`, `internal/agentcore/start.go` (ou onde a sessão nasce em `c.session`), `internal/api/planlimits.go`, `internal/store/planlimits.go`, `internal/domain/planlimits.go`
- Testes: `cmd/nobre/hook_test.go`, `cmd/nobre/statusline_test.go`, `internal/agentcore/*_test.go`, `internal/api/planlimits_test.go`, `internal/store/planlimits_test.go`

**Interfaces:**
- Consome: `Store.AccountForDir`, `Store.SetSessionAccount` (tarefa 2).
- Produz:
  - O `nobre hook` repassa `CLAUDE_CONFIG_DIR` em `call.Env` (chave `CLAUDE_CONFIG_DIR`, só quando a variável existe), junto do `NOBRE_RESUME`.
  - O `nobre statusline` acrescenta ao JSON enviado o campo `"config_dir": "<valor de CLAUDE_CONFIG_DIR>"` (vazio quando ausente). O `--enviar` herda o ambiente.
  - `domain.PlanReading.AccountID *int64`
  - `func (s *Store) LatestPlanLimitsFor(accountID *int64) (map[string]domain.PlanWindowState, error)` e `PlanLimitsHistoryFor(accountID *int64, window string, since time.Time)`. As funções antigas viram `...For(nil)`.
  - `GET /api/plan-limits` continua com o mesmo formato quando não há contas. Com contas, acrescenta `"accounts": [{ "id", "name", "five_hour", "seven_day", "history" }]`, uma entrada por conta, a padrão primeiro. Os campos do topo (`five_hour`, `seven_day`, `history`) passam a ser os da conta padrão.
  - Alerta de limite com contas: `"Conta <nome>: " + texto atual`.
- [ ] **Passo 1: testes que falham**
  - `TestHookRepassaConfigDir` (com `getenv` falso devolvendo `/c/empresa`, o `HookCall.Env` enviado tem a chave).
  - `TestStatuslineEnviaConfigDir`.
  - `TestSessaoGuardaContaPeloHook` (no agentcore: SessionStart com `Env["CLAUDE_CONFIG_DIR"]` da conta "empresa" grava `sessions.account_id`; sem a chave, grava a padrão; pasta desconhecida grava NULL e gera o alerta `Kind: "account_unknown"`).
  - `TestPlanLimitsPorConta` (duas leituras com o mesmo `resets_at` em contas diferentes não se misturam).
  - `TestGetPlanLimitsSemContasMesmoFormato` (resposta sem a chave `accounts`).
- [ ] **Passo 2:** rode os testes. Esperado: FAIL.
- [ ] **Passo 3: implementar.** A conta da sessão é gravada no início (`Started`) e, se ainda estiver NULL, no primeiro evento que trouxer a chave. Só para `agent == "claude"`. O POST de limites resolve `config_dir` com `AccountForDir`. Pasta desconhecida, com contas cadastradas, descarta a leitura (com log) e não suja a conta padrão.
- [ ] **Passo 4:** `go test ./cmd/nobre ./internal/agentcore ./internal/api ./internal/store -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat: sessão e limites do plano sabem a conta do Claude (NAC-101)`.

---

### Tarefa 5: recusa de prompt com conta errada

**Arquivos:**
- Modificar: `internal/agentcore/event.go` (`Reply.RefusePrompt *Decision`), `internal/agentcore/core.go` (caso `Prompt`), `internal/adapter/claude/render.go`
- Criar: `internal/agentcore/account.go`, `internal/agentcore/account_test.go`

**Interfaces:**
- Consome: `sessions.account_id` (tarefa 4), `Store.EffectiveAccount`, `Store.ListAccounts`, `Store.EffectiveProject`.
- Produz: `func (c *Core) accountRefusal(sess domain.Session) string`, que devolve o motivo ou "".

Regra (spec, "Recusa por conta errada"):
- Não recusa quando: não há contas cadastradas, a sessão não é do Claude, a sessão não tem projeto, a conta efetiva do projeto é igual à da sessão, ou a sessão é de conta desconhecida (NULL) e o projeto está na padrão.
- Nos outros casos recusa, com o texto exato: `Este projeto usa a conta <conta do projeto> e esta sessão está na conta <conta da sessão, ou "não cadastrada">. Saia e abra o claude de novo nesta pasta (com o gancho do zsh a conta troca sozinha) ou mude a conta do projeto na Configuração.`
- O Render, para `ev.Kind == Prompt` com `RefusePrompt`, devolve `{"decision":"block","reason":<motivo>}`.
- A recusa registra no card da sessão (se houver) a nota `Prompt recusado: conta <x> num projeto da conta <y>.` e publica `"sessions"`. O prompt recusado não abre turno (não chama `TurnStart`).

- [ ] **Passo 1: testes que falham** em `account_test.go`: `TestPromptContaErradaRecusa`, `TestPromptContaCertaPassa`, `TestPromptSemContasPassa`, `TestPromptContaDesconhecidaEmProjetoPadraoPassa`, `TestPromptContaDesconhecidaEmProjetoEmpresaRecusa`, `TestPromptForaDeProjetoPassa`, `TestPromptRecusadoNaoAbreTurno`. Em `internal/adapter/claude/render_test.go` (ou no teste de render que já existe): `TestRenderRecusaPrompt` confere o JSON exato.
- [ ] **Passo 2:** rode os testes. Esperado: FAIL.
- [ ] **Passo 3: implementar** `accountRefusal` e o desvio no caso `Prompt` de `apply`, antes do `TurnStart`.
- [ ] **Passo 4:** `go test ./internal/agentcore ./internal/adapter/... -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat: Cockpit recusa prompt de sessão com a conta errada para o projeto (NAC-101)`.

---

### Tarefa 6: integração do Cockpit em cada conta

**Arquivos:**
- Modificar: `internal/adapter/claude/install.go`, `internal/adapter/claude/detect.go` (`Health`), `internal/adapter/claude/uninstall.go`, `internal/integration/monitor.go` (`problemFor`), `cmd/nobre/setup.go`
- Testes: `internal/adapter/claude/install_test.go`, `internal/adapter/claude/health_test.go`, `internal/integration/monitor_test.go`, `cmd/nobre/setup_test.go`

**Interfaces:**
- Produz:
  - `func (a *Adapter) InstallAt(configDir string, statusLine bool) (adapter.InstallReport, error)`: hooks, skill e, se pedido, status line em `<configDir>/settings.json` e `<configDir>/skills`. Cria `settings.json` com `{}` quando não existe (a pasta é nova). Reaproveita `installSettings` e `InstallSkill`.
  - `func (a *Adapter) UninstallAt(configDir string) (adapter.InstallReport, error)`
  - `func (a *Adapter) SetAccountDirs(f func() []AccountDir)` com `type AccountDir struct{ Name, ConfigDir string }`. São as contas que não são a padrão. O daemon injeta a lista lida do store.
  - `Health()` acrescenta, para cada `AccountDir`, os mesmos checks de hooks, status line e skill, com `Key` prefixada por `conta:<nome>:` (ex.: `conta:empresa:hooks`). As chaves da padrão não mudam.
  - Os textos do monitor para chaves `conta:<nome>:*` levam o nome da conta: `"Os hooks do Cockpit sumiram da conta <nome> (<pasta>/settings.json). As sessões novas dessa conta não serão registradas."`. Os outros textos seguem o mesmo padrão.
  - O `nobre setup` e o `nobre uninstall` (onde houver) percorrem também as contas que a API devolve (`GET /api/accounts`, tarefa 8). Com o daemon fora, avisam que as contas extras não foram tocadas.
- [ ] **Passo 1: testes que falham:** `TestInstallAtPastaNova` (cria `settings.json` com os 6 hooks e a skill), `TestHealthChecaContasExtras` (a conta sem hooks gera check `conta:empresa:hooks` com `OK=false`), `TestMonitorTextoComNomeDaConta`, `TestInstallAtNaoTocaClaudePadrao`.
- [ ] **Passo 2:** rode os testes. Esperado: FAIL.
- [ ] **Passo 3: implementar.**
- [ ] **Passo 4:** `go test ./internal/adapter/... ./internal/integration ./cmd/nobre -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat: hooks, status line e skill do Cockpit em cada conta do Claude (NAC-101)`.

---

### Tarefa 7: cópia seletiva entre contas

**Arquivos:**
- Criar: `internal/accounts/copy.go`, `internal/accounts/copy_test.go`, `internal/accounts/testdata/origem/` (árvore falsa com `CLAUDE.md`, `settings.json`, `skills/a/SKILL.md`, `skills/b/SKILL.md`, `agents/x.md`, `commands/y.md`, `plugins/installed_plugins.json`, `plugins/known_marketplaces.json`, `plugins/marketplaces/mk/...`, `plugins/cache/mk/p1/...`, `.credentials.json`, `projects/...`)

**Interfaces:**
- Produz:
  - `type Copyable struct{ ClaudeMD, Settings bool; Skills, Agents, Commands, Plugins []string }`: o que existe na origem. `Plugins` são as chaves de `installed_plugins.json` (`nome@marketplace`).
  - `type Selection struct{ ClaudeMD, Settings bool; Skills, Agents, Commands, Plugins []string }`
  - `type CopyReport struct{ Copied []string; Skipped []string }`: `Skipped` traz o que já existia no destino e não foi sobrescrito.
  - `func ListCopyable(srcDir string) (Copyable, error)`
  - `func Copy(srcDir, dstDir string, sel Selection, stripOurs func(settings map[string]any)) (CopyReport, error)`

Regras:
- Nunca copia `.credentials.json`, `.claude.json`, `projects/`, `todos/`, `shell-snapshots/`, `statsig/`, `backups/` nem caches que não sejam de plugin selecionado. Isso vale mesmo que a seleção peça.
- `settings.json` passa por `stripOurs` (o daemon passa a função do adaptador Claude que tira as entradas do Cockpit). Depois a tarefa 6 reinstala o Cockpit.
- Plugins: copia a entrada de `installed_plugins.json`, a pasta de cache do plugin e o marketplace dele (entrada em `known_marketplaces.json` e pasta). Em todo valor de string desses JSON, o prefixo `srcDir` vira `dstDir`.
- Nunca sobrescreve um arquivo que já existe no destino. Ele vai para `Skipped`.
- Arquivos copiados mantêm a permissão de origem. Pastas criadas recebem 0700.

- [ ] **Passo 1: testes que falham:** `TestListCopyable`, `TestCopyNuncaLevaLogin` (seleção com tudo, e o destino não tem `.credentials.json` nem `projects/`), `TestCopyReescrevePluginPaths` (o `installed_plugins.json` do destino tem `installPath` começando com `dstDir`), `TestCopySettingsSemCockpit` (`stripOurs` chamado e o resultado gravado), `TestCopyNaoSobrescreve`, `TestCopySkillsUmaAUma` (seleção `Skills: ["a"]` copia só `skills/a`).
- [ ] **Passo 2:** `go test ./internal/accounts -run Copy -count=1`. Esperado: FAIL.
- [ ] **Passo 3: implementar.** Antes, confira o formato real de `installed_plugins.json` e `known_marketplaces.json` em `~/.claude/plugins` (só leitura) e ajuste a fixture.
- [ ] **Passo 4:** `go test ./internal/accounts -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat(accounts): cópia seletiva de CLAUDE.md, settings, skills, agents, commands e plugins entre contas (NAC-101)`.

---

### Tarefa 8: rotas de contas no daemon

**Arquivos:**
- Criar: `internal/api/accounts.go`, `internal/api/accounts_test.go`
- Modificar: `internal/api/server.go` (registrar rotas e `rewriteAccountMap` no início), `internal/api/config.go` (as mudanças em projetos chamam `rewriteAccountMap`), `internal/client/client.go` (métodos para o CLI)

**Interfaces:**
- Consome: tarefas 2, 3, 6 e 7.
- Produz (todas JSON; erros pelo `writeError`/`writeStoreError` de sempre):
  - `GET /api/accounts`: `[{ id, name, config_dir, default, kind, projects: <n>, status: { logged_in, email, org_name, subscription_type } | null }]`. O status vem de `claude auth status --json` com `CLAUDE_CONFIG_DIR` (a padrão sem a variável), com prazo de 5 s e cache de 30 s por conta. Só esses quatro campos saem.
  - `POST /api/accounts {name, config_dir?, default_name?}`: sem padrão, exige `default_name` e chama antes `EnsureDefaultAccount(default_name, ~/.claude)`. Cria a pasta (0700; padrão `~/.nobre/contas/<name>`), roda `InstallAt(dir, statusLine = <a padrão tem status line>)`, grava, chama `rewriteAccountMap`, publica `"accounts"` e **já inicia o terminal de login** (o mesmo de `POST /login`, decisão do usuário: login transparente ao adicionar). Status 201 com `{ account, login_terminal_id }`. Se o terminal não puder abrir (gerenciador cheio), a conta é criada mesmo assim e a resposta traz `login_terminal_id: ""` e `login_error`.
  - `DELETE /api/accounts/{id}`: 409 com `ErrAccountInUse` ou `ErrDefaultAccount`. A pasta nunca é apagada, e a resposta traz `{ kept_dir }`.
  - `POST /api/accounts/{id}/login`: inicia um terminal do Cockpit (`startTerminal`) com `claude auth login --claudeai`, `Dir` = home, env com a conta e `Title: "Login: <nome>"`. Responde `{ terminal_id }`.
  - `GET /api/accounts/{id}/copyable?from=<id>`: `Copyable` da conta de origem.
  - `POST /api/accounts/{id}/copy {from, selection}`: `CopyReport`, e depois `InstallAt` de novo.
  - `PUT /api/projects/{id}/account {account_id: number|null}`: `SetProjectAccount`, `rewriteAccountMap`, publica `"projects"`.
  - `GET /api/shell-hook`, `POST /api/shell-hook`, `DELETE /api/shell-hook`: ver tarefa 9.
- [ ] **Passo 1: testes que falham:** `TestPostAccountPrimeiraCriaPadrao`, `TestPostAccountJaAbreLogin` (resposta com `login_terminal_id` e terminal com argv `claude auth login --claudeai` e a variável da conta), `TestPostAccountGerenciadorCheioCriaSemLogin`, `TestPostAccountCriaPastaEInstala` (pasta 0700 com `settings.json` e hooks), `TestPostAccountSemDefaultName400`, `TestDeleteAccountEmUso409`, `TestGetAccountsStatusSoQuatroCampos` (binário `claude` falso, um script em testdata que imprime um JSON com `email`, `orgId` e outros, e a resposta tem só os quatro campos), `TestLoginAbreTerminalComConta`, `TestPutProjectAccountRegravaMapa`, `TestCopyReinstalaCockpit`.
- [ ] **Passo 2:** `go test ./internal/api -run 'Account|ProjectAccount|Login' -count=1`. Esperado: FAIL.
- [ ] **Passo 3: implementar.** O binário do Claude vem de `Agents.Get("claude").Binary()`. O status roda com o `sessionPATH`.
- [ ] **Passo 4:** `go test ./internal/api ./internal/client -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat(api): rotas para criar, logar, copiar e ligar contas do Claude (NAC-101)`.

---

### Tarefa 9: gancho no zsh

**Arquivos:**
- Criar: `internal/accounts/zsh.go`, `internal/accounts/zsh_test.go`, `cmd/nobre/shellinit.go`, `cmd/nobre/shellinit_test.go`
- Modificar: `cmd/nobre/main.go` (subcomando `shell-init`), `internal/api/accounts.go` (rotas do gancho)

**Interfaces:**
- Produz:
  - `func ZshInit(mapPath string) string`: o script impresso por `nobre shell-init zsh`.
  - `const zshrcBegin = "# >>> nobre contas >>>"`, `const zshrcEnd = "# <<< nobre contas <<<"`
  - `func ZshrcStatus(zshrc string) (installed bool, err error)`, `func InstallZshrc(zshrc, nobreBin string) error`, `func RemoveZshrc(zshrc string) error`. O bloco é `eval "$(<nobreBin> shell-init zsh)"` entre os marcadores. Instalar duas vezes não duplica. Remover tira só o bloco. Antes de gravar, faz backup `~/.zshrc.nobre-<data>.bak`. A escrita é atômica e mantém a permissão do arquivo.
  - `GET /api/shell-hook` → `{ installed, zshrc }`. `POST` instala e `DELETE` remove (a confirmação é da tela).

Comportamento do script (zsh puro, sem processo externo em `chpwd`):
- Lê `contas.map` a cada `chpwd` (e no `precmd` da primeira linha). Para não reler sem necessidade, só relê quando o mtime muda, usando `zstat` de `zsh/stat` ou o glob qualifier `(Nms-…)`.
- Prefixo mais longo com limite de diretório (`$PWD == $dir || $PWD == $dir/*`).
- Achou uma conta não padrão: `export CLAUDE_CONFIG_DIR=<dir>` e `_NOBRE_CONTA_SET=<dir>`.
- Não achou, ou achou a padrão: `unset CLAUDE_CONFIG_DIR` **só se** `$CLAUDE_CONFIG_DIR == $_NOBRE_CONTA_SET`. Depois limpa `_NOBRE_CONTA_SET`.
- Arquivo de mapa ausente: não faz nada.

- [ ] **Passo 1: testes que falham** (em `zsh_test.go`; pulam com `t.Skip` se `zsh` não estiver no PATH; rodam `zsh -f -c 'eval "$(cat script)"; cd <dir>; print -r -- ${CLAUDE_CONFIG_DIR-}'`):
  - `TestShellInitEntraESai` (entrar no projeto da empresa define a variável, sair limpa).
  - `TestShellInitPrefixoParecido` (`/w/cliente` com conta, `cd /w/cliente-x` não define).
  - `TestShellInitNaoMexeNoValorDoUsuario` (com `CLAUDE_CONFIG_DIR=/meu` exportado antes, sair do projeto não apaga).
  - `TestShellInitMaisFundoVence`.
  - `TestInstallZshrcIdempotente`, `TestRemoveZshrcSoOBloco`.
- [ ] **Passo 2:** `go test ./internal/accounts -run 'Shell|Zshrc' -count=1`. Esperado: FAIL.
- [ ] **Passo 3: implementar.**
- [ ] **Passo 4:** `go test ./internal/accounts ./cmd/nobre ./internal/api -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat: gancho do zsh troca a conta do Claude pela pasta do projeto (NAC-101)`.

---

### Tarefa 10: comandos `nobre conta`

**Arquivos:**
- Criar: `cmd/nobre/conta.go`, `cmd/nobre/conta_test.go`
- Modificar: `cmd/nobre/main.go` (ajuda e despacho)

**Interfaces:**
- Consome: as rotas da tarefa 8 pelo `internal/client`.
- Produz:
  - `nobre conta list`
  - `nobre conta add <nome> [--pasta <dir>] [--nome-padrao <nome>] [--copiar-de <conta> --itens claude-md,settings,skill:<n>,plugin:<n>,agent:<n>,command:<n>]`: sem padrão cadastrada e sem `--nome-padrao`, pergunta o nome no terminal (sugestão "pessoal"). No fim, roda o login **no próprio terminal** (`CLAUDE_CONFIG_DIR=<dir> claude auth login --claudeai`), não num terminal do Cockpit.
  - `nobre conta login <nome>` (o mesmo login local), `nobre conta rm <nome>` e `nobre conta usar <nome>` (liga o projeto da pasta atual; fora de projeto dá erro com a dica `nobre` para cadastrar).
- [ ] **Passo 1: testes que falham** com o daemon falso dos testes do CLI: `TestContaAddChamaAPI`, `TestContaAddItensParse` (a string `--itens` vira a `Selection` certa), `TestContaUsarForaDeProjeto`, `TestContaRmEmUso` (mostra a mensagem do 409).
- [ ] **Passo 2:** `go test ./cmd/nobre -run Conta -count=1`. Esperado: FAIL.
- [ ] **Passo 3: implementar.**
- [ ] **Passo 4:** `go test ./cmd/nobre -count=1`. Esperado: PASS.
- [ ] **Passo 5: commit** `feat(cli): nobre conta add, list, login, rm e usar (NAC-101)`.

---

### Tarefa 11: tela de Contas, conta do projeto e medidor por conta

**Arquivos:**
- Criar: `web/src/pages/config/Accounts.tsx`, `web/src/pages/config/Accounts.test.tsx`, `web/src/pages/config/AddAccount.tsx`, `web/src/pages/config/AddAccount.test.tsx`
- Modificar: `web/src/api/types.ts` (`Account`, `AccountStatus`, `Copyable`, `Selection`, `CopyReport`; `Project.account_id`; `PlanLimits.accounts?`), `web/src/api/queries.ts` (consultas e mutações das rotas da tarefa 8; invalidação pelo stream `"accounts"`), `web/src/pages/Config.tsx` (seção "Contas do Claude" antes de "Projetos"; select "Conta" em `ProjectRow`), `web/src/pages/terminals/PlanStrip.tsx` + `planStripModel.ts`, `web/src/pages/PlanLimits.tsx`

**Interfaces:**
- Consome: as rotas da tarefa 8 e o `GET /api/plan-limits` da tarefa 4.

Telas (spec, "Cadastro" e "Tela de Configuração"):
- **Seção Contas:** uma linha por conta com nome, "(padrão)", pasta, status ("logada como <email> · <org> · <assinatura>" ou "não logada"), número de projetos e as ações "Refazer login", "Trazer de outra conta…" e "Remover" (não aparece na padrão). O botão "+ Adicionar conta" abre o `AddAccount`. Abaixo, o cartão "Gancho do zsh" mostra o estado e tem o botão "Ativar no zsh" ou "Remover do zsh". O botão abre uma confirmação com o texto `Vou acrescentar um bloco marcado ao seu ~/.zshrc (com backup). Ele só vale para terminais abertos depois disso.`. Com mais de uma conta e o gancho desligado, aparece o alerta `Sem o gancho, o claude digitado no seu terminal usa sempre a conta padrão. O Cockpit ainda recusa prompts na conta errada.`.
- **AddAccount, 2 passos e o login automático:**
  1. Nome e pasta. Se ainda não há padrão, pede também "Como chamar a conta atual do ~/.claude?" (sugestão "pessoal").
  2. "Vazia" (padrão) ou "Copiar de [conta]", com caixas para `CLAUDE.md`, `settings.json` (desmarcada, com o aviso `Leva env, permissões e modelo da outra conta.`), e Skills, Plugins, Agents e Commands. Cada uma dessas abre a lista de itens, uma caixa por item. Rodapé: `Nunca copiamos: login, histórico, memórias.`
  3. Login, sem botão: o "Criar conta" do passo 2 faz o `POST /api/accounts` e, quando ele termina, os itens marcados são copiados (`POST /copy`). A tela embute direto o terminal de `login_terminal_id` (o componente de terminal que a grade já usa) com o texto `Faça o login da conta <nome> no navegador que abriu.`. Ela consulta `GET /api/accounts` a cada 2 s até `logged_in`, aí mostra "logada ✓ <email>" e fecha o terminal sozinha com `DELETE ?remove=1`. Com `login_error`, mostra o erro e o botão "Refazer login".
- **Projetos:** select "Conta" com as contas e a opção "herda (<conta efetiva>)" para filhos de grupo, ou "padrão (<nome>)" para projetos de topo. Valor `null` = herda/padrão. Só aparece quando há contas.
- **Medidor:** com `accounts` na resposta, o `PlanStrip` mostra uma linha por conta (`<nome> 5h 42% · 7d 18%`). Sem `accounts`, fica exatamente como hoje. A página de limites mostra um bloco por conta.

- [ ] **Passo 1: testes que falham** (Vitest + Testing Library, no padrão de `Config.test.tsx`): `Accounts lista com status e esconde Remover na padrão`, `AddAccount pede nome da padrão quando não existe`, `AddAccount copia só os itens marcados` (confere o corpo do POST `/copy`), `AddAccount abre o login sozinho depois de criar` (sem clique entre criar e o terminal aparecer), `AddAccount fecha o terminal quando logged_in`, `Gancho do zsh pede confirmação antes do POST`, `ProjectRow mostra herda (empresa) no filho`, `PlanStrip uma linha por conta`, `PlanStrip sem contas igual a hoje`.
- [ ] **Passo 2:** `cd web && pnpm vitest run src/pages/config/Accounts.test.tsx src/pages/config/AddAccount.test.tsx src/pages/terminals src/pages/Config.test.tsx`. Esperado: FAIL.
- [ ] **Passo 3: implementar.**
- [ ] **Passo 4:** `cd web && pnpm vitest run && pnpm build`. Esperado: PASS e build sem erro de tipos.
- [ ] **Passo 5: commit** `feat(web): tela de contas do Claude, conta do projeto e medidor por conta (NAC-101)`.

---

### Tarefa 12: manual e verificação de ponta a ponta

**Arquivos:**
- Modificar: `docs/manual.md` (seção nova "Contas do Claude" depois de "Monorepo e sub-projetos"; linhas de `nobre conta` e `nobre shell-init` na "Referência do comando `nobre`"; `contas.map` e `~/.nobre/contas` em "Onde ficam os arquivos"), `CHANGELOG.md` (seção "Não lançado")

- [ ] **Passo 1:** escrever a seção do manual: o que é uma conta, criar pela tela e pelo CLI, cópia seletiva, gancho do zsh, recusa e o que fazer quando ela aparece, medidor por conta, e "sem contas nada muda".
- [ ] **Passo 2: suíte inteira.** Run: `make test` (ou `go test ./... -count=1 && cd web && pnpm vitest run && pnpm build`). Esperado: tudo PASS.
- [ ] **Passo 3: roteiro manual** registrado com `nobre test`: criar a conta "empresa" pela tela, com cópia de duas skills; fazer login; ligar um projeto de teste; abrir um terminal do Cockpit nele e conferir em `/status` o e-mail da empresa; com o gancho ativo, `cd` no projeto num zsh novo e `claude` abre na empresa; num shell sem o gancho, com `CLAUDE_CONFIG_DIR` vazio, o prompt é recusado com a mensagem; o medidor mostra duas linhas.
- [ ] **Passo 4: commit** `docs: contas do Claude no manual e no CHANGELOG (NAC-101)`.
