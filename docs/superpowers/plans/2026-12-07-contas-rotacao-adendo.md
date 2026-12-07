# Adendo da troca de contas — Plano de implementação (NAC-162)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Troca recusada visível com motivo, Esc fecha o turno, grade sem corrida, conta visível no terminal e na empresa, Cancelar no alerta do topo.

**Architecture:** Mesmo desenho do plano principal (livro `accounts.SwitchBook`, `internal/api/switches.go`, conta ativa em `internal/api/rotation.go`); acrescenta estado `refused`, um gancho de entrada no `pty.Manager` e o nome da conta no `pty.Info`.

**Tech Stack:** Go + React/TS (Vitest).

**Spec:** `docs/superpowers/specs/2026-12-07-contas-rotacao-design.md` (seção "Adendo 1").

## Global Constraints

- pt-BR em toda UI, mensagem e doc.
- Sem migração nova (estado em memória; conta do terminal no `pty.Info`).
- Textos fixos: botões **Tentar de novo**, **Dispensar**, **Cancelar troca**, **Reabrir na plataforma**; rótulo do terminal `Conta: <nome>`; etiqueta da conta ativa `ativa`.
- Esc = escrita exatamente igual a `[]byte{0x1b}`.
- 5 falhas pré-existentes de vitest (companyFilter.test.tsx 2, kiro.test.tsx 3) não são do plano.

## Review Focus

1. Recusa repetida (o usuário clica Tentar de novo e a mesma falha volta): continua `refused` com o motivo novo, sem duplicar nem travar.
2. Esc durante sessão sem card / sem turno aberto / agente que não é Claude: nada acontece.
3. Seta, Alt+tecla ou colar texto começando com Esc (escrita com mais de um byte): não fecha o turno.
4. Daemon reiniciado: terminais antigos sem conta gravada mostram o cabeçalho sem "Conta:" e nada quebra.
5. Empresa sem lista de contas: nenhuma etiqueta "ativa" nem erro.

---

### Task A1: Estado `refused`, Tentar de novo e Dispensar

**Files:** Modify `internal/accounts/switchbook.go`, `internal/api/switches.go`, `internal/api/rotation.go` (limpeza), testes `internal/accounts/switchbook_test.go`, `internal/api/switches_test.go`.

**Interfaces — Produces:**
- `SwitchState` ganha `"refused"`.
- `func (b *SwitchBook) Refuse(sessionID, reason string)` — de `running` para `refused` com `Error=reason`.
- `func (b *SwitchBook) Retry(sessionID string) bool` — de `refused` volta a `pending` (limpa `Error`) e, se `Platform`, chama `Start`; devolve false se não estava `refused`.
- `func (b *SwitchBook) Dismiss(sessionID string) bool` — remove se `refused`/`cancelled`/`failed`/`done`.
- `Offer` numa troca `refused`: não duplica (false) — a não ser `Pct >= 100` com `Forced`, como já acontece com `cancelled`.
- `Cancel` aceita também `refused`.
- Rotas: `POST /api/account-switches/{session}/retry` → 204 (plataforma: dispara a troca; sistema: mesmo efeito do `reopen`, devolvendo `{terminal_id}` com 200); `POST /api/account-switches/{session}/dismiss` → 204; 404 inexistente; 409 estado inválido com `switchBusyMsg`.
- Pré-checagens de `performSwitch`/`reopen` que hoje fazem `Drop` passam a `Refuse(motivo)`, **exceto** "a conta de origem voltou abaixo do limite", que continua `Drop`.
- `sweepSwitches` remove (`Drop`/`Dismiss`) as `refused` cuja origem está abaixo do limite (`companyUsage` atual `< AccountSwitchPct`).
- Alerta `account_switch` também para `refused`, com texto `Troca de conta de NAC-162 recusada: <motivo>`.

- [ ] Testes que falham: recusa por "sem conta" vira `refused` com o motivo e a faixa/alerta continuam; Retry de `refused` com a mesma falha volta a `refused` com o motivo novo **[RF 1]**; Retry bem-sucedido executa a troca; Dismiss remove; origem abaixo do limite limpa a `refused` na varredura; Offer repetido não duplica.
- [ ] Rodar e ver falhar: `go test ./internal/accounts/ ./internal/api/ -run 'Switch|Sweep'`.
- [ ] Implementar.
- [ ] Rodar e ver passar; `go test ./...`.
- [ ] Commit `feat(api): troca recusada fica visível com motivo, tentar de novo e dispensar (NAC-162)`.

### Task A2: Esc fecha o turno nos terminais da plataforma

**Files:** Modify `internal/pty/manager.go` (gancho), `internal/api/server.go` ou `internal/api/terminals.go` (ligação), `internal/store/sessions.go` se faltar algo; testes `internal/pty/manager_test.go`, `internal/api/terminal_esc_test.go` (novo).

**Interfaces — Produces:**
- `pty.Options.OnInput func(id string, p []byte)` (ou `Manager.SetInputHook`), chamado em `Terminal.Write` depois de escrever com sucesso.
- `func (s *server) terminalInputHook(id string, p []byte)` — se `bytes.Equal(p, []byte{0x1b})`, acha o terminal (`Info.PID`), a sessão viva por PID (`SessionByPID`), e se `Agent == "claude"`, `CardID != nil` e `TurnOpen` → `CloseOpenTurn(sess.ID, now)` e evento `turn_interrupted` (`recordEvent`) e `publish("sessions")`.

- [ ] Testes que falham: Esc com turno aberto fecha o turno e grava o evento; seta `\x1b[A`, `\x1bx` e texto colado não fecham **[RF 3]**; sessão sem card, sem turno ou agente `agy` não muda nada **[RF 2]**; o gancho é chamado em `Write`.
- [ ] Rodar e ver falhar: `go test ./internal/pty/ ./internal/api/ -run 'Esc|Input'`.
- [ ] Implementar (gancho síncrono e barato; o trabalho de banco numa goroutine para não atrasar a digitação).
- [ ] Rodar e ver passar; `go test ./...`.
- [ ] Commit `feat(terminais): Esc fecha o turno do Claude no terminal da plataforma (NAC-162)`.

### Task A3: Sem corrida na grade e conta no terminal

**Files:** Modify `internal/api/switches.go` (`performSwitch`), `internal/pty/manager.go` (`StartSpec.Account`, `Info.Account`), `internal/api/terminals.go`/`continue.go` (preencher a conta ao iniciar), testes `internal/api/switches_test.go`, `internal/pty/manager_test.go`.

**Interfaces — Produces:**
- `pty.StartSpec.Account string` e `pty.Info.Account string` (json `account`, omitido quando vazio).
- Ao iniciar terminal do agente `claude`, `Account` = nome da conta do cadastro cujo diretório bate com o `CLAUDE_CONFIG_DIR` do `Env` final (sem a variável = conta padrão `reg.DefaultName`); outros agentes: vazio.
- `performSwitch`: troca `Remove(old)` por `Kill(old)` antes de reabrir; depois de `continueStart` criar o novo, `Remove(old)`; publica `terminals` só depois disso. Em falha depois do Kill, o antigo também é removido.

- [ ] Testes que falham: durante a troca, `Terminals.List()` contém o antigo (encerrado) até o novo existir; ao fim, só o novo; `Info.Account` do novo é a conta reserva; terminal sem conta (agente não Claude) sem campo **[RF 4]**.
- [ ] Rodar e ver falhar: `go test ./internal/pty/ ./internal/api/ -run 'Switch|Account'`.
- [ ] Implementar.
- [ ] Rodar e ver passar; `go test ./...`.
- [ ] Commit `feat(api): troca mantém o terminal antigo até o novo existir; terminal guarda a conta (NAC-162)`.

### Task A4: Conta ativa nas APIs de empresas, contas e limites

**Files:** Modify `internal/api/companies.go` (`listCompanies`), `internal/api/accounts.go` (`listAccounts`), `internal/api/planlimits.go` (`accountPlanView`); testes nos `_test.go` correspondentes.

**Interfaces — Produces:**
- `GET /api/companies`: cada empresa ganha `active_claude_account` (de `activeCompanyAccounts()`; ausente/"" sem lista).
- `GET /api/accounts`: novo campo `active_by_company` = `{ "<id da empresa>": "<conta ativa>" }`.
- `GET /api/plan-limits`: cada item de `accounts` ganha `active_for: string[]` (nomes das empresas para as quais a conta é a ativa; vazio = nenhuma).

- [ ] Testes que falham: empresa `["bravonix","nobretech"]` com bravonix em 91% → `active_claude_account == "nobretech"`, `active_by_company[id] == "nobretech"`, `active_for` de nobretech contém o nome da empresa; empresa sem lista → sem etiqueta **[RF 5]**.
- [ ] Rodar e ver falhar; implementar; rodar e ver passar; `go test ./...`.
- [ ] Commit `feat(api): conta ativa da empresa nas respostas de empresas, contas e limites (NAC-162)`.

### Task A5: Web — faixa recusada, botões no alerta do topo, conta visível

**Files:** Modify `web/src/api/types.ts`, `web/src/api/queries.ts`, `web/src/pages/terminals/AccountSwitchBanner.tsx`, `web/src/app/HeaderBar.tsx`, `web/src/pages/terminals/TerminalPanel.tsx` e o tile (PanelColumn/GridTile), `web/src/pages/config/Companies.tsx`, `web/src/pages/config/Accounts.tsx`, `web/src/pages/PlanLimits.tsx`, `docs/manual.md`; testes ao lado.

**Interfaces — Consumes:** A1 (`refused`, `/retry`, `/dismiss`), A3 (`Info.account`), A4 (`active_claude_account`, `active_by_company`, `active_for`).

- [ ] Testes que falham:
  - Faixa `refused`: `Troca de conta recusada: <motivo>` com **Tentar de novo** (POST `/retry`; se vier `terminal_id`, navega para `/terminals?id=`) e **Dispensar** (POST `/dismiss`).
  - Alerta do topo `account_switch`: plataforma com **Cancelar troca** (POST `/cancel`); sistema com **Reabrir na plataforma** (POST `/reopen`, navega); alerta de recusa com **Tentar de novo** e **Dispensar**. O alerta precisa do `session_id`: casar o alerta pelo `card_key` na lista de `/api/account-switches`.
  - Tile e painel do terminal mostram `Conta: <nome>` quando `account` existe; sem campo, nada **[RF 4]**.
  - Empresas: ao lado da lista, a conta ativa com a etiqueta `ativa`; Contas do Claude: a etiqueta `ativa` na conta ativa de cada empresa (com o nome da empresa); Limites: etiqueta `ativa em <empresas>` na conta com `active_for` **[RF 5]**.
- [ ] Rodar e ver falhar: `cd web && npx vitest run <arquivos>`.
- [ ] Implementar; manual: recusa com motivo, Esc, conta no terminal, conta ativa, botões do alerta.
- [ ] Rodar e ver passar: `cd web && npx vitest run && npx tsc --noEmit`.
- [ ] Commit `feat(web): troca recusada com motivo, cancelar no alerta e conta ativa visível (NAC-162)`.
