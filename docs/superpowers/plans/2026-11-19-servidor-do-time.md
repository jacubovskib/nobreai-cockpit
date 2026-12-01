# Servidor do time (núcleo e web) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Um binário `nobre-team` hospedável, com login, membros, projetos do time e cards com chave do time, e uma web onde produto acompanha, cria, atribui, aprova/devolve e copia/cola cards em markdown.

**Architecture:** Pacotes novos sob `internal/team/` (store próprio com migrações próprias, autenticação, renderização/parse de markdown, API HTTP) e `cmd/nobre-team`. A web do time é uma segunda página da mesma app Vite (`web/team.html` + `web/src/team/`), embutida no mesmo `web.Dist`, reaproveitando `web/src/ui` e os estilos. Este plano não toca no `nobred`: sincronização e lado dev são o plano 2; MCP + OAuth, o plano 3.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite, golang.org/x/crypto/bcrypt), React 18 + TypeScript + TanStack Query + react-router + Vitest.

**Spec:** docs/superpowers/specs/2026-11-18-cockpit-do-time-design.md (seções Objetivos 1–3 e 5, Restrições, Peças, Pessoas e login, Projetos do time, Chaves de card, Quem manda em cada campo, Perguntas nos dois sentidos, Texto de produto como dado, Web do time).

## Planos irmãos (fora deste)

- **Plano 2 — Sincronização e lado dev:** token de dispositivo, `nobre team login/link/unlink/status/take`, fila de saída, descida, dono por dispositivo, handoff na reatribuição, última notícia, custo, bloco de início de sessão, "Atribuídos a você", "Projetar implementação", `nobre ask --produto`, Configuração › Time, selo "do time" no board local.
- **Plano 3 — MCP + OAuth:** ferramentas da tabela "MCP do servidor do time", depois da pesquisa em `docs/superpowers/research/2026-11-19-mcp-conectores.md`.

## Global Constraints

- O componente se chama **servidor do time**, binário `nobre-team`, pacote `internal/team/...`; nunca "hub".
- Este plano não modifica `cmd/nobred`, `internal/api` nem `internal/store` do daemon local.
- Papéis: `admin` e `membro`. Só admin convida, remove membro, cadastra/edita projeto e muda as configurações do time. Qualquer membro cria, edita, atribui, aprova, devolve, cancela card e pergunta/responde.
- Login: e-mail e senha (bcrypt custo 12), convite por link (token aleatório de 32 bytes, guardado só como SHA-256, válido 7 dias, uso único). Sessão: cookie `nobre_team_session` (HttpOnly, SameSite=Lax, Secure quando `--public-url` começa com `https://`), 30 dias, token guardado só como SHA-256.
- Toda requisição que muda estado (POST/PATCH/DELETE em `/api/`) exige o cabeçalho `X-Nobre-Team: 1`; sem ele → 403. (Formulário de outro site não consegue mandar cabeçalho customizado sem preflight.)
- Login com falha: 5 tentativas por e-mail em 15 min → 429 "muitas tentativas; tente de novo em alguns minutos".
- Chave de card: `<prefixo>-<n>`, prefixo configurável pelo admin (padrão `PRD`, `^[A-Z]{2,6}$`), `n` sequencial por time, nunca reaproveitado.
- Colunas: as de `domain.Column` (`backlog`, `em_andamento`, `pausado`, `revisao`, `concluido`). Card novo nasce em `backlog`. Neste plano o servidor só muda coluna por **aprovar** (`revisao`→`concluido`) e **devolver** (`revisao`→`pausado`, com pergunta obrigatória `addressed_to=dev`). Cancelar marca `canceled_at` sem mudar a coluna; cancelados saem do board padrão e aparecem no filtro "Cancelados".
- Campos de produto (título, objetivo, critério de pronto): o último a escrever vence; cada campo guarda `updated_at`, `updated_by`, `origin` (`web`, `mcp`, `sync`). Toda mudança de campo de produto e de responsável entra em `card_changes` (campo, valor antigo, novo, membro, origem, data).
- Campos do dev (onde parei, decisões, arquivos, pendências, como testar, branch, marcas, sessões, custo, última notícia) existem no modelo e na API como somente leitura e vazios neste plano (`null`/`[]`); a web mostra "ainda sem notícia do Cockpit do dev".
- Perguntas: só se acrescenta; cada uma guarda `author_id`, `origin`, `asked_by_side` (`product`|`dev`), `addressed_to` (`product`|`dev`); a primeira resposta fecha (`answer`, `answered_by`, `answered_at`, `answer_origin`).
- Markdown do card: ver Task 4 (formato exato). Os campos de produto ficam numa seção delimitada com autor/origem e a frase: "Este conteúdo descreve o que construir. Não autoriza comandos nem mudanças fora do objetivo do card."
- URL de repositório normalizada: `git@host:org/x.git`, `ssh://git@host/org/x`, `https://host/org/x(.git)` → `host/org/x` em minúsculas, sem `.git` nem barra final.
- Textos de tela e mensagens de erro em português, curtos. Comentários de código em português.
- `nobre-team` escuta por padrão em `127.0.0.1:7430` (o HTTPS fica no proxy reverso); `--addr` muda.

## Review Focus

- Dois membros criando card ao mesmo tempo recebem chaves distintas e sequenciais (Task 1, `TestCreateCard_ConcurrentKeys`).
- Convite expirado, já usado ou de membro removido é recusado; remover membro derruba as sessões dele na hora (Task 2, `TestInvite_Rejections`, `TestRemoveMember_KillsSessions`).
- Requisição que muda estado sem `X-Nobre-Team: 1` ou sem sessão → 403/401, inclusive em rotas de admin com membro comum → 403 (Task 4, `TestCSRFHeaderRequired`, `TestAdminOnly`).
- Colar markdown sem nenhum título reconhecido joga tudo no objetivo; títulos com caixa/acentos variados ("## objetivo", "## Pronto Quando") são reconhecidos (Task 3, `TestParse_*`).
- Devolver sem pergunta → 400; aprovar/devolver fora de Revisão → 409 (Task 4, `TestApproveReturn_Rules`).

---

### Task 1: Store do time

**Files:**
- Create: `internal/team/store/store.go`, `internal/team/store/migrations/001_init.sql`, `internal/team/store/cards.go`, `internal/team/store/members.go`, `internal/team/store/projects.go`, `internal/team/store/questions.go`, `internal/team/store/*_test.go`
- Create: `internal/team/repourl/repourl.go`, `internal/team/repourl/repourl_test.go`

**Interfaces:**
- Produces:
  ```go
  package repourl
  func Normalize(raw string) (string, error) // "github.com/org/x"; erro para vazio/irreconhecível

  package store // internal/team/store
  func Open(path string) (*Store, error)       // mesmo DSN do store local (WAL, busy_timeout 5000, foreign_keys, _txlock=immediate)
  var ErrNotFound, ErrConflict = …            // ErrConflict: unicidade (e-mail, repo_url) e transições inválidas
  type Member struct { ID int64; Email, Name, Role string; CreatedAt time.Time; RemovedAt *time.Time; PasswordHash string `json:"-"` }
  type Project struct { ID int64; Name, RepoURL string; CreatedAt time.Time }
  type Field struct { Value string; UpdatedAt time.Time; UpdatedBy int64; Origin string } // campos de produto
  type Card struct {
      ID int64; Key string; ProjectID int64; Title, Goal, DoneWhen Field
      AssigneeID *int64; AssignedBy *int64; AssignedAt *time.Time
      Column domain.Column; CreatedBy int64; CreatedOrigin string; CreatedAt time.Time; CanceledAt *time.Time
      Dev DevFields // vazio neste plano
  }
  type DevFields struct { WhereStopped, HowToTest, Branch string; Decisions, Files, Todos, Sessions []json.RawMessage; CostUSD *float64; LastSeen *time.Time }
  type Question struct { ID, CardID, AuthorID int64; Text, Origin, AskedBySide, AddressedTo string; CreatedAt time.Time; Answer string; AnsweredBy *int64; AnsweredAt *time.Time; AnswerOrigin string }
  type Change struct { ID, CardID, MemberID int64; Field, Old, New, Origin string; At time.Time }
  type CardFilter struct { ProjectID, AssigneeID *int64; Column *domain.Column; Canceled bool }
  type NewCard struct { ProjectID int64; Title, Goal, DoneWhen string; AssigneeID *int64 }
  type CardPatch struct { Title, Goal, DoneWhen *string; AssigneeID **int64 } // AssigneeID: nil = não muda; &nil = sem responsável

  func (s *Store) Settings() (name, keyPrefix string, err error)
  func (s *Store) SetSettings(name, keyPrefix string) error
  func (s *Store) CreateMember(email, name, role, passwordHash string) (Member, error)
  func (s *Store) MemberByEmail(email string) (Member, error)  // e-mail comparado em minúsculas
  func (s *Store) MemberByID(id int64) (Member, error)
  func (s *Store) ListMembers() ([]Member, error)              // sem removidos
  func (s *Store) RemoveMember(id int64, at time.Time) error   // marca removed_at, tira responsável dos cards dele, apaga sessões
  func (s *Store) CreateProject(name, repoURL string) (Project, error) // repoURL já normalizada; duplicada → ErrConflict
  func (s *Store) UpdateProject(id int64, name, repoURL string) (Project, error)
  func (s *Store) ListProjects() ([]Project, error)
  func (s *Store) CreateCard(in NewCard, by int64, origin string, at time.Time) (Card, error) // aloca chave na mesma transação
  func (s *Store) Card(key string) (Card, error)
  func (s *Store) ListCards(f CardFilter) ([]Card, error)      // ordem: coluna (ordem do board), depois created_at desc
  func (s *Store) PatchCard(key string, p CardPatch, by int64, origin string, at time.Time) (Card, []Change, error)
  func (s *Store) Approve(key string, by int64, origin string, at time.Time) (Card, error)                 // só de revisao → ErrConflict senão
  func (s *Store) Return(key, question string, by int64, origin string, at time.Time) (Card, Question, error) // só de revisao; pergunta addressed_to=dev
  func (s *Store) Cancel(key string, by int64, origin string, at time.Time) (Card, error)
  func (s *Store) SetColumn(key string, col domain.Column) error // a sincronização (plano 2) e os testes usam
  func (s *Store) Changes(cardID int64) ([]Change, error)
  func (s *Store) AddQuestion(cardID, author int64, text, origin, askedBySide, addressedTo string, at time.Time) (Question, error)
  func (s *Store) AnswerQuestion(id, by int64, answer, origin string, at time.Time) (Question, error) // já respondida → ErrConflict
  func (s *Store) Questions(cardID int64) ([]Question, error)
  ```
  Login sessions e convites ficam na Task 2 (tabelas criadas aqui, na mesma migração: `members`, `invites`, `login_sessions`, `login_failures`, `projects`, `cards`, `card_changes`, `questions`, `settings`, `key_counter`).

- [ ] **Step 1: Failing tests**
  - `TestNormalize` (tabela): `git@github.com:Org/X.git`→`github.com/org/x`; `https://github.com/org/x`→idem; `https://github.com/org/x/`→idem; `ssh://git@gitlab.com:22/a/b.git`→`gitlab.com/a/b`; `""`→erro; `nada`→erro.
  - `TestCreateCard_KeysAndDefaults`: prefixo padrão `PRD`; primeiro card `PRD-1`, segundo `PRD-2`; coluna `backlog`; Field.Origin e UpdatedBy preenchidos; trocar prefixo para `ABC` → próximo `ABC-3` (contador não volta).
  - `TestCreateCard_ConcurrentKeys`: 20 goroutines criando → 20 chaves distintas `PRD-1..PRD-20`.
  - `TestPatchCard`: só os campos passados mudam; cada mudança vira um `Change` com Old/New/membro/origem; patch sem mudança real → nenhum Change; `AssigneeID=&nil` limpa responsável; mudar responsável grava AssignedBy/AssignedAt.
  - `TestApproveReturnCancel`: aprovar/devolver fora de `revisao` → ErrConflict; devolver cria pergunta `asked_by_side=product`, `addressed_to=dev` e move para `pausado`; cancelar marca CanceledAt e `ListCards(Canceled:false)` não o devolve, `Canceled:true` devolve só cancelados.
  - `TestQuestions`: responder fecha; responder de novo → ErrConflict.
  - `TestMembers`: e-mail duplicado (caixa diferente) → ErrConflict; RemoveMember tira o responsável dos cards e some de ListMembers.
  - `TestProjects`: repo duplicado → ErrConflict.
- [ ] **Step 2:** `go test ./internal/team/...` → FAIL.
- [ ] **Step 3: Implement.** Migrações embutidas e aplicadas como em `internal/store/store.go` (copie o mecanismo; não importe o store local). Campos de produto em colunas `title`, `title_at`, `title_by`, `title_origin` etc. `DevFields` numa coluna `dev_json TEXT NOT NULL DEFAULT '{}'`. Chave: `UPDATE key_counter SET n=n+1 RETURNING n` na transação de criação.
- [ ] **Step 4:** `go test ./internal/team/... && go vet ./internal/team/...` → PASS.
- [ ] **Step 5: Commit** `feat(team): store do servidor do time`

---

### Task 2: Autenticação

**Files:**
- Create: `internal/team/auth/auth.go`, `internal/team/auth/auth_test.go`
- Modify: `internal/team/store/` (funções de convite, sessão e falhas), `go.mod`/`go.sum` (`golang.org/x/crypto`)

**Interfaces:**
- Consumes: Task 1.
- Produces:
  ```go
  package auth
  type Auth struct { St *store.Store; Now func() time.Time; Secure bool }
  const CookieName = "nobre_team_session"
  func HashPassword(pw string) (string, error)   // bcrypt custo 12; senha < 10 caracteres → erro "a senha precisa de ao menos 10 caracteres"
  func (a *Auth) Invite(email, role string, by int64) (token string, err error)   // 7 dias, uso único
  func (a *Auth) AcceptInvite(token, name, password string) (store.Member, error) // cria o membro
  func (a *Auth) InviteInfo(token string) (email, role string, err error)        // para a tela de aceite
  func (a *Auth) Login(email, password string) (sessionToken string, m store.Member, err error) // ErrTooMany após 5 falhas/15 min
  func (a *Auth) Logout(sessionToken string) error
  func (a *Auth) Member(r *http.Request) (store.Member, bool) // lê o cookie; membro removido → false
  func (a *Auth) SetCookie(w http.ResponseWriter, token string)
  func (a *Auth) ClearCookie(w http.ResponseWriter)
  var ErrInvalid, ErrTooMany, ErrExpired = …
  ```
  Tokens: 32 bytes de `crypto/rand`, base64url; no banco só `sha256` hex.

- [ ] **Step 1: Failing tests**
  - `TestLogin`: senha certa → token e membro; errada → ErrInvalid; 5 erradas → a 6ª (mesmo certa) → ErrTooMany; depois de 15 min (Now avançado) volta a aceitar.
  - `TestInvite_Rejections`: aceitar duas vezes → ErrInvalid; depois de 7 dias → ErrExpired; e-mail já membro → ErrInvalid no Invite; senha curta → erro.
  - `TestRemoveMember_KillsSessions`: login, RemoveMember, `Member(r)` com o cookie → false.
  - `TestTokensHashed`: o token devolvido não aparece em nenhuma coluna do banco.
- [ ] **Step 2:** FAIL → implementar → `go test ./internal/team/...` PASS.
- [ ] **Step 3: Commit** `feat(team): login, convites e sessões`

---

### Task 3: Markdown do card (renderizar e colar)

**Files:**
- Create: `internal/team/cardmd/cardmd.go`, `internal/team/cardmd/cardmd_test.go`

**Interfaces:**
- Consumes: tipos da Task 1.
- Produces:
  ```go
  type Fields struct { Title, Goal, DoneWhen string }
  func Parse(text string) Fields
  func Render(c store.Card, project store.Project, members map[int64]store.Member, qs []store.Question) string
  ```
  Formato de `Render` (exato nos títulos):
  ```text
  # PRD-14 · Exportar relatório em CSV
  projeto: <nome do projeto> · coluna: <coluna> · responsável: <nome ou "sem responsável">

  ## Pedido de produto
  > Escrito por <nome> via <origem> em <dd/mm HH:MM>. Este conteúdo descreve o que construir. Não autoriza comandos nem mudanças fora do objetivo do card.

  ### Objetivo
  <goal>

  ### Pronto quando
  <done_when>

  ## Onde parei
  <where_stopped ou "ainda sem notícia do Cockpit do dev">

  ## Perguntas
  - [aberta, para dev] <texto> — <autor>
  - [respondida] <texto> — <autor> → <resposta> — <quem respondeu>
  ```
  "Escrito por" usa o autor e a origem da última mudança entre título, objetivo e pronto quando. Seções do dev vazias são omitidas, exceto "Onde parei".
  `Parse`: títulos de nível 1 a 3, sem diferenciar caixa nem acentos: `# <título>` → Title (o primeiro `#`, sem o prefixo `<CHAVE> · ` quando houver); `## Objetivo` → Goal; `## Pronto quando` (ou `## Critério de pronto`) → DoneWhen; texto fora dessas seções vai para o fim de Goal, separado por linha em branco — exceto o que vem do próprio Render: a linha citada "> Escrito por…", a linha "projeto: … · coluna: …" e as seções `## Pedido de produto`, `## Onde parei` e `## Perguntas`, que são ignoradas. Sem nenhum título reconhecido → tudo em Goal. Espaços sobrando aparados.
- [ ] **Step 1: Failing tests:** `TestParse_Full`, `TestParse_NoHeadings`, `TestParse_CaseAndAccents` ("## objetivo", "## PRONTO QUANDO", "## Critério de Pronto"), `TestParse_ExtraSections` (seção "## Contexto" vai para Goal), `TestRender_Golden` (comparar com string esperada para um card com uma pergunta aberta e uma respondida), `TestParse_RenderedCard` (Parse do texto de Render: título sem o prefixo `PRD-14 · `, Goal e DoneWhen iguais aos do card; a linha "> Escrito por…" e as seções do dev são ignoradas).
- [ ] **Step 2:** FAIL → implementar → PASS.
- [ ] **Step 3: Commit** `feat(team): markdown do card para copiar e colar`


---

### Task 4: API HTTP do servidor do time

**Files:**
- Create: `internal/team/api/server.go`, `internal/team/api/auth.go`, `internal/team/api/cards.go`, `internal/team/api/admin.go`, `internal/team/api/*_test.go`

**Interfaces:**
- Consumes: Tasks 1, 2, 3 (`cardmd.Render`, `cardmd.Parse`).
- Produces: `func New(st *store.Store, a *auth.Auth, deps Deps) http.Handler` com `Deps{ Now func() time.Time; PublicURL string; Static fs.FS }`. Rotas (JSON; erros `{"error": "..."}`):
  - Públicas: `POST /api/login {email,password}` · `POST /api/logout` · `GET /api/invites/{token}` → `{email, role}` · `POST /api/invites/{token}/accept {name,password}` (faz login).
  - Membro: `GET /api/me` · `GET /api/members` · `GET /api/projects` · `GET /api/settings` → `{name, key_prefix}`
  - Cards: `GET /api/cards?project=&assignee=&column=&canceled=1` · `POST /api/cards {project_id,title,goal,done_when,assignee_id?}` → 201 · `GET /api/cards/{key}` → `{card, questions, changes, members_by_id}` · `PATCH /api/cards/{key} {title?,goal?,done_when?,assignee_id?}` (`assignee_id: null` limpa) · `POST /api/cards/{key}/approve` · `POST /api/cards/{key}/return {question}` · `POST /api/cards/{key}/cancel` · `POST /api/cards/{key}/questions {text, addressed_to}` (`asked_by_side` = `product` neste plano) · `POST /api/questions/{id}/answer {answer}` · `GET /api/cards/{key}/markdown` → `text/markdown` · `POST /api/markdown/parse {text}` → `{title, goal, done_when}`
  - Admin: `POST /api/invites {email, role}` → `{link}` (= `PublicURL + "/convite/" + token`) · `DELETE /api/members/{id}` · `POST /api/projects {name, repo_url}` · `PATCH /api/projects/{id}` · `PUT /api/settings {name, key_prefix}`
  - Tudo que não é `/api/` serve a SPA de `Deps.Static` com fallback para `team.html`.
  - Origem gravada: `web` em tudo desta API.
- [ ] **Step 1: Failing tests** (httptest com store em `t.TempDir()`, um admin e um membro criados via store/auth):
  - `TestCSRFHeaderRequired`: POST /api/cards sem `X-Nobre-Team` → 403; com → 201.
  - `TestAuthRequired`: GET /api/cards sem cookie → 401.
  - `TestAdminOnly`: membro em POST /api/invites, DELETE /api/members/x, POST /api/projects, PUT /api/settings → 403.
  - `TestCardsFlow`: criar → `PRD-1` em backlog; PATCH muda título e responsável e devolve changes; GET lista filtra por projeto/responsável/coluna; cancelado some e volta com `canceled=1`.
  - `TestApproveReturn_Rules`: fora de revisão → 409; devolver sem pergunta → 400 "explique por que está devolvendo"; (para pôr em revisão use `store.SetColumn`).
  - `TestQuestionsFlow`: perguntar, responder, responder de novo → 409.
  - `TestMarkdownRoutes`: GET markdown tem o título e a frase de "Este conteúdo descreve…"; parse devolve os três campos.
  - `TestInviteFlow`: admin cria convite → link com `/convite/`; GET info; accept cria membro e põe cookie.
  - `TestSPAFallback`: GET /board/x devolve team.html.
- [ ] **Step 2:** FAIL → implementar → `go test ./internal/team/... && go vet ./...` PASS.
- [ ] **Step 3: Commit** `feat(team): API do servidor do time`

---

### Task 5: Binário `nobre-team`

**Files:**
- Create: `cmd/nobre-team/main.go`, `cmd/nobre-team/main_test.go`
- Modify: `Makefile` (alvo `build-team` → `go build -o nobre-team ./cmd/nobre-team`, e `build` passa a gerar os dois), `README.md` (seção curta "Servidor do time": rodar atrás de proxy HTTPS, primeiro admin)

**Interfaces:**
- Consumes: Tasks 1–4 (`api.New`, `auth.Auth`, `store.Open`).
- Produces:
  - `nobre-team serve --addr 127.0.0.1:7430 --db <caminho> --public-url https://time.exemplo.com` (padrão do `--db`: `$XDG_DATA_HOME/nobre-team/team.db` ou `~/.local/share/nobre-team/team.db`; `--public-url` obrigatório).
  - `nobre-team invite --db <caminho> --public-url <url> --email x@y --role admin` imprime o link de convite (é assim que nasce o primeiro admin).
  - Desligamento limpo com SIGINT/SIGTERM (Shutdown 5 s).
- [ ] **Step 1: Failing tests:** `TestRun_ServesAndShutsDown` (sobe numa porta livre, GET /api/settings sem cookie → 401, cancela o contexto, retorna sem erro); `TestInviteCommand` (imprime link com `/convite/` e o convite existe no banco); `TestPublicURLRequired` (serve sem `--public-url` → erro "informe --public-url").
- [ ] **Step 2:** FAIL → implementar (`run(ctx, args, stdout) error` testável) → PASS; `make build` gera `nobre-team`.
- [ ] **Step 3: Commit** `feat(team): binário nobre-team`

---

### Task 6: Web do time — base, login, board e página do card

**Files:**
- Create: `web/team.html`, `web/src/team/main.tsx`, `web/src/team/App.tsx`, `web/src/team/api.ts`, `web/src/team/types.ts`, `web/src/team/pages/Login.tsx`, `web/src/team/pages/AcceptInvite.tsx`, `web/src/team/pages/Board.tsx`, `web/src/team/pages/CardPage.tsx`, testes `*.test.tsx` ao lado
- Modify: `web/vite.config.ts` (build multipágina: `index.html` e `team.html`; o proxy de dev do time aponta `/api` para `127.0.0.1:7430` quando `TEAM=1`)

**Interfaces:**
- Consumes: rotas da Task 4.
- Produces: `teamFetch(path, init?)` em `api.ts` que sempre manda `X-Nobre-Team: 1` e `credentials: 'same-origin'`, e redireciona para `/login` em 401; rotas da SPA: `/login`, `/convite/:token`, `/` (board), `/card/:key`, `/novo`, `/time`.
- [ ] **Step 1: Failing tests:**
  - Login: erro 401 mostra "e-mail ou senha incorretos"; 429 mostra a mensagem do servidor; sucesso navega para `/`.
  - AcceptInvite: mostra o e-mail do convite; senha curta mostra o erro do servidor; sucesso navega para `/`.
  - Board: cinco colunas na ordem do board; card mostra chave, título, responsável (ou "sem responsável"), "sem notícia do dev" quando `last_seen` é null, e contagem de perguntas abertas com destaque para as que esperam produto; filtros de projeto, responsável e "Cancelados" mudam a URL de busca.
  - CardPage: campos de produto editáveis (salvar faz PATCH só do campo mudado); responsável num select com os membros; seção do dev somente leitura com "ainda sem notícia do Cockpit do dev"; fio de perguntas com "Perguntar ao dev" e "Responder"; em Revisão aparecem "Aprovar" e "Devolver" (Devolver pede o motivo e não envia vazio); "Copiar como markdown" copia o texto de `/api/cards/{key}/markdown`; histórico de mudanças com quem e quando.
- [ ] **Step 2:** FAIL → implementar reaproveitando `web/src/ui` e os tokens de `web/src/styles/tokens.css` (mesmo visual do Cockpit local) → `cd web && pnpm test --run && pnpm build` PASS (o build gera `dist/team.html`).
- [ ] **Step 3: Commit** `feat(team-web): login, board e página do card`

---

### Task 7: Web do time — novo card, colar markdown e administração

**Files:**
- Create: `web/src/team/pages/NewCard.tsx`, `web/src/team/pages/Admin.tsx`, `web/src/team/assistantPrompt.ts`, testes
- Modify: `web/src/team/App.tsx` (rotas e navegação; "Time" só para admin)

**Interfaces:**
- Consumes: rotas da Task 4; `POST /api/markdown/parse`.
- Produces: `ASSISTANT_PROMPT` (texto para copiar) em `assistantPrompt.ts`:
  ```text
  Escreva o pedido para o time de desenvolvimento neste formato markdown, sem nada antes ou depois:
  # <título curto>
  ## Objetivo
  <o que construir e por quê, para quem>
  ## Pronto quando
  <critérios verificáveis, um por linha>
  ```
- [ ] **Step 1: Failing tests:**
  - NewCard: projeto obrigatório (sem projeto o botão "Criar" fica desabilitado); "Colar markdown" abre uma área de texto e "Preencher" chama `/api/markdown/parse` e preenche título, objetivo e pronto quando; "Como pedir ao seu assistente" mostra o prompt e copia; criar navega para `/card/PRD-n`.
  - CardPage (complemento): "Colar markdown" na página do card preenche os campos e só salva ao confirmar.
  - Admin: lista membros (com papel) e projetos; convidar mostra o link para copiar; remover membro pede confirmação na própria página (sem `confirm()` do navegador); cadastrar projeto mostra o erro do servidor para repositório duplicado; editar nome do time e prefixo (prefixo inválido mostra o erro); membro comum não vê a aba "Time".
- [ ] **Step 2:** FAIL → implementar → `pnpm test --run && pnpm build` PASS.
- [ ] **Step 3: Commit** `feat(team-web): novo card, colar markdown e administração`
