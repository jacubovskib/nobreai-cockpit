# Terminais: painel grande e "Novo terminal" — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Abrir um terminal da grade num painel grande com uma coluna de peças (prompts, memórias, cards) e criar terminais pela página Terminais.

**Architecture:** Só web. O painel monta um `TerminalView` próprio para o mesmo id enquanto a grade inteira fica em pausa; a barra é o `TileInput` que já existe, e a coluna fala com ela pelo `inputRegistry`. "Novo terminal" usa rotas que já existem.

**Tech Stack:** React 18 + TypeScript, @tanstack/react-query, vitest + Testing Library, xterm 5.5.

**Spec:** `docs/superpowers/specs/2026-11-30-terminais-painel-design.md`

## Global Constraints

- Nenhum arquivo Go muda. Nenhuma dependência nova.
- Textos da interface em português, exatamente como na spec.
- Estilo dos arquivos vizinhos: estilos em linha, componentes de função, comentários curtos em português explicando o porquê.
- Comportamento do `TerminalView` na grade e no card não muda quando as props novas não são passadas.
- Rodar em `web/`: `pnpm exec vitest run <arquivo>` e `pnpm exec tsc --noEmit`. Não rodar `nobre`, `make update`, `make install` nem `nobre setup`.
- `web/src/ui/TerminalView.test.tsx` tem um teste instável conhecido ("o LazyTerminalView repassa o ref ao TerminalView"); se só ele falhar, rode de novo.
- Commits com mensagem em português no padrão `feat(web): … (NAC-63)`, terminando com `Co-Authored-By: Claude Fable 5.2 <noreply@anthropic.com>`.

## Review Focus

1. Fechar o painel com o socket já fechado ou o terminal encerrado: não pode lançar nem mandar resize.
2. Abrir o painel de um terminal `nobre run`: nenhum resize sai, em nenhum momento.
3. `Esc` com a lista do `#` aberta, com a paleta aberta e com o foco no terminal interativo: o painel não fecha.
4. Texto digitado no painel aparece na barra do tile depois de fechar, e o `Ctrl+K` volta a ter alvo.
5. "Novo terminal" com zero terminais e com `GET /api/agents` falhando ou vazio: a página não quebra.

---

### Task 1: TerminalView — ajuste ao conectar, teto de fonte e devolução do tamanho

**Files:**
- Modify: `web/src/ui/TerminalView.tsx`
- Test: `web/src/ui/TerminalView.test.tsx`

**Interfaces:**
- Produces, em `TerminalViewProps`:
  - `fitOnOpen?: boolean` — a view já nasce "engajada": com `readonly` falso, ao conectar faz `fit()` e manda o resize, sem esperar tecla.
  - `maxFont?: number` — teto da fonte enquanto segue o PTY (padrão `BASE_FONT`).
  - `restoreSize?: { cols: number; rows: number }` — tamanho a devolver ao PTY quando a view desmonta.
- Produces: `fontToFit(current, availW, availH, naturalW, naturalH, max = BASE_FONT)`.

- [ ] **Step 1: testes que falham** em `TerminalView.test.tsx`, com os falsos de termo e socket que o arquivo já usa:
  - `fontToFit(13, 2000, 1000, 1000, 500, 22)` devolve `22`; `fontToFit(13, 2000, 1000, 1000, 500)` continua `13`; `fontToFit(13, 1300, 1000, 1000, 500, 22)` devolve `16`.
  - "com fitOnOpen manda o resize ao conectar, sem tecla": view com `fitOnOpen` e sem `readonly`; ao abrir o socket, uma mensagem `{"type":"resize",…}` com as colunas e linhas do termo falso sai sem nenhum keydown.
  - "sem fitOnOpen nada muda": o teste existente de "não manda resize antes de interagir" continua passando.
  - "fitOnOpen com readonly não manda resize" (ao conectar e ao desmontar).
  - "restoreSize devolve o tamanho ao desmontar": `fitOnOpen` + `restoreSize={{ cols: 110, rows: 36 }}`; ao desmontar com o socket aberto, a última mensagem de texto é `{"type":"resize","cols":110,"rows":36}`, enviada antes do `close()`.
  - "restoreSize não manda nada com o socket fechado nem depois do exit".
  - "maxFont deixa a fonte crescer seguindo o PTY": `readonly` + `maxFont={22}` num contêiner maior que o natural; `term.fontSize` passa de 13.
- [ ] **Step 2:** `pnpm exec vitest run src/ui/TerminalView.test.tsx` — os novos falham.
- [ ] **Step 3: implementar.** `fitOnOpen` põe `engaged.current = true` no início do efeito principal quando `!ro` (o efeito de `[id]` que zera `engaged` roda antes). `applyFont` passa `maxFont` ao `fontToFit`. Na limpeza do efeito principal, antes de fechar o socket: se `fitOnOpen && !ro && !exited && ws aberto && restoreSize`, manda o resize de `restoreSize` (valor lido de um ref, para não entrar nas dependências do efeito).
- [ ] **Step 4:** o arquivo de teste inteiro passa; `pnpm exec tsc --noEmit` limpo.
- [ ] **Step 5: commit** `feat(web): TerminalView ajusta ao conectar, devolve o tamanho e aceita teto de fonte (NAC-63)`.

### Task 2: Painel e coluna de peças

**Files:**
- Create: `web/src/pages/terminals/panelModel.ts`, `panelModel.test.ts`
- Create: `web/src/pages/terminals/PanelColumn.tsx`, `PanelColumn.test.tsx`
- Create: `web/src/pages/terminals/TerminalPanel.tsx`, `TerminalPanel.test.tsx`
- Modify: `web/src/pages/terminals/inputRegistry.ts` (+ `inputRegistry.test.ts`)

**Interfaces:**
- Consumes: Task 1 (`fitOnOpen`, `maxFont`, `restoreSize`); `TileInput`, `inputFor`, `promptsFor`, `cardPiece`, `memoryPiece` já existentes; `useMemories(projectId, true)`, `usePrompts`, `useCards`.
- Produces:
  - `inputRegistry.ts`: `useInputReady(terminalId: string): boolean` — verdadeiro enquanto há barra registrada para o id; reage a registrar e cancelar (`useSyncExternalStore` sobre uma lista de assinantes notificada em `registerInput` e no cancelamento).
  - `panelModel.ts`: `MAX_COLUMN = 50`; `RUN_MAX_FONT = 22`; `columnCards(cards: Card[], cardKey: string, query: string): Card[]` (não concluídos, o de `cardKey` primeiro, depois `updated_at` decrescente, sem corte); `columnMemories(mems: Memory[], project: Project | null, query: string): Memory[]` (ativas; sem projeto só as globais; sem corte); `isRun(t: TerminalInfo): boolean` (`t.origin === 'nobre run'`).
  - `PanelColumn`: props `{ terminalId: string; agent: string; project: Project | null; cardKey: string; ended: boolean }`.
  - `TerminalPanel`: props `{ t: TerminalInfo; project: Project | null; projects: Project[]; cardKey: string; ctxPct: number | null; ctxLimit: number; escCloses: boolean; onClose(): void }`.

- [ ] **Step 1: testes do modelo e do registro** (falhando): ordem e filtro de `columnCards` (card do terminal primeiro, concluído fora, busca sem acento); `columnMemories` (só ativas; sem projeto só `project_id === null`); `useInputReady` vira `true` ao registrar e `false` ao cancelar.
- [ ] **Step 2: implementar** modelo e registro; testes passam.
- [ ] **Step 3: testes do `PanelColumn`** (falhando), com `QueryClientProvider` e `fetch` falso como em `Palette.test.tsx`:
  - três abas `role="tab"` "Prompts", "Memórias", "Cards"; "Prompts" selecionada ao abrir;
  - clicar num prompt chama `pickPrompt(slug)` do handle registrado; clicar numa memória chama `insert(memoryPiece(m))`; num card, `insert(cardPiece(c))`;
  - a busca filtra só a aba ativa; lista vazia mostra "Nada encontrado.";
  - mais de 50 itens: mostra 50 e a linha "Refine a busca para ver mais.";
  - sem handle registrado os itens ficam `disabled` e aparece "Libere a entrada para inserir."; com `ended`, "Terminal encerrado.";
  - memórias aparecem sem busca.
- [ ] **Step 4: implementar `PanelColumn`.** Campo `aria-label="Buscar peças"`, `role="tablist"` com `aria-label="Peças"`, lista rolável. Prompts via `promptsFor(prompts, agent, project, q)`.
- [ ] **Step 5: testes do `TerminalPanel`** (falhando), com `vi.mock('../../ui/LazyTerminalView')` devolvendo um falso que registra as props recebidas (padrão de `GridTile.test.tsx`):
  - `role="dialog"` com nome "Terminal Claude Code"; cabeçalho mostra agente, card e "ao vivo";
  - terminal da plataforma: a view recebe `fitOnOpen`, sem `readonly`, e `restoreSize` com os `cols`/`rows` do `t` do primeiro render (não muda se `t` mudar depois);
  - terminal `nobre run`: a view recebe `readonly` e `maxFont` 22, sem `fitOnOpen` nem `restoreSize`;
  - botão "Fechar" chama `onClose`;
  - `Esc` na janela chama `onClose`; não chama com `escCloses` falso; não chama com o foco dentro de `[data-interactive="1"]`; não chama quando o evento já veio com `defaultPrevented` (lista do `#`);
  - terminal encerrado (`ended_at` preenchido): sem barra, estado "encerrado (código N)";
  - a barra (`TileInput`) aparece para terminal vivo e parte do rascunho salvo em `inputDrafts`.
- [ ] **Step 6: implementar `TerminalPanel`** conforme a seção "Painel > Forma" da spec. O terminal usa `LazyTerminalView` com `grid`, `active`, e as props acima; o invólucro do xterm leva `data-interactive="1"` quando não é `nobre run`. Ao montar, o foco vai para a barra (`inputFor(t.id)?.focus()`), ou para o botão "Fechar" quando não há barra. `Esc` por listener na janela. Layout: grade `minmax(0, 4fr) minmax(220px, 1fr)`; abaixo de 900 px (matchMedia `(max-width: 899.98px)`) uma coluna só, com a coluna de peças limitada a `30vh`. Transição de 180 ms em `transform`, desligada com `prefers-reduced-motion`.
- [ ] **Step 7:** os três arquivos de teste novos, `inputRegistry.test.ts` e `tsc --noEmit` passam.
- [ ] **Step 8: commit** `feat(web): painel grande do terminal com coluna de prompts, memórias e cards (NAC-63)`.

### Task 3: Abrir o painel pela grade

**Files:**
- Modify: `web/src/pages/terminals/GridTile.tsx`, `GridTile.test.tsx`
- Modify: `web/src/pages/Terminals.tsx`, `Terminals.test.tsx`

**Interfaces:**
- Consumes: `TerminalPanel` (Task 2).
- Produces: `GridTileProps.onOpen?(): void`; `TileActions.open(id: string): void`; em `Terminals`, o estado `open: string | null` e `setPendingOpen(id)` (a Task 4 usa: abre o painel quando o id chega na lista).

- [ ] **Step 1: testes que falham.**
  - `GridTile`: botão com nome acessível "Abrir em painel" chama `onOpen`; duplo clique no `tile-header` chama `onOpen`; duplo clique num botão do cabeçalho não chama; o botão existe com o tile em pausa e encerrado.
  - `Terminals`: clicar em "Abrir em painel" mostra o `dialog` do painel e o tile vira o selecionado; com o painel aberto nenhum tile está ligado (todos mostram "Em pausa. Clique para ligar."); "Fechar" tira o painel e os tiles voltam; texto digitado na barra do painel aparece na barra do tile depois de fechar; depois de fechar, `Ctrl+K` mostra "Inserir em: …" do mesmo terminal; se o terminal some da lista com o painel aberto, o painel fecha; com a paleta aberta sobre o painel, `Esc` fecha só a paleta.
- [ ] **Step 2: implementar.** `GridTile`: botão "Abrir" (texto visível "Abrir", `aria-label="Abrir em painel"`) antes do `−`; `onDoubleClick` no `header`, ignorando alvos dentro de `button` ou `a`. `Terminals`: `open` no estado; `actions.open(id)` faz `focus(id)` e `setOpen(id)`; `liveSet` recebe `pageHidden: pageHidden || open !== null`; renderiza `<TerminalPanel key={open} … escCloses={!palette} />` com os dados do tile (projeto, `cardKey`, `ctxPct`, `ctxLimit`); efeito fecha quando o id não está mais na lista; `pendingOpen` no molde do `pendingFocus` existente.
- [ ] **Step 3:** `GridTile.test.tsx`, `Terminals.test.tsx`, `tsc --noEmit` passam.
- [ ] **Step 4: commit** `feat(web): abrir terminal da grade no painel grande (NAC-63)`.

### Task 4: Novo terminal

**Files:**
- Create: `web/src/pages/terminals/newTerminalModel.ts`, `newTerminalModel.test.ts`
- Create: `web/src/pages/terminals/NewTerminal.tsx`, `NewTerminal.test.tsx`
- Modify: `web/src/pages/Terminals.tsx`, `Terminals.test.tsx`

**Interfaces:**
- Consumes: `setPendingOpen` (Task 3); `useAgents`; `post`, `ApiError` de `api/client`.
- Produces:
  - `newTerminalModel.ts`: `OTHER = 'outra'`; `cardsForProject(cards: Card[], projects: Project[], projectId: number): Card[]` (não concluídos do projeto e dos filhos, `updated_at` decrescente); `createTerminal(a: { agent: string; dir: string; cardKey: string; force?: boolean }): Promise<string>` — sem card `POST /api/terminals {agent, dir}` e devolve `id`; com card `POST /api/cards/{key}/continue {agent, mode: 'background', force?}` e devolve `terminal_id`.
  - `NewTerminal`: props `{ projects: Project[]; cards: Card[]; defaultProjectId: number | null; onCreated(terminalId: string): void; onClose(): void }`.

- [ ] **Step 1: testes do modelo** (falhando): `cardsForProject` inclui filhos e exclui concluídos; `createTerminal` chama a rota certa com o corpo exato nos dois casos e com `force`.
- [ ] **Step 2: implementar o modelo.**
- [ ] **Step 3: testes do `NewTerminal`** (falhando):
  - `role="dialog"` "Novo terminal" com os campos "Projeto", "Agente", "Card";
  - o projeto padrão é `defaultProjectId`; sem ele, o primeiro;
  - agente não instalado aparece `disabled` com "(não instalado)"; sem nenhum instalado, "Nenhum agente instalado." e o botão "Criar terminal" desligado; `GET /api/agents` com erro se comporta como lista vazia;
  - "Outra pasta…" mostra o campo "Caminho da pasta" e esconde "Card"; caminho que não começa com `/` desliga "Criar terminal";
  - criar sem card manda `POST /api/terminals` com `{agent, dir: <path do projeto>}` e chama `onCreated(id)`;
  - criar com card manda o `continue` em `background` e chama `onCreated(terminal_id)`;
  - 409 no `continue` mostra a mensagem do servidor e "Forçar mesmo assim", que reenvia com `force: true`;
  - outro erro mostra a mensagem do servidor em `role="alert"`; `Esc` e "Cancelar" chamam `onClose`.
- [ ] **Step 4: implementar `NewTerminal`** (visual do diálogo como o da `Palette`: fundo escurecido, caixa centrada).
- [ ] **Step 5: testes da página** (falhando): o botão "Novo terminal" aparece com zero terminais; o estado vazio diz "Nenhum terminal aberto. Crie um em Novo terminal."; depois de criar, a lista é recarregada e o painel abre no terminal novo quando ele chega.
- [ ] **Step 6: integrar em `Terminals.tsx`.** Botão "Novo terminal" fora do bloco `list.length > 0`; `defaultProjectId` = projeto da aba atual (chip, senão aba; `null` em "Todos"); `onCreated` invalida `['terminals']`, fecha o diálogo e chama `setPendingOpen(id)`.
- [ ] **Step 7:** todos os testes de `src/pages/terminals` e `Terminals.test.tsx`, mais `tsc --noEmit`, passam.
- [ ] **Step 8: commit** `feat(web): criar terminal pela página Terminais (NAC-63)`.
