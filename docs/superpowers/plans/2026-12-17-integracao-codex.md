# Integração com o Codex CLI — plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** O Codex CLI passa a funcionar no Cockpit como Claude, Kiro e Antigravity (sessões, terminais, instruções, saúde/instalação, uso e limites), com uma conta só.

**Architecture:** Driver novo `internal/adapter/codex` sobre `internal/agentcore`, no molde de `internal/adapter/agy` e `internal/adapter/kiro`. Os ganchos do Codex têm o formato dos do Claude; o uso vem do gancho `PostModelRequest` e as janelas do plano vêm do histórico em disco (`transcript_path`). A instalação mescla arquivos em `~/.codex`.

**Tech Stack:** Go (daemon `nobred`, CLI `nobre`, SQLite), React + TypeScript + Vitest (`web/`).

**Spec:** `docs/superpowers/specs/2026-12-17-integracao-codex-design.md` — leia inteira antes de qualquer tarefa; os formatos de payload estão em "Fatos verificados".

## Global Constraints

- Uma conta só: `~/.codex`, ou `$CODEX_HOME` se definido. Nada de cadastro de contas.
- Textos de tela, mensagens, comentários e documentação em português.
- Nenhuma migração de banco. Se uma for inevitável, pare e avise: o número seria depois da 038 (reservada por `feat/second-brain-2`).
- Não mudar o comportamento de Claude, Kiro e Antigravity; os testes deles continuam passando sem alteração de expectativa (exceto os dois testes de tela que afirmam "Codex em breve").
- Windows: caminhos por `internal/paths`, binário por `internal/adapter/binutil.go` (`ExeName`, `IsExecutableFile`, `QuoteCommandBin`); checagens POSIX de permissão só com `runtime.GOOS != "windows"`.
- Repositório público: fixtures sem id de conta, e-mail, nome de usuário ou caminho pessoal (use `/home/dev/proj`, ids fictícios).
- Testes Go que dependem de concorrência sincronizam por canal, nunca por `sleep`.
- Antes de cada commit rode o teste **sem pipe** e confira a saída. Mensagens de commit terminam com `Co-Authored-By: Claude Fable 5.2 <noreply@anthropic.com>`.
- Trabalhe só em `.worktrees/codex`. Não rode `make update` nem reinicie o `nobred`. Não faça push.

## Review Focus

1. `~/.codex/hooks.json` já existe com ganchos do usuário, ou é JSON inválido → os ganchos do usuário ficam intactos; com JSON inválido nada é escrito e o erro diz o arquivo. (Tarefa 5)
2. `PostModelRequest` repetido para a mesma resposta (`attempt_number` > 1 ou gancho reentregue) → o uso não é contado duas vezes. (Tarefa 3)
3. `PostModelRequest` com `status` diferente de `completed`, sem `token_usage`, ou com `cached_input_tokens` maior que `input_tokens` → nenhuma linha negativa, nenhum erro no gancho. (Tarefa 3)
4. Histórico ausente, ilegível, truncado no meio de uma linha, ou `rate_limits` com janela nula → o gancho responde normalmente e nenhuma leitura errada é gravada. (Tarefa 4)
5. Sessão antiga retomada com leitura de plano velha → não sobrescreve a leitura vigente mais nova. (Tarefa 4)

---

### Task 1: Confirmações ao vivo e fixtures

Sem código de produto. Resolve a seção "A confirmar ao vivo" da spec e produz as fixtures das tarefas seguintes.

**Files:**
- Create: `internal/adapter/codex/testdata/hooks/{SessionStart,SessionStartResume,UserPromptSubmit,PreToolUseBash,PostToolUseBash,PreToolUsePatch,PostToolUsePatch,PostToolUsePatchMulti,PostModelRequest,Stop,StopActive,SessionEnd}.json`
- Create: `internal/adapter/codex/testdata/rollout.jsonl` (histórico real reduzido às linhas `session_meta`, `token_usage_record`, `event_msg/token_count` e `task_complete`, saneado)
- Modify: `docs/superpowers/specs/2026-12-17-integracao-codex-design.md` (seção "A confirmar ao vivo": cada item vira o resultado observado)

**Interfaces:**
- Produces: as fixtures acima; o resultado de cada um dos 8 itens, gravado na spec.

- [ ] **Step 1:** Numa pasta temporária fora do repositório, monte `.codex/hooks.json` com um script que grava o stdin de cada evento e rode `codex exec --trust --dangerously-bypass-hook-trust -s workspace-write --json "<prompt>"` cobrindo: um comando de shell, um `apply_patch` em um arquivo e outro em dois arquivos, e um `codex exec resume <id>`. Os payloads viram as fixtures, com `cwd` trocado por `{{cwd}}`, `transcript_path` por `{{transcript}}` e ids por valores fictícios.
- [ ] **Step 2:** Confirme os itens 1 a 8 da spec. Para os itens 1 (regra no nível do usuário) e 5 (TUI interativa) é preciso escrever em `~/.codex` e abrir a TUI: use `nobre run codex` num terminal, ou peça ao usuário que rode `/hooks` e um prompt; **não** deixe arquivos de teste em `~/.codex` ao terminar. O que não puder ser confirmado sem o usuário fica marcado "não confirmado" na spec e vale a saída de reserva que ela já define.
- [ ] **Step 3:** Para o item 3 (`used_percent`), leia a última linha `token_count` do histórico mais recente depois dos testes e anote o valor e a escala.
- [ ] **Step 4:** Atualize a seção da spec com os resultados e commite spec + fixtures: `docs: confirmações ao vivo do Codex e fixtures (NAC-200)`.

---

### Task 2: Driver — tradução, respostas, lançar e retomar

**Files:**
- Create: `internal/adapter/codex/codex.go`, `hooks.go` (payload), `translate.go`, `render.go`
- Create: `internal/adapter/codex/translate_test.go`, `render_test.go`, `contract_test.go`
- Modify: `internal/agentcore/event.go` (campo novo em `Tool`), `internal/agentcore/core.go` (~linha 318, registro de arquivo), `internal/agentcore/contracttest/contract.go` (leitura opcional)
- Test: `internal/agentcore/core_test.go` (caminhos extras)

**Interfaces:**
- Produces:
  - `func New(st *store.Store, deps adapter.Deps) *Adapter`; `(*Adapter).Wait()`
  - `Name() == "codex"`, `ProcessNames() == []string{"codex"}`, `SessionEnv() == "CODEX_THREAD_ID"`, `GuideName() == "as instruções do Cockpit no AGENTS.md do Codex"`
  - `LaunchCommand(bin, prompt)` → `[bin, prompt]` (`[bin]` se vazio); `ResumeCommand(bin, id)` → `[bin, "resume", id]` (`[bin]` se vazio)
  - `agentcore.Tool.ExtraPaths []string` — arquivos além de `Path` no mesmo evento (só `ToolEdit`); o núcleo grava um registro de arquivo para `Path` e um para cada item, com as mesmas regras.
  - `contracttest.Fixtures.ReadAfter` vazio = o agente não tem ferramenta de leitura; os cenários que a usam pulam esse passo (mesmo tratamento já dado a `End`).
  - `type modelUsage struct{ ResponseID, Model, Kind, AgentID, Status string; Input, Cached, CacheWrite, Output int64 }` e `(*Adapter).takeUsage(sessionID string) []modelUsage` — o `Translate` de `PostModelRequest` guarda o uso por sessão; a Tarefa 3 consome.

- [ ] **Step 1: Testes de tradução (falhando)** em `translate_test.go`, lendo as fixtures da Tarefa 1:

```go
func TestTranslate(t *testing.T) {
	// SessionStart        → Kind Started, Source "startup", ProviderSessionID e TranscriptPath preenchidos
	// SessionStartResume  → Source "resume"
	// UserPromptSubmit    → Kind Prompt, Prompt == texto da fixture
	// PreToolUseBash      → ToolBefore, Tool{Name:"Bash", Kind:ToolCommand, Command:<da fixture>}, ExitCode nil
	// PostToolUseBash     → ToolAfter, OutputBytes == len(tool_response), ExitCode nil
	// PostToolUsePatch    → ToolAfter, Kind ToolEdit, Path == filepath.Join(cwd, "nota.txt"), ExtraPaths vazio
	// PostToolUsePatchMulti → Path == primeiro arquivo, ExtraPaths == os demais, na ordem do patch
	// Stop / StopActive   → TurnEnd, StopActive false / true
	// SessionEnd          → Ended, ReasonCode "other"
	// PostModelRequest    → Other; a.takeUsage(sid) devolve 1 item com ResponseID, Model e tokens da fixture
	// evento desconhecido ("PreCompact") → Other, sem erro
	// JSON inválido → erro
}
```

- [ ] **Step 2:** `go test ./internal/adapter/codex/` — FAIL (pacote não existe).
- [ ] **Step 3: Implementar.** `patchPaths(patch, cwd string) []string` extrai os caminhos das linhas `*** Update File: `, `*** Add File: ` e `*** Delete File: ` (e o destino de `*** Move to: `), sem repetir, resolvidos contra `cwd` quando relativos. Subagente: `agent_id` no payload preenche `Event.SubagentID`. `takeUsage` esvazia a fila da sessão; a fila é limitada a 256 itens por sessão (descarta os mais antigos) e é apagada no `Ended`.
- [ ] **Step 4: Testes de resposta (falhando) e implementação** em `render_test.go`/`render.go`: mesmo JSON do driver do Claude (`internal/adapter/claude/render.go`) para bloqueio (`permissionDecision: "deny"`), segurar turno (`{"decision":"block","reason":...}`) e contexto (`additionalContext` com `hookEventName` do evento); resposta vazia → `Stdout == ""`. Para `ToolAfter` com contexto: siga o resultado do item 2 da Tarefa 1 (direto no `PostToolUse`, ou fila por sessão entregue no próximo `Prompt`, como `enqueueContext`/`drainContext` do `agy`).
- [ ] **Step 5: Núcleo.** Teste em `core_test.go`: um `ToolAfter` de edição com `Path: "a.go"` e `ExtraPaths: []string{"b.go"}` grava dois arquivos editados na sessão. Implemente o campo e o laço. Rode `go test ./internal/agentcore/... ./internal/adapter/...` — tudo PASS, sem mudar expectativas dos outros drivers.
- [ ] **Step 6: Contrato.** `contract_test.go` no molde de `internal/adapter/kiro/contract_test.go`, com `ReadAfter` vazio, `DecodeContext` e `DecodeHold` lendo o JSON acima. Torne a leitura opcional em `contracttest`. `go test ./internal/adapter/... ./internal/agentcore/...` — PASS.
- [ ] **Step 7:** Commit `feat(codex): driver do Codex sobre o núcleo de sessões (NAC-200)`.

---

### Task 3: Uso e contexto pelo `PostModelRequest`

**Files:**
- Create: `internal/adapter/codex/usage.go`, `usage_test.go`

**Interfaces:**
- Consumes: `takeUsage` (Tarefa 2); `store.UpsertUsage`, `store.ContextCursor`, `store.SaveContext`, `store.SetSessionModel`, `store.SetTranscriptPath`.
- Produces: `(*Adapter).Observe(sess domain.Session, ev agentcore.Event)` (implementa `agentcore.Observer`); `func usageRow(sessID string, u modelUsage, at time.Time) (domain.UsageRow, bool)`.

- [ ] **Step 1: Testes (falhando):**

```go
func TestUsageRow(t *testing.T) {
	// fixture: input 12381, cached 9472, cache_write 0, output 60
	// → Input 2909, CacheRead 9472, CacheWrite 0, Output 60, MessageID == response_id, Model == "gpt-6.3-astra"
	// cached 500 > input 400 → Input 0 (nunca negativo), ok true
	// status "failed" ou tokens todos zero → ok false
}
func TestObserveRecordsUsageOnce(t *testing.T) {
	// dois PostModelRequest com o mesmo response_id → uma linha de uso (UpsertUsage por MessageID)
	// dois response_id diferentes → duas linhas; modelo da sessão == o do último
}
func TestObserveContextTurns(t *testing.T) {
	// chamada kind "sampling" sem agent_id → um ContextTurn com Tokens == input_tokens (12381),
	//   Input 2909, CacheRead 9472, Turn == LastTurn+1, MessageID == response_id
	// chamada com agent_id (subagente) → linha de uso sim, ContextTurn não
	// queda de Tokens para menos da metade do turno anterior → Segment+1 (compactação), como no agy
}
```

- [ ] **Step 2:** `go test ./internal/adapter/codex/ -run 'Usage|Observe'` — FAIL.
- [ ] **Step 3: Implementar `Observe`.** Em todo evento com `TranscriptPath`, grave-o na sessão (`SetTranscriptPath`) se mudou. Depois consuma `takeUsage`: `UpsertUsage` das linhas e `SaveContext(sess.ID, path, false, nil, turns, off, st)` com `off` e `st` vindos de `ContextCursor` (o offset do arquivo **não** avança aqui; ele é da Tarefa 4). Sem `st` (adaptador no `nobre`) não faz nada. Erros vão para log, nunca para o gancho. Chame `publish("usage")` no mesmo padrão dos outros drivers.
- [ ] **Step 4:** `go test ./internal/adapter/codex/` — PASS. Commit `feat(codex): uso e contexto por chamada de modelo (NAC-200)`.

---

### Task 4: Janelas do plano e janela de contexto

**Files:**
- Create: `internal/adapter/codex/plan.go`, `plan_test.go`
- Modify: `internal/store/planlimits.go` (regra de vigência), `internal/store/context_live.go` (`fillWindow`, ~linha 234)
- Test: `internal/store/planlimits_test.go`, `internal/store/context_live_test.go` (ou o arquivo de teste que já cobre `fillWindow`)

**Interfaces:**
- Consumes: `store.RecordPlanLimits(domain.PlanReading)`, `store.ContextCursor`, `store.SetFileOffset`.
- Produces:
  - `func parsePlan(r io.Reader) (reading domain.PlanReading, found bool, consumed int64)` — última linha `event_msg`/`token_count` completa do trecho; `consumed` para no fim da última linha completa.
  - `(*Adapter).Ingest(sess domain.Session, ev agentcore.Event)` (implementa `agentcore.Ingester`): lê em segundo plano no `TurnEnd` e no `Ended`; `Observe` também dispara a leitura no `Prompt`.
  - No store: `func planSessionSourced(agent string) bool` — `true` para `"claude"` e `"codex"`; `RecordPlanLimits`, `vigentePlanFor` e as consultas de "última leitura" usam essa função onde hoje comparam `agent == "claude"` / `agent != "claude"`.
  - Em `context_live.go`: `var codexWindows = map[string]int64{...}` e o caso `strings.HasPrefix(model, "gpt-")` → 272000.

- [ ] **Step 1: Testes do leitor (falhando):**

```go
func TestParsePlan(t *testing.T) {
	// testdata/rollout.jsonl → FiveHour (window_minutes 300) e SevenDay (10080) com UsedPct e ResetsAt
	//   (resets_at em segundos Unix), Agent "codex", Group "", At == timestamp da linha
	// primary com window_minutes 10080 e secondary 300 (invertidos) → mesmas janelas: a chave é window_minutes
	// secondary null → SevenDay nil, FiveHour preenchido
	// window_minutes desconhecido (ex. 60) → ignorado
	// última linha cortada no meio → usa a anterior; consumed não inclui a linha cortada
	// arquivo sem token_count → found false
}
```

- [ ] **Step 2: Testes do store (falhando)** em `planlimits_test.go`:

```go
func TestRecordPlanLimitsCodexKeepsVigente(t *testing.T) {
	// leitura codex: five_hour 40%, resets 15:00, At 12:00
	// leitura codex de sessão antiga: five_hour 10%, resets 11:00 (janela anterior), At 12:05 → descartada; vigente segue 40%
	// leitura codex: mesma janela (resets 15:00), 35%, At 12:06 → descartada (não regride); vigente 40%
	// leitura agy nas mesmas condições → continua valendo a última recebida (comportamento atual, inalterado)
}
```

- [ ] **Step 3: Teste da janela de contexto (falhando):** `gpt-6.2-sol` → 500000; `gpt-6.3-astra` → 272000; `gpt-desconhecido` → 272000; modelo presente em `Settings.ModelWindows` → o valor do usuário vence; `claude-*` e `gemini-*` inalterados. Valores da tabela: 500000 para `gpt-6.2-sol`, `gpt-6.1-sol`, `gpt-6.1-terra`; 272000 para os demais listados na spec.
- [ ] **Step 4:** Rode os três — FAIL. Implemente. A leitura do arquivo segue `readLocked`/`ingestAsync` do `agy` (mutex por sessão, `wg`, `quit`, offset por `ContextCursor`/`SetFileOffset`); arquivo ausente ou ilegível → log e fim. Se a Tarefa 1 mostrou que a linha `token_count` é gravada depois do `Stop`, use `retries` como o Kiro (`2s`, `6s`).
- [ ] **Step 5:** `go test ./internal/store/ ./internal/adapter/codex/` — PASS, incluindo os testes de plano do Claude e do `agy` sem mudança. Commit `feat(codex): janelas do plano e janela de contexto (NAC-200)`.

---

### Task 5: Instalação, remoção e saúde

**Files:**
- Create: `internal/adapter/codex/detect.go`, `install.go`, `instructions.md`, `install_test.go`, `detect_test.go`

**Interfaces:**
- Produces:
  - `type Paths struct{ Home, HooksFile, RulesFile, AgentsFile, AgentsOverride string; SearchPATH func() string; Nobre string }`; `DefaultPaths()` usa `$CODEX_HOME` ou `~/.codex`; `(*Adapter).SetPaths(Paths)`.
  - `Binary()`, `Detect()`, `Health() []adapter.Check`, `WatchedFiles() []string`, `PlanInstall()`, `Install()`, `SetupInstall(nobre string, dry bool)`, `SetupUninstall(dry bool)`, `NobreBinary()` — mesmas assinaturas do Kiro.
  - Constantes: `rulesName = "nobreai-cockpit.rules"`; conteúdo da regra `prefix_rule(pattern=["nobre"], decision="allow")` + quebra de linha; marcadores `<!-- nobreai-cockpit:início -->` e `<!-- nobreai-cockpit:fim -->`.
  - `hookEvents = []string{"SessionStart","UserPromptSubmit","PreToolUse","PostToolUse","PostModelRequest","Stop","SessionEnd"}`; comando gravado: `<nobre entre aspas> hook codex <Evento>`.
  - Chaves do checklist: `binary`, `hooks`, `rules`, `instructions`, `login`, `hooks_trusted`.

- [ ] **Step 1: Testes de instalação (falhando)** com `Paths` em `t.TempDir()`:

```go
func TestInstall(t *testing.T) {
	// casa vazia → cria hooks.json com os 7 eventos, rules/nobreai-cockpit.rules e AGENTS.md com o bloco marcado
	// hooks.json já tem um gancho do usuário em PreToolUse e um evento que o Cockpit não usa → ambos preservados, byte a byte no conteúdo
	// instalar duas vezes → segunda vez Changed vazio (idempotente) e hooks.json idêntico
	// hooks.json inválido → erro citando o caminho; nenhum arquivo alterado
	// AGENTS.override.md existe e não é vazio → o bloco vai nele; AGENTS.md não é tocado
	// AGENTS.md com texto do usuário → texto preservado; bloco acrescentado no fim; reinstalar troca só o conteúdo entre os marcadores
	// caminho do nobre mudou → só as entradas do Cockpit são reescritas
	// PlanInstall → mesmo Changed, nada escrito
	// codex ausente em SetupInstall → sem erro, uma mensagem dizendo que pulou
}
func TestUninstall(t *testing.T) {
	// remove as entradas do Cockpit do hooks.json (as do usuário ficam; arquivo só com o Cockpit volta a não ter a chave do evento),
	// apaga o arquivo de regra e tira o bloco marcado; AGENTS.md que só tinha o bloco fica vazio ou é removido
}
```

- [ ] **Step 2:** FAIL. Implemente reaproveitando a lógica de `internal/adapter/claude/install.go` (`isOurs`, `stripOurs`, `mergeHooks`, backup, escrita atômica): se der para usar essas funções sem mudar o comportamento do Claude, exporte-as; senão copie o mínimo. A mensagem final de `Install`/`SetupInstall` inclui: `Abra o codex e rode /hooks para aprovar os ganchos do Cockpit.`
- [ ] **Step 3: Testes de saúde (falhando):**

```go
func TestChecks(t *testing.T) {
	// tudo instalado, nenhum gancho recebido → hooks_trusted pendente (OK false), Detail contém "/hooks"
	// recebidos SessionStart, UserPromptSubmit e Stop depois da instalação, PostModelRequest não → pendente, Detail cita "PostModelRequest"
	// recebidos os 4 (SessionStart, UserPromptSubmit, PostModelRequest, Stop) depois do mtime do hooks.json → OK
	// hooks.json reescrito depois (mtime novo) → volta a pendente
	// regra ausente → rules falha com Code "missing"; bloco ausente → instructions falha
}
```

- [ ] **Step 4:** Implemente. O driver grava o horário do último gancho de cada evento em memória e no KV do store (`PutKV("codex_hooks_seen", map[string]time.Time)`, no máximo uma escrita por evento a cada minuto); `hooks_trusted` compara com o mtime de `HooksFile`. `login`: `codex login status` com timeout de 5 s; saída contendo "Logged in" → OK.
- [ ] **Step 5:** `go test ./internal/adapter/codex/` — PASS. `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./internal/adapter/codex/` — sem erro. Commit `feat(codex): instalação, remoção e saúde (NAC-200)`.

---

### Task 6: Registro, medidor do plano e troca de agente

**Files:**
- Modify: `internal/agents/agents.go` (`Compiled`), `cmd/nobred/main.go` (~linha 167, registro e `defer Wait()`), `internal/api/planlimits.go` (~linhas 467 e 528), `internal/accounts/switchbook.go` (`HoldProviderText`), `internal/api/handoff_excerpt.go` (`providerTargetLabel`), `internal/api/switch_provider.go`, `internal/api/terminal_chat.go` (`resolveCheapestModel`)
- Test: os `_test.go` correspondentes; `cmd/nobre` (setup) se houver teste por agente, como `setup_kiro_test.go`

**Interfaces:**
- Consumes: `codex.New`, `Wait`, `SetPaths` (Tarefas 2 e 5).
- Produces: `var planProviders = []string{"agy", "codex"}` em `internal/api/planlimits.go`, percorrido nos dois pontos que hoje citam `"agy"`; `/api/agents` devolve `codex` com `installable: true`.

- [ ] **Step 1: Testes (falhando):**
  - `internal/agents`: `Compiled()` contém um driver de nome `codex`; `SessionEnvs()["codex"] == "CODEX_THREAD_ID"`; `Static()` contém `"codex"`.
  - `internal/api` (planlimits): com uma leitura gravada para `codex` (five_hour 85%), `GET` do medidor devolve um item em `providers` com `agent: "codex"`; com 100% e empresa que permite o provider, a lista de alertas tem `{Kind: "plan_limit", Agent: "codex"}`; empresa que não permite `codex` → nenhum dos dois. Os casos do `agy` continuam iguais.
  - `internal/accounts`: `HoldProviderText` com destino `codex` contém "Codex"; com destino `claude` e conta `x` continua "Claude (x)".
  - `internal/api`: `providerTargetLabel("codex", "")` → "Codex"; `resolveCheapestModel("codex")` → o id decidido na Tarefa 7 (veja lá; se o atalho sair, devolve `""`).
  - Troca de provider: o teste existente de `agy → claude` ganha um caso `claude → codex` verificando o argv `[codex, <prompt>]` com as flags de modelo antes do prompt.
- [ ] **Step 2:** FAIL. Implemente. Em `extractRecentExcerpt`/`parseTranscriptJSONL`, rode o ramo do Codex contra `internal/adapter/codex/testdata/rollout.jsonl` num teste; se o formato não bater, ajuste o ramo ou faça-o devolver vazio (a troca segue só com o resumo do card).
- [ ] **Step 3:** `go build ./... && go test ./internal/... ./cmd/...` — PASS. Commit `feat(api): Codex no registro, no medidor do plano e na troca de agente (NAC-200)`.

---

### Task 7: Tela — modelos, preços, medidor e fim do "em breve"

**Files:**
- Modify: `web/src/pages/terminals/agentModels.ts`, `web/src/pages/config/priceCatalog.ts`, o componente do medidor de plano que hoje mostra o Antigravity (ache por `providers` em `web/src`), `web/src/pages/screens16.test.tsx`, `web/src/pages/kiro.test.tsx`
- Test: `agentModels.test.ts`, `priceCatalog.test.ts` (crie se não existirem), teste do medidor

**Interfaces:**
- Consumes: `/api/agents` com `codex` instalável; medidor com `providers[].agent == "codex"` (Tarefa 6).
- Produces: `OFFICIAL_PRICES` com provider `'OpenAI'`; id do modelo mais barato do Codex (usado na Tarefa 6).

- [ ] **Step 1: Preços.** Consulte a página oficial de preços da API da OpenAI **hoje** e registre no comentário do topo a data e a URL (em `PRICE_SOURCES.OpenAI`). Para cada modelo da lista da spec com preço público: `input`, `output`, `cacheRead`; `cacheWrite` = o publicado, ou o preço de entrada se não houver. Modelo sem preço público fica fora. Se a página não puder ser consultada, não invente: deixe o catálogo sem OpenAI, tire o atalho "Mais barato" do Codex e registre isso no relatório da tarefa.
- [ ] **Step 2: Testes (falhando):**
  - `agentModels`: a lista do Codex não contém `gpt-5.1-codex`; contém `gpt-6.3-astra`, `gpt-6.2-sol` e `gpt-6-luna`; `resolveLiveModel('codex', 'cheapest')` devolve o mesmo id que o backend (ou o atalho não existe).
  - `priceCatalog`: `officialPrice('gpt-6.3-astra')` definido com `provider: 'OpenAI'` (se houver preço público); nenhum `cacheWrite` nulo nos itens OpenAI.
  - Medidor: com `providers: [{agent: 'codex', five_hour: {used_pct: 42, ...}, seven_day: {...}}]` aparece uma linha "Codex" com as duas janelas.
  - `screens16.test.tsx` e `kiro.test.tsx`: os casos "codex fica em breve"/"Codex desabilitado" passam a usar a resposta real (`installable: true`) e verificam o botão "Instalar o que falta" e o rádio habilitado; mantenha um caso "em breve" só se ainda existir agente sem driver.
- [ ] **Step 3:** Implemente. `cd web && npx vitest run` — PASS; `npx tsc --noEmit` — sem erro. Commit `feat(web): modelos e preços do Codex, medidor do plano e Codex instalável (NAC-200)`.

---

### Task 8: Documentação e verificação final

**Files:**
- Modify: `README.md` e os documentos em `docs/` que listam agentes suportados (ache por "Antigravity")
- Create: `docs/codex.md` (se os outros agentes tiverem página própria; senão, seção no documento existente)

- [ ] **Step 1:** Documente: instalar (`nobre setup`), aprovar os ganchos (`/hooks` no Codex, e de novo quando o Cockpit avisar que mudaram), o que a regra libera (só o comando `nobre` fora da área restrita), como o gasto aparece (valor estimado pela tabela de preços + janelas de 5 horas e semanal), como remover, e o limite desta entrega (uma conta; leituras de arquivo podem não aparecer).
- [ ] **Step 2: Verificação completa**, sem pipe:

```bash
make test
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team
```

Esperado: tudo verde, zero erro.
- [ ] **Step 3:** `nobre setup --dry-run` com o binário compilado do worktree (`go run ./cmd/nobre setup --dry-run`) lista as mudanças do Codex sem escrever nada.
- [ ] **Step 4:** Commit `docs: Codex no Cockpit (NAC-200)`. Atualize o card: `nobre test "<passos do usuário>"` e `nobre note`.

---

## Depois do plano (com o usuário)

Teste ao vivo que só o usuário faz, com os agentes do Cockpit parados: `make update` no `main` atualizado, `nobre setup`, abrir o Codex e aprovar com `/hooks`, abrir um terminal Codex num card e conferir board, Analytics e medidor.
