# Integração com o Codex CLI — design

Card: NAC-200 · Data: 2026-12-17

## Intenção

O usuário assinou o Codex (plano ChatGPT Plus) e quer usá-lo no Cockpit como já usa Claude Code, Kiro e Antigravity: sessões no board ligadas a card, abrir e continuar pelos Terminais, instruções do `nobre`, saúde e instalação, uso e limites.

Hoje o Codex é só um nome reservado: está em `agents.Known`, tem cor, ícone e lista de modelos na tela, e aparece como "em breve" na Configuração e no Continuar. Falta o driver.

## Objetivos

1. Sessões do `codex` aparecem no board como as dos outros agentes: criadas no `SessionStart`, ligadas a card (`nobre start`/`resume`, `NOBRE_RESUME`), com prompts, arquivos lidos e editados e comandos registrados, branch/worktree acompanhados, encerradas no `SessionEnd` ou pelo reconciliador.
2. O agente recebe as mesmas instruções e avisos: instruções do `nobre`, aviso de sessão registrada ou repositório não cadastrado, pacote de retomada, avisos de contexto e de saída grande, cobrança de handoff/plano no fim do turno.
3. O `nobre` rodado pelo agente funciona dentro da área restrita do Codex e acha a sessão dele.
4. Uso por chamada de modelo (tokens e modelo) e janelas do plano (5 horas e semanal) registrados.
5. Gasto **no mesmo padrão do Claude** (decisão do usuário): tokens × tabela de preços dão um valor em dólar; esse valor conta para os limites em dólar ("Limite diário de Codex", ação de avisar ou pausar); as janelas do plano aparecem no medidor.
6. Abrir, continuar e retomar pelo terminal do Cockpit.
7. Saúde e instalação: `nobre setup` instala a integração quando o `codex` existe; a Configuração mostra o checklist e sai do "em breve"; `nobre setup --remover` desfaz.
8. Troca manual de agente (NAC-193) aceita o Codex como origem e destino, como já aceita Kiro e Antigravity.

## Não objetivos

- **Várias contas do Codex.** Decisão do usuário em 2026-12-17: uma conta só (`~/.codex`); volta-se a isso quando houver necessidade. Também fica fora a refatoração das contas para todos os agentes.
- Rodízio automático e troca de conta do Codex.
- Aplicativo de desktop do Codex, Codex na nuvem (`--cloud`) e `codex exec` como executor da plataforma.
- Status line do Codex, importação de memórias do Codex, RTK.
- Subagentes do Codex como sessões próprias (os hooks de subagente usam o id da sessão pai; nada a fazer).
- Uso por chave de API.

## Anti-objetivos

- Apagar ou reescrever o que o usuário já tem em `~/.codex` (ganchos, regras, instruções). Tudo do Cockpit é mesclado e identificável, e o `--remover` tira só o que é dele.
- Contar o mesmo token duas vezes no custo ou no contexto.
- Mudar o comportamento de Claude, Kiro ou Antigravity.
- Declarar a integração saudável quando os ganchos ainda não rodam (ver "Confiança nos ganchos").

## Fatos verificados (testes ao vivo com `codex-cli 0.178.0`, 2026-12-17)

Testes com `codex exec --json` numa pasta temporária, ganchos de projeto capturando stdin, ambiente e árvore de processos.

- **Binário e processo:** `~/.local/bin/codex`; `codex --version` imprime `codex-cli 0.178.0`. O processo é `codex` e é pai direto tanto do gancho quanto do shell das ferramentas (`ps -o comm= -p $PPID` dentro do shell devolve `codex`).
- **Ganchos:** `hooks.json` no formato do Claude Code: `{"hooks": {"<Evento>": [{"hooks": [{"type": "command", "command": "..."}]}]}}`. Locais documentados: `~/.codex/hooks.json` (usuário), `<repo>/.codex/hooks.json` (projeto confiável), `[hooks]` no `config.toml`. O recurso `hooks` está estável e ligado.
- **Eventos vistos:** `SessionStart`, `UserPromptSubmit`, `PreModelRequest`, `PostModelRequest`, `PreToolUse`, `PermissionRequest`, `PostToolUse`, `Stop`, `SessionEnd`. Documentados e não exercitados: `PreCompact`, `PostCompact`, `SubagentStart`, `SubagentStop`, `Interrupt`.
- **Entrada (stdin, snake_case):** comuns `session_id`, `transcript_path`, `cwd`, `hook_event_name`, `model`, `permission_mode`; eventos de turno trazem `turn_id`.
  - `SessionStart`: `source` (`startup` ao abrir, `resume` ao retomar; documentados também `clear`, `compact`, `fork`).
  - `UserPromptSubmit`: `prompt`.
  - `PreToolUse`: `tool_name`, `tool_input`, `tool_use_id`. `PostToolUse` acrescenta `tool_response` (texto).
  - `Stop`: `stop_hook_active`, `last_assistant_message`.
  - `SessionEnd`: `reason` (veio `other`), sem `model`.
  - `PostModelRequest`: `request_id`, `response_id`, `attempt_number`, `status` (`completed`…), `error`, `model`, `token_usage` `{input_tokens, cached_input_tokens, cache_write_input_tokens, output_tokens, reasoning_output_tokens, total_tokens}`.
- **Semântica dos tokens:** `input_tokens` **já inclui** os de cache (12381 + 60 = 12441 = `total_tokens`, com `cached_input_tokens` 9472). `last_usage_includes_reasoning: true` no histórico indica que o raciocínio já está dentro de `output_tokens`.
- **Ferramentas:**
  - Shell: `tool_name: "Bash"`, `tool_input.command` (texto). `tool_response` é só a saída, **sem código de saída** (comando que falhou com 2 veio só com o texto do erro).
  - Edição: `tool_name: "apply_patch"`, `tool_input.command` com o patch (`*** Begin Patch`, linhas `*** Update File: <caminho>`, `*** Add File:`, `*** Delete File:`); caminhos relativos ao `cwd`. `tool_response` começa com `Exit code: 0`.
  - Leitura de arquivo é feita por shell (`cat`, `sed`…); não há ferramenta de leitura separada.
- **Respostas dos ganchos (testadas):**
  - `SessionStart` e `UserPromptSubmit`: `{"hookSpecificOutput": {"hookEventName": "...", "additionalContext": "..."}}` chega ao modelo. Um contexto de ~30 KB chegou inteiro (começo e fim lidos pelo modelo).
  - `PreToolUse`: `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "..."}}` bloqueia a chamada. Saída vazia é neutra.
  - `Stop`: `{"decision": "block", "reason": "..."}` segura o turno; o `reason` vira o prompt de continuação e o `Stop` seguinte vem com `stop_hook_active: true`.
  - `PostToolUse` com `additionalContext`: **não testado** (ver "A confirmar").
- **Ganchos rodam fora da área restrita:** um gancho alcançou `http://127.0.0.1:7420` (HTTP 200).
- **Área restrita das ferramentas:** no modo padrão (`workspace-write`), o shell do agente **não** abre socket TCP nem conecta em socket Unix: `nobre status` falhou com `dial tcp 127.0.0.1:7420: socket: operation not permitted`.
- **Regra de liberação:** com `prefix_rule(pattern=["nobre"], decision="allow")` num arquivo `.rules` (testado em `<projeto>/.codex/rules/nobre.rules`), `nobre version` e `nobre status` rodaram e alcançaram o `nobred`, sem pedido de aprovação.
- **Ambiente dos ganchos:** o gancho herda o ambiente do processo `codex` (as variáveis do terminal que o lançou apareceram no gancho). `NOBRE_RESUME` exportada ao lançar chega ao `nobre hook`, como nos outros agentes.
- **`PostModelRequest` traz `kind`** (`"sampling"` nas chamadas normais do turno) e, segundo a documentação, `agent_id`/`agent_type` quando a chamada é de um subagente.
- **Variáveis no shell do agente:** `CODEX_THREAD_ID` e `CODEX_SESSION_ID` (iguais ao `session_id` dos ganchos), `CODEX_TOOL_CALL_ID`, `CODEX_VERSION`. Os ganchos **não** recebem essas variáveis (o id vem no stdin).
- **Confiança nos ganchos:** gancho novo ou alterado é **ignorado em silêncio** até o usuário revisá-lo (comando `/hooks` no Codex). Sem `--dangerously-bypass-hook-trust`, nenhum gancho do teste rodou e nada foi avisado. A documentação diz que a confiança é gravada contra o hash da definição e que só ganchos "gerenciados" (sistema, MDM) dispensam revisão. Não foi achado onde a confiança fica gravada nem chave para pré-aprovar.
- **Retomar:** `codex resume <id>` (e `codex exec resume <id>`) mantém o mesmo `session_id` e o mesmo `transcript_path`; o `SessionStart` vem com `source: "resume"`. `codex resume <id> <prompt>` aceita prompt.
- **Lançar:** `codex <prompt>` abre a conversa interativa com o prompt inicial.
- **Histórico em disco:** `transcript_path` aponta para `~/.codex/sessions/AAAA/MM/DD/rollout-<data>-<id>.jsonl`. Linhas com `type` e `payload`:
  - `event_msg` com `payload.type: "token_count"`: `info.model_context_window` (258400 para `gpt-6.3-astra`) e `rate_limits` `{primary: {used_percent, window_minutes: 300, resets_at}, secondary: {used_percent, window_minutes: 10080, resets_at}, plan_type: "plus", …}`; `resets_at` em segundos Unix. `used_percent` veio `0.0` (escala 0–100 presumida; ver "A confirmar").
  - `token_usage_record`: uso por resposta, com `response_id`, `model` e `usage`.
  - A documentação avisa que o formato do histórico não é interface estável.
- **Modelos reais** (de `~/.codex/models_cache.json`): `gpt-6.3-astra` (padrão visto), `gpt-6.2-astra`, `gpt-6.2-sol`, `gpt-6.1-terra`, `gpt-6.1-sol`, `gpt-6-astra`, `gpt-6-sol`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna`, cada um com `context_window`. A lista da tela (`gpt-5.1-codex*`) está desatualizada.
- **Instruções globais (documentação):** `~/.codex/AGENTS.override.md` se existir e não for vazio, senão `~/.codex/AGENTS.md`.
- **Plugins do Codex:** a documentação só cobre instalação pelo aplicativo de desktop, e ganchos de plugin também exigem revisão. Não servem de veículo.

## Abordagens consideradas

- **A) Driver `internal/adapter/codex` sobre o núcleo de sessões, instalando em `~/.codex`.** Mesmo modelo do Kiro e do Antigravity; os ganchos do Codex são quase os do Claude. **Escolhida.**
- **B) Plugin do Codex** (isolado, como o plugin do Antigravity). Descartada: sem instalação documentada pelo CLI e sem ganho na confiança dos ganchos.
- **C) Arquivos `.codex/` em cada repositório.** Descartada: suja cada projeto, depende de o projeto ser marcado confiável e não cobre pastas fora dos projetos.

Sobre o gasto, o usuário pediu misturar valor estimado e janelas do plano e depois fixou: **mesmo padrão do Claude**. Sobre contas, as alternativas (contas do Codex agora; refatorar contas para todos os agentes) foram adiadas por decisão dele.

## Desenho

### Driver `internal/adapter/codex`

- **Identidade:** nome `"codex"`, nome de tela `"Codex"` (já em `displayNames`), processo `"codex"`, variável de sessão `CODEX_THREAD_ID` (`SessionEnv()`).
- **Tradução (`Translate`):**
  - `SessionStart` → `agentcore.Started`, com `Source` repassado (`startup`, `resume`, `clear`, `compact`, `fork`), como o driver do Claude faz.
  - `UserPromptSubmit` → `Prompt`.
  - `PreToolUse` → `ToolBefore`; `PostToolUse` → `ToolAfter` com `OutputBytes = len(tool_response)`.
  - `Stop` → `TurnEnd` (`StopActive: stop_hook_active`).
  - `SessionEnd` → `End`.
  - `PostModelRequest` → `Other`, mas alimenta o uso (abaixo).
  - Demais eventos → `Other`.
- **Ferramentas:**
  - `Bash`: comando em `tool_input.command`. Código de saída: sem campo próprio; fica desconhecido (minha decisão: não inventar a partir do texto).
  - `apply_patch`: arquivos editados extraídos das linhas `*** Update File:`, `*** Add File:` e `*** Delete File:` do patch, resolvidos contra o `cwd`. Um patch pode tocar vários arquivos e hoje `agentcore.Tool` tem um caminho só. Minha decisão: campo novo e opcional no núcleo para caminhos extras (aditivo: os outros drivers não o preenchem e nada muda para eles), e o núcleo registra um arquivo por caminho.
  - Arquivos lidos: não há ferramenta de leitura; fica a cargo de quem constrói reconhecer ou não leituras simples por shell (`cat <arquivo>`). Aceitável não registrar leituras nesta entrega.
- **Respostas (`Render`):** formato do Claude — `additionalContext` em `Started`/`Prompt`; `permissionDecision: "deny"` no bloqueio de `ToolBefore`; `{"decision":"block","reason":...}` para segurar o `TurnEnd`; saída vazia quando neutro. Avisos gerados no `ToolAfter`: usar `additionalContext` no `PostToolUse` se o teste confirmar; senão guardar por sessão e entregar no próximo `Prompt`, como o driver do Antigravity.
- **Uso (por chamada de modelo):** cada `PostModelRequest` com `status: "completed"` e `token_usage` vira uma linha de uso, com `MessageID = response_id`, `Model = model` e:
  - `Input = input_tokens − cached_input_tokens − cache_write_input_tokens` (nunca negativo)
  - `CacheRead = cached_input_tokens`, `CacheWrite = cache_write_input_tokens`
  - `Output = output_tokens` (o raciocínio **não** é somado por cima)
  - contexto do turno = `input_tokens` (já inclui o cache), só das chamadas com `kind: "sampling"` e sem `agent_id` (chamadas de subagente e de compactação contam no uso, mas não mexem na leitura de contexto da sessão)

  O histórico em disco **não** é fonte de uso (formato instável); `total_token_usage` nunca é usado.
- **Janelas do plano:** no fim de turno (e no prompt seguinte, para pegar o último turno), o driver lê do `transcript_path` a última linha `token_count` e grava uma `domain.PlanReading` com `Agent: "codex"`, sem grupo. As janelas são identificadas por `window_minutes` (300 → cinco horas, 10080 → sete dias), não pela posição `primary`/`secondary`. Leitura incremental por offset, como os outros drivers. Falha ao ler ou formato desconhecido: registra em log e segue, sem derrubar o gancho. `At` da leitura é o horário da linha no histórico, não o da leitura do arquivo.

  **Regra de vigência.** `internal/store/planlimits.go` hoje trata todo agente que não é o Claude como leitura autoritativa por consulta (a última recebida vence, feita para o `agy usage`). As leituras do Codex vêm do histórico de uma sessão, como as do Claude vêm da status line de uma sessão: uma sessão antiga retomada traria valores velhos. Minha decisão: o Codex usa a regra do Claude (descartar leitura com `resets_at` mais antigo que o vigente). No store, a escolha da regra deixa de ser "é claude?" e passa a ser "leitura por sessão" (claude, codex) ou "por consulta" (agy).
- **Janela de contexto:** sem coluna nova nem migração. Em `internal/store/context_live.go`, depois de `Settings.ModelWindows` (que continua vencendo), uma tabela fixa no código com as janelas dos modelos do Codex conhecidos (valores de `context_window` do catálogo de modelos: 272.000 para os `astra`/`luna` e `gpt-6-sol`/`gpt-5.6-*`, 500.000 para `gpt-6.2-sol`, `gpt-6.1-sol` e `gpt-6.1-terra`); qualquer outro modelo `gpt-` usa 272.000 em vez dos 200 mil presumidos. Minha decisão: não gravar o `model_context_window` do histórico.
- **Gasto e limites:** o driver **não** implementa `SpendUnit` (gasto em dólar, como o Claude). Os limites em dólar valem para ele.
- **Lançar e retomar:** `LaunchCommand` → `[bin, prompt]`; `ResumeCommand` → `[bin, "resume", id]`, ou `[bin]` sem id. O modelo e o esforço escolhidos na tela já têm ramo do Codex em `modelEffortArgs` (`--model <modelo>` e `-c model_reasoning_effort=<esforço>`, inseridos antes do subcomando `resume`); conferir essa forma exata ao vivo.

### Instalação e saúde

`nobre setup` (e o "Instalar o que falta" da Configuração) pula sem erro quando o `codex` não existe. Quando existe, grava em `~/.codex` (ou `$CODEX_HOME`, se definido):

1. **Ganchos** em `hooks.json`: mescla as entradas do Cockpit (`nobre hook codex <Evento>`) com o que já houver, sem duplicar e com backup, como o instalador do Claude faz com o `settings.json`. Eventos: `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostModelRequest`, `Stop`, `SessionEnd`.
2. **Regra de liberação** em `rules/nobreai-cockpit.rules`: arquivo próprio do Cockpit com `prefix_rule(pattern=["nobre"], decision="allow")`. Depois da revisão final a regra foi estreitada para `prefix_rule(pattern=["nobre", [<subcomandos>]], decision="allow")`, só com os subcomandos que as instruções usam para registrar o trabalho no card, porque liberar qualquer `nobre` deixava o Codex rodar `nobre run <programa>`, `nobre setup --remover` e `nobre daemon` fora da área restrita.
3. **Instruções** do `nobre`: bloco marcado (início e fim identificáveis) no arquivo global ativo — `AGENTS.override.md` se existir e não for vazio, senão `AGENTS.md`. Minha decisão: bloco marcado em vez de substituir o arquivo, para preservar o que o usuário escreveu.

`nobre setup --remover` tira as entradas de gancho do Cockpit, o arquivo de regra e o bloco de instruções; nada mais.

**Confiança nos ganchos.** Depois de instalar (e a cada mudança na definição dos ganchos), o usuário precisa abrir o Codex e aprovar com `/hooks`. O instalador diz isso na mensagem final. O checklist de saúde ganha o item "Ganchos aprovados no Codex":

- sem evidência → pendente, com a instrução (`abra o codex e rode /hooks`);
- ok quando o `nobred` recebeu, depois da última instalação/alteração dos ganchos, **cada um** dos eventos que todo turno dispara: `SessionStart`, `UserPromptSubmit`, `PostModelRequest` e `Stop`. Se a confiança for por gancho e o usuário aprovar só alguns, o item continua pendente e diz quais faltam.

Minha decisão: medir pela chegada de ganchos, porque não se sabe onde o Codex guarda a confiança. Para evitar revisões repetidas, a definição dos ganchos deve ser estável entre versões do Cockpit (o comando gravado não muda sem necessidade).

Demais itens do checklist, no padrão dos outros agentes: binário e versão, ganchos instalados, regra de liberação presente, instruções presentes, login (`codex login status`).

### Registro e servidor

- `internal/agents/agents.go`: `codex.New(...)` em `Compiled()`.
- `cmd/nobred/main.go`: registra o driver com as mesmas dependências dos outros (`AccountSwitch` incluído, para a troca manual de agente).
- `internal/api/planlimits.go`: hoje o medidor e o alerta de limite do plano tratam `"agy"` de forma fixa (carregar leituras por provider e gerar `plan_limit`). Passa a valer para os providers com leitura de plano fora do Claude — `agy` e `codex` — sem duplicar o bloco. O Codex não tem grupos.
- Troca manual de agente: incluir o Codex nos dois lugares que montam o nome do destino por `switch` — `HoldProviderText` em `internal/accounts/switchbook.go` e `providerTargetLabel` em `internal/api/handoff_excerpt.go` — e na execução da troca (`internal/api/switch_provider.go`). Os textos do Claude ("Claude", "Claude (conta)") ficam como estão; os demais agentes podem usar o nome de tela do registro.
- Com o Codex como origem da troca, `extractRecentExcerpt` lê o histórico do Codex por `parseTranscriptJSONL`, que já tem ramo do Codex. Conferir esse ramo contra um histórico real da versão 0.178.0 (fixture) e, se o formato não bater, a troca segue só com o resumo do card, sem o trecho recente.
- Política de empresa (`AllowsProvider("codex")`) já funciona pelo nome.

### Tela

- Configuração e Continuar: o Codex deixa de ser "em breve" quando a API o devolve como instalável (isso já decorre do registro do driver); conferir os testes que hoje afirmam o contrário (`screens16.test.tsx`, `kiro.test.tsx`) e trocá-los por um agente realmente sem driver, ou removê-los se não sobrar nenhum.
- `web/src/pages/terminals/agentModels.ts`: lista do Codex com os modelos reais; padrão (deixar o Codex escolher), `gpt-6.3-astra`, `gpt-6.2-sol`, `gpt-6-luna` e os demais que quem constrói julgar úteis. O atalho "Mais barato" aponta para o mais barato da tabela de preços consultada; se os preços não forem achados, o atalho sai. O modelo antigo (`gpt-5.1-codex-mini`) está fixo em três lugares que mudam juntos: a lista e `resolveLiveModel` nesse arquivo, e `resolveCheapestModel` em `internal/api/terminal_chat.go`.
- `web/src/pages/config/priceCatalog.ts`: provider `OpenAI` com a página oficial de preços e os preços por milhão de tokens dos modelos acima. **Consultar a página oficial no dia; não usar preço de memória.** Modelo sem preço público fica fora do catálogo e aparece como "sem preço" até o usuário preencher. `usage.Cost` devolve "sem preço" para a linha inteira quando há tokens de escrita de cache e o preço de escrita é nulo; por isso, se a página oficial não trouxer preço de escrita de cache, o catálogo usa o preço de entrada (minha decisão), para o custo e os limites em dólar não ficarem zerados. Conferir se `baseModel` precisa tratar algum sufixo do Codex.
- Medidor do plano: linha do Codex com as janelas de 5 horas e semanal, no componente que hoje mostra o Antigravity.
- O valor em dólar do Codex aparece como os do Claude. Fica a cargo de quem constrói se a tela já distingue "estimado" para o Claude; não criar marcação nova só para o Codex.

### Documentação

`docs/` e o README: Codex na lista de agentes suportados, o passo do `/hooks`, e a regra de liberação (o que ela permite: só o comando `nobre` fora da área restrita).

## A confirmar ao vivo (primeira tarefa do plano) — resultados (`codex-cli 0.178.0`, 2026-12-17)

Cada item tem saída definida; nenhum deles volta ao usuário. As capturas saneadas estão em `internal/adapter/codex/testdata/`.

1. **Regra no nível do usuário — confirmado.** Com `~/.codex/rules/nobreai-cockpit.rules` (`prefix_rule(pattern=["nobre"], decision="allow")`) e a regra de projeto removida, `nobre version` e `nobre status` rodaram dentro do Codex (`workspace-write`) e alcançaram o `nobred`, sem pedido de aprovação. O arquivo de teste foi apagado depois. Vale o desenho: regra em `~/.codex/rules/nobreai-cockpit.rules`. A forma estreitada (lista de subcomandos no segundo elemento do padrão), adotada depois da revisão final para não liberar `nobre run`, `nobre setup` e `nobre daemon`, foi conferida com `codex execpolicy check` (casa `nobre note`, não casa `nobre run`, `nobre setup`, `nobre hook`, `nobre daemon` nem `nobre` sozinho); falta repeti-la numa sessão real do Codex.
2. **`additionalContext` no `PostToolUse` — confirmado.** Na primeira rodada o modelo (`gpt-6-luna`, esforço baixo) disse não ter recebido nada, mas o texto está gravado no histórico como mensagem `developer` logo depois da chamada; na segunda rodada, com pergunta explícita, ele respondeu o código (`VERDE-5`). Vale usar `additionalContext` no `PostToolUse` (o aviso chega, mas o modelo pode não comentá-lo sem ser perguntado); a entrega adiada fica só como reserva.
3. **Escala de `used_percent` — confirmado 0–100.** Depois de ~225 mil tokens de entrada em modelo pequeno, `primary.used_percent` veio `2.0` (janela de 300 min) e `secondary.used_percent` `0.0` (10080 min). Como `2.0` > 1, não é fração. A linha `token_count` é gravada **antes** do gancho `Stop` (cerca de 12 ms) e a `task_complete` logo depois; portanto, no `Stop` a última `token_count` do turno já está no arquivo e não são necessárias esperas de releitura. A janela de contexto informada no histórico para `gpt-6-luna` foi 258400.
4. **`nobre` acha a sessão dentro do Codex — confirmado.** No shell do agente, `echo $CODEX_THREAD_ID` é igual ao `session_id` dos ganchos e `ps -o comm= -p $PPID` imprime `codex`. Ressalva: como os testes rodaram aninhados em uma sessão do Claude Code, `nobre status` resolveu a sessão externa (do Claude), não a do Codex; a resolução pelo `CODEX_THREAD_ID`/PID do próprio Codex fica a cargo dos testes do driver.
5. **TUI interativa — confirmado.** `codex "<prompt>"` (TUI com pseudo-terminal) disparou `SessionStart` (`source: "startup"`), `UserPromptSubmit`, `PostModelRequest` e `Stop`. `codex resume <id> "<prompt>"` disparou `SessionStart` com `source: "resume"` e o mesmo `session_id`; sem prompt, o `SessionStart` **não** vem ao abrir a TUI (só ao primeiro prompt). O `SessionEnd` (`reason: "other"`) veio ao sair com dois Ctrl-C; ao matar o processo com `SIGTERM` (`timeout`) o `SessionEnd` **não** veio. Vale a saída de reserva: o reconciliador encerra a sessão pelo processo.
6. **Modelo e esforço — confirmado.** `codex exec --model gpt-6-luna -c model_reasoning_effort=low ...` foi aceito e o `model` dos ganchos veio `gpt-6-luna`; `codex --model <id> -c model_reasoning_effort=<esforço> resume --help` aceita os mesmos argumentos antes do subcomando. Na retomada o modelo da sessão foi mantido (`gpt-6-luna`).
7. **Subagente e compactação — não confirmado.** Não foi possível provocar nenhum dos dois com custo baixo. Todas as 12 chamadas observadas vieram com `kind: "sampling"` e sem `agent_id`/`agent_type`. Vale a saída de reserva: se não der para distinguir, a leitura de contexto usa a última chamada antes do `Stop`.
8. **Confiança por gancho ou por arquivo — não confirmado.** A tela `/hooks` não pôde ser observada sem terminal real. Vale o texto genérico do item de saúde (cada evento esperado precisa ter chegado depois da última instalação).

Observação adicional: em `codex exec` com `approval_policy=never`, `permission_mode` dos ganchos veio `bypassPermissions`; no padrão veio `default`. Um `apply_patch` com `*** Delete File:` foi usado pelo modelo antes de recriar o arquivo (caso real para o extrator de caminhos).

## Restrições

- Compatibilidade com Windows: caminhos por `internal/paths`, binário por `internal/adapter/binutil.go`; validar com `GOOS=windows go vet ./...` e build dos três binários.
- Nenhuma migração de banco é esperada. Se alguma for necessária, numerar depois da 038 (reservada pelo `feat/second-brain-2`); conferir com `git worktree list`.
- Bateria de contrato dos drivers (`internal/agentcore/contracttest`) passa para o Codex, com fixtures tiradas das capturas reais dos testes.
- Textos de tela, mensagens e documentação em português.
- O repositório é público: nada de id de conta, e-mail ou caminho pessoal em fixtures (trocar por valores fictícios).

## Fica para quem constrói

- Estrutura interna do pacote (arquivos, nomes), seguindo `internal/adapter/kiro` e `internal/adapter/agy`.
- Formato exato do bloco marcado nas instruções e o texto das instruções (partindo das do Antigravity/Kiro).
- Reconhecer ou não leituras de arquivo feitas por shell.
- Quais modelos entram na lista além dos três citados.
- Novas esperas de releitura depois do fim de turno, se a linha `token_count` for gravada depois do gancho `Stop`.
