# Terminais: painel em abas, fechar terminal e título — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Painel grande com abas para trocar de terminal, botão × que encerra o agente e tira o terminal da lista, e título opcional dado no "Novo terminal".

**Architecture:** O daemon ganha `StartSpec.Title`, `Manager.Remove` e `DELETE /api/terminals/{id}?remove=1`; `POST /api/terminals` e o Continuar aceitam `title`. Na web, um modelo puro (`panelModel.ts`, `api/terminals.ts`) decide rótulo, faixa de abas e vizinho; `TerminalPanel` vira casca (fundo, animação, Esc, Tab preso, abas) + corpo remontado por id; `GridTile` troca "Encerrar agente" pelo ×.

**Tech Stack:** Go (net/http, `internal/pty`), React + TypeScript, TanStack Query, vitest + Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-01-terminais-abas-design.md`

## Global Constraints

- Título: espaços das pontas removidos, até 80 runas, sem caracteres de controle (`unicode.IsControl`); fora disso 400 com a mensagem `título inválido`. Vazio = título automático de hoje.
- `DELETE /api/terminals/{id}` sem `remove=1` não muda (o card usa). Com `remove=1`: 204, ou 404 com `msgTerminalMissing`.
- Textos da UI (exatos): botão "×" com rótulo acessível "Fechar terminal" (tile) e "Fechar terminal <rótulo>" (aba); confirmação "Fechar o terminal e encerrar o agente?", botões "Sim, fechar" e "Cancelar"; campo "Título".
- Nenhuma migração de banco. Nenhuma rota nova além do parâmetro `remove`.
- Comentários e mensagens em português, no estilo dos arquivos vizinhos.
- Rodar Go: `go test ./internal/pty/ ./internal/api/`; web: `cd web && npx vitest run <arquivo>`; no fim `go build ./... && go vet ./... && go test ./...` e `cd web && npx vitest run && npx tsc --noEmit && npm run build`.

## Review Focus

1. Agente sai sozinho com o filtro "Ao vivo": a aba ativa continua mostrando a saída final (não pula para o vizinho) — teste em `panelModel.test.ts` (`tabStrip` inclui o ativo) e em `Terminals.test.tsx`.
2. Fechar o último terminal da faixa fecha o painel; fechar o do meio ativa o da direita — testes de `nextActive` e de `Terminals.test.tsx`.
3. Trocar de aba desmonta a view anterior (devolve o tamanho do PTY) e não refaz a animação de entrada do painel — teste em `TerminalPanel.test.tsx` (troca de `active` remonta a view, o `dialog` é o mesmo nó).
4. Título com quebra de linha ou 81 runas é recusado com 400; título só com espaços vira o automático — testes em `terminals_test.go`.
5. Erro no DELETE (404, rede) aparece em linha e o terminal continua na tela — testes em `GridTile.test.tsx` e `TerminalPanel.test.tsx`.

---

### Task 1: pty — título dado e Remove

**Files:**
- Modify: `internal/pty/manager.go` (StartSpec, Start, novo Remove)
- Test: `internal/pty/manager_test.go`

**Interfaces:**
- Produces: `StartSpec.Title string`; `func (m *Manager) Remove(id string) error` (retorna `ErrNotFound` se não existe).

- [ ] **Step 1: Write the failing tests** (no padrão de `TestEndReason` / `TestKillUnknown`)

```go
func TestStartUsesGivenTitle(t *testing.T)       // Start com Title "Revisar PR" → Info().Title == "Revisar PR"
func TestStartDefaultTitleWhenEmpty(t *testing.T) // Title "" e CardKey "NAC-7" → "NAC-7" (comportamento de hoje)
func TestRemoveLiveKillsAndDrops(t *testing.T)    // terminal vivo (sleep 30): Remove → nil; List() não contém o id; Get(id) false; <-t.Done() chega antes de 5s; EndReason == EndKilled
func TestRemoveEndedDrops(t *testing.T)           // terminal que já saiu (true): Remove → nil; List() vazio
func TestRemoveUnknown(t *testing.T)              // Remove("x") == ErrNotFound
```

- [ ] **Step 2: Run** `go test ./internal/pty/ -run 'Title|Remove'` — Expected: FAIL (campo/método inexistentes).
- [ ] **Step 3: Implement.** `Title` entra em `StartSpec`; em `Start`, `title := spec.Title` e só cai no automático (card, agente, binário) quando vazio. `Remove`: sob `m.mu`, acha e apaga do mapa; fora do lock chama `m.kill(t, EndKilled)` (já ignora encerrado). O processo segue no `wg` até morrer.
- [ ] **Step 4: Run** `go test ./internal/pty/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(pty): título dado na criação e Remove (NAC-79)`

### Task 2: API — `title` na criação e no Continuar, `DELETE ?remove=1`

**Files:**
- Modify: `internal/api/terminals.go` (createTerminal, deleteTerminal, novo `cleanTitle`)
- Modify: `internal/api/continue.go` (`continueInput.Title`, StartSpec do modo background)
- Test: `internal/api/terminals_test.go`, `internal/api/continue_test.go`

**Interfaces:**
- Consumes: `StartSpec.Title`, `Manager.Remove` (Task 1).
- Produces: `func cleanTitle(s string) (string, bool)` em `terminals.go`; JSON `title` aceito em `POST /api/terminals` e `POST /api/cards/{key}/continue`.

- [ ] **Step 1: Write the failing tests** (no padrão de `TestCreateTerminalValidation`, `TestDeleteTerminalKills`, e dos testes de modo background em `continue_test.go`)

```go
func TestCreateTerminalTitle(t *testing.T)          // title "  Revisar PR  " → 201 e List()[0].Title == "Revisar PR"
func TestCreateTerminalTitleBlankIsDefault(t *testing.T) // title "   " → Title == agente (automático)
func TestCreateTerminalTitleInvalid(t *testing.T)   // "a\nb" e strings.Repeat("é", 81) → 400, corpo contém "título inválido"; 80 "é" → 201
func TestDeleteTerminalRemove(t *testing.T)         // DELETE ...?remove=1 em vivo → 204; GET /api/terminals sem o id; publica "terminals"
func TestDeleteTerminalRemoveUnknown(t *testing.T)  // ?remove=1 em id inexistente → 404
func TestContinueBackgroundTitle(t *testing.T)      // continue {mode:"background", title:"X"} → terminal com Title "X"; title inválido → 400 antes de abrir terminal
```

- [ ] **Step 2: Run** `go test ./internal/api/ -run 'Title|Remove'` — Expected: FAIL.
- [ ] **Step 3: Implement.** `cleanTitle`: `strings.TrimSpace`, `utf8.RuneCountInString > 80` ou qualquer `unicode.IsControl` → `("", false)`. Valide junto com as outras validações de `createTerminal` e no começo do Continuar (antes de qualquer efeito: checkout, sessão). `deleteTerminal`: com `r.URL.Query().Get("remove") == "1"` chama `Remove` e `s.publish("terminals")`; senão o `Kill` de hoje.
- [ ] **Step 4: Run** `go test ./internal/api/ ./internal/pty/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(api): título do terminal e DELETE com remove=1 (NAC-79)`

### Task 3: Modelo web — rótulo, fechar, criar com título, faixa de abas

**Files:**
- Modify: `web/src/api/terminals.ts`
- Modify: `web/src/pages/terminals/newTerminalModel.ts`
- Modify: `web/src/pages/terminals/panelModel.ts`
- Test: `web/src/api/terminals.test.ts` (criar se não existir), `newTerminalModel.test.ts`, `panelModel.test.ts`

**Interfaces:**
- Produces (exatos):
  - `customTitle(t: TerminalInfo): string` — `t.title` quando difere de `t.card_key` e de `t.agent`, senão `''`.
  - `tabLabel(t: TerminalInfo, cardKey: string, projectName: string): string` — `customTitle(t)` ou `"<agentInfo(t.agent).name> · <x>"` com x = `cardKey`, senão `projectName`, senão último trecho de `t.dir`; sem nenhum, só o nome do agente.
  - `removeTerminal(id: string): Promise<void>` — `del('/api/terminals/<id codificado>?remove=1')`.
  - `createTerminal(a: { agent; dir; cardKey; title?: string; force? })` — envia `title` (trim) só quando não vazio, nas duas rotas.
  - `tabStrip(shown: TerminalInfo[], all: TerminalInfo[], active: string): TerminalInfo[]` — `shown`; se o ativo está em `all` e não em `shown`, entra na posição que ocupa em `all` (lista mais nova primeiro) relativa aos de `shown`; na dúvida, no fim.
  - `nextActive(prevIds: string[], gone: string, nowIds: Set<string>): string | null` — a partir da posição de `gone` em `prevIds`, o primeiro à direita que está em `nowIds`, senão o primeiro à esquerda, senão `null`.

- [ ] **Step 1: Write the failing tests**

```ts
// terminals.test.ts
test('customTitle ignora o automático')       // title 'NAC-7' com card_key 'NAC-7' → ''; title 'claude' agent 'claude' → ''; 'Revisar PR' → 'Revisar PR'
test('tabLabel cai para agente · card/projeto/pasta') // {title:'claude',agent:'claude',dir:'/x/api'}: ('NAC-7','') → 'Claude Code · NAC-7' (use o nome de agentInfo); ('', 'Cockpit') → '… · Cockpit'; ('', '') → '… · api'
test('removeTerminal manda DELETE com remove=1') // fetch espionado: método DELETE, URL '/api/terminals/a%2Fb?remove=1'
// newTerminalModel.test.ts
test('createTerminal envia title aparado nas duas rotas e omite vazio')
// panelModel.test.ts
test('tabStrip inclui o ativo que o filtro tirou')  // shown [a,c], all [a,b,c], active b → [a,b,c]
test('tabStrip não duplica o ativo visível')
test('nextActive: direita, depois esquerda, depois null') // prev [a,b,c], gone b, now {a,c} → 'c'; now {a} → 'a'; now {} → null
```

- [ ] **Step 2: Run** `cd web && npx vitest run src/api/terminals.test.ts src/pages/terminals/newTerminalModel.test.ts src/pages/terminals/panelModel.test.ts` — Expected: FAIL.
- [ ] **Step 3: Implement** as funções acima nos arquivos indicados.
- [ ] **Step 4: Run** o mesmo comando — Expected: PASS.
- [ ] **Step 5: Commit** `feat(web): rótulo, fechar e faixa de abas dos terminais (NAC-79)`

### Task 4: Tile — × fecha o terminal e o título aparece

**Files:**
- Modify: `web/src/pages/terminals/GridTile.tsx`
- Modify: `web/src/pages/Terminals.tsx` (só passar `onClosed` pelo `TileSlot`/`TileActions`)
- Test: `web/src/pages/terminals/GridTile.test.tsx`

**Interfaces:**
- Consumes: `customTitle`, `removeTerminal` (Task 3).
- Produces: `GridTileProps.onClosed?(): void` — chamado depois do DELETE ok; `TileActions.closed(id)` em `Terminals.tsx` faz `qc.invalidateQueries({ queryKey: ['terminals'] })`.

- [ ] **Step 1: Write the failing tests**

```ts
test('× em terminal vivo pede confirmação e fecha')   // clica "Fechar terminal" → aparece "Fechar o terminal e encerrar o agente?"; "Sim, fechar" → fetch DELETE ...?remove=1; onClosed chamado
test('× em terminal encerrado fecha sem perguntar')    // ended_at preenchido → um clique já faz o DELETE
test('erro ao fechar aparece em linha e o tile fica')  // DELETE 404 → role=alert com a mensagem; onClosed não chamado
test('menu ⋯ não tem mais Encerrar agente')
test('título do usuário aparece; o automático não')   // title 'Revisar PR' → texto visível; title === card_key → não repete
```

- [ ] **Step 2: Run** `cd web && npx vitest run src/pages/terminals/GridTile.test.tsx` — Expected: FAIL.
- [ ] **Step 3: Implement.** Botão × (rótulo "Fechar terminal") por último no grupo de botões do cabeçalho, visível sempre (vivo, em pausa ou encerrado). A faixa de confirmação existente passa a ter o texto e os botões novos e chama `removeTerminal`; botões desligados durante o pedido; erro em `role="alert"` na faixa. Tire "Encerrar agente" do menu e troque "Encerrar este terminal" (aviso de contexto limpo) pela mesma confirmação. Depois do sucesso, `dropDraft(t.id)` e `p.onClosed?.()`. Título: `customTitle(t)` em negrito antes do agente; o `aria-label` do tile passa a começar por ele quando houver. Atualize os testes existentes que usavam "Encerrar agente"/"Sim, encerrar".
- [ ] **Step 4: Run** `cd web && npx vitest run src/pages/terminals/ src/pages/Terminals.test.tsx` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(web): × fecha o terminal e o tile mostra o título (NAC-79)`

### Task 5: Novo terminal — campo Título

**Files:**
- Modify: `web/src/pages/terminals/NewTerminal.tsx`
- Test: `web/src/pages/terminals/NewTerminal.test.tsx`

**Interfaces:**
- Consumes: `createTerminal({ ..., title })` (Task 3).

- [ ] **Step 1: Write the failing tests**

```ts
test('Título é o primeiro campo e recebe o foco')          // foco inicial passa de Projeto para Título
test('escolher card preenche o título vazio com o do card') // seleciona NAC-1 → Título = 'T NAC-1'; troca para NAC-2 → 'T NAC-2'
test('título digitado não é trocado pelo card')            // digita 'Meu' → escolhe card → continua 'Meu'
test('envia o título no POST')                             // corpo de /api/terminals contém title 'Meu'; com card, o do /continue
test('Título limita a 80 caracteres')                      // input com maxLength 80
```

- [ ] **Step 2: Run** `cd web && npx vitest run src/pages/terminals/NewTerminal.test.tsx` — Expected: FAIL.
- [ ] **Step 3: Implement.** Estado `title` e `suggested` (último título de card aplicado): ao trocar o card, se `title === '' || title === suggested`, aplica o título do novo card (ou `''` com "Nenhum") e guarda em `suggested`. Campo antes de Projeto, `maxLength={80}`; mudar o título também chama `edited()`. O foco inicial vai para o Título (ajuste o teste antigo de foco no Projeto).
- [ ] **Step 4: Run** o mesmo comando — Expected: PASS.
- [ ] **Step 5: Commit** `feat(web): título no Novo terminal (NAC-79)`

### Task 6: Painel em abas

**Files:**
- Modify: `web/src/pages/terminals/TerminalPanel.tsx`
- Modify: `web/src/pages/Terminals.tsx`
- Test: `web/src/pages/terminals/TerminalPanel.test.tsx`, `web/src/pages/Terminals.test.tsx`

**Interfaces:**
- Consumes: `tabStrip`, `nextActive`, `tabLabel`, `removeTerminal` (Task 3).
- Produces: novas props do painel:

```ts
export interface PanelTab { t: TerminalInfo; label: string; project: Project | null; cardKey: string; ctxPct: number | null }
export interface TerminalPanelProps {
  tabs: PanelTab[]; active: string; projects: Project[]; ctxLimit: number
  escCloses: boolean
  onActivate(id: string): void
  onClosed(id: string): void   // DELETE ok
  onClose(): void              // fecha o painel
}
```

- [ ] **Step 1: Write the failing tests**

```ts
// TerminalPanel.test.tsx
test('faixa de abas com aria-selected no ativo e clique troca') // role=tablist; clicar na 2ª aba chama onActivate(id2)
test('trocar active remonta só o corpo')        // rerender com active=id2: o nó role=dialog é o mesmo; a view de id1 desmonta (mock do LazyTerminalView registra mount/unmount)
test('setas trocam de aba com foco na faixa')   // ArrowRight na aba ativa → onActivate do próximo; ArrowLeft → anterior
test('× da aba viva confirma e fecha')          // "Fechar terminal <rótulo>" → "Fechar o terminal e encerrar o agente?" → "Sim, fechar" → DELETE ?remove=1 → onClosed(id)
test('× da aba encerrada fecha direto')
test('erro do DELETE aparece em linha')
test('cabeçalho e rótulo do diálogo usam o rótulo do ativo') // dialog name "Terminal <rótulo>"
// Terminals.test.tsx
test('Abrir mostra uma aba por terminal da grade')
test('fechar a aba ativa ativa a da direita; a última fecha o painel')
test('terminal ativo que encerra com filtro Ao vivo continua na aba')
```

- [ ] **Step 2: Run** `cd web && npx vitest run src/pages/terminals/TerminalPanel.test.tsx src/pages/Terminals.test.tsx` — Expected: FAIL.
- [ ] **Step 3: Implement `TerminalPanel`.** A casca atual (fundo, animação de entrada, foco de antes, Tab preso, Esc) fica montada uma vez. Abaixo do cabeçalho, a faixa `role="tablist"` (`aria-label="Terminais"`), cada aba um `role="tab"` com bolinha do agente, rótulo, estado encerrado em cinza, e um × irmão (botão fora do `tab`, rótulo "Fechar terminal <rótulo>"); confirmação abaixo da faixa, mesma regra do tile. O corpo de hoje (view, barra, coluna de peças, `status`/`endedHere`/`endedAtOpen`) vira um componente interno `PanelBody` com `key={active}`; o cabeçalho lê o status que o corpo informa por callback. O foco inicial na barra (ou no Fechar) acontece ao montar cada corpo.
- [ ] **Step 4: Implement `Terminals.tsx`.** `open` continua o id ativo. `strip = tabStrip(shown, list, open)` mapeado para `PanelTab` (rótulo com `tabLabel`, projeto por `placedById`, card e contexto por `meters`). Guarde `prevStrip` (ids do último render, em ref). O efeito que hoje fecha o painel quando `open` some de `data` passa a usar `nextActive(prevStrip, open, idsDeData)`: `setOpen(próximo)` ou `null`; o próximo também vira o `focused`. `onActivate(id)` = `actions.open(id)`. `onClosed(id)` = `dropDraft(id)` e invalidar `['terminals']` (o efeito cuida do vizinho). Renderize o painel sem `key` por id (a casca não remonta).
- [ ] **Step 5: Run** `cd web && npx vitest run && npx tsc --noEmit` — Expected: PASS, sem erro de tipo.
- [ ] **Step 6: Commit** `feat(web): painel de terminais em abas (NAC-79)`

### Task 7: Verificação final

- [ ] **Step 1:** `go build ./... && go vet ./... && go test ./...` — Expected: tudo ok.
- [ ] **Step 2:** `cd web && npx vitest run && npx tsc --noEmit && npm run build` — Expected: tudo ok.
- [ ] **Step 3:** Conferência ao vivo com o daemon do worktree numa porta livre (não o instalado: ele ignora `title` e trata `remove=1` como Kill): criar dois terminais com título, abrir o painel, trocar de aba, fechar um pelo × da aba e outro pelo tile; conferir que somem da lista e que o tile restante não fica cortado.
