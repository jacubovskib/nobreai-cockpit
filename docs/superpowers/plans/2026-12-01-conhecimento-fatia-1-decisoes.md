# Fatia 1 do Second Brain: decisões tomadas na execução (NAC-78)

Estas decisões foram tomadas pelo controlador durante a execução do plano
`2026-12-01-conhecimento-fatia-1.md`, sem consultar o usuário a cada passo.
Cada uma traz o que custa se estiver errada. Para revisar, comece pelas
marcadas com **revisar**.

## Antes da Tarefa 1 (conflitos do plano)

- **R1–R23 aceitas como escritas.** São as decisões da varredura de conflitos,
  conferidas contra o main e a spec. As principais estão abaixo.
  - **Fake do Confluence:** usa as respostas gravadas da documentação e é
    executável (`fakeconfluence`).
  - **Escopo de `/api/me/blocks?id=`/`?page=`:** segue a sessão; fora dela, a
    resposta é 404. O `text` é montado no servidor (`blocks.Pack`).
  - **`{{bloco.N}}`:** é um caso à parte do `validName` (R13), então
    `{{card.x1}}` segue intacto.
  - **Resolução de `{{bloco.N}}`:** fica no store (`BlockVars`) e é usada pelo
    render e pelo handoff (R14).
  - **Motivo do "sumiu":** fica em `gone_reason` (`nao_existe` ou
    `sem_permissao`), na migração 027 (R18).
  - **Site:** é guardado como `https://host` (R21).
  - **Apagar a curadoria:** limpa também as varreduras e as perguntas (R23).
  - **Custo se errado:** retrabalho local em cada tarefa.

## Durante as tarefas

### Leitura do Confluence

- **Paginação e âncora.** A paginação segue o cursor e não depende de
  `RateLimit-Reason`. A âncora da seção sai do texto do título. É provisório
  até a conferência ao vivo, e o custo é um ajuste no decodificador.
- **Sessão na pasta do conhecimento.** Uma sessão de agente aberta dentro da
  pasta do conhecimento é ignorada pelo board.
- **Busca de texto.** `NOT`, `NEAR`, `AND` e `OR` viram palavras, nunca
  operadores. O custo é que "NOT" também acha "nota". Uma busca vazia devolve
  zero blocos, sem rodar `MATCH`.

### Varredura e estados das páginas

- **Página sumida.** Confirmada na conferência completa, ela fica visível na
  Curadoria com o motivo, sem ser desligada.
- **Fonte e cliente.** O id da fonte vem sempre de
  `EnsureKnowledgeSource(site)`. Há um cliente do Confluence só, compartilhado
  e trocado no login e no logout.
- **Item adicionado durante uma varredura.** Ele roda logo depois dela. O
  custo é uma varredura a mais.
- **"Atualizar agora".** Se uma conferência completa já leu os itens, ela
  conta como coberta.
- **Publicação no início.** O Sweeper publica no começo e no fim, para que
  "lendo agora…" apareça.
- **Desfazer.** Ele zera a conferência completa dos itens da página, para que
  a próxima atualização a releia, e assim a frase da tela passa a ser
  verdadeira. O custo é uma listagem completa a mais.
- **Cartão do Revisar.** Com 0% de mudança, ele diz "O título mudou desde a
  versão…".
- **Revisão sem conflito.** A revisão usa `expect_version` em todas as ações,
  e uma versão diferente dá 409.

### Pergunta

- **Contrato.** "pronta" com resposta vazia quer dizer "sem citação". Uma busca
  sem blocos não roda o agente. O limite de tempo é de 180 s quando a pergunta
  vai à fonte.
- **"Buscar também no Confluence".** Esta opção nunca passa por cima de "Só
  blocos verificados", da falta de login nem do token recusado.
- **Cancelar.** O Cancelar usa `DELETE ?cancel=1` e só cancela. Se a pergunta
  já terminou, a resposta é 409 e nada é apagado. Sem `cancel`, o pedido
  continua apagando.
- **Kiro na pergunta (revisar).** Ligado (`KiroAsks = true`) depois da
  conferência com o kiro-cli 3.6.2 num daemon isolado, com estas peças:
  - um agente próprio, sem ferramentas, gravado pelo daemon (a forma que o
    Kiro reescreve, byte a byte);
  - o modo `stream-json`;
  - créditos somados de `meteringUsage`.
  O custo é que versões novas do kiro-cli podem mudar o formato.
- **Linha de custo.** Mostra `<agente> · <custo>`, por exemplo
  `Kiro · 0,04 crédito`. Sem custo medido, diz `créditos não medidos`.
- **Agente indisponível.** Se o agente escolhido não está disponível e o
  outro está, a tela avisa e deixa trocar.

### Escopo dos blocos para agentes

- **Escopo do card (revisar).** Em todo texto que vai a um agente de um card
  (handoff, Continuar, render com card), `{{bloco.N}}` respeita o escopo do
  projeto do card. Fora dele sai "(bloco N não está disponível)". O custo é
  que o usuário vê "não está disponível" num bloco de outro projeto.
- **Sessão sem card.** Uma sessão de agente sem card usa o projeto dela. Uma
  sessão sem projeto vê só os blocos globais (`constraints.md`). A web segue
  vendo tudo.
- **Prompt global.** O editor busca com o projeto do prompt, depois o filtro
  da tela, depois todos. Num prompt global, ele avisa que um bloco de projeto
  só aparece nos cards daquele projeto.

### Web e pacote

- **Token.** Não há formulário de token na web, como manda a spec. A faixa
  mostra o comando `nobre conhecimento login`.
- **Pacote.** O pacote fica só no Pergunte, como diz a spec. A Curadoria
  avisa onde ele está. Os nomes dos itens vêm das linhas do render; se a conta
  não fecha, ficam "bloco N". Os blocos excluídos aparecem como "fora do
  pacote" e nunca vão a destino nenhum.
- **Revisar e Curadoria.**
  - O botão Revisar de um bloco abre o cartão da página
    (`/conhecimento/revisar?doc=<id>`).
  - O Revisar não tem filtro de projeto, para bater com a contagem do trilho.
  - Desarquivar existe.
- **Links.** Uma página do Confluence só tem link se ele for `https` do
  próprio site, ou `http` de loopback com a variável de teste. O site sai sem
  a porta padrão e sem ponto final.

### Fechamento

- **Roteiro ponta a ponta.** Rodou pela API, num daemon isolado (7499) com um
  Confluence simulado e um `claude` de mentira. As telas estão cobertas pelos
  testes da web.
- **Páginas órfãs.** Ao apagar um projeto, saem as páginas que ficaram sem
  item, em qualquer estado menos `busca`, igual a tirar um item da Base. No
  fim de cada varredura, saem as Verificadas e as Para revisar sem item. As
  recusadas ficam de propósito, para não voltarem. O custo é que uma recusada
  de um projeto apagado pode voltar se o item for recriado.
- **Migração 027.** Foi editada no lugar, sem o índice repetido e com o índice
  de `interest_id`, porque nenhum banco real a aplicou ainda. O custo, se algum
  banco já tivesse a 027 antiga, seria ficar sem os índices novos.
- **CHANGELOG.** O main foi juntado ao branch, e as notas do Second Brain
  estão em "Ainda não lançado", acima da v0.4.0. O merge ficou com a mensagem
  padrão do git.

## Itens deixados para depois

- **Sem prova completa.**
  - Não há prova de que cada frase da resposta tenha citação; o daemon confere
    só os ids citados.
  - Que as rotas do servidor do time não leem a curadoria foi conferido só por
    grep.
  - Que o agendador não gasta tokens foi conferido só pela estrutura.
- **Leitura das páginas.**
  - Um contêiner (panel ou nestedExpand) dentro de uma célula de tabela ainda
    cola os parágrafos.
  - Uma religação que falha na reconciliação apaga a página no fim da
    varredura; ela volta na próxima conferência completa.
- **Para a conferência ao vivo** (`scripts/conferir-confluence.sh`): a busca
  `text ~` com palavras sem acento e a semântica de `text ~ "a b"`.
- **Pequenos, mantidos.**
  - Nomes do pacote por id (pediria um campo novo no render).
  - `srOnly` ainda copiado em Prompts, CardsList e Config.
  - Dois `h1` em Memórias.
