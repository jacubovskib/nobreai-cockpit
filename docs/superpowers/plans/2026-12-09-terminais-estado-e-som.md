# Estado e som nos terminais Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Mostrar em cada terminal (aba, tile da grade e painel) se o agente está implementando, aguardando você ou concluiu, e tocar um som diferente para cada mudança.

**Architecture:** O núcleo dos hooks (`internal/agentcore`) grava o estado por PID do agente num `activity.Tracker` em memória; `GET /api/terminals` junta esse estado com as perguntas abertas do card e devolve `activity` e `activity_at` em cada terminal vivo, e a mudança avisa a UI com `publish("terminals")`. O front deriva transições comparando duas listas consecutivas de `useTerminals`, mostra um selo com ícone e texto, e toca tons Web Audio sintetizados conforme a Configuração.

**Tech Stack:** Go (daemon `nobred`, SQLite), React + TypeScript + TanStack Query + Vitest, Web Audio API.

**Spec:** `docs/superpowers/specs/2026-12-09-notificacoes-produto-eng-design.md`, seção "Parte 2: estado e som nos terminais". A Parte 1 (caixa de entrada) tem outro plano e não é coberta aqui.

## Global Constraints

- Textos de UI, mensagens de erro e comentários em português do Brasil.
- Hooks e comandos de agente nunca esperam o servidor do time; o hook `Notification` só mexe em memória e responde vazio.
- O daemon continua só em loopback; nenhuma rota nova é exposta.
- Compatibilidade Windows: antes de subir, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` e `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team`; caminhos só via `internal/paths`.
- Migrações existentes não se editam. Esta parte não precisa de migração: o campo novo de `domain.Settings` ganha padrão em `DefaultSettings()` e `GetSettings` decodifica sobre os padrões.
- `go test ./internal/...` e `pnpm -C web test --run` passam.
- O indicador nunca é só cor: ícone + texto curto, e a mudança é anunciada para leitor de tela (`role="status"`).
- Terminal sem sinal (agente sem hooks, shell puro, processo encerrado, sessão ambígua) não mostra estado: nunca se inventa um.
- Estados (valores JSON de `activity`): `implementando`, `aguardando`, `concluido`; ausente = sem sinal.
- Som: Web Audio sintetizado, sem arquivos de áudio; toca só na transição; nunca ao abrir a página; no máximo um som por estado a cada 2 s; áudio só depois de um gesto do usuário (antes disso é descartado em silêncio).
- Padrões da Configuração: som ligado; `aguardando` e `concluido` ligados; `implementando` desligado.

## Review Focus

Casos que a spec implica e que nenhum teste de "caminho feliz" cobre (cada um tem teste na tarefa dona):

1. Hook `Notification` com `notification_type` `idle_prompt` chega ~60 s depois do `Stop`: não pode virar `aguardando` nem tocar o som de atenção para um terminal que acabou de concluir (Task 2).
2. Hook sem PID (`PID == 0`) ou dois terminais com o mesmo PID de sessão: sem estado, nunca o do terminal errado; PID reaproveitado depois que o terminal acabou não herda estado velho (Task 1).
3. Fim de turno segurado pelo Cockpit (`HoldTurn`, cobrança de handoff): o agente continua, então continua `implementando` e não vira `concluido` (Task 1).
4. Página aberta com vários terminais já em andamento, reconexão do stream (`open` invalida tudo) e terminal que some da lista: nada toca; só toca diferença entre duas listas depois da primeira (Task 4).
5. `AudioContext` bloqueado, ausente (jsdom/navegador antigo) ou que lança erro: o som é descartado sem exceção, e a Configuração mostra o aviso "clique na página para liberar o som" (Task 4).
6. Muitos terminais mudando juntos (rajada de 10 `concluido`): um som só; e a rajada dentro de 2 s depois de tocar não toca de novo (Task 4).
7. Pergunta aberta (`nobre ask`) respondida ou pergunta só para produto: a primeira some do `aguardando`, a segunda nunca conta (Task 1).

---

## File Structure

- Create `internal/activity/tracker.go` (+ `_test.go`): estado por PID em memória, thread-safe.
- Modify `internal/domain/` (arquivo novo `activity.go`): constantes dos três estados.
- Modify `internal/adapter/adapter.go` (`Deps`): campo `Activity`.
- Modify `internal/agentcore/core.go`, `event.go`: marcar estado nos hooks; `Kind` novo (Task 2).
- Modify `internal/store/content.go`: `OpenQuestionCardKeys`.
- Modify `internal/pty/manager.go` (`Info`): campos `Activity`, `ActivityAt`.
- Modify `internal/api/terminals.go`, `internal/api/content.go`, `internal/api/me.go`: preencher `activity`, avisar `terminals`, esquecer PID.
- Modify `cmd/nobred/main.go`: criar o `Tracker` e injetar.
- Modify `internal/adapter/claude/{install,translate,hooks}.go`: hook `Notification`.
- Create `web/src/pages/terminals/activity.ts` (+ test), `ActivityBadge.tsx` (+ test).
- Modify `web/src/api/terminals.ts`, `useStream.ts`, `GridTile.tsx`, `TerminalPanel.tsx`.
- Create `web/src/sound/terminalSound.ts`, `useTerminalSound.ts` (+ tests); `web/src/pages/config/TerminalSoundSettings.tsx` (+ test).
- Modify `internal/domain/readiness.go`, `internal/api/config.go`, `web/src/api/types.ts`, `web/src/pages/Config.tsx`, `web/src/app/Layout.tsx`.

---

### Task 1: Estado por terminal no daemon e campo `activity`

**Files:**
- Create: `internal/domain/activity.go`, `internal/activity/tracker.go`, `internal/activity/tracker_test.go`
- Modify: `internal/adapter/adapter.go:88-100` (`Deps`), `internal/agentcore/core.go` (`Handle`, `apply`), `internal/store/content.go`, `internal/pty/manager.go:79-105` (`Info`), `internal/api/terminals.go` (`listTerminals`, `startTerminal` ~255-268), `internal/api/content.go:114,174`, `internal/api/me.go:974`, `cmd/nobred/main.go:151-189`
- Test: `internal/activity/tracker_test.go`, `internal/agentcore/activity_test.go`, `internal/store/content_test.go`, `internal/api/terminals_test.go`

**Interfaces:**
- Produces (Go):
  - `domain.ActivityWorking = "implementando"`, `domain.ActivityWaiting = "aguardando"`, `domain.ActivityDone = "concluido"`.
  - `adapter.ActivityRecorder` interface: `Mark(pid int, state string, at time.Time) bool` (true se mudou) e `Forget(pid int)`; `adapter.Deps.Activity ActivityRecorder` (nil = desligado).
  - `activity.Tracker` (`activity.New() *Tracker`) implementa `ActivityRecorder` e ainda `Get(pid int) (state string, at time.Time, ok bool)`.
  - `store.(*Store).OpenQuestionCardKeys() (map[string]bool, error)`: chaves de card com pergunta sem resposta que não é para produto (mesma regra de `domain.Question.OpenForYou`).
  - `pty.Info` ganha `Activity string json:"activity,omitempty"` e `ActivityAt *time.Time json:"activity_at,omitempty"`.
- Produces (TS, consumido pelas Tasks 3 e 4): ver Task 3.

Regra de estado (decisão): o estado efetivo de um terminal vivo é `aguardando` se o hook diz `aguardando`; senão `implementando` se o hook diz `implementando` (pergunta aberta não esconde trabalho em andamento); senão, se há pergunta aberta no `card_key` do terminal (qualquer hook anterior ou nenhum), `aguardando`; senão o do hook (`concluido`) ou nenhum.

- [ ] **Step 1: Write the failing tests**

`tracker_test.go`: `TestMarkRetornaMudanca` (primeira marca e troca de estado devolvem `true`; repetir o mesmo estado devolve `false` e não mexe em `at`), `TestPidZeroIgnorado` (`Mark(0, ...)` devolve `false` e `Get(0)` é `ok=false`), `TestForgetEsquece`.

`activity_test.go` em `internal/agentcore` (usa o `Driver` falso dos testes existentes, ver `core_test.go`; `Deps.Activity` com um gravador de teste): 
- `TestPromptToolBeforeToolAfterMarcamImplementando` (um hook de cada `Kind`, `PID=4242` → `Mark(4242, "implementando", ...)`).
- `TestTurnEndMarcaConcluido`.
- `TestTurnEndSeguradoContinuaImplementando`: `turnEnd` devolve `HoldTurn` → o último `Mark` continua `implementando`.
- `TestPidZeroNaoMarca`.
- `TestEndedEsquece`: `Ended` chama `Forget(4242)`.
- `TestHookIgnoradoNaoMarca`: hook de `IgnoreDir` não chama `Mark`.
- `TestMudancaPublicaTerminals`: `Mark` devolvendo `true` chama `Deps.Publish("terminals")`; devolvendo `false`, não.

`content_test.go`: `TestOpenQuestionCardKeys` (pergunta aberta para dev entra; respondida, só em branco/espaços, e `addressed_to='product'` não entram).

`terminals_test.go` (API): `TestListaTerminaisTrazActivity` (tracker com `concluido` para o PID do terminal → JSON `"activity":"concluido"` e `activity_at`); `TestPerguntaAbertaViraAguardando` (terminal com `card_key` do card, sem hook → `aguardando`; com hook `implementando` → continua `implementando`; com hook `concluido` → `aguardando`); `TestPerguntaRespondidaOuDeProdutoNaoConta`; `TestTerminalEncerradoSemActivity`; `TestPidReaproveitadoNaoHerda` (após o fim do terminal, `Forget` chamado; um terminal novo com o mesmo PID sai sem `activity`).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/activity/... ./internal/agentcore/... ./internal/store/... ./internal/api/... -run 'Activity|Mark|Forget|OpenQuestion|Aguardando|Terminais' -v`
Expected: FAIL (pacote e símbolos não existem).

- [ ] **Step 3: Implement**

1. `internal/domain/activity.go`: as três constantes acima, com comentário em português.
2. `internal/activity/tracker.go`: `Tracker` com `sync.Mutex` e `map[int]entry{state string; at time.Time}`; `Mark` ignora `pid <= 0` e estado vazio.
3. `adapter.Deps.Activity` e a interface `ActivityRecorder` em `internal/adapter/adapter.go`.
4. `Core.Handle`, depois de `apply` (precisa do `reply`): `c.markActivity(ev, reply)`; no `Ended`, `Forget(ev.PID)` e `publish("terminals")`. Mapa: `Prompt`, `ToolBefore`, `ToolAfter` → `implementando` (um `Prompt` com `reply.HoldTurn` ou com `reply.Block` não marca); `TurnEnd` → `concluido`, exceto com `reply.HoldTurn != nil`. Só chama `Mark` quando `ev.PID > 0` e `deps.Activity != nil`; se `Mark` devolve `true`, `c.publish("terminals")`. O hook nunca espera nada de rede: tudo em memória.
5. `Store.OpenQuestionCardKeys`: `SELECT DISTINCT c.key FROM questions q JOIN cards c ON c.id = q.card_id WHERE TRIM(q.answer) = '' AND q.addressed_to <> 'product'`.
6. `pty.Info`: os dois campos novos (preenchidos só pela API, não pelo `pty`).
7. `server.listTerminals`: para cada `Info` vivo (`EndedAt == nil`), aplicar a regra de estado acima com `deps.Activity` (aqui o tipo concreto precisa de `Get`: acrescentar `Deps.ActivityReader` na struct de `api.Deps` ou usar `*activity.Tracker` direto) e `OpenQuestionCardKeys` (uma consulta por listagem, não por terminal). Falha da consulta de perguntas vai para o log e não derruba a lista.
8. `startTerminal` (a goroutine que espera `tm.Done()`): chamar `Forget(pid)` antes do `publish("terminals")`.
9. Avisar `terminals` quando uma pergunta abre ou é respondida: `content.go:114` e `:174` e `me.go:974` acrescentam `s.publish("terminals")` ao que já publicam; `useStream.ts` (Task 3) cobre o caminho do sync do time via `cards`.
10. `cmd/nobred/main.go`: `tracker := activity.New()` antes de `claude.New` (linha ~151) e passar `Activity: tracker` nos `adapter.Deps` do Claude (kiro e agy ficam sem: estado só para agentes com hooks traduzidos, ver Task 2), e o mesmo `tracker` em `api.Deps`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`
Expected: PASS, sem avisos do vet.

- [ ] **Step 5: Commit**

```bash
git add internal/activity internal/domain/activity.go internal/adapter/adapter.go internal/agentcore internal/store/content.go internal/store/content_test.go internal/pty/manager.go internal/api cmd/nobred/main.go
git commit -m "feat: estado por terminal (implementando, aguardando, concluido) no daemon"
```

---

### Task 2: Hook `Notification` do Claude

**Files:**
- Modify: `internal/adapter/claude/install.go:27` (`hookEvents`), `internal/adapter/claude/hooks.go:19-40` (`payload`), `internal/adapter/claude/translate.go` (`kinds`, `Translate`), `internal/agentcore/event.go` (novo `Kind` e campo `Notice`), `internal/agentcore/core.go` (`apply`, `markActivity`), `internal/adapter/claude/skill.md` só se ele listar os hooks
- Test: `internal/adapter/claude/translate_test.go` (ou `hooks_test.go`), `install_test.go`, `internal/agentcore/activity_test.go`

**Interfaces:**
- Consumes: `ActivityRecorder` e `markActivity` da Task 1.
- Produces: `agentcore.Attention` (novo `Kind`, acrescentado **depois** de `Compacted` para não mudar os valores existentes), `Event.Notice string` (o `notification_type` do Claude, vazio quando ausente); `hookEvents` passa a ter `"Notification"` no fim.

- [ ] **Step 1: Write the failing tests**

- `TestTranslateNotification`: payload `{"hook_event_name":"Notification","session_id":"s1","notification_type":"permission_prompt","message":"..."}` → `Kind == agentcore.Attention`, `Notice == "permission_prompt"`, `ProviderSessionID == "s1"`.
- `TestInstallIncluiNotification`: depois de `Install`, `settings.json` tem `hooks.Notification` com uma entrada nossa (`nobre hook claude Notification`), sem `matcher`, com `timeout` 10; hooks de terceiros em `Notification` são preservados; reinstalar não duplica.
- `TestHealthPedeReinstalarSemNotification`: `settings.json` com os seis hooks antigos → a checagem de saúde `hooks` marca `Notification` como ausente (o usuário vê "reinstale"); depois de `Install`, fica ok. (Ajustar a expectativa de `install_test.go:267`, que hoje assume seis eventos.)
- `TestUninstallRemoveNotification`: `uninstall` tira a entrada nossa de `Notification` e deixa a de terceiros.
- `internal/agentcore`, `TestAttentionMarcaAguardando` (`permission_prompt` e `Notice` vazio → `aguardando`), `TestIdlePromptNaoViraAguardando` (`idle_prompt` depois de `concluido` não chama `Mark`), `TestAuthSuccessIgnorado`, `TestPromptDepoisDeAttentionVoltaImplementando`, `TestRenderNotificationVazio` (a resposta ao hook é vazia, nunca contexto adicional).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/adapter/claude/... ./internal/agentcore/... -run 'Notification|Attention|Idle|AuthSuccess' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

1. `hookEvents` += `"Notification"`; `payload` += `NotificationType string json:"notification_type"`; `kinds["Notification"] = agentcore.Attention`; `Translate` preenche `ev.Notice`.
2. `agentcore.Attention` e `Event.Notice`. `apply` trata `Attention` como evento que só toca a sessão (como `Other`) e devolve `Reply{}`.
3. `markActivity`: `Attention` → `aguardando`, exceto `Notice` em `{"idle_prompt", "auth_success"}` (decisão: o Claude manda `idle_prompt` cerca de 60 s depois de terminar o turno e isso viraria o som de atenção em todo terminal concluído). `Notice` ausente (Claude antigo) conta como `aguardando`.
4. Confirmar que `Render` (`render.go`) devolve saída vazia para `Attention` (o mapa `hookNames` se monta de `kinds`, então já inclui `Notification`).
5. Se `skill.md` ou algum texto da tela de Agentes listar os hooks instalados, acrescentar `Notification`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/adapter/claude internal/agentcore
git commit -m "feat: hook Notification do Claude marca o terminal como aguardando"
```

---

### Task 3: Indicador nas abas, na grade e no painel

**Files:**
- Modify: `web/src/api/terminals.ts` (`TerminalInfo`), `web/src/api/useStream.ts:6-10` (`KIND_KEYS.cards` inclui `'terminals'`), `web/src/pages/terminals/GridTile.tsx` (cabeçalho, perto da linha 183), `web/src/pages/terminals/TerminalPanel.tsx` (faixa de abas ~366-385 e cabeçalho ~327)
- Create: `web/src/pages/terminals/activity.ts`, `web/src/pages/terminals/activity.test.ts`, `web/src/pages/terminals/ActivityBadge.tsx`, `web/src/pages/terminals/ActivityBadge.test.tsx`
- Test: `GridTile.test.tsx`, `TerminalPanel.test.tsx`, `web/src/api/useStream.test.ts`

**Interfaces:**
- Consumes: JSON `activity` e `activity_at` de `GET /api/terminals` (Task 1).
- Produces:
  - `TerminalInfo.activity?: Activity` e `activity_at?: string`; `type Activity = 'implementando' | 'aguardando' | 'concluido'`.
  - `activity.ts`: `ACTIVITY_TEXT: Record<Activity, string>` (`Implementando`, `Aguardando você`, `Concluído`), `activityOf(t: TerminalInfo): Activity | undefined` (só terminal vivo e valor conhecido; valor desconhecido de daemon mais novo vira `undefined`), `markSeen(id: string, at?: number)`, `isSeen(t: TerminalInfo): boolean`, `useSeen(): void` (re-renderiza quando `markSeen` roda; `useSyncExternalStore`).
  - `<ActivityBadge t={TerminalInfo} label?: string compact?: boolean />`: nada quando `activityOf` é `undefined`; senão `<span role="status">` com ícone `aria-hidden` (girando para `implementando`, ponto de atenção para `aguardando`, check para `concluido`), texto de `ACTIVITY_TEXT` e, com `label`, um prefixo só para leitor de tela (`visually-hidden`: "Terminal <label>: "). `concluido` já visitado (`isSeen`) vira `opacity: 0.55`. O giro respeita `prefers-reduced-motion` (sem animação, o ícone fica estático).

- [ ] **Step 1: Write the failing tests**

- `activity.test.ts`: `activityOf` ignora terminal encerrado (`ended_at` preenchido) e valor desconhecido; `isSeen` é `true` só quando `markSeen(id)` ocorreu em ou depois de `activity_at`, e volta a `false` quando uma nova mudança traz um `activity_at` mais novo.
- `ActivityBadge.test.tsx`: para cada estado, renderiza o texto e um ícone `aria-hidden`; tem `role="status"`; sem `activity` não renderiza nada; `label` aparece no texto acessível (`getByRole('status')` com nome completo); `concluido` visitado tem `opacity` menor e continua com ícone e texto; nenhum estado é transmitido só por `color` (o teste verifica que o texto existe com a cor ignorada).
- `GridTile.test.tsx` e `TerminalPanel.test.tsx`: terminal com `activity: 'aguardando'` mostra "Aguardando você" no tile, na aba e no cabeçalho do painel; sem `activity` não aparece nenhum selo extra (os testes atuais continuam passando); aba de terminal encerrado não mostra selo.
- `TerminalPanel.test.tsx`: abrir (ativar) a aba de um terminal `concluido` chama `markSeen` e o selo esmaece.
- `useStream.test.ts`: o kind `cards` invalida a query `['terminals']` (cobre a pergunta respondida que chega pelo sync do time) e o kind `terminals` continua invalidando só `['terminals']`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `pnpm -C web test --run activity ActivityBadge GridTile TerminalPanel useStream`
Expected: FAIL.

- [ ] **Step 3: Implement**

1. Tipos e `activity.ts` como acima. `markSeen` guarda em módulo (`Map<string, number>`) e notifica os assinantes; marcar visita quando: a aba vira ativa no `TerminalPanel` (efeito em `active`), o tile recebe foco (`onFocus` do `GridTile`) ou o painel abre (`onOpen`).
2. `ActivityBadge` em `GridTile` (junto do `role="status"` de "ao vivo", ~linha 183), na aba (`TerminalPanel.tsx` ~linha 380, depois do ícone do agente, com `compact` para só ícone + texto curto e `label={x.label}`) e no cabeçalho do painel (~linha 327). Cores só do tema existente (`var(--ok)`, `var(--warn)`, `var(--text-2)`), com contraste conferido nos temas claro e escuro.
3. `useStream.ts`: `cards: [..., 'terminals']`.
4. `PanelColumn.tsx` não muda: ele é a coluna lateral de prompts, não as abas.

- [ ] **Step 4: Run tests to verify they pass**

Run: `pnpm -C web test --run && pnpm -C web build`
Expected: PASS, build sem erros de tipo.

- [ ] **Step 5: Commit**

```bash
git add web/src/api web/src/pages/terminals
git commit -m "feat: selo de estado (ícone e texto) nas abas, na grade e no painel de terminais"
```

---

### Task 4: Som e Configuração

**Files:**
- Modify: `internal/domain/readiness.go:19-100` (`Settings`, `DefaultSettings`), `internal/api/config.go` (chamar `validateSoundSettings` ao lado de `validateKnowledgeSettings`, ~linha 119), `web/src/api/types.ts:157` (`Settings`), `web/src/pages/Config.tsx` (`ConfigSectionId`, `NAV_GROUPS`, render da seção ~linha 960), `web/src/app/Layout.tsx:100` (montar o hook)
- Create: `web/src/sound/terminalSound.ts`, `web/src/sound/terminalSound.test.ts`, `web/src/sound/useTerminalSound.ts`, `web/src/sound/useTerminalSound.test.tsx`, `web/src/pages/config/TerminalSoundSettings.tsx`, `web/src/pages/config/TerminalSoundSettings.test.tsx`
- Test: `internal/domain/readiness_test.go`, `internal/api/config_test.go`, `internal/store/settings_test.go`

**Interfaces:**
- Consumes: `TerminalInfo`, `Activity`, `activityOf` (Task 3); `useTerminals` e `useSettings`.
- Produces (Go): campos de `domain.Settings` (JSON): `terminal_sound bool` (padrão `true`), `terminal_sound_volume int` (0 a 100, padrão `60`), `terminal_sound_working bool` (`false`), `terminal_sound_waiting bool` (`true`), `terminal_sound_done bool` (`true`).
- Produces (TS): em `Settings` os mesmos campos, todos opcionais (daemon anterior não os manda; a UI usa os padrões acima).
  - `terminalSound.ts`: `createSoundEngine(deps?: { createContext?: () => AudioContext | undefined; now?: () => number }): SoundEngine` com `unlock(): void` (cria/retoma o contexto; só é chamado dentro de gesto), `isUnlocked(): boolean`, `subscribe(cb: () => void): () => void`, `play(state: Activity, volume: number): boolean` (`false` se bloqueado, sem contexto, ou se o contexto lança; nunca lança), `soundEngine` (instância única do app) e `useSoundUnlocked(): boolean`.
  - `useTerminalSound.ts`: `planSounds(prev: Map<string, Activity | undefined> | null, list: TerminalInfo[], enabled: Record<Activity, boolean>, last: Partial<Record<Activity, number>>, nowMs: number): Activity[]` (função pura: estados a tocar, em ordem de prioridade `aguardando`, `concluido`, `implementando`) e o hook `useTerminalSound(): void`.

Tons (decisão, ajustáveis; spec delega a quem constrói): `implementando` um toque curto e suave (880 Hz, 80 ms, ganho 0,4 do volume); `aguardando` dois tons de atenção (784 Hz e 1046 Hz, 140 ms cada, 90 ms entre eles, ganho cheio); `concluido` acorde ascendente (523, 659, 784 Hz, 90 ms cada, sobrepostos em 40 ms). Envelope com ataque/queda de 10 ms para não estalar.

- [ ] **Step 1: Write the failing tests**

Go:
- `TestDefaultSettingsSom`: `DefaultSettings()` tem som ligado, volume 60, `working=false`, `waiting=true`, `done=true`.
- `TestGetSettingsSemCamposDeSomUsaPadrao`: banco só com chaves antigas → `GetSettings` devolve os padrões do som (prova que não precisa de migração).
- `TestPutSettingsSomValida`: `terminal_sound_volume` 101 ou -1 → 400 com mensagem em português ("terminal_sound_volume deve ficar entre 0 e 100"); 0 e 100 passam; o PUT sem os campos mantém os valores salvos.

Web:
- `terminalSound.test.ts` (com `AudioContext` falso que registra osciladores e ganhos): `play` antes de `unlock` devolve `false` e não cria nada; depois de `unlock` com contexto `running` devolve `true` e agenda os tons de cada estado (2 osciladores para `aguardando`, 3 para `concluido`, 1 para `implementando`); contexto `suspended` que `resume()` rejeita mantém `isUnlocked()` `false` e `play` devolve `false`; `createContext` que lança ou devolve `undefined` não lança; volume 0 não toca; o ganho escala com o volume.
- `useTerminalSound.test.tsx`:
  - `planSounds`: `prev === null` (primeira lista) devolve `[]` mesmo com vários terminais em `aguardando`; mudança `implementando → aguardando` devolve `['aguardando']`; mesmo estado em duas listas seguidas não toca; transição de vários terminais para o mesmo estado devolve o estado uma vez; estado desligado nas configurações não entra; estado tocado há menos de 2000 ms em `last` não entra e passa a entrar com 2000 ms; terminal novo que aparece depois da primeira lista já em `concluido` conta como transição; terminal que some ou termina não toca; `undefined → implementando` e `concluido → implementando` contam (volta a trabalhar).
  - hook: com `terminal_sound: false` nada toca; volume e estados vêm de `useSettings` (campos ausentes caem nos padrões); a primeira resposta de `useTerminals` só forma a base (não toca) e a seguinte toca; uma lista `undefined` (carregando ou erro) não zera a base; rajada de dez terminais em `concluido` chama `soundEngine.play` uma vez; ordem `aguardando` antes de `concluido` quando chegam juntos, com 300 ms de escalonamento.
- `TerminalSoundSettings.test.tsx`: mostra o interruptor geral, o volume, os três estados com `implementando` desligado por padrão e um botão "Testar" por estado que chama `soundEngine.unlock()` e `play` (o clique do botão é o gesto); com `useSoundUnlocked() === false` mostra "Clique na página para liberar o som" e some quando destravado; salvar manda o PUT com o mapa completo de regras (padrão `useSaveSettings`) e mostra o 400 do daemon na linha de erro; os controles têm rótulos e o aviso tem `role="status"`.
- `Layout.test.tsx` (se existir; senão no teste do hook): o primeiro `pointerdown` ou `keydown` na página chama `soundEngine.unlock()` uma vez e remove os listeners.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/domain/... ./internal/store/... ./internal/api/... -run 'Som|Sound' && pnpm -C web test --run terminalSound useTerminalSound TerminalSoundSettings`
Expected: FAIL.

- [ ] **Step 3: Implement**

1. Go: os cinco campos em `Settings` e `DefaultSettings()`; `validateSoundSettings(st domain.Settings) string` em `config.go`, chamada onde `validateKnowledgeSettings` é chamada; o diff do log de configuração (`configlog`) só muda se ele enumerar campos à mão.
2. `terminalSound.ts`: contexto criado preguiçosamente em `unlock()` (nunca no carregamento do módulo, para evitar o aviso de autoplay); `unlock` chama `ctx.resume()` e só marca desbloqueado quando `ctx.state === 'running'`; `play` envolve tudo em `try/catch`.
3. `useTerminalSound.ts`: guarda a base num `useRef<Map | null>` (nulo até a primeira lista não `undefined`), atualiza a base a cada lista (mesmo com som desligado, para ligar o som não tocar "o que já estava"), usa `planSounds` e agenda com `setTimeout` (limpando no desmonte). O hook é montado em `Layout.tsx` ao lado de `useStream()`, para tocar em qualquer tela (decisão: a spec fala "na página de Terminais", mas quem está no Board também quer saber); o listener de primeiro gesto (`pointerdown`, `keydown`) mora no mesmo efeito.
4. `TerminalSoundSettings.tsx`: seção nova "Terminais e som" no grupo "Fluxo e contexto" de `NAV_GROUPS` (`id: 'terminais'`), formato igual ao de `KnowledgeSettings.tsx` (estado local, `put('/api/settings', ...)` com `rules` completo, `ErrorLine`).
5. Anúncio por leitor de tela não repete aqui: o `role="status"` do selo (Task 3) já anuncia a mudança.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team && pnpm -C web test --run && pnpm -C web build`
Expected: tudo PASS. Teste manual (não substitui os testes): com o daemon rodando, abrir a página, clicar nela, rodar um agente Claude num terminal e ouvir os três sons; recarregar a página com o agente em andamento e confirmar silêncio.

- [ ] **Step 5: Commit**

```bash
git add internal/domain internal/api internal/store web/src
git commit -m "feat: som por estado dos terminais (Web Audio) e configuração"
```

---

## Self-Review

**Spec coverage.** Estados e detecção: Task 1 (hooks existentes, pergunta aberta) e Task 2 (`Notification`). `activity` em `TerminalInfo` e aviso por `changed`: Task 1 (`publish("terminals")`) e Task 3 (`useStream`). Sem sinal nunca inventa estado: Tasks 1 e 3. Ligação terminal e sessão: Task 1, por PID (ver divergências). Indicador com ícone, texto, esmaecer ao visitar e `role="status"`: Task 3. Som distinto por estado, só na transição, nunca ao abrir, 2 s por estado, `implementando` separável, `AudioContext` liberado no primeiro clique com aviso na Configuração: Task 4. Configuração com padrões e botão "testar": Task 4. Hook antigo sem `Notification`: Task 2 (`aguardando` só por pergunta aberta, e a saúde pede reinstalar).

**Step scan.** Cada passo de implementação dá assinatura, arquivo e valores da spec; os corpos ficam com quem implementa. Os tons são decisão do plano porque a spec os delega.

**Consistência de tipos.** `Activity`, `activityOf`, `markSeen`, `isSeen` (Task 3) são usados na Task 4 com os mesmos nomes; `ActivityRecorder.Mark/Forget` (Task 1) é o que a Task 2 usa; `domain.Activity*` são os valores JSON que `Activity` do TS espelha.

**Review Focus.** Os sete itens têm teste: 1 em Task 2, 2, 3 e 7 em Task 1, 4, 5 e 6 em Task 4.

**Proporção.** O plano é mais curto que a soma do código que descreve e só tem código onde a assinatura e o teste não bastam.
