# Várias contas do Claude por empresa, com troca no limite — Plano de implementação (NAC-162)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Empresa com lista ordenada de contas do Claude; ao chegar no limite configurado (padrão 90%), a sessão da plataforma termina o turno, atualiza o card e reabre no mesmo card na conta reserva; e escolha explícita entre terminal da plataforma e do sistema.

**Architecture:** A "conta ativa" de cada empresa é uma função pura (lista + últimas leituras de limite + login + relógio) e alimenta o `contas.map` já existente, então todo terminal novo nasce na conta certa. Um livro de trocas em memória (`accounts.SwitchBook`), compartilhado entre o núcleo dos ganchos (fim de turno) e a API (leituras, cancelar, executar), guarda a troca pendente de cada sessão. A execução reaproveita o Continuar em `mode=background`.

**Tech Stack:** Go 1.x (net/http, SQLite com migrações por `PRAGMA user_version`), React + TypeScript + TanStack Query (Vitest).

**Spec:** `docs/superpowers/specs/2026-12-07-contas-rotacao-design.md`

## Global Constraints

- Toda UI, mensagem de erro, texto de gancho e doc em pt-BR.
- Migração nova é a **034** (`internal/store/migrations/034_company_claude_accounts.sql`); 031–033 vêm da base `base/main-pendente-20261207`.
- Settings sem migração: campo em `domain.Settings` + padrão em `DefaultSettings()`.
- `AccountSwitchPct`: padrão **90**; **0** = troca desligada; aceita 0 ou **50–100**.
- Espera em sessão parada antes da troca: **60 s** sem evento (`Session.LastEventAt`).
- Janelas consideradas: `five_hour` e `seven_day`; janela com `resets_at` vencido conta 0%.
- Conta sem nenhuma leitura = 0% (livre). Login no Linux = existe `<pasta>/.credentials.json` (padrão `~/.claude/.credentials.json`); fora do Linux, considerar logada.
- Projeto com ligação própria (projeto ou pai) nunca entra na rotação.
- Terminal do sistema nunca recebe retenção de fim de turno nem é fechado.
- Nada de editar outros worktrees; branch `feat/contas-rotacao` só entra no main depois das 031–033.

## Review Focus

1. Empresa com **uma** conta só (ou lista vazia): nada de troca nem aviso novo, comportamento igual ao de hoje.
2. **Todas** as contas acima do limite: nenhuma troca, nenhum ciclo A→B→A; só o alerta de limite atual.
3. Sessão **sem card** ou fora de projeto em rotação chegando a 90%: nenhuma troca pendente.
4. Leituras repetidas da status line (chegam a cada poucos segundos) não criam avisos duplicados nem reabrem duas vezes (execução idempotente).
5. Daemon reiniciado no meio de uma troca pendente: o livro some, mas a conta ativa (recalculada das leituras) e o `contas.map` continuam certos; nada quebra.

Cada item tem teste na tarefa dona (marcado com **[RF n]**).

---

### Task 1: Lista de contas da empresa, configuração do limite e busca de sessão viva

**Files:**
- Create: `internal/store/migrations/034_company_claude_accounts.sql`
- Modify: `internal/domain/types.go` (Company), `internal/domain/readiness.go` (Settings, DefaultSettings), `internal/store/companies.go`, `internal/store/sessions.go`, `internal/api/companies.go`, `internal/api/config.go` (validação do PATCH de settings), `internal/api/accounts.go:403` (conta em uso)
- Test: `internal/store/store_test.go`, `internal/store/companies_test.go` (ou o arquivo de teste de empresas existente), `internal/api/companies_test.go`, `internal/api/config_test.go`

**Interfaces:**
- Produces:
  - `domain.Company.ClaudeAccounts []string` (json `claude_accounts`, ordenada, primeira = principal). `ClaudeAccount` continua no JSON e é sempre `ClaudeAccounts[0]` (ou "").
  - `domain.Settings.AccountSwitchPct int` (json `account_switch_pct`), padrão 90.
  - `func (s *Store) LiveSessionByProvider(agent, providerID string) (*domain.Session, error)` — sessão viva mais recente do agente com esse `provider_session_id`; nil se não houver.

- [ ] **Step 1: Testes que falham**
  - `TestOpenMigratesAndIsIdempotent`: `user_version` esperado = **34**.
  - Store: empresa criada com `ClaudeAccounts: []string{"bravonix","nobretech"}` volta na mesma ordem; `ClaudeAccount == "bravonix"`. Banco com linha antiga (`claude_account='bravonix'`, sem lista) migrado → `ClaudeAccounts == ["bravonix"]`.
  - `LiveSessionByProvider("claude","p1")` acha a viva; com só sessão encerrada → nil.
  - API: `POST /api/companies {"claude_accounts":["bravonix","nobretech"]}` → 201 com a lista; nome repetido → 400 `"conta do Claude repetida: bravonix"`; nome inexistente → 400 (mensagem atual de não encontrada); `{"claude_account":"bravonix"}` sozinho (legado) → lista `["bravonix"]`. `PATCH` com `claude_accounts` troca a ordem e republica o mapa (o caminho que hoje roda quando `ClaudeAccount` muda).
  - Remover conta que está em qualquer posição da lista de uma empresa → `ErrInUse` (hoje só compara `ClaudeAccount`).
  - Settings: `PATCH` com `account_switch_pct` 0, 50, 100 → ok; 49, 101, -1 → 400 `"account_switch_pct deve ser 0 (desligado) ou de 50 a 100"`. `DefaultSettings().AccountSwitchPct == 90`.
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/store/ ./internal/api/ -run 'Migrat|Compan|LiveSessionByProvider|Settings'` → FAIL.
- [ ] **Step 3: Implementar**
  - Migração: `ALTER TABLE companies ADD COLUMN claude_accounts TEXT NOT NULL DEFAULT '[]';` e `UPDATE companies SET claude_accounts = json_array(claude_account) WHERE claude_account <> '';`
  - Store lê/grava `claude_accounts` (JSON, como `allowed_providers`) e grava `claude_account = lista[0]`.
  - API: `claude_accounts` tem precedência sobre `claude_account`; `validateCompanyClaudeAccount` vira validação da lista (cada nome, sem repetição).
- [ ] **Step 4: Rodar e ver passar** — mesmo comando → PASS; `go test ./...` sem regressões.
- [ ] **Step 5: Commit** — `feat(empresas): lista ordenada de contas do Claude e limite de troca nas configurações (NAC-162)`

---

### Task 2: Regras puras de rotação (conta ativa e disponibilidade)

**Files:**
- Create: `internal/accounts/rotation.go`, `internal/accounts/rotation_test.go`

**Interfaces:**
- Consumes: `domain.PlanWindowState` (`UsedPct`, `ResetsAt`).
- Produces:
  ```go
  // Usage são as últimas leituras de uma conta: chave "five_hour"/"seven_day".
  type Usage map[string]domain.PlanWindowState
  // UsedPct é o maior uso entre as janelas não vencidas (vencida = ResetsAt <= now); sem leitura = 0.
  func (u Usage) UsedPct(now time.Time) float64
  // Available: uso < threshold.
  func Available(u Usage, threshold int, now time.Time) bool
  // Active devolve a primeira conta de list disponível e logada; nenhuma = list[0]; list vazia = "".
  func Active(list []string, usage map[string]Usage, loggedIn func(name string) bool, threshold int, now time.Time) string
  // Next devolve a conta para onde from deve ir: Active(list sem from); ok=false se não houver nenhuma disponível e logada além de from.
  func Next(list []string, from string, usage map[string]Usage, loggedIn func(string) bool, threshold int, now time.Time) (string, bool)
  // LoggedIn diz se a pasta da conta tem login (Linux: .credentials.json existe; outras plataformas: true).
  func LoggedIn(configDir string) bool
  ```

- [ ] **Step 1: Testes que falham** (`rotation_test.go`, tabela):
  - `UsedPct`: 5h=91 e 7d=40 → 91; 5h=95 com ResetsAt no passado e 7d=40 → 40; sem leitura → 0.
  - `Active(["a","b"])`: a=20 → "a"; a=91 (threshold 90) → "b"; a=91 com reset vencido → "a" (volta à principal); a=91, b=95 → "a" (nenhuma disponível = principal) **[RF 2]**; b sem leitura e a=91 → "b"; b sem login → "a"; lista `["a"]` com a=99 → "a" **[RF 1]**; lista vazia → "".
  - `Next(["a","b","c"], "a")`: b=95, c=10 → "c", true; b=95, c=95 → "", false **[RF 2]**; `Next(["a"], "a")` → false **[RF 1]**.
  - `LoggedIn`: pasta temporária com `.credentials.json` → true; sem → false (pular o teste fora do Linux).
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/accounts/ -run 'UsedPct|Active|Next|LoggedIn'` → FAIL (undefined).
- [ ] **Step 3: Implementar** em `rotation.go` (`runtime.GOOS == "linux"` em `LoggedIn`).
- [ ] **Step 4: Rodar e ver passar** → PASS.
- [ ] **Step 5: Commit** — `feat(contas): regras de conta ativa e disponibilidade por limite (NAC-162)`

---

### Task 3: Conta ativa no contas.map, na política e nos limites

**Files:**
- Create: `internal/api/rotation.go`, `internal/api/rotation_test.go`
- Modify: `internal/accounts/registry.go` (ProjectRef, Effective), `internal/api/accounts.go` (`projectAccountRefs`), `internal/api/planlimits.go:~305` (conta da empresa), `internal/agentcore/policy.go`, `internal/api/server.go` (Deps, ticker), `cmd/nobred/main.go`
- Test: `internal/accounts/registry_test.go`, `internal/api/rotation_test.go`, `internal/agentcore/policy_test.go` (ou o teste de política existente)

**Interfaces:**
- Consumes: Task 1 (`Company.ClaudeAccounts`, `Settings.AccountSwitchPct`), Task 2 (`Active`, `Usage`, `LoggedIn`).
- Produces:
  - `accounts.ProjectRef.CompanyAccounts []string` (lista inteira da empresa; `CompanyAccount` continua = conta **ativa**).
  - `func (r Registry) EffectiveFrom(id int64, byID map[int64]ProjectRef) (name string, fromCompany bool)` — `Effective` passa a chamar esta.
  - `func (s *server) companyUsage(list []string) map[string]accounts.Usage` — últimas leituras de cada conta (`LatestPlanLimitsFor("claude", chave, "")`, chave = `cleanAccountKey(ConfigDir)`, "" para a padrão).
  - `func (s *server) activeCompanyAccounts() map[int64]string` — id da empresa → conta ativa (`accounts.Active` com `AccountSwitchPct`; com `AccountSwitchPct == 0` = `ClaudeAccounts[0]`).
  - `func (s *server) recheckRotation()` — recalcula `activeCompanyAccounts`; se mudou em relação ao último cálculo (guardado em `server`, protegido por mutex), chama `RefreshAccountMap()` e `publish("plan")`.
  - `api.Deps.RotationTick time.Duration` — 0 = sem verificador periódico; `main.go` usa `time.Minute`.

- [ ] **Step 1: Testes que falham**
  - `EffectiveFrom`: projeto ligado direto → (conta, false); herdando da empresa → (ativa, true); nada → (padrão, false).
  - `rotation_test.go`: empresa `["bravonix","nobretech"]`, leitura de bravonix 5h=91 com reset futuro → `activeCompanyAccounts()[id] == "nobretech"` e o `contas.map` gravado aponta os projetos da empresa para a pasta de nobretech; avançar o relógio além do `resets_at` e chamar `recheckRotation()` → volta para bravonix no mapa. Projeto com ligação própria continua na conta dele. `AccountSwitchPct=0` → sempre a principal. Usar pastas de conta temporárias com `.credentials.json`.
  - Política: sessão da empresa aberta com `CLAUDE_CONFIG_DIR` de **qualquer** conta da lista → sem violação; conta fora da lista → a mensagem atual. Projeto com ligação própria → só a conta dele vale (como hoje).
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/accounts/ ./internal/api/ ./internal/agentcore/ -run 'EffectiveFrom|Rotation|Policy'` → FAIL.
- [ ] **Step 3: Implementar**
  - `projectAccountRefs` usa `activeCompanyAccounts()` e preenche `CompanyAccounts`.
  - `planlimits.go` (bloco que lê `c.ClaudeAccount`) usa a conta ativa.
  - `policy.go` usa `EffectiveFrom`; com `fromCompany`, aceita qualquer conta de `CompanyAccounts` (lista lida de `ListCompanies`).
  - `postPlanLimits` chama `recheckRotation()` depois de gravar uma leitura do Claude; `New` inicia o ticker quando `RotationTick > 0` (goroutine simples; o teste não liga o ticker).
- [ ] **Step 4: Rodar e ver passar** → PASS; `go test ./...`.
- [ ] **Step 5: Commit** — `feat(contas): conta ativa da empresa segue o limite e regrava o contas.map (NAC-162)`

---

### Task 4: Livro de trocas pendentes

**Files:**
- Create: `internal/accounts/switchbook.go`, `internal/accounts/switchbook_test.go`

**Interfaces:**
- Produces:
  ```go
  type SwitchState string // "pending" | "held" | "cancelled" | "running" | "done" | "failed"
  type Switch struct {
      SessionID, CardKey, From, To, Window string  // Window: "five_hour" | "seven_day"
      Pct       float64
      Platform  bool      // sessão num terminal da plataforma
      State     SwitchState
      Forced    bool      // cancelada e forçada ao chegar em 100%
      OldTerminalID, NewTerminalID, Error string
      CreatedAt time.Time
  }
  func NewSwitchBook() *SwitchBook
  func (b *SwitchBook) SetExecutor(f func(Switch))
  // Offer cria a troca da sessão; se já existe: pending/held/running/done → nada (false);
  // cancelled e sw.Pct >= 100 → volta a pending com Forced=true (true).
  func (b *SwitchBook) Offer(sw Switch) bool
  func (b *SwitchBook) Cancel(sessionID string) bool          // só de pending/held
  func (b *SwitchBook) Get(sessionID string) (Switch, bool)
  func (b *SwitchBook) List() []Switch
  func (b *SwitchBook) SessionEnded(sessionID string)          // remove se pending/held/cancelled
  // Start marca running e roda o executor numa goroutine; false se não estava pending/held (idempotente).
  func (b *SwitchBook) Start(sessionID string) bool
  func (b *SwitchBook) Finish(sessionID, newTerminalID, errMsg string) // done ou failed
  // TurnEnd: sem troca, não Platform, ou estado fora de pending/held → ("", false).
  // pending, !stopActive e needsWhereStopped → held, devolve HoldText(sw), true.
  // senão → Start(sessionID) e ("", true).
  func (b *SwitchBook) TurnEnd(sessionID string, stopActive, needsWhereStopped bool) (hold string, handled bool)
  func HoldText(sw Switch) string
  ```
  Texto fixo de `HoldText` (com `%s`/`%d` preenchidos; janela "5h" ou "semanal"):
  `NobreAI Cockpit: a conta do Claude "bravonix" chegou a 91% do limite de 5h. Ao fim deste turno o card NAC-162 reabre na conta "nobretech". Registre agora onde parou com nobre note "<onde parei>" e encerre o turno sem começar outra tarefa.`

- [ ] **Step 1: Testes que falham**: Offer duas vezes → segunda false **[RF 4]**; Cancel → cancelled; Offer de novo com 95 → false; com 100 → true e `Forced`; TurnEnd sem troca → ("", false); Platform=false → ("", false); pending + needsWhereStopped → texto exato acima e estado held; held + stopActive → executor chamado uma vez; Start duas vezes → executor uma vez só **[RF 4]**; SessionEnded remove pending mas não running/done.
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/accounts/ -run Switch` → FAIL.
- [ ] **Step 3: Implementar** (mutex; executor recebe cópia do `Switch`).
- [ ] **Step 4: Rodar e ver passar** — `go test -race ./internal/accounts/ -run Switch` → PASS.
- [ ] **Step 5: Commit** — `feat(contas): livro de trocas de conta pendentes (NAC-162)`

---

### Task 5: Leitura acima do limite cria a troca; rotas de listar, cancelar e reabrir; alerta

**Files:**
- Create: `internal/api/switches.go`, `internal/api/switches_test.go`
- Modify: `internal/api/planlimits.go` (`postPlanLimits`), `internal/api/server.go` (Deps `Switches *accounts.SwitchBook`, rotas), `internal/api/overview.go` (alertas), `cmd/nobred/main.go`

**Interfaces:**
- Consumes: Tasks 1–4.
- Produces:
  - `api.Deps.Switches *accounts.SwitchBook` (nil = recurso desligado; `main.go` cria um e passa também ao adaptador do Claude na Task 6).
  - `func (s *server) offerSwitch(sess domain.Session, accountKey string, rd domain.PlanReading)` — chamada em `postPlanLimits` depois de gravar.
  - `GET /api/account-switches` → `[]accounts.Switch` (JSON em snake_case: `session_id`, `card_key`, `from`, `to`, `window`, `pct`, `platform`, `state`, `forced`, `old_terminal_id`, `new_terminal_id`, `error`).
  - `POST /api/account-switches/{session}/cancel` → 204; 404 se não houver; 409 se já `running`/`done`.
  - `POST /api/account-switches/{session}/reopen` → para `Platform=false`: mesmo efeito do `restart-clean` com `mode=background` e `where_stopped` automático (Task 7 define o texto); devolve `{terminal_id}`.
  - `Alert{Kind: "account_switch", CardKey, Agent: "claude", Account: From, Text}` com Text `Conta bravonix em 91% do limite de 5h: NAC-162 reabre na conta nobretech ao fim do turno.` (Platform) ou `Conta bravonix em 91% do limite de 5h: reabra NAC-162 na plataforma para seguir na conta nobretech.` (sistema).
  - Publica `"switches"` no hub a cada mudança do livro.

- [ ] **Step 1: Testes que falham** (`switches_test.go`): leitura com `session_id` de sessão viva com card, projeto da empresa `["bravonix","nobretech"]`, 5h=91 → `GET` lista 1 troca `from=bravonix to=nobretech pct=91 window=five_hour`; a mesma leitura 5× → 1 troca **[RF 4]**; sessão sem card → 0 **[RF 3]**; projeto com ligação própria → 0 **[RF 3]**; empresa com 1 conta → 0 **[RF 1]**; nobretech também em 95 → 0 **[RF 2]**; `AccountSwitchPct=0` → 0; `Platform` = true quando há terminal do gerenciador com o mesmo PID da sessão; cancelar → 204 e estado cancelled; cancelar de novo após running → 409; alerta aparece em `/api/overview`.
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/api/ -run Switch` → FAIL.
- [ ] **Step 3: Implementar** `offerSwitch`: `LiveSessionByProvider("claude", in.SessionID)` → card e projeto → `EffectiveFrom` com `fromCompany` e `len(CompanyAccounts) > 1` → conta atual = nome da conta da chave da leitura → `accounts.Next` → `Offer`. Janela = a de maior uso não vencido.
- [ ] **Step 4: Rodar e ver passar** → PASS.
- [ ] **Step 5: Commit** — `feat(api): troca de conta pendente ao chegar no limite, com cancelar e alerta (NAC-162)`

---

### Task 6: Fim de turno do Claude segura uma vez e dispara a troca

**Files:**
- Modify: `internal/adapter/adapter.go` (Deps), `internal/agentcore/core.go` (`apply`, caso `TurnEnd` e `Ended`), `cmd/nobred/main.go`
- Test: `internal/agentcore/switch_test.go` (novo)

**Interfaces:**
- Consumes: Task 4 (`SwitchBook.TurnEnd`, `SessionEnded`).
- Produces: `adapter.Deps.AccountSwitch AccountSwitcher` com
  ```go
  type AccountSwitcher interface {
      TurnEnd(sessionID string, stopActive, needsWhereStopped bool) (hold string, handled bool)
      SessionEnded(sessionID string)
  }
  ```
  (`*accounts.SwitchBook` satisfaz; nil = desligado.)

- [ ] **Step 1: Testes que falham**: com um `AccountSwitcher` falso:
  - TurnEnd do Claude com troca pendente, card editado depois do último "Onde parei" → `Reply.HoldTurn.Reason` = texto do switcher, **sem** os lembretes de plano/handoff juntos; turno continua aberto.
  - TurnEnd com `StopActive=true` → switcher chamado com `stopActive=true` (antes do retorno cedo de `turnEnd`), `Reply` vazio, turno fechado.
  - `handled=false` → comportamento atual intacto (teste de handoff existente continua passando).
  - Ended → `SessionEnded` chamado.
  - `needsWhereStopped` = `SessionEditedAfter(sess.ID, card.ID, card.WhereStoppedAt)`; sem card → switcher não é chamado.
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/agentcore/ -run Switch` → FAIL.
- [ ] **Step 3: Implementar** no `case TurnEnd` de `apply`, antes de `c.turnEnd`, só quando `c.d.Name() == "claude"` e `c.deps.AccountSwitch != nil`. `main.go`: o mesmo `*accounts.SwitchBook` vai em `adapter.Deps.AccountSwitch` do Claude e em `api.Deps.Switches`.
- [ ] **Step 4: Rodar e ver passar** → PASS; `go test ./...`.
- [ ] **Step 5: Commit** — `feat(agentcore): fim de turno segura uma vez e dispara a troca de conta (NAC-162)`

---

### Task 7: Executar a troca: card atualizado, terminal fechado e reaberto; parada sem turno

**Files:**
- Modify: `internal/api/switches.go`, `internal/api/rotation.go` (ticker), `internal/api/continue.go` (extrair núcleo reutilizável sem `ResponseWriter`, se necessário)
- Test: `internal/api/switches_test.go`, `internal/board/` (teste do Reconcile com processo morto, se o caminho tocar o card)

**Interfaces:**
- Consumes: Tasks 3–6; `Terminals.Remove(id)`, `SetWhereStopped`, `recordEvent`, `prepareContinue`/`runContinue`.
- Produces:
  - `func (s *server) executeSwitch(sw accounts.Switch)` — registrada com `SetExecutor` em `New`.
  - `func (s *server) sweepSwitches(now time.Time)` — chamada pelo ticker da Task 3: para cada troca `pending`/`held` cuja sessão tem `LastEventAt` há **≥ 60 s** → `Start`.
  - Textos fixos:
    - evento `note` no card: `Conta trocada de bravonix para nobretech (limite de 5h em 92%).`
    - "Onde parei" automático (só se o card não tem um depois da última edição da sessão): `Troca de conta por limite (bravonix → nobretech, 5h em 92%). Última nota: <última nota do card ou "nenhuma">.`

- [ ] **Step 1: Testes que falham**:
  - `executeSwitch` com terminal falso da plataforma: grava a nota; grava "Onde parei" automático quando falta e **não** sobrescreve um recente; chama `Remove(old)`; abre o Continuar com `agent=claude`, `mode=background`, `force=true`; o `StartSpec.Env` tem `CLAUDE_CONFIG_DIR` da conta nobretech; `Finish` com `NewTerminalID`; publica `switches`, `cards`, `terminals`.
  - Falha ao abrir → estado `failed`, `Error` com a mensagem + `restartLaunchFailed`, card pausado.
  - `sweepSwitches`: sessão pendente com último evento há 61 s → executa; há 30 s → não; troca `cancelled` → não.
  - Fim de sessão pelos dois caminhos (gancho `sessionEnd` e `board.Reconcile` com processo morto) deixa o card retomável e não apaga a troca `running` **[RF 5: livro vazio após restart não quebra `GET /api/account-switches` nem o mapa]**.
- [ ] **Step 2: Rodar e ver falhar** — `go test ./internal/api/ ./internal/board/ -run 'Switch|Sweep|Reconcile'` → FAIL.
- [ ] **Step 3: Implementar.** O Continuar hoje escreve erro em `http.ResponseWriter`: extrair `func (s *server) continueStart(key string, in continueInput) (terminalID string, code int, msg string)` usado por `continueKey` e por `executeSwitch` (sem `httptest` em código de produção). Terminal da sessão = `Terminals.List()` com `Info.PID == sess.PID`. `reopen` (Task 5) reaproveita o mesmo caminho com `Remove` pulado.
- [ ] **Step 4: Rodar e ver passar** → PASS; `go test ./...`.
- [ ] **Step 5: Commit** — `feat(api): executa a troca de conta reabrindo o card na conta reserva (NAC-162)`

---

### Task 8: Web — contas da empresa, limite na Configuração e escolha do terminal

**Files:**
- Modify: `web/src/api/types.ts`, `web/src/pages/config/Companies.tsx`, `web/src/pages/Config.tsx`, `web/src/pages/card/ContinuePanel.tsx`, `web/src/pages/context/useRestartClean.ts`, `web/src/pages/terminals/NewTerminal.tsx` (usa `claude_account`)
- Create: `web/src/app/launchChoice.ts`
- Test: `web/src/pages/config/Companies.test.tsx`, `web/src/pages/Config.test.tsx` (ou os existentes), `web/src/pages/card/ContinuePanel.test.tsx`

**Interfaces:**
- Consumes: Task 1 (`claude_accounts`, `account_switch_pct`).
- Produces:
  - `export function getLaunchChoice(settingsMode?: string): 'background' | 'terminal'` e `export function setLaunchChoice(m: 'background' | 'terminal'): void` (localStorage `nobre.launchChoice`; sem valor salvo = `settingsMode === 'background' ? 'background' : 'terminal'`).

- [ ] **Step 1: Testes que falham**:
  - Empresa: adicionar duas contas, subir a segunda → `POST`/`PATCH` com `claude_accounts: ["nobretech","bravonix"]`; a primeira mostra "principal"; a lista da tabela mostra `nobretech, bravonix`.
  - Configuração: campo "Trocar de conta do Claude ao chegar em [90]% do limite (5h ou semanal)" envia `account_switch_pct`; texto de ajuda "Vale para empresas com mais de uma conta. 0 desliga."; select do modo padrão com as opções "Terminal da plataforma" (`background`) e "Terminal do sistema (nova janela)" (`terminal`).
  - Continuar: "Abrir em" tem exatamente "Terminal da plataforma", "Terminal do sistema (nova janela)" e "Sessão tmux (em breve)" desabilitada; não existe mais "Padrão da plataforma"; escolher "Terminal da plataforma" envia `mode: "background"` e fica salvo (remontar o componente mantém a escolha).
  - `useRestartClean` envia `mode` de `getLaunchChoice`.
- [ ] **Step 2: Rodar e ver falhar** — `cd web && npx vitest run src/pages/config src/pages/Config src/pages/card/ContinuePanel` → FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar** → PASS; `cd web && npx vitest run && npx tsc --noEmit`.
- [ ] **Step 5: Commit** — `feat(web): contas da empresa em ordem, limite de troca e escolha do terminal (NAC-162)`

---

### Task 9: Web — aviso da troca com cancelar/reabrir, grade segue o terminal novo; manual

**Files:**
- Create: `web/src/pages/terminals/AccountSwitchBanner.tsx`, `web/src/pages/terminals/AccountSwitchBanner.test.tsx`
- Modify: `web/src/api/queries.ts` (`useAccountSwitches`), `web/src/api/types.ts` (`AccountSwitch`), `web/src/api/useStream.ts` (invalida em `switches`), `web/src/pages/terminals/TerminalPanel.tsx`, `web/src/pages/terminals/PanelColumn.tsx` (ou onde fica o tile), `web/src/pages/CardPage.tsx`, `web/src/pages/Terminals.tsx` (troca de id na grade), `web/src/pages/ControlRoom.tsx` (alerta `account_switch`), `docs/manual.md`, `CHANGELOG.md`

**Interfaces:**
- Consumes: Task 5 (rotas e JSON), Task 7 (`new_terminal_id`).
- Produces: `<AccountSwitchBanner sessionId?: string cardKey?: string />` — mostra a troca da sessão/card em `pending`/`held`/`running`/`failed`.

- [ ] **Step 1: Testes que falham**:
  - Plataforma `pending`: texto `Conta bravonix em 91% do limite de 5h. Ao fim do turno, NAC-162 reabre na conta nobretech.` + botão "Cancelar troca" → `POST .../cancel`.
  - Sistema: texto `Conta bravonix em 91% do limite de 5h. Reabra NAC-162 na plataforma para seguir na conta nobretech.` + botão "Reabrir na plataforma" → `POST .../reopen`.
  - `pending` com `forced: true`: `Limite da conta bravonix esgotado: reabrindo NAC-162 na conta nobretech.` (sem botão de cancelar).
  - `running`: "Trocando de conta e reabrindo NAC-162…"; `failed`: mensagem do `error` + link "Continuar no card"; `cancelled`/`done`: nada.
  - Terminais: troca `done` com `old_terminal_id` mostrado na grade → a grade passa a mostrar `new_terminal_id` na mesma posição.
  - ControlRoom renderiza o alerta `account_switch`.
- [ ] **Step 2: Rodar e ver falhar** — `cd web && npx vitest run src/pages/terminals/AccountSwitchBanner src/pages/Terminals src/pages/ControlRoom` → FAIL.
- [ ] **Step 3: Implementar**; manual: seção "Várias contas por empresa e troca no limite" em Contas do Claude, mais a escolha do terminal no Continuar; CHANGELOG em "Não lançado".
- [ ] **Step 4: Rodar e ver passar** — `cd web && npx vitest run && npx tsc --noEmit`; `go test ./...`; `make build`.
- [ ] **Step 5: Commit** — `feat(web): aviso da troca de conta com cancelar e reabrir; manual (NAC-162)`
