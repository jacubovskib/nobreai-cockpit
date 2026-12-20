# Caixa de entrada Produto ↔ Engenharia Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** cada pessoa recebe, dentro das telas, os avisos que a afetam entre produto e engenharia, com "lida" valendo na web do time e no Cockpit local.

**Architecture:** tabela `inbox` no servidor do time, gravada na mesma transação do evento por um funil só (`notifyChange`, chamado de dentro de `addChange`) mais chamadas próprias para perguntas, bloqueio, triagem. A web do time lê por sessão; o nobred busca por `seq` e grava em `team_notifications` local (que ganha `kind`), mostrando no banner que já existe.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + Vitest + TanStack Query.

**Spec:** `docs/superpowers/specs/2026-12-09-notificacoes-produto-eng-design.md` (Parte 1; a Parte 2 tem plano próprio em `2026-12-09-terminais-estado-e-som.md`).

## Global Constraints

- Textos, erros e comentários em português; nunca "hub" para o servidor do time.
- Migrações existentes não se editam. Servidor: `006_inbox.sql` (a última é `005`). Local: `037_...sql` (a última no `main` é `036`); **antes de numerar, rode `git worktree list` e confira se outro branch já usou `037`/`006`; renumere depois dele.**
- Hooks e comandos `nobre` de agente nunca esperam o servidor do time; o nobred só em loopback; token só em arquivo 0600.
- Aviso e evento na **mesma transação**; nunca notificar o autor da ação; membro removido não recebe.
- Servidor antigo sem a rota: `404` é ignorado no nobred (como em `pullTriages`).
- Retenção: lidas com mais de 90 dias são apagadas; `seq` nunca é reaproveitado.
- Antes de subir: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` e `go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team`.
- Testes: `go test ./internal/team/... ./internal/teamsync/... ./internal/store/... ./internal/api/...` e `pnpm -C web test --run`.

## Review Focus

1. Card sem responsável ou sem produto (criado pelo eng): nenhuma linha de "para produto", sem erro. Teste em Task 2.
2. `question_to_product` sem produto: todos os admins ativos recebem, menos o autor. Teste em Task 2.
3. Autoatribuição (produto e eng são a mesma pessoa): nenhum aviso para ela. Teste em Task 2.
4. Dez edições seguidas de título/objetivo, sem ler: uma linha só, com `seq` maior. Teste em Task 1/2.
5. Nobred reinicia ou fica offline: a busca seguinte por `after=<seq>` traz tudo, e buscar duas vezes não duplica. Teste em Task 5.

---

### Task 1: Servidor: tabela `inbox` e operações

**Files:**
- Create: `internal/team/store/migrations/006_inbox.sql`, `internal/team/store/inbox.go`, `internal/team/store/inbox_test.go`

**Interfaces:**
- Produces:
```go
// internal/team/store/inbox.go
type InboxItem struct {
    ID, Seq, MemberID int64
    Kind, CardKey, Title string
    CardID int64
    ActorID *int64 // nil = o Cockpit local
    Ref int64      // id da pergunta ou da triagem; 0 = nenhum
    CreatedAt, UpdatedAt time.Time
    ReadAt *time.Time
}
type NotifyIn struct {
    MemberID, CardID int64
    Kind, Title string
    ActorID *int64
    Ref int64
    Group bool // true: junta com a linha não lida do mesmo (member, card, kind)
}
func notify(tx querier, in NotifyIn, at time.Time) error      // grava ou agrupa; apaga lidas > 90 dias
func (s *Store) InboxList(memberID int64, limit int) ([]InboxItem, int, error) // mais novas primeiro; int = não lidas
func (s *Store) InboxAfter(memberID, afterSeq int64, excludeKinds ...string) ([]InboxItem, error) // seq > afterSeq, em ordem de seq
func (s *Store) InboxMarkRead(memberID, id int64, at time.Time) error   // de outro membro → ErrNotFound; já lida → sem erro e sem novo seq
func (s *Store) InboxMarkAllRead(memberID int64, at time.Time) error
func (s *Store) InboxMarkReadByRef(tx querier, memberID int64, kinds []string, ref int64, at time.Time) error
```

- [ ] **Step 1: Write the failing tests** em `inbox_test.go`: `TestNotify_GravaComSeqCrescente`; `TestNotify_AgrupaNaoLidaDoMesmoCardEKind` (duas chamadas com `Group: true` → 1 linha, `title` da segunda, `seq` maior); `TestNotify_NaoAgrupaDepoisDeLida` (lida, nova chamada → 2ª linha); `TestInboxMarkRead_AvancaSeqEIgnoraOutroMembro`; `TestInboxAfter_TrazMudancaDeLidaEExcluiKinds`; `TestNotify_ApagaLidasCom90Dias` (a linha apagada não faz o próximo `seq` repetir um valor já usado).
- [ ] **Step 2: Run** `go test ./internal/team/store -run 'Notify|Inbox' -v` — Expected: FAIL (símbolos inexistentes).
- [ ] **Step 3: Implement.** `006_inbox.sql` cria `inbox` (colunas da struct, `read_at`/`actor_id`/`ref` anuláveis; índices `(member_id, read_at, created_at)` e `(member_id, seq)`) e `inbox_counter(id INTEGER PRIMARY KEY CHECK (id = 1), seq INTEGER NOT NULL)` com uma linha em 0. O próximo `seq` sai de `UPDATE inbox_counter SET seq = seq + 1 ... RETURNING seq` na própria transação (nunca de `MAX(seq)`, que reaproveitaria o valor de uma linha apagada).
- [ ] **Step 4: Run** o mesmo comando — Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): tabela inbox com seq e operações (NAC-146)`.

### Task 2: Servidor: quem recebe e onde se grava

**Files:**
- Create: `internal/team/store/inbox_events.go`, `internal/team/store/inbox_events_test.go`
- Modify: `internal/team/store/cards.go` (`addChange`, `Cancel`), `internal/team/store/questions.go` (`AddQuestion` passa a usar transação; `AnswerQuestion`), `internal/team/store/sync.go` (bloqueio em `ApplySnapshot`, pergunta nova e resposta em `upsertDeviceQuestion`), `internal/team/store/triage.go` (`UpdateTriageStatus`, `MarkTriageSeen`)

**Interfaces:**
- Consumes: `notify`, `NotifyIn`, `InboxMarkReadByRef` (Task 1); `domain.Revisao` (`"revisao"`).
- Produces:
```go
// inbox_events.go
func productOf(q querier, cardID int64) (memberID int64, ok bool) // assigned_by; senão created_by; removido → !ok
func notifyChange(tx querier, cardID, actor int64, field, old, new string, at time.Time) error
func notifyQuestion(tx querier, qn Question, at time.Time) error      // question_to_dev | question_to_product
func notifyAnswer(tx querier, qn Question, answeredBy int64, at time.Time) error // question_answered, para quem perguntou
func notifyBlocked(tx querier, cardID, actor int64, prevBlocked, blocked string, at time.Time) error
func notifyTriage(tx querier, t CardTriage, at time.Time) error      // triage_done | triage_error, para t.RequestedBy
```

Mapa de `notifyChange` por `field` (fixa os valores da spec): `title|goal|done_when|criteria` → `scope_changed` ao eng responsável (`Group: true`); `assignee_id` → `card_assigned` ao novo (`new` ≠ "") e `card_unassigned` ao anterior (`old` ≠ ""); `canceled` → `card_canceled` ao eng responsável; `column` com `new == "revisao"` → `ready_for_review` ao produto. Qualquer outro `field` não grava nada. O autor nunca recebe; sem destinatário não grava; `question_to_product` sem produto vai a todos os admins ativos (menos o autor).

- [ ] **Step 1: Write the failing tests** em `inbox_events_test.go` (usar o helper de store de teste do pacote): `TestProductOf_AssignedByDepoisCreatedBy`; `TestNotifyChange_ScopeVaiParaOEngESoAgrupa`; `TestNotifyChange_AutorNaoRecebe`; `TestNotifyChange_ReatribuirAvisaNovoEAnterior`; `TestNotifyChange_ColunaRevisaoAvisaProdutoSoNaEntrada` (revisão → andamento → revisão avisa de novo; outras colunas, nada); `TestNotifyChange_CardSemProdutoNaoGravaParaProduto`; `TestNotifyChange_AutoatribuicaoNaoAvisaNinguem`; `TestNotifyQuestion_ProdutoAusenteAvisaAdmins`; `TestNotifyAnswer_VaiParaQuemPerguntouDosDoisLados`; `TestNotifyBlocked_SoNaTransicaoVazioParaPreenchido`; `TestNotifyTriage_AvisaQuemPediu`; `TestMarkTriageSeen_MarcaLinhaDaInbox` (mesmo `ref`); `TestAddQuestion_EventoEAvisoNaMesmaTransacao` (forçar falha no `notify` → pergunta também não existe).
- [ ] **Step 2: Run** `go test ./internal/team/store -run 'ProductOf|NotifyChange|NotifyQuestion|NotifyAnswer|NotifyBlocked|NotifyTriage|MarkTriageSeen|AddQuestion' -v` — Expected: FAIL.
- [ ] **Step 3: Implement.** Ligações: (a) `addChange` chama `notifyChange` depois do `INSERT` (único ponto dos 28); como ele recebe `querier`, o aviso entra na transação de quem chamou. (b) `Cancel` já grava `"canceled"` via `addChange`: conferir que o `field` é esse. (c) `ApplySnapshot`: depois de `addDevActivity`, `notifyBlocked(tx, cur.ID, member.ID, prevDev.BlockedBy, snap.Dev.BlockedBy, at)`. (d) `upsertDeviceQuestion`: ao inserir pergunta nova chama `notifyQuestion`; ao gravar resposta chama `notifyAnswer`. (e) `Store.AddQuestion` abre `s.tx` e chama `addQuestion` + `notifyQuestion`; `AnswerQuestion` chama `notifyAnswer` dentro do `s.tx` existente. (f) `UpdateTriageStatus` em `done`/`error` chama `notifyTriage` na mesma transação; `MarkTriageSeen` chama `InboxMarkReadByRef(..., []string{"triage_done","triage_error"}, triageID, ...)`. Quem perguntou (para `notifyAnswer`): lado `dev` → o `author_id` da pergunta; lado `product` → o `author_id` também (a pergunta guarda o membro que a criou).
- [ ] **Step 4: Run** o comando do Step 2 e depois `go test ./internal/team/...` — Expected: PASS (nenhum teste antigo quebra; se `AddQuestion` em transação mudar o comportamento de algum teste, ajustar só a expectativa de atomicidade).
- [ ] **Step 5: Commit** `feat(team): avisos gravados na transação do evento (NAC-146)`.

### Task 3: Servidor: rotas e protocolo

**Files:**
- Create: `internal/team/syncproto/inbox.go`, `internal/team/api/inbox.go`, `internal/team/api/inbox_test.go`
- Modify: `internal/team/api/server.go` (registro das rotas, junto das linhas 123–139 e do bloco de sync)

**Interfaces:**
- Consumes: `InboxList`, `InboxAfter`, `InboxMarkRead`, `InboxMarkAllRead` (Task 1).
- Produces:
```go
// syncproto/inbox.go
type InboxItem struct {
    ID, Seq int64
    Kind, CardKey, Title string
    CreatedAt time.Time
    ReadAt *time.Time
}
```
Rotas (web, sessão do membro, via `s.member`): `GET /api/inbox` → `{items: [...], unread: N}`; `POST /api/inbox/{id}/read` → 204; `POST /api/inbox/read-all` → 204. Rotas (dispositivo, mesmo wrapper de `/api/sync/v1/triages`): `GET /api/sync/v1/inbox?after=<seq>` → `[]syncproto.InboxItem` **sem** os kinds `triage_done` e `triage_error`; `POST /api/sync/v1/inbox/{id}/read` → 204.

- [ ] **Step 1: Write the failing tests** em `inbox_test.go` (padrão dos testes de `chat_test.go`): `TestInboxWeb_ListaSoDoMembroELeConta`; `TestInboxWeb_MarcarLidaDeOutroMembro404`; `TestInboxSync_AfterTrazMudancaEExcluiTriagem`; `TestInboxSync_LerPeloDispositivoAparecePraWeb`; `TestInboxSync_SemTokenRecusa`.
- [ ] **Step 2: Run** `go test ./internal/team/api -run Inbox -v` — Expected: FAIL (404 nas rotas).
- [ ] **Step 3: Implement** os handlers em `api/inbox.go` seguindo o formato de `syncTriages`/`syncTriageUpdate` (`fail`, `writeJSON`, ids por `r.PathValue`); `after` ausente ou inválido = 0.
- [ ] **Step 4: Run** `go test ./internal/team/...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): rotas da caixa de entrada para web e dispositivo (NAC-146)`.

### Task 4: Web do time: sino e lista

**Files:**
- Create: `web/src/team/pages/InboxBell.tsx`, `web/src/team/pages/InboxBell.test.tsx`
- Modify: `web/src/team/queries.ts` (`useInbox`, `useMarkInboxRead`, `useMarkAllInboxRead`), `web/src/team/types.ts` (`InboxItem`, `InboxKind`), `web/src/team/App.tsx` (o sino dentro do cabeçalho, perto do `team-nav` da linha ~55), `web/src/team/team.css`

**Interfaces:**
- Consumes: rotas `GET /api/inbox`, `POST /api/inbox/{id}/read`, `POST /api/inbox/read-all` (Task 3).
- Produces: `useInbox()` com `refetchInterval: 15_000` e `retry: false`; `InboxBell` sem props.

- [ ] **Step 1: Write the failing tests** (`testutil.tsx` do time, como em `Board.test.tsx`): `mostra a contagem de não lidas no sino`; `abre a lista com o texto e o link do card`; `marcar como lida chama a rota e atualiza a contagem`; `marcar todas zera a contagem`; `sem avisos mostra "Nada novo"`; `a contagem tem aria-label legível` (ex.: "3 avisos não lidos").
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/InboxBell.test.tsx` — Expected: FAIL.
- [ ] **Step 3: Implement** `InboxBell` com ícone, contagem, painel de lista (texto, `há X` via `ago` de `signal.ts`, link `/cards/<key>`), "marcar como lida" e "marcar todas". Texto por `kind` em um mapa `INBOX_TEXT` em `types.ts`/`ui.tsx`; fechar o painel com Esc.
- [ ] **Step 4: Run** `pnpm -C web test --run` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(web-time): sino da caixa de entrada (NAC-146)`.

### Task 5: Cockpit local: busca, gravação e "lida" nos dois lados

**Files:**
- Create: `internal/store/migrations/037_team_notifications_kind.sql`, `internal/teamsync/inbox.go`, `internal/teamsync/inbox_test.go`
- Modify: `internal/store/team_notifications.go` (+ teste), `internal/teamsync/client.go` (`PullInbox`, `MarkInboxRead`), `internal/teamsync/syncer.go` (chamar `pullInbox` e `pushInboxReads` depois de `pullTriages`), `internal/api/team.go` (`teamNotificationRead` dispara o envio da leitura), `web/src/api/queries.ts` (`TeamNotification` ganha `kind`), `web/src/app/Layout.tsx` (banner por `kind`), `web/src/app/Layout.test.tsx` se existir

**Interfaces:**
- Consumes: `GET /api/sync/v1/inbox?after=<seq>` e `POST /api/sync/v1/inbox/{id}/read` (Task 3); `syncproto.InboxItem`.
- Produces:
```go
// store
func (s *Store) UpsertInboxNotification(it syncproto.InboxItem, projectPath, projectName string, now time.Time) (changed bool, err error) // por server_id; atualiza title e read_at
func (s *Store) InboxCursor() (int64, error)                       // MAX(server_seq); 0 se vazio
func (s *Store) PendingInboxReads() ([]int64, error)               // server_id das lidas localmente e ainda não enviadas
func (s *Store) MarkInboxReadPushed(serverID int64) error
// teamsync
func (c *Client) PullInbox(ctx context.Context, after int64) ([]syncproto.InboxItem, error)
func (c *Client) MarkInboxRead(ctx context.Context, serverID int64) error
func (s *Syncer) pullInbox(ctx context.Context, cl *Client, cfg *Config)
func (s *Syncer) pushInboxReads(ctx context.Context, cl *Client)
```
Migração `037`: recria `team_notifications` (SQLite não relaxa `NOT NULL`) com `triage_id INTEGER UNIQUE` anulável, `kind TEXT NOT NULL DEFAULT 'triage'`, `server_id INTEGER UNIQUE`, `server_seq INTEGER NOT NULL DEFAULT 0`, `read_pushed INTEGER NOT NULL DEFAULT 1`; copia as linhas existentes; recria `idx_team_notifications_received`. Linhas de inbox usam `status = 'done'`.

- [ ] **Step 1: Write the failing tests:** `TestMigracao037_PreservaLinhasDeTriagem`; `TestUpsertInboxNotification_IdempotenteEAtualizaLida`; `TestInboxCursor_UsaMaiorServerSeq`; `TestPullInbox_GravaDeduplicaEAvisaUI` (duas buscas seguidas com o mesmo item → 1 linha; `changed("team","notifications")` só na primeira); `TestPullInbox_404DoServidorAntigoNaoFalha`; `TestPullInbox_RetomaPeloCursorDepoisDeOffline`; `TestPushInboxReads_EnviaEMarcaEnviado`; `TestPushInboxReads_FalhaMantemPendente`; `TestTeamNotificationRead_MarcaPendenteDeEnvio`. No front: `Layout` mostra o texto de um aviso `question_answered` e de um `card_assigned` além da triagem.
- [ ] **Step 2: Run** `go test ./internal/store ./internal/teamsync -run 'Migracao037|Inbox' -v` e `pnpm -C web test --run src/app` — Expected: FAIL.
- [ ] **Step 3: Implement.** `pullInbox`: `after = InboxCursor()`; para cada item, `UpsertInboxNotification`; um `changed` se algum mudou. Associar projeto local pelo `CardKey`/`TeamLinks` só se já existir caminho barato; senão deixar `project_*` vazios. `pushInboxReads` roda a cada tick (a espera crescente em falha já é a do tick). Falha de rede nunca derruba o tick.
- [ ] **Step 4: Run** `go test ./internal/store ./internal/teamsync ./internal/api` e `pnpm -C web test --run` — Expected: PASS.
- [ ] **Step 5: Commit** `feat: avisos de produto chegam ao Cockpit local e a leitura volta ao servidor (NAC-146)`.

### Task 6: Ponta a ponta e fechamento

**Files:**
- Modify: `docs/manual.md` (seção do time: caixa de entrada), nota de versão se houver arquivo da próxima release

- [ ] **Step 1:** Rodar tudo: `go test ./...`, `pnpm -C web test --run`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team` e `make build`. Expected: tudo passa.
- [ ] **Step 2:** Teste ao vivo (como em "Como testar" do NAC-146): `./nobre-team serve --public-url http://127.0.0.1:7430 --addr 127.0.0.1:7430 --db /tmp/team-test.db`; em `/chat` criar card atribuído a um eng; no card, pelo `nobre ask --produto` do lado do eng fazer uma pergunta; responder na web; conferir sino em `:7430` e banner em `:7420`; marcar lida em um lado e ver sumir no outro. **`make update` é do usuário** (rodar `git pull --ff-only` no main e `nobre version` antes).
- [ ] **Step 3:** Documentar em `docs/manual.md` os tipos de aviso e quem recebe cada um. Commit `docs: caixa de entrada produto↔eng (NAC-146)`.
