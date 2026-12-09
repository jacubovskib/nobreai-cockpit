# Integração com o Trello, fatia 1: conectar e importar (NAC-170)

> **Para agentes:** SUB-SKILL OBRIGATÓRIA: use superpowers:subagent-driven-development (recomendado) ou superpowers:executing-plans para executar este plano tarefa por tarefa. Os passos usam caixas de seleção (`- [ ]`).

**Objetivo:** ligar um projeto a um quadro do Trello e importar listas e cartões para o Cockpit, com de:para editável de listas e de membros, pré-visualização e tela de configuração.

**Arquitetura:** pacote novo `internal/trello` (cliente HTTP, propostas de de:para, leitura da descrição e plano de importação, tudo puro e testável) mais quatro tabelas novas no `store`, rotas em `internal/api/trello.go`, subcomando `nobre trello` e uma seção do Trello na Configuração. Nada é enviado ao Trello nesta fatia: só leitura.

**Tecnologia:** Go (stdlib `net/http`, SQLite via `internal/store`), React/TypeScript com Vitest.

**Spec:** `docs/superpowers/specs/2026-12-09-integracao-trello-design.md`

## Restrições globais

- Pacote independente do Jira; o NAC-54 continua pausado e não entra.
- Credencial só por `Deps.Secrets`, chave `platform:<id>` (`platformKey`), lida como JSON `platform.Cred{Token, Key}`.
- O token e a chave nunca aparecem em resposta, stream, log, `config_log`, banco, mensagem de erro nem URL registrada. O erro do `net/http` cita a URL com `key=` e `token=`: nunca é devolvido nem embrulhado.
- Chamadas ao Trello usam `api.PlatformHTTPClient()` (sem redirecionamento) e tempo limite de 10 s por chamada.
- Migração nova é a **037** (a última no `main` é a 036; conferir `git worktree list` antes de numerar).
- Windows: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` e `go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team` limpos.
- Textos de interface, mensagens, comentários de teste e docs em português.
- Um projeto liga a um quadro; um quadro liga a um projeto.
- Só cartões abertos de listas abertas e mapeadas são importados. Nada é apagado.
- Lista sem destino fica "pendente" e seus cartões não entram.
- Remapear listas não move cards já ligados.
- Importar nunca cria card do tipo épico, e a etiqueta `Épico: …` não é interpretada.
- Ao terminar a importação, o vínculo fica com `send_enabled = false` e `dry_run = true`.
- Tipo e prioridade na volta vêm de etiquetas `Tipo: <valor>` e `Prioridade: <valor>`; valor inválido é ignorado com aviso.

## Foco da revisão

1. **Token em erro ou log:** Trello respondendo 500, 401, 429 e rede caída; nada devolvido ou logado contém o token ou a chave.
2. **Importar duas vezes** (ou dois cliques ao mesmo tempo): nenhum card duplicado.
3. **Trocar de quadro** num projeto já ligado: mapas antigos somem, cards já importados continuam e deixam de ter vínculo de lista.
4. **Dados estranhos do Trello:** nome vazio ou enorme, descrição sem os blocos, data inválida, etiqueta sem nome, emojis e acentos nos nomes das listas.
5. **Conta sem acesso:** token removido do chaveiro, conta não atribuída ao projeto e quadro sem listas dão mensagem clara em português, nunca pânico ou 500 genérico.

---

## Mapa de arquivos

| Arquivo | Responsabilidade |
|---|---|
| `internal/store/migrations/037_trello.sql` | Tabelas `trello_boards`, `trello_lists`, `trello_members`, `trello_cards` |
| `internal/domain/trello.go` | Tipos e constantes do vínculo |
| `internal/store/trello.go` | Persistência do vínculo, dos mapas e da importação em transação |
| `internal/trello/client.go` | Cliente da API do Trello (somente leitura) |
| `internal/trello/trellotest/server.go` | Trello simulado para os testes |
| `internal/trello/propose.go` | Proposta de de:para de listas e de membros |
| `internal/trello/describe.go` | `ParseDescription` |
| `internal/trello/plan.go` | `BuildPlan`: cartões do Trello para cards planejados |
| `internal/api/trello.go` | Rotas do projeto e do quadro |
| `cmd/nobre/trello.go` | `nobre trello status` e `nobre trello map` |
| `web/src/pages/config/TrelloSettings.tsx` | Seção do Trello na Configuração |
| `docs/manual.md`, `CHANGELOG.md` | Texto para o usuário |

---

### Tarefa 1: Tabelas e persistência do vínculo

**Arquivos:**
- Criar: `internal/store/migrations/037_trello.sql`, `internal/domain/trello.go`, `internal/store/trello.go`
- Teste: `internal/store/trello_test.go` (usar `newTestStore` de `cards_test.go`)

**Interfaces:**
- Produz (`internal/domain/trello.go`):
  - `type ConflictRule string` com `ConflictCockpit = "cockpit"`, `ConflictTrello = "trello"`, `ConflictRecent = "recent"` e `func ValidConflictRule(r ConflictRule) bool`.
  - `type TrelloBoard struct{ ProjectID, AccountID int64; BoardID, BoardName string; SendEnabled, DryRun bool; Conflict, ConflictColumn, ConflictText, ConflictPeople ConflictRule; ImportedAt *time.Time; CreatedAt time.Time }`. Os três grupos vazios significam "usar `Conflict`".
  - `type TrelloList struct{ ProjectID int64; ListID, Name string; Column *Column; Primary, Closed bool }` (`Column == nil` = pendente).
  - `type TrelloMember struct{ ProjectID int64; MemberID, Username, FullName, Assignee string }`.
- Produz (`internal/store/trello.go`):
  - `(s *Store) ConnectTrelloBoard(b domain.TrelloBoard, lists []domain.TrelloList, members []domain.TrelloMember) error`: numa transação, apaga o vínculo, as listas, os membros e os `trello_cards` do projeto (os cards ficam) e grava os novos. Padrões: `send_enabled=0`, `dry_run=1`, `conflict='cockpit'`.
  - `(s *Store) GetTrelloBoard(projectID int64) (domain.TrelloBoard, error)`, com a mesma convenção de "não encontrado" de `GetPlatformAccount`.
  - `(s *Store) ListTrelloLists(projectID int64) ([]domain.TrelloList, error)` e `ListTrelloMembers(projectID int64) ([]domain.TrelloMember, error)`, na ordem de gravação.
  - `(s *Store) SaveTrelloMaps(projectID int64, lists []domain.TrelloList, members []domain.TrelloMember, c domain.TrelloBoard) error`: grava só coluna e principal das listas, só o responsável dos membros e só as quatro regras de conflito. Rejeita com erro: coluna inválida, mais de uma principal na mesma coluna, principal sem coluna, regra inválida.
  - `(s *Store) SyncTrelloLists(projectID int64, lists []domain.TrelloList, members []domain.TrelloMember) error`: atualiza nome e `closed`, acrescenta listas e membros novos como pendentes e preserva o mapa existente. Não apaga o que sumiu do Trello.
  - `(s *Store) ImportTrelloCards(projectID int64, items []ImportItem) (created int, err error)` com `type ImportItem struct{ Card domain.Card; TrelloCardID, ListID, ShortLink, Snapshot string }`. Uma transação, usando `createCardTx`; cartão cujo `TrelloCardID` já existe é pulado, sem erro. Em seguida marca `imported_at`, `send_enabled=0` e `dry_run=1`.
  - `(s *Store) TrelloLinkedCards(projectID int64) (map[string]int64, error)`: id do cartão no Trello → id do card.
  - `(s *Store) DisconnectTrelloBoard(projectID int64) error`: apaga vínculo, listas, membros e `trello_cards`; os cards ficam.

Esquema da migração (colunas e restrições):
- `trello_boards(project_id PK → projects ON DELETE CASCADE, account_id → platform_accounts, board_id, board_name, send_enabled INT 0, dry_run INT 1, conflict_default/conflict_column/conflict_text/conflict_people TEXT, imported_at, created_at)`, `UNIQUE(board_id)`.
- `trello_lists(project_id, list_id, name, col TEXT NULL, is_primary INT, closed INT, PRIMARY KEY(project_id, list_id))`.
- `trello_members(project_id, member_id, username, full_name, assignee TEXT '', PRIMARY KEY(project_id, member_id))`.
- `trello_cards(card_id INT PK → cards ON DELETE CASCADE, project_id, trello_card_id TEXT UNIQUE, list_id, short_link, snapshot TEXT, synced_at)`.

- [ ] **Passo 1: testes que falham** em `trello_test.go`: `TestConnectTrelloBoardGravaPadroes` (ensaio ligado, envio desligado, conflito `cockpit`); `TestConnectTrelloBoardTrocaDeQuadroLimpaMapasEMantemCards`; `TestSaveTrelloMapsRejeitaDuasPrincipaisNaMesmaColuna`; `TestSaveTrelloMapsRejeitaPrincipalSemColuna`; `TestSyncTrelloListsPreservaMapaEAcrescentaPendentes`; `TestImportTrelloCardsEhIdempotente` (duas chamadas, `created` 2 e depois 0, um só card por `TrelloCardID`); `TestImportTrelloCardsDesfazTudoSeUmFalha`; `TestDisconnectTrelloBoardMantemOsCards`.
- [ ] **Passo 2:** `go test ./internal/store -run Trello` e conferir a falha ("undefined").
- [ ] **Passo 3:** implementar migração, tipos e funções acima.
- [ ] **Passo 4:** `go test ./internal/store` verde, incluindo o teste que confere a numeração das migrações.
- [ ] **Passo 5:** commit `feat(store): vínculo do projeto com o quadro do Trello (NAC-170)`.

---

### Tarefa 2: Cliente do Trello e Trello simulado

**Arquivos:**
- Criar: `internal/trello/client.go`, `internal/trello/trellotest/server.go`
- Teste: `internal/trello/client_test.go`

**Interfaces:**
- Consome: `platform.Cred`.
- Produz (`package trello`):
  - `type Client struct{ HTTP *http.Client; Base string; Cred platform.Cred }` e `func NewClient(h *http.Client, base string, c platform.Cred) *Client` (`base` vazio usa `https://api.trello.com`).
  - Tipos `Board{ID, Name string}`, `List{ID, Name string; Closed bool}`, `Member{ID, Username, FullName string}`, `Card{ID, Name, Desc, ListID, ShortLink, Due string; MemberIDs []string; Labels []Label; LastActivity string}` e `Label{Name, Color string}`.
  - `(c *Client) Boards(ctx) ([]Board, error)`: `GET /1/members/me/boards?filter=open&fields=id,name`.
  - `(c *Client) Lists(ctx, boardID string) ([]List, error)`: `GET /1/boards/{id}/lists?filter=all&fields=id,name,closed`.
  - `(c *Client) Members(ctx, boardID string) ([]Member, error)`: `GET /1/boards/{id}/members?fields=id,username,fullName`.
  - `(c *Client) Cards(ctx, boardID string) ([]Card, error)`: `GET /1/boards/{id}/cards?filter=open&fields=id,name,desc,idList,shortLink,due,idMembers,labels,dateLastActivity`.
  - Erros fixos: `ErrUnauthorized` ("token recusado pelo Trello"), `ErrNotFound` ("quadro não encontrado no Trello"), `ErrRateLimited` ("o Trello pediu para esperar; tente de novo em instantes") e, para outros códigos, `"o Trello respondeu <código>"`. Falha de rede ou corpo ilegível: "não consegui falar com o Trello".
- Produz (`package trellotest`): `New(t *testing.T, f Fixture) *Server` com `Server.URL`, `Fixture{Boards []trello.Board; Lists map[string][]trello.List; Members map[string][]trello.Member; Cards map[string][]trello.Card; Fail map[string]int}` (`Fail` força um código por caminho, ex. `"/1/boards/b1/cards": 429`). Exige `key` e `token` iguais aos do fixture e responde 401 se faltarem. Guarda os caminhos chamados (sem a query) em `Server.Calls()`.

- [ ] **Passo 1: testes que falham** em `client_test.go`: `TestListsCardsMembersBoardsDecodificam`; `TestCardsPedeSoAbertosEOsCamposMinimos` (a query tem `filter=open` e exatamente os campos acima); `TestErroNaoCitaTokenNemChave` (para 401, 404, 429, 500 e servidor fechado, `err.Error()` não contém o token nem a chave nem `key=`); `TestNaoSegueRedirecionamento` (3xx vira "o Trello respondeu 302" e o destino não é chamado); `TestRespeitaContextoCancelado`.
- [ ] **Passo 2:** `go test ./internal/trello/...` e conferir a falha.
- [ ] **Passo 3:** implementar. Montar a URL com `url.Values`, limitar o corpo a 4 MiB com `io.LimitReader`, nunca devolver o erro do `net/http`.
- [ ] **Passo 4:** `go test ./internal/trello/...` verde.
- [ ] **Passo 5:** commit `feat(trello): cliente de leitura e Trello simulado (NAC-170)`.

---

### Tarefa 3: Propostas de de:para e leitura da descrição

**Arquivos:**
- Criar: `internal/trello/propose.go`, `internal/trello/describe.go`
- Teste: `internal/trello/propose_test.go`, `internal/trello/describe_test.go`

**Interfaces:**
- Consome: `domain.Column`, `domain.TrelloList`, `domain.TrelloMember`.
- Produz:
  - `func ProposeColumn(listName string) (domain.Column, bool)`: normaliza (minúsculas, sem acentos, sem pontuação nas pontas). Tabela: Backlog = backlog, a fazer, to do, todo, ideias, icebox; Em andamento = doing, fazendo, em andamento, in progress, wip, desenvolvimento; Pausado = pausado, bloqueado, blocked, on hold, aguardando, waiting; Revisão = review, revisao, em revisao, in review, testing, teste, qa, homologacao; Concluído = done, feito, concluido, pronto, finalizado, complete, completed. Fora da tabela devolve `false`.
  - `func ProposeLists(lists []domain.TrelloList) []domain.TrelloList`: preenche `Column` pela tabela (listas fechadas ficam pendentes) e marca como principal a primeira lista da ordem do quadro de cada coluna.
  - `func ProposeMembers(members []domain.TrelloMember, assignees []string) []domain.TrelloMember`: casa o `Assignee` quando o nome completo ou o usuário normalizado é igual a um responsável já usado nos cards; sem casamento, deixa vazio.
  - `func ParseDescription(desc string) (goal, doneWhen string)`: reconhece os blocos `**Objetivo**` e `**Pronto quando**` (títulos sem diferenciar maiúsculas) e remove a última linha de rodapé `— NAC-<n>`. Sem nenhum bloco, o texto todo (sem rodapé, com espaços das pontas cortados) vira `goal`.

- [ ] **Passo 1: testes que falham.** `TestProposeColumnTabela` (uma tabela com todas as variantes acima, em português e inglês, com maiúsculas e acentos, e `"Sprint 12"` devolvendo `false`); `TestProposeListsUmaPrincipalPorColuna` (duas listas "Backlog" e "A fazer" em sequência: só a primeira é principal; lista fechada fica pendente); `TestProposeMembersCasaPorNomeOuUsuario`; `TestParseDescriptionComBlocos`; `TestParseDescriptionSemBlocosVaiParaObjetivo`; `TestParseDescriptionVazia` (devolve duas strings vazias); `TestParseDescriptionTiraRodape`.
- [ ] **Passo 2:** `go test ./internal/trello -run 'Propose|Parse'` e conferir a falha.
- [ ] **Passo 3:** implementar. Normalização com `golang.org/x/text/unicode/norm` se já estiver no `go.mod`; senão, uma tabela de acentos própria, sem nova dependência.
- [ ] **Passo 4:** testes verdes.
- [ ] **Passo 5:** commit `feat(trello): propostas de de:para e leitura da descrição (NAC-170)`.

---

### Tarefa 4: Plano de importação

**Arquivos:**
- Criar: `internal/trello/plan.go`
- Teste: `internal/trello/plan_test.go`

**Interfaces:**
- Consome: `Card`, `domain.TrelloList`, `domain.TrelloMember`, `ParseDescription`; as funções de validação de tipo e prioridade de `internal/domain/types.go`.
- Produz:
  - `type PlanInput struct{ Cards []Card; Lists []domain.TrelloList; Members []domain.TrelloMember; Linked map[string]int64 }`.
  - `type PlannedCard struct{ TrelloCardID, ListID, ShortLink, Title, Goal, DoneWhen, DueAt, Assignee string; Column domain.Column; Type domain.CardType; Priority domain.Priority; Labels []string; Warnings []string }`.
  - `type Skip struct{ TrelloCardID, Title, Reason string }` com motivos fixos `"já ligado"`, `"lista sem destino"`, `"lista fechada"` e `"lista desconhecida"`.
  - `type Plan struct{ Cards []PlannedCard; Skipped []Skip; ByColumn map[domain.Column]int }`.
  - `func BuildPlan(in PlanInput) Plan`: função pura. Regras:
    - `Title` = nome sem espaços nas pontas; se vazio, `"(sem título)"`; cortado em 200 runas.
    - `Goal` e `DoneWhen` vêm de `ParseDescription`.
    - `DueAt` = data `AAAA-MM-DD` (em UTC) do `Due` RFC3339; inválido ou vazio vira `""` com aviso.
    - `Assignee` = responsável do primeiro membro do cartão que tenha responsável no de:para.
    - Etiquetas: `Tipo: X` e `Prioridade: X` definem tipo e prioridade (valor inválido, e `Tipo: Épico`, são ignorados com aviso); `Épico: …` é descartada; as demais viram etiqueta livre pelo nome, ou pela cor quando o nome é vazio; sem repetidas.
    - Coluna = coluna da lista do cartão.
    - A ordem dos cards segue a ordem de `Cards`.

- [ ] **Passo 1: testes que falham:** `TestBuildPlanMapeiaCamposBasicos`; `TestBuildPlanPulaListaSemDestinoFechadaEDesconhecida`; `TestBuildPlanPulaJaLigado`; `TestBuildPlanEtiquetasTipoPrioridadeELivres` (inclui `Tipo: Épico` ignorado com aviso, `Épico: X` descartada, etiqueta sem nome pela cor, `Prioridade: Urgentíssima` com aviso); `TestBuildPlanTituloVazioEEnorme`; `TestBuildPlanDataInvalidaGeraAviso`; `TestBuildPlanResponsavelPeloPrimeiroMembroMapeado`; `TestBuildPlanQuadroVazio` (plano vazio, sem pânico).
- [ ] **Passo 2:** `go test ./internal/trello -run BuildPlan` e conferir a falha.
- [ ] **Passo 3:** implementar `BuildPlan`.
- [ ] **Passo 4:** `go test ./internal/trello/...` verde.
- [ ] **Passo 5:** commit `feat(trello): plano de importação puro (NAC-170)`.

---

### Tarefa 5: Rotas da API

**Arquivos:**
- Criar: `internal/api/trello.go`
- Modificar: `internal/api/server.go` (registrar `s.trelloRoutes(mux)` junto de `platformRoutes`), `internal/store/platform.go` (nova função abaixo)
- Teste: `internal/api/trello_test.go` (seguir `platform_accounts_test.go`; apontar o cliente para o `trellotest.Server` por um campo novo em `Deps`, `TrelloBase string`, vazio em produção)

**Interfaces:**
- Consome: Tarefas 1 a 4; `s.deps.Secrets.Get(platformKey(id), secrets.Kind(acc.Storage))`; `withSecrets`.
- Produz:
  - `(s *Store) PlatformAccountAllowed(accountID, projectID int64) (bool, error)`: verdadeiro se a conta está atribuída ao projeto ou à empresa dele (ou do projeto-pai, como os demais lugares que herdam).
  - Rotas, todas dentro de `withSecrets`:
    - `GET /api/platform-accounts/{id}/trello/boards`: `[{id, name}]` dos quadros abertos da conta.
    - `GET /api/projects/{id}/trello`: estado (`{connected, board, lists, members, linked}`; sem vínculo, `connected:false`).
    - `PUT /api/projects/{id}/trello` com `{account_id, board_id}`: confere conta do Trello atribuída ao projeto, lê listas e membros, aplica `ProposeLists` e `ProposeMembers` (com os responsáveis já usados nos cards do projeto) e chama `ConnectTrelloBoard`. Devolve o estado.
    - `PUT /api/projects/{id}/trello/map` com `{lists:[{list_id,column,primary}], members:[{member_id,assignee}], conflict:{default,column,text,people}}`: chama `SaveTrelloMaps`; 400 com a mensagem do erro de validação.
    - `POST /api/projects/{id}/trello/preview`: relê listas, membros e cartões (`SyncTrelloLists` antes) e devolve o `Plan`.
    - `POST /api/projects/{id}/trello/import`: igual ao preview e depois `ImportTrelloCards`. Devolve `{created, skipped}`. Um mutex por projeto impede duas importações ao mesmo tempo (a segunda espera e então encontra tudo já ligado).
    - `DELETE /api/projects/{id}/trello`: `DisconnectTrelloBoard`.
  - Mensagens fixas em português: conta não atribuída ao projeto, conta não é do Trello, projeto sem vínculo, token indisponível no chaveiro (`msgKeyringGet`), quadro sem listas. Erros do cliente (`ErrUnauthorized`, `ErrNotFound`, `ErrRateLimited`) viram 502 com o texto do próprio erro. Nunca o texto cru de erro de rede.
  - Cada conexão, mapa, importação e desconexão grava uma linha no `config_log` com ids e contagens, sem credenciais (seguir `platformLogData`).

- [ ] **Passo 1: testes que falham:** `TestTrelloBoardsListaQuadrosDaConta`; `TestConectarExigeContaAtribuidaAoProjeto`; `TestConectarRejeitaContaDoGitHub`; `TestConectarPropoeMapaDeListasEMembros`; `TestConectarOutroQuadroLimpaMapas`; `TestMapaRejeitaDuasPrincipais` (400); `TestPreviewNaoCriaCards`; `TestImportarCriaCardsNasColunasMapeadas`; `TestImportarDuasVezesNaoDuplica`; `TestImportarEmParaleloNaoDuplica` (duas goroutines); `TestImportarListaSemDestinoFicaDeFora`; `TestErrosNaoVazamTokenNemChave` (Trello com 401, 429 e 500, e chaveiro sem o segredo: nenhum corpo de resposta, linha de log do daemon nem linha do `config_log` contém o token); `TestSemAreaSeguraResponde503`; `TestDesconectarMantemCards`.
- [ ] **Passo 2:** `go test ./internal/api -run Trello` e conferir a falha.
- [ ] **Passo 3:** implementar as rotas e `PlatformAccountAllowed`.
- [ ] **Passo 4:** `go test ./internal/api ./internal/store ./internal/trello/...` verde.
- [ ] **Passo 5:** commit `feat(api): conectar, mapear e importar o quadro do Trello (NAC-170)`.

---

### Tarefa 6: Subcomando `nobre trello`

**Arquivos:**
- Criar: `cmd/nobre/trello.go`
- Modificar: `cmd/nobre/main.go` (novo `case "trello"` ao lado de `case "conhecimento"`), `internal/client/` (métodos novos), texto de ajuda em `main.go`
- Teste: `cmd/nobre/trello_test.go` (seguir `conhecimento` e `team_test.go`)

**Interfaces:**
- Consome: rotas da Tarefa 5 por `client.Do`.
- Produz:
  - `nobre trello status [--projeto <id|nome>]`: quadro, conta, quantas listas mapeadas e pendentes, quantos cards ligados, envio e ensaio.
  - `nobre trello map [--projeto <id|nome>]`: tabela de listas (coluna, principal) e de membros (responsável).
  - `nobre trello map --lista <nome> --coluna <coluna|-> [--principal]` e `nobre trello map --membro <usuário> --responsavel "<nome>"`: ajusta um item pelo mesmo `PUT .../map` e mostra a tabela.
  - Sem `--projeto`, usa o projeto do card desta sessão, como os outros comandos que dependem do card. Sem vínculo: "Este projeto ainda não está ligado a um quadro do Trello. Ligue pela tela, em Configuração."
  - Métodos do cliente: `TrelloState(ctx, projectID)` e `TrelloSaveMap(ctx, projectID, body)`.

- [ ] **Passo 1: testes que falham:** `TestTrelloStatusSemVinculo`; `TestTrelloStatusMostraContagens`; `TestTrelloMapMostraTabelas`; `TestTrelloMapAjustaLista`; `TestTrelloMapColunaInvalidaMostraErroDoServidor`; `TestTrelloSemSubcomandoMostraUso`.
- [ ] **Passo 2:** `go test ./cmd/nobre -run Trello` e conferir a falha.
- [ ] **Passo 3:** implementar.
- [ ] **Passo 4:** `go test ./cmd/nobre ./internal/client` verde.
- [ ] **Passo 5:** commit `feat(cli): nobre trello status e map (NAC-170)`.

---

### Tarefa 7: Seção do Trello na Configuração

**Arquivos:**
- Criar: `web/src/pages/config/TrelloSettings.tsx`, `web/src/pages/config/TrelloSettings.test.tsx`
- Modificar: `web/src/pages/Config.tsx` (nova `<Section id="trello" title="Trello" …>`), `web/src/api/queries.ts` e `web/src/api/types.ts` (tipos e hooks das rotas)
- Teste: Vitest, no estilo de `PlatformAccounts.test.tsx`

**Interfaces:**
- Consome: rotas da Tarefa 5 (hooks `useTrelloState(projectId)`, `useTrelloBoards(accountId)` e mutações `connect`, `saveMap`, `preview`, `importCards`, `disconnect`, com invalidação do estado).
- Produz: `TrelloSettings` com:
  - seletor de projeto;
  - sem vínculo: seletor de conta do Trello (só as atribuídas ao projeto; sem nenhuma, texto levando à tela de Contas) e de quadro, e botão "Conectar";
  - com vínculo: tabela de listas (coluna em seletor com "Sem destino", botão de principal por coluna), tabela de membros (campo de responsável), quatro seletores de conflito (padrão do projeto, Coluna, Texto, Pessoas e prazo) com as opções "Cockpit", "Trello" e "O mais recente" e a linha "A prioridade só passa a valer quando o Trello for lido de volta (fatia 3)", botões "Salvar mapa", "Pré-visualizar", "Importar" (só depois da pré-visualização), "Desconectar" (com confirmação, `ConfirmRemove`);
  - a pré-visualização mostra contagens por coluna, os motivos de cartões pulados e os avisos;
  - interruptores "Envio ao Trello" (desligado) e "Ensaio" (ligado), desabilitados, com o texto "Chega na próxima fatia".

- [ ] **Passo 1: testes que falham:** `mostra a conta e o quadro para conectar`; `sem conta atribuída explica e leva para Contas`; `mostra a proposta de de:para e salva o mapa`; `não deixa duas principais na mesma coluna` (o botão da segunda troca a primeira); `importar só habilita depois de pré-visualizar`; `pré-visualização mostra contagens, pulados e avisos`; `mostra o erro do servidor em português`; `desconectar pede confirmação`.
- [ ] **Passo 2:** `cd web && npx vitest run TrelloSettings` e conferir a falha.
- [ ] **Passo 3:** implementar o componente e montar na `Config`.
- [ ] **Passo 4:** `cd web && npx vitest run` e `npx tsc --noEmit` verdes.
- [ ] **Passo 5:** commit `feat(web): conectar e importar o quadro do Trello (NAC-170)`.

---

### Tarefa 8: Documentação e conferência final

**Arquivos:**
- Modificar: `docs/manual.md` (seção "Trello": conectar, de:para, importar, o que a fatia 1 não faz), `CHANGELOG.md` (entrada em "Não lançado"), `README.md` (linha de "Próximos passos")

- [ ] **Passo 1:** escrever os textos em português. O manual diz que a fatia 1 só lê o Trello, que nada é enviado ainda e que o token fica no chaveiro.
- [ ] **Passo 2:** rodar `go test ./...`, `cd web && npx vitest run`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` e `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team`. Tudo verde.
- [ ] **Passo 3:** `git grep -n -i -E 'token=|key=' -- ':!*_test.go' internal/trello internal/api/trello.go` não pode mostrar log nem mensagem com credencial.
- [ ] **Passo 4:** commit `docs: Trello, fatia 1 (NAC-170)`.
- [ ] **Passo 5:** `nobre note` com o estado e `nobre test` com o roteiro: conectar uma conta de teste a um quadro de teste, conferir o de:para proposto, pré-visualizar, importar, importar de novo (nada novo) e desconectar.

---

## Revisão do plano contra a spec

- **Conectar com conta atribuída, escolher o quadro, de:para de listas e de membros, proposta por nome, pré-visualização, importar, ensaio por padrão:** Tarefas 1, 3, 4, 5 e 7.
- **Uma lista principal por coluna, pendentes, remapear sem mover:** Tarefas 1 (`SaveTrelloMaps`, `SyncTrelloLists`) e 3.
- **Etiquetas `Tipo:` e `Prioridade:`, `Épico:` ignorada, descrição lida pelo modelo:** Tarefas 3 e 4.
- **Interruptores persistidos e conflito guardado:** Tarefa 1; exibidos na Tarefa 7.
- **`nobre trello status` e `map`:** Tarefa 6. `sync` e "Sincronizar agora" ficam para a fatia 3, como a spec diz.
- **Fora desta fatia (de propósito):** envio ao Trello, modelo de descrição de saída (`RenderDescription`), foto por campo, scheduler, histórico de valores perdidos.
- **Privacidade e segredo:** restrições globais, Foco da revisão 1 e testes das Tarefas 2 e 5.
