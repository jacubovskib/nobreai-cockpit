# Kanban redondo: plano de implementação (NAC-168)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Objetivo:** uma pessoa, sem nenhum agente, cria, edita, move, arquiva e exclui cards, épicos e tarefas pelo Board.

**Arquitetura:** completar as telas e rotas existentes. "Manual" é derivado no servidor. Arquivar são duas colunas novas em `cards` que o store filtra por padrão. Excluir é uma transação com guardas.

**Tecnologias:** Go + SQLite (`internal/domain`, `internal/store`, `internal/api`), React + TanStack Query (`web/src`), vitest.

**Spec:** `docs/superpowers/specs/2026-12-08-kanban-redondo-design.md`

## Restrições globais

- Trabalhar só neste worktree (`.worktrees/kanban`, branch `feat/kanban-redondo`). Não editar outros worktrees. Nada de `git stash`.
- Textos de interface, mensagens e comentários em pt-BR.
- Linux, macOS e Windows: antes do fim, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`.
- `make test` verde.
- Migração `036_card_archive.sql`: o branch `feat/contas-genericas`, de outra sessão, já usa `035`. **Antes do merge**, conferir a maior em `main` e renumerar para a seguinte: o migrador ignora número menor ou igual ao do banco.
- Confirmações são diálogos da própria página, nunca `window.confirm`.
- O repositório é público: nenhuma credencial nem dado de cliente em testes ou docs.
- Fora do escopo: sprint, comentários, anexos, board do servidor do time, ações em lote, comandos novos de CLI.
- Todo commit termina com a linha `Co-Authored-By` do agente que o escreveu. A cada tarefa: `nobre task <n> <estado>` e `nobre note`.

## Foco da revisão

1. Sessão retomada pelo provedor (mesmo id) cujo card foi arquivado depois: ela é desligada do card, que não muda de coluna. (Tarefa 3)
2. Fechar o painel (Esc ou clique fora) com texto digitado e não salvo: o texto é gravado. (Tarefa 8)
3. Card bloqueado por outro: se o bloqueador é arquivado, o bloqueio continua visível; se é excluído, o bloqueio some. (Tarefas 4 e 5)
4. Arquivar as filhas uma a uma recalcula o épico; arquivar o épico inteiro não muda a coluna dele. (Tarefa 3)
5. Excluir card já enviado ao servidor do time, com item na fila: fila sem pendência nem erro. (Tarefa 5)

## Decisões deste plano que vão além da spec

- Arquivar é recusado enquanto houver sessão **não encerrada** no card, inclusive a de processo morto na carência (a spec diz "sessão viva"). Sem isso o reconciliador moveria um card escondido.
- Card arquivado é só leitura: `PATCH` do card e inclusão de pendência, decisão, pergunta ou arquivo respondem 409, e a página desabilita a edição.
- Arquivar um bloqueador não solta o bloqueio: o card segue `bloqueado` até o outro ser restaurado e concluído, ou o bloqueio ser removido.
- Arquivar uma filha tira ela da coluna e do progresso do épico, mas o custo dela continua no total do épico.
- No "+ Criar" de uma raia de prioridade ou de projeto, o card nasce com essa prioridade ou projeto, para aparecer na raia.
- No painel lateral, fechar grava o que foi digitado.

---

### Tarefa 1: Em andamento manual no servidor

**Arquivos:**
- Modificar: `internal/domain/column.go`, `internal/api/cards.go` (`patchCard`, ~325-337, e `msgInProgressNeedsLive`), `internal/api/detail.go`, `internal/api/overview.go` (`TodayTotals`, laço de contagem ~452)
- Testar: `internal/domain/column_test.go`, `internal/api/detail_test.go` (substitui `TestPatchInProgressNeedsLiveSession`), `internal/api/overview_test.go`, `internal/teamsync/syncer_test.go`

**Interfaces:**
- Produz: `func IsManual(c Card, openSession bool) bool` em `domain` (não épico, `EmAndamento`, sem sessão aberta); JSON `manual: bool` em `CardSummary` e `CardDetail`; JSON `today.cards_manual: int`.
- "Sessão aberta" = sessão ligada ao card com `ended_at` vazio (viva ou na carência de `pid_dead_at`).

- [ ] **Passo 1: testes que falham**

`TestIsManual` (tabela): tarefa em andamento sem sessão → true; com sessão aberta → false; épico em andamento → false; tarefa pausada → false.

`TestPatchInProgressManual`:
```go
rec := a.do(t, "PATCH", "/api/cards/"+c.Key, map[string]any{"column": "em_andamento"}, 0)
// 200; GET do card: column == em_andamento, manual == true, live == null
// card que estava pausado com pause_reason, handoff_incomplete e blocked_by: os três ficam vazios
// depois de iniciar uma sessão e ligá-la: manual == false; EndSession → column == pausado
// ligar sessão e MarkPIDDead: manual == false
```

`TestManualCardGetsStaleSignal`: card manual sem atividade há mais de 24 h → `signal == "parado"` em `GET /api/cards`.

`TestPushManualCard` (teamsync): card em andamento sem sessão num projeto ligado é enviado; `OutboxStats()` = `0, 0` e o servidor mostra `em_andamento` com `live == false`.

`TestOverviewManual`: com um card manual, um com sessão na carência, um com sessão viva e um épico em andamento → `cards_in_progress == 3`, `cards_without_live_session == 1`, `cards_manual == 1`.

- [ ] **Passo 2:** `go test ./internal/domain ./internal/api -run 'Manual|InProgress' ` → falha de compilação (`IsManual` não existe).
- [ ] **Passo 3: implementar.** Remover a recusa e a constante (a limpeza de pausa/handoff/bloqueio já existe e fica). Preencher `manual` nos dois montadores de `detail.go` com `domain.IsManual`. No Overview: `CardsInProgress` só conta não épicos; `CardsWithoutLive` conta os sem sessão viva que têm sessão aberta (montar o conjunto a partir de `live`, como `liveCards`); `CardsManual` conta o resto.
- [ ] **Passo 4:** `go test ./internal/... ` → PASS. Ajustar expectativas antigas de `cards_in_progress` que contavam épico.
- [ ] **Passo 5:** commit `feat(api): em andamento manual, sem exigir sessão (NAC-168)`.

### Tarefa 2: Em andamento manual na interface

**Arquivos:**
- Modificar: `web/src/api/types.ts`, `web/src/ui/StatusBadge.tsx`, `web/src/pages/Board.tsx` (cartão ~184-190 e 300-325; textos ~612 e ~743), `web/src/pages/boardModel.ts` (regra da coluna, linha 5), `web/src/pages/board/CardDrawer.tsx`, `web/src/pages/CardPage.tsx`, `web/src/pages/CardsList.tsx`, `web/src/pages/ControlRoom.tsx` (~182-188)
- Testar: `web/src/pages/Board.test.tsx`, `web/src/pages/ControlRoom.test.tsx`, `web/src/ui/ui.test.tsx`

**Interfaces:**
- Consome: `manual` e `cards_manual` da Tarefa 1.
- Produz: `StatusBadge({ column, live, manual }: { column: string; live?: boolean; manual?: boolean })`; `CardSummary.manual`, `CardDetail.manual`.

- [ ] **Passo 1: testes que falham**
  - Board: card `{column:'em_andamento', manual:true, assignee:'ana'}` mostra `manual · ana`, não mostra `sem sessão` nem `@ana` separado. Card com `manual:false`, `live:false` e `pid_dead_at` continua com `processo encerrado há`.
  - `StatusBadge column="em_andamento" manual` → texto `Manual · Em andamento`.
  - ControlRoom: `cards_in_progress:2, cards_manual:1, cards_without_live_session:0` → subtítulo `1 manual`; `{3, 2, 1}` → `1 sem sessão viva · 2 manuais`; sem manual e sem parado → `todos com sessão viva`; `cards_in_progress:0` → `nenhum`.
- [ ] **Passo 2:** `pnpm -C web test --run Board ControlRoom ui` → FAIL.
- [ ] **Passo 3: implementar.** Selo `manual` (ou `manual · <pessoa>`) no cartão, no painel e na página; `stale` do cartão passa a exigir `!card.manual`. Textos exatos:
  - cabeçalho do Board: `As colunas seguem as sessões dos agentes; trabalho sem agente aparece como manual`
  - rodapé do Board (2ª frase): `Arrastar um card é permitido; em “Em andamento” sem agente ele aparece como “manual”.`
  - regra da coluna: `Um agente está nele, ou você (manual)`
- [ ] **Passo 4:** `pnpm -C web test --run` e `pnpm -C web build` → PASS.
- [ ] **Passo 5:** commit `feat(web): selo manual em andamento (NAC-168)`.

### Tarefa 3: Arquivar e restaurar no store

**Arquivos:**
- Criar: `internal/store/migrations/036_card_archive.sql`, `internal/store/archive.go`, `internal/store/archive_test.go`
- Modificar: `internal/domain/types.go` (`Card`), `internal/store/cards.go` (`cardCols`, `scanCard`, `CardFilter`, `ListCards`, `ListChildren`, `ListIntegrationCandidates`), `internal/store/epic.go`, `internal/store/sessions.go` (`attachSessionTx`, `ReopenSession`), `internal/store/team.go` (`LinkTeamProject` com `uploadOpen`, `OpenCardsCount`)

**Interfaces:**
- Migração: `ALTER TABLE cards ADD COLUMN archived_at TEXT;` e `ALTER TABLE cards ADD COLUMN archived_via INTEGER;` (id do épico que levou a filha). A coluna `col` nunca é alterada ao arquivar.
- Produz:
  - `domain.Card.ArchivedAt *time.Time` (`json:"archived_at"`)
  - `CardFilter.Archived bool`: `false` (padrão) esconde arquivados; `true` traz só arquivados
  - `func (s *Store) ArchiveCard(key string, at time.Time) ([]string, error)`: chaves arquivadas agora; já arquivado → `nil, nil`
  - `func (s *Store) RestoreCard(key string) ([]string, error)`: chaves restauradas
  - `var ErrArchived = errors.New("card arquivado")`
  - `type OpenSessionError struct{ Key string }` (implementa `error`)
- `GetCard` e `GetCardByID` não filtram. `CountChildren` conta **todas** as filhas.
- `func (s *Store) ListAllChildren(parentID int64) ([]domain.Card, error)`: todas, para somar custo.
- `ListChildren` devolve as filhas visíveis: `archived_at IS NULL OR archived_via = <pai>` (assim um épico arquivado ainda mostra as que foram com ele).

- [ ] **Passo 1: testes que falham** (`archive_test.go`, com `seedCard`, `newEpic`, `newChild`, `startSession`)
  - `TestArchiveHidesAndRestoreKeepsColumn`: card em `revisao` → some de `ListCards({})`, aparece em `ListCards({Archived:true})`, `GetCard` devolve `ArchivedAt != nil`; restaurado → `revisao`.
  - `TestArchiveEpicTakesChildren`: épico com filhas A (já arquivada antes), B e C → `ArchiveCard(épico)` devolve épico, B, C; coluna do épico não muda; `RestoreCard(épico)` traz B e C, não A.
  - `TestRestoreChildRestoresEpicOnly`: após arquivar o épico, `RestoreCard(B)` devolve épico e B; C segue arquivada; arquivar e restaurar o épico de novo **não** traz C.
  - `TestArchiveChildRecalculatesEpic`: épico com filha concluída e filha em andamento → arquivar a em andamento leva o épico a `revisao`.
  - `TestArchiveRefusesOpenSession`: sessão viva → `*OpenSessionError`; após `MarkPIDDead` → ainda recusa; após `EndSession` → arquiva. Num épico, a filha com sessão recusa tudo e nada é arquivado; o erro traz a chave dela.
  - `TestArchivedRefusesAttach`: `AttachSession(id, key, true)` → `errors.Is(err, ErrArchived)`.
  - `TestReopenSessionOnArchivedCardDetaches`: sessão ligada, encerrada, card arquivado, `ReopenSession` → sessão sem card; coluna do card inalterada.
  - `TestArchivedSkippedBySyncAndIntegration`: card com branch em `revisao` arquivado não está em `ListIntegrationCandidates`; não entra em `LinkTeamProject(..., true)` nem em `OpenCardsCount`.
  - `TestArchiveDoesNotDirtyTeamQueue`: com `newTeamFixture`, arquivar card ligado deixa `OutboxStats()` em `0, 0`.
- [ ] **Passo 2:** `go test ./internal/store -run Archive` → falha de compilação.
- [ ] **Passo 3: implementar.** `ArchiveCard` numa transação: checa sessão aberta no card e, se épico, nas filhas não arquivadas, antes de gravar; recalcula o pai. `RestoreCard`: se o pai está arquivado, restaura só ele e zera `archived_via` das irmãs; se o card é épico, restaura as de `archived_via` = ele; recalcula o épico. `recalcEpicTx` não mexe em épico arquivado e ignora filhas arquivadas. Em `ReopenSession`, card arquivado → `card_id=NULL`.
- [ ] **Passo 4:** `go test ./internal/store` → PASS.
- [ ] **Passo 5:** commit `feat(store): arquivar e restaurar cards (NAC-168)`.

### Tarefa 4: Arquivar e restaurar na API

**Arquivos:**
- Criar: `internal/api/archive.go`, `internal/api/archive_test.go`
- Modificar: `internal/api/cards.go` (rotas, `listCards`, `patchCard`, `attachCard`), `internal/api/hierarchy.go` (`applyHierarchy` e `hierarchyView`), `internal/api/content.go` (`withCardKey` das quatro rotas de inclusão), `internal/api/me.go` (`meResume` e o `card set`), `internal/api/continue.go` (`prepareContinue`), `internal/agentcore/start.go` (~96-151)

**Interfaces:**
- Consome: Tarefa 3.
- Produz: `POST /api/cards/{key}/archive` → 200 `{"archived":["NAC-1"]}`; `POST /api/cards/{key}/restore` → 200 `{"restored":["NAC-1"]}`; `GET /api/cards?archived=1`. Ambos publicam `cards`.
- Mensagens (409):
  - `<KEY> tem uma sessão aberta; encerre-a antes de arquivar.`
  - `<KEY> está arquivado. Restaure-o antes de alterar.`
  - `<KEY> está arquivado. Restaure-o na página do card antes de retomar.`
  - `o épico <KEY> está arquivado` (400, ao escolher pai arquivado)

- [ ] **Passo 1: testes que falham:** arquivar → some de `GET /api/cards` e aparece com `?archived=1`; `GET /api/cards/{key}` abre com `archived_at`; `PATCH` → 409 com a mensagem; `POST /api/cards` com `parent_key` arquivado → 400; `attach`, `/api/me/resume` e `/continue` → 409 com a mensagem de retomar; `GET /api/overview` não conta o card; `POST …/todos`, `…/decisions`, `…/questions` e `…/files` → 409 (`GET` continua aberto); card bloqueado por um arquivado continua com `signal == "bloqueado"`; épico com uma filha arquivada mantém `tree_totals` e `children_totals` iguais aos de antes, com `children.total` menor. Em `agentcore`: início de sessão com `NOBRE_RESUME` de card arquivado não falha, a sessão fica sem card e o texto contém `está arquivado`.
- [ ] **Passo 2:** `go test ./internal/api ./internal/agentcore -run Archiv` → FAIL (404 nas rotas).
- [ ] **Passo 3: implementar.** `hierarchyView`: lista e progresso de `ListChildren`, totais de `ListAllChildren`. Em `start.go`, tratar `store.ErrArchived` como o `notFound`, com a frase `O card <KEY> está arquivado; a sessão segue sem card. Restaure-o na web antes de retomar.`
- [ ] **Passo 4:** `go test ./internal/...` → PASS.
- [ ] **Passo 5:** commit `feat(api): rotas de arquivar e restaurar (NAC-168)`.

### Tarefa 5: Excluir de vez

**Arquivos:**
- Criar: `internal/store/delete.go`, `internal/store/delete_test.go`
- Modificar: `internal/api/archive.go`, `internal/api/archive_test.go`
- Testar também: `internal/teamsync/syncer_test.go`

**Interfaces:**
- Produz: `func (s *Store) DeleteCard(key string) error`; `var ErrHasHistory`, `var ErrHasChildren`; `DELETE /api/cards/{key}` → 204.
- "Tem histórico" = a mesma definição de `SessionsForCard` (dono, uso ou eventos).
- Mensagens (409):
  - `<KEY> tem histórico de agente e não pode ser excluído. Arquive-o: o histórico e o custo ficam.`
  - `<KEY> tem filhas (arquivadas ou não) e não pode ser excluído. Tire as filhas antes ou arquive-o.`
- Linhas apagadas antes do card: `decisions`, `essential_files`, `todos`, `questions`, `plan_tasks`, `card_labels` (`team_cards` e `team_outbox` caem em cascata). Depois: `blocked_by=''` em quem apontava para a chave; recálculo do épico pai.

- [ ] **Passo 1: testes que falham**
  - `TestDeleteCardRemovesContentAndBlocks`: card com decisão, pendência, pergunta, label e plano, e outro com `blocked_by` nele → excluído; `GetCard` → `ErrNotFound`; o outro com `blocked_by == ""`; `PRAGMA foreign_key_check` sem linhas.
  - `TestDeletedKeyIsNeverReused`: criar, excluir o de maior id, criar → chave diferente e maior.
  - `TestDeleteRefusals`: com sessão encerrada → `ErrHasHistory`; épico com filha arquivada → `ErrHasChildren`; nada é apagado.
  - `TestDeleteSyncedCardLeavesQueueClean` (teamsync): card enviado, com item na fila, excluído; uma volta do syncer → `OutboxStats()` = `0, 0` e sem erro; o card continua no servidor.
  - API: 204; segunda vez 404; 409 com as mensagens.
- [ ] **Passo 2:** `go test ./internal/store ./internal/api ./internal/teamsync -run Delete` → FAIL.
- [ ] **Passo 3: implementar** numa só transação, guardas primeiro.
- [ ] **Passo 4:** os mesmos pacotes → PASS.
- [ ] **Passo 5:** commit `feat: excluir card criado por engano (NAC-168)`.

### Tarefa 6: Arquivar, restaurar e excluir na interface

**Arquivos:**
- Criar: `web/src/ui/Dialog.tsx`, `web/src/pages/card/RemoveDialogs.tsx`, `web/src/pages/card/RemoveDialogs.test.tsx`
- Modificar: `web/src/pages/Board.tsx` (menu `⋯`), `web/src/pages/CardPage.tsx`, `web/src/pages/CardsList.tsx`, `web/src/api/queries.ts`, `web/src/api/types.ts` (`Card.archived_at: string | null`), `web/src/pages/Board.test.tsx`, `CardPage.test.tsx`, `CardsList.test.tsx`

**Interfaces:**
- Consome: rotas das Tarefas 4 e 5.
- Produz:
  - `Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode })`: `role="dialog"`, `aria-modal`, fecha com Esc e clique fora, foco no primeiro campo.
  - `ArchiveDialog({ card, onClose, onDone })` e `DeleteDialog({ card, onClose, onDone })`, com `card: Pick<CardSummary,'key'|'title'|'type'|'children'>`.
  - `useArchivedCards(enabled: boolean)` com `queryKey: ['cards','archived']`.
- Textos: arquivar `O card sai do board; histórico e custo ficam. Dá para restaurar.`; épico com n filhas acrescenta `As n filhas vão junto.`; excluir `Não dá para desfazer.`, botão `Excluir de vez`; no 409 da exclusão, mostrar a mensagem do servidor e o botão `Arquivar em vez disso`.

- [ ] **Passo 1: testes que falham:** menu `⋯` (botão passa a se chamar `Ações de NAC-1`) tem `Editar`, `Mover para`, `Arquivar`, `Excluir`; `Editar` abre o painel; arquivar épico com 3 filhas mostra `As 3 filhas vão junto.` e chama `POST …/archive` só após confirmar; exclusão recusada mostra a mensagem e `Arquivar em vez disso`; o diálogo de exclusão mostra a chave e o título; a página de um card não arquivado tem `Arquivar` e `Excluir`; página de card com `archived_at` mostra `Este card está arquivado` e `Restaurar`, sem o botão de continuar, e com coluna, título, pessoa, prazo, objetivo, classificação, bloqueio e inclusões desabilitados; lista de Cards com `Arquivados` marcado busca `/api/cards?archived=1`.
- [ ] **Passo 2:** `pnpm -C web test --run Board CardPage CardsList RemoveDialogs` → FAIL.
- [ ] **Passo 3: implementar.** Na página arquivada, envolver o conteúdo editável e a lateral em `<fieldset disabled>` (com `display: contents`), deixando abas e `Restaurar` de fora. Ao concluir, invalidar `['cards']`, `['card']` e `['overview']`; na página do card, excluir navega para o Board.
- [ ] **Passo 4:** `pnpm -C web test --run && pnpm -C web build` → PASS.
- [ ] **Passo 5:** commit `feat(web): arquivar, restaurar e excluir cards (NAC-168)`.

### Tarefa 7: Criar sem trocar de tela

**Arquivos:**
- Criar: `web/src/pages/board/InlineCreate.tsx` (sai de `Board.tsx`), `web/src/pages/board/InlineCreate.test.tsx`
- Modificar: `web/src/pages/Board.tsx` (~89-173 e ~588), `web/src/pages/NewTask.tsx`, `web/src/pages/NewTask.test.tsx`, `Board.test.tsx`

**Interfaces:**
- Consome: `Dialog` (Tarefa 6). `POST /api/cards` já aceita todos os campos.
- Produz: `InlineCreate({ projects, defaultProjectId, epics, defaultEpic, defaultPriority, laneLabel, onCreated })`, com `epics: { key: string; title: string; project_id: number }[]`.

- [ ] **Passo 1: testes que falham**
  - "+ Criar" pede título, tipo e épico; com tipo Épico o campo de épico some e `parent_key` não vai.
  - Board filtrado por épico (`?epico=NAC-1`) → épico já escolhido.
  - Agrupado por épico: cada raia tem o botão `+ Criar em <rótulo>` no Backlog; na raia do épico ele vem escolhido; em `Sem épico`, vazio.
  - Raia de prioridade envia `priority`; raia de projeto envia `project_id`.
  - Épico num grupo sem pasta: o seletor de projeto continua visível (não usar o projeto do épico).
  - "Nova tarefa" abre um diálogo e envia `{title, project_id, type, parent_key, priority, assignee, due_at, goal, done_when}`; só título e projeto são obrigatórios; "Nova filha" mantém o épico escolhido.
- [ ] **Passo 2:** `pnpm -C web test --run InlineCreate NewTask Board` → FAIL.
- [ ] **Passo 3: implementar.** Ao escolher um épico, o projeto padrão passa a ser o dele, se esse projeto receber cards. Rótulos novos no diálogo: `Prioridade`, `Pessoa (opcional)`, `Prazo (opcional)`, `Pronto quando (opcional)`. O botão de envio continua `Criar tarefa`.
- [ ] **Passo 4:** `pnpm -C web test --run && pnpm -C web build` → PASS.
- [ ] **Passo 5:** commit `feat(web): criar com épico no board e no formulário (NAC-168)`.

### Tarefa 8: Editar no painel e avisos claros

**Arquivos:**
- Modificar: `web/src/pages/board/CardDrawer.tsx`, `web/src/pages/Board.tsx` (estado `error` ~417-432), `internal/domain/hierarchy.go` (`errEpicFollowsChildren`)
- Testar: `web/src/pages/Board.test.tsx`, `internal/domain/hierarchy_test.go`, `internal/api/hierarchy_test.go` (~238 e ~358)

**Interfaces:**
- Consome: `PATCH /api/cards/{key}` com `title`, `goal`, `done_when`, `parent_key`.
- Mensagem do épico, exata: `a coluna do épico segue as filhas: à mão, só dá para concluir com todas concluídas ou reabrir um épico concluído`

- [ ] **Passo 1: testes que falham**
  - Painel: campos `Título do card`, `Objetivo do card`, `Pronto quando`, `Épico do card` gravam ao sair do campo; título vazio não grava e volta ao anterior; épico "sem épico" envia `parent_key: ''`; num épico o seletor de épico não aparece.
  - Digitar no objetivo e apertar Esc → o `PATCH` com o texto é enviado antes de fechar.
  - Atualização vinda do servidor não apaga o que está sendo digitado em outro campo.
  - Aviso de erro do Board some após 8 s (timers falsos) e some no próximo movimento aceito.
  - Go: recusa de movimento de épico traz a mensagem exata.
- [ ] **Passo 2:** `pnpm -C web test --run Board` e `go test ./internal/domain ./internal/api -run Epic` → FAIL.
- [ ] **Passo 3: implementar.** Um rascunho por campo, cada um sincronizado só quando o próprio valor do servidor muda; o fechamento do painel passa por uma função que grava os rascunhos alterados e então chama `onClose`.
- [ ] **Passo 4:** os mesmos comandos → PASS.
- [ ] **Passo 5:** commit `feat(web): editar no painel e avisos claros (NAC-168)`.

### Tarefa 9: Verificação de ponta a ponta

**Arquivos:** nenhum novo; atualizar `CHANGELOG.md` na seção não lançada.

- [ ] **Passo 1:** `make test` → saída 0. `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` → sem erro.
- [ ] **Passo 2:** compilar (`make build`) e subir um `nobred` **isolado**: `HOME`, `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `--db` e `NOBRE_ADDR=127.0.0.1:7499` próprios, fora do repositório. Nunca o daemon instalado na 7420.
- [ ] **Passo 3:** no navegador, o roteiro "Como saber que está pronto" da spec, item por item: criar épico; filhas pelo "+ Criar" e pelo "Nova tarefa"; editar os quatro campos no painel; Backlog → Em andamento (manual) → Concluído; concluir o épico; arquivar e restaurar; excluir e conferir que o número não volta.
- [ ] **Passo 4:** encerrar o daemon isolado; `nobre test "<roteiro>"`; commit do CHANGELOG `docs: kanban redondo no changelog (NAC-168)`. Parar aqui: merge, push e `make update` são decisão do usuário.
