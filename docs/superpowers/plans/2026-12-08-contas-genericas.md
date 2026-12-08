# Tela de Contas por conta, com provider e área segura (NAC-166): plano de implementação

> **Para agentes:** sub-skill obrigatória: use superpowers:subagent-driven-development (recomendada) ou superpowers:executing-plans para executar este plano tarefa por tarefa. Os passos usam caixas (`- [ ]`) para acompanhar.

**Objetivo:** uma tela "Contas" na Configuração. Ela mostra cada conta do Claude com o uso e as atribuições, atribui contas a empresas e projetos, e cadastra com segurança contas do GitHub e do Trello.

**Arquitetura:**
- **Claude:** o armazenamento atual fica como está (cadastro em KV, `companies.claude_accounts`, `Registry.Projects`). Entra uma rota que muda as atribuições numa transação.
- **Plataformas:** tabelas novas (migração 035). O segredo fica no chaveiro do sistema, ou num arquivo 0600 com aviso; um pacote `internal/secrets` cuida disso. A validação fica num pacote `internal/platform`.
- **Tela:** uma página React nova substitui a seção "Contas do Claude".

**Tecnologia:** Go (net/http, SQLite, `github.com/zalando/go-keyring`), React + TS + TanStack Query, Vitest.

**Spec:** `docs/superpowers/specs/2026-12-08-contas-genericas-design.md`

## Restrições globais

- **O token nunca aparece** em resposta da API, evento do stream, log do daemon, Histórico de configuração (`config_log`), arquivo SQLite ou mensagem de erro.
- **Testes sem rede real.** Tokens falsos (`ghp_FAKE…`, `trello-FAKE…`) e servidores `httptest`. Nunca chamar api.github.com nem api.trello.com.
- **Chaveiro nos testes:** `keyring.MockInit()` ou `MockInitWithError(...)`. Nenhum teste toca o chaveiro real.
- **Migração `035_platform_accounts.sql`.** O teste de `user_version` em `internal/store/store_test.go` passa a esperar 35.
- **Nome do chaveiro:** serviço `nobreai-cockpit`, usuário `platform:<id>`. O valor é um JSON `{"token":"…","key":"…"}`, com `key` só no Trello.
- **Arquivo do segredo:** `filepath.Join(paths.ConfigDir("secrets"), "platform-<id>.json")` (`ConfigDir` recebe um nome só), arquivo 0600 e pasta 0700. No Windows não se confere o 0o077.
- **Valores do campo `storage`:** `keychain` ou `file`.
- **Providers de plataforma:** `github` e `trello`.
- **Textos em pt-BR:**
  - leitura ausente ou vencida aparece como "sem leitura", nunca 0%;
  - o aviso de arquivo diz "arquivo protegido (chaveiro indisponível)".
- **Portabilidade.** Antes de cada commit que toca Go:
  - `GOOS=windows GOARCH=amd64 go vet ./...`;
  - `go test ./...` no pacote mexido.

  No fim, rodar também `NOBRE_TEST_FAKEAGENT=1 go test ./internal/api/`.
- **O % de aviso do plano (`plan_warn_pct`) continua em Limites.** Só `account_switch_pct` muda para a tela de Contas.

## Riscos a revisar

Casos que a spec implica e que nenhum teste das tarefas cobria. Cada um ganhou um teste na tarefa dona:

1. **Erro de validação do Trello com o token na URL.** O `url.Error` do Go cita a URL inteira. O erro devolvido não pode conter o token nem a chave (Tarefa 2).
2. **Remover uma conta cujo segredo já sumiu do chaveiro.** `ErrNotFound` não impede a remoção; qualquer outro erro dá 500 e mantém a linha (Tarefa 4).
3. **Atribuir o Claude a uma empresa que não permite o Claude.** Dá 400 e nada muda, nem as outras empresas nem as ligações de projeto (Tarefa 5).
4. **Nome repetido no mesmo provider.** Dá 409, sem gravar segredo órfão no chaveiro (Tarefa 4).
5. **Leitura vencida (`expired: true`).** O cartão mostra "sem leitura", e não o percentual antigo (Tarefa 6).

---

### Tarefa 1: `internal/secrets`, onde o segredo fica

**Arquivos:**
- Criar: `internal/secrets/secrets.go`, `internal/secrets/secrets_test.go`
- Modificar: `go.mod`, `go.sum` (`go get github.com/zalando/go-keyring`)

**Interfaces:**
- Produz:
  ```go
  type Kind string // "keychain" | "file"
  const KindKeychain Kind = "keychain"; KindFile Kind = "file"
  var ErrNotFound = errors.New("segredo não encontrado")
  type Store interface {
      Put(key, value string) (Kind, error)       // tenta o chaveiro; "indisponível" cai para arquivo
      Get(key string, kind Kind) (string, error) // ErrNotFound se não houver
      Delete(key string, kind Kind) error        // ErrNotFound se não houver
  }
  func New(fileDir string) Store // chaveiro (serviço "nobreai-cockpit") com arquivo em fileDir/<key>.json
  ```
- `unavailable(err error) bool`: verdadeiro só para "não existe chaveiro". No Linux, isso é o erro D-Bus `org.freedesktop.DBus.Error.ServiceUnknown` ou a falta de sessão D-Bus (`DBUS_SESSION_BUS_ADDRESS` vazio, ou erro ao abrir o barramento). Qualquer outro erro, como chaveiro bloqueado ou acesso negado, volta como erro e **não** cai para arquivo.
- O nome do arquivo vem da chave com `:` trocado por `-`: `platform:7` vira `platform-7.json`.

- [ ] **Passo 1: testes que falham** em `secrets_test.go`:
  - `TestPutUsaChaveiro`: com `keyring.MockInit()`, `Put("platform:1", "v")` devolve `KindKeychain`; `Get("platform:1", KindKeychain)` devolve `"v"`; nenhum arquivo é criado em `fileDir`.
  - `TestPutSemChaveiroVaiParaArquivo`: com `keyring.MockInitWithError(dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"})`, `Put` devolve `KindFile`; `Get(..., KindFile)` devolve o valor. Fora do Windows: arquivo 0600 e pasta 0700, e o arquivo contém o valor.
  - `TestChaveiroBloqueadoEErro`: com `MockInitWithError(errors.New("prompt dismissed"))`, `Put` devolve erro, e `fileDir` continua vazio.
  - `TestDeleteENotFound`: `Delete` e `Get` de chave inexistente devolvem `errors.Is(err, ErrNotFound)` nos dois tipos.
  - `TestErroNaoMostraValor`: um arquivo com JSON inválido no lugar do segredo faz `Get` falhar sem citar o conteúdo.
- [ ] **Passo 2:** `go test ./internal/secrets/` falha porque o pacote não existe.
- [ ] **Passo 3:** implementar. No arquivo, gravar num temporário e renomear, como `knowledge.SaveCreds`. A pasta é criada em 0700 e apertada para 0700 se já existir.
- [ ] **Passo 4:** `go test ./internal/secrets/` passa, e `GOOS=windows GOARCH=amd64 go vet ./internal/secrets/` não dá erro.
- [ ] **Passo 5:** commit `feat(secrets): segredos no chaveiro do sistema com arquivo 0600 quando não há chaveiro (NAC-166)`.

### Tarefa 2: `internal/platform`, a validação do token

**Arquivos:**
- Criar: `internal/platform/validate.go`, `internal/platform/validate_test.go`

**Interfaces:**
- Produz:
  ```go
  const GitHub = "github"; Trello = "trello"
  type Cred struct { Token string `json:"token"`; Key string `json:"key,omitempty"` }
  type Bases struct { GitHub, Trello string } // padrão: https://api.github.com, https://api.trello.com
  func DefaultBases() Bases
  func Validate(ctx context.Context, c *http.Client, b Bases, provider string, cred Cred) (login string, err error)
  func Hint(token string) string // 4 últimos caracteres; "" se o token tiver menos de 8
  func ValidProvider(p string) bool
  ```
- **GitHub:** `GET {b.GitHub}/user` com `Authorization: Bearer <token>`, `Accept: application/vnd.github+json` e `User-Agent: nobreai-cockpit`. Com 200, o login vem do campo `login`.
- **Trello:** `GET {b.Trello}/1/members/me?key=<key>&token=<token>`. Com 200, o login vem do campo `username`.
- **Mensagens de erro, sem o token, a chave ou a URL:**
  - 401 ou 403: `"token recusado pelo GitHub"` ou `"token recusado pelo Trello"`;
  - outro código: `"o GitHub respondeu <código>"` ou `"o Trello respondeu <código>"`;
  - erro de rede: `"não consegui falar com o GitHub"` ou `"não consegui falar com o Trello"`.
- **Sem rede:** token vazio dá `"informe o token"`; Trello sem chave dá `"informe a chave da API do Trello"`.
- O `ctx` vem de quem chama, com tempo limite de 10 s.

- [ ] **Passo 1: testes com `httptest`:**
  - `TestGitHubOK`: confere o cabeçalho `Authorization: Bearer ghp_FAKE1234abcd` e devolve `{"login":"octo"}`. Espera `login == "octo"`.
  - `TestTrelloOK`: confere `key` e `token` na query. Espera `username`.
  - `TestRecusado` (tabela GitHub/Trello, 401): espera a mensagem exata acima.
  - `TestErroDeRedeNaoVazaToken` (Risco 1): base `http://127.0.0.1:1`. Espera erro sem o token, sem a chave e sem `"?key="`.
  - `TestSemTokenSemChave`: espera as mensagens sem nenhuma chamada.
  - `TestHint`: `Hint("ghp_FAKE1234abcd") == "abcd"` e `Hint("curto") == ""`.
- [ ] **Passo 2:** `go test ./internal/platform/` falha.
- [ ] **Passo 3:** implementar.
- [ ] **Passo 4:** os testes passam, e o vet do Windows não dá erro.
- [ ] **Passo 5:** commit `feat(platform): validação de token do GitHub e do Trello sem vazar segredo (NAC-166)`.

### Tarefa 3: migração 035 e store das contas de plataforma

**Arquivos:**
- Criar: `internal/store/migrations/035_platform_accounts.sql`, `internal/store/platform.go`, `internal/store/platform_test.go`
- Modificar: `internal/domain/types.go` (tipos novos), `internal/store/store_test.go` (`user_version` 35)

**Interfaces:**
- Produz, em `domain`:
  ```go
  type PlatformAccount struct {
      ID int64 `json:"id"`; Provider string `json:"provider"`; Name string `json:"name"`
      Login string `json:"login"`; Hint string `json:"hint"`; Storage string `json:"storage"`
      CheckedAt *time.Time `json:"checked_at"`; CheckError string `json:"check_error"`
      CreatedAt time.Time `json:"created_at"`
      Companies []int64 `json:"companies"`; Projects []int64 `json:"projects"` // nunca nil no JSON
  }
  ```
- Produz, em `store`:
  ```go
  var ErrDuplicate // já existe ou reaproveitar o erro de conflito do store, se houver um
  func (s *Store) CreatePlatformAccount(a domain.PlatformAccount) (domain.PlatformAccount, error)
  func (s *Store) ListPlatformAccounts() ([]domain.PlatformAccount, error) // por provider, nome
  func (s *Store) GetPlatformAccount(id int64) (domain.PlatformAccount, error) // ErrNotFound
  func (s *Store) UpdatePlatformCheck(id int64, login, hint, storage string, checkedAt *time.Time, checkErr string) error
  func (s *Store) SetPlatformLinks(id int64, companies, projects []int64) error // numa transação; substitui
  func (s *Store) DeletePlatformAccount(id int64) error
  ```
- **SQL:**
  - `platform_accounts(id INTEGER PK, provider TEXT NOT NULL CHECK(provider IN ('github','trello')), name TEXT NOT NULL, login TEXT NOT NULL DEFAULT '', hint TEXT NOT NULL DEFAULT '', storage TEXT NOT NULL CHECK(storage IN ('keychain','file')), checked_at TEXT, check_error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, UNIQUE(provider, name))`;
  - `platform_account_links(account_id INTEGER NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE, company_id INTEGER REFERENCES companies(id) ON DELETE CASCADE, project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE, CHECK((company_id IS NULL) <> (project_id IS NULL)))`;
  - dois índices únicos parciais: `(account_id, company_id)` onde `company_id` não é nulo, e o mesmo para `project_id`.

- [ ] **Passo 1: testes:**
  - `TestPlatformCRUD`: cria, lista (com `Companies` e `Projects` vazios e não nil), atualiza a validação e apaga.
  - `TestPlatformNomeRepetido`: mesmo provider e nome dão `ErrDuplicate`; outro provider com o mesmo nome passa.
  - `TestPlatformLinks`: substitui as atribuições. Apagar a empresa ou o projeto remove a atribuição em cascata. Empresa inexistente dá erro, e as atribuições anteriores ficam (transação).
  - `TestOpenMigratesAndIsIdempotent` passa a esperar 35.
- [ ] **Passo 2:** `go test ./internal/store/` falha.
- [ ] **Passo 3:** implementar, seguindo o estilo de `internal/store/companies.go` (`fmtTime` e o scan).
- [ ] **Passo 4:** passa.
- [ ] **Passo 5:** commit `feat(store): contas de plataforma e atribuições a empresa ou projeto (migração 035, NAC-166)`.

### Tarefa 4: API das contas de plataforma

**Arquivos:**
- Criar: `internal/api/platform_accounts.go`, `internal/api/platform_accounts_test.go`
- Modificar: `internal/api/server.go`, onde entram as rotas e os campos novos de `Deps`; `cmd/nobred/main.go`, que liga `secrets.New(paths.ConfigDir("secrets"))` (pasta `secrets` dentro da pasta de configuração) e `platform.DefaultBases()`

**Interfaces:**
- Consome: `secrets.Store`, `platform.Validate`, `platform.Hint` e os métodos de store da Tarefa 3.
- Produz:
  - campos novos em `Deps`: `Secrets secrets.Store`, `PlatformBases platform.Bases`, `PlatformHTTP *http.Client`. Com `nil`, as rotas de plataforma dão 503 com "área segura indisponível".
  - as rotas:

    | Rota | Corpo | Sucesso |
    |---|---|---|
    | `GET /api/platform-accounts` | — | 200 `[]PlatformAccount` |
    | `POST /api/platform-accounts` | `{provider, name, token, key?}` | 201 `PlatformAccount` |
    | `PUT /api/platform-accounts/{id}/secret` | `{token, key?}` | 200 `PlatformAccount` |
    | `POST /api/platform-accounts/{id}/check` | — | 200 `PlatformAccount` |
    | `PUT /api/platform-accounts/{id}/links` | `{companies:[id], projects:[id]}` | 200 `PlatformAccount` |
    | `DELETE /api/platform-accounts/{id}` | — | 204 |
- **Ordem do POST:**
  1. Valida provider e nome (nome vazio dá 400; nome repetido dá 409, conferido **antes** de gravar o segredo).
  2. `platform.Validate`; erro dá 400 com a mensagem do validador.
  3. Cria a linha com `storage` provisório, depois `Secrets.Put("platform:<id>", json(Cred))` e grava `storage` e `hint`. Se o `Put` falhar, apaga a linha e devolve 500 com "não consegui guardar o token: chaveiro …", sem o valor.
- **Check:** lê o segredo, valida e grava `checked_at` (sucesso) ou `check_error` (falha). Devolve 200 nos dois casos, com a conta atualizada.
- **DELETE:** `Secrets.Delete`; `ErrNotFound` é ignorado; outro erro dá 500 e a linha fica.
- **Cada mudança** publica `accounts` e chama `logConfig`, com tipos `platform_account_created`, `platform_account_secret`, `platform_account_links` e `platform_account_deleted`. O conteúdo é `{provider, name}`, mais as atribuições quando for o caso. Nunca o token.

- [ ] **Passo 1: testes**, com `keyring.MockInit()`, `secrets.New(t.TempDir())`, `httptest` no lugar do GitHub e do Trello, e o ambiente de teste da API que já existe:
  - `TestPlatformCriaEListaSemSegredo`: POST GitHub com `ghp_FAKE1234abcd` dá 201, `hint == "abcd"`, `login` do servidor falso e `storage == "keychain"`. Nem a resposta do POST nem o GET contêm `ghp_FAKE1234abcd`.
  - `TestPlatformTokenNaoVaza`, depois de criar, trocar o token e conferir, verifica:
    - (a) `RecentConfigLog` sem o token;
    - (b) os bytes do arquivo SQLite e do `-wal` sem o token;
    - (c) a saída do `log` capturada com `log.SetOutput` sem o token;
    - (d) as mensagens publicadas no Hub durante o teste sem o token.
  - `TestPlatformTrelloSemChave`: 400 com "informe a chave da API do Trello", e o servidor falso não recebe nada.
  - `TestPlatformTokenRecusado`: o falso devolve 401, a rota dá 400 "token recusado pelo GitHub", e nenhuma linha nem segredo é gravado.
  - `TestPlatformNomeRepetido` (Risco 4): 409, e o chaveiro falso tem uma entrada só.
  - `TestPlatformSemChaveiroUsaArquivo`: com `MockInitWithError(ServiceUnknown)`, `storage == "file"`.
  - `TestPlatformRemoveSemSegredo` (Risco 2): apaga o segredo do chaveiro falso antes do DELETE, e espera 204. Com `MockInitWithError(errors.New("locked"))`, espera 500 e a conta continua na lista.
  - `TestPlatformLinks`: PUT de atribuições dá 200 com as listas certas; empresa inexistente dá 400.
- [ ] **Passo 2:** os testes falham.
- [ ] **Passo 3:** implementar e ligar no `main.go`.
- [ ] **Passo 4:** rodar e esperar tudo passando:
  - `go test ./internal/api/ -run Platform`;
  - `go test ./...`;
  - `GOOS=windows GOARCH=amd64 go vet ./...`.
- [ ] **Passo 5:** commit `feat(api): contas do GitHub e do Trello na área segura, com validação e atribuições (NAC-166)`.

### Tarefa 5: rota de atribuições do Claude, tudo ou nada

**Arquivos:**
- Criar: `internal/api/account_assignments.go`, `internal/api/account_assignments_test.go`
- Modificar: `internal/store/companies.go`, que ganha um método transacional; `internal/store/companies_test.go`

**Interfaces:**
- Produz:
  - `func (s *Store) ApplyClaudeAssignments(lists map[int64][]string, kvKey string, kvValue any) error`. Numa transação, grava `claude_accounts` (e `claude_account = lista[0]` ou `""`) de cada empresa do mapa, e o KV `kvKey`. Se qualquer passo falhar, nada muda.
  - `PUT /api/accounts/{name}/assignments` com `{companies:[{id, position}], projects:[id]}`. Devolve 200 com o mesmo `AccountsResp` de `GET /api/accounts`.
- **Regras da rota:**
  - **Conta e entradas:** conta inexistente no cadastro dá 404; empresa ou projeto inexistente dá 400.
  - **Empresa sem o Claude:** se ela não permite o Claude (`!AllowsProvider("claude")`), dá 400 `"a empresa <nome> não permite o Claude"` (Risco 3).
  - **Lista de cada empresa:** em cada empresa pedida, a conta fica na `position`, contada a partir de 0 e limitada ao tamanho da lista. Nas empresas que não vieram no pedido, a conta sai da lista.
  - **Projetos:** em `Registry.Projects`, os projetos pedidos passam a apontar para a conta. Os que apontavam para ela e não vieram no pedido perdem a ligação; ligações a outras contas não mudam.
  - **Depois de gravar:** `rewriteAccountMap`, `publish("accounts")`, `publish("companies")`, `recheckRotation()` e `logConfig("claude_account_assignments", {account, companies, projects})`.
  - **Trava:** a rota segura `accountsMu` como as outras rotas do cadastro.

- [ ] **Passo 1: testes:**
  - `TestApplyClaudeAssignmentsTudoOuNada` (store): uma empresa com id inexistente no mapa dá erro, e nem o KV nem as outras empresas mudam.
  - `TestAssignmentsOrdemETirar` (api): NobreTech `["nobretech"]`. Atribuir `bravonix` na posição 1 dá `["nobretech","bravonix"]`. Depois, atribuir sem a NobreTech dá `["nobretech"]`.
  - `TestAssignmentsProjetos`: o projeto pedido aponta para a conta; um projeto ligado antes à conta e fora do pedido perde a ligação; um projeto ligado a outra conta não muda.
  - `TestAssignmentsEmpresaSemClaude` (Risco 3): empresa com `allowed_providers ["agy"]` dá 400 com a mensagem, e nenhuma lista nem projeto muda.
- [ ] **Passo 2:** os testes falham.
- [ ] **Passo 3:** implementar.
- [ ] **Passo 4:** `go test ./internal/store/ ./internal/api/` e o vet do Windows passam.
- [ ] **Passo 5:** commit `feat(api): atribuições da conta do Claude a empresas e projetos numa transação (NAC-166)`.

### Tarefa 6: tela de Contas, parte do Claude

**Arquivos:**
- Criar: `web/src/pages/config/AccountsPage.tsx`, `web/src/pages/config/AssignDialog.tsx`, `web/src/pages/config/usage.ts`, mais os testes de cada um
- Modificar:
  - `web/src/pages/config/Accounts.tsx`: continua exportando `AddAccount`, `LoginBox` e `ShellHook`; a tabela `ProjectAccounts` sai;
  - `web/src/pages/Config.tsx`: o rótulo vira "Contas", `case 'contas'` renderiza `AccountsPage`, e o campo de troca sai do `Handoff`;
  - `web/src/api/queries.ts`: `useSetClaudeAssignments`;
  - `web/src/api/types.ts`;
  - os testes afetados.

**Interfaces:**
- Consome: `PUT /api/accounts/{name}/assignments` (Tarefa 5), `GET /api/accounts`, `usePlanLimits()` e `useSettings()`.
- Produz:
  - `usage.ts`: `windowView(w?: {used_pct: number; resets_at?: string|null; expired?: boolean}): {label: string; pct: number|null}`. `null` ou `expired` dão `{label: 'sem leitura', pct: null}`; senão, `{label: '<n>%', pct}`.
  - `AccountsPage({ projects, companies, Term? })` com quatro partes:
    1. o topo de troca, `aria-label="Limite de troca de conta (%)"`, que salva só `{account_switch_pct}`;
    2. "Agentes · Claude", com os cartões;
    3. o gancho do zsh;
    4. um espaço para a seção de plataformas da Tarefa 7, importada do arquivo que ela cria.
  - **Cartão do Claude:**
    - nome, situação, barras "5h" e "Semanal" com `windowView`, e o horário de reinício quando houver;
    - "Atribuída a" com pílulas `"<Empresa> · principal"`, `"<Empresa> · reserva <n>"` (n = posição + 1) e `"projeto <nome>"`;
    - botões **Atribuir…**, **Entrar de novo** e **Remover**.
  - `AssignDialog`:
    - empresas com caixa de marcar (desabilitada, com `title` explicando, quando a empresa não permite o Claude);
    - a ordem da empresa com botões "Subir" e "Descer" quando a lista tiver mais de uma conta;
    - projetos com campo de busca, e "hoje herda <conta>" para quem herda;
    - Salvar chama `useSetClaudeAssignments` uma vez.
  - **"+ Adicionar conta"** abre a escolha de provider: "Claude", "GitHub" e "Trello". O Claude abre o `AddAccount` e o `LoginBox`, como hoje; GitHub e Trello chamam um callback que a Tarefa 7 liga.

- [ ] **Passo 1: testes que falham:**
  - `usage.test.ts`: `windowView(undefined)`, `windowView({used_pct: 92, expired: true})` (Risco 5) e `windowView({used_pct: 8})` dão `'8%'`.
  - `AccountsPage.test.tsx`:
    - mostra os dois cartões com "5h" e "Semanal";
    - mostra "NobreTech · principal" e "NobreTech · reserva 2";
    - salvar o limite de troca envia só `{account_switch_pct: N}`;
    - o gancho do zsh continua presente.
  - `AssignDialog.test.tsx`:
    - marcar a NobreTech e salvar envia `{companies:[{id:3, position:1}], projects:[]}`;
    - empresa que não permite o Claude aparece desabilitada;
    - "Subir" muda a `position` enviada.
  - Teste do `Config`: o menu mostra "Contas", e o formulário de Fluxo não tem mais o campo de troca.
- [ ] **Passo 2:** `cd web && npx vitest run src/pages/config` falha.
- [ ] **Passo 3:** implementar no estilo dos componentes atuais (`btn`, `panel` e `muted` de `../card/shared`).
- [ ] **Passo 4:** rodar e esperar tudo passando:
  - `npx vitest run src/pages/config src/pages/Config.test.tsx`;
  - `npx tsc --noEmit`;
  - `npx vitest run` completo.
- [ ] **Passo 5:** commit `feat(web): tela de Contas com uso, atribuição e limite de troca do Claude (NAC-166)`.

### Tarefa 7: tela de Contas, parte das plataformas

**Arquivos:**
- Criar: `web/src/pages/config/PlatformAccounts.tsx`, `web/src/pages/config/PlatformAccounts.test.tsx`
- Modificar: `web/src/pages/config/AccountsPage.tsx` (encaixe e "+ Adicionar conta"), `web/src/api/queries.ts`, `web/src/api/types.ts`

**Interfaces:**
- Consome: as rotas da Tarefa 4.
- Produz:
  - os hooks `usePlatformAccounts`, `useCreatePlatformAccount`, `useReplacePlatformSecret`, `useCheckPlatformAccount`, `useSetPlatformLinks` e `useDeletePlatformAccount`, que invalidam `['platform-accounts']`;
  - o stream `accounts` passa a invalidar também `['platform-accounts']` (em `useStream.ts`);
  - `PlatformAccounts({ companies, projects, adding, onAdded })`.
- **Cartão:**
  - "GitHub · <nome>" ou "Trello · <nome>";
  - "conectada · ••••<hint>" com o login, ou "erro: <check_error>";
  - "Guardada no chaveiro do sistema", ou "arquivo protegido (chaveiro indisponível)";
  - "conferida <data>";
  - botões **Atribuir…** (o mesmo diálogo, sem ordem, com empresas e projetos), **Trocar token**, **Conferir** e **Remover** (com confirmação).
- **Formulário:**
  - nome;
  - token, com `type="password"` e `autocomplete="off"`;
  - no Trello, mais "Chave da API" e o link `https://trello.com/power-ups/admin`, com o texto "onde gerar a chave e o token";
  - o erro do servidor aparece abaixo;
  - **o campo do token é limpo** depois de salvar e depois de um erro.

- [ ] **Passo 1: testes:**
  - lista com "••••abcd" e o aviso de arquivo quando `storage === 'file'`;
  - criar um GitHub envia `{provider:'github', name, token}`, e o token não fica na tela depois de salvar;
  - o Trello exige a chave;
  - **Conferir** chama a rota;
  - **Remover** pede confirmação.
- [ ] **Passo 2:** falham.
- [ ] **Passo 3:** implementar.
- [ ] **Passo 4:** vitest completo e `tsc --noEmit` passam.
- [ ] **Passo 5:** commit `feat(web): contas do GitHub e do Trello na tela de Contas (NAC-166)`.

### Tarefa 8: Empresas em resumo e referências antigas

**Arquivos:**
- Modificar:
  - `web/src/pages/config/Companies.tsx`: o campo de contas vira resumo e link; continua exportando `SWITCH_OFF_TEXT`;
  - `web/src/pages/config/Companies.test.tsx`;
  - `web/src/app/HeaderBar.tsx`: o link do alerta `account_switch_off` aponta para a seção Contas;
  - `web/src/pages/terminals/NewTerminal.tsx`: a linha de contas ganha o link "editar em Contas";
  - `internal/api/switches.go`: o texto do alerta;
  - os testes Go e web que citam esses textos;
  - `docs/manual.md`.

**Interfaces:**
- **Textos exatos:**
  - `SWITCH_OFF_TEXT = 'Troca automática desligada (limite 0 em Configuração › Contas)'`;
  - alerta Go: `Conta do Claude %q esgotada (limite %s). A troca automática está desligada — ligue em Configuração › Contas.`;
  - resumo em Empresas: `Contas do Claude: <lista separada por vírgula>` ou `nenhuma`, mais o link **editar em Contas**.
- **Endereço da seção Contas:** `/config#contas` (o `Config.tsx` abre a seção pelo `location.hash`).
- **Empresas não envia mais `claude_accounts`** no PATCH.

- [ ] **Passo 1:** ajustar os testes aos textos novos. Acrescentar o teste "Empresas não tem mais o editor de contas e mostra o resumo com o link".
- [ ] **Passo 2:** falham.
- [ ] **Passo 3:** implementar e atualizar o `docs/manual.md` (seção de contas: a tela nova, as plataformas e onde ficam os tokens).
- [ ] **Passo 4:** rodar e esperar tudo passando:
  - `go test ./...`;
  - `NOBRE_TEST_FAKEAGENT=1 go test ./internal/api/`;
  - `GOOS=windows GOARCH=amd64 go vet ./...`;
  - `cd web && npx vitest run && npx tsc --noEmit`;
  - `make build`.
- [ ] **Passo 5:** commit `feat: Empresas aponta para a tela de Contas e textos da troca atualizados (NAC-166)`.
