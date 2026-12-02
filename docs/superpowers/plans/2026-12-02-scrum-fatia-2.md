# Scrum fatia 2: Sprint ativo, história e coleta para a previsão (NAC-53, card NAC-95)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** entregar a fatia 2 da spec do NAC-53. Um sprint roda completo, do Iniciar ao Encerrar, com cards reais dos devs ligados a itens. As telas são Sprint ativo e História. Os retratos passam a trazer o tempo do agente trabalhando, as horas locais de pergunta, resposta e coluna, o plano com risco e a pergunta para produto.

**Architecture:** a fatia tem três partes, e cada uma pode ir para o `main` sozinha.

- **Parte A** junta os dados no lado do dev: migração local, hooks, `nobre ask --produto`, `nobre plan --risco` e retrato. O servidor passa a gravar o que chega. Ela vai primeiro para o histórico da previsão AI-first começar a juntar cedo (D35).
- **Parte B** monta as regras de produto no servidor. O estado de produto, o sinal do cartão, os dias úteis, os pontos no tempo e o custo do item e do sprint são funções puras em `internal/team/scrum`. O store só busca linhas e monta as visões de `GET /api/sprint` e `GET /api/cards/{key}/story`. O custo é calculado com os valores completos e filtrado só na saída.
- **Parte C** faz as telas da web do time, que leem a API como o Backlog faz hoje.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + Vitest + @tanstack/react-query, react-router-dom.

**Spec:** `docs/superpowers/specs/2026-12-01-scrum-produto-design.md`. Seções-chave: "Fatias de entrega em ordem" (item 2), Tela 1, Tela 3, "Lado do dev", R1, R2, R3 (só a parte web), R6 (Encerrar), R7, R9, M5, M9 (só a coleta), D5 a D10, D12, D13, D26, D27, D46, D49, D51, D52.

## Estado do `main` (conferido em 2026-12-02, commit `3e9380a`)

- **A fatia 1 entrou inteira.** Política `scrum.Can` com `s.allow` e `rotasCamada`, filtro `store.FilterCost` e migração `internal/team/store/migrations/004_scrum.sql`. O Backlog, o Planejar e o Iniciar já funcionam.
- **A migração 004 já criou todas as colunas que esta fatia usa no servidor:** `cards.story_id`, `local_key`, `accepted_at`, `accepted_by` e `backlog_*`, `questions.asked_at`, os campos `criteria.checked_*` e `sprint_items.removed_reason`. **Esta fatia não cria migração no servidor.**
- **`cards.local_key` existe, mas o store não lê nem grava.** Ela não está em `cardCols`, e `ApplySnapshot` não a preenche. A Task 6 faz as duas coisas.
- **No lado do dev, a última migração local é `025_team_campos_produto.sql` (NAC-88).** A desta fatia é a `026` no `main` de hoje. Os branches do Jira (NAC-54) e do NAC-78 ainda citam a 025: quem entrar depois renumera.
- **O NAC-89 (descida) não existe.** "chegou no Cockpit", "Entregue ao NAC-61", `StoryKey` e critérios no pacote ficam para a fatia 4. A resposta de produto a uma pergunta `--produto` **não desce** nesta fatia.
- **Pendência do NAC-88: pontos iniciais do burndown.** A criação de um item não grava `points` em `card_changes`, mas a M1 já resolve: sem mudança até `t`, vale o `old` da primeira mudança, ou o valor atual se nunca mudou. A função `scrum.PointsAt` (Task 7) segue essa regra, e o Encerrar a usa para congelar `delivered_points`.

## Global Constraints

- Textos de tela, erros da API, comentários e mensagens de commit em português do Brasil, curtos. Nunca chamar o servidor do time de "hub".
- Toda mensagem de commit termina com a linha `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`, separada do título por uma linha em branco, e o título leva `(NAC-53)`.
- **Migrações.**
  - O servidor não ganha migração nesta fatia. Não editar `001` a `004`.
  - O lado do dev ganha **uma** migração local, com o próximo número livre na hora do merge (`026` hoje). Não editar `024_team_sync.sql` nem `025_team_campos_produto.sql`.
- **Rotas.**
  - Toda rota nova da camada que muda estado entra em `rotasCamada` (`internal/team/api/server.go:72`), usa `s.member`, o `decode` estrito, `s.allow` com a ação da R9 e grava `origin = web`.
  - Recusa da política vira 403 com a frase do erro.
  - Nenhuma rota da camada lê `me.Role`.
- **Origem.** As funções novas e as que esta fatia toca no store recebem `origin string`, em vez de gravar `"web"` fixo. Isso inclui `PutSprintItem`, `RemoveSprintItem`, `MoveItem` e `putSprintItemTx`, que hoje fixam `"web"` (`sprints.go:259,286`, `backlog.go:289,298`). É a pendência "origem real antes do MCP" da revisão da fatia 1.
- **Custo (R9, D46, D51, D52).**
  - As contas da M5 usam sempre os valores completos.
  - O filtro age só na saída: `FilterCost` para cards e sessões, e `Can(me, ver_custo, alvo)` para o custo do item (`CustoItem`, com os donos dos cards de implementação) e do sprint (`CustoSprint`).
  - O que não pode ser visto sai `cost_usd: null`, `cost_restricted: true` e tokens `null`.
  - A frase da tela é `custo visível só ao dono e ao admin`.
- **Retrato compatível nos dois sentidos.**
  - Todo campo novo de `syncproto` é ponteiro ou `omitempty`.
  - Um `nobred` antigo manda o retrato sem os campos, e o servidor lê "não enviado". `Session.ActiveS` nil quer dizer "não medido".
  - O servidor não usa `DisallowUnknownFields` no retrato (`decodeSnapshot`), e isso não muda.
- **Relógio do dispositivo.** Toda hora local que chega no retrato (`AskedAt`, `AnsweredAt`, `ColumnAt`, `WhereStoppedAt` na atividade) passa por um limite como o `notAfter` (`sync.go:160`): nunca depois da hora de chegada.
- **Sem espera no hook.** O hook e os comandos `nobre` de agente só escrevem no banco local. Tudo sobe pela fila de saída que já existe.
- **Modo C do NAC-82.** Nenhum `strftime`, `julianday` ou `json_extract` no SQL do servidor. As contas de data ficam em Go.
- **Fora desta fatia:**
  - M6 ("Média de N pts");
  - "testes verdes" (D8);
  - "chegou no Cockpit" e "Entregue ao…" (fatia 4);
  - `StoryKey` no retrato (fatia 4);
  - propostas e estimativa do agente (fatia 5);
  - Roadmap e Relatórios (fatia 3);
  - `forecast_mode` editável (fatia 3).
- **Comandos de teste.**
  - Servidor: `go test ./internal/team/... ./cmd/nobre-team/`.
  - Lado do dev: `go test ./internal/store/... ./internal/agentcore/... ./internal/teamsync/... ./internal/api/... ./cmd/nobre/`.
  - Web: `pnpm -C web test --run src/team/<arquivo>`.
  - Antes do merge de cada parte: `make test` e `pnpm -C web build`.

## Review Focus

Condições que a spec implica sem nomear e que mais podem morder quem usa:

1. **Turno que não termina do jeito simples.** São três casos:
   - o fim de turno segurado pelo Cockpit (`HoldTurn`): o agente continua trabalhando sem novo Prompt;
   - o Prompt que chega com o turno aberto, porque um Esc interrompeu o agente e não houve Stop;
   - a sessão que termina com o turno aberto.

   Em todos, `active_s` não pode passar de `duration_s` nem contar o tempo parado. O teste fica na Task 3.
2. **Relógio adiantado no dispositivo.** Pergunta, resposta e mudança de coluna com hora no futuro não podem virar espera negativa nem passar a hora de chegada. O teste fica na Task 6.
3. **Item trazido do avulso.** O próximo retrato do dono não pode sobrescrever tipo, épico, prioridade e pontos, que passaram a ser de produto. Também não pode recriar o `done_when` que virou critério. O teste fica na Task 8.
4. **Custo vazando pelas respostas novas.** Quem não é admin espera o mesmo filtro dos GET nestas respostas:
   - accept, reopen, return e close;
   - a lista de cards de implementação da história;
   - os tokens do esforço;
   - o custo do cartão no sprint.

   Os testes ficam nas Tasks 9, 12 e 13.
5. **Encerrar com casos de borda.** São quatro:
   - item aceito no sprint;
   - item cancelado no sprint;
   - nenhum sprint planejado;
   - dois Encerrar ao mesmo tempo, em que o segundo dá 409.

   O teste fica na Task 10.

---

## Mapa de arquivos

| arquivo | responsabilidade | tarefas |
|---|---|---|
| `internal/team/syncproto/syncproto.go` | `Plan`, `Session.ActiveS`, campos novos de `Question`, `Snapshot.ColumnAt` | 1 |
| `internal/store/migrations/026_scrum_coleta.sql` (novo) | colunas da coleta, `col_at` por gatilho, gatilhos de plano | 2 |
| `internal/store/content.go`, `plan.go`, `sessions.go` | hora e destino da pergunta, risco do plano, turnos | 2, 3 |
| `internal/domain/types.go` | `Question.AddressedTo/AskedAt/AnsweredAt`, `Plan.Risk`, `Session.ActiveS` | 2, 3 |
| `internal/agentcore/session.go`, `core.go` | abrir e fechar turno | 3 |
| `internal/api/content.go`, `me.go`, `internal/client/client.go`, `cmd/nobre/agent.go`, `cmd/nobre/main.go` | `--produto` e `--risco` | 4 |
| `internal/adapter/claude/skill.md`, `internal/adapter/kiro/steering.md` | ensinar `--risco` e `--produto` | 4 |
| `internal/teamsync/snapshot.go` | retrato com os campos novos | 5 |
| `internal/team/store/sync.go`, `cards.go`, `questions.go` | gravar `local_key`, perguntas, coluna com hora local e atividade R7 | 6 |
| `internal/team/scrum/product.go` (novo) | `ProductState`, `ItemSignal`, `WorkdaysLeft`, `PointsAt`, `ItemCost`, `SprintCost` | 7 |
| `internal/team/store/story.go` (novo) | ligar, trazer, aceitar, reabrir, devolver item; visão da história | 8, 9, 13 |
| `internal/team/store/sprints.go` | `CloseSprint`; origem nas funções de sprint | 10 |
| `internal/team/store/criteria.go` | `CheckCriterion` | 11 |
| `internal/team/store/sprintboard.go` (novo) | visão `GET /api/sprint` | 12 |
| `internal/team/cardmd/cardmd.go` | meta do item e cards de implementação no markdown | 13 |
| `internal/team/api/story.go` (novo) | rotas de item: backlog, accept, reopen, story, criteria check, sprint | 8 a 13 |
| `web/src/team/types.ts`, `queries.ts`, `App.tsx` | tipos novos, barra lateral, `/agentes`, D5 | 14 |
| `web/src/team/pages/Sprint.tsx` (novo) | tela Sprint ativo e diálogo Encerrar | 15 |
| `web/src/team/pages/Story.tsx` (novo), `web/src/team/story/*.tsx` (novos) | página da história | 16, 17 |
| `web/src/team/pages/CardPage.tsx`, `Board.tsx` | "Implementa", Trazer e Ligar, chip do item, redirecionamento | 18 |
| `internal/team/api/fatia2_test.go` (novo) | ponta a ponta | 19 |

---

# Parte A: coleta no lado do dev e recepção no servidor

### Task 1: Campos novos no retrato

**Files:**
- Modify: `internal/team/syncproto/syncproto.go`
- Test: `internal/team/syncproto/syncproto_test.go`

**Interfaces:**
- Produces:

```go
const MaxPlanTasks = MaxListItems

type PlanTask struct {
	N      int    `json:"n"`
	Title  string `json:"title"`  // até MaxTitle
	Status string `json:"status"` // a_fazer | andamento | revisao | concluida
}
type Plan struct {
	Done  int        `json:"done"`
	Total int        `json:"total"`
	Risk  string     `json:"risk,omitempty"` // baixo | medio | alto | ""
	Tasks []PlanTask `json:"tasks"`
}
// Dev ganha:
Plan *Plan `json:"plan,omitempty"` // nil = card sem plano
// Session ganha:
ActiveS *int64 `json:"active_s,omitempty"` // nil = não medido
// Question ganha:
AddressedTo string     `json:"addressed_to,omitempty"` // "" = dev
AskedAt     *time.Time `json:"asked_at,omitempty"`
AnsweredAt  *time.Time `json:"answered_at,omitempty"`
// Snapshot ganha:
ColumnAt *time.Time `json:"column_at,omitempty"`
```

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestSnapshot_CamposNovosOmitidosQuandoVazios`: um `Snapshot` sem os campos novos serializa sem `plan`, `active_s`, `addressed_to`, `asked_at`, `answered_at` e `column_at`.
  - `TestSnapshot_RetratoAntigoDecodifica`: um JSON de retrato antigo decodifica com `Dev.Plan == nil` e `ActiveS == nil`.
  - Atualizar `TestMaxSnapshotBytesCobreOPiorCaso`: o pior caso inclui `MaxPlanTasks` tarefas com título de `MaxTitle` caracteres de 6 bytes, e as horas novas.
- [ ] **Step 2: Run** `go test ./internal/team/syncproto/`. Expected: FAIL.
- [ ] **Step 3: Implementar** os tipos acima. Se o pior caso passar de `MaxSnapshotBytes`, aumente a constante e explique no comentário.
- [ ] **Step 4: Run** `go test ./internal/team/syncproto/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(sync): retrato com plano, tempo do agente e horas locais (NAC-53)`.

### Task 2: Migração local da coleta e store local

**Files:**
- Create: `internal/store/migrations/026_scrum_coleta.sql`
- Modify: `internal/store/content.go` (`AddQuestion`, `AnswerQuestion`, `CardContent`), `internal/store/plan.go` (`SetPlan`, `cardPlan`), `internal/domain/types.go`
- Modify (chamadores de `AnswerQuestion`): `internal/api/content.go:145`, `internal/api/me.go:939`, `internal/demo/seed.go`
- Test: `internal/store/content_test.go`, `internal/store/plan_test.go`, `internal/store/team_test.go`

**Interfaces:**
- Produces:

```go
// domain.Question ganha:
AddressedTo string     `json:"addressed_to"` // "dev" (padrão) | "product"
AskedAt     time.Time  `json:"asked_at"`
AnsweredAt  *time.Time `json:"answered_at"`
// domain.Plan ganha:
Risk string `json:"risk"` // "" | baixo | medio | alto
// domain.Card ganha:
ColumnAt *time.Time `json:"column_at"`

func (s *Store) AddQuestion(q domain.Question) (domain.Question, error) // grava asked_at = q.AskedAt (zero = agora) e addressed_to ("" = "dev")
func (s *Store) AnswerQuestion(id int64, answer string, at time.Time) error // answered_at = COALESCE(answered_at, at)
func (s *Store) SetPlan(cardID int64, path string, titles []string, risk string, sessionID string, at time.Time) (domain.Plan, error)
```

A migração faz quatro coisas:

- **Colunas novas:**
  - `questions.addressed_to TEXT NOT NULL DEFAULT 'dev' CHECK (addressed_to IN ('dev','product'))`;
  - `questions.asked_at TEXT`;
  - `questions.answered_at TEXT`;
  - `cards.plan_risk TEXT NOT NULL DEFAULT '' CHECK (plan_risk IN ('','baixo','medio','alto'))`;
  - `cards.col_at TEXT`;
  - `sessions.turn_started_at TEXT`;
  - `sessions.active_s INTEGER`.
- **Gatilho `cards_col_at`:** `AFTER UPDATE OF col ON cards WHEN OLD.col IS NOT NEW.col`, grava `col_at = NEW.updated_at`. É o mesmo padrão do `title_at` na 024. Assim não é preciso mexer nos oito lugares que mudam `col`.
- **Gatilhos de fila** com o mesmo corpo do `team_sujo_cards_classe`:
  - `team_sujo_plano_i`, `team_sujo_plano_u` e `team_sujo_plano_d`, em `plan_tasks`;
  - `team_sujo_plano_risco`, em `cards`, quando muda `plan_risk`.
- **Retroativo:** `UPDATE cards SET col_at = updated_at` nos cards existentes.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestAddQuestion_GravaHoraEDestino`: pergunta com `AddressedTo: "product"` volta em `CardContent` com `AskedAt` preenchido e `AddressedTo` igual a `"product"`.
  - `TestAnswerQuestion_GuardaPrimeiraHora`: responder duas vezes mantém o `AnsweredAt` da primeira.
  - `TestSetPlan_RiscoInvalido`: `risk = "enorme"` devolve `ErrInvalid`.
  - `TestSetPlan_GravaRisco`: o risco volta em `cardPlan`.
  - `TestColAt_GatilhoGravaHoraDaMudanca`: mover o card muda `col_at` para o `updated_at` da mudança. Uma atualização que não muda `col` não mexe em `col_at`.
  - `TestTeamOutbox_PlanoSujaCard`: com o card em `team_synced_cards`, cada um destes incrementa `team_outbox.rev`: `SetPlan`, `SetTaskStatus` e a troca de risco.
- [ ] **Step 2: Run** `go test ./internal/store/ -run 'Question|SetPlan|ColAt|Outbox'`. Expected: FAIL.
- [ ] **Step 3: Implementar.** Atualize os três chamadores de `AnswerQuestion`, que passam `s.now()` ou `time.Now()`.
- [ ] **Step 4: Run** `go test ./internal/store/... ./internal/api/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(store): migração local da coleta para a previsão (NAC-53)`.

### Task 3: Tempo do agente trabalhando por sessão

**Files:**
- Modify: `internal/store/sessions.go`, `internal/agentcore/session.go` (`Continue`), `internal/agentcore/core.go` (`apply`), `internal/domain/types.go`
- Test: `internal/store/sessions_test.go`, `internal/agentcore/core_test.go`

**Interfaces:**
- Produces:

```go
// domain.Session ganha:
ActiveS *int64 `json:"active_s"` // nil = nenhum turno fechado ainda

func (s *Store) TurnStart(sessionID string, at time.Time) error     // turn_started_at = at
func (s *Store) CloseOpenTurn(sessionID string, at time.Time) error // se há turno aberto: active_s = COALESCE(active_s,0) + max(0, at − turn_started_at) em segundos; turn_started_at = NULL. Sem turno aberto, não faz nada.
```

Regras do turno:

1. **No `Continue`**, antes do `TouchSession` e do `ReopenSession`, quando o evento é `Prompt` ou `Ended`, ou quando a sessão vai ser reaberta: `CloseOpenTurn(id, sess.LastEventAt)`. Nesse ponto `sess.LastEventAt` ainda é a última atividade anterior a este evento. Assim o tempo parado depois de um Esc, ou depois do último evento de uma sessão que morreu, não conta.
2. **No `apply`, caso `Prompt`:** `TurnStart(sess.ID, ev.At)`, com ou sem `FullCapture`.
3. **No `apply`, caso `TurnEnd`:** depois de `c.turnEnd`, se a resposta não tem `HoldTurn`, `CloseOpenTurn(sess.ID, ev.At)`. Com `HoldTurn`, o agente continua e o turno fica aberto.
4. **Erros:** um erro de turno vira `log.Printf` e nunca falha o hook. Os hooks "nunca falham".
5. **Adaptador sem Prompt ou Stop:** `active_s` fica nil.

- [ ] **Step 1: Escrever os testes que falham** (no `core_test.go`, com o driver de teste que já existe):
  - `TestTurno_PromptEStopSomamIntervalo`: Prompt às 10:00 e TurnEnd às 10:03 dão `active_s = 180`.
  - `TestTurno_HoldTurnMantemAberto`: o TurnEnd das 10:03 com `HoldTurn`, uma ferramenta às 10:05 e o TurnEnd das 10:06 sem hold dão `active_s = 360`.
  - `TestTurno_PromptComTurnoAbertoFechaNaUltimaAtividade`: Prompt às 10:00, ferramenta às 10:02, sem Stop, e Prompt às 10:30. Fica `active_s = 120`, e um turno novo abre às 10:30.
  - `TestTurno_FimDaSessaoFechaNaUltimaAtividade`: Prompt às 10:00, ferramenta às 10:04 e Ended às 11:00 dão `active_s = 240`.
  - `TestTurno_NuncaPassaDaDuracao`: o mesmo caso confere `active_s ≤ duração` (de `StartedAt` a `LastEventAt`).
  - `TestTurno_SemTurnoFicaNil`: sessão só com ferramentas termina com `ActiveS == nil`.
- [ ] **Step 2: Run** `go test ./internal/agentcore/ -run Turno && go test ./internal/store/ -run Turn`. Expected: FAIL.
- [ ] **Step 3: Implementar.** `SessionsForCard` e `GetSession` passam a ler `active_s`.
- [ ] **Step 4: Run** `go test ./internal/agentcore/... ./internal/store/... ./internal/adapter/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(agentcore): tempo do agente trabalhando por sessão (NAC-53)`.

### Task 4: `nobre ask --produto` e `nobre plan --risco`

**Files:**
- Modify: `cmd/nobre/agent.go` (`ask`, `plan`), `cmd/nobre/main.go` (texto de ajuda), `internal/client/client.go` (`Ask`), `internal/api/content.go` (`addQuestion`), `internal/api/me.go` (`setPlan`)
- Modify: `internal/adapter/claude/skill.md`, `internal/adapter/kiro/steering.md`
- Test: `cmd/nobre/agent_test.go`, `internal/api/me_test.go`

**Interfaces:**
- Consumes: `AddQuestion` e `SetPlan` da Task 2.
- Produces:
  - `POST /api/me/ask` aceita `{"text", "to": "product"}`. Sem `to`, a pergunta vai para o dev.
  - `POST /api/me/plan` aceita `"risk"`.
  - `func (c *Client) Ask(ctx context.Context, text string, toProduct bool) (domain.Question, error)`.
  - Ajuda:
    - `nobre ask "<pergunta>" [--produto]`: registra uma pergunta em aberto. `--produto` manda para produto, no servidor do time;
    - `nobre plan <arquivo> --task "<título>" [--task ...] [--risco baixo|medio|alto]`.

Texto novo na skill e no steering, em linhas curtas, no estilo das linhas 50 a 53 e 84 a 86 de `skill.md`:

- `--risco` ao registrar o plano:
  - `baixo` para mudança conhecida, pequena e com testes;
  - `medio` para várias partes ou algo novo no repositório;
  - `alto` para incerteza técnica, migração ou dependência externa.
- `nobre ask --produto` quando a decisão é de produto (escopo, critério de aceite, prioridade) e o card está ligado ao servidor do time. A pergunta aparece para produto no servidor. O texto **não** promete que a resposta volta ao card, porque isso é a fatia 4.

- [ ] **Step 1: Escrever os testes que falham.**
  - Na tabela de `agent_test.go:31`:
    - `{"ask", "--produto", "escopo?"}` → `/api/me/ask` com `{"text":"escopo?","to":"product"}`;
    - `{"plan", "p.md", "--task", "a", "--risco", "alto"}` → `/api/me/plan` com `{"path":"p.md","risk":"alto","tasks":["a"]}`.
  - `TestCLI_PlanRiscoInvalido`: `--risco enorme` sai com código 2 e a mensagem de uso.
  - `TestMeAsk_ParaProduto` e `TestMePlan_Risco`, no `internal/api`.
- [ ] **Step 2: Run** `go test ./cmd/nobre/ ./internal/api/ -run 'Ask|Plan'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./cmd/nobre/ ./internal/api/ ./internal/adapter/...`. Expected: PASS. Se houver teste de conteúdo da skill, ele passa com o texto novo.
- [ ] **Step 5: Commit** `feat(nobre): pergunta para produto e risco do plano (NAC-53)`.

### Task 5: Retrato com os campos novos

**Files:**
- Modify: `internal/teamsync/snapshot.go` (`BuildSnapshot`, `buildSessions`)
- Test: `internal/teamsync/snapshot_test.go`

**Interfaces:**
- Consumes: `syncproto` da Task 1, `domain.Question/Plan/Session` das Tasks 2 e 3, `Card.ColumnAt`.
- Produces: o retrato com estes campos:
  - `Dev.Plan`, que só existe quando o card tem tarefas:
    - as tarefas cortadas em `MaxPlanTasks`, com o título em `clip(oneLine, MaxTitle)`;
    - o status como string;
    - `Done` contado sobre todas as tarefas, não só as enviadas;
  - `Session.ActiveS`, limitado a `DurationS`;
  - `Question.AddressedTo` (só `"product"` sobe; `"dev"` vai vazio), `AskedAt` e `AnsweredAt`;
  - `ColumnAt`.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestBuildSnapshot_Plano`: 3 tarefas, 1 concluída e risco `medio` dão `Plan{Done:1, Total:3, Risk:"medio"}`.
  - `TestBuildSnapshot_SemPlanoNil`.
  - `TestBuildSnapshot_ActiveSLimitadoADuracao`: `active_s` gravado maior que a duração sobe igual à duração.
  - `TestBuildSnapshot_PerguntaParaProduto`.
  - `TestBuildSnapshot_ColumnAt`.
- [ ] **Step 2: Run** `go test ./internal/teamsync/`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/teamsync/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(teamsync): retrato manda plano, tempo do agente e horas locais (NAC-53)`.

### Task 6: Servidor grava a chave local, as perguntas com hora, a coluna com hora e a atividade

**Files:**
- Modify: `internal/team/store/sync.go` (`ApplySnapshot`, `upsertDeviceQuestion`, `checkDev`), `internal/team/store/cards.go` (`cardCols`, `scanCard`, `Card`), `internal/team/store/questions.go` (`Question`, `questionCols`)
- Test: `internal/team/store/sync_test.go`

**Interfaces:**
- Consumes: `syncproto` da Task 1.
- Produces:
  - `Card.LocalKey string \`json:"local_key"\``, lido de `cards.local_key`.
  - `Question.AskedAt *time.Time \`json:"asked_at"\``. `nil` quer dizer "vale `CreatedAt`".
  - `func clampAt(t *time.Time, at time.Time) time.Time`: `nil` vira `at`; depois de `at` também vira `at`.
  - Mudanças novas em `card_changes`, todas com `origin = sync`:

    | campo | old → new | hora |
    |---|---|---|
    | `column` (o nome que já existe) | coluna antiga → nova | `clampAt(snap.ColumnAt, at)` |
    | `plan` | `"N tarefas"` antigo → novo, só quando o total muda (inclusive de 0 para N) | `at` |
    | `where_stopped` | texto antigo → novo, cortado em 200 runes, só quando o texto muda | `clampAt(Dev.WhereStoppedAt, at)` |

Regras da gravação:

- **`local_key`:** grava `snap.LocalKey` a cada envio.
- **`checkDev`:**
  - recusa plano com mais de `MaxPlanTasks` tarefas, título acima de `MaxTitle`, risco fora da lista, `Done > Total` ou `Total ≠ len(Tasks)` quando o total cabe no limite;
  - recusa `ActiveS < 0`.
- **Pergunta nova:**
  - `addressed_to = "product"` quando o retrato manda `"product"`, senão `"dev"`;
  - `asked_at = clampAt(AskedAt, at)`;
  - `answered_at = clampAt(AnsweredAt, at)` quando já vem respondida.
- **Pergunta existente:**
  - a resposta nova grava `answered_at = clampAt(AnsweredAt, at)`;
  - se essa hora ficar antes de `asked_at`, vale `asked_at`;
  - `addressed_to` não muda depois do insert.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestApplySnapshot_GravaChaveLocal`.
  - `TestApplySnapshot_PerguntaParaProdutoComHora`.
  - `TestApplySnapshot_RelogioAdiantadoLimitado`: `AskedAt`, `AnsweredAt` e `ColumnAt` uma hora no futuro ficam na hora de chegada, e a resposta nunca fica antes da pergunta.
  - `TestApplySnapshot_ColunaComHoraLocal`: `ColumnAt` 10 min antes da chegada vira o `at` do `card_changes`.
  - `TestApplySnapshot_AtividadePlanoEOndeParei`: três envios.
    - 0 → 4 tarefas grava `plan` `"0 tarefas"` → `"4 tarefas"`;
    - o mesmo total com status diferente não grava nada;
    - `where_stopped` novo grava uma mudança.
  - `TestApplySnapshot_PlanoInvalido`: 400 para `Done > Total` e para risco `"enorme"`.
- [ ] **Step 2: Run** `go test ./internal/team/store/ -run ApplySnapshot`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/... ./internal/teamsync/...`. Expected: PASS.
- [ ] **Step 5: Run** `make test && pnpm -C web build`. Expected: PASS. **A Parte A pode ir para o `main` aqui.**
- [ ] **Step 6: Commit** `feat(team): servidor grava chave local, horas locais e atividade do retrato (NAC-53)`.

---

# Parte B: regras de produto no servidor

### Task 7: Regras puras de produto

**Files:**
- Create: `internal/team/scrum/product.go`
- Test: `internal/team/scrum/product_test.go`

**Interfaces:**
- Produces:

```go
type State string // a_fazer | em_andamento | revisao | concluido

// ImplCard é um card de implementação não cancelado, visto pela regra.
type ImplCard struct {
	Key, LocalKey string
	Column        domain.Column
	Live          bool
	LastSeen      *time.Time // última notícia do dispositivo dono
	PauseReason   string
	OwnerID       int64
	ReviewSince   *time.Time // última entrada em revisao (card_changes de column)
	UpdatedAt     time.Time  // ordena "mais recente"
}

func ProductState(acceptedAt *time.Time, impl []ImplCard) State // R2, primeira linha que vale

type SignalInput struct {
	AcceptedAt   *time.Time
	AcceptedBy   int64
	State        State
	Impl         []ImplCard
	Now          time.Time
	StaleAfter   time.Duration
	POID         *int64
	AssigneeID   *int64
	AssignedAt   *time.Time
	CreatedBy    int64
	CreatedLabel string // originLabel do item (backlog.go:60)
}
type Signal struct {
	Kind     string     `json:"kind"` // aceito | ao_vivo | sem_noticia | aguardando_aceite | pausado | atribuida | aberto
	Dot      string     `json:"dot"`  // cinza | verde | amarela
	LocalKey string     `json:"local_key,omitempty"`
	MemberID *int64     `json:"member_id,omitempty"` // quem aceitou, PO, responsável ou criador
	Since    *time.Time `json:"since,omitempty"`
	Reason   string     `json:"reason,omitempty"` // motivo da pausa ou "sessão encerrada"
	Origin   string     `json:"origin,omitempty"` // só em "aberto"
}
func ItemSignal(in SignalInput) Signal // tabela da Tela 1, sem as linhas de D8 e da descida

// WorkdaysLeft: dias de segunda a sexta depois de today até end (AAAA-MM-DD).
// kind: "faltam" (n ≥ 1), "ultimo_dia" (today == end) ou "passou" (n = dias úteis depois de end até today).
func WorkdaysLeft(today, end string) (n int, kind string)

type PointChange struct { At time.Time; Old, New string } // valores como em card_changes ("" = sem pontos)
func PointsAt(changes []PointChange, current *float64, t time.Time) float64 // M1: new da última com At ≤ t; sem nenhuma até t, old da primeira; sem mudanças, current; nulo vale 0

type CardCost struct { OwnerID *int64; CostUSD *float64 }
func ItemCost(impl []CardCost) (usd float64, partial bool) // M5: soma o que há; algum nil = parcial; vazio = 0

type SessionCost struct { StartedAt time.Time; CostUSD *float64 }
func SprintCost(sessions []SessionCost, from, to time.Time) (usd float64, unshared int) // M5: started_at em [from, to]
```

- [ ] **Step 1: Escrever os testes que falham** (todos em tabela):
  - `TestProductState`: uma linha por regra da R2, mais pausado → `em_andamento` e a mistura de backlog com revisão → `em_andamento`.
  - `TestItemSignal_Ordem`. Cada caso confere que a primeira regra que vale decide:
    - aceito vence ao vivo;
    - ao vivo exige `Live` e notícia dentro de `StaleAfter`;
    - sem notícia vem da maior idade entre os cards `em_andamento`;
    - em `revisao`, o membro é o PO, ou nil sem PO, e `Since` é a maior `ReviewSince`;
    - pausado sem motivo dá `"sessão encerrada"`;
    - atribuída e aberto vêm por último.
  - `TestWorkdaysLeft`, em 2026:
    - de seg 30/11 a sex 4/12 → `4, "faltam"`;
    - de sex 4/12 a sex 4/12 → `0, "ultimo_dia"`;
    - de sáb 5/12 a seg 7/12 → `1, "faltam"`;
    - de seg 7/12 com fim em sex 4/12 → `1, "passou"`.
  - `TestPointsAt`:
    - sem mudanças → `current`;
    - antes da primeira mudança → o `old` dela;
    - entre mudanças → o `new` da anterior;
    - `old` vazio → 0.
  - `TestItemCost_Parcial` e `TestSprintCost_JanelaESemCusto`.
- [ ] **Step 2: Run** `go test ./internal/team/scrum/`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/scrum/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): estado de produto, sinal, dias úteis e custo do item e do sprint (NAC-53)`.

### Task 8: Ligar a uma história e trazer para o backlog

**Files:**
- Create: `internal/team/store/story.go`, `internal/team/api/story.go`
- Modify: `internal/team/store/cards.go` (`Card.StoryKey`, `CardPatch.StoryKey`, `PatchCard`), `internal/team/store/sync.go` (`updateProduct`, `applyProductClass` em item com dono), `internal/team/api/cards.go` (`patchCard` aceita `story_key`), `internal/team/api/server.go` (`rotasCamada`)
- Test: `internal/team/store/story_test.go`, `internal/team/api/story_test.go`

**Interfaces:**
- Produces:

```go
// Card ganha:
StoryKey string `json:"story_key"` // chave do time do item ligado; "" = nenhum (subconsulta em cardCols)
// CardPatch ganha:
StoryKey *string // "" = desliga (só por produto)

func (s *Store) BringToBacklog(key string, by int64, origin string, at time.Time) (Card, error)
func (s *Store) LinkStory(key, storyKey string, by int64, origin string, at time.Time) (Card, error) // R1; storyKey "" desliga
```

- **Rotas:**
  - `POST /api/cards/{key}/backlog` (`editar_backlog`);
  - `PATCH /api/cards/{key}` com `story_key` (`editar_backlog`).
- **`BringToBacklog`** só aceita card de dispositivo, avulso (sem `story_id`), que não é alvo de `story_id`, não é épico e não está cancelado. Senão, 400 com o motivo da R1. Ele grava:
  - `backlog_at`, `backlog_by` e `backlog_rank = RankEnd`;
  - `card_changes` `backlog`;
  - o `done_when` como primeiro critério, por `doneWhenToCriterionTx`.
- **`LinkStory`** recusa com 400:
  - card que é item;
  - card que é alvo de `story_id`;
  - épico;
  - item alvo inexistente ou cancelado (`o item <KEY> não existe no servidor do time`, 409 como na R3).

  Ele grava `card_changes` `story_id` com as chaves.
- **Item com dono no retrato.**
  - Num card com `IsItem` e dispositivo dono, `applyProductClass` não muda tipo, épico, prioridade, pontos nem labels.
  - `updateProduct` ignora `DoneWhen`.
  - Título e objetivo seguem a regra de data que já existe.
  - É a regra de dono da spec ("num item, … são de produto").

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestBringToBacklog_ViraItemNoFim`.
  - `TestBringToBacklog_Recusas`: item, alvo de história, épico, cancelado e card da web.
  - `TestLinkStory_Regras`: liga, desliga e recusa as quatro violações da R1.
  - `TestApplySnapshot_ItemTrazidoMantemProduto`: depois de trazer, o retrato com pontos 8, prioridade `alta`, outro épico e `DoneWhen` novo não muda nada disso, e não aparece critério novo.
  - `TestRotas_LigarETrazer_Politica`: com `Deps.Can` recusando tudo, as duas rotas dão 403. O teste de recusa geral da fatia 1 já cobre `rotasCamada`; confirme que as rotas novas estão lá.
- [ ] **Step 2: Run** `go test ./internal/team/... -run 'Backlog|LinkStory|ItemTrazido|LigarETrazer'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): ligar card a uma história e trazer avulso para o backlog (NAC-53)`.

### Task 9: Aceitar, devolver e reabrir item

**Files:**
- Modify: `internal/team/store/story.go`, `internal/team/store/cards.go` (`Return` com a regra de item), `internal/team/api/story.go`, `internal/team/api/cards.go` (`returnCard`), `internal/team/api/server.go`
- Test: `internal/team/store/story_test.go`, `internal/team/api/story_test.go`

**Interfaces:**
- Consumes: `ProductState` (Task 7).
- Produces:

```go
func implCardsTx(q querier, item Card) ([]Card, error) // cards com story_id = item.ID e não cancelados; mais o próprio item se ele tem dispositivo dono (P2)
func (s *Store) Accept(key string, by int64, origin string, at time.Time) (Card, error)
func (s *Store) Reopen(key string, by int64, origin string, at time.Time) (Card, error)
func (s *Store) ReturnItem(key, reason string, by int64, origin string, at time.Time) (Card, Question, error)
```

- **Rotas:**
  - `POST /api/cards/{key}/accept` (`aceitar`);
  - `POST /api/cards/{key}/reopen` (`reabrir`);
  - `POST /api/cards/{key}/return` num item vai para `ReturnItem` (`devolver`). Num card que não é item, continua como hoje.
- **`Accept`:**
  - só aceita item aberto;
  - com critério desmarcado, devolve 409 `marque os N critérios que faltam antes de aceitar` (N é o número de desmarcados);
  - grava `accepted_at`, `accepted_by` e `card_changes` `accepted`;
  - faz `Approve` em cada card de implementação em `revisao`, na mesma transação.
  - A confirmação de "fora de Revisão" (D12) é da tela. O servidor aceita em qualquer estado aberto.
- **`Reopen`:**
  - só aceita item aceito cuja linha aberta em `sprint_items` é do sprint ativo. Senão, 409 `só dá para reabrir item aceito no sprint ativo`;
  - limpa `accepted_*` e grava `card_changes` `accepted` com `new = ""`.
- **`ReturnItem`:**
  - só aceita item em estado `revisao`. Senão, 409 `só dá para devolver item em revisão`;
  - o motivo vira pergunta `addressed_to=dev` no card de implementação em `revisao` mais recente;
  - faz `Return` em cada card de implementação em `revisao`.
- **Resposta das três rotas:** o card passa por `FilterCost` antes de sair.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestAccept_ExigeCriterios` (409 com N), `TestAccept_AprovaCardsEmRevisao` e `TestAccept_ItemAceitoOuCancelado409`.
  - `TestReopen_SoNoSprintAtivo`.
  - `TestReturnItem_PerguntaNoMaisRecenteEDevolveTodos`.
  - `TestRotasItem_CustoFiltradoNaResposta`: quem não é admin recebe `cost_restricted` no card de outro membro devolvido por accept, reopen e return.
- [ ] **Step 2: Run** `go test ./internal/team/... -run 'Accept|Reopen|ReturnItem|RotasItem'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): aceitar, devolver e reabrir item (NAC-53)`.

### Task 10: Encerrar sprint e origem nas funções de sprint

**Files:**
- Modify: `internal/team/store/sprints.go`, `internal/team/store/backlog.go` (`MoveItem`), `internal/team/store/cards.go` (`putSprintItemTx`), `internal/team/api/sprints.go`, `internal/team/api/backlog.go`, `internal/team/api/server.go`
- Test: `internal/team/store/sprints_test.go`, `internal/team/api/sprints_test.go`

**Interfaces:**
- Consumes: `PointsAt` (Task 7).
- Produces:

```go
type CloseChoice string // "next" | "backlog"
func (s *Store) CloseSprint(id int64, items map[string]CloseChoice, by int64, origin string, at time.Time) (closed Sprint, next Sprint, err error)
// PutSprintItem, RemoveSprintItem, MoveItem e putSprintItemTx ganham origin string (antes do at).
```

- **Rota:** `POST /api/sprints/{id}/close` (`encerrar_sprint`). O corpo é `{"items": {"<KEY>": "next"|"backlog"}}`.
- **Item ausente do mapa** vale `next`. Chave que não é item aberto do sprint dá 400.
- **Na transação:**
  - só aceita sprint `ativo`. Senão, 409 `só o sprint ativo pode ser encerrado`. É o mesmo 409 quando dois Encerrar chegam juntos e o segundo já vê `encerrado`;
  - `delivered_points` é a soma de `PointsAt(changes de points, atual, accepted_at)` dos itens aceitos em `[started_at, at]` com linha aberta neste sprint;
  - fecha **todas** as linhas abertas do sprint com `removed_at = at` e um motivo:
    - aceito → `entregue` (P3);
    - escolha `next` → `levado`;
    - escolha `backlog` → `backlog`, e o item vai para o topo do backlog, como em `RemoveSprintItem`;
  - cria o sprint planejado quando não existe, com o número seguinte, e abre nele as linhas `levado` com `carried_from = id`;
  - grava `ended_at = at` e `state = encerrado`;
  - grava `card_changes` `sprint` em cada item que mudou de sprint ou voltou ao backlog.
- **Resposta:** os dois sprints.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestCloseSprint_FechaTodasAsLinhas`, com um item aceito, um levado, um para o backlog e um cancelado antes do encerramento. As linhas e os motivos são `entregue`, `levado`, `backlog`, e a linha do cancelado não muda.
  - `TestCloseSprint_CriaPlanejadoELeva`: sem planejado, nasce o Sprint N+1 com o levado e `carried_from`.
  - `TestCloseSprint_DeliveredPointsNaHoraDoAceite`: pontos 3 no aceite e 5 depois dão `delivered_points = 3`.
  - `TestCloseSprint_SoAtivo` e `TestCloseSprint_DuasVezes409`.
  - `TestSprintItem_OrigemGravada`: `MoveItem` com `origin = "mcp"` grava `mcp` em `card_changes`.
- [ ] **Step 2: Run** `go test ./internal/team/... -run 'CloseSprint|OrigemGravada'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): encerrar sprint levando itens e origem nas mudanças de sprint (NAC-53)`.

### Task 11: Marcar critério

**Files:**
- Modify: `internal/team/store/criteria.go`, `internal/team/api/story.go`, `internal/team/api/server.go`
- Test: `internal/team/store/criteria_test.go`, `internal/team/api/story_test.go`

**Interfaces:**
- Produces:
  - `func (s *Store) CheckCriterion(id int64, checked bool, by int64, origin string, at time.Time) (Criterion, error)`.
  - Rota `POST /api/criteria/{id}/check` (`marcar_criterio`) com `{"checked": bool}`.
- **Marcar** grava `checked_at`, `checked_by` e `checked_origin`. **Desmarcar** limpa os três e mantém a `note`.
- **Atividade:** grava `card_changes` `criteria` no item, com `old`/`new` iguais a `"☐ <texto>"`/`"☑ <texto>"`.
- **Recusas:** critério removido ou de item aceito dá 409 `critério de item aceito não muda`.

- [ ] **Step 1: Escrever os testes que falham.** `TestCheckCriterion_MarcaEDesmarca`, `TestCheckCriterion_ItemAceito409` e `TestCheckCriterion_Removido404`.
- [ ] **Step 2: Run** `go test ./internal/team/... -run CheckCriterion`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): marcar critério de aceite pela web (NAC-53)`.

### Task 12: `GET /api/sprint`

**Files:**
- Create: `internal/team/store/sprintboard.go`
- Modify: `internal/team/api/story.go`, `internal/team/api/server.go` (`GET /api/sprint` com `s.member`)
- Test: `internal/team/store/sprintboard_test.go`, `internal/team/api/story_test.go`

**Interfaces:**
- Consumes: Task 7 inteira e `implCardsTx` (Task 9).
- Produces:

```go
type CostView struct {
	USD        *float64 `json:"cost_usd"`
	Restricted bool     `json:"cost_restricted"`
	Partial    bool     `json:"partial,omitempty"`
}
type SprintBoardItem struct {
	Key, Title, Type    string
	Points              *float64
	EpicKey, EpicTitle  string
	EpicColor           string
	AssigneeID          *int64
	State               scrum.State
	Signal              scrum.Signal
	Agent               string // agente da sessão mais recente entre os cards de implementação; "" sem sessão
	Cost                CostView
	ProductQuestions    int // abertas para produto no item e nos cards dele
} // tags json em snake_case
type SprintBoard struct {
	Sprint        Sprint
	TeamName      string
	Days          int
	DaysKind      string // faltam | ultimo_dia | passou
	Summary struct {
		AcceptedPoints, ScopePoints, ReviewPoints float64
		Unestimated                               int
		Cost                                      CostView // total do sprint (CustoSprint, todos veem)
		UnsharedSessions                          int
		BudgetUSD                                 *float64
	}
	Attention struct {
		ProductQuestions int
		StaleCards       int
		StaleMax         *time.Duration // em segundos no JSON
	}
	Items   []SprintBoardItem
	Planned *Sprint // para "Sprint N está pronto para começar"
}
func (s *Store) SprintBoard(me scrum.Member, can scrum.Policy, now time.Time, staleAfter time.Duration) (*SprintBoard, error) // nil sem sprint ativo
```

- **Rota:** sem sprint ativo, `GET /api/sprint` devolve 204 com o planejado no cabeçalho `X-Sprint-Planejado: <número>`. Assim a tela mostra "Sprint 15 está pronto para começar" sem outra chamada.
- **Hoje** é `now` no fuso `settings.timezone`.
- **Custo do cartão:**
  - `ItemCost` sobre os cards de implementação;
  - filtrado por `Can(me, ver_custo, {Owners: donos dos cards, Cost: CustoItem})`;
  - item sem card mostra custo 0, sem filtro (P8).
- **Custo do sprint:** `SprintCost` sobre as sessões dos cards de implementação dos itens que estão ou estiveram no sprint (`sprint_items`), na janela `[started_at, now]`.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestSprintBoard_ResumoEColunas`: 3 itens.
    - um aceito com 3 pts;
    - um em revisão com 5 pts e card de implementação em `revisao`;
    - um sem pontos e sem card.

    Espera aceito 3, escopo 8, revisão 5, `Unestimated` 1 e os estados certos.
  - `TestSprintBoard_Atencao`: uma pergunta `product` aberta num card de implementação, e um card `em_andamento` com o dispositivo sem notícia há 3 h.
  - `TestSprintBoard_CustoDoItemRestrito`: um item com cards de dois donos fica restrito ao membro e visível ao admin. O total do sprint é visível aos dois.
  - `TestSprintBoard_CustoDoSprintSoNaJanela`: uma sessão antes do `started_at` fica fora, e a sessão sem custo conta em `UnsharedSessions`.
  - `TestGetSprint_204ComPlanejado`.
- [ ] **Step 2: Run** `go test ./internal/team/... -run 'SprintBoard|GetSprint'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): board do sprint ativo já calculado (NAC-53)`.

### Task 13: `GET /api/cards/{key}/story` e o markdown do item

**Files:**
- Modify: `internal/team/store/story.go`, `internal/team/api/story.go`, `internal/team/api/server.go`, `internal/team/cardmd/cardmd.go`
- Test: `internal/team/store/story_test.go`, `internal/team/cardmd/cardmd_test.go`, `internal/team/api/story_test.go`

**Interfaces:**
- Consumes: Tasks 7, 9 e 12 (`CostView`).
- Produces:

```go
type ImplView struct {
	Card                         // com FilterCost aplicado
	Status        string         // ao_vivo | sem_noticia | pausado | revisao | concluido | backlog_do_dev | em_andamento
	Plan          *syncproto.Plan
	Sessions      int
}
type ActivityEvent struct {
	At       time.Time
	Kind     string // change | question | answer | impl_created
	CardKey  string
	LocalKey string
	MemberID *int64
	Agent    string // agente da sessão mais recente do card, nos eventos de origem sync/agent
	Field, Old, New, Origin string // em change
	Text     string // em question e answer (primeiros 200 runes)
} // tags json em snake_case
type Effort struct {
	Cost        CostView
	DurationS   int64
	ActiveS     *int64 // só quando todas as sessões trazem active_s
	Tokens      *int64 // soma dos quatro tipos; nil quando restrito ou não compartilhado
	TokensRestricted bool
}
type StoryView struct {
	Item       Card
	State      scrum.State
	Sprint     *Sprint // em que o item está agora
	Criteria   []Criterion
	Impl       []ImplView      // mais recente primeiro
	Questions  []Question      // do item e dos cards, mais recente primeiro; AskedAt ou CreatedAt
	Activity   []ActivityEvent // ordem cronológica
	Effort     Effort
	Markdown   string // cardmd do item, para "Copiar como markdown"
	Package    string // markdown do item + de cada card de implementação aberto
}
func (s *Store) Story(key string, me scrum.Member, can scrum.Policy, now time.Time, staleAfter time.Duration) (StoryView, error)

// cardmd.Render ganha:
type ItemExtra struct {
	SprintName string
	EpicTitle  string
	Impl       []ImplLine // chave local, dono, estado, onde parei
}
func Render(c store.Card, project *store.Project, members map[int64]store.Member, qs []store.Question, criteria []store.Criterion, extra *ItemExtra) string
```

- **Rota:** `GET /api/cards/{key}/story`. Card que não é item dá 404 `não é uma história`.
- **`Effort`:**
  - soma as sessões de todos os cards de implementação;
  - `Cost` segue a mesma regra do cartão (Task 12);
  - `Tokens` segue o custo (D52), e é `nil` com `TokensRestricted` quando restrito.
- **Atividade:**
  - os `card_changes` do item e dos cards;
  - as perguntas e respostas;
  - a criação de cada card de implementação, com o `created_at` dele.
  - O texto é montado na web (R7).
- **`Render` com `extra`:**
  - a linha de meta ganha tipo, pontos, prioridade, épico e sprint;
  - uma seção `## Cards de implementação` lista os cards.
  - Com `extra == nil`, a saída é idêntica à de hoje, e os testes atuais do `cardmd` não mudam.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestStory_MontaTudo`: um item com 2 critérios, 2 cards de implementação (um ao vivo e um pausado com plano 2 de 4), uma pergunta para produto aberta e uma mudança de pontos. Confere os estados, a ordem das perguntas e a atividade em ordem.
  - `TestStory_EsforcoComActiveS`: com `active_s` em todas as sessões, `ActiveS` é a soma. Com uma sem `active_s`, é nil.
  - `TestStory_CustoETokensRestritos`: o membro vê os cards do outro com `cost_restricted`, e `Effort` sai sem custo nem tokens. O admin vê tudo.
  - `TestStory_NaoItem404`.
  - `TestRender_ItemComExtra` e `TestRender_SemExtraIgualAHoje`.
- [ ] **Step 2: Run** `go test ./internal/team/... -run 'Story|Render'`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/... ./cmd/nobre-team/`. Expected: PASS.
- [ ] **Step 5: Run** `make test && pnpm -C web build`. Expected: PASS. **A Parte B pode ir para o `main` aqui**, antes das telas, porque só acrescenta rotas.
- [ ] **Step 6: Commit** `feat(team): página da história pela API e markdown do item (NAC-53)`.

---

# Parte C: telas

### Task 14: Tipos, barra lateral e página inicial

**Files:**
- Modify: `web/src/team/types.ts`, `web/src/team/queries.ts`, `web/src/team/App.tsx`, `web/src/team/testutil.tsx`
- Test: `web/src/team/App.test.tsx`

**Interfaces:**
- Consumes: as visões das Tasks 12 e 13.
- Produces:
  - os tipos `SprintBoard`, `SprintBoardItem`, `Signal`, `StoryView`, `ImplView`, `ActivityEvent`, `Effort` e `CostView`, espelhando os JSON;
  - `Card` ganha `story_key` e `local_key`;
  - `Question` ganha `asked_at`;
  - as queries `useSprintBoard()` (204 → `{ board: null, planned: number | null }`) e `useStory(key)`;
  - as fixtures `sprintBoardFixture` e `storyFixture`.
- **Rotas** (P4):
  - o Board dos agentes passa para `/agentes`;
  - `/` redireciona para `/sprint` com sprint ativo, e para `/agentes` sem sprint ativo (D5);
  - os links para `/` passam a `/agentes`.
- **Barra lateral:**
  - "Sprint ativo" entra antes de Backlog, na seção Produto;
  - "Board dos agentes" aponta para `/agentes`.

- [ ] **Step 1: Escrever os testes que falham.**
  - `it('/ vai para /sprint com sprint ativo')` e `it('/ vai para /agentes sem sprint ativo')`.
  - `it('barra lateral mostra Sprint ativo antes de Backlog')`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/App.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): Sprint ativo na barra lateral e página inicial pelo sprint (NAC-53)`.

### Task 15: Tela Sprint ativo e diálogo Encerrar

**Files:**
- Create: `web/src/team/pages/Sprint.tsx`, `web/src/team/pages/CloseSprintDialog.tsx`, `web/src/team/signal.ts`
- Test: `web/src/team/pages/Sprint.test.tsx`, `web/src/team/signal.test.ts`

**Interfaces:**
- Consumes: `useSprintBoard`, `me.can`, `useMembers`, `useSettings`.
- Produces:
  - `export function ago(since: string, now: Date): string`: "há X", com minutos abaixo de 1 h, horas abaixo de 48 h e dias a partir daí;
  - `export function signalText(s: Signal, members: Member[], now: Date): string`: os textos exatos da tabela da Tela 1. O "aguardando aceite" sem PO sai "aguardando aceite há 5 h".

A tela segue a Tela 1 da spec:

- **Cabeçalho:** trilha, título "{sprint} · {time}" e a linha de datas:
  - `d MMM – d MMM`;
  - "faltam N dias úteis", "último dia" ou "passou do fim há N dias úteis";
  - "Scrum Master: {nome}".
- **Botões:** Colar markdown, Encerrar sprint e Nova história, cada um por `can`.
- **Faixa de resumo:** os quatro blocos.
  - A barra de pontos tem três segmentos.
  - A barra de custo usa o tom de aviso acima do orçamento.
  - "nada esperando produto" quando não há atenção.
- **Filtros:** em `role="toolbar"`, os chips de Responsável e "Só com pergunta para produto". Coluna vazia no filtro mostra "Nenhuma história com esse filtro."
- **Colunas:** quatro, com "N · X pts" e a dica fixa de cada uma.
- **Cartão:** link para `/historia/:key`.
  - "?" sem pontos;
  - custo sem casas decimais acima de US$ 100;
  - nada de valor quando o custo é restrito.
- **Sem sprint:** "Nenhum sprint ativo", "Ir para o Backlog" e "Sprint N está pronto para começar".
- **Diálogo Encerrar:**
  - lista os itens não aceitos com o seletor "Próximo sprint" (padrão) ou "Backlog";
  - chama `POST /api/sprints/{id}/close`;
  - ao terminar, invalida sprint e backlog.

- [ ] **Step 1: Escrever os testes que falham.**
  - `signal.test.ts`: uma linha por `kind`, mais a regra de unidade do `ago` (59 min, 47 h e 2 dias).
  - `Sprint.test.tsx`:
    - `it('mostra resumo, colunas e dicas')`;
    - `it('filtro por responsável e por pergunta se somam')`;
    - `it('custo restrito não mostra valor no cartão')`;
    - `it('esconde Encerrar sem encerrar_sprint em can')`;
    - `it('encerrar manda next e backlog escolhidos')`;
    - `it('sem sprint ativo mostra o planejado')`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/Sprint.test.tsx src/team/signal.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): tela Sprint ativo com resumo, filtros e encerrar (NAC-53)`.

### Task 16: História, parte 1: cabeçalho, metadados, critérios e ações

**Files:**
- Create: `web/src/team/pages/Story.tsx`, `web/src/team/story/Header.tsx`, `web/src/team/story/Criteria.tsx`, `web/src/team/story/Actions.tsx`
- Modify: `web/src/team/App.tsx` (rota `/historia/:key`)
- Test: `web/src/team/pages/Story.test.tsx`

**Interfaces:**
- Consumes:
  - `useStory`;
  - `PATCH /api/cards/{key}`, `PUT /api/cards/{key}/criteria`, `POST /api/criteria/{id}/check`;
  - accept, return e reopen;
  - `PUT`/`DELETE /api/sprints/{id}/items/{key}`, para o seletor de sprint;
  - `me.can`.
- Produces: a página com a coluna principal e a lateral, como `<Story>`. A Task 17 preenche as perguntas, a atividade e a lateral.

O que a parte 1 mostra:

- **Trilha:** o sprint, com link para `/sprint` quando o item está no sprint ativo e para `/backlog` nos outros casos, seguido da chave.
- **Chips:** chave, tipo, estado e épico.
- **Linha de metadados:** editável no lugar para sprint, pontos, prioridade, responsável, épico e projeto. O PO é só texto.
- **Objetivo:** "Como X" com X em negrito, editável.
- **Critérios:**
  - "N de M";
  - o checkbox chama check;
  - a nota segue as quatro regras da Tela 3, das quais a desta fatia é "aceito por {nome}" ou "falta aceite de produto";
  - editar, reordenar, acrescentar e remover usam o `PUT` existente.
- **Ações por `can`:**
  - **Aceitar:** a confirmação "Aceitar {KEY} e mover para Concluído?" em `revisao`. Fora de Revisão, a confirmação traz o aviso "nenhum card de implementação chegou a Revisão; aceitar mesmo assim?";
  - **Devolver:** só em `revisao`, com o campo de motivo obrigatório;
  - **Reabrir:** só em `concluido`;
  - **Cancelar:** a rota existente.
  - O 409 dos critérios aparece com a frase do servidor.

- [ ] **Step 1: Escrever os testes que falham.**
  - `it('mostra trilha, chips e metadados')`.
  - `it('marca critério e mostra aceito por')`.
  - `it('aceitar em revisão pede confirmação simples')` e `it('aceitar fora de revisão avisa')`.
  - `it('devolver exige motivo')`.
  - `it('esconde Aceitar sem aceitar em can')`.
  - `it('mostra o 409 de critérios')`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/Story.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): página da história com critérios e aceite (NAC-53)`.

### Task 17: História, parte 2: perguntas, atividade e coluna lateral

**Files:**
- Create: `web/src/team/story/Questions.tsx`, `web/src/team/story/Activity.tsx`, `web/src/team/story/Side.tsx`, `web/src/team/activity.ts`
- Modify: `web/src/team/pages/Story.tsx`
- Test: `web/src/team/story/Questions.test.tsx`, `web/src/team/story/Side.test.tsx`, `web/src/team/activity.test.ts`

**Interfaces:**
- Consumes: `StoryView`, `POST /api/questions/{id}/answer`, `POST /api/cards/{key}/questions`, `clipboard.ts`.
- Produces: `export function activityText(e: ActivityEvent, members: Member[]): string`, com os textos da Tela 3 que esta fatia tem:
  - "{nome} criou a história {origem}";
  - "{nome} estimou {N} pts";
  - "o Cockpit local de {dono} criou {NAC-n}";
  - "{agente} registrou o plano com N tarefas";
  - "{agente} perguntou para produto sobre {início}";
  - "{agente} atualizou onde parei: {início}";
  - "{nome} respondeu a pergunta";
  - "{nome} aceitou", "{nome} devolveu", "{nome} reabriu";
  - "{nome} marcou/desmarcou o critério {texto}";
  - "{nome} ligou {NAC-n} à história".

  Um `field` desconhecido sai "{nome} mudou {field}".

**Perguntas:**

- cabeçalho "{agente} de {dono} · {NAC-n} · {hora}", ou "{nome} · web";
- estado:
  - "esperando {PO}";
  - "esperando produto";
  - "esperando o dev";
  - "respondida";
- em pergunta aberta para produto:
  - o campo "Sua resposta", com o placeholder "Escreva para o agente e para o dev…";
  - "Responder e enviar ao card";
  - "Perguntar ao meu agente", que copia o markdown da história, dos critérios e da pergunta;
- resposta a pergunta de card de dispositivo: "a caminho do {NAC-n}" (P6);
- "Perguntar ao dev": cria uma pergunta `addressed_to=dev` no card de implementação mais recente, ou no item quando ele não tem card.

**Coluna lateral:**

- **Cards de implementação:** status, título, "Onde parei:" e "Plano · N de M tarefas" com barra segmentada.
  - O custo segue `cost_restricted`.
  - Card bloqueado mostra "0 sessões · bloqueado por …".
- **Levar para um agente:**
  - "Projetar implementação", desabilitado, com os três textos;
  - "Copiar como markdown", que vira "Markdown copiado";
  - "Ver pacote de retomada", num diálogo só leitura;
  - a nota fixa.
- **Esforço:**
  - Custo de IA;
  - "Tempo em sessão", dividido em "agente trabalhando X · parado esperando o dev Y" quando `active_s` vem;
  - Tokens.
- **O que produto vê:** o texto fixo do mock.

- [ ] **Step 1: Escrever os testes que falham.**
  - `activity.test.ts`: uma linha por evento da lista e o caso de campo desconhecido.
  - `Questions.test.tsx`:
    - `it('responde pergunta para produto')`;
    - `it('perguntar ao meu agente copia markdown')`;
    - `it('perguntar ao dev vai para o card mais recente')`;
    - `it('resposta mostra a caminho do card do dev')`.
  - `Side.test.tsx`:
    - `it('plano 2 de 4 com barra')`;
    - `it('custo restrito mostra a frase')`;
    - `it('esforço divide agente e espera quando há active_s')`;
    - `it('projetar mostra o texto do estado')`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/story src/team/activity.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): perguntas, atividade e esforço na história (NAC-53)`.

### Task 18: Página do card e Board dos agentes ligados ao item

**Files:**
- Modify: `web/src/team/pages/CardPage.tsx`, `web/src/team/pages/Board.tsx`
- Test: `web/src/team/pages/CardPage.test.tsx`, `web/src/team/pages/Board.test.tsx`

**Interfaces:**
- Consumes: `Card.story_key`, `Card.is_item`, `POST /api/cards/{key}/backlog`, `PATCH /api/cards/{key}` com `story_key`.

O que muda:

- **`/card/:key` de um item** redireciona para `/historia/:key`.
- **Card de implementação:** a página ganha a linha "Implementa {TIME-n} · {título}", com link.
- **Card avulso de dispositivo:**
  - "Trazer para o backlog";
  - "Ligar a uma história", com um seletor dos itens abertos vindos de `GET /api/backlog` e do sprint;
  - os dois por `can` (`editar_backlog`).
- **Board dos agentes:** o card de implementação ganha o chip do item (D27). A chave `NAC-n` aparece com o dono (D26).

- [ ] **Step 1: Escrever os testes que falham.**
  - `it('item redireciona para a história')`.
  - `it('implementação mostra Implementa com link')`.
  - `it('avulso traz para o backlog')`.
  - `it('avulso liga a uma história')`.
  - `it('board mostra chip do item')`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/CardPage.test.tsx src/team/pages/Board.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): card ligado ao item, trazer e ligar pela web (NAC-53)`.

### Task 19: Ponta a ponta do "Pronto quando" da fatia 2

**Files:**
- Test: `internal/team/api/fatia2_test.go` (novo)

**Interfaces:**
- Consumes: as rotas das Tasks 6, 8 a 13 e a rota de envio do dispositivo (`POST /api/sync/v1/...`, como nos testes de `sync_test.go`).

- [ ] **Step 1: Escrever o teste** `TestFatia2_SprintDoIniciarAoEncerrar`, só pela API e pelos envios do dispositivo do `env`:
  1. O membro cria os itens A (3 pts) e B (5 pts), com critério e projeto. Depois planeja, move os dois e inicia.
  2. O dispositivo do membro envia o card local `NAC-61` e depois o `NAC-62`.
     - Os retratos trazem `Plan` com 4 tarefas e risco `medio`, uma sessão com `ActiveS` e uma pergunta `AddressedTo: "product"` com `AskedAt`.
  3. A web liga o NAC-61 a A e o NAC-62 a B (`PATCH story_key`).
  4. `GET /api/sprint`:
     - A em `em_andamento`, com sinal `ao_vivo · NAC-61`;
     - atenção com 1 pergunta para produto;
     - a chave local gravada.
  5. Um novo retrato move o NAC-61 para `revisao`, com `ColumnAt`. A passa para `revisao`, e o `card_changes` de `column` tem a hora local.
  6. A web marca o critério de A e aceita. O NAC-61 fica `concluido`.
  7. `GET /api/cards/A/story`: plano "4 tarefas" na atividade, `Effort.ActiveS` preenchido e a pergunta com `asked_at`.
  8. A web encerra o sprint com B como `next`.
     - O sprint 1 fica `encerrado`, com `delivered_points` 3.
     - O sprint 2 é criado como planejado, com B e `carried_from`.
     - A linha de A fica `entregue`.
- [ ] **Step 2: Run** `go test ./internal/team/api/ -run TestFatia2`. Expected: PASS. Se falhar, a falha aponta a tarefa que ficou devendo. Corrija lá, não neste teste.
- [ ] **Step 3: Run** `make test && pnpm -C web build`. Expected: PASS.
- [ ] **Step 4: Commit** `test(team): ponta a ponta da fatia 2, sprint do Iniciar ao Encerrar com cards reais (NAC-53)`.

---

## Decisões deste plano

Cada uma é uma decisão do agente, e o usuário pode mudar.

- **P1.** A fatia 2 não cria migração no servidor, porque a `004_scrum.sql` já tem as colunas. O lado do dev ganha a `026`, que também cria `questions.addressed_to`. A lista de colunas locais da spec esquece essa coluna, e sem ela não há `nobre ask --produto`.
- **P2. Item trazido do avulso conta como o próprio card de implementação.** Ele tem dispositivo dono e sessões. Por isso entra no estado de produto (R2), no sinal, no custo do item, no esforço e na lista de cards de implementação da história. A alternativa era ignorar as sessões dele até alguém ligar outro card, e o item ficaria "A fazer" com um agente trabalhando nele.
- **P3. O Encerrar fecha todas as linhas do sprint.** É a pendência da revisão da fatia 1. O item aceito sai com `removed_reason = entregue`, um valor novo que a coluna aceita, porque não tem CHECK. A fatia 3 lê o burndown de um sprint encerrado até `ended_at`.
- **P4. O Board dos agentes muda para `/agentes`.** Com o D5 (`/` leva a `/sprint` quando há sprint ativo), o board ficaria inalcançável em `/`. Links antigos para `/` continuam funcionando pelo redirecionamento.
- **P5. A mudança de coluna continua gravada com o campo `column` em `card_changes`.** É o nome de hoje. O `ColumnAt` muda só a hora. A spec escreve `col`.
- **P6. A resposta a uma pergunta de card de dispositivo mostra "a caminho do NAC-n".** Ela só chega ao card quando existir a descida (NAC-89). A skill não promete a volta.
- **P7. O turno do agente é medido pelo Prompt e pelo fim de turno não segurado.** O tempo depois de um Esc, ou depois do último evento de uma sessão que morreu, não conta: o turno fecha na última atividade anterior ao Prompt ou ao fim.
- **P8. Item sem card de implementação tem custo 0, visível a todos.** Não há custo de ninguém a esconder. A política recusaria um alvo sem donos para quem não é admin (P4 da fatia 1).
- **P9.** `GET /api/sprint` sem sprint ativo responde 204 com o número do planejado no cabeçalho `X-Sprint-Planejado`.
- **P10. "Perguntar ao dev" cai no card de implementação mais recente.** A web faz a escolha (o primeiro de `impl`) e chama a rota de pergunta que já existe, sem rota nova.
