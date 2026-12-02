# Scrum fatia 1: política única de permissão, filtro de custo, modelo de produto e backlog (NAC-53)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** entregar a fatia 1 da spec do NAC-53. Primeiro sai a política única de permissão (R9), com `can` em `GET /api/me` e o filtro de custo nas rotas e telas do NAC-35 que já existem. Depois vem o modelo de produto: migração, item, critérios, sprint planejado e iniciado, Backlog, configuração do time, Novo épico e barra lateral.

**Architecture:** a decisão de "pode ou não pode" fica numa função pura, `scrum.Can`, no pacote novo `internal/team/scrum`, sem banco e sem HTTP. A API do time guarda essa função num campo trocável e só a chama por `s.allow`. O custo passa por um filtro único no store, `store.FilterCost`, que pergunta à política para cada card. As regras de produto (estado de pronto, ordem fracionária, datas do sprint) também são funções puras em `internal/team/scrum`. O store só busca e grava linhas, e as telas novas leem a API como o board faz hoje.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + Vitest + @tanstack/react-query, HTML5 drag and drop nativo (já usado em `web/src/pages/Board.tsx`).

**Spec:** `docs/superpowers/specs/2026-12-01-scrum-produto-design.md`. Seções-chave: "Fatias de entrega em ordem" (item 1), R1, R6, R9, "Dados", "API", Tela 2, "Navegação", U3, U4, U6, D28, D45 a D54.

## Dependência e bloqueio (leia antes de começar)

O estado do `main` foi conferido em 2026-12-01, no commit `301f2a6`.

- **O NAC-88 parte 1 não foi entregue.**
  - O store do time só tem `001_init.sql` e `002_sync.sql`. A tabela `cards` não tem `type`, `parent_id`, `priority`, `points` nem labels.
  - Os merges com a chave NAC-88 (`463b1d7` e anteriores) só mexeram na web do time.
  - Não há branch nem plano do NAC-88 no repositório.
- **A Parte A (Tasks 1 a 4) não depende do NAC-88** e pode ir para o `main` sozinha, como manda a D54. São a política, o `can`, a política nas rotas existentes, o filtro de custo e as telas do NAC-35. A Parte A não cria migração.
- **A Parte B (Tasks 5 a 14) está bloqueada pelo NAC-88.**
  - Ela usa `type`, `parent_id` (épico), `priority`, `points`, o registro de `points` em `card_changes` e a regra de dono do NAC-88 (seção "Dependências" da spec).
  - A Task 5 começa com um passo que confere esses nomes no código. Se o NAC-88 escolher outros, troque os nomes nas Interfaces da Parte B antes de seguir.
- **NAC-89, NAC-90 e NAC-82 não bloqueiam nada nesta fatia.** O NAC-91 já entrou.

## Global Constraints

- Textos de tela, erros da API, comentários e mensagens de commit em português do Brasil, curtos. Nunca chamar o servidor do time de "hub".
- Toda mensagem de commit termina com a linha `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`, separada do título por uma linha em branco, e o título leva `(NAC-53)`.
- **Migrações.**
  - Não editar `001_init.sql`, `002_sync.sql` nem as migrações que o NAC-88 e o NAC-89 criarem.
  - A camada Scrum tem **uma** migração nova, com o próximo número livre na hora do merge (spec, "Dados").
  - A Parte A não cria migração.
- **Rotas.**
  - Toda rota nova usa `s.member` e o `decode` estrito, e grava `origin = web`.
  - O `X-Nobre-Team: 1` em POST, PATCH, PUT e DELETE já é exigido pelo `csrf`.
  - Erros saem com `writeError` e `fail`.
- **Política (R9).**
  - Nenhuma rota da camada lê `me.Role`, e só `s.allow` chama a política nas rotas.
  - `s.admin` fica só para convites, membros, projetos e dispositivos.
  - Recusa vira 403 com a frase do erro da política.
- **Telas.** Botões da camada aparecem ou se desabilitam só por `me.can`. A tela não olha papel, exceto nos blocos de admin que estão fora da camada (membros, convites, projetos, dispositivos).
- **Custo restrito (D46, D52).**
  - O que o membro não pode ver sai como `cost_usd: null` com `cost_restricted: true`.
  - Os quatro tokens (`input`, `output`, `cache_read`, `cache_write`) também saem `null`.
  - `null` sem marca continua querendo dizer "o dev não compartilhou".
- **Frase da tela para custo restrito:** `custo visível só ao dono e ao admin`.
- **Sem data prevista (U1, D50).** Sprint planejado não tem data e não há campo de data nele. `start_date` e `end_date` nascem no Iniciar.
- **Modo C do NAC-82.** Nenhum `strftime`, `julianday` ou `json_extract` no SQL. Contas de data ficam em Go. Horários são gravados com `fmtTime` (TEXT UTC de largura fixa), e datas de sprint como `AAAA-MM-DD` no fuso do time.
- **Lado do dev.** Esta fatia não muda o `nobred`, os hooks, o retrato (`syncproto`) nem o Cockpit local.
- **Comandos de teste.**
  - Servidor: `go test ./internal/team/... ./cmd/nobre-team/`.
  - Web: `pnpm -C web test --run src/team/<arquivo>`.
  - Antes do merge de cada parte: `make test` (roda `go vet ./...`, `go test ./...`, `pnpm -C web test --run` e os scripts) e `pnpm -C web build` (roda o `tsc`).

## Review Focus

Condições que os testes das tarefas precisam cobrir, porque a spec as implica sem nomear:

1. **Custo vazando pela resposta de uma mutação.** PATCH, approve, return e cancel devolvem o card com `dev`. Quem não é admin espera o mesmo filtro dos GET. O teste fica na Task 3.
2. **Tokens chegando sem o custo.** Uma sessão com tokens e `cost_usd` nulo não pode entregar os tokens a outro membro (D52). O teste fica na Task 3.
3. **Dono que revogou ou trocou de dispositivo.** Quem é dono pelo dispositivo continua vendo o próprio custo depois de revogar o aparelho, e o outro membro continua restrito. O teste fica na Task 3.
4. **Iniciar sprint perto da meia-noite UTC.** `start_date` é a data no fuso do time, não em UTC: às 02:00Z de 1º de dezembro ainda é 30 de novembro em São Paulo. O teste fica na Task 10.
5. **Reordenar muitas vezes entre os mesmos vizinhos.** A ordem fracionária perde precisão. Ela tem que renumerar e manter a ordem certa. O teste fica na Task 11.

---

## Mapa de arquivos

| arquivo | responsabilidade | tarefas |
|---|---|---|
| `internal/team/scrum/policy.go` (novo) | `Can`, ações, tipos de custo, `Allowed` | 1 |
| `internal/team/scrum/ready.go` (novo) | estado de pronto, formato de história (D11) | 7 |
| `internal/team/scrum/rank.go` (novo) | ordem fracionária do backlog | 7 |
| `internal/team/scrum/sprint.go` (novo) | datas do Iniciar no fuso do time | 7 |
| `internal/team/api/server.go` | `Deps.Can`, `s.allow`, tabela `rotasCamada` | 2, 8, 10, 11 |
| `internal/team/api/auth.go` | `GET /api/me` com `can` | 2 |
| `internal/team/api/cards.go` | política e filtro nas rotas de card; campos de item | 2, 3, 8 |
| `internal/team/api/admin.go` | `PUT /api/settings` por `configurar_time`; configuração do time | 2, 6 |
| `internal/team/api/sprints.go` (novo) | rotas de sprint | 10 |
| `internal/team/api/backlog.go` (novo) | `GET /api/backlog`, `POST /api/backlog/move`, `GET /api/team-status` | 11, 13 |
| `internal/team/store/cost.go` (novo) | `FilterCost` e `SessionView` | 3 |
| `internal/team/store/cards.go` | dono do card; colunas novas; R1 | 3, 8 |
| `internal/team/store/store.go` | marcador sem FK, `migrateUpTo`, configuração do time | 5, 6 |
| `internal/team/store/migrations/NNN_scrum.sql` (novo) | migração única da camada | 5 |
| `internal/team/store/criteria.go` (novo) | critérios de aceite | 8 |
| `internal/team/store/sprints.go` (novo) | sprints e `sprint_items` | 10 |
| `internal/team/store/backlog.go` (novo) | leitura do backlog e mover | 11 |
| `internal/team/cardmd/cardmd.go` | colar markdown com critérios, pontos, tipo e épico | 8 |
| `cmd/nobre-team/main.go` | `import _ "time/tzdata"` | 6 |
| `web/src/team/types.ts`, `queries.ts`, `ui.tsx`, `testutil.tsx` | `Me` com `can`, `cost_restricted`, fixtures | 4, 9, 12 |
| `web/src/team/pages/Board.tsx`, `CardPage.tsx`, `Admin.tsx`, `App.tsx` | custo restrito; `can`; critérios; barra lateral | 4, 6, 9, 13 |
| `web/src/team/pages/NewCard.tsx`, `PasteMarkdown.tsx` | novo item, novo épico, "De qual assistente?" | 9 |
| `web/src/team/pages/Backlog.tsx` (novo) | tela Backlog e planejamento | 12 |

---

# Parte A: política e filtro de custo (sem NAC-88, sem migração)

### Task 1: Política única `scrum.Can`

**Files:**
- Create: `internal/team/scrum/policy.go`
- Test: `internal/team/scrum/policy_test.go`

**Interfaces:**
- Produces:

```go
package scrum // funções puras da camada Scrum: sem banco, sem HTTP

type Member struct {
	ID   int64
	Role string // "admin" ou "membro"
}

type Action string

const (
	PlanejarSprint  Action = "planejar_sprint"
	EditarSprint    Action = "editar_sprint"
	IniciarSprint   Action = "iniciar_sprint"
	EncerrarSprint  Action = "encerrar_sprint"
	EditarBacklog   Action = "editar_backlog"
	EditarCriterios Action = "editar_criterios"
	MarcarCriterio  Action = "marcar_criterio"
	Estimar         Action = "estimar"
	PedirEstimativa Action = "pedir_estimativa"
	Aceitar         Action = "aceitar"
	Devolver        Action = "devolver"
	Reabrir         Action = "reabrir"
	Cancelar        Action = "cancelar"
	EditarEpico     Action = "editar_epico"
	EditarMarcos    Action = "editar_marcos"
	ConfigurarTime  Action = "configurar_time"
	VerCusto        Action = "ver_custo"
)

// Actions é a lista fechada, nesta ordem (é a ordem de `can`).
var Actions = []Action{ /* as 17 acima, na ordem acima */ }

type CostKind string

const (
	CustoCard   CostKind = "card"   // card ou sessão (custo e tokens), cards parecidos da estimativa
	CustoItem   CostKind = "item"
	CustoPessoa CostKind = "pessoa" // linha da tabela por pessoa
	CustoTime   CostKind = "time"   // épico, custo por ponto, média de N pts
	CustoSprint CostKind = "sprint" // total do sprint
)

// Alvo é o que a decisão precisa saber do objeto. Owners: membros donos do custo (pode repetir).
type Alvo struct {
	Owners []int64
	Cost   CostKind
}

type Policy func(me Member, a Action, alvo Alvo) error

func Can(me Member, a Action, alvo Alvo) error
// Allowed devolve as ações sem alvo que p deixa me fazer, na ordem de Actions,
// sem VerCusto (que depende de alvo). Nunca nil.
func Allowed(p Policy, me Member) []Action
```

**Regras de `Can`, com as frases exatas do erro:**

- Ação fora da lista: `ação desconhecida`.
- `configurar_time` para quem não é admin: `só administradores podem configurar o time`.
- `ver_custo`. O admin sempre pode. Para os outros, conte `Owners` sem repetição:
  - `card` e `pessoa`: pode se há ao menos um dono e todos são ele. Senão: `custo visível só ao dono e ao admin`. Card sem dono é recusado, por segurança.
  - `item`: pode se todos os donos são ele, ou se não há dono (item sem card custa 0). Senão: `custo visível só ao dono e ao admin` (D51).
  - `time`: pode sem dono, quando é o único dono ou quando há pelo menos 2 donos além dele. Senão: `restrito: custo de poucas pessoas` (D53).
  - `sprint`: sempre pode (U4).
  - Tipo de custo fora da lista: `tipo de custo desconhecido`.
- Todas as outras ações: qualquer membro pode (U3).

- [ ] **Step 1: Escrever os testes que falham**

```go
func TestCan_Tabela(t *testing.T) {
	adm, eu := Member{1, "admin"}, Member{2, "membro"}
	const dono, poucas = "custo visível só ao dono e ao admin", "restrito: custo de poucas pessoas"
	c := func(k CostKind, o ...int64) Alvo { return Alvo{Owners: o, Cost: k} }
	casos := []struct {
		nome string
		me   Member
		a    Action
		alvo Alvo
		erro string // "" = pode
	}{
		{"desconhecida", adm, Action("voar"), Alvo{}, "ação desconhecida"},
		{"membro não configura", eu, ConfigurarTime, Alvo{}, "só administradores podem configurar o time"},
		{"admin configura", adm, ConfigurarTime, Alvo{}, ""},
		{"card do dono", eu, VerCusto, c(CustoCard, 2), ""},
		{"card de outro", eu, VerCusto, c(CustoCard, 3), dono},
		{"card sem dono", eu, VerCusto, c(CustoCard), dono},
		{"admin vê card", adm, VerCusto, c(CustoCard, 3), ""},
		{"item todo dele", eu, VerCusto, c(CustoItem, 2, 2), ""},
		{"item misto", eu, VerCusto, c(CustoItem, 2, 3), dono},
		{"item sem card", eu, VerCusto, c(CustoItem), ""},
		{"linha própria", eu, VerCusto, c(CustoPessoa, 2), ""},
		{"linha de outro", eu, VerCusto, c(CustoPessoa, 3), dono},
		{"total só dele", eu, VerCusto, c(CustoTime, 2), ""},
		{"total ele+1", eu, VerCusto, c(CustoTime, 2, 3), poucas},
		{"total 1 outro", eu, VerCusto, c(CustoTime, 3), poucas},
		{"total repetido conta 1", eu, VerCusto, c(CustoTime, 2, 3, 3), poucas},
		{"total ele+2", eu, VerCusto, c(CustoTime, 2, 3, 4), ""},
		{"total 2 outros", eu, VerCusto, c(CustoTime, 3, 4), ""},
		{"total vazio", eu, VerCusto, c(CustoTime), ""},
		{"sprint para todos", eu, VerCusto, c(CustoSprint, 3), ""},
		{"custo desconhecido", eu, VerCusto, c("x", 2), "tipo de custo desconhecido"},
	}
	// mais uma linha por ação fora as duas exceções: membro pode (erro "").
	// rode cada caso e compare err == nil com erro == "", e err.Error() com erro
}

func TestActions_ListaFechada(t *testing.T) // len(Actions) == 17, sem repetição, contém "ver_custo" e "configurar_time"
func TestAllowed(t *testing.T)
// admin: 16 ações (Actions sem ver_custo), na ordem de Actions
// membro: 15 (também sem configurar_time)
// política que recusa tudo: []Action{} (len 0, != nil)
```

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./internal/team/scrum/`
Expected: FAIL (o pacote não existe).

- [ ] **Step 3: Implementar `policy.go` com as assinaturas e regras acima.**

- [ ] **Step 4: Rodar e ver passar**

Run: `go test ./internal/team/scrum/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/team/scrum/
git commit -m "feat(team): política única de permissão da camada Scrum (NAC-53)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 2: `s.allow`, `can` em `GET /api/me` e a política nas rotas que já existem

**Files:**
- Modify: `internal/team/api/server.go` (Deps, server, registro), `internal/team/api/auth.go:128-130` (`me`), `internal/team/api/cards.go` (createCard, patchCard, approve, returnCard, cancel), `internal/team/api/admin.go` (putSettings)
- Test: `internal/team/api/policy_test.go` (novo), `internal/team/api/api_test.go` (`novoEnv`, `TestAdminOnly`)

**Interfaces:**
- Consumes: `scrum.Policy`, `scrum.Can`, `scrum.Allowed`, as constantes de ação (Task 1).
- Produces:

```go
// Deps ganha:
Can scrum.Policy // nil = scrum.Can; os testes trocam

// server ganha o campo `can scrum.Policy`.
func scrumMember(m store.Member) scrum.Member
// allow responde 403 com a frase da política e devolve false quando ela recusa.
func (s *server) allow(w http.ResponseWriter, me store.Member, a scrum.Action, alvo scrum.Alvo) bool

// Rotas da camada que mudam estado: registradas só por esta tabela, sempre
// embrulhadas por s.member. O teste da política que recusa tudo percorre a tabela.
type rotaCamada struct {
	padrao string
	h      func(*server, http.ResponseWriter, *http.Request, store.Member)
}
var rotasCamada = []rotaCamada{
	{"POST /api/cards", (*server).createCard},
	{"PATCH /api/cards/{key}", (*server).patchCard},
	{"POST /api/cards/{key}/approve", (*server).approve},
	{"POST /api/cards/{key}/return", (*server).returnCard},
	{"POST /api/cards/{key}/cancel", (*server).cancel},
	{"PUT /api/settings", (*server).putSettings},
}
```

- `GET /api/me` responde o membro de hoje mais `"can": [...]`, com `scrum.Allowed(s.can, scrumMember(me))`. Use um struct com `store.Member` embutido e `Can []scrum.Action \`json:"can"\``.
- Ação por rota, com `s.allow` como primeira coisa do handler, antes de `decode` e de `cardSincronizado`:
  - `createCard`: `editar_backlog`.
  - `patchCard`: `editar_backlog`.
  - `approve`: `aceitar`. A lista fechada não tem "aprovar". Esta é uma decisão do plano, registrada em "Decisões deste plano".
  - `returnCard`: `devolver`.
  - `cancel`: `cancelar`.
  - `putSettings`: `configurar_time`. A rota sai do `s.admin` e passa a ser registrada pela tabela.
- Ficam fora da tabela, porque não estão na lista fechada da R9 e continuam como estão: `POST /api/cards/{key}/questions`, `POST /api/questions/{id}/answer`, `POST /api/markdown/parse` e `POST /api/device/approve`. Deixe um comentário em `rotasCamada` que diz isso.

- [ ] **Step 1: Escrever os testes que falham**

Em `api_test.go`, troque `novoEnv` por `novoEnvDeps(t *testing.T, ajusta func(*Deps)) *env`. Ela chama `ajusta` sobre o `Deps` antes do `New`, quando `ajusta` não é nil. `novoEnv(t)` vira `novoEnvDeps(t, nil)`.

```go
func TestMe_Can(t *testing.T) {
	e := novoEnv(t)
	type meCan struct {
		Email string   `json:"email"`
		Can   []string `json:"can"`
	}
	a := jsonOf[meCan](t, e.adm("GET", "/api/me", nil))
	// len(a.Can) == 16, contém "configurar_time", não contém "ver_custo", a.Can[0] == "planejar_sprint"
	m := jsonOf[meCan](t, e.mem("GET", "/api/me", nil))
	// m.Email == "m@x.com", len(m.Can) == 15, não contém "configurar_time"
}

func TestCamada_PoliticaQueRecusaTudo(t *testing.T) {
	e := novoEnvDeps(t, func(d *Deps) {
		d.Can = func(scrum.Member, scrum.Action, scrum.Alvo) error { return errors.New("recusado pelo teste") }
	})
	troca := strings.NewReplacer("{key}", "PRD-1", "{id}", "1")
	for _, rt := range rotasCamada {
		m, p, _ := strings.Cut(rt.padrao, " ")
		wantErr(t, e.adm(m, troca.Replace(p), map[string]any{}), 403, "recusado pelo teste")
	}
	// GET /api/me do admin: "can" é [] (lista vazia, não null)
}
```

Em `TestAdminOnly`, o `PUT /api/settings` do membro passa a conferir a frase: `wantErr(..., 403, "só administradores podem configurar o time")`.

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./internal/team/api/ -run 'TestMe_Can|TestCamada_|TestAdminOnly'`
Expected: FAIL (`rotasCamada` e `Deps.Can` não existem).

- [ ] **Step 3: Implementar** o que está nas Interfaces. Em `New`, registre cada item de `rotasCamada` com `mux.HandleFunc(rt.padrao, s.member(func(w, r, me) { rt.h(s, w, r, me) }))` e apague os registros manuais dessas seis rotas.

- [ ] **Step 4: Rodar a suíte do time**

Run: `go test ./internal/team/... ./cmd/nobre-team/`
Expected: PASS. Os testes de card, aprovação e devolução que já existem continuam verdes, porque o membro pode tudo menos `configurar_time`.

- [ ] **Step 5: Commit**

```bash
git add internal/team/api/
git commit -m "feat(team): rotas do NAC-35 passam pela política e GET /api/me ganha can (NAC-53)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 3: Filtro único de custo no store, aplicado em toda resposta que leva card

**Files:**
- Create: `internal/team/store/cost.go`
- Modify: `internal/team/store/cards.go` (`Card`, `DevFields`, `cardCols`, `scanCard`, `fill`)
- Modify: `internal/team/api/cards.go` (listCards, getCard, createCard, patchCard, approve, returnCard, cancel)
- Test: `internal/team/store/cost_test.go` (novo), `internal/team/api/cost_test.go` (novo)

**Interfaces:**
- Consumes: `scrum.Member`, `scrum.Policy`, `scrum.VerCusto`, `scrum.CustoCard` (Task 1); `s.can` e `scrumMember` (Task 2).
- Produces:

```go
// store.Card ganha (fora do JSON):
OwnerMemberID *int64 `json:"-"` // membro do dispositivo dono; nil = card da web
// em cardCols: (SELECT member_id FROM devices WHERE devices.id = cards.owner_device_id)

// SessionView é a sessão como a API devolve: com a marca de custo restrito.
type SessionView struct {
	syncproto.Session
	CostRestricted bool `json:"cost_restricted"`
}

// DevFields passa a ser:
type DevFields struct {
	syncproto.Dev
	Sessions       []SessionView `json:"sessions"` // sombra de Dev.Sessions: o encoding/json usa o campo mais raso
	CostRestricted bool          `json:"cost_restricted"`
	LastSeen       *time.Time    `json:"last_seen"`
}

// FilterCost aplica Can(me, ver_custo, {Owners: [dono], Cost: card}) a cada card.
// Recusado: Dev.CostUSD = nil e Dev.CostRestricted = true; em cada sessão, os quatro
// tokens e CostUSD = nil e CostRestricted = true. Card sem dono e sem custo nem
// sessões (card da web) fica como está.
func FilterCost(me scrum.Member, can scrum.Policy, cards ...*Card)
```

- Na API, `func (s *server) filtraCusto(me store.Member, cs ...*store.Card)` é o único chamador de `FilterCost`. A lista monta os ponteiros com `&cards[i]`. Ela é chamada antes de cada `writeJSON` que leva card: lista, detalhe, criar, PATCH, approve, return e cancel.
- `fill()` troca `Sessions` nulo por `[]SessionView{}`. Nenhum código pode ler `c.Dev.Dev.Sessions`, que fica sempre nil depois do `Unmarshal`. Deixe um comentário dizendo isso.
- A marca vai por sessão, como pede a D46, e não entra no `syncproto`: é campo só do servidor.

- [ ] **Step 1: Escrever os testes que falham**

`store/cost_test.go`:
- `TestDevFields_SessoesComMarca`: um card cujo `dev_json` tem uma sessão. Depois do `scanCard`, `Dev.Sessions` tem 1 item com `Agent` certo. O `json.Marshal` do card tem a chave `"sessions"` uma vez só, e a sessão traz `"cost_restricted":false`.
- `TestFilterCost`:
  - Com `scrum.Can`, o dono (membro) mantém custo e tokens.
  - Outro membro recebe `CostUSD` nil, `CostRestricted` true e os quatro tokens nil. `Agent`, `Model` e `DurationS` continuam.
  - Card da web sem dono continua com `CostRestricted` false.

`api/cost_test.go`, com dois helpers:

```go
// cardComCusto pareia um dispositivo do Beto (e.pareia) e sobe um retrato com a coluna col,
// Dev.CostUSD = custo e uma sessão {Agent "claude", Model "opus", DurationS 60,
// Input 10, Output 20, CacheRead 5, CacheWrite 1, CostUSD custo}. Devolve a chave e o token.
func (e *env) cardComCusto(col domain.Column, custo *float64) (string, tokenResp)
// terceiro cria o membro Caio ("c@x.com", papel membro) e devolve o cookie dele.
func (e *env) terceiro() *http.Cookie
```

- `TestCusto_DonoEAdminVeem`: Beto e Ana, em `GET /api/cards/{key}` e em `GET /api/cards`, recebem `dev.cost_usd == 1.5`, `dev.cost_restricted == false`, `sessions[0].input == 10` e `sessions[0].cost_restricted == false`.
- `TestCusto_OutroMembroRecebeRestrito`: Caio, na lista e no detalhe, recebe:
  - `dev.cost_usd == nil` e `dev.cost_restricted == true`;
  - `input`, `output`, `cache_read`, `cache_write` e `cost_usd` da sessão nulos, e `sessions[0].cost_restricted == true`;
  - `agent == "claude"` e `duration_s == 60`, que continuam.
- `TestCusto_TokensSemCustoNaoVazam` (Review Focus 2): retrato com tokens e `CostUSD` nil. Caio recebe os quatro tokens nulos e a marca.
- `TestCusto_NaoCompartilhadoSemMarca`: retrato com custo e tokens nulos. Beto recebe `cost_usd == nil` e `cost_restricted == false`.
- `TestCusto_RespostasDeMutacaoFiltradas` (Review Focus 1). Em cada resposta de Caio, `dev.cost_restricted == true`:
  - `PATCH {"title":"X"}`;
  - `approve` de um card em `revisao`;
  - `return` de outro card em `revisao`;
  - `cancel` depois de `POST /api/sync/v1/unlink` com `{"project_id": e.proj.ID}`.
- `TestCusto_DonoContinuaVendoDepoisDeRevogar` (Review Focus 3): o admin revoga o dispositivo (`POST /api/devices/{id}/revoke`). Beto continua com `cost_usd == 1.5`, e Caio continua restrito.
- `TestCusto_CardDaWebSemMarca`: Caio lê um card criado pela web e recebe `cost_restricted == false`.
- `TestCusto_FiltroUsaAPoliticaInjetada`: `novoEnvDeps` com uma política que recusa só `ver_custo`. Até o admin recebe a marca.

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./internal/team/store/ ./internal/team/api/ -run 'Custo|DevFields|FilterCost'`
Expected: FAIL.

- [ ] **Step 3: Implementar** o que está nas Interfaces.

- [ ] **Step 4: Rodar a suíte do time**

Run: `go test ./internal/team/... ./cmd/nobre-team/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/team/store/ internal/team/api/
git commit -m "fix(team): custo e tokens de cards de outros membros só para o admin (NAC-53)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 4: Web do time mostra o custo restrito e lê `can`

**Files:**
- Modify: `web/src/team/types.ts`, `web/src/team/queries.ts` (`useMe` devolve `Me`), `web/src/team/ui.tsx` (constante), `web/src/team/testutil.tsx` (fixtures)
- Modify: `web/src/team/pages/Board.tsx:53`, `web/src/team/pages/CardPage.tsx:94-128`, `web/src/team/App.tsx:42`, `web/src/team/pages/Admin.tsx:233-246`
- Test: `web/src/team/pages/Board.test.tsx`, `CardPage.test.tsx`, `Admin.test.tsx`, `web/src/team/App.test.tsx`

**Interfaces:**
- Consumes: `GET /api/me` com `can`, e `dev.cost_restricted` e `sessions[].cost_restricted` (Tasks 2 e 3).
- Produces:

```ts
// types.ts
export type Action = 'planejar_sprint' | 'editar_sprint' | 'iniciar_sprint' | 'encerrar_sprint' | 'editar_backlog'
  | 'editar_criterios' | 'marcar_criterio' | 'estimar' | 'pedir_estimativa' | 'aceitar' | 'devolver' | 'reabrir'
  | 'cancelar' | 'editar_epico' | 'editar_marcos' | 'configurar_time'
export interface Me extends Member { can: Action[] }
// DevSession e DevFields ganham cost_restricted: boolean
// ui.tsx
export const CUSTO_RESTRITO = 'custo visível só ao dono e ao admin'
export const pode = (me: Me | undefined, a: Action) => !!me?.can.includes(a)
// testutil.tsx
export const CAN_MEMBRO: Action[]  // as 15 de membro, na ordem da API
export const CAN_ADMIN: Action[]   // CAN_MEMBRO + 'configurar_time' na posição da API
// ana ganha can: CAN_ADMIN; beto ganha can: CAN_MEMBRO; dev ganha cost_restricted: false
```

- **Board.** Com `card.dev.cost_restricted`, o cartão mostra `CUSTO_RESTRITO` no lugar do valor.
- **CardPage.** No bloco "Do dev", com `d.cost_restricted`, aparece `Custo: custo visível só ao dono e ao admin`, e `has` passa a considerar a marca. A linha da sessão restrita não mostra tokens nem custo, e o comportamento atual já cobre isso porque `cost_usd` vem nulo.
- **App.** O link "Time" aparece com `me.data.role === 'admin' || pode(me.data, 'configurar_time')`.
- **Admin.**
  - O bloco "Configurações do time" aparece por `pode(me, 'configurar_time')`.
  - "Membros", "Projetos" e "Dispositivos" continuam por `role === 'admin'`, porque ficam fora da camada.
  - A página mostra "Só administradores acessam esta página." só quando o membro não tem nenhum dos dois.

- [ ] **Step 1: Escrever os testes que falham**
  - `Board.test.tsx` › `it('custo restrito aparece como aviso, sem valor')`: `card({ dev: { ...dev, cost_restricted: true } })` mostra `getByText('custo visível só ao dono e ao admin')`, e `queryByText(/US\$/)` é null.
  - `CardPage.test.tsx` › `it('custo restrito no bloco Do dev e sessão sem tokens')`. O dev tem `cost_restricted: true` e uma sessão `{ agent: 'claude', model: 'opus', ..., input: null, output: null, cache_read: null, cache_write: null, cost_usd: null, cost_restricted: true }`. A tela mostra `getByText('Custo: custo visível só ao dono e ao admin')`, e `queryByText(/tokens/)` é null.
  - `App.test.tsx` › `it('link Time aparece por can, não por papel')`: `{ ...beto, can: [...CAN_MEMBRO, 'configurar_time'] }` mostra o link `Time`; `beto` não mostra.
  - `Admin.test.tsx` › `it('membro com configurar_time vê só a configuração do time')`: aparece a região `Configurações do time`, e `queryByRole('region', { name: 'Membros' })` é null.

- [ ] **Step 2: Rodar e ver falhar**

Run: `pnpm -C web test --run src/team`
Expected: FAIL nos quatro testes novos.

- [ ] **Step 3: Implementar** o que está nas Interfaces.

- [ ] **Step 4: Rodar a web inteira, o build e o `make test`**

Run: `pnpm -C web test --run && pnpm -C web build && make test`
Expected: PASS. **A Parte A está pronta para revisão e merge.**

- [ ] **Step 5: Commit**

```bash
git add web/src/team/
git commit -m "fix(team-web): custo restrito no board e no card, e Time por can (NAC-53)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

# Parte B: modelo de produto e backlog (bloqueada pelo NAC-88)

As tarefas desta parte assumem, do NAC-88:

- em `store.Card`: `Type string` (`epico`, `historia`, `tarefa`, `bug`), `ParentID *int64` (épico), `Priority` e `Points *float64`;
- os mesmos campos em `NewCard` e `CardPatch`;
- toda mudança de `points` gravada em `card_changes` com `field = "points"`.

### Task 5: Migração única da camada, com reconstrução de `cards` sem FK

**Files:**
- Modify: `internal/team/store/store.go` (marcador, `applyWithoutFK`, `migrateUpTo`)
- Create: `internal/team/store/migrations/NNN_scrum.sql`, em que NNN é o próximo número livre depois das migrações do NAC-88 e do NAC-89 que já estiverem no `main`
- Test: `internal/team/store/migrate_scrum_test.go`

**Interfaces:**
- Produces: as tabelas e colunas da spec, seção "Dados", menos `estimates` (fatia 5). Os nomes são exatamente os da spec:
  - em `settings`: `po_member_id`, `timezone` (padrão `'America/Sao_Paulo'`), `sprint_days` (padrão 14) e `forecast_mode` (CHECK em `nenhuma`, `pontos` e `ai_first`, padrão `'nenhuma'`);
  - em `questions`: `asked_at`;
  - em `cards`: `backlog_at`, `backlog_by`, `backlog_rank` (REAL), `story_id`, `local_key` (padrão `''`), `accepted_at`, `accepted_by`, `created_via` (padrão `''`), `epic_color` (padrão `''`) e `target_sprint`, com `project_id` passando a aceitar NULL (D28);
  - `sprints`, com os índices únicos parciais `WHERE state='planejado'` e `WHERE state='ativo'`;
  - `sprint_items`, com o índice único parcial em `card_id WHERE removed_at IS NULL`;
  - `criteria`, `milestones` e `milestone_epics`.
- `store.go` copia de `internal/store/store.go:91-197` três coisas: a constante `noForeignKeysMarker = "-- nobre:foreign_keys=off"`, `applyWithoutFK` (conexão dedicada, `PRAGMA foreign_keys=OFF`, `BEGIN IMMEDIATE`, corpo, `foreign_key_check` e `COMMIT`) e `migrateUpTo(limit int)`. `migrate()` vira `migrateUpTo(math.MaxInt)`.
- **Cards da web que já existem (decisão deste plano, P10).** A migração aplica a R1 a eles: todo card com `owner_device_id IS NULL AND canceled_at IS NULL` vira item, com `backlog_at = created_at`, `backlog_by = created_by` e `backlog_rank` pela ordem de `created_at, id`. Cards que vieram de dispositivo ficam avulsos.
- A migração começa com o marcador. Ela recria `cards` (criar `cards_new`, copiar com os mesmos ids, `DROP`, `RENAME`) com todas as colunas de `001`, `002` e do NAC-88, mais as novas. Depois recria os índices `idx_cards_project`, `idx_cards_assignee`, `idx_cards_device_local` (parcial) e os do NAC-88, e cria `idx_cards_story(story_id)`.

- [ ] **Step 0: Conferir o NAC-88 no `main`**

Run: `ls internal/team/store/migrations/ && grep -n "points\|parent_id\|priority\|type" internal/team/store/migrations/*.sql && grep -n "Points\|ParentID\|Type " internal/team/store/cards.go`
Expected: as colunas e os campos existem. Se faltar algum, **pare**: a Parte B continua bloqueada. Se os nomes forem outros, troque-os nas Interfaces das Tasks 5 a 14 antes de seguir.

- [ ] **Step 1: Escrever os testes que falham**
  - `TestMigracaoScrum_PreservaCards`:
    - abra um banco com `migrateUpTo(NNN-1)` e insira membro, projeto, dispositivo, um card sincronizado (`owner_device_id`, `local_card_id`), `card_changes` e uma pergunta;
    - rode `migrate()` e confira o mesmo `id`, a mesma `key`, `owner_device_id` e `dev_json`;
    - confira que `PRAGMA foreign_key_check` não traz nada, que `PRAGMA foreign_keys` vale 1 e que `idx_cards_device_local` está em `sqlite_master`;
    - confira que inserir um card com `project_id` NULL funciona e que uma `key` repetida dá erro.
  - `TestMigracaoScrum_Unicos`:
    - um segundo sprint `planejado` dá erro, e um segundo `ativo` também;
    - uma segunda linha aberta em `sprint_items` para o mesmo card dá erro, e com `removed_at` preenchido passa;
    - `forecast_mode = 'x'` dá erro.
  - `TestMigracaoScrum_Padroes`: `settings` vem com `timezone = 'America/Sao_Paulo'`, `sprint_days = 14` e `forecast_mode = 'nenhuma'`.
  - `TestMigracaoScrum_CardsDaWebViramItens`. Antes da migração há três cards da web (sem `owner_device_id`), um deles cancelado, e um card sincronizado. Depois dela:
    - os dois da web não cancelados têm `backlog_at = created_at`, `backlog_by = created_by` e `backlog_rank` 1 e 2, na ordem de `created_at` e depois `id`;
    - o cancelado e o sincronizado ficam com `backlog_at` nulo.
- [ ] **Step 2: Run** `go test ./internal/team/store/ -run MigracaoScrum`. Expected: FAIL.
- [ ] **Step 3: Implementar** o runner e a migração.
- [ ] **Step 4: Run** `go test ./internal/team/... ./cmd/nobre-team/`. Expected: PASS. O `project_id` nulo ainda não aparece na API: o `scanCard` muda na Task 8.
- [ ] **Step 5: Commit** `feat(team): migração da camada Scrum com cards recriada sem FK (NAC-53)`, com a linha `Co-Authored-By`.

### Task 6: Configuração do time (PO, fuso e duração do sprint)

**Files:**
- Modify: `internal/team/store/store.go` (configuração), `internal/team/api/admin.go` (GET e PUT `/api/settings`), `cmd/nobre-team/main.go` (`import _ "time/tzdata"`, para o fuso funcionar sem zoneinfo no sistema)
- Modify: `web/src/team/pages/Admin.tsx` (`SettingsForm` vira "Configuração do time"), `web/src/team/queries.ts` (`TeamSettings`)
- Test: `internal/team/store/store_test.go`, `internal/team/api/api_test.go`, `web/src/team/pages/Admin.test.tsx`

**Interfaces:**
- Consumes: `configurar_time` por `s.allow` (Task 2) e as colunas de `settings` (Task 5).
- Produces:

```go
type TeamConfig struct {
	POMemberID   *int64
	Timezone     string
	SprintDays   int
	ForecastMode string
}
func (s *Store) TeamConfig() (TeamConfig, error)
func (s *Store) SetTeamConfig(c TeamConfig) error
```

- `GET /api/settings` acrescenta `po_member_id`, `timezone`, `sprint_days` e `forecast_mode`.
- `PUT /api/settings` continua exigindo `name` e `key_prefix` e aceita, opcionais:
  - `po_member_id`: `json.RawMessage`; ausente não mexe e `null` limpa;
  - `timezone`: `*string`;
  - `sprint_days`: `*int`.
  - `forecast_mode` não é aceito nesta fatia. O decode estrito recusa o campo, e ele entra na fatia 3.
- Erros (400):
  - fuso que `time.LoadLocation` recusa: `fuso inválido`;
  - `sprint_days` fora de 1 a 60: `a duração do sprint deve ser de 1 a 60 dias`;
  - PO inexistente ou removido: `esse membro foi removido e não pode ser PO`.
- Web: o bloco tem o título e o `aria-label` "Configuração do time" e os campos nome, prefixo, PO (select com os membros não removidos e "sem PO"), fuso (input de texto) e duração do sprint em dias (number). O bloco aparece por `pode(me, 'configurar_time')`. Os testes que procuram a região "Configurações do time", entre eles o da Task 4, passam a procurar o nome novo.

- [ ] **Step 1: Escrever os testes que falham**
  - Go:
    - `TestSettings_ConfigDoTime`: o admin grava PO, fuso `America/Manaus` e 10 dias, e o GET devolve os três.
    - `TestSettings_ConfigInvalida`: as três frases de erro acima. O membro removido é criado com `RemoveMember`.
    - `TestSettings_ForecastModeRecusado`: 400 `JSON inválido`.
  - Web: `it('salva PO, fuso e duração')`. O `PUT /api/settings` recebe `{ name, key_prefix, po_member_id: 2, timezone: 'America/Manaus', sprint_days: 10 }`.
- [ ] **Step 2: Run** `go test ./internal/team/... && pnpm -C web test --run src/team/pages/Admin.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar** o que está nas Interfaces.
- [ ] **Step 4: Run** os mesmos comandos. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): configuração do time com PO, fuso e duração do sprint (NAC-53)`, com a linha `Co-Authored-By`.

### Task 7: Regras puras de produto (pronto, ordem e datas)

**Files:**
- Create: `internal/team/scrum/ready.go`, `rank.go`, `sprint.go`
- Test: `ready_test.go`, `rank_test.go`, `sprint_test.go`, todos em `internal/team/scrum/`

**Interfaces:**
- Produces:

```go
// D11: "como… quero… para…", sem diferença de maiúsculas, vírgula opcional.
func IsUserStory(goal string) bool // regex (?is)^\s*como\b.+\bquero\b.+\bpara\b.+

type ReadyInput struct {
	Type         string // historia | tarefa | bug
	Goal         string
	Criteria     int     // critérios não removidos
	Points       *float64
	HasProject   bool
	ForecastMode string // nenhuma | pontos | ai_first
}
type ReadyCheck struct {
	Label string `json:"label"`
	OK    bool   `json:"ok"`
}
type ReadyState struct {
	Ready  bool          `json:"ready"`
	Text   string        `json:"text"` // "pronta" ou o texto da primeira condição que falha
	Tone   string        `json:"tone"` // "verde" | "cinza" | "amarela"
	Checks [4]ReadyCheck `json:"checks"`
}
func Ready(in ReadyInput) ReadyState

// RankEnd: fim do backlog (max+1; sem itens, 1).
func RankEnd(max *float64) float64
// RankBetween: meio entre prev e next (nil = ponta). renumber = true quando a distância
// entre os vizinhos é menor que 1e-6; aí o chamador renumera o backlog 1..n na transação.
func RankBetween(prev, next *float64) (rank float64, renumber bool)

// SprintDates: start = data de now no fuso; end = start + days - 1. Formato AAAA-MM-DD.
func SprintDates(now time.Time, loc *time.Location, days int) (start, end string)
```

A tabela de pronto, com a ordem e os textos da spec (Tela 2):

| # | condição | texto quando falha | tom |
|---|---|---|---|
| 1 | objetivo preenchido; em `historia`, `IsUserStory` | `em refinamento` | cinza |
| 2 | `Criteria >= 1` | `falta critério de aceite` | amarela |
| 3 | `Points != nil` (no `ai_first` passa sempre) | `falta estimativa` | amarela |
| 4 | `HasProject` | `falta escolher o projeto` | amarela |

- Os rótulos de `Checks` (decisão deste plano) são:
  1. `Objetivo no formato como… quero… para…` em `historia`, ou `Objetivo preenchido` nos outros tipos;
  2. `Pelo menos um critério de aceite`;
  3. `Estimativa em pontos`;
  4. `Projeto escolhido`.
- Com tudo passando: `Ready` true, `Text` "pronta" e `Tone` "verde".

- [ ] **Step 1: Escrever os testes que falham**
  - `TestIsUserStory`:
    - verdadeiros: "Como dev, quero X, para Y", "como dev quero x para y" e "COMO DEV QUERO X PARA Y";
    - falsos: "Quero X", "Como dev quero X" e "".
  - `TestReady_PrimeiraQueFalhaDecide`:
    - uma história com objetivo fora do formato e sem critério dá "em refinamento", cinza;
    - uma tarefa com objetivo "Corrigir login" e sem critério dá "falta critério de aceite";
    - sem pontos, no modo `nenhuma`, dá "falta estimativa", e no `ai_first` passa;
    - sem projeto dá "falta escolher o projeto";
    - tudo certo dá "pronta" verde, com os 4 `Checks` OK.
  - `TestRankBetween`:
    - `(nil, nil)` dá 1;
    - `(1, 2)` dá 1.5;
    - `(nil, 1)` dá 0;
    - `(2, nil)` dá 3;
    - `(1, 1+5e-7)` dá `renumber == true`.
  - `TestSprintDates_FusoDoTime` (Review Focus 4): `now = 2026-12-01T02:00:00Z`, `America/Sao_Paulo`, 14 dias dão `"2026-11-30"` e `"2026-12-13"`. Com `UTC` dão `"2026-12-01"` e `"2026-12-14"`.
- [ ] **Step 2: Run** `go test ./internal/team/scrum/`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/scrum/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): estado de pronto, ordem do backlog e datas do sprint (NAC-53)`, com a linha `Co-Authored-By`.

### Task 8: Item no store e na API (R1, critérios e colar markdown)

**Files:**
- Modify: `internal/team/store/cards.go` (campos novos, `CreateCard`, `PatchCard`), `internal/team/api/cards.go` (createCard, patchCard, parseMarkdown, markdown), `internal/team/api/server.go` (`rotasCamada`)
- Create: `internal/team/store/criteria.go`
- Modify: `internal/team/cardmd/cardmd.go` (`Fields`, `Parse`, `Render` com o projeto nulo)
- Test: `internal/team/store/criteria_test.go`, `internal/team/store/store_test.go`, `internal/team/cardmd/cardmd_test.go`, `internal/team/api/item_test.go`

**Interfaces:**
- Consumes: os campos do NAC-88, `scrum.EditarBacklog`, `EditarCriterios`, `Estimar`, `EditarEpico` e `s.allow` (Task 2), e `scrum.RankEnd` (Task 7).
- Produces:

```go
// store.Card ganha (JSON snake_case):
ProjectID    *int64     // era int64; nulo só em item sem projeto (D28)
BacklogAt    *time.Time // backlog_at
BacklogBy    *int64
BacklogRank  *float64
StoryID      *int64
AcceptedAt   *time.Time
AcceptedBy   *int64
CreatedVia   string
EpicColor    string
TargetSprint *int
IsItem       bool `json:"is_item"` // backlog_at != nil && story_id == nil

// NewCard ganha:
ProjectID    *int64   // era int64
Criteria     []string // cada um até MaxText, no máximo MaxListItems
SprintID     *int64   // nil = Backlog
CreatedVia   string   // Claude | ChatGPT | Gemini | Copilot | outro | ""
Origin       string   // "web" | "markdown"
EpicColor    string
TargetSprint *int
// CardPatch ganha: ProjectID **int64, EpicColor *string, TargetSprint **int

type Criterion struct {
	ID            int64      `json:"id"`
	Pos           int        `json:"pos"`
	Text          string     `json:"text"`
	CheckedAt     *time.Time `json:"checked_at"`
	CheckedBy     *int64     `json:"checked_by"`
	CheckedOrigin string     `json:"checked_origin"`
	Note          string     `json:"note"`
}
type CriterionInput struct {
	ID   *int64 `json:"id"`
	Text string `json:"text"`
}
func (s *Store) Criteria(cardID int64) ([]Criterion, error)
// SetCriteria recebe a lista completa na ordem: id presente edita, ausente cria, id que
// sumiu ganha removed_at. Grava card_changes "criteria" ("N critérios"). Só em item.
func (s *Store) SetCriteria(key string, list []CriterionInput, by int64, origin string, at time.Time) ([]Criterion, error)

// cardmd.Fields ganha:
Criteria []string
Points   *float64
Type     string // historia | tarefa | bug, ou ""
Epic     string
```

**Regras:**

- **R1 no `CreateCard`.** Card criado por produto que não é `epico` nasce item. Ele grava `backlog_at = at`, `backlog_by = by` e `backlog_rank = RankEnd(max)`, e insere os critérios em `pos` 0..n-1.
  - Com `SprintID`, põe o item no sprint pela mesma regra da Task 10, na mesma transação.
  - Projeto nulo só é aceito em item. Fora disso: 400 `escolha um projeto`.
- **D17 (`done_when` num item).**
  - Um item não usa o texto `done_when`. `POST` e `PATCH` de item com `done_when` não vazio dão 400 `num item, o pronto quando vira critérios de aceite`.
  - Em item, `cardmd.Render` gera a seção "Pronto quando" a partir dos critérios, com `- [x]` para os marcados e `- [ ]` para os demais, na ordem de `pos`. A assinatura passa a ser `Render(c store.Card, project *store.Project, members map[int64]store.Member, qs []store.Question, criteria []store.Criterion) string`, e o projeto nulo omite a linha do projeto.
  - Card que não é item continua como hoje.
- **Validações (400):**
  - `created_via` fora da lista: `assistente desconhecido`;
  - `epic_color` fora da paleta: `cor de épico inválida`. A paleta tem 8 cores (decisão deste plano): `azul`, `verde`, `roxo`, `laranja`, `rosa`, `ciano`, `amarelo` e `cinza`. Vazio quer dizer automática;
  - `target_sprint < 1`: `a meta deve ser um número de sprint`;
  - critérios em card que não é item: `critérios só em item`.
- **`origin`.** `markdown` grava `created_origin = markdown`. A web só manda `web` ou `markdown`; qualquer outro valor dá 400 `origem inválida`.
- **Política, chamada depois do `decode`, porque depende do corpo:**
  - `POST /api/cards`: `editar_epico` quando `type = epico`; senão `editar_backlog`.
  - `PATCH /api/cards/{key}`:
    - `estimar` quando o corpo traz `points`;
    - `editar_epico` quando traz `epic_color` ou `target_sprint`;
    - `editar_backlog` nos demais casos;
    - com mais de um grupo, chama `s.allow` para cada um.
- **Rota nova** em `rotasCamada`: `PUT /api/cards/{key}/criteria` (`editar_criterios`, com `s.allow` antes do `decode`), com corpo `[{id?, text}]`. Ela responde `{"criteria": [...]}`.
- **Regra geral para as rotas da tabela:** quando a ação não depende do corpo, `s.allow` vem antes do `decode`. Quando depende (POST e PATCH de card), vem logo depois do `decode` e antes de qualquer leitura ou escrita no store. O teste da política que recusa tudo manda o corpo `{}`, que todo `decode` aceita.
- **`GET /api/cards/{key}`** passa a trazer `"criteria"` (lista vazia fora de item).
- **`POST /api/markdown/parse`** devolve também `criteria`, `points`, `type` e `epic`. `Parse`:
  - lê `Pontos: N`, `Tipo: história|tarefa|bug` e `Épico: <nome>` nas linhas antes do primeiro título;
  - transforma cada item de lista (`-`, `*`, `- [ ]` ou `- [x]`) de "Pronto quando" num critério;
  - transforma texto sem lista num critério só.

- [ ] **Step 1: Escrever os testes que falham**
  - store:
    - `TestCreateCard_ItemNasceNoFimDoBacklog`: dois itens, com `rank` 1 e 2; `IsItem` verdadeiro, `BacklogBy` preenchido e `ProjectID` nil aceito.
    - `TestCreateCard_EpicoNaoEItem`.
    - `TestSetCriteria_CriaEditaReordenaRemove`: o removido some de `Criteria` e continua no banco com `removed_at`.
    - `TestSetCriteria_SoEmItem`.
  - cardmd:
    - `TestRender_ItemGeraProntoDosCriterios`: um item com os critérios "a" (marcado) e "b" tem "## Pronto quando", "- [x] a" e "- [ ] b", e não tem o texto de `done_when`.
    - `TestParse_CriteriosEMeta`: "Pontos: 3\nTipo: bug\nÉpico: Login\n# T\n## Pronto quando\n- a\n- [x] b" dá `Points` 3, `Type` "bug", `Epic` "Login" e `Criteria` {"a","b"}.
    - `TestParse_ProntoSemLista`: o texto inteiro vira um critério.
  - api:
    - `TestItem_CriarComCriteriosEPontos`;
    - `TestItem_ValidacoesDeOrigemCorEMeta`, com as frases acima;
    - `TestItem_PatchPontosUsaEstimar`: uma política que recusa só `estimar` dá 403 no PATCH com `points` e 200 no PATCH com `title`;
    - `TestItem_EpicoUsaEditarEpico`: uma política que recusa só `editar_epico` dá 403 no POST com `type: "epico"` e 201 no POST de história. Esse ramo não passa pelo corpo `{}` do teste que recusa tudo;
    - `TestItem_DoneWhenRecusadoEmItem`, com a frase acima;
    - `TestItem_PatchProjetoGravaHistorico`: o PATCH de `project_id` num item grava `card_changes` com `field = "project_id"`;
    - `TestItem_CriteriosPelaRota`.
  - A tabela de `TestCamada_PoliticaQueRecusaTudo` passa a cobrir a rota nova sozinha.
- [ ] **Step 2: Run** `go test ./internal/team/...`. Expected: FAIL.
- [ ] **Step 3: Implementar.** Os chamadores de `ProjectID` (`cardmd.Render`, `markdown`, `ListCards` com filtro de projeto, sync) passam a tratar o ponteiro. O `PATCH` de `project_id` grava `card_changes` com `field = "project_id"` (spec, "Histórico").
- [ ] **Step 4: Run** `go test ./internal/team/... ./cmd/nobre-team/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): item de produto com critérios, origem e colar markdown com critérios (NAC-53)`, com a linha `Co-Authored-By`.

### Task 9: Web: Nova história, Novo épico, "De qual assistente?" e critérios no card

**Files:**
- Modify: `web/src/team/pages/NewCard.tsx`, `web/src/team/PasteMarkdown.tsx`, `web/src/team/types.ts`, `web/src/team/pages/CardPage.tsx`
- Test: `web/src/team/pages/NewCard.test.tsx`, `web/src/team/pages/CardPage.test.tsx`, `web/src/team/pages/Board.test.tsx`

**Interfaces:**
- Consumes: `POST /api/cards`, `POST /api/markdown/parse`, `PUT /api/cards/{key}/criteria`, `GET /api/sprints?state=` (Task 10, só leitura; enquanto a Task 10 não chega, o mock dos testes basta) e `pode()` (Task 4).
- Produces:
  - `Parsed` ganha `criteria: string[]`, `points: number | null`, `type: string` e `epic: string`.
  - `Card` ganha os campos da Task 8, e `CardDetail` ganha `criteria: Criterion[]`.

**`/novo`** (título "Nova história"):

- **Tipo:** select com História (padrão), Tarefa, Bug e Épico. `?tipo=epico` já vem com Épico escolhido.
- **Item:**
  - título, objetivo e critérios de aceite (uma linha por critério);
  - pontos: number com `step=0.5` e `min=0`, e `datalist` com 1, 2, 3, 5, 8 e 13 (D22);
  - épico: select dos cards `type=epico`;
  - sprint: Backlog (padrão), mais o sprint planejado e o ativo, se existirem;
  - projeto: opcional, com a opção "sem projeto ainda";
  - responsável.
- **Épico:** nome (título), descrição (objetivo), cor (8 botões de rádio com o nome da cor como rótulo acessível) e meta em sprint (number opcional).
- **Botão Criar.** Fica desabilitado sem título. O botão fica desabilitado e o formulário não fecha enquanto o envio está pendente; o teste usa `gate()`.
- **Depois de criar,** vai para `/card/KEY`.
- **"De qual assistente?"** no `PasteMarkdown`:
  - select com Claude, ChatGPT, Gemini, Copilot, outro e "não dizer";
  - a escolha é lembrada em `localStorage['nobre-team:assistente']`, com leitura e escrita dentro de try/catch;
  - quando o formulário foi preenchido pela colagem, o corpo leva `origin: 'markdown'` e `created_via` (vazio com "não dizer").
- **CardPage, num item (`is_item`):** o campo "Pronto quando" (`done_when`) some (D17), e a seção "Critérios de aceite" lista os critérios.
  - Com `pode(me, 'editar_criterios')`, tem "Editar" (textarea com uma linha por critério), que manda a lista com os `id` dos que ficaram com o mesmo texto e tira `id` dos novos.

- [ ] **Step 1: Escrever os testes que falham**
  - `NewCard.test.tsx`:
    - `it('cria item com critérios, pontos, épico e sprint')`: o corpo do POST é `{ type: 'historia', title, goal, criteria: ['a','b'], points: 3, parent_id: 7, sprint_id: 4, origin: 'web' }`, sem `project_id`.
    - `it('?tipo=epico mostra cor e meta e cria épico')`: o corpo tem `type: 'epico'`, `epic_color: 'roxo'` e `target_sprint: 16`.
    - `it('colar preenche critérios e manda origem markdown com o assistente')`: com "Gemini" escolhido, o corpo leva `origin: 'markdown'` e `created_via: 'Gemini'`.
    - `it('lembra o assistente escolhido')`.
    - `it('Criar fica desabilitado com envio pendente')`, com `gate()`.
  - `CardPage.test.tsx` › `it('edita critérios do item')`: o PUT recebe `[{ id: 1, text: 'a' }, { text: 'novo' }]`.
  - `CardPage.test.tsx` › `it('item não mostra o campo Pronto quando')`.
  - `Board.test.tsx` › `it('item sem projeto aparece no Board dos agentes')`: com `card({ project_id: null, is_item: true })`, o cartão aparece em Backlog (D27) e o filtro de projeto não quebra.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/NewCard.test.tsx src/team/pages/CardPage.test.tsx src/team/pages/Board.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): nova história, novo épico e colar com assistente de origem (NAC-53)`, com a linha `Co-Authored-By`.

### Task 10: Planejar, editar, pôr e tirar item e iniciar sprint (R6 sem Encerrar)

**Files:**
- Create: `internal/team/store/sprints.go`, `internal/team/api/sprints.go`
- Modify: `internal/team/api/server.go` (`rotasCamada` e o `GET` de membro)
- Test: `internal/team/store/sprints_test.go`, `internal/team/api/sprints_test.go`

**Interfaces:**
- Consumes: `scrum.SprintDates` (Task 7), `TeamConfig` (Task 6), as colunas da Task 5, `IsItem` e `Points` (Task 8 e NAC-88), e `s.allow`.
- Produces:

```go
type Sprint struct {
	ID                   int64      `json:"id"`
	Number               int        `json:"number"`
	Name                 string     `json:"name"`
	Goal                 string     `json:"goal"`
	State                string     `json:"state"` // planejado | ativo | encerrado
	ScrumMasterID        *int64     `json:"scrum_master_id"`
	AIBudgetUSD          *float64   `json:"ai_budget_usd"`
	StartedAt            *time.Time `json:"started_at"`
	EndedAt              *time.Time `json:"ended_at"`
	StartDate            string     `json:"start_date"` // "" antes do Iniciar
	EndDate              string     `json:"end_date"`
	CommittedPoints      *float64   `json:"committed_points"`
	CommittedUnestimated *int       `json:"committed_unestimated"`
	DeliveredPoints      *float64   `json:"delivered_points"`
	CreatedAt            time.Time  `json:"created_at"`
	CreatedBy            int64      `json:"created_by"`
}
type SprintInput struct {
	Goal          string
	ScrumMasterID *int64
	AIBudgetUSD   *float64
}
type SprintPatch struct {
	Name, Goal    *string
	ScrumMasterID **int64
	AIBudgetUSD   **float64
}

func (s *Store) Sprints(state string) ([]Sprint, error) // "" = todos; ordem por number
func (s *Store) PlanSprint(in SprintInput, by int64, at time.Time) (Sprint, error)
func (s *Store) PatchSprint(id int64, p SprintPatch) (Sprint, error)
func (s *Store) StartSprint(id int64, at time.Time, loc *time.Location, days int) (Sprint, error)
func (s *Store) PutSprintItem(sprintID int64, key string, by int64, at time.Time) error
func (s *Store) RemoveSprintItem(sprintID int64, key string, by int64, at time.Time) error
```

**Regras e erros:**

- **Planejar.** O número é `max(number)+1`, ou 1, e o nome é `Sprint {n}`. Se já há um sprint planejado: 409 `já existe um sprint planejado`.
- **Iniciar.**
  - Só um sprint planejado. Outro estado: 409 `só um sprint planejado pode ser iniciado`.
  - Sem sprint ativo. Com um ativo: 409 `encerre o Sprint {n} antes`.
  - Grava `started_at = at` e as datas de `SprintDates` com o fuso e a duração do time.
  - Grava `committed_points` (soma dos pontos atuais, com nulo valendo 0) e `committed_unestimated`, e marca `committed = 1` nas linhas abertas.
  - Pode iniciar sem itens.
- **Pôr item.**
  - Só item aberto: não aceito, não cancelado e com `IsItem`. Senão: 400 `só itens abertos entram num sprint`.
  - Sprint encerrado: 409 `o sprint já foi encerrado`.
  - Item já em outro sprint: 409 `o item já está no Sprint {n}`.
  - Grava `card_changes` com `field = "sprint"` e `new = número do sprint`.
- **Tirar item.** Grava `removed_at`, `removed_by` e `removed_reason = 'backlog'`. O item volta ao topo do backlog (`backlog_rank = min - 1`) e o `card_changes` de `sprint` fica com `new = ""`.
- **`scrum_master_id` removido:** 400 `esse membro foi removido e não pode ser Scrum Master`.
- **Rotas:**
  - `GET /api/sprints?state=` fica fora da tabela, por ser leitura de membro.
  - Na tabela:
    - `POST /api/sprints` (`planejar_sprint`);
    - `PATCH /api/sprints/{id}` (`editar_sprint`);
    - `POST /api/sprints/{id}/start` (`iniciar_sprint`);
    - `PUT /api/sprints/{id}/items/{key}` e `DELETE /api/sprints/{id}/items/{key}` (`editar_backlog`).

- [ ] **Step 1: Escrever os testes que falham**
  - store:
    - `TestPlanSprint_NumeroENome`;
    - `TestPlanSprint_SoUmPlanejado`;
    - `TestStartSprint_CongelaComprometido`: itens de 3, 5 e sem pontos dão `committed_points` 8, `committed_unestimated` 1 e linhas com `committed = 1`;
    - `TestStartSprint_DatasNoFusoDoTime` (Review Focus 4): o relógio em `2026-12-01T02:00Z`, o fuso do time `America/Sao_Paulo` e 14 dias dão `start_date` "2026-11-30" e `end_date` "2026-12-13";
    - `TestStartSprint_RecusaComAtivo`;
    - `TestPlanejadoSemData`: `start_date` e `end_date` ficam "" até o Iniciar;
    - `TestPutSprintItem_SoItemAberto`: card avulso, épico, cancelado e aceito são recusados;
    - `TestRemoveSprintItem_VoltaAoTopo`.
  - api:
    - `TestSprints_CicloPelaAPI`: planejar, pôr dois itens, iniciar e conferir o `GET /api/sprints?state=ativo`;
    - `TestSprints_FrasesDeErro`.
  - A tabela da política que recusa tudo passa a cobrir as cinco rotas novas.
- [ ] **Step 2: Run** `go test ./internal/team/...`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/... ./cmd/nobre-team/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): planejar, montar e iniciar sprint (NAC-53)`, com a linha `Co-Authored-By`.

### Task 11: Leitura do backlog e mover (ordem fracionária)

**Files:**
- Create: `internal/team/store/backlog.go`, `internal/team/api/backlog.go`
- Modify: `internal/team/api/server.go` (`rotasCamada` e o `GET` de membro)
- Test: `internal/team/store/backlog_test.go`, `internal/team/api/backlog_test.go`

**Interfaces:**
- Consumes: `scrum.Ready`, `scrum.RankBetween` (Task 7), `Criteria` (Task 8), `Sprints`, `PutSprintItem` e `RemoveSprintItem` (Task 10), e `TeamConfig` (Task 6).
- Produces:

```go
type BacklogRow struct {
	Key          string           `json:"key"`
	Type         string           `json:"type"`
	Title        string           `json:"title"`
	Goal         string           `json:"goal"`
	Epic         *EpicRef         `json:"epic"`
	Points       *float64         `json:"points"`
	AssigneeID   *int64           `json:"assignee_id"`
	ProjectID    *int64           `json:"project_id"`
	Ready        scrum.ReadyState `json:"ready"`
	CreatedBy    int64            `json:"created_by"`
	CreatedOrigin string          `json:"created_origin"`
	CreatedVia   string           `json:"created_via"`
	BacklogBy    *int64           `json:"backlog_by"`
	OwnerName    string           `json:"owner_name"` // dono do dispositivo, para "aberto pelo agente da <dono>"
}
type EpicRef struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Color string `json:"color"`
}
type BacklogView struct {
	Planned *struct {
		Sprint Sprint       `json:"sprint"`
		Items  []BacklogRow `json:"items"`
	} `json:"planned"`
	Active *struct {
		Number int `json:"number"`
	} `json:"active"`
	Backlog []BacklogRow `json:"backlog"`
	Summary struct {
		Count  int     `json:"count"`
		Points float64 `json:"points"`
		Ready  int     `json:"ready"`
	} `json:"summary"`
	Origins  []string `json:"origins"`  // distintas dos itens abertos do backlog + "Web do time" sempre (D16)
	Velocity *float64 `json:"velocity"` // nil nesta fatia: não há sprint encerrado ("sem velocidade medida ainda")
}
func (s *Store) Backlog(mode string) (BacklogView, error)

type Move struct {
	Key       string  `json:"key"`
	BeforeKey *string `json:"before_key"`
	AfterKey  *string `json:"after_key"`
	SprintID  *int64  `json:"sprint_id"`
}
func (s *Store) MoveItem(m Move, by int64, at time.Time) error
```

**Regras:**

- **O que entra no backlog:** itens abertos (`IsItem`, sem aceite, sem cancelamento) que não estão em sprint aberto, em ordem de `backlog_rank`. Os itens do sprint planejado também vêm em ordem de `backlog_rank`, que é a ordem visual da spec.
- **Origens** (chips): `Claude · MCP`, `Gemini · markdown` e assim por diante. O formato é `{created_via} · {created_origin}`, e `web` vira "Web do time".
- **`MoveItem`:**
  - com `SprintID`, põe o item no sprint planejado (se ainda não está) e posiciona entre os vizinhos;
  - sem `SprintID`, tira o item do sprint planejado (se está) e posiciona no backlog;
  - item no sprint ativo: 409 `o item está no sprint ativo`;
  - `SprintID` que não é o planejado: 409 `só dá para arrastar para o sprint planejado`;
  - quando `RankBetween` pede renumeração, renumera o backlog inteiro em 1..n na mesma transação e calcula de novo.
- **Rotas:**
  - `GET /api/backlog` fica fora da tabela, por ser leitura de membro.
  - `POST /api/backlog/move` entra na tabela (`editar_backlog`).

- [ ] **Step 1: Escrever os testes que falham**
  - store:
    - `TestBacklog_OrdemEProntidao`: três itens, sendo um pronto e um sem critério. O resumo dá `count` 3 e `ready` 1, e as linhas vêm com o texto de pronto certo.
    - `TestBacklog_OrigensSempreComWebDoTime`.
    - `TestMoveItem_EntreVizinhos`.
    - `TestMoveItem_ParaOSprintEDeVolta`.
    - `TestMoveItem_RenumeraSemPerderOrdem` (Review Focus 5): 60 movimentos que põem sempre um item novo entre os mesmos dois vizinhos. No fim, a ordem lida é a esperada e os ranks são estritamente crescentes.
    - `TestMoveItem_RecusaSprintAtivo`.
  - api:
    - `TestBacklog_GetEMove`;
    - `TestBacklog_VelocidadeNulaSemSprintEncerrado`.
- [ ] **Step 2: Run** `go test ./internal/team/...`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/... ./cmd/nobre-team/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team): backlog ordenado com estado de pronto e mover entre backlog e sprint (NAC-53)`, com a linha `Co-Authored-By`.

### Task 12: Tela Backlog e planejamento (`/backlog`)

**Files:**
- Create: `web/src/team/pages/Backlog.tsx`, `web/src/team/origin.ts` (texto de origem, D16)
- Modify: `web/src/team/App.tsx` (rota), `web/src/team/types.ts` (`BacklogView`, `BacklogRow`, `Sprint`, `ReadyState`)
- Test: `web/src/team/pages/Backlog.test.tsx`, `web/src/team/origin.test.ts`

**Interfaces:**
- Consumes: `GET /api/backlog`, `POST /api/backlog/move`, `POST /api/sprints`, `PATCH /api/sprints/{id}`, `POST /api/sprints/{id}/start`, `PATCH /api/cards/{key}` (`points`), `pode()` e `useMembers`.
- Produces: `export function origemTexto(row: BacklogRow, membros: Map<number, Member>): string`. Os exemplos fixos da spec, Tela 2:
  - `criada por Ana no Claude, via MCP`
  - `criada por Ana pela web`
  - `colada de um markdown do Gemini`
  - `aberto pelo agente da Carla, aprovado por Ana`
  - `criada por Bruno pelo terminal (nobre team)`

**O que a tela mostra:**

- **Cabeçalho.**
  - A trilha "Produto / Backlog" e o título "Backlog e planejamento".
  - O subtítulo "Arraste histórias para o Sprint {n}. A estimativa do agente olha cards parecidos já entregues.", com o `n` do sprint planejado, ou do próximo número quando não há planejado.
  - Os botões "Colar markdown" e "Nova história" (para `/novo`), e "Novo épico" (para `/novo?tipo=epico`). Os três aparecem por `editar_backlog` ou `editar_epico`.
- **Bloco do próximo sprint.**
  - Título "Sprint {n} · próximo", **sem datas**.
  - Meta editável no próprio bloco, por `editar_sprint`.
  - Capacidade: "{X} pts · sem velocidade medida ainda" quando `velocity` é null.
  - "Iniciar sprint" aparece por `iniciar_sprint`. Fica desabilitado com sprint ativo, com a dica "encerre o Sprint {ativo} antes".
  - Sem sprint planejado, aparece "Planejar o próximo sprint", por `planejar_sprint`.
- **Bloco Backlog.**
  - O resumo "{count} histórias · {points} pts estimados · {ready} prontas".
  - O botão-alternância "Só prontas para sprint", com `aria-pressed`.
  - As linhas mostram tipo, chave (link para `/card/KEY`), título, origem, épico na cor, bolinha e texto de pronto, pontos ("8 pts" ou "?") e o avatar do responsável (ou "–").
- **Arrastar.** Usa HTML5 nativo (`draggable` e `onDrop`): backlog ↔ sprint planejado, e reordenar dentro de cada bloco. O drop calcula `before_key` e `after_key` pelos vizinhos.
- **Teclado e leitor de tela.** Cada linha tem o botão "⋯" (`aria-label="Ações de {KEY}"`), que abre um menu com "Mover para o Sprint {n}", "Voltar ao backlog", "Subir", "Descer", "Para o topo" e "Para o fim". Cada opção chama o mesmo `POST /api/backlog/move`.
- **Clique na linha.** Seleciona o item no painel de refinamento. O duplo clique abre `/card/KEY`.
- **Painel de refinamento.**
  - "Refinamento", a chave e o título.
  - O campo manual de pontos, por `estimar`, que salva com PATCH.
  - "Pedir estimativa ao agente do responsável", sempre desabilitado nesta fatia, com `title="disponível com a estimativa do agente"`.
  - "Pronta para sprint quando": os 4 `checks`, com ✓ ou !.
  - "De onde vêm as histórias": o texto do mock e os chips de `origins`.
- **Filtro "Propostas dos devs".** Fica fora desta fatia (fatia 5).

- [ ] **Step 1: Escrever os testes que falham**
  - `origin.test.ts`: os cinco textos acima, um caso cada.
  - `Backlog.test.tsx`:
    - `it('mostra o sprint planejado sem datas e a capacidade sem velocidade')`;
    - `it('Iniciar sprint fica desabilitado com sprint ativo e mostra a dica')`;
    - `it('menu ⋯ move para o sprint com before/after certos')`: o corpo é `{ key: 'TIME-3', sprint_id: 4, after_key: 'TIME-1' }`;
    - `it('Subir chama move com before_key do vizinho de cima')`;
    - `it('arrastar do backlog para o sprint chama move')`, com `fireEvent.dragStart` e `fireEvent.drop`;
    - `it('Só prontas para sprint filtra as linhas')`;
    - `it('pontos manuais salvam pelo PATCH')`;
    - `it('sem planejar_sprint em can não mostra Planejar o próximo sprint')`;
    - `it('Planejar fica desabilitado com envio pendente')`, com `gate()`.
- [ ] **Step 2: Run** `pnpm -C web test --run src/team/pages/Backlog.test.tsx src/team/origin.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): tela Backlog e planejamento com arrastar e menu de teclado (NAC-53)`, com a linha `Co-Authored-By`.

### Task 13: Barra lateral, rodapé e `GET /api/team-status`

**Files:**
- Modify: `web/src/team/App.tsx` (`Shell`), `internal/team/api/backlog.go` (`teamStatus`), `internal/team/api/server.go` (`GET` de membro), `internal/team/store/devices.go` (contagem)
- Test: `web/src/team/App.test.tsx`, `internal/team/api/backlog_test.go`

**Interfaces:**
- Consumes: `useSettings` (nome do time), `useMe`, `pode()` e `Deps.StaleAfter`.
- Produces:
  - `GET /api/team-status` responde `{"members": N, "devices_synced": M}`.
    - N conta os membros não removidos.
    - M conta os dispositivos não revogados com `last_seen_at` dentro de `StaleAfter` do `Now`.
  - `func (s *Store) TeamStatus(since time.Time) (members, devicesSynced int, err error)`.

**A barra lateral troca o `header` atual:**

- **Topo:** "NobreAI Cockpit", o subtítulo "time · servidor do time" e o nome do time (`settings.name`), sem menu (D3).
- **Seção "Produto":** Backlog (`/backlog`).
- **Seção "Engenharia":** Board dos agentes (`/`). O título do board passa de "Board" a "Board dos agentes", e o `App.test.tsx` muda junto.
- **Rodapé:**
  - "Time" (`/time`) aparece pela regra da Task 4;
  - nome do membro e "Sair";
  - bolinha verde com "servidor do time conectado" quando o último `GET /api/team-status` respondeu; senão, bolinha cinza com "sem conexão com o servidor do time". A rota recarrega a cada 30 s pelo react-query;
  - "{N} membros · {M} nobred sincronizados".
- **Ficam fora desta fatia:** Sprint ativo, Roadmap e Relatórios não aparecem na barra até as telas existirem (fatias 2 e 3), para não haver link morto (decisão deste plano). O redirecionamento de `/` para `/sprint` (D5) entra com a tela do sprint, na fatia 2.
- **Celular:** abaixo de 760 px a barra vira faixa de topo com rolagem horizontal, sem rolagem horizontal da página.

- [ ] **Step 1: Escrever os testes que falham**
  - Go: `TestTeamStatus_ContaMembrosEDispositivos`, com um membro removido, um dispositivo revogado e um sem notícia há 11 min fora da conta.
  - Web:
    - `it('barra lateral com Produto e Engenharia e nome do time')`;
    - `it('rodapé mostra conectado e contagem')`;
    - `it('rodapé mostra sem conexão quando team-status falha')`.
- [ ] **Step 2: Run** `go test ./internal/team/api/ -run TeamStatus && pnpm -C web test --run src/team/App.test.tsx`. Expected: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Run** `go test ./internal/team/... && pnpm -C web test --run src/team && pnpm -C web build`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(team-web): barra lateral de produto e engenharia com rodapé de conexão (NAC-53)`, com a linha `Co-Authored-By`.

### Task 14: Ponta a ponta do "Pronto quando" da fatia 1

**Files:**
- Test: `internal/team/api/fatia1_test.go` (novo)

**Interfaces:**
- Consumes: todas as rotas das Tasks 6, 8, 10 e 11.

- [ ] **Step 1: Escrever o teste**

`TestFatia1_MontaEIniciaSprint1`, só pela API, com os cookies do `env`:

1. O admin grava a configuração (PO Beto, `America/Sao_Paulo`, 14 dias).
2. O membro cria:
   - o épico "Login";
   - o item A: história "Como dev, quero entrar com Google, para não decorar senha", com 2 critérios, 3 pontos, o projeto do `env` e o épico;
   - o item B: tarefa com 1 critério, 5 pontos e projeto;
   - o item C: história sem critério.
3. `GET /api/backlog`: A e B estão "pronta", C está "falta critério de aceite" e o resumo é `ready` 2.
4. Planeja o sprint, move A e B com `POST /api/backlog/move` e `sprint_id`, e inicia.
5. Confere que `GET /api/sprints?state=ativo` traz `number` 1, `committed_points` 8, `start_date` e `end_date` preenchidos e no fuso, e que C continua no backlog.
6. Confere que o membro não pode `PUT /api/settings` e recebe 403 `só administradores podem configurar o time`.

- [ ] **Step 2: Run** `go test ./internal/team/api/ -run TestFatia1`. Expected: PASS. Se falhar, a falha aponta a tarefa que ficou devendo. Corrija lá, não neste teste.
- [ ] **Step 3: Run** `make test && pnpm -C web build`. Expected: PASS.
- [ ] **Step 4: Commit** `test(team): ponta a ponta da fatia 1 do Scrum, montar e iniciar o Sprint 1 (NAC-53)`, com a linha `Co-Authored-By`.

---

## Decisões deste plano

Cada uma é uma decisão do agente, e o usuário pode mudar. P1, P6 e P10 foram aprovadas pelo usuário em 2026-12-02.

- **P1.** `POST /api/cards/{key}/approve` passa pela ação `aceitar`. A lista fechada da R9 não tem "aprovar", e aprovar a revisão de um card é uma decisão de produto da mesma família do aceite. Hoje qualquer membro pode, então o comportamento não muda.
- **P2.** `cost_restricted` vai no card (`dev.cost_restricted`) e em cada sessão (`sessions[].cost_restricted`). A sessão chega pelo tipo `store.SessionView`, sem tocar no `syncproto`.
- **P3.** Ask, answer, parse de markdown e aprovação de dispositivo ficam fora da política: não estão na lista fechada da R9. A página Time continua com membros, projetos e dispositivos por papel, porque estão fora da camada. Só a configuração do time vai por `can`.
- **P4.** A política só vê papel e donos. Um card sem dono é recusado a quem não é admin, por segurança. Hoje todo card com `dev_json` tem dono, porque `owner_device_id` nunca é apagado e dispositivos não são removidos.
- **P5.** A paleta de 8 cores dos épicos tem nomes fixos (azul, verde, roxo, laranja, rosa, ciano, amarelo, cinza). Os tons ficam na web.
- **P6.** A barra lateral só mostra telas que existem. Sprint ativo, Roadmap e Relatórios entram com as fatias 2 e 3, e o D5 entra na fatia 2.
- **P7.** O "Novo épico" fica no cabeçalho do Backlog e abre `/novo?tipo=epico` até a tela Roadmap existir.
- **P8.** Nesta fatia, um item sem critério ganha critérios pela página do card (`/card/KEY`). A página da história é da fatia 2.
- **P9.** `sprint_days` aceita de 1 a 60. `forecast_mode` existe no banco, mas a API só aceita mudá-lo na fatia 3.
- **P10.** Na migração, os cards da web que não foram cancelados viram itens no fim do backlog, pela ordem de criação (R1 aplicada ao que já existe). A alternativa era deixá-los de fora do Backlog até o "Trazer para o backlog" da fatia 2.
- **P11.** `POST /api/cards` com `type = epico` usa a ação `editar_epico`. Item e card usam `editar_backlog`, como a R9 cita.
