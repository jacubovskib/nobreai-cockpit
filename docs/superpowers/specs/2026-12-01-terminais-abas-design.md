# Terminais: painel em abas, fechar terminal e título (NAC-79)

## Por quê

O painel grande (NAC-63, entrega 4) mostra um terminal por vez: para ver outro
é preciso fechar o painel e abrir de novo pela grade. O usuário quer trabalhar
com o terminal grande e trocar de terminal por abas. Quer também fechar (matar)
um terminal que não usa mais, sem ele ficar 30 minutos na grade, e dar um
título a cada terminal na criação para saber o que cada um faz.

## Objetivos

1. Painel com abas: abrir um terminal traz o painel com uma aba por terminal
   da grade; clicar numa aba troca o terminal grande.
2. Fechar terminal: um botão encerra o agente e tira o terminal da grade e do
   painel na hora.
3. Título: o diálogo **Novo terminal** pede um título; ele aparece na aba, no
   cabeçalho do painel e no tile.

## Fora do escopo

- Renomear um terminal depois de criado.
- Título no `nobre run` e no "Limpar e continuar" (seguem com o título
  automático).
- Guardar abas entre recargas da página.

## Seria um fracasso se

- trocar de aba deixasse o terminal anterior com o PTY no tamanho do painel
  (tile cortado na grade);
- fechar matasse um terminal sem confirmação enquanto o agente está vivo;
- fechar a aba ativa deixasse o painel vazio ou quebrado;
- o rascunho da barra de um terminal se perdesse ao trocar de aba.

## Abordagens

- **A. Abas = os terminais que a grade mostra agora (escolhida).** As abas
  seguem a aba de projeto, o chip e o filtro de estado da grade, na mesma
  ordem. Nada para gerenciar: abriu, as abas estão lá; fechar uma aba é fechar
  o terminal, que é o que o usuário pediu.
- **B. Abas do navegador (só as que você abriu, com × que só tira a aba).**
  Cria duas noções de "fechar" (aba e terminal), o que confunde com o pedido
  de que fechar é matar.
- **C. Esconder no cliente em vez de mudar o daemon.** Recarregar a página
  traria o terminal morto de volta por 30 minutos.

## Daemon

- `pty.StartSpec` ganha `Title`. Vazio = título automático de hoje (chave do
  card, senão agente, senão binário).
- `POST /api/terminals` e `POST /api/cards/{key}/continue` aceitam `title`:
  espaços das pontas removidos, até 80 caracteres (runas), sem caracteres de
  controle; fora disso, 400 "título inválido".
- `pty.Manager.Remove(id)`: se o terminal está vivo, encerra (motivo `killed`,
  mesmo caminho do `Kill`) e tira da lista na hora, vivo ou já encerrado.
  Inexistente = `ErrNotFound`.
- `DELETE /api/terminals/{id}?remove=1` chama `Remove` e publica
  `terminals`; sem o parâmetro segue o `Kill` de hoje (o card continua usando
  esse). 204 / 404 como hoje.
- Quem busca terminal por id é só a própria API (`Get` no WebSocket e na
  entrada, `List`, `Kill`); nenhum deles precisa da entrada durante a carência
  do SIGTERM. O processo que sai da lista ainda morrendo segue no `wg` do
  manager (SIGKILL depois da carência, `Close` espera). Sockets abertos recebem
  o fim normalmente quando o processo termina.
- `readJSON` não recusa campos desconhecidos: um daemon antigo ignora `title`
  e trata `?remove=1` como `Kill`. A conferência ao vivo precisa do daemon do
  worktree (outra porta), e a entrega exige `make update`.

## Web

### Fechar terminal

- Botão **×** no cabeçalho do tile (rótulo "Fechar terminal"), substitui o
  "Encerrar agente" do menu `⋯` e o "Encerrar este terminal" do aviso de
  desconexão.
- Agente vivo: confirmação em linha "Fechar o terminal e encerrar o agente?"
  com **Sim, fechar** e **Cancelar**. Já encerrado: fecha sem perguntar.
- Fechar = `DELETE ...?remove=1`, depois recarrega a lista. Erro aparece em
  linha no tile (ou na aba).
- O rascunho da barra daquele terminal é descartado.

### Painel em abas

- Abrir (botão **Abrir** ou duplo clique no cabeçalho, como hoje) abre o
  painel com esse terminal ativo.
- Faixa de abas no topo do painel (`role="tablist"`): os terminais da grade
  (`shown`), na ordem da grade, **mais o terminal ativo sempre**, mesmo que o
  filtro "Ao vivo" o tire de `shown` (agente que sai sozinho continua na aba
  ativa com a saída final e o código). Cada aba: bolinha do agente, rótulo,
  estado (encerrado em cinza) e **×** (rótulo "Fechar terminal <rótulo>").
- Rótulo da aba: o título quando ele é do usuário (difere da chave do card e
  do id do agente); senão "<agente> · <card>", ou "<agente> · <projeto>", ou
  "<agente> · <pasta>" (último trecho do `dir`).
  A aba ativa tem `aria-selected`; ←/→ trocam de aba quando o foco está na
  faixa.
- Trocar de aba troca só o corpo (terminal, barra, coluna de peças); o painel
  não refaz a animação de entrada. O corpo é remontado por id: a view que sai
  devolve o tamanho do PTY como no fechamento do painel; a que entra ajusta ao
  painel. O rascunho de cada terminal segue no `inputDrafts`.
- O × da aba usa a mesma regra do tile (confirma se vivo). A confirmação
  aparece abaixo da faixa de abas.
- Se o terminal ativo sai de `data` (fechado aqui, em outro lugar ou expirou;
  sair só de `shown` não conta), o painel ativa o vizinho da direita, senão o
  da esquerda, pela ordem da faixa de antes da recarga; sem nenhum, fecha.
- O terminal ativo vira o selecionado da página (alvo do `Ctrl+K`), como hoje.
- O cabeçalho do painel mostra o rótulo do terminal ativo; o rótulo do
  diálogo passa a ser "Terminal <rótulo>".

### Título

- **Novo terminal** ganha o campo **Título** (primeiro campo). Ao escolher um
  card, se o campo está vazio ou ainda com a sugestão anterior, ele recebe o
  título do card. Vazio é aceito: o daemon usa o automático. Até 80
  caracteres.
- O título vai no `title` de `POST /api/terminals` ou do Continuar.
- Tile: o título aparece em negrito antes do agente quando é do usuário
  (difere da chave do card e do id do agente; o automático não se repete).

## Decisões minhas (o usuário pediu abas, fechar = matar e título; estes
detalhes são meus)

- Abas seguem os filtros da grade (abordagem A).
- × no tile e na aba, confirmação só com agente vivo.
- Fechar tira o terminal da lista na hora (daemon, `?remove=1`).
- Título opcional, sugerido pelo card, 80 caracteres.
- O × substitui "Encerrar agente": não há mais como encerrar e manter a saída
  na tela (o agente que sai sozinho continua aparecendo encerrado).

## Para quem implementa

- Go: testes no padrão de `internal/pty` e `internal/api`.
- Web: vitest e Testing Library, no padrão dos arquivos vizinhos;
  `TerminalPanel` separa a casca (fundo, animação, Esc, Tab preso) do corpo
  por terminal.
