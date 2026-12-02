# Terminais: painel grande e "Novo terminal" (NAC-63, entrega 4)

## Por quê

Na grade os terminais são pequenos e as peças para escrever a mensagem (prompts
salvos, memórias, cards) ficam escondidas atrás do `#` e do `Ctrl+K`. O usuário
quer abrir um terminal grande, com essas peças à vista ao lado, e quer criar um
terminal pela web, sem abrir janela nenhuma no sistema.

## Objetivos

1. Abrir qualquer terminal da grade num painel que sobe de baixo: terminal em
   cerca de 80% da largura, coluna de peças em cerca de 20%.
2. Criar um terminal pela página Terminais, com ou sem card.

## Fora do escopo

- IA reescrevendo o prompt (decisão do usuário: só montar com peças).
- Mudança no daemon: esta entrega usa só rotas que já existem
  (`POST /api/terminals`, `POST /api/cards/{key}/continue`, `GET /api/agents`,
  `POST /api/terminals/{id}/input`, o WebSocket). Nenhum arquivo Go muda.
- Abrir o painel pela URL (`?id=` continua só focando o tile).

## Seria um fracasso se

- abrir o painel mexesse na janela de quem está num `nobre run`;
- fechar o painel deixasse o tile da grade ilegível ou cortado;
- o rascunho da barra se perdesse ao abrir ou fechar o painel;
- `Esc` destinado ao agente fechasse o painel.

## Abordagens

- **A. Painel com sua própria view do terminal, grade em pausa (escolhida).** O
  painel monta um `TerminalView` novo para o mesmo id; enquanto está aberto a
  grade inteira fica em pausa, como numa aba escondida. Um xterm e um socket
  por vez para aquele terminal, uma barra só registrada, e o rascunho passa
  pelo `inputDrafts` que já existe.
- **B. Mover o xterm do tile para o painel.** Sem reconexão, mas exige tirar o
  terminal da árvore do tile (portal) e mexe no orçamento de tiles ligados.
  Mais risco para pouco ganho: a reconexão já devolve o snapshot.
- **C. Tile em "tela cheia" por CSS.** Não há onde pôr a coluna de peças sem
  refazer o tile.

## Painel

### Abrir e fechar

- Cada tile ganha o botão **Abrir** (rótulo acessível "Abrir em painel") no
  cabeçalho, ao lado do `⤢`. Duplo clique no cabeçalho do tile também abre. O
  clique simples continua só selecionando. Duplo clique no corpo do terminal
  não abre (ali ele seleciona palavra).
- Tile em pausa ou encerrado também abre. Terminal já encerrado ao abrir é
  tratado como o de `nobre run`: só assistindo (fonte até 22 px, sem ajuste
  nem devolução do tamanho), com a saída final e sem barra.
- Fecha pelo botão **Fechar** (sempre funciona), pelo clique no fundo
  escurecido e por `Esc`, com esta
  precedência: se o foco está dentro de um terminal interativo
  (`[data-interactive="1"]`), a tecla é do agente e não fecha; se a paleta
  `Ctrl+K` está aberta, fecha a paleta; se a lista do `#` está aberta, fecha a
  lista; senão fecha o painel.
- Ao abrir, o terminal vira o selecionado da página (alvo do `Ctrl+K`). Ao
  fechar, a grade volta, com o mesmo tile selecionado.
- Se o terminal sumir da lista com o painel aberto, o painel fecha.

### Forma

- `role="dialog"`, `aria-modal`, rótulo "Terminal <agente>". Fixo, cobre a área
  da página a partir de baixo (altura 100% da janela menos 48 px no topo, onde
  a grade aparece escurecida); entra com transição de 180 ms de baixo para
  cima, sem transição com `prefers-reduced-motion`.
- Atrás do painel, uma camada fixa semitransparente (`rgba(0,0,0,.5)`) cobre a
  janela inteira, inclusive a faixa de 48 px do topo; clicar nela fecha o
  painel.
- Cabeçalho: agente, projeto, card (link), estado (ao vivo, encerrado com
  código, reconectando), percentual de contexto quando houver, **Fechar**.
- Corpo em duas colunas: terminal `minmax(0, 4fr)` e peças `minmax(220px, 1fr)`.
  Abaixo de 900 px de largura a coluna de peças vai para baixo do terminal, com
  altura máxima de 30% da janela.
- Sob o terminal, a mesma barra de entrada do tile (`TileInput`, modo
  detalhado), com o mesmo rascunho.

### Tamanho do terminal

- **Terminal da plataforma** (origem diferente de `nobre run`): o painel abre
  já interagindo e ajusta o PTY ao tamanho do painel ao conectar, sem esperar
  uma tecla. Ao fechar, devolve ao PTY o tamanho que ele tinha quando o painel
  abriu, para o tile da grade não ficar cortado. Esse tamanho vem do próprio
  socket: é o da primeira mensagem `info` que o servidor manda ao conectar (o
  `TerminalInfo` da lista não é recarregado depois do resize e pode trazer as
  medidas do painel). Nenhum resize sai antes desse `info`; reconexões não
  trocam o tamanho guardado; sem `info`, nada é devolvido.
- **Terminal de `nobre run`**: o painel só assiste, nunca redimensiona. A fonte
  cresce até 22 px para o terminal ocupar o painel (na grade o teto continua
  13 px). A fonte é conferida de novo quando a tela do xterm redesenha (a
  primeira medida pode ser a do tamanho antigo) e, depois de crescer e
  encolher, só volta a crescer quando o painel muda de tamanho ou chega outro
  `info`. A barra aparece depois de "Liberar entrada", como no tile.

### Grade em pausa

Com o painel aberto nenhum tile fica ligado (mesmo caminho da aba escondida).
Ao fechar, os tiles voltam pelo orçamento normal. Consequência aceita: o tile
do terminal aberto volta em "assistir".

### Coluna de peças

- Campo de busca no topo e três abas: **Prompts**, **Memórias**, **Cards**
  (`role="tablist"`). A busca vale para a aba ativa.
- Prompts: os mesmos da lista do `#` (`promptsFor`: do agente, globais ou do
  projeto), todos, por uso. Clicar faz `pickPrompt(slug)`.
- Memórias: as ativas do projeto do terminal (com as herdadas), mesmo sem
  busca. Clicar insere `memoryPiece`.
- Cards: os não concluídos, o card do terminal primeiro, depois por
  atualização. Clicar insere `cardPiece`.
- Cada aba mostra até 50 itens; passando disso, a linha "Refine a busca para
  ver mais." Lista vazia: "Nada encontrado."
- Sem barra disponível (terminal encerrado, ou `nobre run` sem "Liberar
  entrada") os itens ficam desligados, com a linha "Libere a entrada para
  inserir." ou "Terminal encerrado."

## Novo terminal

- Botão **Novo terminal** no topo da página, visível também com zero
  terminais. O texto do estado vazio passa a ser "Nenhum terminal aberto. Crie
  um em Novo terminal."
- Abre um diálogo com:
  - **Projeto**: os cadastrados, mais a opção "Outra pasta…", que abre o
    seletor de pastas da Config (caminho clicável, subpastas, colar caminho;
    só dentro da home, como `GET /api/fs/dirs`). O padrão é o projeto da aba
    atual.
  - **Agente**: os de `GET /api/agents` com `detection.found`; os outros
    aparecem desligados com "(não instalado)". Sem nenhum instalado, o botão de
    criar fica desligado e aparece "Nenhum agente instalado." (também quando
    `GET /api/agents` falha, já na primeira tentativa)
  - **Card** (opcional): os não concluídos do projeto escolhido (e dos filhos
    dele); "Nenhum" é o padrão. Com "Outra pasta…" o campo some.
- Criar:
  - sem card: `POST /api/terminals {agent, dir}`;
  - com card: `POST /api/cards/{key}/continue {agent, mode: 'background'}` (o
    servidor decide pasta e branch e entrega o pacote de retomada; o projeto
    não precisa ter pasta). O 409 de sessão viva (`code: live_session`)
    aparece em linha com **Forçar mesmo assim**, como no card; outros 409 só
    mostram a mensagem.
  - projeto sem pasta e sem card: "Este projeto não tem pasta definida. Use
    Outra pasta…" e o botão fica desligado.
- Erros aparecem em linha com a mensagem do servidor (pasta inexistente,
  terminais demais, agente sem binário) e somem ao mudar projeto, agente, card
  ou caminho.
- Com a criação em andamento o diálogo não fecha (Esc, Cancelar e fundo).
- Foco começa no Projeto, Tab fica preso no diálogo e, ao fechar, o foco volta
  ao botão **Novo terminal**. Com o diálogo aberto, `Ctrl+K` não abre a paleta.
- Com sucesso o diálogo fecha, a lista é recarregada e, quando o terminal novo
  chega nela, a grade vai para a aba "Todos" com o estado "Todos" (para o tile
  estar lá ao fechar) e o painel abre nele.

## Decisões minhas (o usuário aprovou o desenho, não estes detalhes)

- Botão "Abrir" como entrada principal; duplo clique só no cabeçalho.
- PTY devolvido ao tamanho anterior ao fechar.
- Grade inteira em pausa com o painel aberto.
- Teto de fonte 22 px para `nobre run`.
- Card no "Novo terminal" usa a rota Continuar que já existe.
- Coluna com 50 itens por aba.

## Para quem implementa

- `TerminalView` ganha o que falta para o painel (ajuste ao conectar, teto de
  fonte, devolução do tamanho); o comportamento na grade e no card não muda.
- Testes com vitest e Testing Library, no padrão dos arquivos vizinhos.
