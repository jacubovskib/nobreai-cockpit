# Scrum e produto no Cockpit: sprint, backlog, roadmap e relatórios (NAC-53)

Data: 2026-12-01. Card: NAC-53. Épico: NAC-35 (servidor do time). Status:
rascunho para aprovação.

Mock aprovado pelo usuário ("a tela no NAC-53 está aprovada, vamos com o que
foi desenhado"): https://claude.ai/artifact/HDNkMWcbVEcqD6eezDCky4, com cinco
telas: Sprint ativo, Backlog, História TIME-24, Roadmap e Relatórios. Os dados
do mock são fictícios. Cada elemento visível nele é requisito. O que o mock não
mostra está decidido aqui (seção "Decisões do redator") ou listado em
"Perguntas abertas".

## Intenção

O servidor do time (NAC-35) já mostra para produto o board dos cards que sobem
do `nobred` de cada dev. Ainda não existe um lado de produto: sprint, backlog
priorizado, história com critérios de aceite, roadmap de épicos e relatórios.
A spec do NAC-35 deixou isso de fora de propósito (veja
`docs/superpowers/specs/2026-11-18-cockpit-do-time-design.md`, "Fora do
escopo"), e a de tipos e hierarquia (NAC-55) também.

Esta é a camada seguinte. O PO e o Scrum Master passam a planejar e acompanhar o
time no Cockpit, com duas diferenças em relação a um Jira:

- **A história nasce ligada ao trabalho dos agentes.** Cada história do sprint
  mostra os cards de implementação (`NAC-n`) que os agentes dos devs abriram
  para ela, com onde parou, plano, perguntas e custo.
- **Os números vêm do trabalho real, não de planilha.** Velocidade, burndown,
  tempo de ciclo e custo de IA por ponto são calculados a partir dos aceites,
  das sessões e do custo que já sobem do Cockpit local. Ninguém preenche nada
  para gerar relatório.

## Objetivos

1. **Sprint ativo.** O board do sprint tem quatro colunas de produto (A fazer,
   Em andamento, Revisão, Concluído). Mostra a meta, os pontos concluídos, o
   custo de IA contra o orçamento e o que precisa de atenção. Tem filtro por
   responsável e "Só com pergunta para produto".
2. **Backlog e planejamento.** O backlog é ordenado à mão e tem estado de
   "pronta para sprint" calculado. O próximo sprint é montado arrastando itens,
   com a velocidade real como referência de capacidade. Há um painel de
   refinamento com a sugestão de estimativa do agente.
3. **História.** A página da história junta o texto da história, os critérios de
   aceite marcáveis, as perguntas entre produto e o agente do dev, a atividade,
   os cards de implementação, "Levar para um agente" e o esforço até agora.
4. **Roadmap de épicos.** Uma linha do tempo em sprints mostra, para cada épico,
   o andamento e a previsão calculada pela velocidade real. Ela tem uma faixa de
   entregas (marcos).
5. **Relatórios.** Velocidade média, previsibilidade, tempo de ciclo, custo de
   IA por ponto e tempo de resposta de produto. Há gráficos de burndown e de
   velocidade, uma tabela por pessoa e uma exportação para a review.
6. **Sem datas previstas.** Cronogramas mostram ordem e andamento. Previsão é
   sempre "em qual sprint", nunca uma data do calendário (memória do projeto;
   veja a pergunta aberta 1).

## Fora desta entrega

- **Mais de um time por instância.** O seletor "Time Plataforma ▾" do mock
  mostra o nome do time, sem menu (decisão D3).
- **Feriados e calendário de trabalho por pessoa.** Os dias úteis são de segunda
  a sexta, no fuso do time.
- **Capacidade por pessoa (férias, alocação parcial)** e planejamento por horas.
- **Épico com meta em data.** No mock isso aparece como item de backlog
  (TIME-45). Aqui a meta do épico é um número de sprint (D14).
- **Notificações fora do Cockpit** (Slack, e-mail, resumo para a daily). No mock
  elas aparecem como épico "Notificações" e itens TIME-38 e TIME-43, que são
  dados de exemplo, não escopo.
- **SSO** (TIME-42 no mock).
- **Métricas de fluxo além das quatro descritas.** Ficam de fora o CFD, o
  throughput por tipo e o tempo em cada coluna.
- **Agente que começa a trabalhar sozinho.** Isso vale também para a estimativa:
  o agente só estima quando o dev manda (D21).
- **Integração com Jira** (NAC-54). Sprint e pontos não vão para o Jira nesta
  entrega.
- **Do que o mock mostra mas pertence a outros cards:**
  - MCP e OAuth (NAC-90). Só o que a camada Scrum exige dele está listado em
    "Dependências".
  - Descida dos atribuídos (NAC-89).
  - Instalação na AWS (NAC-82).

## O que seria um fracasso

- **Um número inventado ou preenchido à mão.** Exemplos: velocidade "estimada"
  sem sprint encerrado, burndown com pontos que ninguém aceitou, custo de IA
  "aproximado".
  - Sem dado, a tela diz "sem histórico ainda" e explica o que falta.
  - Não há preenchimento retroativo de sprints antigos.
- **A coluna de produto mentir.** Exemplos: história em Em andamento cujo agente
  sumiu há horas sem aviso; Concluído sem aceite de alguém.
- **Pontos contados duas vezes.** Os pontos de uma história não podem somar com
  os pontos dos cards de implementação dela.
- **Revisão contar como entregue.** Só o aceite queima o burndown.
- **Uma data prevista aparecer na tela** (veja a pergunta aberta 1).
- **Texto de produto virar ordem para um agente sem um humano no meio.** Isso
  vale para o critério de aceite, a resposta e o pedido de estimativa. É o
  anti-objetivo do NAC-35.
- **O hook do dev ficar mais lento ou depender de rede** por causa de sprint,
  critério ou estimativa.
- **Custo que o dev marcou como "não compartilhar" aparecer** em algum
  relatório, ou ser estimado.

## Como funciona hoje

### Servidor do time (`internal/team`)

- **Configuração do time.** Guarda só o nome e o prefixo de chave:
  `internal/team/store/migrations/001_init.sql:4-8`. O prefixo é o `PRD` do
  NAC-35; o `TIME-24` do mock é só um prefixo `TIME`.
- **Card do time.** Está em `001_init.sql:85-111`. Tem chave, projeto
  obrigatório (`project_id NOT NULL`), título, objetivo e critério de pronto
  como campos de texto com data, autor e origem, além de responsável, coluna
  (as cinco do Cockpit), criação, cancelamento e `dev_json`.
  - **Não tem** tipo, épico, prioridade, pontos, sprint, ordem de backlog,
    aceite de produto nem critérios de aceite estruturados. O critério de
    pronto é um texto só.
- **Histórico de mudanças.** `card_changes` (`001_init.sql:115-125`) guarda
  campo, valor antigo, valor novo, origem e hora.
  - A coluna movida pela sincronização entra com a hora em que o retrato
    chegou, não com a hora local da mudança (`internal/team/store/sync.go:116-121`).
  - Aprovar e devolver gravam a coluna com a hora da ação
    (`internal/team/store/cards.go:375-433`).
- **Perguntas.** Estão em `001_init.sql:127-141`, com `asked_by_side` e
  `addressed_to`.
  - Toda pergunta que vem de um dispositivo é gravada como `dev`→`dev`, com a
    hora de chegada (`internal/team/store/sync.go:306-310`).
  - Ainda não existe `nobre ask --produto`. Nenhuma pergunta do agente chega
    marcada como "para produto".
- **Ligação com o dispositivo.** O card que veio de um dispositivo guarda
  `owner_device_id`, `local_card_id`, `live`, `synced_at` e `sync_stopped_at`
  (`internal/team/store/migrations/002_sync.sql:32-39`).
  - A chave local (`NAC-61`) chega no retrato (`Snapshot.LocalKey`,
    `internal/team/syncproto/syncproto.go:104`, preenchida em
    `internal/teamsync/snapshot.go:67`), mas **não é gravada**:
    `createFromSnapshot` não tem coluna para ela (`internal/team/store/sync.go:230-262`).
  - Chaves `NAC-n` se repetem entre devs.
- **Retrato do card** (`syncproto.go:82-113`).
  - Leva os campos do dev e as sessões resumidas (`syncproto.go:69-80`): agente,
    modelo, início e fim com a hora local, duração, tokens e custo. Tokens e
    custo são ponteiros, e `nil` quer dizer "não compartilhado"
    (`internal/teamsync/snapshot.go:41-50` e `:143-187`).
  - Leva o custo total do card (`Dev.CostUSD`).
  - **Não leva** tipo, épico, prioridade, pontos, as tarefas do plano
    (`plan_tasks`, `internal/store/migrations/021_plan_tasks.sql:6-17`) nem para
    quem é a pergunta.
- **API.** As rotas estão em `internal/team/api/server.go:59-103`: membros,
  projetos, cards (listar, criar, editar, aprovar, devolver, cancelar),
  perguntas, markdown e as rotas de sincronização de subida.
  - Não há rota de descida (NAC-89) nem MCP (NAC-90).
  - `NewCard` e `CardPatch` só conhecem título, objetivo, critério de pronto e
    responsável (`internal/team/store/cards.go:80-90`).
- **Web do time** (`web/src/team`, entrada `web/team.html`).
  - Navegação no topo com Board, Novo card e Time (`web/src/team/App.tsx:38-46`).
    As rotas são `/`, `/card/:key`, `/novo`, `/time` e `/dispositivo`
    (`App.tsx:64-77`).
  - O board marca "sem notícia" e "ao vivo" pela última notícia do dispositivo
    (`web/src/team/pages/Board.tsx:11-23`). O limite vem de `stale_after_min`,
    em `internal/team/api/admin.go:43`, com padrão de 10 min.
  - A página do card tem Aprovar e Devolver (`web/src/team/pages/CardPage.tsx:237-275`)
    e Copiar como markdown (`CardPage.tsx:291-310`). O markdown sai de
    `internal/team/cardmd/cardmd.go`, e a seção "Pedido de produto" fica em
    `cardmd.go:116-124`.

### Cockpit local

- **Tipo, épico, prioridade, pontos e labels.** Já existem no card local
  (`internal/store/migrations/023_card_hierarchy.sql:1-12`), com as regras do
  NAC-55: só épico é pai, e a coluna do épico é calculada pelas filhas.
- **Fila de saída.** O gatilho que suja o card na fila
  (`internal/store/migrations/024_team_sync.sql:70-77`) **não** olha tipo,
  pai, prioridade nem pontos. Mudar esses campos no local não sobe.

### O que já está em andamento

Situação no `main` em 2026-12-01:

- **NAC-88:** ainda faltam tipo, épico, prioridade e pontos no servidor do time,
  o resumo em linguagem de produto e o filtro "Esperando produto". O que já
  entrou com essa chave foram ajustes da web do time (merge `463b1d7`: convite,
  remoção de membro, formulários). O servidor continua sem essas colunas.
- **NAC-89:** a descida ainda não existe.
- **NAC-90:** MCP e OAuth ainda não existem.
- **NAC-91:** o endurecimento já entrou no `main` (merge `080486c`: limite
  global de logins, aviso de proxy, `nobre-team` no `make install`). Não criou
  migração. O servidor segue com `001` e `002`.
- **NAC-82:** servidor na AWS. O rascunho em `docs/plano-aws.html` não está
  versionado. Ele prevê gRPC (Connect) para a ponte com o `nobred` a partir da
  fase 2 e não descreve os três modos de instalação.
- **Migrações locais:** a última no `main` é a `024`. O branch
  `feat/jira-fatia-1` reserva a `025`.

## Desenho

### Vocabulário

Os nomes abaixo valem no código, na API e nas telas.

- **Item:** card do time que é unidade de planejamento, do tipo `historia`,
  `tarefa` ou `bug`. Tem pontos, critérios de aceite, ordem no backlog e,
  quando planejado, um sprint. As telas chamam qualquer item de "história"
  quando o tipo não importa, como faz o mock ("7 histórias").
- **Card de implementação:** card que o Cockpit local de um dev abriu para
  trabalhar num item. É um card do time como os de hoje (sobe pela
  sincronização, tem chave do time e chave local `NAC-n`) com um campo novo,
  `story_id`, que aponta para o item.
  - Um item tem zero ou mais cards de implementação. No mock, TIME-24 tem NAC-61
    e NAC-63.
- **Card avulso:** card que subiu de um dev sem item e que produto não trouxe
  para o backlog. Aparece no "Board dos agentes" (o board de hoje), não no
  backlog nem nos relatórios de sprint.
- **Épico:** card do time do tipo `epico` (NAC-88). É pai de itens.
- **Estado de produto:** a coluna do item no sprint: `a_fazer`, `em_andamento`,
  `revisao` ou `concluido`. É **calculado** a partir dos cards de implementação
  e do aceite. Nunca é arrastado.
- **Aceite:** um membro aceita o item. Isso grava `accepted_at` e é o único
  evento que conta como entrega nas métricas.

A hierarquia tem três níveis no máximo: épico, item, card de implementação. Um
card de implementação não tem cards de implementação. Um item não pode ser card
de implementação de outro item. O épico continua como no NAC-55.

### Onde a camada vive

- **Servidor.** Tudo fica no servidor do time: tabelas no banco do time, regras
  e métricas calculadas no store em Go (`internal/team/store`), rotas em
  `internal/team/api` e telas na web do time (`web/src/team`).
- **Lado do dev.** Ganha só o que precisa para ligar o trabalho ao item:
  - a chave do item no retrato do card de implementação;
  - as tarefas do plano no retrato;
  - para quem é a pergunta;
  - mais adiante, critérios e estimativa (fatias 4 e 5).
- **Modos de instalação do NAC-82.**
  - **A** (`nobred` local, front e back na nuvem): as telas vêm com o
    `nobre-team`.
  - **B** (só o back na nuvem, `nobred` local): o rascunho da AWS não descreve
    como a web chega ao navegador nesse modo. A camada exige do NAC-82 que o
    bundle de `web/src/team` seja servido por alguém, e que toda leitura passe
    pela API do time. Não há leitura direta do banco pela web.
  - **C** (só o banco na nuvem): o `nobre-team` roda local com o banco remoto.
    As métricas usam SQL simples (seleção, junção, soma) e fazem as contas de
    data em Go, sem funções de data do SQLite (`strftime`, `julianday`) nem
    `json_extract`. Assim um banco remoto de outro motor não quebra a camada.

### Navegação (todas as telas)

A web do time troca a barra de topo (`web/src/team/App.tsx:38-46`) pela barra
lateral do mock:

- **Topo.**
  - Logo, "NobreAI Cockpit" e o subtítulo "time · servidor do time".
  - O nome do time (`settings.name`). Fica sem menu enquanto há um time por
    instância (D3).
- **Seção "Produto".**
  - Sprint ativo (`/sprint`).
  - Backlog (`/backlog`).
  - Roadmap (`/roadmap`).
  - Relatórios (`/relatorios`).
- **Seção "Engenharia".**
  - Board dos agentes (`/`): o board de hoje, renomeado.
  - Sala de controle, Cards, Worktrees e Analytics, que o mock lista, são telas
    do Cockpit local e não existem no servidor. A web do time não as mostra
    (D4).
  - Novo card e Time (admin) continuam acessíveis: "Novo card" vira o botão
    "Nova história" das telas de produto e continua na rota `/novo`; "Time"
    fica no rodapé da barra, só para admin.
- **Rodapé.**
  - Bolinha verde e "servidor do time conectado" quando a última chamada à API
    respondeu. Senão, bolinha cinza e "sem conexão com o servidor do time".
  - "N membros · M nobred sincronizados". N são os membros não removidos. M são
    os dispositivos não revogados com última notícia dentro de `StaleAfter`.
- **Página inicial.** Continua `/` (Board dos agentes). Com sprint ativo, quem
  entra sem caminho vai para `/sprint` (D5).

### Tela 1: Sprint ativo (`/sprint`)

**Cabeçalho**

- Trilha: "Produto / Sprint ativo".
- Título: "Sprint 14 · Time Plataforma", com o nome do sprint e o nome do time.
- Linha de baixo: "18 nov – 1 dez · faltam 6 dias úteis · Scrum Master: Diego".
  - As datas são `start_date` e `end_date` do sprint ativo. O sprint já
    começou, então são datas reais da caixa de tempo, não previsão.
  - "faltam N dias úteis" conta os dias de segunda a sexta depois de hoje até
    `end_date`, inclusive, no fuso do time. No último dia aparece "último dia".
    Depois de `end_date` aparece "passou do fim há N dias úteis", sem encerrar
    sozinho.
- Botões:
  - **Colar markdown**: abre o formulário de novo item preenchido pelo texto
    colado.
  - **Encerrar sprint**: veja as regras.
  - **Nova história**: abre o formulário de novo item.

**Faixa de resumo** (quatro blocos)

1. **Meta do sprint:** o `goal` do sprint.
2. **Pontos concluídos:** "11 de 34 · 5 em revisão".
   - 11 é a soma dos pontos dos itens aceitos no sprint. 34 é o escopo atual (a
     soma dos pontos dos itens no sprint agora). 5 é a soma dos pontos dos itens
     em `revisao`.
   - A barra tem três segmentos: concluído, em revisão e o resto.
   - Itens sem pontos geram o aviso "N sem estimativa".
3. **Custo de IA no sprint:** "US$ 142 de 300".
   - O valor segue a fórmula M5. "de 300" é o orçamento do sprint
     (`ai_budget_usd`).
   - Sem orçamento, aparece só o valor, sem barra.
   - Acima do orçamento, a barra fica no tom de aviso e o texto diz "acima do
     orçamento". Não é limite duro.
4. **Precisa de atenção:** até duas linhas.
   - "N pergunta(s) do agente esperando produto": perguntas abertas com
     `addressed_to=product` nos itens do sprint e nos cards de implementação
     deles.
   - "N card(s) sem notícia há X": cards de implementação de itens do sprint em
     `em_andamento` cujo dispositivo dono está sem notícia há mais de
     `StaleAfter`. X é o maior atraso.
   - Sem nada, aparece "nada esperando produto".

**Filtros** (barra `role="toolbar"`)

- "Responsável": chips Todos, mais um chip por membro com item no sprint.
- **Só com pergunta para produto:** mostra só itens com pergunta aberta para
  produto, no item ou num card de implementação dele.
- Os dois filtros se somam. Coluna sem item no filtro mostra "Nenhuma história
  com esse filtro."

**Colunas.** Cada coluna tem bolinha de cor, nome, "N · X pts" (contando só o
que passa no filtro) e uma dica fixa:

| coluna | dica |
|---|---|
| A fazer | Atribuída; o dev ainda não clicou em Projetar |
| Em andamento | Uma sessão de agente trabalha no card ligado |
| Revisão | O agente declarou pronto; falta aceite |
| Concluído | Aceito por produto |

**Cartão do item** (link para a página da história)

- **Linha 1:** ícone e nome do tipo (História, Bug, Tarefa), chave e pontos.
  Sem pontos aparece "?".
- **Título.**
- **Épico:** nome na cor do épico, ou nada se não houver épico.
- **Pergunta para produto:** com pergunta aberta para produto, aparece "Agente
  perguntou: falta resposta de produto" com ícone.
- **Linha de pessoa:**
  - inicial e nome do responsável (sem responsável: "–" e "sem responsável");
  - o agente da sessão mais recente entre os cards de implementação, com a cor
    do agente (Claude Code, Codex, Kiro). Fica oculto se não houver sessão;
  - o custo do item (M5, custo do item), sem casas decimais acima de US$ 100.
- **Linha de sinal:** bolinha e texto. A primeira regra que vale decide:

| situação | texto | bolinha |
|---|---|---|
| aceito | "aceito por Ana em 21 nov" | cinza |
| card de implementação ao vivo (`live` e dispositivo com notícia dentro de `StaleAfter`) | "ao vivo · NAC-61" | verde |
| card de implementação em `em_andamento` sem notícia além de `StaleAfter` | "sem notícia do nobred há 3 h" | amarela |
| estado `revisao` e há um sinal de teste no card de implementação (D8) | "testes verdes · NAC-58" | cinza |
| estado `revisao` | "aguardando aceite da Ana há 5 h" (o PO do time, D10; sem PO: "aguardando aceite há 5 h") | cinza |
| card de implementação em `pausado` | "pausado · NAC-61: <motivo>" (motivo da pausa, ou "sessão encerrada") | cinza |
| a descida (NAC-89) confirmou a entrega ao dispositivo do responsável | "chegou no Cockpit da Carla há 2 h" | cinza |
| item com responsável | "atribuída a Carla há 2 h" | cinza |
| demais | "aberto por Ana pela web" (criador e origem, D16) | cinza |

"há X" usa minutos abaixo de 1 h, horas abaixo de 48 h e dias a partir daí.

**Sem sprint ativo.** A tela mostra "Nenhum sprint ativo", com o link "Ir para o
Backlog" para planejar e iniciar. Se houver um sprint planejado, aparece também
"Sprint 15 está pronto para começar". A rota `GET /api/sprint` devolve 204.

### Tela 2: Backlog e planejamento (`/backlog`)

**Cabeçalho**

- Trilha "Produto / Backlog" e título "Backlog e planejamento".
- Subtítulo: "Arraste histórias para o Sprint 15. A estimativa do agente olha
  cards parecidos já entregues."
- Botões: Colar markdown e Nova história.

**Bloco do próximo sprint** (o sprint `planejado`; há no máximo um)

- Título: "Sprint 15 · próximo". As datas do mock ("2 – 15 dez") **não**
  aparecem antes de o sprint começar (pergunta aberta 1).
- Meta: o campo `goal`, editável no próprio bloco.
- Capacidade: "X de 31 pts · velocidade média das últimas 3 sprints".
  - X é a soma dos pontos dos itens do sprint planejado. 31 é a velocidade média
    (M2).
  - A barra fica no tom de aviso acima de 100%.
  - Sem sprint encerrado, aparece "X pts · sem velocidade medida ainda".
- **Iniciar sprint:** fica desabilitado enquanto há um sprint ativo, com a dica
  "encerre o Sprint 14 antes".
- Linhas: tipo, chave, título, épico, estado de pronto (bolinha e texto),
  pontos e avatar do responsável.
- Sem sprint planejado, o bloco mostra "Planejar o próximo sprint". O botão cria
  o sprint com o número seguinte.

**Bloco Backlog**

- Resumo: "7 histórias · 16 pts estimados · 4 prontas". "pts estimados" soma só
  os pontos aceitos. A sugestão do agente não entra.
- Botão **Só prontas para sprint**: alterna o filtro.
- Linhas, na ordem do backlog:
  - tipo, chave;
  - título e, embaixo, a origem (D16). Exemplos: "criada por Ana no Claude, via
    MCP", "criada por Ana pela web", "colada de um markdown do Gemini", "aberto
    pelo agente da Carla, aprovado por Ana", "criada por Bruno pelo terminal
    (nobre team)";
  - épico, estado de pronto;
  - pontos:
    - "8 pts" quando estimado;
    - "agente: 5 pts", em destaque azul, quando há sugestão do agente ainda não
      aceita;
    - "?" quando não há nada;
  - avatar do responsável (sem responsável: "–").
- **Arrastar:**
  - backlog ↔ sprint planejado;
  - reordenar dentro do backlog;
  - reordenar dentro do sprint planejado (só visual; a ordem do sprint não tem
    efeito em métrica).
- **Alternativa de teclado e leitor de tela:** menu "⋯" por linha com "Mover
  para o Sprint 15", "Voltar ao backlog", "Subir", "Descer", "Para o topo" e
  "Para o fim". Arrastar sem alternativa é inacessível.
- **Clique na linha:** seleciona o item no painel de refinamento. Duplo clique,
  ou a chave como link, abre a página da história.
- **Filtro "Propostas dos devs (N)":** aparece quando há cards avulsos que um
  agente marcou como proposta (fatia 5). Com o filtro ligado, cada linha tem
  "Trazer para o backlog" e "Ligar a uma história".

**Estado de pronto.** É calculado na leitura, e a primeira linha que falha
decide o texto:

| ordem | condição para passar | texto quando falha | bolinha |
|---|---|---|---|
| 1 | objetivo preenchido; para `historia`, no formato "como… quero… para…" (D11) | em refinamento | cinza |
| 2 | pelo menos um critério de aceite | falta critério de aceite | amarela |
| 3 | `points` não nulo | falta estimativa | amarela |
| 4 | projeto do time escolhido (o projeto aponta o repositório) | falta escolher o projeto | amarela |
| — | tudo passou | pronta | verde |

**Painel de refinamento** (lateral, do item selecionado)

- "Refinamento", a chave e o título.
- **Sugestão do agente** (fatia 5), quando existe sugestão pendente:
  - "Sugestão do Claude Code de Bruno" (agente e membro);
  - o texto da sugestão: pontos, cards parecidos com dias e custo, e a quebra
    sugerida;
  - os botões **Quebrar em N**, que só aparece se a sugestão traz quebra, e
    **Aceitar X pts**.
  - Sem sugestão, o bloco mostra "Pedir estimativa ao agente do responsável".
    Fica desabilitado sem responsável ou antes da fatia 5. Há também o campo
    manual de pontos.
- **"Pronta para sprint quando":** as quatro condições da tabela, cada uma com
  ✓ ou !. A condição 3 aparece como "Estimativa ainda não aceita" quando há
  sugestão pendente.
- **"De onde vêm as histórias":**
  - o texto do mock: "Produto escreve no assistente que preferir. O Cockpit
    recebe pelo conector MCP ou pelo markdown colado, e a história entra aqui
    com a origem anotada.";
  - os chips das origens distintas dos itens abertos do backlog, por exemplo
    "Claude · MCP", "ChatGPT · MCP", "Gemini · markdown" e "Web do time".
    "Web do time" aparece sempre (D16).

### Tela 3: História (`/historia/:key`)

- `/card/:key` de um item redireciona para `/historia/:key`.
- A página de card de hoje continua servindo cards de implementação e avulsos.
  Ela ganha a linha "Implementa TIME-24 · <título>" com link, e o botão "Trazer
  para o backlog" ou "Ligar a uma história" quando o card é avulso.
- No Board dos agentes, o card de implementação ganha o chip da chave do item
  (D27).

**Cabeçalho**

- Trilha: "Sprint 14 / TIME-24". O sprint é link para `/sprint`, ou para
  `/backlog` se o item não está no sprint ativo.
- Chips: chave, tipo, estado de produto ("Em andamento") e épico.
- Título.
- Linha de metadados: "Sprint 14 · Pontos 5 · Prioridade alta · PO Ana ·
  Responsável Bruno · Criada por Ana no Claude, via MCP, em 19 nov".
  - Os campos são editáveis no lugar: sprint (seletor entre o ativo, o planejado
    e "backlog"), pontos, prioridade, responsável, épico e projeto.
  - O PO é o do time (D10) e não se edita aqui.

**Coluna principal**

1. **História:** o objetivo. No formato "Como X, quero Y, para Z", o X aparece
   em negrito. O texto é editável.
2. **Critérios de aceite:** "N de M" no canto. Cada critério tem um checkbox
   (marcar ou desmarcar), o texto e uma nota abaixo:
   - marcado por agente: "verificado pelo agente · <nota>", em verde (fatia 4);
   - marcado por membro: "aceito por Ana";
   - não marcado com nota do agente: a nota, por exemplo "em andamento no
     NAC-61";
   - não marcado sem nota: "falta aceite de produto".

   O critério também pode ser editado (texto), reordenado, acrescentado e
   removido.
3. **Perguntas entre produto e dev:** com a dica "a resposta volta para o card do
   agente". Mostra todas as perguntas do item e dos cards de implementação dele,
   da mais recente para a mais antiga. Cada pergunta tem:
   - **Cabeçalho:** cor e nome do agente, "de Bruno", a chave local do card de
     implementação e a hora (por exemplo "Claude Code de Bruno · NAC-61 · hoje,
     10:15"). A pergunta feita por membro na web mostra "Ana · web".
   - **Estado:** "esperando Ana" (PO), "esperando produto" (sem PO),
     "esperando o dev" (pergunta de produto ao dev) ou "respondida".
   - **Texto.**
   - **Resposta:** autor, hora e texto.
     - Com a fatia 4, aparece embaixo "Entregue ao NAC-61 como resposta (nobre
       answer). O agente lê na próxima ação." quando a descida confirma a
       entrega.
     - Antes da confirmação, aparece "a caminho do NAC-61".
   - **Pergunta aberta para produto:** traz o campo "Sua resposta" com o
     placeholder "Escreva para o agente e para o dev…" e os botões:
     - **Responder e enviar ao card**, que chama a rota de resposta existente;
     - **Perguntar ao meu agente**, que copia para a área de transferência um
       markdown com a história, os critérios e a pergunta, para o PO colar no
       assistente dele (D18).
   - **Perguntar ao dev**, embaixo do fio, abre uma pergunta nova
     `addressed_to=dev` no card de implementação mais recente. Sem card de
     implementação, a pergunta fica no item.
4. **Atividade:** lista em ordem cronológica, com hora, bolinha da pessoa ou do
   agente e "**quem** o quê". Os eventos vêm de `card_changes` do item e dos
   cards de implementação, das perguntas e dos aceites (veja "Atividade" em
   Regras). Exemplos do mock:
   - "Ana criou a história no Claude, pelo conector do Cockpit";
   - "Diego estimou 5 pts no planejamento do Sprint 14";
   - "Bruno clicou em Projetar implementação; o Cockpit local criou NAC-61";
   - "Claude Code registrou o plano com 4 tarefas";
   - "Claude Code perguntou para produto sobre <início da pergunta>";
   - "Claude Code atualizou onde parei: <início>";
   - "Ana respondeu a pergunta; a resposta foi entregue ao NAC-61".

**Coluna lateral**

1. **Cards de implementação:** um bloco por card, do mais recente ao mais antigo.
   - Chave local e estado: "ao vivo", "sem notícia há X", "pausado",
     "revisão", "concluído", "backlog do dev" (coluna `backlog`) ou
     "cancelado".
   - Título.
   - "Onde parei:", quando há.
   - "Plano · 2 de 4 tarefas" com barra segmentada (uma parte por tarefa,
     preenchida as concluídas), quando há plano.
   - Agente, membro dono, "N sessões" e custo.
   - Card bloqueado mostra "0 sessões · bloqueado por NAC-61".
   - A chave leva à página do card de implementação no servidor
     (`/card/:teamKey`). A chave do time aparece no `title` do link.
2. **Levar para um agente:**
   - **Projetar implementação:** na web do time é sempre informativo e
     desabilitado, porque só o dev dispara o agente (anti-objetivo do NAC-35).
     O texto muda com o estado:
     - "Projetar implementação · o Bruno inicia no Cockpit dele" quando há
       responsável e nenhum card de implementação;
     - "Projetar implementação · já iniciado por Bruno" quando há card de
       implementação;
     - "Projetar implementação · atribua a alguém" sem responsável.
   - **Copiar como markdown:** o markdown do item (D17). Depois do clique o
     botão mostra "Markdown copiado".
   - **Ver pacote de retomada:** abre num diálogo, só leitura, o markdown do item
     seguido do markdown de cada card de implementação aberto. É o que um agente
     receberia.
   - Nota: "O markdown leva história, critérios, decisões e perguntas abertas.
     Cole no ChatGPT, Gemini ou qualquer assistente."
3. **Esforço até agora** (somado de todos os cards de implementação):
   - Custo de IA: custo do item (M5).
   - Tempo em sessão: soma de `duration_s` das sessões.
   - Tokens: soma de entrada, saída, escrita e leitura de cache das sessões que
     compartilham tokens. É a mesma conta da página do card local
     (`web/src/pages/CardPage.tsx:80`) (D9).
   - "Média de N pts": média do custo dos itens aceitos com os mesmos pontos (M6).
     Fica oculto com menos de 3 itens comparáveis.
4. **O que produto vê:** texto fixo do mock. "Sobe para o servidor do time:
   título, onde parei, plano, decisões, perguntas e custo. Prompts, transcript,
   comandos e código ficam na máquina do dev."

**Ações de produto no item**

- **Aceitar:**
  - No estado `revisao`, pede confirmação ("Aceitar TIME-24 e mover para
    Concluído?").
  - Exige todos os critérios marcados. Senão, 409 com "marque os N critérios
    que faltam antes de aceitar".
  - Em `a_fazer` ou `em_andamento`, aceitar também é permitido, com o aviso
    "nenhum card de implementação chegou a Revisão; aceitar mesmo assim?" (D12).
  - Aceitar aprova (`Approve`) os cards de implementação que estão em `revisao`.
- **Devolver:** só em `revisao`. Pede um motivo, que vira uma pergunta
  `addressed_to=dev` no card de implementação mais recente em `revisao`, e faz
  `Return` em cada card de implementação em `revisao`.
- **Reabrir:** só num item aceito do sprint ativo. Limpa `accepted_at`, e o
  estado volta a ser calculado.
- **Cancelar:** a rota existente. O item sai do sprint (registro de saída) e do
  backlog.

### Tela 4: Roadmap de épicos (`/roadmap`)

**Cabeçalho**

- Trilha "Produto / Roadmap" e título "Roadmap de épicos".
- Subtítulo: "A previsão usa a velocidade real do time, medida pelos cards dos
  agentes. Clique num épico para ver o detalhe."
- Botão **Novo épico**: abre o formulário de card com tipo `epico`, nome,
  descrição (objetivo), cor e meta em sprint (opcional).

**Linha do tempo** (rolagem horizontal abaixo de 900 px)

- **Colunas:** os 2 sprints encerrados mais recentes, o ativo e os 4 seguintes,
  sete no total, como no mock.
  - Cada coluna tem nome e linha de baixo.
  - Sprints encerrados e o ativo mostram as datas reais.
  - Os seguintes mostram "próximo" (o planejado) ou "+2", "+3", "+4". Nunca
    aparece data (pergunta aberta 1).
  - O ativo leva "· atual" e destaque.
  - Os sprints futuros são **virtuais** (numeração seguida), exceto o
    planejado.
  - Sem sprint ativo, a coluna "atual" é o planejado ou o próximo número.
- **Linhas:** uma por épico aberto ou concluído nos sprints visíveis, na ordem do
  primeiro item no backlog.
  - À esquerda: nome e estado em texto colorido (tabela abaixo).
  - Barra (`button`, `aria-pressed`, `aria-label` "<nome>, N% concluído"):
    - vai da coluna de início à coluna da previsão média (R4);
    - o preenchimento é o percentual concluído (pontos aceitos ÷ pontos
      estimados do épico), escrito dentro da barra quando maior que zero;
    - o trecho entre a previsão média e a pessimista aparece mais claro (a
      faixa);
    - barra fora da janela de sete colunas é cortada, com seta na borda.
  - Clicar seleciona o épico no detalhe.
- **Faixa "Entregas":** um chip por marco ("v0.3 · time beta"), alinhado ao fim
  da coluna do sprint em que o marco cai (R5).
  - O chip fica verde quando todos os épicos do marco estão aceitos ou com
    previsão dentro do sprint ativo. Senão, fica neutro.
  - Marco entregue mostra "entregue".

**Estado do épico** (a primeira linha que vale decide)

| situação | texto | cor |
|---|---|---|
| tem itens e todos foram aceitos | concluído | verde |
| nenhum item, ou nenhum item com pontos | ideia | cinza |
| algum card de implementação de item do épico em `em_andamento` sem notícia há mais de 24 h | atenção: N card(s) sem notícia | amarela |
| tem meta e a previsão média passa da meta | atenção: previsão Sprint X, meta Sprint Y | amarela |
| nenhum item começou (sem card de implementação e sem aceite) | planejado | cinza |
| tem meta e a previsão média está dentro dela | no prazo | verde |
| demais | em andamento | verde |

**Detalhe do épico** (abaixo da linha do tempo)

- Quadrado na cor, nome, estado e descrição.
- Quatro números:
  - **Histórias:** "9 de 11 prontas" (itens aceitos de itens não cancelados);
  - **Pontos:** "36 de 44" (pontos aceitos de pontos estimados). Sem nenhum
    ponto, aparece "sem estimativa";
  - **Custo de IA:** soma do custo dos itens (M5);
  - **Previsão:** "Sprint 15" (média) com "faixa 15–16" embaixo. Aparece
    "concluído" ou "a definir" (R4).
- Painel **"Como a previsão é feita"**, com o texto do mock e a velocidade real
  no lugar do número: "Pontos que faltam no épico divididos pela velocidade
  média das últimas 3 sprints (31 pts). A faixa mostra o melhor e o pior sprint.
  Cards sem notícia há mais de um dia entram como risco." A regra é a R4
  (pergunta aberta 5).

### Tela 5: Relatórios (`/relatorios`)

**Cabeçalho**

- Trilha "Produto / Relatórios" e título "Relatórios do time".
- Subtítulo: "Tudo calculado dos cards e sessões reais. Ninguém preenche
  planilha."
- Seletor de sprint: o ativo por padrão, ou qualquer encerrado. O mock não mostra
  o seletor; ele é necessário para a review do sprint encerrado (D19).
- Botão **Exportar para a review**: baixa `sprint-<n>.md` e oferece "Copiar"
  (R8).

**Indicadores** (cinco blocos com valor e legenda)

| bloco | valor | legenda | fórmula |
|---|---|---|---|
| Velocidade média | "31 pts" | "últimas 3 sprints" | M2 |
| Previsibilidade | "97%" | "entregue sobre comprometido" | M3 |
| Tempo de ciclo | "2,4 dias" | "de Projetar ao aceite" | M4 |
| Custo de IA por ponto | "US$ 4,20" | "média do Sprint 13" (o último encerrado) | M5 |
| Resposta de produto | "38 min" | "mediana para perguntas do agente" | M7 |

- Com menos de 3 sprints encerrados, a legenda diz "últimas N sprints".
- Com zero sprints encerrados, o valor é "—" e a legenda é "sem sprint encerrado
  ainda".

**Burndown do sprint selecionado** (M1)

- Título "Burndown · Sprint 14" e subtítulo "pontos restantes por dia útil".
- Legenda: Ideal (tracejada) e Real.
- Eixo X com os dias úteis do sprint (`D_0 … D_{N−1}`, M1), rótulo a cada dois.
  Eixo Y em pontos.
- Linha vertical "hoje", só no sprint ativo.
- Pontos da linha real com `title` "<dia>: N pts restantes".
- Rótulo "N restantes" no último ponto.
- `aria-label` com o resumo, por exemplo "Burndown: começou em 34 pontos, hoje
  restam 23; a linha ideal estaria em 20,4".
- Frase abaixo, calculada a partir dos números:
  - "X pts acima do ideal" ou "X pts abaixo do ideal" ou "na linha ideal";
  - se há pontos em `revisao` e eles levariam a linha ao ideal ou abaixo, a frase
    acrescenta "Com N pts em revisão aceitos hoje, o sprint volta para a linha.";
  - sem nenhuma afirmação sobre causa.

**Velocidade** (M2 e M3)

- Barras agrupadas por sprint: Comprometido (cinza) e Entregue (azul).
- Os 5 últimos encerrados mais o ativo, com o rótulo "S14 (em curso)" e a barra
  entregue mais clara.
- Valor entregue sobre a barra. `title` em cada barra. `aria-label` com a lista.
- Frase abaixo, sem causalidade: "A entrega variou de X a Y pts nas últimas N
  sprints" ou "A entrega subiu X pts desde o Sprint N" quando a última encerrada
  é a maior da janela e a primeira é a menor (D20). O "quando o time passou a
  projetar com agente" do mock é afirmação de causa, que o dado não sustenta.

**Tabela "Sprint 14 por pessoa"**

- Legenda: "custo e sessões vêm do Cockpit local de cada dev".
- Colunas: Pessoa, Agentes, Pts entregues, Em andamento, Sessões, Custo de IA,
  Última notícia.
- Uma linha por membro com qualquer atividade no sprint: item atribuído, sessão
  em card de implementação de item do sprint, item criado ou resposta dada.
- Linha final "Time" com as somas.
- Regras de cada coluna em M8.
- Membro sem sessão (o PO no mock):
  - "Agentes" mostra os assistentes por onde ele escreveu (por exemplo "Claude e
    ChatGPT via MCP"), ou "—";
  - as colunas numéricas mostram "—";
  - "Última notícia" mostra "N histórias escritas · M respostas".
- O nome do PO leva "(PO)".

### Dados (servidor do time)

Tudo numa migração nova do servidor, com o próximo número livre na hora do
merge. Hoje existem `001` e `002`, e NAC-88 e NAC-89 devem ocupar os seguintes.
**Os campos que o NAC-88 cria** (tipo, pai/épico, prioridade, pontos, labels)
**não são repetidos aqui**: são pré-requisito (veja "Dependências").

**`settings`** (novas colunas)

| coluna | tipo | padrão | uso |
|---|---|---|---|
| `po_member_id` | INTEGER NULL → members | NULL | PO do time: "PO Ana", "aguardando aceite da Ana", "(PO)" |
| `timezone` | TEXT | `'America/Sao_Paulo'` | dia útil, "hoje", datas do sprint |
| `sprint_days` | INTEGER | 14 | duração do sprint em dias corridos |

**`cards`** (novas colunas)

| coluna | tipo | padrão | uso |
|---|---|---|---|
| `backlog_at` | TEXT NULL | NULL | quando virou item (criado por produto ou trazido para o backlog). Não nulo e sem `story_id` = item |
| `backlog_by` | INTEGER NULL → members | NULL | quem trouxe ("aprovado por Ana") |
| `backlog_rank` | REAL NULL | NULL | ordem no backlog (fracionária: inserir entre dois sem renumerar; renumera o backlog inteiro, na mesma transação, quando a distância entre vizinhos fica abaixo de 1e-6) |
| `story_id` | INTEGER NULL → cards | NULL | card de implementação → item |
| `local_key` | TEXT | `''` | chave local (`NAC-61`) vinda do retrato |
| `accepted_at` | TEXT NULL | NULL | aceite do item |
| `accepted_by` | INTEGER NULL → members | NULL | quem aceitou |
| `created_via` | TEXT | `''` | assistente de origem: `Claude`, `ChatGPT`, `Gemini`, `Copilot`, `outro` ou vazio |
| `epic_color` | TEXT | `''` | cor do épico (uma de 8 da paleta; vazio = automática pelo id) |
| `target_sprint` | INTEGER NULL | NULL | meta do épico, em número de sprint |

- **`project_id` passa a aceitar NULL** só para itens ainda sem projeto. O
  SQLite exige recriar a tabela; a migração recria `cards` preservando ids e
  índices.
  - Card de implementação e card avulso sempre têm projeto (vêm de um
    repositório ligado).
  - A descida (NAC-89) só desce item com projeto.
- **`created_origin`** passa a usar também `markdown` (formulário preenchido por
  colagem) e `cli` (`nobre team`, fatia 6), além de `web`, `mcp` e `sync`.

**`sprints`** (nova)

| coluna | tipo | observação |
|---|---|---|
| `id` | INTEGER PK | |
| `number` | INTEGER NOT NULL UNIQUE | crescente; o próximo é `max+1` |
| `name` | TEXT NOT NULL | padrão "Sprint {number}", editável |
| `goal` | TEXT NOT NULL DEFAULT '' | meta |
| `state` | TEXT NOT NULL CHECK IN (`planejado`,`ativo`,`encerrado`) | no máximo um `planejado` e um `ativo` (índices únicos parciais) |
| `scrum_master_id` | INTEGER NULL → members | |
| `ai_budget_usd` | REAL NULL | orçamento de IA, só exibição |
| `started_at` / `ended_at` | TEXT NULL | horas UTC de Iniciar e Encerrar |
| `start_date` / `end_date` | TEXT NULL | `AAAA-MM-DD` no fuso do time, gravadas ao iniciar |
| `committed_points` | REAL NULL | soma dos pontos ao iniciar (congelada) |
| `committed_unestimated` | INTEGER NULL | itens sem pontos ao iniciar |
| `delivered_points` | REAL NULL | congelada ao encerrar (M2) |
| `created_at`, `created_by` | | |

**`sprint_items`** (nova): o histórico de escopo. Uma linha por passagem do item
pelo sprint.

| coluna | tipo | observação |
|---|---|---|
| `id` | INTEGER PK | |
| `sprint_id` | → sprints | |
| `card_id` | → cards | só itens |
| `added_at`, `added_by` | | |
| `removed_at`, `removed_by` | NULL | saída: voltou ao backlog, foi cancelado ou foi levado no encerramento |
| `removed_reason` | TEXT NOT NULL DEFAULT '' | `backlog`, `cancelado`, `levado` |
| `committed` | INTEGER NOT NULL DEFAULT 0 | 1 se estava no sprint no Iniciar |
| `carried_from` | INTEGER NULL → sprints | veio de um sprint encerrado |

Há um índice único parcial em `card_id WHERE removed_at IS NULL`: um item está
em no máximo um sprint por vez.

**`criteria`** (nova): os critérios de aceite do item.

| coluna | tipo | observação |
|---|---|---|
| `id` | INTEGER PK | |
| `card_id` | → cards | |
| `pos` | INTEGER NOT NULL | ordem |
| `text` | TEXT NOT NULL | até `MaxText` |
| `checked_at`, `checked_by` | NULL | marcado; `checked_by` é o membro (para o agente, o dono do dispositivo) |
| `checked_origin` | TEXT NOT NULL DEFAULT '' | `web`, `mcp`, `agent` |
| `note` | TEXT NOT NULL DEFAULT '' | nota do agente |
| `note_card_id` | INTEGER NULL → cards | card de implementação que escreveu a nota |
| `created_at`, `removed_at` | | remover é lógico, para a atividade |

**`estimates`** (nova, fatia 5): a sugestão de estimativa.

| coluna | tipo | observação |
|---|---|---|
| `id`, `card_id` | | o item |
| `requested_at`, `requested_by` | | pedido de produto |
| `member_id`, `device_id`, `agent` | | quem estimou ("Claude Code de Bruno") |
| `points` | REAL NULL | sugestão |
| `rationale` | TEXT | texto livre, até `MaxText` |
| `similar_json` | TEXT | `[{local_key, days, cost_usd}]`, até 10 |
| `split_json` | TEXT | `[{title, points}]`, de 2 a 5, ou vazio |
| `answered_at` | TEXT NULL | |
| `decision` | TEXT NOT NULL DEFAULT '' | `aceita`, `quebrada`, `descartada` |
| `decided_at`, `decided_by` | | |

**`milestones`** e **`milestone_epics`** (novas): os marcos do roadmap.
`milestones(id, name, created_at)` e `milestone_epics(milestone_id, card_id)`. O
sprint do marco é calculado (R5), não guardado.

**Histórico.** O que entra em `card_changes`:

- os campos novos do item: `points`, `priority`, `epic`, `sprint`,
  `project_id`, `backlog`, `accepted`, `criteria` e `story_id`;
- os campos do dev que geram atividade (R7): `where_stopped` e `plan`.

`points` precisa estar registrado desde o NAC-88, porque o burndown lê o valor
dos pontos em cada dia.

### Lado do dev: o que muda no retrato e no `nobred`

São campos novos no retrato (`syncproto.Snapshot`), no formato do protocolo
vigente. Hoje é JSON. Se a fase gRPC do NAC-82 vier antes, os campos entram no
`.proto`. Em ordem de fatia:

| campo | fatia | origem local | uso no servidor |
|---|---|---|---|
| `Plan {Done, Total int; Tasks []{N, Title, Status}}` | 2 | `plan_tasks` do card | "Plano · 2 de 4 tarefas", atividade "registrou o plano" |
| `Question.AddressedTo` (`dev` / `product`) e `Question.AskedAt` (hora local) | 2 | `nobre ask --produto` (novo, se o NAC-89 ainda não trouxe) | "esperando produto", filtro, M7 |
| `StoryKey` (chave do time do item) | 4 | card local criado por "Projetar implementação" | grava `story_id` (R3) |
| `CriteriaChecks []{CriterionID, Checked bool, Note, At}` | 4 | `nobre aceite` (novo) | marca o critério e a nota |
| estimativa (rota própria do dispositivo) | 5 | `nobre team estimar` (novo) | `estimates` |

- **Gatilho da fila.** Mudar o plano (`plan_tasks`) e as marcas de critério
  passam a sujar o card na fila de saída. Isso pede gatilhos novos numa
  **migração local nova**, com o próximo número livre na hora do merge. A
  `024_team_sync.sql` não pode ser editada (o gatilho `team_sujo_cards` fica em
  `024_team_sync.sql:70-77`), e a `025` já está reservada pelo Jira. Os campos
  de tipo, pai, prioridade e pontos ficam com o NAC-88.
- **`local_key`.** O servidor grava `Snapshot.LocalKey` em `cards.local_key` a
  cada envio. Já é enviado; só falta a coluna (fatia 2).
- **Sem espera no hook.** Nada disso faz o hook ou um comando `nobre` de agente
  esperar o servidor. Tudo passa pela fila de saída existente, e o que desce
  passa pela descida do NAC-89.

### Regras

**R1. Item, card de implementação e avulso**

- **Card criado por produto** (web, markdown, MCP, `nobre team`) sem `story_id`
  e sem tipo `epico`:
  - nasce item, com `backlog_at = criado_em` e `backlog_rank` no fim do backlog;
  - o formulário de novo item tem campo "Sprint", com Backlog como padrão.
- **Card que sobe de um dispositivo** com `StoryKey` vira card de implementação
  daquele item (R3). Sem `StoryKey`, vira card avulso.
- **"Trazer para o backlog"** (num card avulso, na página dele ou no filtro de
  propostas):
  - grava `backlog_at`, `backlog_by` e `backlog_rank` no fim;
  - a origem passa a ser lida como "aberto pelo agente da <dono>, aprovado por
    <quem trouxe>";
  - os campos do dev continuam do dispositivo dono, como hoje.
- **"Ligar a uma história"** (num card avulso): grava `story_id`. Com a fatia 4,
  a ligação desce ao card local.
- **Pontos.** Só os pontos do **item** entram em métrica. Pontos de card de
  implementação ou avulso são ignorados pelas métricas de sprint.
- **Coisas que não se misturam:**
  - um item não pode receber `story_id`;
  - um card que já é alvo de `story_id` não pode virar card de implementação;
  - um épico não é item nem card de implementação.

  Violar qualquer uma devolve 400 com o motivo.

**R2. Estado de produto do item** (função pura, a primeira linha que vale decide)

Entradas: `accepted_at` e os cards de implementação do item, não cancelados,
com coluna e `live`.

| situação | estado |
|---|---|
| `accepted_at` preenchido | `concluido` |
| nenhum card de implementação | `a_fazer` |
| todos os cards de implementação em `revisao` ou `concluido` | `revisao` |
| todos os cards de implementação em `backlog` | `a_fazer` |
| demais (algum em `em_andamento` ou `pausado`, ou mistura) | `em_andamento` |

- Pausado conta como Em andamento. A linha de sinal diz "pausado".
- O estado é calculado na leitura. Não é gravado, e não há histórico de estado:
  as métricas usam aceite e sessões, que têm hora exata.

**R3. Ligação pelo retrato**

- `StoryKey` não vazio e diferente do `story_id` atual grava o `story_id`,
  desde que o item exista, não esteja cancelado e respeite R1.
- `StoryKey` vazio não apaga uma ligação feita por produto na web.
- Item inexistente devolve 409 "o item <KEY> não existe no servidor do time".
  O card sobe sem a ligação e o `nobred` mostra o aviso em `nobre team status`.

**R4. Previsão em sprints** (roadmap e detalhe do épico)

- **Velocidade.** `v` é a velocidade média (M2). `v_melhor` e `v_pior` são o
  maior e o menor `delivered_points` entre os mesmos sprints. Sem sprint
  encerrado, toda previsão é "a definir".
Esta é a regra do texto aprovado no mock ("pontos que faltam no épico divididos
pela velocidade média"). Cada épico é previsto sozinho, sem disputar velocidade
com os outros. A alternativa que considera a ordem do backlog está na pergunta
aberta 5.

- **Restante fora do sprint ativo:** `R_e` é a soma dos pontos dos itens abertos
  (não aceitos, não cancelados) do épico `e` que **não** estão no sprint ativo.
- **Previsão média:**
  - se o épico tem itens abertos e todos estão no sprint ativo, a previsão é o
    sprint ativo;
  - senão, `ativo + ceil(R_e / v)`;
  - sem sprint ativo, "ativo" é o número do próximo sprint menos 1.
- **"a definir":** quando algum item aberto do épico não tem pontos, quando o
  épico não tem item, ou quando não há sprint encerrado.
- **"concluído":** quando o épico tem itens e todos foram aceitos.
- **Faixa:** a mesma conta com `v_melhor` (otimista) e com `v_pior`
  (pessimista).
- **Início da barra:** o menor número de sprint em que algum item do épico
  entrou (`sprint_items`). Se nenhum entrou, é o sprint seguinte ao ativo.
- Os números do mock são ilustrativos. Eles não fecham com nenhuma regra única
  (veja a pergunta aberta 5), e o teste da fatia 3 usa dados próprios, não os do
  mock.

**R5. Sprint do marco:** a maior previsão média entre os épicos do marco. O
marco fica "entregue" quando todos os épicos dele estão concluídos.

**R6. Ciclo do sprint**

- **Planejar.** Cria o sprint `planejado` com o número seguinte (recusa se já
  existe um). Qualquer membro pode.
- **Pôr e tirar item.**
  - Só itens abertos (não aceitos, não cancelados) entram num sprint.
  - Pôr cria uma linha em `sprint_items`. Tirar grava `removed_at` com o motivo
    `backlog`, e o item volta ao topo do backlog.
  - No sprint ativo, pôr ou tirar é mudança de escopo e aparece no burndown.
- **Iniciar.**
  - Só um sprint `planejado`, sem sprint `ativo`.
  - Grava `started_at = agora`, `start_date = hoje` (fuso do time) e
    `end_date = start_date + sprint_days − 1` dia.
  - Grava `committed_points` (soma dos pontos atuais dos itens; sem pontos conta
    0) e `committed_unestimated`.
  - Marca `committed = 1` nas linhas abertas.
  - Pode ser iniciado sem itens.
- **Encerrar.**
  - Só o sprint ativo. Pode ser antes ou depois de `end_date`.
  - Um diálogo lista os itens não aceitos, cada um com "Próximo sprint" (padrão)
    ou "Backlog".
  - Ao confirmar:
    - grava `ended_at` e `delivered_points` (M2);
    - fecha as linhas abertas com `removed_reason = levado` ou `backlog`;
    - cria linhas no sprint planejado com `carried_from`. Se não houver sprint
      planejado, ele é criado;
    - muda o estado para `encerrado`.
  - Não se reabre um sprint encerrado.
- **Item cancelado** durante o sprint fecha a linha com `cancelado` (o escopo
  cai).
- **Aceite.**
  - Só conta para o sprint em que o item está no momento do aceite.
  - Item aceito fora de sprint (no backlog) é entregue sem sprint: não entra em
    velocidade nem em burndown.

**R7. Atividade** (história)

Ao aplicar um retrato, o servidor grava em `card_changes` do card de
implementação:

- `plan` com "N tarefas" quando o total muda de zero para mais ou quando muda o
  total;
- `where_stopped` quando o texto muda, com a hora do `WhereStoppedAt` local.

A página da história junta, em ordem de hora:

- os `card_changes` do item;
- os `card_changes` dos cards de implementação;
- a criação de cada card de implementação ("<dono> clicou em Projetar
  implementação; o Cockpit local criou NAC-61" quando o card nasceu pelo
  "Projetar", marcado pela fatia 4; senão "o Cockpit local de <dono> criou
  NAC-61");
- as perguntas e respostas;
- aceite, devolução e reabertura.

O texto do evento é montado na web a partir de campo, valor antigo, valor novo e
origem.

**R8. Exportar para a review.** Gera o markdown do sprint selecionado:

- nome, datas, meta e Scrum Master;
- os indicadores do sprint: entregue sobre comprometido, custo de IA no sprint,
  custo por ponto e tempo de ciclo mediano dos itens aceitos nele;
- "Entregues": chave, título, pontos, épico e critérios;
- "Não entregues": chave, título, pontos e estado de produto;
- "Mudanças de escopo": entradas e saídas depois do Iniciar;
- perguntas que ficaram sem resposta.

O texto segue as mesmas regras de escape do `cardmd`.

**R9. Permissões.** Qualquer membro planeja, inicia e encerra sprint, edita
backlog, critérios e pontos, aceita e devolve, como aprovar e devolver no NAC-35.
Só o admin define PO, fuso e duração do sprint (`PUT /api/settings`) (pergunta
aberta 3).

### Métricas (fórmulas e de onde vem cada dado)

Para todas as métricas:

- "Sprints da janela" são os até 3 sprints `encerrado` de maior `number`.
- Um "dia útil" é um dia de segunda a sexta no fuso `settings.timezone`.
- `pontos_i(t)` é o valor de `points` do item `i` no instante `t`: o `new` da
  última mudança de `points` em `card_changes` com `at ≤ t`. Sem mudança até
  `t`, vale o valor inicial (o `old` da primeira mudança, ou o valor atual se
  nunca mudou). Nulo vale 0.

**M1. Burndown do sprint `s`**

- `D_0 … D_{N−1}` são os `N` dias úteis de `start_date` a `end_date`. `P_i` é o
  fim do dia `D_i` (23:59:59 no fuso). Para o dia corrente, `P_i = agora`.
- Escopo em `t`:
  `E(t) = Σ pontos_i(t)` sobre os itens com linha em `sprint_items` de `s` com
  `added_at ≤ t` e (`removed_at` nulo ou `removed_at > t`).
- Restante em `t`:
  `R(t) = Σ pontos_i(t)` sobre os mesmos itens com `accepted_at` nulo ou
  `accepted_at > t`.
- **Série real:** `R(P_0) … R(P_h)`, em que `h` é o índice de hoje. Num fim de
  semana, `h` é o último dia útil passado. Num sprint encerrado, a série vai até
  `N−1`.
- **Série ideal:** `I_i = committed_points × (1 − i / (N − 1))`, de `C` em `D_0`
  a 0 em `D_{N−1}`. Com `N = 1`, o ideal é 0.
- "X pts acima do ideal" é `R(agora) − I_h`.
- **Conferência com o mock** (`Relatorios.dc.html`): 11 dias úteis no eixo
  (`N = 11`), hoje no 5º (`h = 4`), `C = 34`. O ideal dá
  `34 × (1 − 4/10) = 20,4`, e o real 23 fica 2,6 acima.
- **Fontes:** `sprints.started_at`, `start_date`, `end_date` e
  `committed_points` (novos); `sprint_items` (novo); `cards.accepted_at`
  (novo); `card_changes` de `points` (NAC-88).

**M2. Velocidade**

- Entregue no sprint `s`:
  `entregue(s) = Σ pontos_i(accepted_at_i)` sobre os itens com `accepted_at` em
  `[started_at, ended_at]` (ou até agora, no ativo) e que estavam no sprint `s`
  no momento do aceite.
- Ao encerrar, o valor é congelado em `sprints.delivered_points`. Os relatórios
  de sprints encerrados leem o congelado.
- Comprometido: `comprometido(s) = sprints.committed_points`.
- **Velocidade média** = média de `delivered_points` dos sprints da janela.
  Conferência: `(30 + 31 + 32) / 3 = 31`.
- **Fontes:** `sprints`, `sprint_items`, `cards.accepted_at`, `card_changes`.

**M3. Previsibilidade**

- `Σ delivered_points / Σ committed_points` sobre os sprints da janela com
  `committed_points > 0`, em percentual inteiro.
- Pode passar de 100% (o sprint entregou itens que entraram depois do
  Iniciar).
- Conferência: `(30 + 31 + 32) / (32 + 30 + 34) = 93 / 96 = 97%`.

**M4. Tempo de ciclo**

- Por item aceito: `ciclo_i = accepted_at_i − início_i`.
- `início_i` é o menor `started_at` entre as sessões de todos os cards de
  implementação do item, lido de `dev_json.sessions`. É a hora local da sessão,
  então não sofre com a fila offline.
- Item aceito sem nenhuma sessão fica fora.
- Indicador: a **mediana** de `ciclo_i`, em dias corridos com uma casa
  decimal, sobre os itens aceitos dentro dos sprints da janela.
- Na exportação do sprint, a mediana é só dos itens daquele sprint.
- **Fontes:** `cards.accepted_at` (novo), `cards.story_id` (novo) e
  `dev_json.sessions[].started_at` (existe).

**M5. Custo de IA**

- **Custo do card** `custo(c) = dev_json.cost_usd` do card de implementação.
  Já existe e soma todas as sessões. `nil` quer dizer não compartilhado.
- **Custo do item:**
  - `custo(i) = Σ custo(c)` sobre os cards de implementação não cancelados;
  - se algum `custo(c)` é `nil`, o item fica "custo parcial": a soma do que há,
    com o aviso "parte do custo não é compartilhada";
  - item sem card de implementação tem custo 0.
- **Custo de IA no sprint `s`** (bloco do sprint ativo e tabela por pessoa):
  - `Σ cost_usd` das sessões (`dev_json.sessions[]`) dos cards de implementação
    dos itens que estão ou estiveram no sprint `s`, com `started_at` em
    `[s.started_at, s.ended_at ou agora]`;
  - sessão com `cost_usd` nulo fica fora e conta no aviso "N sessões sem custo
    compartilhado";
  - num sprint sem itens levados, o valor é igual à soma do custo dos cartões
    do board, como no mock (US$ 142).
- **Custo de IA por ponto do sprint `s`:**
  - `Σ custo(i) / Σ pontos_i(accepted_at_i)` sobre os itens aceitos em `s` com
    pontos > 0 e **sem** custo parcial;
  - itens com custo parcial ficam fora do numerador e do denominador, com a nota
    "N itens com custo não compartilhado ficaram fora";
  - o indicador mostra o último sprint encerrado.
- **Fontes:** `dev_json` (existe), `cards.story_id` (novo) e `sprint_items`
  (novo).

**M6. Média de N pts** (página da história)

- A média de `custo(i)` dos itens aceitos nos sprints da janela com
  `pontos_i(accepted_at_i) = N` e sem custo parcial.
- Fica oculta com menos de 3 itens.

**M7. Resposta de produto**

- A mediana de `answered_at − asked_at` das perguntas com
  `addressed_to = product` e resposta, cujo `asked_at` cai dentro dos sprints da
  janela. A janela de um sprint vai de `started_at` a `ended_at`.
- `asked_at` é a hora local enviada no retrato (novo `Question.AskedAt`).
  Pergunta antiga sem ela usa `created_at`, a hora de chegada.
- A unidade é a maior que dá valor ≥ 1: min, h ou dias.
- **Fontes:** `questions` (existe) e `Question.AskedAt` e `AddressedTo` (novos
  no retrato).

**M8. Tabela por pessoa** (sprint `s`, pessoa `p`)

- **Pts entregues:** `Σ pontos_i(accepted_at_i)` dos itens aceitos em `s` com
  responsável `p` no momento do aceite.
- **Em andamento:** a quantidade de itens do sprint com responsável `p` e estado
  `em_andamento` ou `revisao`.
- **Sessões:** a quantidade de sessões, com `started_at` na janela de `s`, dos
  cards de implementação de itens de `s` cujo dispositivo dono é de `p`.
- **Agentes:** os agentes distintos dessas sessões, em nome de exibição.
- **Custo de IA:** como M5, filtrado pelas sessões de `p`.
- **Última notícia:**
  - "ao vivo agora" se algum card de implementação de `p` está ao vivo;
  - senão "há X (<chave do item>)", com a maior `last_seen_at` entre os
    dispositivos de `p` e o item do card de implementação mais recente;
  - sem dispositivo, o resumo de escrita "N histórias escritas · M respostas",
    contando os itens criados e as respostas dadas por `p` na janela de `s`.
- **Linha "Time":** somas de Pts entregues, Em andamento, Sessões e Custo de IA.

### API (servidor do time)

Todas as rotas exigem sessão de membro (o `s.member` de hoje), o cabeçalho
`X-Nobre-Team` nas que mudam estado e gravam `origin = web`. A ferramenta MCP
equivalente grava `mcp` (fatia 6). Os erros são em português e curtos, como
hoje.

| rota | o que faz |
|---|---|
| `GET /api/sprints?state=` | lista sprints |
| `POST /api/sprints` | planeja o próximo (`goal`, `scrum_master_id`, `ai_budget_usd`) |
| `PATCH /api/sprints/{id}` | `name`, `goal`, `scrum_master_id`, `ai_budget_usd` |
| `POST /api/sprints/{id}/start` | R6 Iniciar |
| `POST /api/sprints/{id}/close` | R6 Encerrar; corpo `{items: {"<KEY>": "next" \| "backlog"}}` |
| `PUT /api/sprints/{id}/items/{key}` / `DELETE …` | pôr ou tirar item |
| `GET /api/sprint` | o board do sprint ativo já calculado: sprint, itens com estado, sinal, custo, agente, resumo e atenção. 204 sem sprint ativo |
| `GET /api/backlog` | sprint planejado com itens, backlog ordenado com estado de pronto, origem e sugestão pendente, contagem de propostas |
| `POST /api/backlog/move` | `{key, before_key?, after_key?, sprint_id?}`: ordena e move entre backlog e sprint planejado |
| `GET /api/cards/{key}/story` | a página da história: item, critérios, cards de implementação resumidos, perguntas, atividade, esforço |
| `PUT /api/cards/{key}/criteria` | lista completa `[{id?, text}]` na ordem (cria, edita, reordena, remove) |
| `POST /api/criteria/{id}/check` | `{checked: bool}` |
| `POST /api/cards/{key}/accept` / `reopen` | aceite e reabertura (o `return` e o `cancel` existentes ganham a regra de item) |
| `POST /api/cards/{key}/backlog` | trazer card avulso para o backlog |
| `PATCH /api/cards/{key}` | ganha `story_key`, `project_id` (nulo para item), `epic_color` e `target_sprint`, além dos campos do NAC-88 |
| `POST /api/cards/{key}/estimate-request` | pede estimativa (fatia 5) |
| `POST /api/estimates/{id}/accept` · `split` · `dismiss` | decisão sobre a sugestão (fatia 5) |
| `GET /api/roadmap` | colunas, épicos com estado, percentual, início, previsão e faixa, marcos |
| `POST /api/milestones` · `PATCH`/`DELETE /api/milestones/{id}` | marcos e seus épicos |
| `GET /api/reports?sprint={id}` | indicadores, burndown, velocidade, tabela por pessoa |
| `GET /api/sprints/{id}/review.md` | R8, `text/markdown` |
| `GET /api/team-status` | rodapé: membros e dispositivos sincronizados |
| `PUT /api/settings` | ganha `po_member_id`, `timezone`, `sprint_days` (admin) |

- **Onde o cálculo acontece.** As métricas, o estado de produto e a previsão
  ficam no store, em Go, numa unidade com funções puras testáveis sem banco
  (por exemplo `internal/team/scrum`). O store só busca as linhas.
- **Atualização.** A web atualiza pelos mesmos meios que o board usa hoje
  (recarga periódica do react-query). Quando a fase gRPC do NAC-82 trouxer
  `Subscribe`, as telas passam a assiná-lo.

### Markdown (copiar, colar e pacote)

- **`cardmd` de um item** ganha:
  - tipo, pontos, prioridade, épico e sprint na linha de meta;
  - a seção "Pronto quando" como lista dos critérios (`- [x]` ou `- [ ]`);
  - os cards de implementação (chave local, dono, estado, onde parei).
- **Colar markdown** continua reconhecendo `# Título`, `## Objetivo` e
  `## Pronto quando`.
  - Num item, cada linha de lista de "Pronto quando" vira um critério. Texto
    sem lista vira um critério só.
  - Reconhece também `Pontos: N`, `Tipo: história|tarefa|bug` e `Épico: <nome>`
    no começo do texto, se presentes.
- **Origem da colagem.** O diálogo de colar ganha "De qual assistente?", com
  Claude, ChatGPT, Gemini, Copilot, outro e "não dizer". A escolha é lembrada no
  navegador. Ela grava `created_via` e `created_origin = markdown`.

## Dependências e o que fica fora de cada card do NAC-35

**NAC-88 (tipo, épico, prioridade, pontos no servidor).** É pré-requisito da
fatia 1. A camada Scrum exige dele:

- `type`, `parent_id` (épico), `priority`, `points` e labels no card do time,
  editáveis por produto e com as regras do NAC-55;
- toda mudança de `points` registrada em `card_changes` (o burndown depende
  disso);
- os campos no retrato e o gatilho local sujando o card quando eles mudam;
- a regra de dono:
  - num **item**, tipo, épico, prioridade e pontos são de produto (servidor);
  - num card de implementação ou avulso, seguem o local.

  Se o NAC-88 escolher outra regra, os pontos de item precisam continuar de
  produto.

O "resumo em linguagem de produto" e o filtro "Esperando produto" do NAC-88 são
aproveitados como estão. A camada não depende do formato deles.

**NAC-89 (descida).** É pré-requisito das fatias 4 e 5. A camada exige:

1. **O item atribuído desce** ao dispositivo do responsável com projeto ligado,
   e o servidor grava a confirmação de entrega por dispositivo, que alimenta
   "chegou no Cockpit da Carla".
2. **"Projetar implementação" cria um card de implementação local**, ligado ao
   item, e abre a sessão nele. O item descido fica no local como referência,
   somente leitura, e não recebe sessão.
   - **Isto muda o desenho do NAC-35**, que abria a sessão no próprio card
     atribuído. É o que o mock mostra: TIME-24 com NAC-61 e NAC-63, e "o
     Cockpit local criou NAC-61".
   - Veja a pergunta aberta 2.
   - O retrato desse card leva `StoryKey`, e o servidor marca que ele nasceu
     pelo "Projetar".
3. **A resposta de produto desce** ao card de implementação, e a entrega é
   confirmada ("Entregue ao NAC-61").
4. **`nobre ask --produto`**, com `AddressedTo` e `AskedAt` no retrato. A fatia
   2 pode trazê-lo antes, se o NAC-89 ainda não tiver chegado. É só subida.
5. **Os critérios de aceite descem** junto com o item e aparecem no pacote do
   `nobre resume` do card de implementação, na seção delimitada de texto de
   produto.
6. **O pedido de estimativa desce** como pendência do responsável. Ele aparece
   na Sala de controle com o botão "Estimar", que abre uma sessão com o prompt
   salvo `estimar-historia`, e no início da sessão naquele repositório (sem
   começar sozinho).

Fica fora do NAC-89: tudo de sprint, backlog, roadmap e relatório.

**NAC-90 (MCP e OAuth).** É pré-requisito só da fatia 6. A camada exige:

- o nome do cliente OAuth (Claude, ChatGPT…) disponível para gravar
  `created_via` em tudo que a ferramenta cria;
- `create_card` e `update_card` aceitando tipo, épico, pontos, sprint e
  critérios;
- ferramentas novas, só leitura: `get_sprint`, `list_backlog`, `get_roadmap` e
  `get_report`.

Fica fora do NAC-90: qualquer cálculo próprio (as ferramentas chamam o mesmo
store).

**NAC-91 (endurecimento).** A camada não depende dele. As rotas novas usam os
mesmos middlewares (`member`, `csrf`) e os limites de corpo (`maxBody`) de hoje.

**NAC-82 (AWS e modos de instalação).** A camada não depende dele para ser
construída. Ela exige só:

- que a web do time, com as telas novas, seja servida nos três modos (veja "Onde
  a camada vive");
- que o banco remoto do modo C aceite a migração nova.

Fica fora do NAC-82: qualquer regra de Scrum. Se a fase gRPC vier antes da
fatia 2, os campos novos do retrato entram no `.proto`, e não no JSON.

## Abordagens consideradas

1. **Item de produto com cards de implementação ligados (escolhida).**
   - **Como é:** a história é um card do time com estado calculado. Os cards de
     implementação dos devs apontam para ela por `story_id`.
   - **Ganha:**
     - é o que o mock mostra (um item, vários `NAC-n`);
     - os pontos ficam num lugar só;
     - a coluna de produto nasce da atividade, como o épico do NAC-55 (inversão
       AI-first 1);
     - cada dev continua com os próprios cards e a regra de dono de campo do
       NAC-35 fica intacta.
   - **Custa:**
     - um campo e uma regra novos de ligação;
     - a mudança no "Projetar implementação" do NAC-89 (pergunta aberta 2).
2. **O item é o próprio card do dev (o desenho atual do NAC-35, 1:1).**
   - **Ganha:** nada novo na sincronização. O card atribuído desce e a sessão
     abre nele.
   - **Custa:**
     - não representa o NAC-63 do mock (uma história com mais de um card);
     - mistura as cinco colunas do dev com as quatro de produto;
     - o "aceite" de produto teria que conviver com o Pausado e o Revisão de
       sessão do mesmo card.
   - Descartada pelo mock aprovado.
3. **Generalizar o pai do NAC-55 (história como pai de tarefas).**
   - **Ganha:** reaproveita `parent_id`.
   - **Custa:**
     - quebra a regra "só épico é pai" no local e no servidor;
     - confunde a coluna calculada do épico com a da história;
     - leva a hierarquia de três níveis para o Cockpit de quem nem usa o
       servidor do time.
   - Descartada.

Para as métricas, a escolha foi **calcular na leitura a partir de eventos com
hora exata**: aceite, entrada e saída do sprint, mudança de pontos e início de
sessão local. A alternativa de gravar um retrato diário (tabela de burndown por
dia) dependeria de um processo agendado no servidor e erraria em dia sem
processo. A alternativa de contar pela coluna dos cards no servidor usaria a
hora de chegada do retrato, que a fila offline atrasa.

## Fatias de entrega em ordem

Cada fatia é entregável e testável sozinha. A ordem é de dependência, sem datas.

1. **Modelo de produto e backlog.** Depende do NAC-88.
   - Migração do servidor (todas as tabelas e colunas acima; `estimates` pode
     ficar para a fatia 5).
   - Barra lateral nova.
   - Novo item com tipo, épico, pontos, critérios e sprint.
   - Colar markdown com critérios e "De qual assistente?".
   - Tela Backlog: ordem, arrastar com alternativa de teclado, estado de pronto,
     pontos manuais e painel de refinamento sem a sugestão do agente.
   - Planejar e Iniciar sprint.
   - Configuração do time com PO, fuso e duração.
   - "Novo épico" com cor e meta.
   - **Pronto quando** dá para montar o Sprint 1 com itens prontos e iniciá-lo.
2. **Sprint ativo e história.** Depende da fatia 1.
   - "Ligar a uma história" e "Trazer para o backlog" pela web. Com isso, cards
     que sobem de um dev viram trabalho de um item sem precisar da descida.
   - Estado de produto (R2) e board do sprint com filtros, resumo e atenção.
   - Página da história com critérios marcáveis por membro, perguntas,
     atividade (R7), cards de implementação, esforço e "Levar para um agente".
   - Aceitar, Devolver, Reabrir e Encerrar sprint.
   - No lado dev: `local_key` gravado, plano no retrato, `nobre ask --produto`
     com `AddressedTo` e `AskedAt` (se o NAC-89 ainda não trouxe).
   - **Pronto quando** um sprint completo roda do Iniciar ao Encerrar com cards
     reais ligados a itens.
3. **Relatórios e roadmap.** Depende da fatia 2.
   - M1 a M8, a tela Relatórios, a exportação para a review e a tela Roadmap com
     previsão (R4) e marcos (R5).
   - **Pronto quando**, com um sprint encerrado, os números da tela batem com
     uma conta feita à mão sobre os dados do banco. O teste usa dados fixos que
     reproduzem os indicadores do mock que fecham: velocidade 31,
     previsibilidade 97% e ideal 20,4 no 5º de 11 dias úteis.
4. **Ponte com a descida.** Depende do NAC-89 e da fatia 2.
   - "Projetar implementação" cria o card ligado (`StoryKey`).
   - "chegou no Cockpit", resposta entregue e critérios no pacote de retomada.
   - `nobre aceite <n> [--desmarcar] --nota "…"` para o agente marcar e anotar
     critérios.
   - Skill e steering ensinando quando usar.
5. **Estimativa do agente.** Depende da fatia 4.
   - "Pedir estimativa", prompt `estimar-historia` e `nobre team estimar <KEY>
     --pontos N --motivo "…" [--parecido NAC-21:2d:11.0 …] [--quebra
     "título=3" …]`.
   - Sugestão no backlog ("agente: 5 pts") e no painel.
   - Aceitar, Quebrar e Descartar.
   - Filtro "Propostas dos devs", com `nobre team propor` marcando um card
     avulso como proposta.
6. **Produto por MCP.** Depende do NAC-90.
   - `created_via` pelo cliente OAuth e campos novos em `create_card` e
     `update_card`.
   - Ferramentas `get_sprint`, `list_backlog`, `get_roadmap` e `get_report`.
   - `nobre team card add` (origem `cli`) para criar item pelo terminal.

## Perguntas abertas para o usuário

1. **Datas no roadmap e no planejamento.** O mock aprovado mostra datas nos
   sprints futuros ("2 – 15 dez", "13 – 26 jan") e no sprint planejado. A
   memória do projeto diz que cronogramas mostram ordem e andamento, **sem datas
   previstas**. Os dois pedidos se contradizem.
   - **Padrão adotado nesta spec:** data só aparece em sprint que já começou;
     sprint futuro mostra só o número ("próximo", "+2"); previsão e meta de
     épico são números de sprint; "no prazo" compara a previsão com a meta em
     sprint.
   - Se o usuário quiser as datas do mock, os sprints futuros ganham datas pela
     cadência (`sprint_days`) e a previsão pode ser mostrada como data.
2. **"Projetar implementação" cria um card separado também no NAC-89?** O mock
   mostra o card de implementação separado da história. O desenho atual do
   NAC-35 abre a sessão no próprio card atribuído.
   - **Padrão:** o NAC-89 já nasce com o card separado (dependência 2). Assim a
     fatia 4 não refaz a descida.
   - Se o NAC-89 seguir o desenho antigo, a fatia 4 terá que migrar os cards já
     descidos.
3. **Quem pode aceitar e encerrar.** O NAC-35 não tem papel de produto: qualquer
   membro aprova. O mock fala em "aguardando aceite da Ana" e "Scrum Master:
   Diego".
   - **Padrão:** qualquer membro aceita, devolve, inicia e encerra (R9). O PO e
     o Scrum Master são só nomes exibidos.
   - Se o usuário quiser restringir (só o PO aceita, só o Scrum Master inicia e
     encerra), entra um papel por membro e checagem nas rotas.
4. **Custo de IA por pessoa visível para todo o time.** A tabela "Sprint 14 por
   pessoa" mostra o gasto de IA de cada dev para qualquer membro. O NAC-35 já
   mostra o custo por card, mas não a soma por pessoa.
   - **Padrão:** visível para todos os membros, respeitando "não compartilhar
     custo".
   - A alternativa é mostrar a coluna de custo por pessoa só para admin, PO e
     Scrum Master.
5. **Regra da previsão do roadmap.** O texto aprovado diz "pontos que faltam no
   épico divididos pela velocidade média". Nessa regra cada épico é previsto
   como se tivesse o time inteiro, então vários épicos podem aparecer no mesmo
   sprint futuro. Os números do mock não fecham com nenhuma regra única.
   - **Padrão:** a regra do texto (R4, D15).
   - **Alternativa:** os itens abertos enchem os sprints seguintes na ordem do
     backlog, e o épico termina no sprint do último item dele. É mais realista e
     depende da ordem do backlog. O texto do painel mudaria para descrever isso.

## Decisões do redator

- **D1.** A camada vive inteira no servidor do time. As métricas são calculadas
  em Go a partir de eventos com hora exata (veja "Abordagens"). Não há tabela de
  retrato diário.
- **D2.** Item é card do time com `backlog_at`. Card de implementação aponta
  para o item por `story_id`. São três níveis no máximo, e só os pontos do item
  entram em métrica.
- **D3.** O seletor "Time Plataforma ▾" mostra o nome do time sem menu, porque
  há um time por instância (NAC-35 e plano da AWS). O "▾" volta quando houver
  vários times.
- **D4.** Na seção "Engenharia", a web do time mostra só "Board dos agentes" (o
  board de hoje). As entradas Sala de controle, Cards, Worktrees e Analytics do
  mock ficam fora, porque são telas do Cockpit local. Se um modo do NAC-82
  juntar as duas webs na mesma origem, elas voltam como links.
- **D5.** Com sprint ativo, `/` leva a `/sprint`. Sem sprint ativo, fica no
  Board dos agentes.
- **D6.** "faltam N dias úteis" conta de segunda a sexta, depois de hoje, até o
  fim, sem feriados.
- **D7.** O estado de produto (R2) conta Pausado como Em andamento, e o sinal
  diz "pausado".
- **D8.** "testes verdes · NAC-58" só aparece se o card de implementação tiver
  um sinal de teste no retrato. Hoje não existe; até existir, a linha cai na
  regra seguinte ("aguardando aceite…"). Trazer o sinal de testes é trabalho de
  outro card.
- **D9.** "Tokens" na história soma os quatro tipos (entrada, saída, escrita e
  leitura de cache), como a página do card local. Assim o PO e o dev veem o
  mesmo número.
- **D10.** O PO é do time (`settings.po_member_id`, definido pelo admin), não de
  cada item. O Scrum Master é de cada sprint.
- **D11.** "Como… quero… para…" é reconhecido sem diferença de maiúsculas,
  aceitando vírgula ou não, só para o tipo `historia`. Tarefa e bug só precisam
  de objetivo não vazio.
- **D12.** Aceitar exige todos os critérios marcados. Fora de Revisão, o aceite
  é permitido com confirmação.
- **D13.** Encerrar sprint leva os itens não aceitos para o próximo sprint por
  padrão. Cada um pode ir para o backlog no diálogo.
- **D14.** A meta do épico é um número de sprint (`target_sprint`), opcional.
  Sem meta, o estado é "em andamento", nunca "no prazo".
- **D15.** A previsão segue o texto aprovado do mock: pontos restantes do épico
  divididos pela velocidade, cada épico sozinho (R4). A troca pela regra em
  ordem é a pergunta aberta 5.
- **D16.** Origem do item = `created_origin` + `created_via` + autor. Na
  colagem, o assistente é escolhido no diálogo. No MCP, vem do cliente OAuth. Os
  chips "De onde vêm as histórias" são as origens distintas do backlog aberto,
  mais "Web do time".
- **D17.** O item usa critérios de aceite estruturados. O critério de pronto em
  texto (`done_when`) fica escondido nos itens e é gerado dos critérios no
  markdown.
- **D18.** "Perguntar ao meu agente" copia um markdown para o assistente do PO.
  O servidor não conversa com o assistente de ninguém.
- **D19.** Relatórios têm seletor de sprint, com o ativo por padrão, para
  servir à review de um sprint encerrado.
- **D20.** As frases sob os gráficos são geradas dos números e nunca afirmam
  causa.
- **D21.** A estimativa do agente só acontece quando o dev clica "Estimar" no
  Cockpit dele. O pedido de produto vira uma pendência, não uma ordem. A
  estimativa usa o histórico local do dev, com os cards parecidos pela chave
  local.
- **D22.** Os pontos aceitam meio ponto e qualquer valor ≥ 0, como no NAC-55. O
  campo sugere 1, 2, 3, 5, 8 e 13.
- **D23.** O orçamento de IA do sprint é só exibição: avisa ao passar e não
  bloqueia.
- **D24.** Os sprints futuros do roadmap são virtuais. Só existe linha em
  `sprints` para o planejado, o ativo e os encerrados.
- **D25.** Item aceito fora de sprint é entregue, mas não entra em velocidade
  nem em burndown.
- **D26.** As chaves `NAC-n` aparecem na web do time sempre junto do dono
  ("Claude Code de Bruno · NAC-61"), porque se repetem entre devs. O link leva à
  chave do time.
- **D27.** O Board dos agentes continua mostrando todos os cards do time, como
  hoje, inclusive os itens que ainda não têm card de implementação (em
  Backlog). O card de implementação mostra o chip do item. As telas de produto
  são o lugar do item; o board é o lugar do trabalho dos agentes.
- **D28.** `cards.project_id` passa a aceitar NULL para item sem projeto. Assim
  produto escreve a história sem saber o repositório, e o projeto vira condição
  de "pronta" (estado de pronto, linha 4).
  - **Custo:** é a decisão mais cara da migração, porque o SQLite exige recriar
    a tabela `cards`.
  - **Alternativa:** manter o projeto obrigatório na criação. A linha 4 do
    estado de pronto passaria sempre, e a coluna não muda.
- **D29.** "Custo de IA no sprint" conta só as sessões que começaram dentro do
  sprint (M5). O custo do cartão é o do item inteiro. Com item levado de um
  sprint anterior, o cabeçalho pode ficar menor que a soma dos cartões.
- **D30.** O tempo de ciclo usa a mediana, em dias corridos com uma casa, do
  início da primeira sessão ao aceite (M4).
- **D31.** O marco do roadmap é um nome mais uma lista de épicos. O sprint dele
  é calculado pela previsão dos épicos (R5), sem número digitado.
- **D32.** O agente do dev pode marcar e anotar critérios (fatia 4), e qualquer
  membro desmarca. O aceite continua sendo de um membro.
- **D33.** O custo por ponto deixa fora os itens com custo parcial (dev com "não
  compartilhar custo"). Item aceito sem card de implementação entra com custo 0.
