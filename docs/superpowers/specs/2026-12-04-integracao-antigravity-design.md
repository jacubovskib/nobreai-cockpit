# Integração com o Antigravity CLI (`agy`)

## Por quê

O Cockpit já possui o núcleo de sessões (`internal/agentcore`) e o registro de agentes (`internal/agents`), criados na integração do Kiro (NAC-42), com Claude Code e Kiro como drivers. Adicionar o Antigravity CLI (`agy`) segue o mesmo modelo: um novo driver em `internal/adapter/agy` que traduz os hooks, o formato de resposta e o transcript do `agy` para o núcleo comum, sem duplicar regras de sessão.

## Objetivos

1. Sessões do `agy` aparecem no board como as do Claude e do Kiro: criadas no `SessionStart`, ligadas a card (`nobre start`/`resume`, `NOBRE_RESUME`), com prompts, arquivos lidos/editados e comandos registrados, branch/worktree acompanhados e encerradas pelo reconciliador quando o processo `agy` termina.
2. O agente `agy` recebe as mesmas instruções e avisos que o Claude e o Kiro: instruções do `nobre` via plugin nativo (`rules/AGENTS.md`), aviso de sessão registrada/repositório não cadastrado, pacote de retomada, avisos de contexto e de saída grande, e cobrança de handoff/plano no `Stop`.
3. Comandos `nobre` rodados pelo agente acham a sessão dele pelo PID (`agy`) ou pela variável de ambiente `ANTIGRAVITY_CONVERSATION_ID`.
4. Uso e contexto lidos incrementalmente do `transcript_full.jsonl` (caminho enviado em todo hook via `transcriptPath`): tokens reais (`input_tokens`, `cache_read_tokens`, `output_tokens`), modelo e maiores saídas de ferramenta.
5. Abrir e continuar pelo terminal do Cockpit com o `agy` (`agy -i <prompt>`).
6. Saúde e instalação: `nobre setup` instala o plugin do Cockpit em `~/.gemini/config/plugins/nobreai-cockpit/` quando o `agy` existe; a tela de Configuração mostra o checklist de saúde; `nobre setup --remover` desfaz removendo apenas a pasta do plugin.

## Não objetivos

- Antigravity IDE / Antigravity 2.0 App. O foco é o CLI (`agy`), embora o plugin em `~/.gemini/config/plugins/` seja compatível com o sistema de customizações do Antigravity.
- Integração com o Second Brain (Confluence Q&A) nesta etapa.
- Status line (o `agy` já tem rodapé próprio), importação de memórias ou RTK.
- Alterar o comportamento do Claude ou do Kiro.

## Fatos verificados (spike ao vivo com `agy` 1.5.24 em 2026-12-04)

Testes executados em diretório temporário com hooks capturando stdin, env e árvore de processos (`agy -p ... --dangerously-skip-permissions`):

- **Versão e binário:** `agy --version` imprime semver puro (ex.: `1.5.24`); instalado em `~/.local/bin/agy` ou `PATH`.
- **Árvore de processos:** `agy` (`comm: agy`) executa diretamente `sh -c <hook>`. `DetectAgentPID` encontra o ancestral `agy` normalmente.
- **Variáveis de ambiente:** hooks e comandos `run_command` recebem `ANTIGRAVITY_CONVERSATION_ID=<conversationId>` (e `NOBRE_RESUME` quando exportada ao lançar o `agy`).
- **Hooks (`hooks.json`):** JSON indexado por nome de hook (`{"nobreai-cockpit": { ... }}`). Eventos disparados: `SessionStart`, `PreInvocation`, `PostInvocation`, `PreToolUse` (`matcher: "*"`), `PostToolUse` (`matcher: "*"`), `Stop`. Não existe `UserPromptSubmit` nem `SessionEnd`.
- **Entrada do hook (stdin, JSON camelCase):** todos trazem `conversationId`, `rootConversationId`, `cwd`, `workspacePaths`, `transcriptPath`, `modelName`, `lastUserInput`, `hookEventName`.
  - `PreInvocation`: traz `invocationNum` (0 no início do turno, 1+ nas chamadas seguintes após ferramentas) e `initialNumSteps`.
  - `PreToolUse`: traz `stepIdx` e `toolCall: {id, name, args}`.
  - `PostToolUse`: traz `stepIdx`, `toolCall`, `result` (texto da saída) e `error`.
  - `Stop`: traz `executionNum`, `terminationReason`, `error`, `fullyIdle`, `continuationActive`.
  - Subagentes: quando `rootConversationId != ""` e `rootConversationId != conversationId`, o hook veio de um subagente.
- **Resposta do hook (stdout, código 0):**
  - `SessionStart` / `PreInvocation`: `{"injectSteps":[{"systemMessage":{"systemMessage":"..."}}]}` injeta contexto lido pelo modelo.
  - `PreToolUse`: **atenção — `{}` nega a ferramenta** (`tool call denied by pre-tool hook`). Saída **vazia** (`""`, código 0) é neutra e preserva o fluxo normal de permissões do usuário. Para bloquear: `{"decision":"deny","reason":"..."}`.
  - `PostToolUse`: saída vazia (`""`) ou `{}` não altera o resultado; não aceita `injectSteps`. Avisos produzidos no `ToolAfter` (ex.: saída grande) são guardados em memória pelo driver e entregues no próximo `PreInvocation`.
  - `Stop`: `{"decision":"continue","reason":"..."}` segura o fim do turno e faz o agente continuar com `continuationActive: true` no próximo `Stop`; saída vazia permite encerrar.
- **Ferramentas do `agy`:** leitura (`read_file`, `view_file`, `grep_search`, `find_by_name`, `list_dir` — `args.Path`), edição (`edit_file`, `write_file`, `replace_file_content`, `multi_replace_file_content` — `args.Path`), comando (`run_command` — `args.CommandLine`; saída começa com `Command exited with code N.`).
- **Transcript em disco:** `transcriptPath` aponta para `transcript_full.jsonl`. Linhas `type: "PLANNER_RESPONSE"` trazem `step_index`, `created_at`, `model`, `input_tokens`, `cache_read_tokens`, `output_tokens` e `tool_calls`. Linhas `type: "GENERIC"` subsequentes trazem `step_index`, `status`, `error` e `content` (saídas das ferramentas).
- **Plugin nativo:** validado com `agy plugin validate --strict` com `plugin.json` (`name` + `version`), `hooks.json` na raiz do plugin e `rules/AGENTS.md`.
- **Lançar:** `agy -i <prompt>` (`--prompt-interactive`) inicia uma conversa interativa com o prompt inicial.

## Desenho

### Driver `internal/adapter/agy`

- **Identidade:** nome `"agy"`, nome de tela `"Antigravity"`, processo `"agy"`, variável de sessão `"ANTIGRAVITY_CONVERSATION_ID"`.
- **Instalação isolada via plugin:** escreve apenas em `~/.gemini/config/plugins/nobreai-cockpit/` (`plugin.json`, `hooks.json`, `rules/AGENTS.md`). `SetupInstall` pula sem erro se o binário `agy` não existir na máquina; `SetupUninstall` remove apenas esses arquivos (e a pasta do plugin se ficar vazia). Nada dos arquivos do usuário é editado.
- **Tradução de eventos (`Translate`):**
  - `SessionStart` → `agentcore.Started` (`Source: "startup"`).
  - `PreInvocation` → `agentcore.Prompt` somente quando `invocationNum == 0` e não for a continuação imediata de um `Stop` que segurou o turno (controlado por um mapa em memória `heldTurn` por sessão); nos demais casos → `agentcore.Other`.
  - `PreToolUse` → `agentcore.ToolBefore`.
  - `PostToolUse` → `agentcore.ToolAfter` (com `OutputBytes = len(result)` e `ExitCode` extraído de `Command exited with code N.`).
  - `Stop` → `agentcore.TurnEnd` (`StopActive: continuationActive`).
- **Formatação de respostas (`Render`):**
  - `ToolBefore`: bloqueio → `{"decision":"deny","reason":...}`; neutro → saída vazia `""` (nunca `{}`).
  - `TurnEnd`: segurar turno → marca `heldTurn[sessionID]` e responde `{"decision":"continue","reason":...}`; neutro → saída vazia `""`.
  - `ToolAfter`: se houver textos em `r.Context`, guarda em `pendingCtx[sessionID]` e devolve saída vazia `""`.
  - `Started` / `Prompt` / `Other` (em `PreInvocation`): combina textos pendentes de `pendingCtx[sessionID]` com `r.Context` e devolve `{"injectSteps":[{"systemMessage":{"systemMessage":...}}]}`.
- **Ingestão (`Ingester` / `Observer`):**
  - Lê `transcriptPath` incrementalmente por offset no `TurnEnd` (e `Prompt` via `Observer`, para capturar o último turno).
  - Cada linha `PLANNER_RESPONSE` com tokens gera `UsageRow` (`MessageID: "step-<N>"`, `Input`, `CacheRead`, `Output`, `Model`) e `ContextTurn` (`Tokens: Input + CacheRead`, detectando compactação se os tokens caírem para menos da metade do turno anterior).
  - `tool_calls` + linhas `GENERIC` seguintes (correlacionadas pelo índice de passo `step_index`) alimentam `ToolOutput` para o ranking de maiores saídas.
- **Janela de contexto:** em `internal/store/context_live.go`, modelos com prefixo `gemini-` fora da tabela `ModelWindows` usam janela de 1.000.000 tokens (não estimada como 200k).
- **Ausência de `SessionEnd`:** o reconciliador encerra a sessão quando o processo `agy` sai + `GraceMin`. Na bateria `internal/agentcore/contracttest`, o teste de `End` passa a ser opcional quando `Fixtures.End` estiver vazio.
- **Limites em dólares:** como o `agy` roda sob cota/conta (sem tabela de preço USD por padrão), os tokens são contabilizados sem custo USD; para não ser bloqueado por limites em dólares de outros agentes, o driver implementa `SpendsCredits() bool { return false }` (sem preço USD o gasto em dólares fica 0) — ou pode optar por não ser bloqueado se no futuro houver tabela de preços Gemini.

### Registro e UI

- `internal/agents/agents.go`: `"agy"` em `Known`, `displayNames` (`"Antigravity"`) e `Compiled()`.
- `cmd/nobred/main.go`: registra `agy.New(...)` no `agents.Registry`, configura `SearchPATH` e `defer agyAdapter.Wait()`.
- Frontend: `web/src/ui/agents.ts`, `web/src/styles/tokens.css`, `web/src/team/ui.tsx`, `web/src/pages/Board.tsx`, `web/src/pages/Analytics.tsx`, `web/src/pages/Prompts.tsx`.
