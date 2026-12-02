# Scrum e produto no Cockpit: sprint, backlog, roadmap e relatórios (NAC-53)

Data: 2026-12-01. Card: NAC-53. Épico: NAC-35 (servidor do time). Status:
rascunho para aprovação, com as respostas do usuário de 2026-12-01 já aplicadas.

Mock aprovado pelo usuário ("a tela no NAC-53 está aprovada, vamos com o que
foi desenhado"): https://claude.ai/artifact/HDNkMWcbVEcqD6eezDCky4, com cinco
telas: Sprint ativo, Backlog, História TIME-24, Roadmap e Relatórios. Os dados
do mock são fictícios. Cada elemento visível nele é requisito. O que o mock não
mostra está decidido aqui: pelo usuário (seção "Decisões do usuário em
2026-12-01", U1 a U5) ou pelo redator (seção "Decisões do redator"). O que só o
usuário pode responder fica em "Perguntas abertas".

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
   o andamento e, se o time ligar, a previsão. A configuração do time escolhe
   um de três modos: sem previsão (padrão), por pontos ou AI-first (U5, R4). A
   linha do tempo tem uma faixa de entregas (marcos).
5. **Relatórios.** Velocidade média, previsibilidade, tempo de ciclo, custo de
   IA por ponto e tempo de resposta de produto. Há gráficos de burndown e de
   velocidade, uma tabela por pessoa e uma exportação para a review.
6. **Sem datas previstas.** Cronogramas mostram ordem e andamento. Previsão é
   sempre "em qual sprint", nunca uma data do calendário. A data é opcional:
   só o sprint que já começou tem data obrigatória, e sprint futuro fica sem
   data (U1).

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
- **Papéis por membro** (só o PO aceita, só o Scrum Master encerra). Por
  enquanto qualquer membro pode, e PO e Scrum Master são só nomes na tela. A
  checagem já passa por um ponto único (R9), para o papel entrar depois sem
  mexer em rotas e telas (U3).
- **Agente que começa a trabalhar sozinho.** Isso vale também para a estimativa:
  o agente só estima quando o dev manda (D21). A estimativa do card no modo
  AI-first acontece dentro da sessão que o dev abriu, quando o agente registra
  o plano (R4, D41).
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
- **Uma data prevista aparecer na tela.** A previsão é sempre um número de
  sprint, e sprint futuro não ganha data inventada pela cadência (U1).
- **Previsão sem base.** Exemplos: modo AI-first mostrando sprint antes de haver
  cards medidos suficientes; tempo de espera por pessoas "estimado" sem as horas
  das perguntas e da revisão. A tela diz "sem histórico ainda" (R4, M9).
- **O custo de outra pessoa chegar a quem não é admin**, por qualquer caminho:
  custo ou tokens de card e de sessão (Board dos agentes, página do card,
  `GET /api/cards`), custo do item, cards parecidos da estimativa, tabela por
  pessoa, `GET /api/reports`, MCP, ou um total que só tem uma pessoa dentro. O
  filtro é do servidor, pela política (R9), não da tela (U4, U6). A única
  exceção é o total do sprint, que vai para todos (D53).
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
  - A duração da sessão (`DurationS`) é tempo de relógio, do início ao fim ou
    ao último evento (`internal/teamsync/snapshot.go:171-177`). Ela mistura o
    agente trabalhando com o agente parado esperando o dev.
  - **Não leva** tipo, épico, prioridade, pontos, as tarefas do plano
    (`plan_tasks`, `internal/store/migrations/021_plan_tasks.sql:6-17`), para
    quem é a pergunta, a hora da pergunta e da resposta (`Question` só tem id,
    texto e resposta, `syncproto.go:61-66`) nem a hora da mudança de coluna.
- **API.** As rotas estão em `internal/team/api/server.go:59-103`: membros,
  projetos, cards (listar, criar, editar, aprovar, devolver, cancelar),
  perguntas, markdown e as rotas de sincronização de subida.
  - Não há rota de descida (NAC-89) nem MCP (NAC-90).
  - `NewCard` e `CardPatch` só conhecem título, objetivo, critério de pronto e
    responsável (`internal/team/store/cards.go:80-90`).
- **Permissão.** O membro tem papel `admin` ou `membro`
  (`001_init.sql`, tabela `members`). As rotas usam dois embrulhos:
  `s.member` (sessão válida) e `s.admin`, que compara `me.Role` com `admin`
  (`internal/team/api/server.go:139-160`). Não há outro ponto de decisão.
- **Custo visível a todos.** Qualquer membro vê o custo de cada card e de cada
  sessão, de qualquer dev: no board (`web/src/team/pages/Board.tsx:53`) e na
  página do card (`web/src/team/pages/CardPage.tsx:98-128`). `GET /api/cards`
  devolve `dev.cost_usd` e o custo das sessões sem filtro. Isso muda na fatia
  1 (U6).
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
- **Tempo do agente.** Os ganchos de início de turno (`Prompt`) e fim de turno
  (`TurnEnd`) passam pelo `nobred` (`internal/agentcore/core.go:163-183`), mas
  o início de turno só vira evento com captura completa (`FullCapture`), e o fim
  de turno não é gravado. Hoje não dá para separar, no local, o tempo do agente
  trabalhando do tempo parado esperando o dev.
- **Perguntas sem hora.** A tabela local `questions` não tem hora de pergunta
  nem de resposta (`internal/store/migrations/001_init.sql:96-104`). O evento
  `question` guarda a hora e o id só quando é o agente que pergunta
  (`internal/api/content.go:106`). A resposta dada por um humano na web local
  não gera evento (`recordEvent` ignora escrita sem sessão,
  `internal/api/me.go:153-158`).
- **Plano sem risco.** `nobre plan <arquivo> --task "…"` só recebe as tarefas
  (`cmd/nobre/agent.go:588-605`). Não há risco nem estimativa de tempo.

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
  - A história fica no servidor do time. Cada dev trabalha em um ou mais cards
    `NAC-n` ligados a ela, e a coluna da história é calculada por esses cards,
    como a do épico é calculada pelas filhas (R2). Isso vale desde a descida: o
    NAC-89 já nasce com o card separado (U2).
- **Card avulso:** card que subiu de um dev sem item e que produto não trouxe
  para o backlog. Aparece no "Board dos agentes" (o board de hoje), não no
  backlog nem nos relatórios de sprint.
- **Épico:** card do time do tipo `epico` (NAC-88). É pai de itens.
- **Estado de produto:** a coluna do item no sprint: `a_fazer`, `em_andamento`,
  `revisao` ou `concluido`. É **calculado** a partir dos cards de implementação
  e do aceite. Nunca é arrastado.
- **Aceite:** um membro aceita o item. Isso grava `accepted_at` e é o único
  evento que conta como entrega nas métricas. Quem pode aceitar é decidido pela
  política (R9). Hoje é qualquer membro.
- **Modo de previsão:** configuração do time que diz como o roadmap prevê o
  fim dos épicos: `nenhuma` (padrão), `pontos` ou `ai_first` (R4).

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
  - a coleta para a previsão AI-first: tempo do agente trabalhando por sessão,
    hora local de pergunta, resposta e mudança de coluna, e o risco do plano
    (fatia 2; o cálculo vem na fatia 7);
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
  - Novo card e Time continuam acessíveis: "Novo card" vira o botão
    "Nova história" das telas de produto e continua na rota `/novo`; "Time"
    fica no rodapé da barra.
  - A página Time (`/time`) ganha o bloco "Configuração do time", com PO, fuso,
    duração do sprint e modo de previsão. O bloco e o link no rodapé aparecem
    por `can` (`configurar_time`, hoje só o admin, R9). Convites, projetos e
    dispositivos continuam do admin, fora da camada Scrum.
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
  - Cada botão de ação aparece só se a ação está em `can` (R9). A tela não olha
    papel de ninguém.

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
   - É o custo total do sprint, e todos os membros veem (U4).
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
    Quem não é admin só vê o custo do item quando todos os cards de
    implementação dele são seus. Senão, o servidor manda o custo restrito e o
    cartão não mostra valor (U6, D51).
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
  aparecem antes de o sprint começar. Sprint futuro fica sem data, e as datas
  nascem no Iniciar (U1, D50).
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
| 3 | `points` não nulo (só nos modos `nenhuma` e `pontos`; no `ai_first` passa sempre) | falta estimativa | amarela |
| 4 | projeto do time escolhido (o projeto aponta o repositório) | falta escolher o projeto | amarela |
| — | tudo passou | pronta | verde |

No modo `ai_first` os pontos são opcionais (U5, D42). O item sem pontos fica
pronto, a linha mostra "?" e o aviso "N sem estimativa" continua nas telas que
somam pontos.

**Painel de refinamento** (lateral, do item selecionado)

- "Refinamento", a chave e o título.
- **Sugestão do agente** (fatia 5), quando existe sugestão pendente:
  - "Sugestão do Claude Code de Bruno" (agente e membro);
  - o texto da sugestão: pontos, cards parecidos com dias e custo, e a quebra
    sugerida. Os cards parecidos são do histórico local de quem estimou, então
    o custo deles é dessa pessoa: quem não é admin nem é quem estimou vê os
    dias sem o custo (U6);
  - os botões **Quebrar em N**, que só aparece se a sugestão traz quebra, e
    **Aceitar X pts**.
  - Sem sugestão, o bloco mostra "Pedir estimativa ao agente do responsável".
    Fica desabilitado sem responsável ou antes da fatia 5. Há também o campo
    manual de pontos.
- **"Pronta para sprint quando":** as quatro condições da tabela, cada uma com
  ✓ ou !. A condição 3 aparece como "Estimativa ainda não aceita" quando há
  sugestão pendente, e como "Pontos (opcionais neste time)" no modo
  `ai_first`.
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
   - Agente, membro dono, "N sessões" e custo. O custo só aparece para o dono
     do card e para o admin; para os outros, "custo visível só ao dono e ao
     admin" (U6).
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
   - Custo de IA: custo do item (M5), com a mesma regra do cartão do sprint:
     restrito para quem não é admin, salvo se todos os cards são seus (D51).
   - Tempo em sessão: soma de `duration_s` das sessões. Quando todas as sessões
     trazem `active_s` (fatia 2), a linha se divide em "agente trabalhando X ·
     parado esperando o dev Y" (M9).
   - Tokens: soma de entrada, saída, escrita e leitura de cache das sessões que
     compartilham tokens. É a mesma conta da página do card local
     (`web/src/pages/CardPage.tsx:80`) (D9). Os tokens seguem a regra do custo,
     porque o custo sai deles pelo preço do modelo (D52).
   - "Média de N pts": média do custo dos itens aceitos com os mesmos pontos (M6).
     Fica oculto com menos de 3 itens comparáveis e segue a regra de total
     com poucas pessoas (D53).
4. **O que produto vê:** texto fixo do mock. "Sobe para o servidor do time:
   título, onde parei, plano, decisões, perguntas e custo. Prompts, transcript,
   comandos e código ficam na máquina do dev."

**Ações de produto no item**

Cada ação abaixo passa pela política (R9) no servidor, e o botão só aparece se
a ação está em `can`. Hoje qualquer membro pode todas.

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
- Subtítulo, conforme o modo de previsão do time (R4):
  - `pontos`: o texto do mock, "A previsão usa a velocidade real do time,
    medida pelos cards dos agentes. Clique num épico para ver o detalhe.";
  - `ai_first`: "A previsão usa o tempo medido dos cards dos agentes e quantos
    trabalham em paralelo. Clique num épico para ver o detalhe.";
  - `nenhuma`: "Ordem e andamento dos épicos. O time não usa previsão. Clique
    num épico para ver o detalhe."
- Botão **Novo épico**: abre o formulário de card com tipo `epico`, nome,
  descrição (objetivo), cor e meta em sprint (opcional).

**Linha do tempo** (rolagem horizontal abaixo de 900 px)

- **Colunas:** os 2 sprints encerrados mais recentes, o ativo e os 4 seguintes,
  sete no total, como no mock.
  - Cada coluna tem nome e linha de baixo.
  - Sprints encerrados e o ativo mostram as datas reais.
  - Os seguintes mostram "próximo" (o planejado) ou "+2", "+3", "+4". Nunca
    aparece data (U1).
  - O ativo leva "· atual" e destaque.
  - Os sprints futuros são **virtuais** (numeração seguida), exceto o
    planejado.
  - Sem sprint ativo, a coluna "atual" é o planejado ou o próximo número.
- **Linhas:** uma por épico aberto ou concluído nos sprints visíveis, na ordem do
  primeiro item no backlog.
  - À esquerda: nome e estado em texto colorido (tabela abaixo).
  - Barra (`button`, `aria-pressed`, `aria-label` "<nome>, N% concluído"):
    - vai da coluna de início à coluna do fim (R4). Com previsão, o fim é a
      previsão média. No modo `nenhuma`, o fim é o maior sprint (encerrado,
      ativo ou planejado) em que algum item do épico está ou esteve;
    - o preenchimento é o percentual concluído, escrito dentro da barra quando
      maior que zero: pontos aceitos ÷ pontos estimados quando todos os itens
      não cancelados têm pontos; senão, itens aceitos ÷ itens (D43);
    - o trecho entre a previsão média e a pessimista aparece mais claro (a
      faixa). No modo `nenhuma` não há faixa;
    - barra fora da janela de sete colunas é cortada, com seta na borda.
  - Clicar seleciona o épico no detalhe.
- **Faixa "Entregas":** um chip por marco ("v0.3 · time beta"), alinhado ao fim
  da coluna do sprint em que o marco cai (R5).
  - O chip fica verde quando todos os épicos do marco estão aceitos ou com
    previsão dentro do sprint ativo. Senão, fica neutro. No modo `nenhuma` só
    fica verde quando entregue.
  - Marco entregue mostra "entregue".

**Estado do épico** (a primeira linha que vale decide)

| situação | texto | cor |
|---|---|---|
| tem itens e todos foram aceitos | concluído | verde |
| nenhum item (no modo `pontos`, também: nenhum item com pontos) | ideia | cinza |
| algum card de implementação de item do épico em `em_andamento` sem notícia há mais de 24 h | atenção: N card(s) sem notícia | amarela |
| tem meta e o sprint ativo já passou da meta (qualquer modo, D44) | atenção: meta Sprint Y passou | amarela |
| com previsão: tem meta e a previsão média passa da meta | atenção: previsão Sprint X, meta Sprint Y | amarela |
| nenhum item começou (sem card de implementação e sem aceite) | planejado | cinza |
| com previsão: tem meta e a previsão média está dentro dela | no prazo | verde |
| demais | em andamento | verde |

"Com previsão" quer dizer modo `pontos` ou `ai_first` com previsão calculada.
Com "a definir" ou "sem histórico ainda", essas linhas não valem.

**Detalhe do épico** (abaixo da linha do tempo)

- Quadrado na cor, nome, estado e descrição.
- Quatro números:
  - **Histórias:** "9 de 11 prontas" (itens aceitos de itens não cancelados);
  - **Pontos:** "36 de 44" (pontos aceitos de pontos estimados). Sem nenhum
    ponto, aparece "sem estimativa";
  - **Custo de IA:** soma do custo dos itens (M5). É total do time e vai para
    todos, salvo quando revelaria o custo de uma pessoa (D53): aí aparece
    "restrito: custo de poucas pessoas";
  - **Previsão:** "Sprint 15" (média) com "faixa 15–16" embaixo. Aparece
    "concluído", "a definir", "sem histórico ainda" (só `ai_first`) ou, no
    modo `nenhuma`, "sem previsão" (R4).
- Painel **"Como a previsão é feita"**, com o texto do modo e os números reais:
  - `pontos`: o texto do mock, com a velocidade real no lugar do número:
    "Pontos que faltam no épico divididos pela velocidade média das últimas 3
    sprints (31 pts). A faixa mostra o melhor e o pior sprint. Cards sem notícia
    há mais de um dia entram como risco." (R4a)
  - `ai_first`: "Cards que faltam no épico vezes o tempo medido de um card,
    divididos pelo que o time faz por sprint com 2,3 agentes em paralelo. A
    faixa soma o tempo de espera por pessoas." (R4b) Embaixo, dois blocos:
    - **Esperando pessoas:** o tempo estimado de espera no que falta,
      separado em perguntas para produto, revisão e aceite, e agente parado
      esperando o dev na sessão (M9);
    - **O que adianta a entrega:** a lista da R4b, com link para cada coisa
      (perguntas abertas, cards em revisão, itens que não estão prontos).
  - `nenhuma`: "O time não usa previsão. A configuração do time pode ligar a
    previsão por pontos ou AI-first." O link leva à configuração para quem tem
    `configurar_time` (R9).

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

- Legenda: "custo e sessões vêm do Cockpit local de cada dev". Quando alguma
  linha chega com custo restrito, acrescenta "você vê só o seu custo; o total
  do time é de todos".
- Colunas: Pessoa, Agentes, Pts entregues, Em andamento, Sessões, Custo de IA,
  Última notícia.
- Uma linha por membro com qualquer atividade no sprint: item atribuído, sessão
  em card de implementação de item do sprint, item criado ou resposta dada.
- Linha final "Time" com as somas.
- **Custo de IA por pessoa** (U4):
  - o admin vê o custo de todas as linhas;
  - quem não é admin vê o custo só da própria linha. Nas outras, que chegam
    com `cost_restricted`, a célula mostra "—" com `title` "só o admin vê o
    custo de cada pessoa";
  - a linha "Time" mostra o custo total do sprint para todos;
  - quem decide é o servidor: a resposta de `GET /api/reports` já chega sem o
    custo das outras pessoas (R9, M8). A tela não esconde nada sozinha.
  - Os indicadores seguem a mesma política: "Custo de IA por ponto" é total do
    time e fica restrito quando revelaria o custo de uma pessoa (D53).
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
| `forecast_mode` | TEXT CHECK IN (`nenhuma`,`pontos`,`ai_first`) | `'nenhuma'` | modo de previsão do roadmap (R4). O padrão é decisão do agente (D34). `ai_first` só é aceito depois da fatia 7 |

**`questions`** (novas colunas)

| coluna | tipo | padrão | uso |
|---|---|---|---|
| `asked_at` | TEXT NULL | NULL | hora local da pergunta, vinda do retrato (`Question.AskedAt`). Nula em pergunta antiga ou feita na web (aí vale `created_at`) |

A hora da resposta que vem do dispositivo (`Question.AnsweredAt`) passa a ser
gravada em `answered_at`, no lugar da hora de chegada. A resposta dada na web
continua com a hora da ação.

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

A coluna que muda pela sincronização (`col`) passa a entrar em `card_changes`
com a hora local da mudança (`ColumnAt`, fatia 2), quando o retrato a traz. Sem
ela, continua a hora de chegada, como hoje. A espera em revisão (M9) depende
disso.

`active_s`, o plano e o risco do plano ficam em `dev_json`, como as sessões de
hoje. Não há tabela nova para a previsão AI-first: ela é calculada na leitura
(D1).

### Lado do dev: o que muda no retrato e no `nobred`

São campos novos no retrato (`syncproto.Snapshot`), no formato do protocolo
vigente. Hoje é JSON. Se a fase gRPC do NAC-82 vier antes, os campos entram no
`.proto`. Em ordem de fatia:

| campo | fatia | origem local | uso no servidor |
|---|---|---|---|
| `Plan {Done, Total int; Tasks []{N, Title, Status}}` | 2 | `plan_tasks` do card | "Plano · 2 de 4 tarefas", atividade "registrou o plano" |
| `Plan.Risk` (`baixo` / `medio` / `alto`, ou vazio) | 2 | `nobre plan … --risco` (novo), dito pelo agente ao registrar o plano; coluna nova `cards.plan_risk` | estimativa do card no AI-first (M9) |
| `Question.AddressedTo` (`dev` / `product`) e `Question.AskedAt` (hora local) | 2 | `nobre ask --produto` (novo, se o NAC-89 ainda não trouxe); `AskedAt` sai da coluna nova `questions.asked_at` | "esperando produto", filtro, M7, M9 |
| `Question.AnsweredAt` (hora local) | 2 | coluna nova `questions.answered_at`, gravada por quem responde (agente, web local ou descida) | M9 |
| `Session.ActiveS` (segundos do agente trabalhando; nulo = não medido) | 2 | colunas novas `sessions.turn_started_at` e `sessions.active_s`: o início de turno grava a hora, o fim de turno soma o intervalo, e o fim da sessão fecha um turno aberto | M9; "agente trabalhando · parado esperando o dev" na história |
| `ColumnAt` (hora local da última mudança de coluna) | 2 | coluna nova `cards.col_at`, gravada junto com `col` | `card_changes` de `col` com hora local; espera em revisão (M9) |
| `StoryKey` (chave do time do item) | 4 | card local criado por "Projetar implementação" | grava `story_id` (R3) |
| `CriteriaChecks []{CriterionID, Checked bool, Note, At}` | 4 | `nobre aceite` (novo) | marca o critério e a nota |
| estimativa (rota própria do dispositivo) | 5 | `nobre team estimar` (novo) | `estimates` |

- **Gatilho da fila.** Mudar o plano (`plan_tasks`) e as marcas de critério
  passam a sujar o card na fila de saída. Isso pede gatilhos novos numa
  **migração local nova**, com o próximo número livre na hora do merge. A
  `024_team_sync.sql` não pode ser editada (o gatilho `team_sujo_cards` fica em
  `024_team_sync.sql:70-77`), e a `025` já está reservada pelo Jira. Os campos
  de tipo, pai, prioridade e pontos ficam com o NAC-88.
  - A mesma migração local cria as colunas da coleta AI-first (`plan_risk`,
    `col_at`, `questions.asked_at` e `answered_at`, `sessions.turn_started_at`
    e `active_s`).
  - `active_s` não pede gatilho próprio: sobe no próximo envio, porque o fim da
    sessão e o uso novo já sujam o card (`024_team_sync.sql:155-183`).
  - A mudança de coluna já suja o card (`team_sujo_cards`). `col_at` vai junto.
- **Tempo do agente no hook.** Gravar `turn_started_at` e somar `active_s` é uma
  escrita local no hook que já existe, sem rede. Agente cujo adaptador não manda
  início e fim de turno deixa `active_s` nulo, e o card fica fora das médias da
  M9.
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

O modo vem de `settings.forecast_mode` e é escolhido na configuração do time
(U5). O padrão é `nenhuma` (D34).

Em todos os modos:

- **"concluído":** quando o épico tem itens e todos foram aceitos.
- **Início da barra:** o menor número de sprint em que algum item do épico
  entrou (`sprint_items`). Se nenhum entrou, é o sprint seguinte ao ativo.
- **"ativo"** é o número do sprint ativo. Sem sprint ativo, é o número do
  próximo sprint menos 1.

Nos modos com previsão (`pontos` e `ai_first`):

- **Unidade de exibição.** A previsão é sempre um número de sprint, nunca uma
  data (U1). Isso vale também para o AI-first, que mede tempo mas mostra sprint.
- **Cada épico sozinho.** Cada épico é previsto sem disputar capacidade com os
  outros, como no texto aprovado do mock.
- **Só o que está fora do sprint ativo conta.** Se o épico tem itens abertos e
  todos estão no sprint ativo, a previsão é o sprint ativo.
- Os números do mock são ilustrativos. Eles não fecham com nenhuma regra única,
  e os testes das fatias 3 e 7 usam dados próprios, não os do mock.

**R4a. Modo `pontos`** (fatia 3)

- **Velocidade.** `v` é a velocidade média (M2). `v_melhor` e `v_pior` são o
  maior e o menor `delivered_points` entre os mesmos sprints.
- **Restante:** `R_e` é a soma dos pontos dos itens abertos (não aceitos, não
  cancelados) do épico `e` que **não** estão no sprint ativo.
- **Previsão média:** `ativo + ceil(R_e / v)`.
- **Faixa:** a mesma conta com `v_melhor` (otimista) e com `v_pior`
  (pessimista).
- **"a definir":** quando algum item aberto do épico não tem pontos, quando o
  épico não tem item, ou quando não há sprint encerrado.

**R4b. Modo `ai_first`** (fatia 7)

A unidade é o card de implementação, não o ponto. Os pontos ficam opcionais
(D42). As medidas (`t_card`, `w_card`, `k`, `cap`, `a`, `est_c`) estão em M9.

- **Trabalho de agente que falta no épico**, em horas de agente:
  `H_e = Σ` sobre os itens abertos do épico fora do sprint ativo de:
  - para cada card de implementação aberto (não concluído, não cancelado) do
    item: `max(est_c − ag_c, 0)`, a estimativa do card menos o que o agente já
    trabalhou nele;
  - item sem card de implementação: `k × t_card` (D37).
- **Espera por pessoas que falta:** `W_e = n_e × w_card`, em que `n_e` é o
  número de cards que faltam (os abertos, mais `k` por item sem card).
- **Previsão média:** `ativo + ceil(H_e / cap)`. É o fim se ninguém fizer o
  agente esperar mais que o normal do trabalho em si.
- **Faixa (pessimista):** `ativo + ceil((H_e + W_e) / cap)`. A distância entre a
  média e a pessimista é o tempo de espera por pessoas (D40).
- **"sem histórico ainda":** com menos cards medidos que o mínimo da M9 (D39).
  O detalhe mostra "N de 10 cards medidos" e o que falta para medir.
- **"a definir":** quando o épico não tem item.
- **Esperando pessoas** (bloco do detalhe): `W_e` separado nas partes da M9:
  perguntas para produto, revisão e aceite, e agente parado esperando o dev na
  sessão.
- **O que adianta a entrega** (bloco do detalhe): o que hoje faz o épico
  esperar por pessoas, do mais antigo ao mais novo, cada um com idade e link:
  - perguntas abertas para produto nos itens do épico e nos cards deles;
  - cards de implementação em `revisao` esperando aprovação, e itens em
    `revisao` esperando aceite;
  - itens abertos do épico que não estão prontos, com o motivo (estado de
    pronto);
  - itens sem responsável;
  - cards em `em_andamento` sem notícia há mais de `StaleAfter`.

  A lista não promete ganho em sprint e não afirma causa (D20).

**R4c. Modo `nenhuma`** (padrão, fatia 3)

- Não há previsão, faixa nem "no prazo". O detalhe mostra "sem previsão".
- O fim da barra é o maior sprint (encerrado, ativo ou planejado) em que algum
  item do épico está ou esteve. Sem item em sprint, a barra é só a coluna de
  início (D48).
- A meta do épico continua visível. Ela só gera aviso quando o sprint ativo já
  passou dela (D44).

**R5. Sprint do marco:** a maior previsão média entre os épicos do marco. No
modo `nenhuma`, ou se algum épico do marco está "a definir" ou "sem histórico
ainda", o chip fica no maior fim de barra entre os épicos e não fica verde
(D48). O marco fica "entregue" quando todos os épicos dele estão concluídos.

**R6. Ciclo do sprint**

- **Planejar.** Cria o sprint `planejado` com o número seguinte (recusa se já
  existe um). Passa pela política (R9); hoje qualquer membro pode.
- **Pôr e tirar item.**
  - Só itens abertos (não aceitos, não cancelados) entram num sprint.
  - Pôr cria uma linha em `sprint_items`. Tirar grava `removed_at` com o motivo
    `backlog`, e o item volta ao topo do backlog.
  - No sprint ativo, pôr ou tirar é mudança de escopo e aparece no burndown.
- **Iniciar.**
  - Só um sprint `planejado`, sem sprint `ativo`.
  - Grava `started_at = agora`, `start_date = hoje` (fuso do time) e
    `end_date = start_date + sprint_days − 1` dia. É aqui que o sprint ganha
    data; antes disso ele não tem (U1).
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

**R9. Permissões num ponto único** (U3)

Toda decisão de "pode ou não pode" da camada Scrum passa por uma função só no
servidor. Hoje ela devolve "pode" para qualquer membro, menos nas duas
exceções abaixo. Depois, o papel por membro entra trocando só essa função.

- **Onde fica.** `internal/team/scrum/policy.go`, no pacote de funções puras da
  camada (sem banco, sem HTTP):

  ```go
  func Can(me Member, a Action, alvo Alvo) error
  ```

  `Member` traz id e papel (`admin`/`membro`). `Alvo` traz o que a decisão
  precisa saber do objeto, por exemplo os membros donos de um custo e o tipo
  do custo. O erro já
  vem com a frase curta em português que a rota devolve. O servidor da API
  guarda a função num campo (padrão `scrum.Can`), para o teste poder trocá-la.
- **Ações** (lista fechada):
  - sprint: `planejar_sprint`, `editar_sprint`, `iniciar_sprint`,
    `encerrar_sprint`;
  - backlog e item: `editar_backlog` (criar, editar, pôr e tirar do sprint,
    ordenar, trazer avulso, ligar a uma história), `editar_criterios`,
    `marcar_criterio`, `estimar` (pontos e decisão sobre a sugestão),
    `pedir_estimativa`;
  - aceite: `aceitar`, `devolver`, `reabrir`, `cancelar`;
  - roadmap: `editar_epico`, `editar_marcos`;
  - time: `configurar_time` (PO, fuso, duração do sprint, modo de previsão);
  - custo: `ver_custo` (alvo: os membros donos do custo e o tipo: card ou
    sessão, item, total do time, total do sprint).
- **Regra de hoje:**
  - qualquer membro pode todas as ações, menos as duas abaixo;
  - `configurar_time`: só admin;
  - `ver_custo` (U4, U6):

    | tipo do custo | admin | quem não é admin vê quando |
    |---|---|---|
    | card ou sessão (custo e tokens), cards parecidos da estimativa | sempre | é o dono |
    | item | sempre | todos os cards do item são seus (D51) |
    | linha da tabela por pessoa | sempre | a linha é a sua |
    | total do time: épico, custo por ponto, média de N pts | sempre | é o único dono, ou há pelo menos 2 donos além dele (D53) |
    | total do sprint (bloco do sprint e linha "Time") | sempre | sempre (U4, D53) |

    O dono de um card é o membro do dispositivo dono (`owner_device_id`).
    Card criado na web, sem dispositivo, não tem custo.
- **Como as rotas usam.** Cada rota da camada chama `s.allow(w, me, ação,
  alvo)` antes de mexer em qualquer coisa. Nas rotas, `s.allow` é o único
  lugar que chama a política. Se ela recusa, a rota devolve 403
  com a frase do erro. As rotas continuam embrulhadas por `s.member`.
  - Nenhuma rota da camada lê `me.Role` direto.
  - `s.admin` (`internal/team/api/server.go:152-160`) fica só para as rotas de
    fora da camada (convites, projetos, dispositivos).
  - `PUT /api/settings` passa a usar `configurar_time` para os campos novos e
    para os antigos.
  - As rotas do NAC-35 que criam ou mudam item também passam pela política:
    `POST /api/cards` (`editar_backlog`), `PATCH /api/cards/{key}`
    (`editar_backlog`, ou `estimar` quando muda pontos), `approve`, `return`
    e `cancel`.
- **Como o custo usa.** Toda resposta que leva custo passa, no store, por um
  filtro só, que chama `Can(me, ver_custo, alvo)` para cada valor: cards e
  sessões de `GET /api/cards` e `GET /api/cards/{key}` (as rotas do NAC-35),
  `GET /api/sprint`, `GET /api/cards/{key}/story`, `GET /api/backlog`
  (sugestão de estimativa), `GET /api/roadmap`, `GET /api/reports`,
  `review.md` e as ferramentas MCP. O que não pode ser visto sai como
  `cost_usd: null` com `cost_restricted: true`, e os tokens como `null`,
  diferente de `null` sem marca, que quer dizer "não compartilhado" (D46).
- **Como as telas usam.** `GET /api/me` ganha `can`: a lista de ações sem alvo
  que o membro pode fazer. As telas mostram ou desabilitam botões só por essa
  lista e nunca olham papel. O que depende de alvo (custo) já chega filtrado,
  e a tela só desenha `cost_restricted`.
- **Agente e MCP.** A rota do dispositivo que marca critério (fatia 4) e a de
  estimativa (fatia 5) chamam `Can` com o membro dono do dispositivo. As
  ferramentas MCP (fatia 6) chamam `Can` com o membro do OAuth.
- **Teste.** Uma tabela de (papel, ação, alvo) → resultado no
  `policy_test.go`. Outro teste troca a política por uma que recusa tudo e
  confere que toda rota da camada que muda estado devolve 403. Assim uma rota
  nova que esqueça a checagem quebra o teste.
- **Depois, com papéis.** Entra um papel de produto por membro (por exemplo
  `po` e `scrum_master`, numa coluna ou tabela nova) e a regra de `Can` muda.
  Rotas, telas e `can` continuam iguais.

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
- **Quem vê** (R9, `ver_custo`):
  - custo de card e de sessão: o dono e o admin (U6);
  - custo do item: o admin, e quem é dono de todos os cards do item (D51);
  - custo por ponto do sprint e custo do épico: todos, salvo quando o total
    revelaria o custo de uma pessoa (D53);
  - custo total do sprint: todos (U4, D53).
  - O valor restrito chega como `cost_usd: null` com `cost_restricted: true`
    (D46). As contas da M5 usam sempre os valores completos; o filtro só age
    na saída.
- **Fontes:** `dev_json` (existe), `cards.story_id` (novo) e `sprint_items`
  (novo).

**M6. Média de N pts** (página da história)

- A média de `custo(i)` dos itens aceitos nos sprints da janela com
  `pontos_i(accepted_at_i) = N` e sem custo parcial.
- É total do time: segue a regra de poucas pessoas (D53).
- Fica oculta com menos de 3 itens.

**M7. Resposta de produto**

- A mediana de `answered_at − asked_at` das perguntas com
  `addressed_to = product` e resposta, cujo `asked_at` cai dentro dos sprints da
  janela. A janela de um sprint vai de `started_at` a `ended_at`.
- `asked_at` é a hora local enviada no retrato (novo `Question.AskedAt`).
  Pergunta antiga sem ela usa `created_at`, a hora de chegada.
- A unidade é a maior que dá valor ≥ 1: min, h ou dias.
- **Fontes:** `questions` (existe), `questions.asked_at` (novo) e
  `Question.AskedAt` e `AddressedTo` (novos no retrato).

**M8. Tabela por pessoa** (sprint `s`, pessoa `p`)

- **Pts entregues:** `Σ pontos_i(accepted_at_i)` dos itens aceitos em `s` com
  responsável `p` no momento do aceite.
- **Em andamento:** a quantidade de itens do sprint com responsável `p` e estado
  `em_andamento` ou `revisao`.
- **Sessões:** a quantidade de sessões, com `started_at` na janela de `s`, dos
  cards de implementação de itens de `s` cujo dispositivo dono é de `p`.
- **Agentes:** os agentes distintos dessas sessões, em nome de exibição.
- **Custo de IA:** como M5, filtrado pelas sessões de `p`. Visível só se
  `Can(me, ver_custo, linha de p)` aceita (R9): o admin vê todas as linhas, o
  membro vê só a própria. Nas outras, o servidor manda `cost_usd: null` com
  `cost_restricted: true` (U4, D46).
- **Última notícia:**
  - "ao vivo agora" se algum card de implementação de `p` está ao vivo;
  - senão "há X (<chave do item>)", com a maior `last_seen_at` entre os
    dispositivos de `p` e o item do card de implementação mais recente;
  - sem dispositivo, o resumo de escrita "N histórias escritas · M respostas",
    contando os itens criados e as respostas dadas por `p` na janela de `s`.
- **Linha "Time":** somas de Pts entregues, Em andamento, Sessões e Custo de IA.
  O custo da linha "Time" é o custo total do sprint (M5) e vai para todos,
  mesmo quando o custo de alguma linha está restrito. Num sprint com só duas
  pessoas com custo, o total menos o próprio revela o da outra; isso é aceito
  porque a U4 manda mostrar o total do sprint a todos (D53).
- **Onde o filtro acontece.** No store, ao montar a resposta para o membro que
  pede, pelo filtro único da R9. `GET /api/reports`, a ferramenta MCP
  `get_report` (fatia 6) e qualquer outra saída do relatório usam a mesma
  montagem. A exportação da review (R8) não tem custo por pessoa, e o custo
  por ponto dela segue a D53.

**M9. Tempo por card** (modo `ai_first`, fatia 7; os dados começam a subir na
fatia 2)

- **Cards medidos.** Cards de implementação não cancelados, em `concluido`,
  concluídos dentro dos sprints da janela, com todas as sessões trazendo
  `active_s`. "Concluído" é a hora da aprovação (`Approve`) ou, no item aceito,
  do aceite.
- **Histórico mínimo:** 10 cards medidos (D39). Abaixo disso, toda previsão
  AI-first é "sem histórico ainda" e a tela diz quantos faltam.
- **Por card medido `c`:**
  - `ag_c = Σ active_s` das sessões do card: o agente trabalhando;
  - `es_c = Σ (duration_s − active_s)`: o agente parado na sessão, esperando o
    dev (pergunta no terminal, permissão, revisão do plano);
  - `ep_c = Σ (answered_at − asked_at)` das perguntas do card com
    `addressed_to = product`: esperando produto;
  - `er_c`: tempo em `revisao`, da entrada (mudança de `col` com hora local,
    `ColumnAt`) até a aprovação, a devolução ou o aceite do item;
  - `w_c = es_c + ep_c + er_c`: esperando pessoas. As partes podem se
    sobrepor; a soma é uma aproximação e a tela diz isso (D49).
- **Medidas do time** (sobre os cards medidos):
  - `t_card`: mediana de `ag_c`;
  - `w_card`: mediana de `w_c`, também mostrada em partes (medianas de `es_c`,
    `ep_c` e `er_c`);
  - `τ`: tempo de agente por tarefa, `Σ ag_c / Σ tarefas_c`, só sobre os cards
    com plano;
  - `f_r`: fator do risco `r` (`baixo`, `medio`, `alto`), a média de
    `ag_c / (tarefas_c × τ)` dos cards com esse risco. Vale 1 enquanto houver
    menos de 5 cards com o risco, e a tela diz "risco ainda sem histórico"
    (D41);
  - `k`: média de cards de implementação por item aceito nos sprints da
    janela, no mínimo 1 (D37).
- **Estimativa do card** `est_c` (feita pelo agente ao registrar o plano,
  corrigida pelo real):
  - card com plano: `tarefas_c × τ × f_r`, com o risco que o agente informou
    em `nobre plan --risco` (sem risco, `f_r = 1`);
  - card sem plano: `t_card`;
  - card concluído: o real, `ag_c`. Ao concluir, o card entra nas medidas
    acima e corrige `τ` e `f_r` dos próximos. Nada é gravado: a correção sai
    do recálculo na leitura (D1).
- **Agentes em paralelo e capacidade** (medidos, não configurados, D38):
  - `A_s`: soma de `active_s` das sessões de cards de implementação com
    `started_at` no sprint `s`;
  - `J_s`: tempo de relógio do sprint `s` coberto por pelo menos uma dessas
    sessões (união dos intervalos `[started_at, ended_at]`);
  - `a = Σ A_s / Σ J_s` sobre os sprints da janela: quantos agentes
    trabalham ao mesmo tempo, em média. A tela mostra "2,3 agentes em
    paralelo";
  - `cap = média de A_s`: horas de agente por sprint. É o mesmo que `a ×
    média de J_s`, e é o divisor da R4b (D36).
- **Fontes:**
  - `dev_json.sessions[].active_s`, `duration_s` e `started_at`/`ended_at`
    (`active_s` é novo, fatia 2);
  - `dev_json.plan` com tarefas e risco (novo, fatia 2);
  - `questions.asked_at` e `answered_at` com a hora local (novo, fatia 2);
  - `card_changes` de `col` com a hora local (`ColumnAt`, novo, fatia 2);
  - aprovação, devolução e aceite com a hora da ação (existe e novo);
  - `sprints` e `sprint_items` (fatia 1).
  - O custo das sessões já sobe hoje, mas a previsão não usa custo.

### API (servidor do time)

Todas as rotas exigem sessão de membro (o `s.member` de hoje), o cabeçalho
`X-Nobre-Team` nas que mudam estado e gravam `origin = web`. A ferramenta MCP
equivalente grava `mcp` (fatia 6). Os erros são em português e curtos, como
hoje. Toda rota que muda estado chama a política (R9) antes de agir e devolve
403 com a frase dela quando a ação não é permitida.

| rota | o que faz |
|---|---|
| `GET /api/me` | ganha `can`: as ações que o membro pode fazer (R9) |
| `GET /api/sprints?state=` | lista sprints |
| `POST /api/sprints` | planeja o próximo (`goal`, `scrum_master_id`, `ai_budget_usd`) |
| `PATCH /api/sprints/{id}` | `name`, `goal`, `scrum_master_id`, `ai_budget_usd` |
| `POST /api/sprints/{id}/start` | R6 Iniciar |
| `POST /api/sprints/{id}/close` | R6 Encerrar; corpo `{items: {"<KEY>": "next" \| "backlog"}}` |
| `PUT /api/sprints/{id}/items/{key}` / `DELETE …` | pôr ou tirar item |
| `GET /api/cards` · `GET /api/cards/{key}` | (NAC-35) passam a filtrar `dev.cost_usd`, o custo e os tokens de cada sessão pela política: quem não é admin recebe `cost_restricted` nos cards de outros membros (U6, fatia 1) |
| `GET /api/sprint` | o board do sprint ativo já calculado: sprint, itens com estado, sinal, custo (filtrado, D51), agente, resumo e atenção. 204 sem sprint ativo |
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
| `GET /api/roadmap` | modo de previsão, colunas, épicos com estado, percentual, início, fim, previsão e faixa (ou "a definir", "sem histórico ainda", "sem previsão"), marcos. No `ai_first`, também `a`, `cap`, a espera por pessoas em partes e a lista "o que adianta" de cada épico (R4b) |
| `POST /api/milestones` · `PATCH`/`DELETE /api/milestones/{id}` | marcos e seus épicos |
| `GET /api/reports?sprint={id}` | indicadores, burndown, velocidade, tabela por pessoa. O custo de cada pessoa e os totais já vêm filtrados para quem pede (M8, D53) |
| `GET /api/sprints/{id}/review.md` | R8, `text/markdown` |
| `GET /api/team-status` | rodapé: membros e dispositivos sincronizados |
| `PUT /api/settings` | ganha `po_member_id`, `timezone`, `sprint_days` e `forecast_mode`; passa pela ação `configurar_time` (hoje, só admin) |

- **Onde o cálculo acontece.** As métricas, o estado de produto, a previsão e a
  política de permissão ficam em Go, numa unidade com funções puras testáveis
  sem banco (`internal/team/scrum`). O store só busca as linhas.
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
   item, e abre a sessão nele. O NAC-89 já nasce assim (U2).
   - A história fica no servidor do time. O que desce é uma referência
     somente leitura dela, para o dev ver e clicar em Projetar. Ela não recebe
     sessão.
   - Cada dev trabalha em um ou mais cards `NAC-n` ligados à história. A
     coluna da história é calculada por esses cards (R2), como a do épico pelas
     filhas.
   - Outro dev que trabalha na mesma história liga o card dele pela web
     ("Ligar a uma história", fatia 2).
   - **Isto muda o desenho do NAC-35**, que abria a sessão no próprio card
     atribuído. É o que o mock mostra: TIME-24 com NAC-61 e NAC-63, e "o
     Cockpit local criou NAC-61". Como o NAC-89 já nasce com o card separado,
     a fatia 4 não migra cards descidos.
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
  `get_report`;
- cada ferramenta que muda estado chamando a política (R9) com o membro do
  OAuth, e toda ferramenta que devolve custo (`get_sprint`, `get_report`,
  leitura de card) usando o mesmo filtro de custo (R9).

Fica fora do NAC-90: qualquer cálculo ou regra de permissão própria (as
ferramentas chamam o mesmo store e a mesma política).

**NAC-91 (endurecimento).** A camada não depende dele. As rotas novas usam os
mesmos middlewares (`member`, `csrf`) e os limites de corpo (`maxBody`) de hoje.

**NAC-82 (AWS e modos de instalação).** A camada não depende dele para ser
construída. Ela exige só:

- que a web do time, com as telas novas, seja servida nos três modos (veja "Onde
  a camada vive");
- que o banco remoto do modo C aceite a migração nova.

Fica fora do NAC-82: qualquer regra de Scrum. Se a fase gRPC vier antes da
fatia 2, os campos novos do retrato entram no `.proto`, e não no JSON.

**Dados para a previsão AI-first (o que sobe hoje e o que falta).** Conferido
em `internal/team/syncproto/syncproto.go`, `internal/teamsync/snapshot.go` e
no `nobred`. Tudo o que falta entra na fatia 2, para o histórico já começar a
juntar antes da fatia 7.

| dado | hoje | falta | fatia |
|---|---|---|---|
| sessões do card (agente, início, fim, duração) | sobe (`Session`) | nada | — |
| custo e tokens por sessão | sobe, com `nil` = não compartilhado | nada (a previsão não usa custo) | — |
| tempo do agente trabalhando | não existe: `DurationS` é relógio, o fim de turno não é gravado e o início de turno só com `FullCapture` | `sessions.active_s` local e `Session.ActiveS` | 2 |
| plano (tarefas) | fica no local (`plan_tasks`) | `Plan` no retrato | 2 |
| risco do plano | não existe (`nobre plan` só tem `--task`) | `nobre plan --risco` e `Plan.Risk` | 2 |
| hora da pergunta e da resposta | não existe: `questions` local não tem hora; o servidor só tem a hora de chegada e a da resposta na web | `questions.asked_at`/`answered_at` locais, `Question.AskedAt`/`AnsweredAt` | 2 |
| para quem é a pergunta | toda pergunta do dispositivo chega `dev`→`dev` | `Question.AddressedTo` e `nobre ask --produto` | 2 |
| hora da mudança de coluna (entrada em revisão) | o servidor grava a hora de chegada do retrato | `cards.col_at` local e `ColumnAt` | 2 |
| aprovação, devolução e aceite | aprovar e devolver já gravam a hora da ação | aceite (`accepted_at`) | 1 e 2 |
| ligação card → item | não existe | `story_id` (web na fatia 2, `StoryKey` na fatia 4) | 2 e 4 |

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
     - a mudança no "Projetar implementação" do NAC-89, já decidida (U2).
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

Para a previsão, a escolha foi **um modo por time, na configuração**, em vez de
uma regra única (U5). O modo por pontos segue o texto aprovado do mock. O modo
AI-first mede o card de implementação, porque é o que os agentes entregam e o
que tem tempo medido, e deixa os pontos opcionais. A alternativa de encher os
sprints seguintes na ordem do backlog ficou de fora: o usuário não a escolheu,
e ela pode virar um quarto modo depois sem mudar o resto.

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
   - Política de permissão num ponto único (R9), `can` em `GET /api/me` e o
     teste que recusa tudo e confere o 403 de cada rota.
   - **Filtro de custo nas telas do NAC-35 que já existem** (U6): o filtro
     único da R9 em `GET /api/cards` e `GET /api/cards/{key}`, e o Board dos
     agentes e a página do card mostrando "custo visível só ao dono e ao
     admin" quando chega `cost_restricted`. Como fecha um vazamento que existe
     hoje, este item pode sair antes do resto da fatia, sem esperar o NAC-88
     (D54).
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
   - Custo do item e dos cards de implementação no board do sprint e na
     história, já pelo filtro da R9 (D51).
   - No lado dev: `local_key` gravado, plano no retrato, `nobre ask --produto`
     com `AddressedTo` e `AskedAt` (se o NAC-89 ainda não trouxe).
   - Coleta para a previsão AI-first, para o histórico começar a juntar cedo:
     `active_s` por sessão, hora local de pergunta, resposta e mudança de
     coluna, e `nobre plan --risco`, com a skill e o steering ensinando o
     agente a dizer o risco ao registrar o plano. Nada disso aparece em tela
     ainda, exceto a divisão "agente trabalhando · parado esperando o dev" na
     história.
   - **Pronto quando** um sprint completo roda do Iniciar ao Encerrar com cards
     reais ligados a itens, e os retratos chegam com `active_s`, as horas
     locais e o risco.
3. **Relatórios e roadmap.** Depende da fatia 2.
   - M1 a M8, a tela Relatórios (com o custo por pessoa e os totais filtrados
     no servidor, D53) e a exportação para a review.
   - Tela Roadmap com marcos (R5) e os modos `nenhuma` (padrão, R4c) e
     `pontos` (R4a). O modo entra na configuração do time.
   - **Pronto quando**, com um sprint encerrado, os números da tela batem com
     uma conta feita à mão sobre os dados do banco. O teste usa dados fixos que
     reproduzem os indicadores do mock que fecham: velocidade 31,
     previsibilidade 97% e ideal 20,4 no 5º de 11 dias úteis. Outro teste
     confere que um membro que não é admin recebe de `GET /api/reports` só o
     próprio custo, o total do sprint e os totais com pelo menos 2 donos além
     dele.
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
   - Sugestão no backlog ("agente: 5 pts") e no painel, com o custo dos cards
     parecidos só para quem estimou e para o admin (U6).
   - Aceitar, Quebrar e Descartar.
   - Filtro "Propostas dos devs", com `nobre team propor` marcando um card
     avulso como proposta.
6. **Produto por MCP.** Depende do NAC-90.
   - `created_via` pelo cliente OAuth e campos novos em `create_card` e
     `update_card`.
   - Ferramentas `get_sprint`, `list_backlog`, `get_roadmap` e `get_report`.
   - `nobre team card add` (origem `cli`) para criar item pelo terminal.
7. **Previsão AI-first.** Depende da fatia 3 e da coleta da fatia 2. Só faz
   sentido com histórico: até haver o mínimo de cards medidos (M9), a tela
   mostra "sem histórico ainda" com quantos faltam.
   - M9 (tempo por card, espera por pessoas, agentes em paralelo, capacidade).
   - R4b no roadmap: previsão, faixa com a espera, blocos "Esperando pessoas" e
     "O que adianta a entrega".
   - Opção `ai_first` na configuração do time e os pontos opcionais no estado
     de pronto (D42).
   - **Pronto quando** a previsão de um épico com dados fixos (cards medidos,
     planos com risco, sessões sobrepostas) bate com uma conta feita à mão, e o
     mesmo épico com 9 cards medidos mostra "sem histórico ainda".

## Decisões do usuário em 2026-12-01

Respostas às cinco perguntas abertas da primeira versão desta spec (U1 a U5)
e à pergunta que surgiu ao aplicá-las (U6).

- **U1. Datas.** A data é opcional. Sprint futuro pode ficar sem data nenhuma.
  Vale o padrão da spec: data obrigatória só em sprint que já começou, e
  previsão em número de sprint.
- **U2. Card separado.** O NAC-89 já nasce com o card separado. A história fica
  no servidor do time. Cada dev trabalha em um ou mais cards `NAC-n` ligados a
  ela, e a coluna da história é calculada por esses cards, como a do épico é
  calculada pelas filhas.
- **U3. Quem aceita e encerra.** Qualquer membro do time, por enquanto. PO e
  Scrum Master são só nomes na tela. A checagem passa por um ponto único no
  servidor (R9), para trocar depois por papel por membro sem mexer em rotas e
  telas.
- **U4. Custo de IA por pessoa.** Só o admin vê o custo de todos. Cada membro vê
  só o próprio. Todos veem o custo total do sprint. O servidor filtra, não só a
  tela.
- **U5. Previsão do roadmap.** Configuração do time com três modos: por pontos
  (pontos restantes do épico ÷ velocidade média), AI-first (cards restantes ×
  tempo medido por card ÷ agentes em paralelo, com a espera por pessoas à parte
  e o que adianta a entrega; a estimativa do card é do agente ao escrever o
  plano e é corrigida pelo tempo real; pontos opcionais) e sem previsão. O
  sprint continua sendo a unidade de exibição. O padrão e a ordem de
  construção são decisões do agente (D34, D35).

- **U6. Custo de cards e sessões de outros membros.** Para quem não é admin,
  o servidor não entrega o custo dos cards nem das sessões de outros membros.
  Cada membro vê o custo dos próprios cards e sessões; o admin vê tudo; os
  totais agregados (sprint, épico) continuam visíveis para todos. A filtragem é
  feita no servidor, pela política única (R9), não só na tela. Resposta à
  pergunta aberta sobre o custo de card e de item.

## Perguntas abertas

Nenhuma.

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
- **D10.** O PO é do time (`settings.po_member_id`, definido por quem tem
  `configurar_time`, hoje o admin), não de cada item. O Scrum Master é de cada
  sprint. Os dois são só nomes na tela, sem permissão própria (U3).
- **D11.** "Como… quero… para…" é reconhecido sem diferença de maiúsculas,
  aceitando vírgula ou não, só para o tipo `historia`. Tarefa e bug só precisam
  de objetivo não vazio.
- **D12.** Aceitar exige todos os critérios marcados. Fora de Revisão, o aceite
  é permitido com confirmação.
- **D13.** Encerrar sprint leva os itens não aceitos para o próximo sprint por
  padrão. Cada um pode ir para o backlog no diálogo.
- **D14.** A meta do épico é um número de sprint (`target_sprint`), opcional.
  Sem meta, o estado é "em andamento", nunca "no prazo". No modo `nenhuma` não
  há "no prazo"; a meta só gera aviso quando já passou (D44).
- **D15.** A previsão tem três modos, escolhidos na configuração do time (U5,
  R4). O modo por pontos segue o texto aprovado do mock: pontos restantes do
  épico divididos pela velocidade, cada épico sozinho (R4a). O AI-first também
  prevê cada épico sozinho (R4b).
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
  local. Ela é diferente da estimativa do card no modo AI-first, que o agente
  faz ao registrar o plano de um card que já está em trabalho (D41).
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
  é calculado (R5), sem número digitado: pela previsão dos épicos quando há
  previsão, e pelo fim das barras no modo `nenhuma`.
- **D32.** O agente do dev pode marcar e anotar critérios (fatia 4), e qualquer
  membro desmarca. O aceite continua sendo de um membro.
- **D33.** O custo por ponto deixa fora os itens com custo parcial (dev com "não
  compartilhar custo"). Item aceito sem card de implementação entra com custo 0.

As decisões abaixo foram tomadas pelo agente ao aplicar as respostas do
usuário de 2026-12-01. Cada uma é **decisão do agente, o usuário pode mudar**.

- **D34. Padrão do time: sem previsão.** `forecast_mode` nasce `nenhuma`. Um
  time novo não tem histórico, e o modo por pontos mostraria "a definir" em
  todo épico. Quem quiser previsão liga na configuração.
- **D35. Ordem de construção.** O modo por pontos entra na fatia 3, com os
  relatórios. O AI-first entra na fatia 7, depois de haver histórico. A coleta
  dos dados do AI-first vai antes, na fatia 2, para o histórico já juntar.
- **D36. Tempo vira sprint pela capacidade medida.** O divisor da R4b é
  `cap`, as horas de agente que o time faz por sprint (média dos sprints da
  janela), que é igual a agentes em paralelo × tempo de relógio com agente
  trabalhando por sprint (M9).
- **D37. Item sem card conta `k` cards.** `k` é a média de cards de
  implementação por item aceito na janela, no mínimo 1. Cada um vale `t_card`.
- **D38. Agentes em paralelo são medidos, não configurados.** `a` sai das
  sessões (soma do tempo do agente ÷ tempo de relógio com alguma sessão). Um
  número digitado seria preenchido à mão, que esta spec chama de fracasso.
- **D39. Histórico mínimo de 10 cards medidos.** Abaixo disso, o AI-first
  mostra "sem histórico ainda" e quantos faltam.
- **D40. A faixa do AI-first é a espera por pessoas.** A previsão média conta
  só o trabalho do agente. A pessimista soma a espera mediana por card. O que
  separa as duas é o que "o que adianta a entrega" ajuda a encurtar. É uma
  aproximação: a espera é tempo de relógio e é dividida pela mesma capacidade
  em horas de agente (`cap`), como se a espera de cada card corresse em
  paralelo com o trabalho dos outros.
- **D41. Estimativa do card no plano.** O agente informa o risco (`baixo`,
  `medio`, `alto`) em `nobre plan --risco`, junto com as tarefas. A estimativa
  é tarefas × tempo medido por tarefa × fator medido do risco. O fator vale 1
  até haver 5 cards concluídos com aquele risco, para não inventar número.
  Quando o card fecha, o tempo real entra nas medidas e corrige os próximos.
- **D42. Pontos opcionais só no AI-first.** Nos modos `nenhuma` e `pontos`,
  "pronta" continua exigindo pontos, porque burndown, velocidade e custo por
  ponto usam pontos. No `ai_first`, item sem pontos fica pronto e conta 0 nas
  métricas de pontos, com o aviso "N sem estimativa".
- **D43. Percentual do épico.** Pontos aceitos ÷ pontos estimados quando todos
  os itens não cancelados têm pontos. Senão, itens aceitos ÷ itens. Assim a
  barra não mente quando os pontos são opcionais.
- **D44. Meta passada é aviso em qualquer modo.** Se o sprint ativo já passou
  da meta e o épico não acabou, o estado é "atenção: meta Sprint Y passou",
  mesmo sem previsão. É um fato, não uma previsão.
- **D45. A política mora em `internal/team/scrum/policy.go`.** É uma função
  pura `Can(me, ação, alvo)`. As telas leem a lista `can` de `GET /api/me` e
  nunca olham papel (R9).
- **D46. Custo restrito tem marca própria.** `cost_usd: null` com
  `cost_restricted: true` quer dizer "você não pode ver". `null` sem marca
  continua querendo dizer "o dev não compartilhou". Vale para card, sessão,
  item, cards parecidos, linha da tabela por pessoa e totais.
- **D47. Substituída pela U6.** A primeira versão deixava o custo de card e
  de item visível a todos. O usuário decidiu esconder (U6); as regras estão em
  R9, M5 e D51 a D54.
- **D48. Fim da barra e marco sem previsão.** No modo `nenhuma`, a barra do
  épico vai até o maior sprint (encerrado, ativo ou planejado) em que algum
  item dele está ou esteve, e o chip do marco fica no maior fim de barra entre
  os épicos dele (R4c, R5). Não fica verde antes de entregue.
- **D49. Três partes da espera por pessoas.** A M9 separa a espera em: agente
  parado na sessão esperando o dev (`duration_s − active_s`), pergunta para
  produto (da pergunta à resposta) e revisão (da entrada em `revisao` à
  aprovação, devolução ou aceite). As partes podem se sobrepor, e a tela diz
  que a soma é aproximada.
- **D50. Sem campo de data no sprint planejado.** A U1 foi lida como "sprint
  futuro não tem data": não há campo opcional de data no sprint planejado. As
  datas nascem no Iniciar.

As decisões abaixo foram tomadas pelo agente ao aplicar a U6. Cada uma é
**decisão do agente, o usuário pode mudar**.

- **D51. Custo do item segue o card.** O item quase sempre tem um ou dois
  cards de implementação, então o custo dele é, na prática, o custo de uma
  pessoa. Quem não é admin só vê o custo do item quando todos os cards dele são
  seus. Não há "soma parcial do que é meu": ela confundiria com o custo do
  item inteiro.
- **D52. Tokens seguem o custo.** O custo sai dos tokens pelo preço público do
  modelo. Esconder só o custo e mostrar os tokens não esconderia nada. Os
  tokens de cards e sessões de outros membros chegam nulos para quem não é
  admin, junto com `cost_restricted`.
- **D53. Total com poucas pessoas.** Um total do time (custo do épico, custo
  por ponto, média de N pts) vai para quem não é admin só se ele é o único dono
  do custo ou se há pelo menos 2 donos além dele. Com 1 dono além dele, o total
  menos o próprio custo revelaria o da outra pessoa; aí o valor chega restrito
  com "restrito: custo de poucas pessoas". O **total do sprint** é exceção: vai
  sempre para todos, porque a U4 manda. Num sprint com só duas pessoas com
  custo, isso revela o custo da outra a quem subtrair o próprio. Fica
  registrado como risco aceito.
- **D54. O filtro nas telas do NAC-35 vai na fatia 1, e pode sair antes.** O
  vazamento já existe hoje no Board dos agentes e na página do card. O filtro
  nessas rotas não depende do NAC-88, então pode ser entregue sozinho, como
  primeiro pedaço da fatia 1.
