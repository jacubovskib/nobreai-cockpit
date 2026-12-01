# Sincronização, parte 2a: subida do nobred para o servidor do time (NAC-35)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** o `nobred` do dev entra no servidor do time com um token de dispositivo, liga um projeto local a um projeto do time e sobe os cards desse projeto. O PM passa a ver na web do time onde parou, decisões, pendências, sessões, custo, coluna e a última notícia de cada card.

**Architecture:** um pacote de protocolo (`internal/team/syncproto`) define o formato que sobe. No servidor, o `nobre-team` ganha dispositivos (fluxo de código, como na TV: o `nobred` pede um código, o dev aprova na web logado e o `nobred` busca o token), autenticação por `Authorization: Bearer` e rotas `/api/sync/v1/`. No local, uma migração cria `team_links`, `team_cards` e `team_outbox`. Gatilhos SQLite marcam o card como sujo em toda escrita, e um worker (`internal/teamsync`) envia um **retrato completo e idempotente** de cada card sujo, com espera crescente quando falha. A descida fica para o plano 2b: card atribuído chegando ao dev, respostas e aprovação aplicadas no local, `nobre team take`, handoff na reatribuição, `nobre ask --produto`, "Projetar implementação" e o bloco no início de sessão.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + TanStack Query + Vitest.

**Spec:** `docs/superpowers/specs/2026-11-18-cockpit-do-time-design.md`. Seções usadas: Pessoas e login (token de dispositivo), Projetos do time, Chaves de card, Quem manda em cada campo, O que sai da máquina do dev, Sincronização (subida, última notícia, um dispositivo dono, desligar/revogar), Lado dev: comandos e telas, Web do time.

## Decisões desta fatia (escolha do Claude, para o usuário aprovar)

Sem a descida, o que o PM faz na web num card que veio do dev não chega ao `nobred`. Cada ação tem uma regra:

| Ação na web num card sincronizado | Regra na 2a |
|---|---|
| editar título, objetivo, critério de pronto | permitido. O `nobred` só manda um desses campos quando ele mudou no local desde o último envio (`team_cards.sent_*`); o servidor aplica o mais recente pela data do campo. A edição do PM não é desfeita pelo próximo envio. |
| aprovar (Revisão → Concluído) e devolver (Revisão → Pausado) | permitido. O servidor guarda `server_move_from = 'revisao'`. Envio com coluna `revisao` é ignorado (o local ainda não sabe); envio com outra coluna vale e limpa a marca (o dev mexeu no card depois). |
| responder pergunta que veio do dev | escondido, com o texto "a resposta pela web chega ao dev com a descida (plano 2b)" |
| cancelar e trocar o responsável | desabilitados, com o mesmo motivo |

Outras escolhas:

- **O que sobe é um retrato do card**, não uma lista de operações. A fila guarda só o id do card (sem repetição) e um contador de versão; muitas mudanças offline viram um envio só.
- **Gatilhos SQLite marcam o card sujo**, porque há mais de 30 pontos de escrita (API, adaptadores, reconciliador, monitor de integração). Uso de tokens não vira um envio por linha: cada card sobe no máximo a cada 10 s.
- **Login de dispositivo por código**, com o `nobred` consultando o servidor. Nada entra no `nobred` pela rede.
- **Token num arquivo `team.json` 0600** em `$XDG_CONFIG_HOME/nobreai-cockpit/` (padrão `~/.config`), pasta 0700. Não vai para o banco (a pasta do banco é 0755).
- **Tipo, prioridade, épico e pontos não sobem nesta fatia.** Ficam para o passo "ajustes de PM".
- **Remote usado no `link`:** `origin`; sem `origin`, o primeiro de `git remote`; sem nenhum, erro.
- **Grupo (pasta sem git) não se liga.** Sub-projeto (app de monorepo) liga pelo projeto principal, e os cards dos apps sobem junto.
- **"Sem notícia":** padrão 10 min, configurável no `nobre-team serve --stale-after 10m`. O `nobred` manda um sinal de vida a cada 2 min mesmo sem mudança.

## Global Constraints

- O `nobred` continua só em loopback (`internal/api/server.go` `localOnly`). Toda conversa com o servidor do time sai do `nobred`; nada entra nele pela rede.
- Hooks, início de sessão e comandos `nobre` de agente nunca esperam o servidor do time. Só o worker e as rotas `/api/team*` do `nobred` falam com ele.
- O `nobred` em modo demo (`seedDemo`) não sincroniza: `Deps.Team` fica nil e `/api/team*` responde 503 "sincronização desligada no modo demo".
- **Não sobe:** prompts, transcripts, comandos executados, lista automática de arquivos tocados, conteúdo de arquivo, diff, `cwd`, `transcript_path`, `pid`, caminhos absolutos ou fora do repositório, sessões sem card, cards de projetos não ligados. O retrato é montado campo a campo a partir de structs de `syncproto`, nunca serializando `domain.Card` ou `domain.Session`.
- "Não compartilhar custo" (KV local `team_share_cost`, padrão `true`) tira custo **e** tokens do retrato; o servidor mostra só o tempo das sessões.
- Tokens (de dispositivo e `device_code`): 32 bytes aleatórios em base64url; no servidor só o SHA-256 em hex. `user_code`: 8 letras de `BCDFGHJKLMNPQRSTVWXZ`, formato `XXXX-XXXX`, válido 10 min, uso único.
- Remover membro (`RemoveMember`) revoga os dispositivos dele na mesma transação.
- Servidor do time: migração nova `002_sync.sql`. **Não editar `001_init.sql`**: ela já está no main e pode ter rodado.
- Banco local: migração `024_team_sync.sql` e `store_test.go` passa a esperar `user_version == 24`. **Colisão conhecida:** o plano do Jira (NAC-54, branch `feat/jira-fatia-1`) também usa 024. Quem entrar no main por último renumera.
- Rotas de sync são versionadas (`/api/sync/v1/`) e o decoder delas **ignora campos desconhecidos** (o `nobred` e o `nobre-team` atualizam em momentos diferentes). As outras rotas do time continuam com `decode` estrito.
- URL do servidor no `nobre team login`: https, ou loopback (`127.0.0.1`, `::1`, `localhost`) para testes. Mesma regra de `checkServePublicURL`, agora em `syncproto.CheckServerURL`.
- Textos de tela e erros em português, curtos. Comentários de código em português. O componente se chama "servidor do time", nunca "hub".

## Review Focus

1. **Servidor fora do ar ou sem rede:** `nobre note`, hooks e a interface local seguem normais; a fila cresce e esvazia quando o servidor volta (Task 4, `TestSyncer_ServidorForaDoArGuardaFila`).
2. **Resposta perdida no primeiro envio:** reenviar o mesmo card não cria um segundo `PRD-n` (Task 1, `TestApplySnapshot_Idempotente`).
3. **Dado privado saindo da máquina:** o JSON do retrato não tem `cwd`, `transcript_path`, `pid`, caminho absoluto, `..` nem arquivos tocados (Task 4, `TestBuildSnapshot_SoWhitelist`).
4. **Edição do PM desfeita pelo dev:** o PM muda o título na web e o próximo envio sem mudança local não volta o título antigo (Task 1, `TestApplySnapshot_CampoDeProdutoMaisRecenteVence`; Task 4, `TestBuildSnapshot_SoCamposMudados`).
5. **Aprovação desfeita:** o PM aprova; o envio seguinte com coluna `revisao` mantém Concluído; depois o dev retoma o card (Em andamento) e isso vale (Task 1, `TestApplySnapshot_ColunaDepoisDeAprovar`).

---

### Task 1: Protocolo e banco do servidor do time

**Files:**
- Create: `internal/team/syncproto/syncproto.go`, `internal/team/syncproto/syncproto_test.go`
- Create: `internal/team/store/migrations/002_sync.sql`
- Create: `internal/team/store/devices.go`, `internal/team/store/sync.go`, `internal/team/store/devices_test.go`, `internal/team/store/sync_test.go`
- Modify: `internal/team/store/cards.go` (DevFields tipado, campos novos no `Card`, `Approve`/`Return` marcam `server_move_from`), `internal/team/store/members.go` (`RemoveMember` revoga dispositivos), `internal/team/store/questions.go` (campo `FromDevice`)

**Interfaces:**
- Produces (`syncproto`), usado pelos dois lados:
  ```go
  type ProductField struct { Value string `json:"value"`; At time.Time `json:"at"` }
  type Decision struct { What, Why string; At time.Time }            // json: what, why, at
  type File struct { Path, Lines, Why string }                       // json: path, lines, why
  type Todo struct { Text string; Done bool }                        // json: text, done
  type Question struct { LocalID int64; Text, Answer string }        // json: local_id, text, answer
  type Session struct { Agent, Model string; StartedAt time.Time; EndedAt *time.Time; DurationS int64
      Input, Output, CacheRead, CacheWrite *int64; CostUSD *float64 } // json snake_case; ponteiros nil = custo não compartilhado
  type Dev struct { WhereStopped string; WhereStoppedAt *time.Time; HowToTest, Branch, PauseReason, BlockedBy string
      HandoffIncomplete bool; Decisions []Decision; Files []File; Todos []Todo; Sessions []Session; CostUSD *float64 }
  type Snapshot struct { ProjectID int64 `json:"project_id"`; LocalKey string `json:"local_key"`
      Title, Goal, DoneWhen *ProductField // json: title, goal, done_when, omitempty; nil = não mudou no local
      Column domain.Column `json:"column"`; Live bool `json:"live"`; Dev Dev `json:"dev"`; Questions []Question `json:"questions"` }
  type TeamProject struct { ID int64; Name, RepoURL string } // json: id, name, repo_url
  type PushResult struct { Key string `json:"key"` }
  func CheckServerURL(raw string) error // https, ou http em loopback; mensagem "use https (ou localhost para testes)"
  ```
- Produces (`team/store`):
  ```go
  type Device struct { ID, MemberID int64; MemberName, Name string; CreatedAt time.Time; LastSeenAt, RevokedAt *time.Time }
  func (s *Store) StartDeviceCode(deviceCodeHash, userCode, name string, at, expires time.Time) error // ErrConflict com 50 códigos pendentes; apaga vencidos antes
  func (s *Store) DeviceCodeInfo(userCode string, at time.Time) (name string, err error)              // ErrNotFound se vencido/aprovado/inexistente
  func (s *Store) ApproveDeviceCode(userCode string, memberID int64, at time.Time) error
  func (s *Store) ExchangeDeviceCode(deviceCodeHash, tokenHash string, at time.Time) (Device, Member, error) // ErrPending enquanto não aprovado; ErrGone vencido/já usado
  func (s *Store) DeviceByToken(tokenHash string, at time.Time) (Device, Member, error) // ErrNotFound se revogado, membro removido ou inexistente; grava last_seen_at
  func (s *Store) ListDevices() ([]Device, error)
  func (s *Store) RevokeDevice(id int64, at time.Time) error
  func (s *Store) ApplySnapshot(dev Device, member Member, localID int64, snap syncproto.Snapshot, at time.Time) (Card, error)
  func (s *Store) StopSync(deviceID, projectID int64, at time.Time) error
  var ErrPending, ErrGone = errors.New("pendente"), errors.New("vencido ou já usado")
  ```
- `Card` ganha `Synced bool "synced"`, `Live bool "live"`, `SyncStoppedAt *time.Time "sync_stopped_at"`. `DevFields` passa a ter os campos de `syncproto.Dev` tipados, mais `LastSeen *time.Time "last_seen"` (vem de `devices.last_seen_at` do dispositivo dono, na leitura). `Question` ganha `FromDevice bool "from_device"`.

- [ ] **Step 1: Write the failing tests**

  - `syncproto_test.go`: `TestCheckServerURL` aceita `https://time.x.com`, `http://127.0.0.1:7430`, `http://localhost:7430` e `http://[::1]:7430`; recusa `http://time.x.com`, `http://localhost.evil.com` e `ftp://x`.
  - `devices_test.go`:
    - `TestDeviceCode_Fluxo`: start → info devolve o nome → exchange devolve `ErrPending` → approve → exchange devolve o Device e o Member → segundo exchange `ErrGone`.
    - `TestDeviceCode_Vence`: exchange 11 min depois do start → `ErrGone`; approve vencido → `ErrNotFound`.
    - `TestDeviceCode_LimitePendentes`: o 51º start com 50 pendentes → `ErrConflict`; depois de vencerem, aceita.
    - `TestDeviceByToken_RevogadoERemovido`: revogar o dispositivo → `ErrNotFound`; `RemoveMember` revoga todos os dispositivos dele.
    - `TestDeviceByToken_GravaUltimaNoticia`.
  - `sync_test.go`:
    - `TestApplySnapshot_CriaComChaveDoTime`: o primeiro envio cria `PRD-1` com `created_origin='sync'`, os campos de produto `by=member`, `origin='sync'`, a coluna do retrato e `synced=true`.
    - `TestApplySnapshot_Idempotente`: o mesmo `(dispositivo, localID)` enviado duas vezes devolve a mesma chave e não cria card.
    - `TestApplySnapshot_SemTituloNoPrimeiroEnvio` → `ErrInvalid`.
    - `TestApplySnapshot_CampoDeProdutoMaisRecenteVence`: `PatchCard` na web em t2; retrato com `Title.At = t1` não muda; com `t3` muda e grava `card_changes` com origem `sync`.
    - `TestApplySnapshot_ColunaDepoisDeAprovar`: retrato em revisão → `Approve` → retrato com `revisao` mantém Concluído → retrato com `em_andamento` vale e `server_move_from` fica vazio.
    - `TestApplySnapshot_PerguntasDoDev`: a pergunta entra com `asked_by_side='dev'`, `addressed_to='dev'`, `origin='agent'`, `from_device=true`; a resposta local preenche `answer` só se estiver vazia; reenviar não duplica.
    - `TestApplySnapshot_Limites`: texto acima dos limites do store, ou mais de 200 itens numa lista → `ErrInvalid`.
    - `TestStopSync_MarcaECardVoltaAoReenviar`.
    - `TestCard_LastSeenDoDispositivoDono`.

- [ ] **Step 2: Run** `go test ./internal/team/...` — Expected: FAIL (tipos e funções não existem).

- [ ] **Step 3: Implement**

  `002_sync.sql`:
  - Tabela `devices(id, member_id, name, token_hash UNIQUE, created_at, last_seen_at, revoked_at)`.
  - Tabela `device_codes(id, device_code_hash UNIQUE, user_code UNIQUE, name, created_at, expires_at, member_id, approved_at, consumed_at)`.
  - Em `cards`: `owner_device_id`, `local_card_id`, `live INTEGER DEFAULT 0`, `synced_at`, `sync_stopped_at`, `server_move_from TEXT DEFAULT ''`, mais o índice único parcial `(owner_device_id, local_card_id) WHERE owner_device_id IS NOT NULL`.
  - Em `questions`: `device_id`, `local_id`, mais o índice único parcial `(device_id, local_id)`.

  `ApplySnapshot` roda numa transação só:
  1. Procura por `(dev.ID, localID)`. Se não acha, cria com a chave do contador (o mesmo caminho de `CreateCard`).
  2. Aplica os campos de produto com `At` depois do `*_at` atual.
  3. Coluna: segue a regra de `server_move_from` da tabela de decisões.
  4. Grava `dev_json` e `live`, define `synced_at = at` e limpa `sync_stopped_at`.
  5. Faz upsert das perguntas.

  Os limites de texto reaproveitam os do store.

- [ ] **Step 4: Run** `go test -race ./internal/team/...` — Expected: PASS.

- [ ] **Step 5: Commit** `feat(team): dispositivos e retrato do card no banco do servidor do time (NAC-35)`

### Task 2: API do servidor do time para dispositivos e sync

**Files:**
- Create: `internal/team/api/devices.go`, `internal/team/api/sync.go`, `internal/team/api/devices_test.go`, `internal/team/api/sync_test.go`
- Modify: `internal/team/api/server.go` (rotas, middleware `s.device`, `Deps.StaleAfter`), `internal/team/api/cards.go` (recusar cancelar e trocar responsável em card sincronizado), `cmd/nobre-team/main.go` (flag `--stale-after`, padrão 10m), `cmd/nobre-team/main_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces (HTTP):

  | Rota | Autenticação | Entrada → saída |
  |---|---|---|
  | `POST /api/device/start` | nenhuma | `{name}` → `{device_code, user_code, verify_url, interval: 3, expires_in: 600}`, onde `verify_url = <public-url>/dispositivo?codigo=<user_code>`; 429 "muitos códigos pendentes; tente de novo em alguns minutos" |
  | `GET /api/device/code/{user_code}` | membro | `{name}`; 404 "código vencido ou inválido" |
  | `POST /api/device/approve` | membro | `{user_code}` → 204 |
  | `POST /api/device/token` | nenhuma | `{device_code}` → 202 `{status:"pendente"}` / 410 `{error:"código vencido ou já usado"}` / 200 `{token, device_id, member:{id,name,email}}` |
  | `GET /api/sync/v1/projects` | dispositivo | `[]syncproto.TeamProject` |
  | `POST /api/sync/v1/heartbeat` | dispositivo | 204 |
  | `PUT /api/sync/v1/cards/{local_id}` | dispositivo | `syncproto.Snapshot` → `syncproto.PushResult`; 400 inválido, 404 projeto desconhecido |
  | `POST /api/sync/v1/unlink` | dispositivo | `{project_id}` → 204 |
  | `POST /api/sync/v1/logout` | dispositivo | 204 (revoga o próprio dispositivo) |
  | `GET /api/devices` | admin | `[]store.Device` |
  | `POST /api/devices/{id}/revoke` | admin | 204 |

  - Autenticação "dispositivo": `s.device(h func(w, r, dev store.Device, me store.Member))`, a partir de `Authorization: Bearer <token>`. Sem token ou com token inválido → 401 `{error:"dispositivo revogado ou desconhecido"}`.
  - As rotas `/api/sync/v1/` não aceitam cookie de sessão.
  - `GET /api/settings` ganha `stale_after_min`.
  - `PATCH /api/cards/{key}` com `assignee_id` e `POST .../cancel` em card `synced` → 409 "disponível quando a descida chegar (plano 2b)".
  - `POST /api/questions/{id}/answer` em pergunta `from_device` → 409 com o mesmo texto.

- [ ] **Step 1: Write the failing tests**
  - `TestDeviceFlow_HTTP`: start → token 202 → membro aprova → token 200 → segundo token 410.
  - `TestDeviceStart_SemCSRFOuCookieFunciona`: start e token só exigem `X-Nobre-Team: 1`.
  - `TestSync_BearerObrigatorio`: sem Authorization → 401; cookie de membro sem bearer → 401; token revogado → 401.
  - `TestSync_PushCriaEAtualiza`: o PUT cria `PRD-1`, e `GET /api/cards/PRD-1` (cookie) mostra `dev.where_stopped`, `synced`, `live` e `dev.last_seen`.
  - `TestSync_IgnoraCampoDesconhecido`: o retrato com `{"futuro": 1}` é aceito.
  - `TestSync_Unlink` e `TestSync_Logout`.
  - `TestDevices_AdminOnly`: membro comum → 403.
  - `TestCardSincronizado_CancelarETrocarResponsavel409`.
  - `TestRespostaEmPerguntaDoDispositivo409`.
  - `TestServe_StaleAfter`: a flag aparece em `/api/settings` como `stale_after_min: 10`.

- [ ] **Step 2: Run** `go test ./internal/team/api/ ./cmd/nobre-team/` — Expected: FAIL.

- [ ] **Step 3: Implement** os handlers. O decoder das rotas de sync é como o `decode`, mas sem `DisallowUnknownFields`. A `verify_url` usa `Deps.PublicURL`.

- [ ] **Step 4: Run** `go test -race ./internal/team/... ./cmd/nobre-team/` — Expected: PASS.

- [ ] **Step 5: Commit** `feat(team): login de dispositivo e rotas de sync no servidor do time (NAC-35)`

### Task 3: Banco local: ligação, fila e chave do time

**Files:**
- Create: `internal/store/migrations/024_team_sync.sql`, `internal/store/team.go`, `internal/store/team_test.go`
- Modify: `internal/store/store_test.go:29` (`user_version == 24`)

**Interfaces:**
- Produces:
  ```go
  type TeamLink struct { ProjectID, TeamProjectID int64; TeamProjectName, RepoURL string; LinkedAt time.Time }
  type TeamCardState struct { CardID int64; TeamKey string; SentTitle, SentGoal, SentDoneWhen *string; PushedAt *time.Time; Error string }
  type OutboxItem struct { CardID, Rev int64; Attempts int }
  func (s *Store) LinkTeamProject(l TeamLink, uploadOpen bool) (queued int, err error)
  func (s *Store) UnlinkTeamProject(projectID int64) error   // apaga o link e a fila dos cards dele; team_cards fica (a chave do time continua visível)
  func (s *Store) TeamLinks() ([]TeamLink, error)
  func (s *Store) TeamLinkFor(projectID int64) (*TeamLink, error) // o do projeto ou o do pai; nil se não ligado
  func (s *Store) OpenCardsCount(projectID int64) (int, error)    // projeto e filhos, fora de concluido
  func (s *Store) DueOutbox(now time.Time, minGap time.Duration, limit int) ([]OutboxItem, error)
  func (s *Store) TeamCard(cardID int64) (TeamCardState, error)
  func (s *Store) MarkPushed(cardID, rev int64, teamKey string, sent TeamCardState, at time.Time) error // apaga a fila só se rev não mudou
  func (s *Store) MarkPushFailed(cardID int64, attempts int, nextTry time.Time, msg string) error
  func (s *Store) DropFromOutbox(cardID int64, msg string) error  // recusa definitiva (4xx): grava team_cards.error
  func (s *Store) OutboxStats() (pending, failing int, err error)
  func (s *Store) TeamKeys() (map[int64]string, error)            // card_id → chave do time
  func (s *Store) ResolveCardKey(key string) (string, error)      // NAC-n ou PRD-n (sem diferença de maiúsculas) → chave local; ErrNotFound
  ```

- [ ] **Step 1: Write the failing tests** em `team_test.go`, usando um projeto ligado e outro não ligado:
  - `TestTeamTriggers_CadaEscritaMarcaSujo`: subtestes que precisam aumentar o `rev` da fila do card ligado:
    - `UpdateCard`
    - `SetWhereStopped`
    - `AddDecision`
    - `UpsertEssentialFile`
    - `AddTodo` e `SetTodoDone`
    - `AddQuestion` e `AnswerQuestion`
    - `MoveCard`
    - `SetCardBranch`
    - sessão ligada ao card (insert, `ended_at`, `pid_dead_at`)
    - linha de `usage` com `card_id`

    O mesmo vale para o card de um sub-projeto do projeto ligado. Nenhuma dessas escritas cria fila para o card do projeto não ligado.
  - `TestTeamTriggers_CardNovoEmProjetoLigado`: `CreateCard` cria `team_cards` e a fila.
  - `TestLinkTeamProject_SubirAbertos`: com `uploadOpen=true`, entram na fila só os cards fora de concluido; com `false`, nenhum entra, e esses cards seguem fora da sincronização mesmo depois de mudarem.
  - `TestMarkPushed_NaoPerdeMudancaDuranteEnvio`: rev 1 lido → nova escrita (rev 2) → `MarkPushed(rev 1)` mantém a fila.
  - `TestDueOutbox_RespeitaEsperaEIntervalo`.
  - `TestResolveCardKey`: `nac-35`, `PRD-3` e `prd-3` resolvem; uma chave desconhecida → `ErrNotFound`.
  - `TestMigracao024_MantemDados`: `openUpTo(23)` com dados, depois `Open`, e os cards continuam lá.

- [ ] **Step 2: Run** `go test ./internal/store/` — Expected: FAIL.

- [ ] **Step 3: Implement** `024_team_sync.sql`:
  - `team_links(project_id PK, team_project_id, team_project_name, repo_url, linked_at)`.
  - `team_cards(card_id PK, team_key DEFAULT '', sent_title, sent_goal, sent_done_when, pushed_at, error DEFAULT '')`, com índice único parcial em `team_key <> ''`.
  - `team_outbox(card_id PK, rev INTEGER DEFAULT 1, attempts DEFAULT 0, next_try_ms INTEGER DEFAULT 0, last_error DEFAULT '')`.
  - Gatilhos: o de marcar sujo é `INSERT ... ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1`, condicionado a `EXISTS (SELECT 1 FROM team_cards WHERE card_id = ...)`. Os de `sessions` e `usage` olham `NEW.card_id` e `OLD.card_id`. O de card novo procura o link do projeto ou do `parent_id` dele.
  - O tempo da fila é guardado em milissegundos inteiros, então os gatilhos não dependem do formato de data.

- [ ] **Step 4: Run** `go test ./internal/store/... ./internal/api/...` — Expected: PASS (a API existente não muda).

- [ ] **Step 5: Commit** `feat(store): ligação ao time, fila de saída e chave do time (NAC-35)`

### Task 4: Pacote `teamsync`: configuração, cliente, retrato e worker

**Files:**
- Create: `internal/teamsync/config.go`, `client.go`, `snapshot.go`, `syncer.go`, `login.go`, com um `_test.go` para cada um

**Interfaces:**
- Consumes: Tasks 1 e 3. Também `store.SessionsForCard`, `store.Totals(TotalsFilter{GroupBy:"session", CardID:&id})`, `store.CardContent`, `store.HasLiveSession`, `store.GetKV/PutKV`.
- Produces:
  ```go
  type Member struct { ID int64; Name, Email string }
  type Config struct { URL, Token string; DeviceID int64; Member Member } // json snake_case
  func DefaultConfigPath() string // $XDG_CONFIG_HOME/nobreai-cockpit/team.json, padrão ~/.config
  func LoadConfig(path string) (*Config, error) // nil, nil se não existe; aperta para 0600 se estiver mais aberto
  func SaveConfig(path string, c Config) error   // pasta 0700, arquivo 0600, grava em temporário e renomeia
  func RemoveConfig(path string) error

  type HTTPError struct { Status int; Message string }
  func (e *HTTPError) Final() bool // 4xx, exceto 401, 408 e 429
  type Client struct { URL, Token string; HC *http.Client } // timeout 15 s; sempre X-Nobre-Team: 1
  func (c *Client) StartDevice(ctx context.Context, name string) (DeviceStart, error)
  func (c *Client) PollDevice(ctx context.Context, deviceCode string) (tok *DeviceToken, pending bool, err error)
  func (c *Client) Projects(ctx context.Context) ([]syncproto.TeamProject, error)
  func (c *Client) PushCard(ctx context.Context, localID int64, s syncproto.Snapshot) (string, error)
  func (c *Client) Heartbeat(ctx context.Context) error
  func (c *Client) Unlink(ctx context.Context, teamProjectID int64) error
  func (c *Client) Logout(ctx context.Context) error

  func ShareCost(st *store.Store) bool // KV team_share_cost, padrão true
  func BuildSnapshot(st *store.Store, cardID int64, link store.TeamLink, shareCost bool) (syncproto.Snapshot, store.TeamCardState, error)

  type Status struct { Connected, Revoked bool; URL string; Member *Member; LastContact *time.Time; LastError string
      Pending, Failing int; Login *LoginState }  // json snake_case
  type LoginState struct { UserCode, VerifyURL, State string; ExpiresAt time.Time } // State: pendente | ok | vencido | erro
  type Syncer struct { St *store.Store; ConfigPath string; Now func() time.Time; Logf func(string, ...any); OnChange func(kinds ...string); HC *http.Client }
  func (s *Syncer) Run(ctx context.Context)            // a cada 3 s: envia a fila; a cada 2 min: heartbeat
  func (s *Syncer) Kick()
  func (s *Syncer) Status() Status
  func (s *Syncer) StartLogin(ctx context.Context, url string) (LoginState, error) // nome do dispositivo: hostname
  func (s *Syncer) Logout(ctx context.Context) error   // avisa o servidor (falha de rede não impede) e apaga team.json
  func (s *Syncer) Projects(ctx context.Context) ([]syncproto.TeamProject, error)
  func (s *Syncer) Unlink(ctx context.Context, teamProjectID int64) error
  ```

- [ ] **Step 1: Write the failing tests** (servidor do time real em httptest, com `teamapi.New` sobre um store temporário):
  - `TestConfig_SalvaCom0600ELeDeVolta` e `TestConfig_ApertaPermissaoAberta`.
  - `TestBuildSnapshot_SoWhitelist`: card com sessão (`cwd`, `transcript_path` e `pid` preenchidos), arquivos tocados e arquivo essencial com caminho absoluto `/etc/x` e com `../fora`. O JSON do retrato não contém os textos `cwd`, `transcript`, `pid`, `/etc/x` nem `../fora`, e contém o arquivo relativo `cmd/x.go`.
  - `TestBuildSnapshot_SoCamposMudados`: com `sent_title` igual ao título atual, `Title` é nil; quando o título muda, vem com `At = cards.updated_at`.
  - `TestBuildSnapshot_SemCompartilharCusto`: `CostUSD` e os tokens são nil nas sessões e no card; a duração continua.
  - `TestSyncer_SobeCardEGuardaChave`: card ligado → `Run` → `PRD-1` no servidor e `TeamKeys()[id] == "PRD-1"`; `OnChange` recebe `"cards"`.
  - `TestSyncer_ServidorForaDoArGuardaFila`: servidor parado → `attempts` e `next_try` crescem (5 s, 10 s, 20 s, ... até 10 min); servidor volta → a fila esvazia.
  - `TestSyncer_RecusaDefinitivaNaoTravaFila`: um 400 tira o card da fila com `error`, e o próximo card sobe.
  - `TestSyncer_Revogado`: 401 → `Status().Revoked`, e ele para de enviar até um novo login.
  - `TestSyncer_Heartbeat`: com o relógio falso andando 2 min, sai 1 heartbeat.
  - `TestLogin_Fluxo`: `StartLogin` → aprovação no servidor → o worker grava `team.json` e `Status().Connected`.
  - `TestLogin_URLRecusada`: `http://time.x.com` → erro de `CheckServerURL`.

- [ ] **Step 2: Run** `go test ./internal/teamsync/` — Expected: FAIL.

- [ ] **Step 3: Implement.**
  - A espera depois de uma falha é `min(5s·2^(attempts-1), 10min)`.
  - Cada card sobe no máximo a cada 10 s (`minGap`).
  - `Run` relê `team.json` a cada volta, de forma barata (por mtime). Sem configuração, só dorme.
  - Na duração das sessões, o fim é `EndedAt` ou, se ele faltar, `LastEventAt`.
  - Os arquivos essenciais passam por `filepath.IsLocal(filepath.Clean(p))`.

- [ ] **Step 4: Run** `go test -race ./internal/teamsync/` — Expected: PASS.

- [ ] **Step 5: Commit** `feat(teamsync): worker que sobe os cards ligados ao servidor do time (NAC-35)`

### Task 5: `nobred`: rotas `/api/team`, worker e chave do time nos cards

**Files:**
- Create: `internal/api/team.go`, `internal/api/team_test.go`
- Modify:
  - `internal/api/server.go` (`Deps.Team TeamSync`, rotas)
  - `internal/api/detail.go` (`CardSummary` e `CardDetail` ganham `TeamKey string "team_key,omitempty"`)
  - `internal/api/cards.go:169` (o `getCard` resolve a chave por `ResolveCardKey`)
  - `internal/api/me.go:632` (o `meResume` resolve a chave antes de `AttachSession`)
  - `internal/resume/` (o cabeçalho mostra `PRD-3 · Título (NAC-35)` quando há chave do time)
  - `internal/gitinfo/inspect.go` (`RemoteURL(dir string) (string, error)`)
  - `cmd/nobred/main.go` (cria o `Syncer` com o padrão de worker da linha 209, fora do `seedDemo`)

**Interfaces:**
- Consumes: Tasks 3 e 4; `repourl.Normalize`; `store.ProjectForPath`.
- Produces:
  ```go
  type TeamSync interface {
      Status() teamsync.Status
      StartLogin(ctx context.Context, url string) (teamsync.LoginState, error)
      Logout(ctx context.Context) error
      Projects(ctx context.Context) ([]syncproto.TeamProject, error)
      Unlink(ctx context.Context, teamProjectID int64) error
      Kick()
  }
  ```

  | Rota do `nobred` | Entrada → saída |
  |---|---|
  | `GET /api/team` | → `{status: teamsync.Status, links: []store.TeamLink, share_cost: bool}` |
  | `POST /api/team/login` | `{url}` → `teamsync.LoginState` |
  | `POST /api/team/logout` | → 204 |
  | `POST /api/team/link` | `{path, confirm, upload_open}`. Sem confirm → `{project_name, team_project:{id,name}, open_cards}`. Com confirm → `{queued}` |
  | `POST /api/team/unlink` | `{path}` → 204 |
  | `PUT /api/team/share-cost` | `{share}` → 204 |

  - Todas publicam `"team"` no hub.
  - `Deps.Team == nil` → 503 "sincronização desligada no modo demo".
  - Erros do link:
    - não conectado → 409 "rode nobre team login <url> primeiro"
    - grupo → 400 "ligue o repositório, não o grupo"
    - sem remote → 400 "o repositório não tem remote; o projeto do time é achado pela URL do remote"
    - URL sem projeto no time → 404 "nenhum projeto do time com a URL <host/org/x>; peça ao admin para cadastrar"
    - já ligado → 409 "já ligado a <nome>"
  - Sub-projeto: o link sobe para o pai quando o pai é um repositório (`kind='repo'`).
  - `gitinfo.RemoteURL`: usa `origin`; sem ele, o primeiro de `git remote`; sem nenhum, `ErrNoRemote`.

- [ ] **Step 1: Write the failing tests** (um `TeamSync` falso em `team_test.go`):
  - `TestTeam_StatusELinks`.
  - `TestTeam_LinkPreviewEConfirma` (repositório git temporário com `origin` `git@github.com:o/api.git` e projeto do time `github.com/o/api`).
  - `TestTeam_LinkErros`: cada mensagem da lista acima.
  - `TestTeam_LinkSubProjetoLigaOPai`.
  - `TestTeam_DemoDevolve503`.
  - `TestCards_TeamKeyNoBoardENaPagina`.
  - `TestGetCard_AceitaChaveDoTime`.
  - `TestMeResume_AceitaChaveDoTime`.
  - `TestResume_CabecalhoComChaveDoTime`.
  - `TestRemoteURL_OriginPrimeiroERemoteQualquer`.

- [ ] **Step 2: Run** `go test ./internal/api/ ./internal/gitinfo/ ./internal/resume/` — Expected: FAIL.

- [ ] **Step 3: Implement.** No `main.go`: `syncer := &teamsync.Syncer{St: st, ConfigPath: teamsync.DefaultConfigPath(), Now: time.Now, Logf: log.Printf, OnChange: func(k ...string){ for _, x := range k { hub.Publish(x) } }}`, `Deps.Team = syncer`, e uma goroutine `syncer.Run(ctx)` com o mesmo `done`/`defer` do reconciliador.

- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.

- [ ] **Step 5: Commit** `feat(nobred): rotas do time, worker de sincronização e chave do time nos cards (NAC-35)`

### Task 6: CLI `nobre team`

**Files:**
- Create: `cmd/nobre/team.go`, `cmd/nobre/team_test.go`
- Modify: `cmd/nobre/main.go` (`case "team"` e o texto de `usage`), `internal/client/client.go` (`TeamStatus`, `TeamLogin`, `TeamLogout`, `TeamLink`, `TeamUnlink`)

**Interfaces:**
- Consumes: as rotas da Task 5.
- Comandos e saída:

  | Comando | O que faz |
  |---|---|
  | `nobre team login <url>` | imprime `Abra <verify_url> e confirme o código ABCD-EFGH.`, abre o navegador com `c.opener` e consulta `GET /api/team` a cada 2 s até `ok` (`Conectado como Ana em <url>.`), `vencido` (sai com código 1: "o código venceu; rode de novo") ou 10 min |
  | `nobre team logout` | `Desconectado.` |
  | `nobre team link [path] [--sim]` | mostra a prévia; pergunta `Ligar <projeto> ao projeto do time <nome>? [s/N]`; se houver cards abertos, pergunta `Subir os N cards abertos? [S/n]`; `--sim` responde sim às duas; termina com `Ligado. N cards na fila.` |
  | `nobre team unlink [path]` | `Desligado.` |
  | `nobre team status` | servidor, membro, conectado/revogado, último contato, fila (pendentes, com erro) e projetos ligados, um por linha |

  - No texto de `usage`, na seção Administração, entram cinco linhas `nobre team …`.

- [ ] **Step 1: Write the failing tests** (`fake(t, handler)` de `hook_test.go`; `opener` e `in` injetados):
  - `TestTeamLogin_AbreNavegadorEEspera`
  - `TestTeamLogin_Vencido`
  - `TestTeamLink_PerguntaEConfirma`
  - `TestTeamLink_RecusaSemConfirmar`
  - `TestTeamLink_Sim`
  - `TestTeamLink_SemCardsAbertosNaoPergunta`
  - `TestTeamStatus_Formata`
  - `TestTeamUnlink`
  - `TestHelp_TemTeam`

- [ ] **Step 2: Run** `go test ./cmd/nobre/` — Expected: FAIL.
- [ ] **Step 3: Implement.** O `[path]` usa `c.cwd` como padrão.
- [ ] **Step 4: Run** `go test ./cmd/nobre/ ./internal/client/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(cli): nobre team login, link, unlink, status e logout (NAC-35)`

### Task 7: Web do time: dispositivo, dispositivos e o que veio do dev

**Files:**
- Create: `web/src/team/pages/Device.tsx`, `web/src/team/pages/Device.test.tsx`
- Modify:
  - `web/src/team/App.tsx` (rota `/dispositivo`, protegida por login, que volta à página depois de entrar)
  - `web/src/team/types.ts` (`DevFields` tipado; `Card.synced`, `live`, `sync_stopped_at`; `Question.from_device`; `Device`; `stale_after_min`)
  - `web/src/team/pages/Admin.tsx` (seção "Dispositivos")
  - `web/src/team/pages/CardPage.tsx` (`DevSection` tipada; ações desabilitadas)
  - `web/src/team/pages/Board.tsx` (última notícia, ao vivo, sem notícia, custo)
  - e os testes deles

**Interfaces:**
- Consumes: as rotas da Task 2.
- Telas e textos:
  - `/dispositivo?codigo=X`: mostra "Ligar o Cockpit de **<nome>** à sua conta?" e o código. O botão "Ligar" leva a "Pronto. Pode voltar ao terminal.". Código vencido mostra "Este código venceu. Rode `nobre team login` de novo.".
  - Admin › Dispositivos: uma linha por dispositivo (membro, nome, ligado em, última notícia, situação). O botão "Revogar" pede confirmação na própria linha, como em "Remover membro".
  - Página do card, seção "Do dev":
    - decisões: "o quê — porquê";
    - arquivos: `caminho` (linhas) — porquê;
    - pendências: com ☐ e ☑;
    - sessões: agente · modelo · início · duração · tokens · custo, ou só a duração quando o custo não é compartilhado;
    - marcas: pausa, handoff incompleto, bloqueado por.

    Card sincronizado: "Cancelar" e "Responsável" ficam desabilitados com "disponível quando a descida chegar (plano 2b)". Pergunta `from_device` não tem campo de resposta e mostra o mesmo texto. Com `sync_stopped_at`, aparece "sem sincronização desde <data>".
  - Board:
    - card `em_andamento` com `last_seen` mais velho que `stale_after_min` mostra "Em andamento · sem notícia há 40 min", com ícone ⚠ e texto (não só cor);
    - `live` mostra "● sessão ao vivo";
    - quando `cost_usd` existe, mostra "US$ 1,23".

- [ ] **Step 1: Write the failing tests**:
  - `Device.test.tsx`: mostra o nome; ligar faz `POST /api/device/approve` com o código; código vencido mostra o texto.
  - `Admin.test.tsx`: "lista e revoga dispositivo".
  - `CardPage.test.tsx`: "mostra decisões, arquivos, pendências e sessões tipados, sem JSON cru"; "sem custo mostra só a duração"; "card sincronizado desabilita cancelar e responsável"; "pergunta do dispositivo sem resposta pela web".
  - `Board.test.tsx`: "sem notícia há 40 min com ícone e texto"; "sessão ao vivo"; "custo".
- [ ] **Step 2: Run** `pnpm -C web vitest run src/team` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `pnpm -C web vitest run src/team && (cd web && npx tsc --noEmit -p .)` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): ligar dispositivo, dispositivos no admin e dados do dev no card (NAC-35)`

### Task 8: Cockpit local: Configuração › Time e chave do time nos cards

**Files:**
- Create: `web/src/pages/config/Team.tsx`, `web/src/pages/config/Team.test.tsx`
- Modify:
  - `web/src/pages/Config.tsx` (`NAV` ganha `['time','Time']`, e a seção entra depois de Projetos)
  - `web/src/api/queries.ts` (`useTeam`, chave `['team']`)
  - `web/src/api/useStream.ts` (`KIND_KEYS.team = [['team']]`)
  - `web/src/api/types.ts` (`TeamStatus`, `team_key?` em `CardSummary` e `CardDetail`)
  - `web/src/pages/Board.tsx:77` e `web/src/pages/CardPage.tsx:89-93` (chave do time e selo)
  - e os testes deles

**Interfaces:**
- Consumes: `GET /api/team` e `PUT /api/team/share-cost` da Task 5.
- Seção "Time":
  - Desconectado: "Não conectado. No terminal: `nobre team login <url do servidor do time>`".
  - Conectado: "Conectado como Ana em <url> · último contato há 1 min", a fila ("3 cards esperando envio · 1 com erro") e a lista de projetos ligados (local → time).
  - Revogado: "Dispositivo revogado. Rode `nobre team login` de novo.".
  - Caixa "Compartilhar custo e tokens com o time" (`share_cost`), com a dica "Desligado, o time vê só a duração das sessões."
- Card local com `team_key`: mostra `PRD-3` na fonte mono e um selo "do time". A chave local aparece como `title` (dica ao passar o mouse) no board e ao lado, apagada, na página do card ("PRD-3 · NAC-35").

- [ ] **Step 1: Write the failing tests**:
  - `Team.test.tsx`: os três estados; ligar ou desligar o custo faz `PUT /api/team/share-cost` com `{share:false}`.
  - `Board.test.tsx`: "card do time mostra PRD-3 e o selo".
  - `CardPage.test.tsx`: "mostra a chave do time e a local".
- [ ] **Step 2: Run** `pnpm -C web vitest run src/pages` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `pnpm -C web vitest run && (cd web && npx tsc --noEmit -p .)` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(web): Configuração › Time e chave do time nos cards (NAC-35)`

## Teste ao vivo (depois da Task 8)

1. `make build`. Num terminal: `./nobre-team serve --public-url http://127.0.0.1:7430 --db /tmp/time.db`. Convidar o admin, criar a conta e cadastrar o projeto `github.com/jacubovskib/nobreai-cockpit`.
2. `make update`, que o usuário roda porque reinicia o `nobred`. Depois: `nobre team login http://127.0.0.1:7430`, aprovar na web e `nobre team status`.
3. No repositório: `nobre team link`, responder sim e sim. Na web do time, os cards abertos aparecem com onde parou, sessões e custo.
4. `nobre note "teste"` num card ligado: em até cerca de 10 s, a web do time mostra o novo "onde parei". Parar o `nobre-team`, fazer outra nota (que funciona normalmente), subir o `nobre-team` de novo: a nota chega.
5. Revogar o dispositivo na web: `nobre team status` mostra "revogado".
