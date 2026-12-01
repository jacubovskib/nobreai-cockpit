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

- **Terminais em abas no painel.** O painel de terminais ganha uma faixa de
  abas. O × fecha o terminal depois de pedir confirmação com o nome dele, e
  o Novo terminal já pede o título. (NAC-79)

### Experimental

- **Servidor do time (`nobre-team`).** Um binário novo para o time: login com
  convites e sessões, board, página do card, novo card colando markdown e
  administração de membros e dispositivos. Tem limite de tentativas de login
  por IP (IPv6 agrupado por /64 e /48) e recuperação de conta. (NAC-35)
- **Sincronização com o servidor do time.** `nobre team login`, `link`,
  `unlink`, `status` e `logout`. O `nobred` sobe para o servidor os cards dos
  projetos ligados. Há também a tela Configuração › Time e a chave do time
  nos cards. Ainda falta o teste de ponta a ponta. (NAC-35)

## v0.2.0 — 2026-12-01

### Novidades

- **Terminais em grade.** Os terminais da plataforma ficam lado a lado, com
  abas, e dá para arrastar e redimensionar. O desenho usa WebGL e a saída
  vem agrupada. (NAC-63)
- **Medidores no terminal.** Cada terminal mostra quanto do contexto já foi
  usado, e o topo da tela mostra o uso do plano. O botão **Limpar e
  continuar** pede confirmação e abre um agente novo no mesmo card, a partir
  do "Onde parei", sem sair da grade. (NAC-63)
- **Barra de entrada, prompts salvos e paleta.** O terminal ganha uma barra
  de entrada, `#` chama um prompt salvo e Ctrl+K abre a paleta de comandos.
  (NAC-63)
- **Painel grande e Novo terminal.** Um terminal pode ocupar o painel inteiro,
  a coluna de peças fica ao lado e o botão Novo terminal abre um terminal
  num clique. (NAC-63)
- **Tipos e hierarquia de cards.** Um card pode ser épico, história, tarefa
  ou bug, e pode ficar dentro de outro (`nobre card set --type … --epic …`).
  (NAC-55)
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

Primeira versão publicada com binários prontos para macOS e Linux.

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
- **Saúde da integração**, com aviso às sessões abertas. Também
  `nobre setup --remover` e `make uninstall`. (NAC-6)
