# Campos de produto no servidor do time (NAC-88 parte 1): plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** dar ao card do servidor do time tipo, épico, prioridade, pontos e labels. Eles chegam do dev pelo retrato e são editados pela web nos cards da web. Com isso, a Parte B da fatia 1 do Scrum (NAC-53) fica destravada.

**Architecture:**
- **Validação:** as regras já existem no Cockpit local, em `internal/domain/hierarchy.go` (`ValidType`, `ValidPriority`, `NormalizeLabels`, `ValidPoints`, `CheckHierarchy`, `EpicColumn`, `EpicManualMove`). O servidor reaproveita essas funções e não escreve outras.
- **Store do time:** ganha as colunas, o histórico e a regra de dono. A API só traduz JSON.
- **Retrato:** ganha cinco campos opcionais. O nobred preenche esses campos, e uma migração local nova suja a fila quando eles mudam.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + Vitest + @tanstack/react-query.

**Spec:** `docs/superpowers/specs/2026-12-02-campos-de-produto-no-servidor-design.md`, aprovada pelo usuário em 2026-12-02. O consumidor destes nomes é a Parte B de `docs/superpowers/plans/2026-12-01-scrum-fatia-1.md`.

## Global Constraints

- Textos de tela, erros da API, comentários e mensagens de commit em português do Brasil, curtos. Nunca chamar o servidor do time de "hub".
- Toda mensagem de commit leva `(NAC-88)` no título e termina com `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`, separada por uma linha em branco.
- **Nomes fixos (a Parte B do NAC-53 depende deles).**
  - Em `store.Card` e no JSON: `Type string` (`type`), `ParentID *int64` (`parent_id`), `Priority string` (`priority`), `Points *float64` (`points`) e `Labels []string` (`labels`).
  - Os mesmos campos em `store.NewCard` e `store.CardPatch`.
  - Toda mudança de pontos vai para `card_changes` com `field = "points"`.
- **Valores.**
  - Tipos: `epico`, `historia`, `tarefa`, `bug`, com padrão `tarefa`.
  - Prioridades: `mais_alta`, `alta`, `media`, `baixa`, `mais_baixa`, com padrão `media`.
  - Pontos: ≥ 0, aceita 0.5; nulo = sem pontos.
  - Labels: as regras de `domain.NormalizeLabels`, no máximo `syncproto.MaxListItems` por card.
- **Regra de dono (spec).**
  - Card do dispositivo é o que tem `owner_device_id` não nulo, mesmo desligado ou com o aparelho revogado.
  - Nesse card, um `PATCH` que muda tipo, épico, prioridade, pontos ou labels recebe 409 com a frase exata `tipo, épico, prioridade, pontos e labels deste card vêm do dev`.
  - Na tela, esses campos ficam só leitura, com a frase exata `vem do dev; muda no Cockpit dele`.
- **O retrato vence** nos cinco campos de um card do dispositivo. Não há data por campo.
- **Campo ausente no retrato** (nil) não muda nada no servidor.
- **Migrações.**
  - Servidor: `internal/team/store/migrations/003_campos_produto.sql`, só com `ALTER TABLE ... ADD COLUMN` e `CREATE TABLE`/`CREATE INDEX`. Não recriar `cards`: a Task 5 do NAC-53 recria a tabela depois.
  - Local: `internal/store/migrations/025_team_campos_produto.sql`.
  - Os dois números são os próximos livres no `main` em 2026-12-02. Se outro card entrar antes com o mesmo número, renumere na hora do merge. O Jira (NAC-54) e o plano do NAC-78 já pediam a 025 local, e quem entrar depois renumera.
  - Nunca editar `001`, `002` (servidor) nem `024` (local).
- **Modo C do NAC-82:** nenhum `strftime`, `julianday` ou `json_extract` no SQL. Horários com `fmtTime`.
- **Ações da política (NAC-53):** `createCard` e `patchCard` passam por `s.allow` com `scrum.EditarEpico` quando o card é ou vira `epico`, e com `scrum.EditarBacklog` nos outros casos.
- **Comandos de teste.**
  - Servidor: `go test ./internal/team/... ./cmd/nobre-team/`.
  - Local: `go test ./internal/store/ ./internal/teamsync/`.
  - Web: `pnpm -C web test --run src/team`.
  - Antes do merge: `make test` e `pnpm -C web build`.

## Review Focus

1. **nobred antigo** manda retrato sem os campos novos. O card no servidor mantém tipo, prioridade, pontos, labels e épico. Teste na Task 3.
2. **Filha enviada antes do épico** ganha o épico no servidor depois que ele sobe, sem ação do dev. Teste de ponta a ponta na Task 5.
3. **Valor inválido no retrato**, como tipo `xyz`, pontos -1 ou label com espaço, mantém o valor anterior daquele campo, e o resto do retrato entra. Teste na Task 3.
4. **Filha cancelada** deixa de contar na coluna do épico da web. Cancelar uma filha recalcula o épico. Teste na Task 2.
5. **Pontos 0 e "sem pontos" são diferentes** no histórico: `"0"` versus `""`. Testes nas Tasks 2 e 3.

## Decisões deste plano

São do Claude e o usuário pode mudar.

- **P1.** Um card da web não entra num épico do dispositivo: `parent_id` apontando para um épico com `owner_device_id` dá 409 `este épico vem do dev; só cards do dev entram nele`. Sem isso, o servidor recalcularia a coluna de um épico que o retrato sobrescreve. A spec não fala desse caso.
- **P2.** No histórico, `parent_id` grava a chave do épico (`PRD-12`), não o id. `labels` grava a lista ordenada separada por vírgula, e a lista vazia vira `""`. O id muda de banco para banco, e a chave é o que a tela mostra.
- **P3.** O épico da web só muda de coluna pelas regras de `domain.EpicManualMove`. Na web do time, aprovar e devolver são as únicas mudanças manuais de coluna:
  - aprovar um épico em Revisão leva a Concluído, e o domínio exige todas as filhas concluídas;
  - devolver um épico é recusado com `ErrConflict` e a frase do domínio, `a coluna do épico segue as filhas`, porque devolver leva a Pausado e o épico nunca fica pausado.
- **P4.** Os cards da web não mudam de coluna sozinhos enquanto não existe a descida: só aprovar, devolver e cancelar mudam. Por isso a coluna do épico da web muda, na prática, quando uma filha entra, sai ou é cancelada. Os testes preparam as colunas das filhas por SQL.

---

## Mapa de arquivos

| arquivo | responsabilidade | tarefas |
|---|---|---|
| `internal/team/store/migrations/003_campos_produto.sql` (novo) | colunas, `card_labels`, índice | 1 |
| `internal/team/store/cards.go` | campos no `Card`, leitura, `CreateCard`, `PatchCard`, histórico, regra de dono | 1, 2 |
| `internal/team/store/hierarchy.go` (novo) | validação contra o banco, recálculo da coluna do épico da web, filhas | 2 |
| `internal/team/store/sync.go` | aplicar os campos do retrato | 3 |
| `internal/team/syncproto/syncproto.go` | campos novos no `Snapshot`, tipo `OptPoints` | 3 |
| `internal/team/api/cards.go` | entrada e saída dos campos, ação `editar_epico` | 4 |
| `internal/teamsync/snapshot.go` | preencher os campos e o `EpicKey` | 5 |
| `internal/store/migrations/025_team_campos_produto.sql` (novo) | gatilhos que sujam a fila | 5 |
| `web/src/team/types.ts`, `ui.tsx`, `pages/Board.tsx`, `pages/CardPage.tsx`, `pages/NewCard.tsx`, `testutil.tsx` | mostrar e editar | 6 |
| `CHANGELOG.md` | entrada do NAC-88 | 6 |

---

### Task 1: Migração do servidor e leitura dos campos

**Files:**
- Create: `internal/team/store/migrations/003_campos_produto.sql`
- Modify: `internal/team/store/cards.go` (`Card`, `cardCols`, `scanCard`, `fill`, `ListCards`, `cardByKey`)
- Test: `internal/team/store/campos_test.go` (novo)

**Interfaces:**
- Produces:

```go
// store.Card ganha, logo depois de Column:
Type      string   `json:"type"`
ParentID  *int64   `json:"parent_id"`
ParentKey string   `json:"parent_key"` // "" sem épico
Priority  string   `json:"priority"`
Points    *float64 `json:"points"`
Labels    []string `json:"labels"`   // nunca nil: [] sem labels, em ordem alfabética
// Só no épico, e só em Card(key) (o detalhe); na lista fica nil (omitido):
Children  []Child  `json:"children,omitempty"`

type Child struct {
	Key    string        `json:"key"`
	Title  string        `json:"title"`
	Column domain.Column `json:"column"`
	Points *float64      `json:"points"`
}
// labelsOf(q querier, ids []int64) (map[int64][]string, error): uma consulta só para a lista.
```

- A migração:
  - `type TEXT NOT NULL DEFAULT 'tarefa' CHECK (type IN ('epico','historia','tarefa','bug'))`;
  - `parent_id INTEGER REFERENCES cards(id)`;
  - `priority TEXT NOT NULL DEFAULT 'media' CHECK (priority IN ('mais_alta','alta','media','baixa','mais_baixa'))`;
  - `points REAL`;
  - `CREATE INDEX idx_cards_parent ON cards(parent_id)`;
  - `CREATE TABLE card_labels(card_id INTEGER NOT NULL REFERENCES cards(id), label TEXT NOT NULL, UNIQUE(card_id, label))`.
- `ParentKey` sai de `(SELECT p.key FROM cards p WHERE p.id = cards.parent_id)` em `cardCols`.
- `Children` lista as filhas não canceladas, ordenadas por `id`.

- [ ] **Step 1: Escrever os testes que falham** em `campos_test.go`:
  - `TestCampos_MigracaoPreservaCards`: abra um banco no esquema até a `002`. Use o helper que os testes do store já usam, ou aplique as migrações à mão, como em `store_test.go`. Insira membro, projeto e dois cards, um da web e um com `owner_device_id`, mais um `card_changes`. Rode a migração completa. Confira que os dois cards mantêm `id`, `key`, `dev_json` e `owner_device_id`, e saem com `Type == "tarefa"`, `Priority == "media"`, `Points == nil`, `ParentID == nil`, `ParentKey == ""` e `Labels` igual a `[]string{}`, não nil.
  - `TestCampos_LeituraComEpico`: grave por SQL um épico `E` e uma filha `F` com `parent_id = E.id`, `points = 3` e labels `b` e `a`. Em `Card(F.key)`: `ParentKey == E.Key`, `Labels == ["a","b"]` e `*Points == 3`. Em `Card(E.key)`: `Children` tem um item `{F.Key, título, coluna, 3}`. Em `ListCards`: `Labels` preenchido e `Children == nil`.
  - `TestCampos_JSONComListaVazia`: o `json.Marshal` de um card sem labels tem `"labels":[]` e não tem a chave `children`.
- [ ] **Step 2: Rodar** `go test ./internal/team/store/ -run Campos`. Esperado: FAIL.
- [ ] **Step 3: Implementar** a migração e a leitura das Interfaces.
- [ ] **Step 4: Rodar** `go test ./internal/team/... ./cmd/nobre-team/`. Esperado: PASS.
- [ ] **Step 5: Commit** `feat(team): tipo, épico, prioridade, pontos e labels no banco do servidor do time (NAC-88)`.

### Task 2: Criar e editar pela web, com regra de dono, histórico e coluna do épico

**Files:**
- Create: `internal/team/store/hierarchy.go`
- Modify: `internal/team/store/cards.go` (`NewCard`, `CardPatch`, `CreateCard`, `PatchCard`, `Approve`/`Return`/`Cancel`, que chamam o recálculo)
- Test: `internal/team/store/hierarchy_test.go` (novo)

**Interfaces:**
- Consumes: Task 1; `domain.ValidType`, `ValidPriority`, `NormalizeLabels`, `ValidPoints`, `CheckHierarchy`, `HierarchyCheck`, `EpicColumn` (`internal/domain/hierarchy.go`).
- Produces:

```go
// NewCard ganha:
Type     string   // "" = "tarefa"
ParentID *int64
Priority string   // "" = "media"
Points   *float64
Labels   []string
// CardPatch ganha (nil = não muda):
Type     *string
ParentID **int64   // &nil = tira do épico
Priority *string
Points   **float64 // &nil = sem pontos
Labels   *[]string

var ErrDoDev = fmt.Errorf("%w: tipo, épico, prioridade, pontos e labels deste card vêm do dev", ErrConflict)

// checkHierarchyTx monta domain.HierarchyCheck com o pai (tipo, dono) e as filhas
// do banco; erro de validação volta embrulhado em ErrInvalid. Recusa pai de
// dispositivo (P1) com ErrConflict "este épico vem do dev; só cards do dev entram nele".
func checkHierarchyTx(tx querier, card domain.Card, oldType domain.CardType, parentID *int64, isNew bool) error
// recalcEpicTx aplica domain.EpicColumn ao épico da web epicID (filhas não
// canceladas); épico de dispositivo ou nil: não faz nada. Grava card_changes
// "column" quando muda.
func recalcEpicTx(tx *sql.Tx, epicID *int64, by int64, origin string, at time.Time) error
```

- **Regras do `PatchCard`.**
  - Se o card tem `owner_device_id` e o patch traz algum dos cinco campos com valor diferente do atual, devolve `ErrDoDev` e não grava nada. Um patch só de título num card do dispositivo continua igual a hoje.
  - Valor igual ao atual não conta como mudança.
  - Histórico, um `card_changes` por campo que mudou:
    - `type` e `priority` com os valores;
    - `parent_id` com a chave do épico (P2);
    - `points` com o número em `strconv.FormatFloat(v, 'f', -1, 64)` e `""` para nulo;
    - `labels` pela regra da P2.
  - Labels: apague e reinsira as de `card_labels` depois de `NormalizeLabels`. Mais de `syncproto.MaxListItems` dá `ErrInvalid` `no máximo 200 labels`.
- **Coluna do épico.** Recalcule na mesma transação, com `recalcEpicTx`:
  - quando uma filha entra num épico da web ou sai dele (os dois épicos);
  - quando a coluna de uma filha muda (aprovar, devolver);
  - quando uma filha é cancelada.
  - Quando o card vira `epico`, recalcule o próprio card.
  - `Return` de um card `epico` dá `ErrConflict` com a frase de `domain.EpicManualMove(cur, domain.Pausado, filhas)` (P3). `Approve` de um épico passa pelo mesmo `EpicManualMove` para `domain.Concluido`.
- **`CreateCard`** valida e grava os cinco campos. Um card criado já dentro de um épico da web recalcula esse épico.

- [ ] **Step 1: Escrever os testes que falham** em `hierarchy_test.go`, com `CreateCard` e `PatchCard` de verdade:
  - `TestPatch_CamposDaWebGravamEHistorico`: card da web recebe `historia`, `alta`, pontos 3, labels `x,y` e um épico `E`. Os campos saem certos, e há 5 `card_changes`: `type`, `priority`, `points` com `"3"`, `labels` com `"x,y"` e `parent_id` com a chave de `E`.
  - `TestPatch_PontosZeroESemPontos` (Review Focus 5): pontos 3 → 0 grava `points` `"3"`→`"0"`; depois → nulo grava `"0"`→`""`.
  - `TestPatch_CardDoDispositivoRecusa`: card com `owner_device_id`. Patch de `priority` dá `errors.Is(err, ErrConflict)` com a frase exata e não grava nada. Patch de `priority` igual ao atual passa. Patch só de `title` passa.
  - `TestPatch_ValidacaoDoDominio`, um caso por regra: tipo `xyz`, prioridade `x`, pontos -1, label `"a b"`, pai que não é épico, épico com pai, deixar de ser épico com 2 filhas (`remova as 2 filhas do épico antes`) e pai de dispositivo (P1). Todos dão `ErrInvalid` ou `ErrConflict`, com a frase do domínio.
  - `TestEpicoDaWeb_ColunaSegueFilhas`, com as colunas das filhas preparadas por SQL (P4):
    - épico da web sem filhas → Backlog;
    - entra uma filha `em_andamento` (por `PatchCard` com `ParentID`) → Em andamento;
    - essa filha passa a `concluido` por SQL e entra outra, também `concluido` → Revisão;
    - a primeira sai do épico → continua Revisão;
    - entra uma filha em Backlog → Em andamento.
  - `TestEpicoDaWeb_AprovarEDevolver` (P3): o épico em Revisão com todas as filhas concluídas é aprovado e vai para Concluído. Devolver um épico em Revisão dá `ErrConflict` com `a coluna do épico segue as filhas`.
  - `TestEpicoDaWeb_FilhaCanceladaNaoConta` (Review Focus 4): com uma filha concluída e outra em Backlog, cancelar a de Backlog leva o épico para Revisão.
- [ ] **Step 2: Rodar** `go test ./internal/team/store/ -run 'Patch_|EpicoDaWeb'`. Esperado: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar** `go test ./internal/team/... ./cmd/nobre-team/`. Esperado: PASS.
- [ ] **Step 5: Commit** `feat(team): web cria e edita tipo, épico, prioridade, pontos e labels, com regra de dono (NAC-88)`.

### Task 3: Retrato com os campos novos

**Files:**
- Modify: `internal/team/syncproto/syncproto.go` (`Snapshot`, novo `OptPoints`)
- Modify: `internal/team/store/sync.go` (`ApplySnapshot`, `createFromSnapshot`, novo `applyProductClass`)
- Test: `internal/team/syncproto/syncproto_test.go`, `internal/team/store/sync_campos_test.go` (novo)

**Interfaces:**
- Consumes: Task 1 (colunas, `labelsOf`); da Task 2, a forma do histórico (P2) e o formato dos pontos.
- Produces:

```go
// syncproto.Snapshot ganha (todos opcionais):
Type     *string   `json:"type,omitempty"`
EpicKey  *string   `json:"epic_key,omitempty"` // "" = sem épico
Priority *string   `json:"priority,omitempty"`
Points   OptPoints `json:"points"`             // ausente = não mandou
Labels   *[]string `json:"labels,omitempty"`

// OptPoints distingue ausente, null e número no JSON.
type OptPoints struct {
	Set   bool     // o campo veio no JSON
	Value *float64 // nil = "sem pontos"
}
func (p OptPoints) MarshalJSON() ([]byte, error)    // Value nil → null; senão o número
func (p *OptPoints) UnmarshalJSON(b []byte) error   // marca Set; "null" → Value nil
func (p OptPoints) IsZero() bool                    // !Set; com a tag omitzero (Go 1.24+) o campo some quando não foi mandado
```

  A tag do campo é `json:"points,omitzero"`.

- `applyProductClass(tx *sql.Tx, cur Card, member Member, snap syncproto.Snapshot, at time.Time) error` roda em `ApplySnapshot`, depois de `updateProduct` e também no primeiro envio.
  - Para cada campo não nil (ou `Set`), valida com as funções do domínio. Se for inválido, mantém o valor atual daquele campo e segue.
  - `EpicKey` resolve pela tabela da spec. Chave inexistente, cancelada, que não é `epico`, ou de um épico que não é do mesmo dispositivo: `parent_id` nulo.
  - Um card `epico` ignora `EpicKey`.
  - Valor igual não grava nada.
  - Histórico com `originSync` e a mesma forma da Task 2.
  - O retrato não passa pela regra de dono: ele é o dono.

- [ ] **Step 1: Escrever os testes que falham.**
  - `syncproto_test.go`, `TestOptPoints_TresEstados`:
    - unmarshal de `{}` dá `Set == false`;
    - `{"points":null}` dá `Set` e `Value == nil`;
    - `{"points":2.5}` dá `Set` e `*Value == 2.5`;
    - o `json.Marshal` de um `Snapshot` sem `Points.Set` não tem a chave `points`.
  - `sync_campos_test.go`, com `ApplySnapshot` de verdade, a partir dos helpers de `sync_test.go`:
    - `TestRetrato_CamposEntram`: o primeiro envio com `historia`, `alta`, pontos 2, labels `["b","a"]` grava tudo, e `Labels == ["a","b"]`. Um segundo envio com pontos 5 grava `card_changes` `points` `"2"`→`"5"` com `origin == "sync"`.
    - `TestRetrato_NobredAntigoNaoReseta` (Review Focus 1): depois do envio acima, um retrato sem nenhum dos cinco campos mantém `historia`, `alta`, 5, as labels e o épico.
    - `TestRetrato_ValorInvalidoMantemCampo` (Review Focus 3): com `Type "xyz"`, pontos -1 e a label `"a b"`, mais um título novo válido, o título muda e os três campos ficam como estavam.
    - `TestRetrato_EpicKey`:
      - a chave de um épico do mesmo dispositivo liga;
      - `""` desliga;
      - a chave inexistente, a de um card `tarefa` e a de um épico cancelado deixam `parent_id` nulo sem erro;
      - a chave de um épico da web deixa nulo.
    - `TestRetrato_PontosNullLimpa`: `Points{Set: true, Value: nil}` sobre pontos 5 grava `"5"`→`""`.
- [ ] **Step 2: Rodar** `go test ./internal/team/syncproto/ ./internal/team/store/ -run 'OptPoints|Retrato_'`. Esperado: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar** `go test ./internal/team/... ./cmd/nobre-team/`. Esperado: PASS.
- [ ] **Step 5: Commit** `feat(team): retrato do dev leva tipo, épico, prioridade, pontos e labels (NAC-88)`.

### Task 4: API da web com os campos

**Files:**
- Modify: `internal/team/api/cards.go` (`createCard`, `patchCard`)
- Test: `internal/team/api/campos_test.go` (novo)

**Interfaces:**
- Consumes: `store.NewCard` e `store.CardPatch` (Task 2); `ErrDoDev`; `scrum.EditarEpico`, `scrum.EditarBacklog`, `s.allow` (`internal/team/api/server.go`).
- Entrada JSON:
  - `POST /api/cards` aceita `type`, `parent_id`, `priority`, `points` e `labels`.
  - O `PATCH` usa `json.RawMessage` para `parent_id` e `points`, no padrão de `assignee_id`: ausente não mexe, `null` limpa. `type`, `priority` e `labels` usam ponteiro.
- **Ação da política.**
  - `createCard` usa `EditarEpico` se `type == "epico"`.
  - `patchCard` usa `EditarEpico` se o card atual é `epico` ou se o patch traz `type: "epico"`. Para isso, leia o card com `s.st.Card` antes do `allow`; card inexistente segue com `EditarBacklog`, e o store responde 404.
  - Nos outros casos, `EditarBacklog`.
  - `s.allow` continua sendo a primeira chamada que decide. A leitura do card é só para escolher a ação.
- `ErrDoDev` sai como 409 com a frase. O `fail` já mapeia `ErrConflict` para 409 com a mensagem: confira que a frase chega inteira.

- [ ] **Step 1: Escrever os testes que falham** em `campos_test.go`, com os helpers de `api_test.go`, `cost_test.go` e `policy_test.go`:
  - `TestCampos_CriarEEditarPelaWeb`:
    - o `POST` com `historia`, `alta`, `points: 1.5` e `labels` responde com os campos;
    - o `PATCH {"points": null}` limpa;
    - o `PATCH {"parent_id": <id do épico>}` liga, e o `GET` mostra `parent_key`;
    - o `GET` do épico traz `children`.
  - `TestCampos_CardDoDispositivo409`: num card de dispositivo (`e.cardComCusto` ou `e.pareia` mais um retrato), `PATCH {"priority":"alta"}` dá `wantErr(..., 409, "tipo, épico, prioridade, pontos e labels deste card vêm do dev")`.
  - `TestCampos_EpicoUsaEditarEpico`: com `novoEnvDeps` e uma política que recusa só `editar_epico`:
    - `POST` com `type: "epico"` dá 403;
    - `PATCH` de um épico dá 403;
    - `PATCH` que muda uma tarefa para `epico` dá 403;
    - `POST` de uma `tarefa` passa.
  - `TestCampos_ValidacaoVira400`: tipo inválido dá 400 com a frase do domínio.
- [ ] **Step 2: Rodar** `go test ./internal/team/api/ -run Campos_`. Esperado: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar** `go test ./internal/team/... ./cmd/nobre-team/`. Esperado: PASS.
- [ ] **Step 5: Commit** `feat(team): API da web aceita tipo, épico, prioridade, pontos e labels (NAC-88)`.

### Task 5: nobred manda os campos, e a fila suja quando eles mudam

**Files:**
- Create: `internal/store/migrations/025_team_campos_produto.sql`
- Modify: `internal/teamsync/snapshot.go` (`BuildSnapshot`)
- Test: `internal/store/team_test.go` (ou o arquivo de testes de `team.go` que já existe), `internal/teamsync/snapshot_test.go`, `internal/teamsync/syncer_test.go`

**Interfaces:**
- Consumes: os campos de `syncproto.Snapshot` e `OptPoints` (Task 3); `domain.Card.Type`, `ParentID`, `Priority`, `Points` e `Labels` (`internal/domain/types.go:50-55`); a chave do time do pai em `team_cards.team_key`, por `st.TeamCard(*c.ParentID)`.
- `BuildSnapshot` sempre preenche os cinco campos:
  - `EpicKey` é a chave do time do pai, ou `""` sem pai ou com pai ainda sem chave;
  - `Points` vai com `Set: true`;
  - `Labels` vai com `[]string{}` em vez de nil.
- Migração local, só com `CREATE TRIGGER` e sem tocar na `024`:
  - `team_sujo_cards_classe AFTER UPDATE ON cards WHEN OLD.key <> '' AND (OLD.type IS NOT NEW.type OR OLD.parent_id IS NOT NEW.parent_id OR OLD.priority IS NOT NEW.priority OR OLD.points IS NOT NEW.points)`. O corpo é igual ao de `team_sujo_cards` (`024_team_sync.sql:70-77`).
  - `team_sujo_labels_i` e `team_sujo_labels_d`, em `card_labels`, com o mesmo corpo, usando `NEW.card_id` e `OLD.card_id`.
  - `team_sujo_filhas AFTER UPDATE OF team_key ON team_cards WHEN OLD.team_key = '' AND NEW.team_key <> ''`: suja as filhas `cards WHERE parent_id = NEW.card_id` que estão em `team_synced_cards`.

- [ ] **Step 1: Escrever os testes que falham.**
  - Store local, `TestTeamOutbox_CamposDeProdutoSujam`: com um card sincronizado (fixture como a dos testes de `team.go`), mudar `type`, `priority`, `points` ou `parent_id`, ou pôr e tirar uma label, cria ou incrementa a linha em `team_outbox`. Mudar `updated_at` sozinho não suja.
  - `TestTeamOutbox_EpicoGanhaChaveSujaFilhas`: épico e filha sincronizados, a filha já enviada e a fila limpa. `MarkPushed` do épico com a chave `PRD-9`, quando antes não tinha chave, suja a filha.
  - `snapshot_test.go`, `TestBuildSnapshot_CamposDeProduto`: o card `historia`, `alta`, pontos 2, labels `["a"]`, com pai que tem `team_key = "PRD-9"`, sai com `*EpicKey == "PRD-9"`, `Points.Set` e o resto. Sem pai, `*EpicKey == ""`.
  - `syncer_test.go`, de ponta a ponta com o servidor real em httptest:
    - `TestSyncer_FilhaAntesDoEpico` (Review Focus 2): filha e épico no projeto ligado. Rode o syncer de modo que a filha suba primeiro, ou force por ordem de id. Depois de dois ciclos, o `GET /api/cards/{filha}` do servidor tem `parent_key` igual à chave do épico.
    - `TestSyncer_CamposChegamAoServidor`: mudar a prioridade local e rodar um ciclo muda a prioridade no servidor.
- [ ] **Step 2: Rodar** `go test ./internal/store/ ./internal/teamsync/ -run 'CamposDeProduto|EpicoGanhaChave|FilhaAntesDoEpico|CamposChegam'`. Esperado: FAIL.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar** `go test ./internal/store/... ./internal/teamsync/... ./internal/team/...`. Esperado: PASS.
- [ ] **Step 5: Commit** `feat(sync): nobred manda tipo, épico, prioridade, pontos e labels ao servidor do time (NAC-88)`.

### Task 6: Web do time mostra e edita, e CHANGELOG

**Files:**
- Modify: `web/src/team/types.ts`, `web/src/team/ui.tsx`, `web/src/team/testutil.tsx`, `web/src/team/pages/Board.tsx`, `web/src/team/pages/CardPage.tsx`, `web/src/team/pages/NewCard.tsx`, `CHANGELOG.md`
- Test: `web/src/team/pages/Board.test.tsx`, `CardPage.test.tsx`, `NewCard.test.tsx` (crie este se não existir)

**Interfaces:**
- Consumes: o JSON das Tasks 1 a 4. O card tem `type`, `parent_id`, `parent_key`, `priority`, `points`, `labels` e `children?`; a recusa é um 409 com a frase.
- Produces:

```ts
// types.ts
export type CardType = 'epico' | 'historia' | 'tarefa' | 'bug'
export type Priority = 'mais_alta' | 'alta' | 'media' | 'baixa' | 'mais_baixa'
export interface Child { key: string; title: string; column: Column; points: number | null }
// Card ganha: type, parent_id: number | null, parent_key: string, priority, points: number | null, labels: string[], children?: Child[]
// ui.tsx (a web do time não importa de fora de src/team: copie os rótulos de web/src/pages/boardModel.ts:58-65)
export const TYPE_LABEL: Record<CardType, string>
export const TYPE_ICON: Record<CardType, string>
export const PRIORITY_LABEL: Record<Priority, string>
export const VEM_DO_DEV = 'vem do dev; muda no Cockpit dele'
// um card é do dispositivo quando card.synced || card.sync_stopped_at != null
```

- **Board.** O cartão mostra o ícone e o rótulo do tipo, a prioridade quando não é `media`, os pontos quando há e as labels. A forma segue o cartão do board local (`web/src/pages/Board.tsx`).
- **CardPage.**
  - Um bloco "Classificação" mostra tipo, prioridade, pontos, labels e épico, com link para `/cards/{parent_key}`.
  - Card da web: controles de edição como em `web/src/pages/card/Hierarchy.tsx` (selects, campo de pontos, labels separadas por vírgula ou espaço, épico escolhido entre os épicos da web do mesmo time). O envio é um `PATCH`, e o erro aparece pela mutação, no padrão do NAC-88 parte 2.
  - Card do dispositivo: só leitura, com `VEM_DO_DEV`.
  - Épico: lista as filhas, com chave, título, coluna e pontos.
- **NewCard.** Ganha tipo, prioridade, pontos, labels e épico, com os mesmos controles.
- **CHANGELOG.** Em "Ainda não lançado", seção "Novidades", uma linha terminando em `(NAC-88)` dizendo que o servidor do time passa a ter tipo, épico, prioridade, pontos e labels, que vêm do Cockpit do dev nos cards dele. Siga as regras do topo do arquivo.

- [ ] **Step 1: Escrever os testes que falham.**
  - `Board.test.tsx` › `it('cartão mostra tipo, prioridade, pontos e labels')`: o card `historia`, `alta`, 3 pontos e `['ux']` mostra `História`, `Alta`, `3` e `ux`. Um card `media` não mostra `Média`.
  - `CardPage.test.tsx`:
    - `it('card da web edita a classificação')`: trocar a prioridade e salvar manda `PATCH` com `{priority: 'alta'}`.
    - `it('card do dev mostra a classificação só leitura')`: com `synced: true`, aparece `getByText('vem do dev; muda no Cockpit dele')`, e não há `combobox` de prioridade.
    - `it('épico lista as filhas')`: `children` com uma filha mostra a chave e o título dela.
    - `it('erro 409 aparece')`: o `PATCH` responde 409 com a frase, e ela aparece na tela.
  - `NewCard.test.tsx` › `it('novo card manda tipo, prioridade, pontos e labels')`: o corpo do `POST` traz `type`, `priority`, `points: 2` e `labels: ['a','b']`.
- [ ] **Step 2: Rodar** `pnpm -C web test --run src/team`. Esperado: FAIL nos testes novos.
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar** `pnpm -C web test --run && pnpm -C web build && make test`. Esperado: PASS. O NAC-88 parte 1 fica pronto para revisão e merge.
- [ ] **Step 5: Commit** `feat(team-web): tipo, épico, prioridade, pontos e labels no board e no card (NAC-88)`.
