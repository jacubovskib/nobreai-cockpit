# Notificações entre Produto e Engenharia (NAC-146)

Data: 2026-12-09 · Card: NAC-146 · Estado: rascunho para revisão

## Intenção e porquê

Hoje o chat de produto só avisa o engenheiro de um card novo, e o retorno de
volta é só o resumo da triagem. Todo o resto acontece sem aviso: produto muda o
escopo, responde uma pergunta, reatribui ou cancela, e o engenheiro só descobre
se abrir o card; o engenheiro pergunta algo a produto, termina ou trava, e
produto só descobre olhando o board.

O objetivo é que **cada pessoa receba, dentro das telas do Cockpit, o que a
afeta**, nos dois sentidos: produto → engenharia e engenharia → produto. Sem
isso o chat de produto não fecha o ciclo e as perguntas endereçadas a produto
(`nobre ask --produto`) ficam esperando por quem não sabe que existem.

## Objetivos

- Uma **caixa de entrada por pessoa no servidor do time** (fonte única).
- **Web do time**: sino com contagem de não lidas, lista e marcar como lida.
- **Cockpit local (nobred)**: os avisos do engenheiro entram no banner/lista que
  já existem, junto com os da triagem.
- "Lida" vale nos dois lados: marcou em um, some no outro.
- Funcionar **sem esperar o IAM** (NAC-152): o destinatário é um `member` que o
  servidor já conhece.

## Fora de escopo

- E-mail, Slack, push ou notificação do sistema. Ficam para depois; o desenho
  deixa a porta aberta (a caixa de entrada é a fonte de onde um entregador
  futuro leria), mas não constrói nada disso.
- Preferências por usuário (silenciar tipo de evento).
- Migrar a triagem para a caixa de entrada. A fila `card_triages` e a lista
  "Retornos dos agentes" continuam como estão.
- Tempo real por push (SSE) na web do time; usa polling.

## O que NÃO pode acontecer (anti-objetivos)

- **Ruído.** Avisar cada tarefa do plano ou cada "onde parei" tornaria a caixa
  inútil. Só entram os eventos da tabela abaixo.
- Avisar a pessoa do que ela mesma fez.
- Perder aviso quando o nobred está offline ou reinicia.
- Mostrar o mesmo aviso duas vezes no Cockpit local.

## Restrições do que existe

- O servidor não tem papel de "produto": só `admin` e `membro`. **O produto de um
  card é quem o atribuiu (`cards.assigned_by`); sem atribuição, quem o criou
  (`cards.created_by`).** O engenheiro é `cards.assignee_id`.
- `addChange` (`internal/team/store/cards.go`) é o funil do histórico do card
  (`card_changes`), com 28 chamadas. Perguntas ficam em `questions`.
- O nobred já busca triagens a cada ciclo de sync (`pullTriages`) e grava em
  `team_notifications` (migração 031, `triage_id NOT NULL UNIQUE`), avisando a
  UI por `changed("team","notifications")`.
- O dispositivo se autentica com token e é dono de um `member`
  (`devices.member_id`); a web do time usa sessão do membro.
- Migrações existentes não se editam: servidor depois da `005`, local depois da
  `036` (conferir o `main` antes de numerar).
- Textos e erros em português; hooks e comandos de agente nunca esperam o
  servidor do time.

## Abordagens consideradas

- **A. Caixa de entrada por pessoa no servidor (escolhida).** Tabela `inbox`
  gravada na hora do evento. Servidor é fonte única, "lida" sincroniza, a regra
  de destinatário fica num lugar. Custo: migração e pontos de gravação.
- **B. Estender `card_triages`.** Menor desvio, mas mistura avisos genéricos com
  um ciclo (pendente → resumindo → pronto) que é de outra coisa. Descartada.
- **C. Derivar da atividade com cursor "visto até" por membro.** Sem tabela
  nova, mas a regra de destinatário seria recalculada a cada leitura, não dá
  para marcar um aviso só como lido e eventos fora do histórico (triagem
  concluída) ficam de fora. Descartada.

Escolha do usuário: **A** (2026-12-09).

## Desenho

### Eventos e destinatários (proposta; o usuário não contestou)

| Tipo (`kind`) | Quando | Quem recebe | Notas |
|---|---|---|---|
| `card_assigned` | card atribuído ou reatribuído a um eng | o novo eng | quem reatribuiu não recebe |
| `card_unassigned` | eng deixa de ser o responsável | o eng anterior | |
| `card_canceled` | card cancelado | o eng responsável | |
| `scope_changed` | produto muda título, objetivo, "pronto quando" ou critérios | o eng responsável | uma linha por edição; agrupa (ver abaixo) |
| `question_to_dev` | pergunta nova endereçada ao dev | o eng responsável | |
| `question_answered` | alguém responde uma pergunta | quem perguntou, de qualquer lado | vale para produto→dev e dev→produto |
| `question_to_product` | pergunta nova endereçada a produto | o produto do card; sem produto, todos os admins | única exceção com reserva, porque a pergunta trava o eng |
| `ready_for_review` | a coluna do card passa a ser a de revisão (a que o board chama de Revisão) | o produto do card | só na transição de entrada; sair e voltar a entrar avisa de novo |
| `blocked` | "bloqueado por" passa de vazio a preenchido | o produto do card | só na transição; limpar o bloqueio não avisa |
| `triage_done` / `triage_error` | resumo técnico da triagem termina | o produto que pediu | |

Regras comuns: nunca notifica o autor da ação; sem destinatário (card sem
responsável ou sem produto) não grava, salvo `question_to_product` (acima);
membro removido não recebe. O destinatário é calculado **no momento do evento**
e gravado na linha, não recalculado na leitura. Retratar ou editar uma pergunta
não avisa. Autoatribuição (produto e eng são a mesma pessoa) não gera aviso
nenhum para essa pessoa, porque ela é sempre o autor.

Os eventos do engenheiro (coluna, bloqueio, perguntas) chegam pelo sync do
nobred e passam pelo mesmo `addChange`, com origem `sync` e o membro do
dispositivo como autor.

### Servidor do time (`internal/team/store`, `internal/team/api`)

- Tabela `inbox`: `id`, `seq`, `member_id`, `kind`, `card_id`, `card_key`,
  `title` (texto curto já em português), `actor_id` (nulo = o Cockpit local),
  `ref` (id da pergunta ou da triagem, quando houver), `created_at`, `read_at`
  e `updated_at`. Índices por `(member_id, read_at, created_at)` e `(member_id, seq)`.
- **`seq` é o cursor de sincronização.** É um contador crescente do servidor:
  toda linha criada, agrupada (atualizada) ou marcada como lida recebe o próximo
  `seq`. O dispositivo busca `seq > último que viu`, então recebe tanto avisos
  novos quanto mudanças em avisos que já tinha (leitura na web, agrupamento).
  Apagar linhas antigas não quebra o cursor, porque `seq` nunca é reaproveitado.
- Gravação: uma função `notify(tx, ...)` chamada **dentro da mesma transação**
  do evento, para o aviso nunca existir sem o evento nem o contrário. Os eventos
  que passam por `addChange` ligam-se por um ponto só; perguntas e triagem têm
  chamadas próprias. Os métodos públicos que hoje usam `s.DB` sem transação
  (como `AddQuestion`) passam a abrir uma transação para gravar evento e aviso
  juntos.
- **Agrupamento:** avisos `scope_changed` do mesmo card para a mesma pessoa,
  ainda não lidos, viram uma linha só (atualiza `title` e `updated_at`), para
  uma sessão de edição não gerar dez linhas.
- Retenção: lidas com mais de 90 dias são apagadas na própria gravação.
- Rotas para a web (sessão do membro): `GET /api/inbox` (próprias, mais novas
  primeiro, com `unread`), `POST /api/inbox/{id}/read`, `POST /api/inbox/read-all`.
- Rotas para o dispositivo (token): `GET /api/sync/inbox?after=<seq>` e
  `POST /api/sync/inbox/{id}/read`, só do `member` dono do dispositivo.
- Ler a triagem em "Retornos" (`MarkTriageSeen`) marca também a linha da
  caixa de entrada com esse `ref`, na mesma transação.

### Web do time (`web/src/team`)

- Sino no cabeçalho com contagem; painel com a lista (texto, card, "há X",
  link para o card), "marcar como lida" e "marcar todas".
- Polling de 15 s da contagem, no mesmo estilo do `refetchInterval` das outras
  consultas.

### Cockpit local (`internal/store`, `internal/teamsync`, `web/src/app`)

- `team_notifications` ganha `kind`, `server_id` (id da `inbox`) e `server_seq`, e `triage_id`
  deixa de ser obrigatório. Como SQLite não relaxa `NOT NULL` com `ALTER`, a
  migração recria a tabela e copia as linhas existentes (`kind = 'triage'`).
  Unicidade passa a `server_id` (quando houver) e continua em `triage_id`.
- No ciclo de sync, depois de `pullTriages`, um `pullInbox` busca `seq > último
  `server_seq` guardado` e faz upsert por `server_id` (cria ou atualiza texto e
  `read_at`); chama `changed("team","notifications")`. Os tipos `triage_done` e
  `triage_error` **não** são gravados localmente: pertencem ao sino da web e o
  Cockpit local já tem a triagem pelo caminho próprio, então ninguém vê o mesmo
  aviso duas vezes.
- Marcar como lida no banner local grava `read_at` local e manda
  `POST /api/sync/inbox/{id}/read`, com a mesma espera crescente dos outros
  envios se o servidor estiver fora. O que foi lido na web vem de volta na
  busca seguinte, porque a leitura também avança o `seq` da linha.
- O banner (`Layout.tsx`) passa a mostrar todos os `kind`, com texto e ícone por
  tipo; o de triagem continua igual.

### Entrega e falhas

- **Nobred offline ou reiniciando:** nada se perde, porque a caixa fica no
  servidor e a busca é por `after=<último server_id>` guardado localmente.
- **Servidor antigo sem a rota:** `404` é ignorado, como já é com a triagem.
- **Duplicata:** o upsert por `server_id` torna a busca idempotente.
- **Membro removido ou dispositivo revogado:** o dispositivo perde o token e a
  busca para; nada local é apagado.

## Decisões minhas (o usuário pode corrigir)

- O produto do card é `assigned_by`, com `created_by` de reserva, calculado no
  momento do evento. Card criado pelo próprio eng, sem produto, não avisa ninguém
  dos eventos "para produto". Se isso não descrever como o time trabalha, é a
  primeira coisa a mudar.
- Única exceção com reserva: `question_to_product` sem produto avisa todos os
  admins, porque a pergunta trava o engenheiro e não pode se perder em silêncio.
- A tabela de eventos é uma proposta; o usuário confirmou só "dentro das telas
  por enquanto".
- Cursor de sync por `seq` (cria, agrupa e leitura avançam); não por id nem por
  `updated_at`.
- Agrupamento só de `scope_changed`; os demais tipos são um aviso por evento.
- `ready_for_review` e `blocked` avisam só na transição de entrada.
- Retenção de 90 dias e polling de 15 s.
- A triagem continua com o caminho próprio; ganha uma linha na caixa de entrada
  do produto quando termina, mostrada só no sino da web, e ler uma marca a outra.
- Gravação sempre na mesma transação do evento; métodos que hoje não usam
  transação passam a abrir uma.

## Parte 2: estado e som nos terminais (pedido do usuário em 2026-12-09)

Independente da caixa de entrada: pode ser entregue em separado.

**Intenção.** Quem tem vários terminais abertos (abas ou grade) precisa ver de
relance qual agente está **implementando**, qual está **esperando uma decisão** e
qual **concluiu**, e ouvir um som diferente para cada mudança, sem ficar olhando
a tela.

### Estados

| Estado | Significa | Como se detecta |
|---|---|---|
| `implementando` | o agente está no meio de um turno | evento `Prompt`, `PreToolUse` ou `PostToolUse` depois do último `TurnEnd` |
| `aguardando` | o agente parou esperando você | evento `Notification` do Claude (permissão ou parada à espera), ou pergunta aberta (`nobre ask`) no card do terminal |
| `concluido` | o agente terminou o turno e não há pergunta aberta | evento `TurnEnd` sem pergunta aberta |

Terminal sem sinal (agente sem hooks, terminal de shell puro, processo
encerrado) não mostra estado: nunca inventa um.

### Onde o estado nasce

- O daemon já traduz os hooks do Claude em eventos do `agentcore`. Passa a
  manter, **por terminal**, o estado atual e a hora da última mudança, e a
  incluir `activity` (`implementando | aguardando | concluido`, ausente = sem
  sinal) em `TerminalInfo`. A mudança avisa a UI pelo mesmo mecanismo de
  `changed` que já existe.
- **Novo hook:** `Notification` entra em `hookEvents`
  (`internal/adapter/claude/install.go`) e em `translate.go`. Quem já tem os
  hooks instalados recebe o novo na próxima reinstalação; até lá o estado
  `aguardando` só vem de pergunta aberta.
- Ligação terminal ↔ sessão do agente: reaproveita o que a página de Terminais
  já usa (`sessionMatch`). Se a ligação for ambígua, sem estado.

### Onde aparece

- **Aba, tile da grade e painel**: um indicador por terminal, com **ícone e
  texto curto** além da cor (nunca só cor): girando para `implementando`, ponto
  de atenção para `aguardando`, check para `concluido`. `concluido` esmaece
  depois que você visita o terminal.
- Mudanças de estado são anunciadas para leitor de tela (`role="status"`).

### Som

- **Um som distinto por mudança de estado**, gerado pelo navegador (Web Audio,
  tons curtos). Sem arquivos de áudio: nada para empacotar nem licenciar.
  - entrar em `implementando`: toque curto e suave;
  - entrar em `aguardando`: dois tons de atenção (o mais chamativo);
  - entrar em `concluido`: acorde ascendente curto.
- Toca **só na transição**, nunca de novo enquanto o estado se mantém, e nunca
  ao abrir a página (o estado inicial não toca).
- **Sem barulheira:** vários terminais mudando juntos geram no máximo um som por
  estado a cada 2 s; `implementando` pode ser desligado separadamente porque é o
  mais frequente.
- Navegadores só liberam áudio depois de um gesto do usuário: o primeiro clique
  na página libera o `AudioContext`; antes disso o som é descartado em silêncio,
  e a Configuração mostra um aviso "clique na página para liberar o som".
- Configuração (campo novo em `domain.Settings`, sem migração, padrão em
  `DefaultSettings()`): som ligado/desligado (padrão **ligado**), volume, e
  ligar/desligar cada um dos três estados (padrão: aguardando e concluído
  ligados, implementando desligado). Botão "testar" por estado.

### Decisões minhas desta parte

- Padrão com `implementando` mudo: o usuário pediu som para cada status, então
  os três existem e funcionam; só o padrão inicial do mais frequente é desligado,
  e ele liga com um clique.
- Sons sintetizados em vez de arquivos.
- Estado só para agentes com hooks (Claude no começo); os demais ficam sem
  estado até terem hooks equivalentes.
- Perguntas abertas contam como `aguardando` mesmo sem o hook `Notification`.

### Deixado para quem construir (parte 2)

- Forma exata do indicador e das cores (seguindo o tema existente e o contraste).
- Frequências e duração dos tons.
- Como casar terminal e sessão nos casos de vários terminais no mesmo card.

## Deixado para quem construir

- Textos exatos de cada aviso e os ícones.
- Onde exatamente ligar `notify` nos 28 pontos de `addChange` (agrupar por
  `field` e decidir quais campos viram `scope_changed`).
- Nome e forma exata das rotas, desde que respeitem a separação sessão/token.
- Estratégia de teste de ponta a ponta entre nobre-team (:7430) e nobred (:7420).
