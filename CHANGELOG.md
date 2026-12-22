# Notas de versão

O que muda em cada versão do NobreAI OS (Cockpit), da mais nova para a mais
antiga. Quando uma tag `v*` é publicada, o CI copia a seção da versão para a
página da release no GitHub (`scripts/release-notes.sh`).

Como escrever:

- Durante o trabalho, anote em **Ainda não lançado**, no grupo certo.
- Escreva para quem usa: o que a pessoa ganha ou precisa fazer, não o commit.
  Uma linha por item, com a chave do card no fim (`(NAC-12)`).
- Grupos, nesta ordem, só os que tiverem itens: **Novidades**, **Melhorias**,
  **Correções**, **Atenção ao atualizar** (passos manuais, migração, algo que
  muda de comportamento) e **Experimental** (entra na versão, mas ainda não
  está pronto para uso diário).
- Ao lançar, troque `## Ainda não lançado` por `## v0.X.Y — AAAA-MM-DD`, abra
  um novo `## Ainda não lançado` vazio acima e só então crie a tag.

## Ainda não lançado

### Novidades

- **Cor do espaço nas abas do terminal e indicadores de estado.** Cada espaço
  agora tem cor configurável (paleta + cor personalizada em Configuração ›
  Espaços e projetos, com fallback automático) exibida como destaque colorido nas
  abas do painel, nos tiles da grade e na lista do Modo Foco. Cada terminal exibe
  também o estado de atividade em tempo real — **Aguardando resposta** (destaque
  âmbar pulsante ao detectar prompt interativo/permissão ou pergunta aberta no
  card), **Trabalhando** (turno aberto ou saída ativa), **Terminou** (aviso verde
  até ser visualizado) e **Idle** — com barra de resumo clicável no topo de
  Terminais para saltar direto ao terminal que pede atenção. (NAC-203)
- **Onboarding guiado e cadastro unificado de Espaços e projetos.** O termo
  "Empresa" foi substituído por **Espaço** em toda a interface, filtros (`?espaco=`,
  com compatibilidade para `?empresa=`) e mensagens de erro. Agora há um
  assistente de **Primeiros passos** em 3 etapas (conectar agentes encontrados em
  um clique, escolher pastas de projetos e organizar espaços/contas) acessível no
  Overview e em Configuração › Primeiros passos. Em **Configuração › Espaços e
  projetos**, tudo fica em um único lugar com CRUD completo: criar, editar e
  remover espaços (escolhendo mover ou desvincular os projetos), vincular e
  ordenar contas do Claude ali mesmo, e editar ou remover projetos e sub-projetos
  preservando sessões e histórico de custos. (NAC-195)
- **Codex CLI.** Quarto agente suportado (uma conta): ganchos, regra para o
  `nobre` rodar fora da área restrita, gasto estimado, medidor do plano e troca
  de agente. Depois do `nobre setup`, aprove os ganchos com `/hooks` no Codex.
  (NAC-200)
- **Trocar o agente de um terminal (Claude ↔ Antigravity ↔ Kiro) mantendo o contexto.**
  O seletor no cabeçalho do terminal da plataforma agora lista também os outros
  agentes instalados e permitidos pela empresa do projeto (além das contas do
  Claude), inclusive em empresas com uma única conta do Claude ou projetos com
  ligação própria. Ao mudar de agente, o Cockpit espera o fim do turno (ou Esc),
  atualiza o card e reabre no mesmo diretório e na mesma vaga da grade levando o
  pacote de retomada e as últimas trocas do transcript anterior. (NAC-193)
- **Trocar a conta de um terminal levando a conversa.** Em projetos cuja
  empresa tem mais de uma conta do Claude, o cabeçalho do terminal (grade,
  painel e modo foco) agora traz um seletor para mudar de conta à mão, com ou
  sem card, respeitando o fim do turno (e Esc). A conta nova continua a mesma
  conversa (`--resume`) com histórico tratado (corte na última compactação e
  omissão de saídas antigas > 2 KB), sem duplicar custo nem medição de contexto,
  e a memória do projeto passa a ser compartilhada entre as contas que
  participaram da troca. A troca automática no limite passa a usar o mesmo
  mecanismo, com reserva caso a retomada falhe. (NAC-191)
- **Primeiro admin pela web, com token de boot.** Num servidor do time sem
  nenhum admin, o `nobre-team serve` imprime no log o endereço `/setup` e um
  token de uso único (vale 30 min, só aparece no log). Abra o endereço, informe
  o token, nome, e-mail e senha e o admin nasce já logado. Com um admin ativo,
  `/api/setup/*` responde 404 e a tela `/setup` avisa que a configuração já foi
  concluída. (NAC-152)
- **Convites pela web.** Na página **Time** (`/time`) o admin cria, lista os pendentes
  (e-mail, papel, validade) e revoga convites sem usar a linha de comando; um
  convite revogado deixa de poder ser aceito. (NAC-152)
- **Importar o quadro do Trello.** Ligue um projeto a um quadro em
  Configuração › Trello, ajuste o de:para de listas para colunas e de membros
  para responsáveis, pré-visualize e importe os cartões abertos como cards
  (também há `nobre trello status` e `nobre trello map`). Só lê o Trello: nada
  é enviado ainda. Limites desta primeira fatia: desconectar e religar o mesmo
  quadro e importar de novo pode duplicar cards, um card excluído aqui volta na
  próxima importação, e uma conta do Trello usada por um quadro só pode ser
  excluída depois de desconectá-lo. (NAC-170)
- **Nobre Teams: a web do servidor do time de cara nova.** Tema escuro e
  claro, com a troca no topo (a escolha fica guardada no navegador). A barra
  lateral agrupa as telas em Produto (Pulse do time, Sprint ativo, Backlog,
  Assistente), Engenharia (Board dos agentes) e Gestão (Time). O topo ganha a
  busca rápida de telas e cards (`Ctrl+K` / `⌘K`), a caixa de entrada num
  painel que abre pelo sino e o botão "Nova história". A página inicial nova,
  **Pulse do time** (`/pulse`), junta os indicadores do sprint, a fila de
  decisão de produto (com a resposta ao agente e ao dev ali mesmo), os agentes
  ao vivo, os épicos e o que pede atenção. No Sprint ativo há filtros por
  responsável, por épico e "Só com pergunta para produto", a visão em quadro
  ou lista, e a história abre numa gaveta lateral, com "Tela cheia" para a
  página dela. O Backlog ganha busca, resumo e painel de refinamento; o
  Assistente, as abas "Rascunho" e "Retorno dos agentes"; o Board dos agentes,
  filtros por agente e "Só ao vivo"; o Time, as abas Geral, Membros e convites,
  Projetos e Dispositivos; a Nova história, as abas "Formulário" e "Colar
  Markdown". As telas de entrada (login, convite, primeiro acesso e
  redefinição de senha) seguem o mesmo visual. (NAC-202)

### Correções

- **A aprovação do produto não é mais desfeita por um movimento que o dev fez sem saber dela.** Se você tirou o card de revisão antes de o Cockpit receber a aprovação (ou a devolução), o card adota a coluna que o produto deixou; mover o card depois disso vale como reabertura. (NAC-89)
- **Card concluído quando o projeto foi ligado ao time passa a subir ao ser reaberto.** Antes ele ficava fora da sincronização para sempre. Cards reabertos antes desta versão continuam de fora. (NAC-89)
- O selo de estado dos terminais (`Aguardando`, `Trabalhando`, `Terminou`,
  `Idle`) não alterna mais com o terminal parado: ele segue o que o agente
  informa, não a saída da tela. `Terminou` some ao abrir o terminal e não
  volta ao recarregar a página, e um Esc que interrompe o agente limpa o
  estado do terminal em vez de deixá-lo em `Trabalhando`. (NAC-215)
- O terminal selecionado ganhou um contorno claro próprio na grade, nas abas
  do painel e na lista do modo foco: antes ele só mudava a cor da borda, que
  sumia quando o terminal estava `Aguardando` ou `Terminou`. (NAC-215)

### Atenção ao atualizar

- **A correção da aprovação só vale com o Cockpit e o servidor do time atualizados.** O `make update` não reinicia o `nobre-team`: reinicie o serviço dele também. Com um dos dois na versão anterior, vale a regra antiga. (NAC-89)
- Na web do servidor do time, a página inicial passa a ser o Pulse do time
  (`/pulse`), com ou sem sprint ativo; antes era o Sprint ativo (`/sprint`) ou
  o board dos agentes. Os retornos de triagem dos agentes deixam de aparecer
  como avisos empilhados no topo: entram na contagem do sino e na aba "Retorno
  dos agentes" do Assistente. "Nova história" saiu da barra lateral e foi para
  o topo. Os endereços das telas e a API não mudaram. (NAC-202)
- O banco do servidor do time passa por uma migração automática (006) no
  primeiro `serve`: a senha do membro vira opcional e nasce a tabela de
  identidades de login (`user_identities`), base para entrar por outros
  provedores nas próximas fatias. Membros, senhas, sessões e dispositivos
  atuais continuam valendo. Faça uma cópia do `team.db` antes de atualizar, se
  quiser poder voltar atrás. (NAC-152)

## v0.5.0 — 2026-12-08

### Novidades

- **Board para trabalhar com ou sem agente.** Dá para levar um card a Em
  andamento à mão (selo "manual"), criar já com o épico pelo "+ Criar" e pela
  "Nova tarefa", editar título, objetivo, "Pronto quando" e épico no painel
  lateral, arquivar e restaurar (filtro "Arquivados" em Cards) e excluir o card
  criado por engano. (NAC-168)
- **Tela de Contas.** Uma tela só na Configuração, por conta: uso das
  janelas do Claude, atribuição a empresas ou projetos e o limite de troca.
  Contas do GitHub e do Trello podem ser cadastradas e conferidas, com o
  token no chaveiro do sistema; as integrações vêm depois. (NAC-166)
- **Empresas.** Agrupe projetos por empresa, escolha os agentes permitidos em
  cada uma, filtre as telas por empresa e acompanhe os limites do plano por
  conta e por agente. (NAC-104)
- **Windows nativo e WSL2.** Instalação por `install.ps1`, terminais, hooks e
  o `nobred` como tarefa agendada. Testado na CI, ainda não numa máquina
  Windows de uso diário. (NAC-161)
- **Antigravity CLI.** Terceiro agente suportado, com hooks, ingestão de
  sessões e custo na interface.
- **Terminais.** Abrir terminal novo de dentro da visão aberta, mandar
  prompts, anexar imagens e arquivos, recolher a barra lateral e ver dois
  lado a lado. (NAC-160)
- **Board, worktrees e prompts.** Painel lateral do card, filtros e raias no
  Board, criação e diff de worktrees, remoção em lote e histórico de prompts.
  (NAC-146)
- **Troca de conta do Claude no limite.** Com mais de uma conta na empresa, o Cockpit avisa quando a principal chega no limite (padrão 90%, ajustável na Configuração; 0 desliga) e, ao fim do turno, reabre o card na conta reserva, com Cancelar troca. A grade de Terminais passa a mostrar o terminal novo no lugar do antigo; no terminal do sistema, o aviso traz Reabrir na plataforma. A escolha de terminal no Continuar fica lembrada no navegador. (NAC-162)
- **Contas do Claude por projeto (versão mínima).** Você liga pastas de
  projeto a contas do Claude em `~/.config/nobreai-cockpit/contas.map`. O
  Novo terminal, o Continuar e o `nobre run` abrem o Claude com a conta do
  projeto, e `eval "$(nobre shell-init zsh)"` no `~/.zshrc` faz o mesmo no
  seu terminal. Veja "Contas do Claude por projeto" no manual. (NAC-101)
- **Contas do Claude pela tela.** Configuração › Contas: adicione
  uma conta (vazia ou copiando o que marcar de outra), faça o login sem passo
  a mais, escolha a conta de cada projeto e ative o gancho do zsh. (NAC-101)
- **Second Brain** (`/conhecimento`) no lugar de Memórias no menu, abrindo
  em **Pergunte**, com as telas Curadoria, Base, Revisar e Memórias. As
  memórias continuam iguais, na seção própria. (NAC-78)
- **Base marcada do Confluence.** Você marca espaços, páginas (com as filhas)
  e labels, ou cola o link de uma página, para todos os projetos ou para um.
  O que entra pela base ou pelo link já entra Verificado, e a página que
  mudou muito volta para **Revisar** até você aceitar a versão nova. (NAC-78)
- **Agendador da curadoria.** O `nobred` atualiza a curadoria sozinho, de
  hora em hora, só com o que mudou, dentro de limites de volume e sem chamar
  modelo nenhum. Sem rede ou sem login, a curadoria fica como está e
  continua servindo; o pé da página mostra o estado da fonte. (NAC-78)
- **Pergunte.** A pergunta busca na curadoria, e o Claude Code (ou o Kiro)
  responde só com os blocos que o Cockpit mandou, citando cada um. Quando a
  curadoria tem pouco, o Cockpit lê também algumas páginas no Confluence. Os
  blocos citados vão para um pacote: barra do terminal, prompt salvo ou
  cópia. (NAC-78)
- `nobre blocos <termos>` (ou `<id>`, ou `--pagina <id>`) deixa o agente
  consultar a curadoria. O início da sessão só avisa que ela existe e
  quantas páginas tem; nenhum texto entra sem o agente pedir. (NAC-78)
- `nobre conhecimento login | logout | status | atualizar` faz o login no
  Confluence pelo terminal (o token fica em `confluence.json`, 0600) e mostra
  o estado da curadoria. (NAC-78)
- `{{bloco.N}}` nos prompts entra com o texto atual do bloco e o endereço da
  página. Bloco que não está Verificado fica de fora, com o motivo. (NAC-78)

### Atenção ao atualizar

- Depois de atualizar, não volte para um binário anterior: o banco já terá as
  migrações novas (até a 036) e os cards arquivados reapareceriam. (NAC-168)
- A troca de conta do Claude no limite ainda não foi exercitada em uso real.
  (NAC-162)
- O Board deixa de recusar Em andamento sem sessão de agente, e o Overview
  passa a não contar épicos em "Cards em andamento". O Cockpit local roda
  sozinho a migração 036, do arquivamento de cards. (NAC-168)
- O Cockpit local roda sozinho a migração 034, que guarda a lista ordenada
  de contas do Claude de cada empresa (a primeira é a principal). (NAC-162)
- O Continuar não tem mais a opção "Padrão da plataforma" em "Abrir em": a
  escolha entre terminal da plataforma e do sistema fica lembrada no
  navegador e vale mais que a da Configuração. (NAC-162)
- O Cockpit local roda sozinho a migração 027, que cria as tabelas do
  Second Brain. Elas não têm gatilho do time: nada da curadoria vai para o
  servidor do time. (NAC-78)
- **O cliente do Confluence ainda não rodou contra um site real.** Ele foi
  montado pela documentação e testado contra um Confluence simulado. Antes
  de confiar na curadoria, rode `bash scripts/conferir-confluence.sh` com uma
  conta de teste: ele só faz leituras e confere as respostas gravadas.
  (NAC-78)
- As perguntas pelo `claude -p` e pelo Kiro foram conferidas com saídas
  gravadas e uma rodada real do Kiro; o `claude -p` não rodou de verdade de
  ponta a ponta. (NAC-78)

### Experimental

- **Chat de produto** no servidor do time (`/chat`): cria o card de produto,
  avisa o agente de engenharia e mostra o resumo da triagem. O andamento ainda
  não volta sozinho para o card de produto. (NAC-146)

## v0.4.0 — 2026-12-03

### Novidades

- O servidor do time passa a ter tipo, épico, prioridade, pontos e labels nos
  cards: nos cards criados na web você edita, e nos cards do dev eles vêm do
  Cockpit dele. (NAC-88)
- **Sprint ativo no servidor do time.** Uma tela com o resumo do sprint
  (pontos aceitos, em revisão, custo e o que espera produto) e as histórias
  por estado, com filtros. (NAC-53)
- **Página da história.** Trilha, metadados editáveis no lugar, critérios de
  aceite, perguntas, atividade e o esforço dos cards de implementação. (NAC-53)
- **Encerrar sprint.** Cada história não aceita vai para o próximo sprint ou
  volta para o backlog, à sua escolha. (NAC-53)
- **Aceitar, Devolver e Reabrir** na história: devolver pede o motivo, que
  vira pergunta ao dev no card em revisão. (NAC-53)
- Os critérios de aceite são marcados na web, com quem marcou. (NAC-53)
- **Perguntar ao dev** pela web, na página da história e na do card. (NAC-53)
- Produto responde na web às perguntas do agente. A resposta aparece como "a
  caminho do NAC-n" e só chega ao card do dev com a descida. (NAC-53)
- No card avulso de um dev, **Trazer para o backlog** ou **Ligar a uma
  história**. (NAC-53)
- `nobre ask --produto` manda a pergunta para produto, e `nobre plan --risco`
  registra o risco do plano. A pergunta para produto não segura o
  `nobre done` nem conta como "aguardando você". (NAC-53)
- O tempo do agente trabalhando é medido por sessão e aparece no esforço da
  história. (NAC-53)

### Correções

- No servidor do time, membros deixam de ver custo e tokens dos cards dos
  outros: só o dono do card e o admin veem, e a tela mostra "custo visível
  só ao dono e ao admin". (NAC-53)

### Atenção ao atualizar

- No servidor do time, a configuração (e o link "Time") passa a valer pela
  permissão `configurar_time`, que por padrão é só dos administradores, então
  nada muda para quem já usa. O `GET /api/me` ganha o campo `can`, com as
  ações permitidas. (NAC-53)
- No servidor do time, a página inicial abre o Sprint ativo (`/sprint`), ou
  o board dos agentes quando não há sprint ativo. O board dos agentes mudou
  para `/agentes`. (NAC-53)
- O Cockpit local roda sozinho a migração 026, que guarda o destino e as
  horas das perguntas, o risco do plano, a hora da mudança de coluna e o
  tempo ativo da sessão. (NAC-53)
- No servidor do time, o `GET /api/cards` ganha os campos `owner_member_id`,
  `story_key` e `local_key`. (NAC-53)

## v0.3.0 — 2026-12-01

### Novidades

- **Terminais em abas no painel.** O painel aberto ganha uma aba por
  terminal da grade, e clicar numa aba troca o terminal grande. O × encerra
  o agente e tira o terminal da grade e do painel, depois de pedir
  confirmação com o nome dele. O Novo terminal pede um título, que aparece
  na aba, no cabeçalho do painel e no tile. (NAC-79)
- **Notas de versão.** Cada versão passa a ter notas no `CHANGELOG.md`, e a
  página da release no GitHub mostra essas notas. (NAC-84)

### Melhorias

- No painel de terminais, o foco não se perde quando uma aba é fechada ou
  some, a faixa de abas rola só o necessário para mostrar a aba ativa, e
  um erro ao fechar um terminal some depois que o fechamento seguinte dá
  certo. (NAC-81)

### Experimental

- **Servidor do time (`nobre-team`).** Um binário novo para o time, com
  login por convite, board, página do card, novo card colando markdown e
  administração de membros e dispositivos. Ele vem nos pacotes da release e
  o `make install` o instala, mas o `install.sh` não. (NAC-35, NAC-91)
- **Sincronização com o servidor do time.** Os comandos `nobre team login`,
  `link`, `unlink`, `status` e `logout`. O `nobred` envia ao servidor os
  cards dos projetos ligados, guarda o que não conseguiu enviar enquanto o
  servidor está fora e para de enviar quando o dispositivo é revogado. Há
  também a tela Configuração › Time, e os cards mostram a chave do time. O
  fluxo completo foi testado de ponta a ponta. (NAC-35, NAC-87)
- **Proteção do servidor do time.** Limite de tentativas de login por IP
  (no IPv6, por /64 e /48) e um limite geral para todas as origens. Quando
  esse limite geral se esgota, só entra quem já entrou daquele IP, e o
  `nobre-team reset-password` libera quem ficou de fora. O `serve` avisa
  quando roda atrás de um proxy sem `--trusted-proxy`. (NAC-35, NAC-91)
- **Web do time.** O link de convite pode ser dispensado, e o admin não
  consegue remover a si mesmo. Um erro antigo não reaparece quando um
  formulário é reaberto. (NAC-88)

## v0.2.0 — 2026-11-30

### Novidades

- **Terminais em grade.** A tela Terminais deixa de ser uma tabela e vira
  uma grade de 1 a 3 colunas. Tem abas por projeto, chips por subprojeto e
  os modos Simples e Detalhado, e dá para arrastar e redimensionar cada
  terminal. O desenho usa WebGL, para seguir leve com vários agentes
  escrevendo ao mesmo tempo. (NAC-63)
- **Medidores no terminal.** Cada terminal mostra quanto do contexto já foi
  usado, e o topo da tela mostra o uso do plano. O botão **Limpar e
  continuar** pede confirmação e abre um agente novo no mesmo card, a partir
  do "Onde parei", sem sair da grade. (NAC-63)
- **Barra de entrada, prompts salvos e paleta.** O terminal ganha uma barra
  de entrada, `#` chama um prompt salvo e Ctrl+K abre a paleta de comandos.
  (NAC-63)
- **Painel do terminal e Novo terminal.** Qualquer terminal da grade abre
  num painel que sobe de baixo, com o terminal grande e a coluna de peças ao
  lado. O botão Novo terminal cria um terminal pela própria página, com ou
  sem card. (NAC-63)
- **Tipos e hierarquia de cards.** Um card pode ser épico, história, tarefa
  ou bug, e as filhas de um épico podem estar em projetos diferentes. A
  coluna do épico é calculada pelas filhas, e ele mostra o progresso e o
  custo somado. O card ganha prioridade, labels e story points, e o board
  ganha filtros por épico, por tipo e "Esperando você". O agente classifica
  com `nobre card set --type … --epic …`. (NAC-55)
- **Nome NobreAI OS e board enxuto.** O nome aparece na barra lateral e no
  título da aba. O board ganha uma faixa com o que espera por você, uma ação
  por coluna, busca, e o mover de coluna vai para o menu ⋯. (NAC-61)

### Melhorias

- **Card no projeto certo dentro de um grupo.** `nobre start` e
  `nobre card add` criam o card no projeto da pasta onde o comando rodou e
  dizem qual é o projeto. Um repositório dentro de um grupo é ligado ao
  grupo automaticamente. (NAC-62)
- `nobre project add` de um grupo liga os repositórios dele. (NAC-62)

### Correções

- Um repositório com nome repetido dentro do grupo entra com um nome
  distinto. Antes, ele era recusado ou sumia da saída. (NAC-62)
- Fechar as opções de mover devolve o foco ao botão ⋯. (NAC-61)

## v0.1.0 — 2026-11-25

Primeira versão publicada com binários prontos para macOS e Linux. Este
resumo foi montado depois, a partir do histórico, e lista o principal.

### Novidades

- **Instalação de um comando.** O `install.sh` baixa a release, confere o
  `checksums.txt`, instala `nobre` e `nobred` e roda o setup. (NAC-52)
- **Roda no macOS**, além do Linux. (NAC-48)
- **Board de cards** que se mantém atualizado a partir das sessões do agente,
  com o **Continuar**, que retoma o trabalho num terminal novo.
- **Terminais na plataforma** e **worktrees**, incluindo excluir um worktree
  que não está em uso. (NAC-2, NAC-3, NAC-10)
- **Visão por projeto.** Seletor, etiquetas, página Projetos, plano dentro do
  card e cronograma. Também sub-projetos (monorepo e grupo de repositórios).
  (NAC-5, NAC-23, NAC-27, NAC-30)
- **Limites do plano** na status line, no painel e em alertas. Também a
  medição de tokens, que mostra o que enche o contexto, e o monitor de
  contexto. (NAC-31, NAC-40, NAC-43)
- **Memórias do agente** guardadas no Cockpit. (NAC-38)
- **Sessão filha**, para dois processos na mesma conversa. (NAC-39)
- **Integrações** com o Kiro e o RTK. (NAC-42, NAC-34)
- **Saúde da integração**, com aviso às sessões abertas. (NAC-6)
- **Configurações em vigor** e motivo da pausa do card. (NAC-4)
- `nobre setup --remover` e `make uninstall` para desinstalar.

### Correções

- O daemon pega o PATH do shell de login na hora de usar, e não só ao
  iniciar. (NAC-16)
- O aviso de plano mostra só as edições do card atual. (NAC-50)
