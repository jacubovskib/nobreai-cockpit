# Second Brain 2.0 — Centro Vivo de Conhecimento, Grafo Orbital e Inteligência para Agentes

**Data:** 2026-12-16  
**Protótipo interativo de referência:** [prototipo-second-brain.html](../../prototipo-second-brain.html)  
**Contexto anterior:** evolui e substitui a abordagem centrada no Confluence de [2026-12-01-centro-conhecimento-confluence-design.md](2026-12-01-centro-conhecimento-confluence-design.md) (`NAC-78`) e absorve as decisões de fontes locais do brainstorming do `NAC-100`.

---

## 1. Intenção e Problema que Resolve

Hoje o Second Brain (`web/src/pages/Knowledge.tsx` + `internal/store/migrations/027_knowledge.sql`) é na prática uma **curadoria local presa ao Confluence**:
- `knowledge_sources` só aceita `kind IN ('confluence')`; sem conta Atlassian, a feature fica bloqueada.
- A navegação expõe o modelo técnico do backend em 5 abas desconectadas (`Pergunte`, `Curadoria`, `Base`, `Revisar`, `Memórias`) dentro de uma segunda sidebar que espreme o conteúdo.
- `Memórias` vive isolada no fim do trilho e não conversa com a busca nem com os documentos.
- Não existe captura rápida (drag & drop de transcrições/arquivos), nem leitura de pastas do repositório (`docs/`, `adr/`), nem autoria direta, nem aproveitamento do conhecimento que nasce no próprio Cockpit (`nobre decide`, specs, planos, cards).

### Visão do Second Brain 2.0
Transformar o Second Brain em um **Centro Vivo de Conhecimento para Humanos e Agentes**, nativamente integrado ao fluxo de engenharia do NobreAI OS:
1. **Abre no Grafo de Conhecimento (`✦ Órbita Focal`)**, dando visão espacial imediata do que existe e como decisões, reuniões, regras de agente e cards se conectam — sem virar emaranhado quando a base cresce.
2. **Multi-fonte e sem dependência externa:** funciona 100% desde o dia 1 com editor nativo, pastas monitoradas dos repositórios Git, importação de arquivos/transcrições com triagem por IA e conhecimento do próprio Cockpit. Conectores externos (Confluence, Notion, Drive, Fireflies, Web) são plugáveis e opcionais.
3. **Memórias unificadas no mesmo cérebro:** viram o tipo **`Regra de Agente`** dentro da biblioteca e do grafo, mantendo controle rigoroso de *token budget* e ganhando **injeção condicional por pasta (`path_glob`)**.
4. **Híbrido inteligente de curadoria:** notas criadas pelo usuário e pastas de repositório confiáveis entram **Ativas** direto sem burocracia; entradas importadas/externas, mudanças grandes, contradições detectadas e destilações automáticas ao fechar cards (`nobre done`) passam pelo **Inbox de Triagem** (1 clique para aprovar).

---

## 2. Modelo Conceitual e de Domínio

### 2.1 Escopo Hierárquico (Nativo do Cockpit)
Todo item respeita o filtro global da sidebar do Cockpit:
`Global (Pessoal)` → `Empresa` (`company_id`) → `Projeto` (`project_id`) → `App/Sub-projeto`.

### 2.2 O Objeto Central: Item de Conhecimento (`knowledge_documents`)

| Dimensão | Valores | Comportamento |
|---|---|---|
| **Tipo (`doc_kind`)** | `adr`, `reuniao`, `spec`, `regra`, `externo`, `card`, `nota` | Define ícone, cor no grafo, template do editor e layout de leitura. |
| **Origem (`source_kind`)** | `native`, `file`, `repo_folder`, `cockpit_card`, `web_clip`, `confluence`, `notion`, `drive`, `fireflies` | Nenhuma fonte bloqueia as demais. |
| **Estado (`status`)** | `ativo`, `inbox`, `atencao`, `substituido`, `arquivado` | Somente `ativo` entra em RAG, `nobre blocos`, Pacotes e injeção em agentes. |
| **Uso por Agentes (`agent_visibility`)** | `auto` (`⚡ Sempre`), `rag` (`🔍 Sob demanda`), `human` (`🔒 Só humano`) | `human` é filtrado no daemon e **nunca** vaza para nenhum agente, terminal ou `Conversar`. |
| **Gatilho Condicional (`path_glob`)** | Opcional (ex.: `internal/payments/**`) | Para `regra` com `agent_visibility = 'auto'`: injeta **somente** quando o agente atua naquela pasta/arquivos (0 tokens fora dela). |
| **Privacidade / Sync (`sync_scope`)** | `local`, `git_repo`, `team` | Preparado para coexistir com ADRs versionadas no Git e sync futuro com o servidor do time (`NAC-82`). |

### 2.3 Arestas do Grafo (`knowledge_links`)
O grafo de conhecimento é alimentado por arestas tipadas (explícitas e inferidas):
- `relates_to`: ligação direta entre dois itens (manual via `[[wikilink]]`, via `+ Conectar aqui` ou sugerida pela IA na triagem).
- `supersedes`: uma ADR/decisão nova marca a anterior como `substituido` (usado pelo Detector de Contradições).
- `linked_card`: ligação entre um item do Second Brain e um Card (`NAC-xxx`) — bidirecional com a aba de Contexto do `CardPage`.
- `belongs_to_project`: hub do Projeto.
- `shared_tag`: conexão leve opcional (tracejada, ligável/desligável no HUD do grafo).

### 2.4 Motor Interno (Blocos, Busca e Telemetria)
- Por baixo de cada item de conhecimento continuam existindo **Blocos (`knowledge_blocks`)** indexados no **FTS5** (`knowledge_fts`), com `section_path` / timestamp (para `.vtt`/`.srt`), contagem estimada de tokens e hash para detecção de mudanças.
- **Divisores plugáveis (`internal/knowledge/split`):** além do ADF do Confluence, entram divisores para **Markdown** (por headings `#/##/###`), **Transcrições `.vtt`/`.srt`** (agrupando falas por trecho com speaker e timestamp), **`.txt`**, **`.docx`** e **`.pdf`**.
- **Telemetria de utilidade:** contadores leves `used_sessions` e `used_cards` atualizados quando um bloco é entregue via `nobre blocos`, `Pacote`, `@brain` ou injeção automática.
- **Frescor Git (`stale_reason`):** para itens de `repo_folder` ou que referenciam caminhos do repositório, o daemon pode checar periodicamente (via `git log`, custo zero de tokens) se os arquivos relacionados sofreram muitas mudanças desde a última revisão do doc.

---

## 3. Arquitetura de UX/UI

### 3.1 Fim da "Dupla Sidebar"
Remove-se o `<Rail />` vertical interno. Dentro da área principal do Cockpit (`/conhecimento`), o Second Brain usa um **sub-header horizontal limpo** com **5 visões orientadas a tarefa**:

```
Second Brain   [ ✦ Grafo ] [ Explorar ] [ Conversar ] [ Inbox (N) ] [ Fontes ]          [ + Novo ]
```

E no `HeaderBar` global do Cockpit (acessível de **qualquer tela** — Board, Terminais, CardPage):
- Botão **`⬆ Capturar` (`Ctrl/Cmd + Shift + K`)**: abre a Gaveta de Captura Rápida.
- Pílula flutuante **`📦 Pacote (N)`**: só aparece sob demanda quando há blocos/itens pinados, substituindo a coluna fixa permanente do `Pergunte`.

---

### 3.2 Visão 1: `✦ Grafo` *(Tela de Entrada Padrão)*

Apenas **2 modos complementares** (a Constelação genérica de bolinhas foi descartada por virar "bola de pelo" em escala):

#### Modo Padrão: `✦ Órbita Focal` (Ego-Graph Navegável)
- **Nó Central (Foco):** card-medalhão iluminado ao centro com anel scanner sutil, tipo, projeto, título completo em 2 linhas e selo de visibilidade (`⚡ SEMPRE` / `🔍 RAG` / `🔒 PRIVADO`).
- **Órbita 1 (Conexões diretas):** **pill-cards legíveis** distribuídos por quadrantes semânticos (Entradas/Reuniões · Decisões/ADRs · Regras de Agente `⚡` · Cards/Projetos), exibindo badge `+N` de filhos na Órbita 2.
- **Órbita 2 (2º grau — alinhada ao pai):** satélites posicionados em leque **logo atrás do seu nó pai da Órbita 1**, conectados por arcos suaves — **zero cruzamento pelo centro**.
- **Controle de escala:** nós além da Órbita 2 não poluem o canvas; ficam acessíveis no chip **`↗ +N fora desta órbita`** para salto instantâneo a outro cluster.
- **Navegação espacial:** clicar em qualquer nó da Órbita 1 ou 2 traz esse nó suavemente para o centro (`lerp`), reorganiza as órbitas ao redor dele e registra na **Trilha orbital** com botão `← Voltar`.
- **Barra de Ações Orbitais:**
  - Alternância **`1 Órbita` | `2 Órbitas`**
  - **`+ Conectar aqui`** (cria nova nota/ADR/regra já ligada ao nó central e aparece imediatamente na Órbita 1)
  - **`📋 Briefing`** (gera resumo executivo instantâneo do projeto/órbita com decisões recentes, regras de ouro e alertas de frescor)
  - **`📦 Pinar órbita`** (coloca centro + Órbita 1 ativa no Pacote em 1 clique)
  - **`✦ Perguntar sobre esta órbita`** (abre `Conversar` já escopado ao cluster visível)
- **Inspetor flutuante à direita:** controle ao vivo de visibilidade para agentes, gatilho `path_glob` (quando condicional), alerta de frescor Git, telemetria de uso (`consultado em X sessões · Y cards`), lista clicável de conexões diretas e atalhos para `Explorar`, `Conversar`, `Terminal` e `Pacote`.

#### Modo Alternativo: `Fluxo & Linhagem` (Rastreabilidade em Cards)
- Organiza o conhecimento em **4 raias da esquerda para a direita**:
  `01 · Fontes & Entradas` → `02 · Decisões & Notas` → `03 · Regras de Agente ⚡` → `04 · Trabalho Ativo (Cards)`
- Curvas Bézier conectam as portas dos cards; ao passar o mouse ou selecionar um card, ilumina a **linhagem completa** (o que originou aquela decisão e onde ela está sendo aplicada). Cards arrastáveis com pan/zoom.

---

### 3.3 Visão 2: `Explorar` (Biblioteca + Leitor/Editor Split-View)
- **Topo:** busca universal instantânea + botão **`Perguntar à IA →`**, filtro de visibilidade (`Todos` · `⚡ Sempre` · `🔍 Sob demanda` · `🔒 Só humano`) e pills por Tipo.
- **Token Budget contextual:** ao filtrar `Regras de Agente` ou `⚡ Sempre`, exibe a barra de orçamento de tokens + botão **`Ver bloco injetado`** (preservando e melhorando o controle atual de `Memories.tsx`).
- **Mestre-Detalhe (2 colunas):** lista compacta à esquerda + leitor/editor rico à direita:
  - **Reuniões/Transcrições:** abas `Resumo IA & Decisões` (com botão **`⚡ Virar Regra`** em 1 clique em cada decisão) e `Transcrição & Blocos` (com speaker + timestamp).
  - **ADRs / Notas / Regras:** edição inline em Markdown com salvamento direto no banco local ou no arquivo `.md` do repositório Git.

---

### 3.4 Visão 3: `Conversar` (Pesquisa Multi-Turno com Fontes)
- **Threads persistentes** em coluna recolhível à esquerda (não empilhadas acima da resposta).
- **Multi-provider real:** seletor com qualquer agente/conta permitido pela política da empresa (Claude, Gemini/Antigravity, Codex, Kiro).
- **Escopo explícito por pills removíveis** (`@Projeto`, `@Tipo:ADR`, `@Órbita`, `@Doc`).
- **Citações vivas `[1]`:** clicar abre o **Drawer da Citação** exatamente no bloco/timestamp original sem perder o fio da conversa.
- **Ações diretas na resposta:** `⌘ Enviar fontes p/ Terminal`, `✎ Salvar como Nota` (fecha o ciclo!), `📦 Pinar citados`, `+ Criar Card`.

---

### 3.5 Visão 4: `Inbox` (Triagem Inteligente com IA)
Fila única no estilo Linear Triage (atalhos `A` aprovar, `X` descartar), reunindo 4 tipos de entrada:
1. **Destilação automática (`nobre done`):** ao concluir um card, propõe salvar 1 síntese arquitetural + 1 Regra de Agente (opcionalmente condicional por pasta) + auto-conexões sugeridas no grafo.
2. **Arquivos & Transcrições importados:** agente leve sem ferramentas pré-preenche Tipo, Título, Projeto, Participantes, Resumo, Decisões, auto-conexões e eventual Regra sugerida.
3. **Detector de Contradições:** quando uma nova entrada entra em conflito com uma ADR/regra existente, mostra aviso explícito com checkbox *"Marcar anterior como Substituída"*.
4. **Mudanças relevantes em fontes externas / Candidatas de Regra:** diff visual limpo (`− Saíram` / `+ Entraram`) e regras sugeridas por agentes/napkins.

---

### 3.6 Visão 5: `Fontes` (Modular & Plugável)
Organizada em 4 blocos independentes:
1. **Nativo do Cockpit:** toggles para `Cards & Decisões`, `Planos & Specs` e `Regras de Agente`.
2. **Pastas de Repositórios:** seleção de pastas por projeto cadastrado (`docs/adr/`, `docs/superpowers/specs/`), sincronizadas via watcher/git local com custo zero de tokens.
3. **Arquivos Importados:** dropzone para `.md`, `.txt`, `.vtt`, `.srt`, `.docx`, `.pdf` com guarda do original em disco local (`~/.local/share/nobreai-cockpit/knowledge/files/`).
4. **Conectores Externos (Plugáveis):** Confluence (desacoplado e opcional), Web Clipper/URLs, e futuros conectores (Notion, Fireflies, Google Drive).

---

### 3.7 Ação Global: Gaveta `⬆ Capturar` (`Ctrl/Cmd + Shift + K`)
Acessível de qualquer tela do Cockpit, com 3 abas:
- **Soltar Arquivo:** drag & drop → triagem IA → `Inbox`.
- **Colar Link / Texto:** URL ou trecho de Slack/call → extração IA → `Inbox`.
- **Criar Nota / ADR / Regra:** templates prontos + **decisão explícita de morada para ADRs/Notas**:
  - **No repositório Git** (ex.: `docs/adr/0014-titulo.md` — grava no repo e já entra indexado pelo watcher) OU
  - **Só no Second Brain** (banco local).

---

## 4. Integração com o Restante do NobreAI OS

1. **Terminais (`@brain`):** na barra de entrada do terminal, digitar `@brain` busca itens ativos do Second Brain (excluindo `Só humano`), mostra estimativa de tokens e insere no rascunho sem disparar Enter automático.
2. **CardPage (`Contexto do Cérebro`):** seção/aba no card listando itens vinculados (disponíveis para agentes e para o Orquestrador `NAC-158`) + botão *"Promover decisão"* em itens de `nobre decide`.
3. **Orquestrador Multi-Agente (`NAC-158`):** pacotes por papel (Produto recebe Reuniões/Specs; Arquiteto/Dev recebe ADRs/Regras; QA recebe Runbooks/Critérios) + injeção condicional por `path_glob`.
4. **CLI (`nobre`):**
   - `nobre blocos <termos> [--kind adr|regra|reuniao] [--project <nome>]`: passa a consultar todas as fontes ativas (nunca `human` nem `inbox`).
   - `nobre brain capture <arquivo>` / `nobre brain briefing [--project <nome>]`: captura rápida e briefing via terminal.

---

## 5. Evolução Técnica e Banco de Dados

> **Nota sobre migrações:** a última migração no `main` hoje é `037_trello.sql` (e `NAC-146` reserva a `038`). Ao iniciar a implementação em branch/worktree, usar a próxima numeração sequencial livre — nunca editar `027_knowledge.sql`.

### Mudanças principais no schema SQLite
1. **Generalizar `knowledge_sources`:** remover `CHECK (kind IN ('confluence'))`, passando a suportar `native`, `file`, `repo_folder`, `cockpit_card`, `web_clip`, `confluence`, `notion`, `drive`, `fireflies`.
2. **Estender `knowledge_documents`:**
   - `doc_kind` (`adr`, `reuniao`, `spec`, `regra`, `externo`, `card`, `nota`)
   - `agent_visibility` (`auto`, `rag`, `human`)
   - `path_glob` (TEXT, opcional — gatilho condicional de injeção)
   - `sync_scope` (`local`, `git_repo`, `team`)
   - `summary` (TEXT), `metadata_json` (TEXT: participantes, decisões extraídas, arquivo original, conflito detectado, `stale_note`)
   - `used_sessions` / `used_cards` (INTEGER)
   - Migração de dados sem perda: páginas Confluence existentes em `verificado` viram `status='ativo'`, `doc_kind='externo'`, `agent_visibility='rag'`; tabela `memories` é unificada/sincronizada como `doc_kind='regra'` com `agent_visibility='auto'` (ativas) ou `status='inbox'` (candidatas).
3. **Novas tabelas leves:**
   - `knowledge_links (id, from_doc_id, to_doc_id, to_card_key, kind, created_at)` — sustenta o Grafo (`Órbita Focal` e `Fluxo & Linhagem`).
   - `knowledge_threads` + `knowledge_thread_messages` — evolução de `knowledge_asks` para conversas multi-turno com escopo e citações persistentes.
   - `knowledge_repo_folders (id, project_id, rel_path, enabled, last_synced_at)` — pastas monitoradas dos repositórios locais.

---

## 6. Fatiamento Pragmático (Roadmap)

### Fatia 1 — Fundação Multi-Fonte + Nova UX/UI + Grafo Orbital *(Valor imediato sem conta externa)*
- Nova migração SQLite multi-fonte + migração segura dos dados de `027_knowledge.sql` e unificação de `Memórias` como `Regra de Agente` (com `path_glob`).
- Nova UI sem dupla sidebar: **`✦ Grafo` (`Órbita Focal` + `Fluxo & Linhagem`)**, **`Explorar`**, **`Inbox`** e **`Fontes`** + **Gaveta Global `⬆ Capturar` (`⌘⇧K`)**.
- 3 fontes nativas sem conta externa: **Editor Markdown/ADR (local ou salvo no repo Git)**, **Pastas monitoradas de repositórios** e **Upload/Drop de arquivos (`.md`, `.txt`, `.vtt`, `.srt`, `.docx`, `.pdf`) com triagem por IA (agente leve sem ferramentas)**.
- `nobre blocos` atualizado para buscar em todas as fontes ativas e respeitar `agent_visibility != 'human'`.

### Fatia 2 — Loop Fechado com Cockpit, Inteligência Ativa & Conversar 2.0
- **Destilação automática no `nobre done`** enviando síntese + regra sugerida + auto-conexões para o `Inbox`.
- **Detector de Contradições** na triagem + **Alerta de Frescor Git** + **Telemetria de uso** (`used_sessions`/`used_cards`).
- **`Conversar` 2.0:** threads multi-turno, multi-provider (Claude/Gemini/Codex/Kiro respeitando política da Empresa), drawer de citações e **`📋 Briefing Executivo`** 1-clique.
- **Integração `@brain` nos Terminais** e seção **Contexto do Cérebro** no `CardPage`.

### Fatia 3 — Conectores Plugáveis, Busca Híbrida & Compartilhamento do Time
- Confluence migrado para o modelo de conector opcional + novos conectores (**Web Clipper**, **Fireflies**, **Notion**, **Google Drive**).
- Busca híbrida (**FTS5 + embeddings locais** para busca semântica e auto-conexões ainda mais precisas).
- Pacotes de órbita por papel para o **Orquestrador Multi-Agente (`NAC-158`)** e sync seletivo (`sync_scope='team'`) no servidor do time (`NAC-82`).

---

## 7. O que Seria um Fracasso (Guardrails)

- Qualquer item `Só humano` (`agent_visibility='human'`) ou pendente no `Inbox` chegar a um agente de trabalho (`nobre blocos`, injeção automática, `@brain`, Pacote ou `Conversar`).
- O Second Brain travar ou degradar quando nenhum conector externo (Confluence/Notion/etc.) estiver configurado.
- O Grafo virar um emaranhado ilegível com 200+ itens (a `Órbita Focal` deve manter sempre no máximo Centro + 1 ou 2 órbitas visíveis).
- A captura/varredura de pastas do repositório ou checagem de frescor Git gastar tokens sem o usuário acionar (tudo que é local/Git roda sem LLM; LLM só atua sob demanda na triagem de arquivo importado, destilação de card, briefing ou conversa).
- Criar/editar ADR no repositório sobrescrever arquivos sem confirmação ou perder histórico Git.
- A injeção automática de Regras de Agente estourar o Token Budget silenciosamente (regras condicionais com `path_glob` só consomem budget quando o contexto bate com o caminho).
