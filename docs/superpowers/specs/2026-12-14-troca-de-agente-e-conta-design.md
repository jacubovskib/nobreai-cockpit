# Trocar agente e conta de um terminal mantendo o contexto (NAC-193)

Data: 2026-12-14 · Branch: `feat/troca-de-agente-e-conta`

## Por quê

O NAC-191 entregou a troca manual entre contas do Claude na mesma empresa (levando a mesma conversa via `--resume`). Na prática, empresas frequentemente têm apenas 1 conta do Claude e outros agentes habilitados (como **Antigravity (`agy`)** e **Kiro**), ou precisam alternar entre **Claude** e **Antigravity** no meio de uma implementação sem fechar o terminal à mão nem perder o fio da conversa.

## Objetivos

1. No seletor do cabeçalho do terminal da plataforma (grade, painel e modo foco), listar tanto as **contas do Claude permitidas pela empresa** quanto os **outros agentes instalados e permitidos pela empresa** (`claude`, `agy`, `kiro`).
2. **Claude → outra conta Claude:** mantém exatamente o fluxo do NAC-191 (mesma conversa via `--resume`, histórico tratado, memória compartilhada e reservas).
3. **Troca de agente/provider (`claude ↔ agy ↔ kiro`):**
   - Encerra o terminal antigo ao fim do turno (ou na hora se parado; Esc interrompe o turno).
   - Atualiza o card (pede `nobre note` se editou arquivos durante o turno, ou grava "Onde parei" automático).
   - Reabre no novo agente no **mesmo diretório** e na **mesma vaga** da grade/painel/foco, levando:
     - O **pacote de retomada do card** (via `NOBRE_RESUME` + `SessionStart`), quando há card;
     - As **últimas trocas recentes** (mensagens do usuário e respostas do agente) extraídas do transcript anterior no prompt inicial.
4. Funcionar também em projetos com ligação própria de conta Claude (o projeto fica fixo na sua conta Claude, mas pode trocar para `agy`/`kiro` e voltar para aquela conta Claude) e em terminais sem card.

## Não objetivos

- Troca automática por limite entre agentes diferentes (a automática continua sendo só Claude → Claude).
- Múltiplas contas de Antigravity ou Kiro.
- Resumir histórico com LLM externo.
- Fechar ou assumir terminais do sistema ou `nobre run`.

## Anti-objetivos

- Interromper o agente no meio de um turno aberto.
- Fechar o terminal antigo se o agente destino não estiver instalado, logado ou permitido pela empresa.
- Deixar o card sem terminal ou perder a posição do terminal na grade/painel/foco.
- Passar prompt inicial maior que o limite do SO (`maxArgBytes`).

## Desenho

### 1. Opções no seletor (`GET /api/account-options`)

Para todo terminal **vivo**, da **plataforma** (`origin == "plataforma"`), de um agente conhecido (`claude`, `agy`, `kiro`), com sessão viva (`SessionByPID`):

- Descobre o projeto (`sess.ProjectID` ou `ProjectForPath(dir)`) e a empresa dele (se houver).
- `allows(agent)` usa `company.AllowsProvider(agent)` (sem empresa ou lista vazia = todos permitidos).
- **Opções Claude** (se `allows("claude")` e `claude` instalado):
  - Se o terminal atual é `claude`: outras contas da lista da empresa (se o projeto não tem ligação própria e a empresa tem ≥ 2 contas), igual ao NAC-191, com `same_conversation: true`.
  - Se o terminal atual é outro agente (`agy`/`kiro`):
    - Com cadastro gerenciado de contas:
      - Projeto com ligação própria → entra apenas aquela conta (`Claude · <conta>`).
      - Projeto herdando da empresa com contas Claude → entram as contas da lista da empresa (cada uma com uso `pct`, `logged_in`, `over_limit`).
      - Projeto sem contas específicas na empresa → entra a conta padrão do cadastro.
    - Sem cadastro gerenciado → entra `Claude` (conta vazia).
    - Em todos esses casos: `same_conversation: false`.
- **Opções de outros agentes** (`agy`, `kiro`):
  - Para cada agente registrado diferente de `t.Agent`, com `ad.Binary() != ""` e `allows(name)`:
    - Entra com `agent: name`, `label` legível (`Antigravity`, `Kiro`), `logged_in: true`, `same_conversation: false` e `pct` da última leitura de plano (se houver, como `agy usage`).
- Se não houver nenhuma opção válida, o cabeçalho continua mostrando apenas o rótulo estático (como hoje).

Contrato estendido (retrocompatível):
- `TerminalAccounts`: acrescenta `agent` (`"claude" | "agy" | "kiro"`).
- `AccountOption`: acrescenta `agent`, `account`, `label`, `same_conversation` (mantém `name`, `pct`, `logged_in`, `over_limit`).

### 2. Pedido manual (`POST /api/account-switches`)

Aceita:
```json
{ "terminal_id": "t-...", "to_agent": "agy", "to": "" }
```
(Quando `to_agent` é omitido, vale `"claude"` — retrocompatível com NAC-191.)

Validações (404 / 409 sem efeito colateral):
- Terminal vivo da plataforma com sessão viva.
- Agente destino registrado, instalado (`Binary() != ""`) e permitido pela empresa.
- Se destino é `claude` com conta nomeada: conta permitida para o projeto/empresa e logada.
- Não pode escolher exatamente o mesmo `(agent, account)` em que o terminal já está.
- Se `fromAgent == "claude" && toAgent == "claude"`: mesmas validações do NAC-191 (não compartilhada em duas janelas, `.jsonl` existe no disco).
- Se `fromAgent != toAgent`: **não** exige `.jsonl` no disco nem impede por conversa compartilhada (abre conversa nova).

### 3. Turno aberto, fim de turno e Esc

- `SwitchBook` passa a ser injetado também nos adaptadores `agy` e `kiro` em `cmd/nobred/main.go`.
- `agentcore.accountSwitch` consulta o livro para qualquer agente (não só `claude`).
  - Troca manual **mesmo agente** (`claude → claude`): não segura o turno (a conta nova grava `nobre note` com a mesma conversa, como no NAC-191).
  - Troca manual **entre agentes** com card (`hasCard`) e edições pendentes após `WhereStoppedAt`: segura **uma vez** no fim do turno pedindo `nobre note "<onde parei>"` antes de trocar; no próximo fim de turno (ou se não houve edição / sem card), inicia imediatamente.
- `terminal_esc.go`: passa a fechar o turno e disparar troca manual pendente também para `agy` e `kiro` (não só `claude`).

### 4. Extrator de contexto recente (`internal/api/handoff_excerpt.go`)

- Lê o `sess.TranscriptPath` conforme o formato do agente de origem:
  - **Claude (`.jsonl`)**: mensagens `user` (texto fora de `tool_result`) e `assistant` (blocos `text`).
  - **Antigravity (`transcript_full.jsonl` / `transcript.jsonl`)**: `USER_INPUT` (removendo wrapper `<USER_REQUEST>`) e `PLANNER_RESPONSE` (campo `content` não vazio).
  - **Kiro / genérico**: fallback para `parseTranscriptJSONL` e, se vazio, últimos eventos `prompt` e `note` da sessão (`SessionEvents`).
- Seleciona as últimas trocas relevantes (até 8 mensagens, cada uma limitada a ~1200 chars, total máximo de ~6 KB, respeitando `maxArgBytes`).
- Formata num bloco claro e objetivo no prompt inicial do novo agente:
  - Com card: explica que o terminal mudou de `<origem>` para `<destino>`, pede para continuar o card `<KEY>` (cujo pacote de retomada já chegou no início da sessão) e traz o bloco "Últimas trocas da conversa anterior".
  - Sem card: explica a troca e traz as últimas trocas no mesmo diretório.

### 5. Execução da troca de provider (`internal/api/switch_provider.go`)

1. Revalida agente destino (binário), permissão da empresa e (se Claude nomeado) login.
2. Com card:
   - Grava "Onde parei" automático se `needsAutoWhereStopped` (`Troca de agente pedida (<origem> → <destino>). Última nota: …`).
   - Grava evento de nota no card: `"Agente trocado de <origem> para <destino>."`.
   - Desliga o card da sessão antiga (`DetachSessionCard`).
3. Marca `run.applied = true`, encerra o terminal antigo (`endOldTerminal`), mantendo a vaga na lista até o novo existir.
4. Abre o novo terminal no **mesmo diretório** (`old.Dir`, fallback `sess.Cwd`), com `ad.LaunchCommand(bin, prompt)`:
   - Ambiente: `terminalEnv` + `NOBRE_RESUME=<cardKey>` (se há card) + `accounts.Apply` + `withAccount(toAccount)` (se `toAgent == "claude"`).
   - Preserva `Cols`, `Rows` e título customizado (`CustomTitle`).
5. Chama `SetStarted(sess.ID, oldTerm, newID)` e `Finish(sess.ID, newID, "")`, remove `oldTerm`, publica `switches`, `terminals`, `sessions`, `cards`.
6. Grade, painel e modo foco substituem o terminal antigo pelo novo no lugar.

### 6. Interface web

- `AccountPicker` passa a exibir o controle de troca sempre que houver opções para o terminal (tanto em Claude quanto em Antigravity/Kiro):
  - Em terminal Claude com conta: rótulo `Conta: <conta>` (ou `<Agente>` em outros agentes) abrindo um `<select aria-label="Agente e conta do terminal">` (ou mantendo compatibilidade com `aria-label="Conta do terminal"` / agrupando `<optgroup label="Contas do Claude">` e `<optgroup label="Outros agentes">`).
  - Confirmação inline adaptada para mesma conversa (Claude → Claude) vs troca de agente (nova conversa com pacote + últimas trocas).
- `AccountSwitchBanner` mostra o texto certo quando `to_agent` difere de `from_agent` (ex.: `"Ao fim do turno, este terminal passa para Antigravity."` / `"Trocando para Antigravity…"`).

## Restrições

- Sem migração de banco.
- pt-BR em UI, mensagens, comentários e docs (`docs/manual.md` e `CHANGELOG.md`).
- Todos os testes do NAC-191 e NAC-162 seguem passando sem regressão.
