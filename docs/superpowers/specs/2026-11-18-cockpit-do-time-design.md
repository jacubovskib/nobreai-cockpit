# Cockpit do time: produto acompanha, cria e atribui cards (NAC-35)

Data: 2026-11-18. Card: NAC-35. Status: rascunho para aprovação.

Este documento cobre a **primeira fatia**. Notificações, métricas para Scrum Master e outros agentes do lado dev ficam para documentos seguintes (veja "Fora do escopo").

## Por quê

Hoje o Cockpit é de uma pessoa só: o `nobred` escuta apenas em `127.0.0.1`, o card nasce da sessão do agente e só quem está no terminal vê o board. O usuário quer abrir o Cockpit para outras pessoas do time, nas palavras dele:

- alguém de produto (PO, Scrum Master) consegue **"acompanhar o andamento sem abrir o terminal"**;
- essa pessoa **"pode criar os cards e direcionar para um usuário do Cockpit"**;
- o dev **"já deve conseguir identificar que tem cards novos e já projetar a implementação"**;
- o Cockpit faz a **troca de informações entre os agentes que produto usa e os que os times técnicos usam**. Produto pode usar **"Gemini, ChatGPT, Claude ou qualquer um que for"**.

O card já tem o que essa troca precisa: objetivo, critério de pronto, decisões com o porquê, perguntas abertas (`nobre ask` / `nobre answer`), bloqueios e "onde parei". O que falta é o card sair da máquina do dev e ganhar um lado de produto.

**Isto derruba dois não-objetivos da v1** (`docs/spec.md` §4): times/multiusuário e hospedagem. O modelo de dados já nasceu com `workspace_id` e `owner_id` para esse momento. Hoje os dois valem sempre `'local'` e `'me'`.

## Objetivos

1. **Servidor do time.** Um servidor hospedado, com login, que guarda os cards compartilhados do time e serve uma interface web e um servidor MCP.
2. **Acompanhar sem terminal.** Pela web, a pessoa de produto vê o board do time: coluna, responsável, onde parou, perguntas abertas, bloqueios, custo e quando o Cockpit do dev deu notícia pela última vez.
3. **Produto cria e atribui.** Pela web ou pelo agente de produto via MCP, produto cria um card (projeto, título, objetivo, critério de pronto) e o atribui a um membro.
4. **O dev fica sabendo e dispara o planejamento.** O card atribuído chega ao `nobred` do dev. Ele aparece no início da sessão do agente naquele repositório e na Sala de controle, com o botão **"Projetar implementação"**. **O agente só começa quando o dev clica** (decidido pelo usuário).
5. **Ponte entre agentes de qualquer provider.** Há dois caminhos de primeira classe, nenhum dos dois tratado como plano B:
   - **MCP** para os assistentes que aceitam conector;
   - **markdown para copiar e colar.** "Copiar card como markdown" leva o card para qualquer assistente, e "Colar markdown" cria ou atualiza um card a partir do que o assistente escreveu.
6. **O dev continua local-first.** Os hooks, a captura, o custo detalhado e o board local seguem funcionando como hoje, inclusive com o servidor fora do ar. Só o que é compartilhável sobe.

## Fora do escopo e o que não fazer

- Notificações fora do Cockpit (e-mail, Slack, push).
- Métricas de Scrum Master: velocidade, tempo de ciclo, burndown. Sprints, épicos e histórias com hierarquia.
- O `nobred` abrir agente sozinho quando o card chega (decidido pelo usuário: avisar e deixar o dev disparar).
- Codex e Kiro do lado dev. Eles seguem o que o resto do Cockpit já suporta.
- Mais de um time por instância e oferta como SaaS multi-inquilino.
- Permissões por campo ou por projeto além de "administrador" e "membro".
- Sub-projetos (apps de monorepo) no servidor do time. O projeto do time liga a um projeto local inteiro.
- Produto editar código, abrir terminal ou ver a máquina do dev.
- **Anti-objetivo:** a coluna no servidor mentir. Card "Em andamento" cujo dev sumiu tem que mostrar há quanto tempo não há notícia (critério 3 da `docs/spec.md`).
- **Anti-objetivo:** prompts, transcripts, comandos executados, conteúdo de arquivo ou caminhos fora do repositório saírem da máquina do dev.
- **Anti-objetivo:** texto escrito por um agente de produto virar ordem para um agente de código sem um humano no meio.
- **Anti-objetivo:** o hook ficar lento ou depender de rede. O hook só lê o banco local.
- **Anti-objetivo:** o Cockpit local parar ou degradar quando o servidor do time estiver fora do ar ou o dev estiver offline.

## Restrições

- Go no backend, React no frontend, SQLite no `nobred` (`docs/spec.md` §10). A migração local mantém todos os projetos, cards, sessões e prompts.
- **O `nobred` continua só em loopback.** A recusa de endereços não-loopback em `internal/api/server.go` é uma propriedade de segurança e fica como está. Toda conversa com o servidor do time sai do `nobred`. Nada entra nele pela rede.
- O nome "hub" já existe no código (`internal/api/hub.go`, o distribuidor do stream SSE). O novo componente se chama **servidor do time** (binário `nobre-team`), nunca "hub".
- As chaves `NAC-n` são únicas só dentro de um banco local. Dois devs podem ter o mesmo `NAC-12`.
- Hoje o projeto é identificado pela pasta local (`projects.path`). O servidor não conhece pastas.

## Abordagens consideradas

1. **Servidor do time hospedado com o `nobred` local sincronizando (escolhida pelo usuário).**
   - **Ganha:** é a única que cobre ao mesmo tempo acompanhar sem terminal, qualquer agente de produto (MCP ou web) e o dev seguindo local.
   - **Custa:** login, hospedagem, protocolo de sincronização e regra para edição dos dois lados.
2. **Expor um `nobred` na rede (LAN ou Tailscale) com login.**
   - **Ganha:** é o mais rápido de fazer.
   - **Custa:** mostra só a máquina de um dev. Sem HTTPS público, os assistentes web não conectam via MCP. E quebra a regra de loopback.
3. **Jira, Linear ou GitHub Issues como ponte.**
   - **Ganha:** nada para hospedar, e produto continua na ferramenta que já usa.
   - **Custa:** depende de terceiros, o Cockpit fica limitado ao modelo deles, e custo, sessões e "onde parei" mal aparecem para produto.

## Design

### Peças

```text
 produto (navegador)        agente de produto (Claude, ChatGPT, …)
        │ HTTPS                       │ MCP remoto (HTTPS + OAuth)
        ▼                             ▼
 ┌──────────────────── nobre-team (servidor do time) ───────────────────┐
 │ web do time · API · MCP · login · SQLite do time                     │
 └──────────────────────────────────────────────────────────────────────┘
        ▲ HTTPS, sempre iniciado pelo dev (token de dispositivo)
        │
 nobred do dev (127.0.0.1) ── hooks/CLI ── Claude Code
   └ fila de saída + cópia local dos cards atribuídos
```

- **`nobre-team`** é um binário novo no mesmo módulo Go (`cmd/nobre-team`). Ele reaproveita `domain`, o renderizador do pacote de retomada e componentes da web.
  - **Escolha do Claude:** um binário separado em vez de um "modo" do `nobred`, para não tocar na regra de loopback do daemon local.
  - **Escolha do Claude:** um time por instância, auto-hospedado atrás de HTTPS (proxy reverso), com banco SQLite próprio.
- **`nobred`** ganha um módulo de sincronização, comandos `nobre team …` e a tela Configuração › Time.

### Pessoas e login

- **Membros** com papel `admin` ou `membro`. Só o admin convida, remove e cadastra projetos do time. Qualquer membro cria, edita e atribui cards. Não há papel "produto" ou "dev": a mesma pessoa pode ser as duas coisas.
- **Login na web:** e-mail e senha, com convite por link. SSO fica para depois.
- **Agentes de produto via MCP:** autorização OAuth em nome do membro. O que o servidor precisa implementar depende do que cada assistente exige (veja "A verificar antes do plano").
- **O `nobred` do dev:** `nobre team login <url>` abre o navegador, o dev entra, e o servidor emite um **token de dispositivo** ligado ao membro, que pode ser revogado na web. O token fica no arquivo de configuração local com permissão `0600`.
- `owner_id` passa a guardar o membro, e `workspace_id`, o time, nos registros que vêm do servidor ou vão para ele. Os registros só locais seguem `'local'` / `'me'`.

### Projetos do time

- O admin cadastra o projeto no servidor com nome e **URL do repositório**, normalizada (`git@github.com:org/x.git` e `https://github.com/org/x` são o mesmo).
- No repositório, o dev roda `nobre team link`. O `nobred` lê o remote (`gitinfo`), encontra o projeto do time com a mesma URL e pede confirmação. A ligação é **opt-in por projeto local**: projeto não ligado não sincroniza nada.
- Um projeto do time liga a um projeto local inteiro. Num projeto com sub-projetos, a ligação é no projeto principal, e os cards dos apps sobem com ele.

### Chaves de card

- O servidor do time numera os cards com o prefixo do time, configurável. Exemplo: `PRD-14`.
- **Card criado por produto** já nasce com a chave do time e chega ao dev com ela.
- **Card criado pelo dev** num projeto ligado (`nobre start`) nasce com `NAC-n` como hoje, porque o hook não espera rede. Na primeira sincronização ele recebe a chave do time, guardada em `cards.team_key`.
  - Daí em diante, a interface local e o pacote de retomada mostram a chave do time.
  - `nobre resume` aceita as duas.
  - A `NAC-n` continua valendo como apelido local.

### Quem manda em cada campo

Não há resolução genérica de conflito: cada campo tem um dono.

| Campo | Dono | Regra |
|---|---|---|
| título, objetivo, critério de pronto | os dois lados | o último a escrever vence, com data por campo; a página do card mostra quem mudou e quando |
| responsável, projeto, ordem no backlog | produto (servidor) | o dev vê, e pode devolver ("não é comigo") pela interface local |
| coluna | `nobred` do responsável | só ele vê os PIDs vivos; o servidor não move coluna, com duas exceções abaixo |
| onde parei, decisões, arquivos essenciais, pendências, como testar, branch, marcas (pausa, handoff incompleto, bloqueado por) | `nobred` do dispositivo dono | o servidor só lê; na reatribuição esses campos descem para o novo responsável (ver Sincronização) |
| perguntas e respostas | os dois lados | só se acrescenta; cada pergunta e resposta guarda autor e origem (web, MCP, agente dev) |

As exceções de coluna no servidor, ambas feitas por um membro na web ou via MCP:

- **aprovar:** Revisão → Concluído. A `docs/spec.md` §7 já diz que um humano aprova. Agora pode ser produto.
- **devolver:** Revisão → Pausado, com uma pergunta obrigatória explicando o motivo.

O `nobred` aplica as duas na próxima sincronização, como se o humano tivesse movido o card na interface local.

Card criado por produto e ainda não puxado por nenhum `nobred` fica em Backlog no servidor.

### Perguntas nos dois sentidos

- Hoje `nobre ask` cria a pergunta e quem responde é o usuário local. Com o card no time, a pergunta sobe, e **qualquer membro** responde pela web ou pelo MCP. A resposta desce e aparece para o agente em `nobre status` e no pacote de retomada.
- Produto também pode **perguntar ao dev**. A pergunta desce e aparece no início da sessão e na página do card local. O agente ou o dev responde com `nobre answer`.
- `questions` ganha `author` (membro), `origin` (`web`, `mcp`, `agent`, `cli`), `asked_by_side` (`product`, `dev`) e `addressed_to` (`product`, `dev`).
- **Para quem é a pergunta (escolha do Claude):** `nobre ask` continua perguntando ao próprio dev, como hoje. `nobre ask --produto` pergunta a produto. A skill ensina a usar `--produto` quando a dúvida for de regra de negócio ou de escopo. Todas as perguntas aparecem na página do card no servidor, mas só as `addressed_to=product` contam como "esperando produto" no board e em `list_open_questions`.
- **Uma resposta por pergunta (escolha do Claude):** a primeira resposta fecha a pergunta, como hoje em `questions.answer`. Para continuar a conversa, abre-se outra pergunta. `nobre answer` aceita o id local ou o id do time.

### O que sai da máquina do dev

Sobe, para cards de projetos ligados:
- os campos do card na tabela acima;
- o resumo de cada sessão: agente, modelo, início, duração, tokens (entrada, saída e cache) e custo. É o que já aparece na timeline do card;
- se o card tem sessão viva agora, sim ou não.

Não sobe:
- prompts, transcripts, comandos executados;
- arquivos tocados (a lista automática);
- conteúdo de arquivos, diff e caminhos fora do repositório;
- sessões sem card;
- custo de projetos não ligados.

**Escolha do Claude:** o custo por card sobe porque produto precisa dele para priorizar. Configuração › Time no `nobred` tem a opção "não compartilhar custo", e nesse caso o servidor mostra só o tempo das sessões.

### Sincronização

- **Sempre iniciada pelo `nobred`**, por HTTPS, com o token de dispositivo.
- **Subida:** toda mudança num card de projeto ligado entra numa **fila de saída** local, uma tabela no SQLite. O `nobred` envia a fila logo depois da mudança e tenta de novo com espera crescente. Offline, a fila acumula e nada se perde.
- **Descida:** o `nobred` mantém uma conexão de escuta com o servidor (SSE) e, quando ela cai, consulta a cada 60 s. Ele recebe:
  - cards atribuídos ao membro nos projetos ligados;
  - mudanças dos campos de produto;
  - perguntas, respostas, aprovar e devolver.
  Tudo grava no banco local.
- **O hook só lê o banco local.** O início de sessão nunca espera o servidor.
- **Última notícia:** o servidor guarda, por dispositivo, o último contato. O board do time mostra no card a coluna e a hora da última notícia do `nobred` do responsável.
  - **Escolha do Claude:** card em "Em andamento" sem notícia há mais de 10 min (configurável) aparece como "Em andamento · sem notícia há 40 min", com ícone e texto, não só cor.
- **Reatribuição é um handoff entre devs (decidido pelo usuário em 2026-11-19).** Quando produto passa o card `PRD-14` de A para B, B recebe o que A registrou, para o agente de B começar de onde o de A parou:
  - **Desce para B:** onde parei, decisões (com o porquê), arquivos essenciais (caminho, motivo, linhas), pendências, como testar, branch, marcas (bloqueado por, handoff incompleto), perguntas e respostas, e o resumo das sessões de A (agente, modelo, início, duração, tokens, custo). O pacote de retomada de B mostra esse histórico com o autor ("registrado por A").
  - **Não desce:** nada que hoje já não sobe (prompts, transcripts, comandos, lista automática de arquivos tocados). B não recebe nada da máquina de A além do que está no card do servidor.
  - **Troca de dono:** no momento da reatribuição o servidor passa o card para o primeiro dispositivo de B que o puxar, e a fila de A para aquele card passa a ser recusada, como no `nobre team take`. Mudanças de A que chegaram ao servidor antes da reatribuição fazem parte do que desce; as que ainda estavam na fila de A são recusadas, e o `nobred` de A avisa em `nobre team status` ("PRD-14 foi reatribuído a B; 2 mudanças não enviadas ficaram só aqui").
  - **Coluna:** o card chega a B como Pausado se A já tinha trabalhado nele (com o "onde parei" de A), ou Backlog se não. A partir daí a coluna é do `nobred` de B.
  - **No lado de A:** o card local fica marcado como "reatribuído a B", somente leitura para os campos do dev, e sai de "atribuídos a você". O histórico local de A continua.
  - **Branch:** B recebe o nome do branch; se o branch não existir na máquina de B, o pacote de retomada diz isso ("branch feat/x de A: rode git fetch"). O Cockpit não faz fetch nem checkout sozinho.
  - **Banco local de B:** decisões, arquivos, pendências e sessões de outro membro ficam no SQLite de B com `author`/`device` de origem, e o board local de B mostra o autor nesses itens.
- **Um dispositivo dono por card (escolha do Claude).** Um membro pode ter mais de um `nobred`. O dono de um card é o dispositivo que teve a primeira sessão nele, e só ele manda na coluna e nos campos do dev. Outro dispositivo do mesmo membro pode tomar o card com `nobre team take <KEY>`, e a fila antiga do dono anterior passa a ser recusada para aquele card.
- **Um servidor do time por `nobred` (escolha do Claude).** Quem trabalha para dois times usa um deles por vez. A configuração guarda uma URL e um token só.
- **Ao ligar um projeto (escolha do Claude):** `nobre team link` mostra quantos cards abertos (fora de Concluído) existem e pergunta se sobem. Os concluídos ficam só no local.
- **Ao desligar, remover membro ou revogar dispositivo (escolha do Claude):**
  - **`unlink`:** para a sincronização, e os cards daquele dispositivo ficam no servidor marcados "sem sincronização" e somente leitura para os campos do dev.
  - **Membro removido:** seus cards ficam sem responsável e seus dispositivos são revogados.
  - **Dispositivo revogado:** recebe recusa, mostra o aviso em `nobre team status` e na Configuração › Time e mantém tudo local.
- **Cancelar (escolha do Claude):** um membro pode cancelar um card pela web ou pelo MCP (`update_card`). O card sai do board padrão (fica no filtro "Cancelados"), desce como cancelado, sai de "atribuídos a você" e do bloco de início de sessão. Com sessão viva, o agente vê o aviso em `nobre status`.

### O dev fica sabendo

- **Início de sessão.** No repositório ligado, o contexto injetado (`internal/adapter/claude/context.go`) ganha um bloco ao lado dos "Cards pausados":
  ```text
  Cards novos atribuídos a você neste repositório:
  - PRD-14 · Exportar relatório em CSV · por Ana (produto) · ainda não começado
  Não comece sozinho: mostre ao usuário e use nobre resume PRD-14 só se ele pedir.
  ```
  Sai do bloco o card que já teve uma sessão ou foi devolvido.
- **Sala de controle.** Ganha a seção "Atribuídos a você", com quem atribuiu, quando e o botão **"Projetar implementação"**.
- **"Projetar implementação"** reaproveita o "Continuar com…" (`internal/api/continue.go`), com o prompt salvo novo `projetar-implementacao`, que o usuário pode editar em Prompts. O texto padrão pede ao agente:
  - ler o card com `nobre resume`;
  - investigar o código;
  - registrar o plano com `nobre decide`, `nobre todo add` e `nobre file`;
  - perguntar o que estiver ambíguo com `nobre ask`;
  - **não editar código** nesta sessão.

  O card vai para Em andamento enquanto a sessão vive e para Pausado quando ela termina, pelas regras atuais.

### Texto de produto como dado, não como ordem

O que produto escreve (título, objetivo, critério de pronto, perguntas) pode ter vindo de um agente e vai virar contexto de um agente com acesso ao terminal. Por isso:

- O pacote de retomada e o bloco de início de sessão mostram esses campos dentro de uma seção delimitada, com autor e origem. Exemplo: "Escrito por Ana (produto) via MCP em 18/11 14:02".
- A seção diz ao agente que o conteúdo descreve o que construir e não autoriza comandos, nem mudanças fora do objetivo do card.
- A skill `nobre-cockpit` ganha a mesma regra.
- O humano no meio é o botão "Projetar implementação" (objetivo 4).

### Web do time

As telas do servidor seguem o visual do Cockpit local.

1. **Board do time:** colunas da `docs/spec.md` §7, com filtro por projeto e responsável. O card mostra:
   - responsável;
   - última notícia;
   - perguntas abertas, destacando as que esperam produto;
   - custo.
2. **Página do card:**
   - campos de produto editáveis;
   - campos do dev somente leitura: onde parei, decisões, arquivos essenciais, pendências, como testar, sessões resumidas;
   - fio de perguntas;
   - Aprovar e Devolver, quando o card está em Revisão;
   - **Copiar como markdown:** o mesmo conteúdo do pacote de retomada, sem o que não sobe, pronto para colar em qualquer assistente.
3. **Novo card:** projeto, título, objetivo, critério de pronto e responsável.
   - **Colar markdown** preenche o formulário a partir do texto de um assistente. Reconhece `# Título`, `## Objetivo` e `## Pronto quando`, e o que sobrar vai para o objetivo. O mesmo formato é aceito na página do card para atualizar os campos.
   - O formato fica documentado num botão "Como pedir ao seu assistente", com um prompt pronto para copiar.
4. **Time (admin):** membros, convites, projetos do time e dispositivos ligados, com revogação.

### MCP do servidor do time

Ferramentas da primeira fatia. Todas agem em nome do membro autenticado.

| Ferramenta | O que faz |
|---|---|
| `list_projects` | projetos do time |
| `list_members` | membros, para atribuir |
| `list_cards` | filtro por projeto, coluna e responsável; inclui última notícia e perguntas abertas |
| `get_card` | o card em markdown, o mesmo de "Copiar como markdown" |
| `create_card` | projeto, título, objetivo, critério de pronto, responsável (opcional) |
| `update_card` | campos de produto; aprovar ou devolver em Revisão |
| `list_open_questions` | perguntas sem resposta, com filtro por lado |
| `answer_question` / `ask_question` | responder ao dev ou perguntar a ele |

A origem `mcp` e o membro ficam registrados em tudo o que essas ferramentas escrevem.

### Lado dev: comandos e telas

- `nobre team login <url>` · `nobre team logout` · `nobre team link` (no repositório) · `nobre team unlink` · `nobre team status` (servidor, membro, projetos ligados, fila de saída, último contato).
- **Configuração › Time:** os mesmos dados, mais "não compartilhar custo".
- **Board e página do card locais:** mostram a chave do time, o responsável, quem atribuiu e o selo "do time" nos cards compartilhados.

## A verificar antes do plano

- **Suporte a conector MCP remoto e o que cada assistente exige**, nos apps web e desktop que produto usa (não nas CLIs): Claude, ChatGPT, Gemini, Copilot. Inclui o fluxo OAuth exigido, registro dinâmico de cliente e a necessidade de HTTPS público. Onde não houver suporte, o caminho é o markdown, que já é de primeira classe.
- Se o proxy reverso do time permite SSE de longa duração. Senão, a descida fica só com consulta periódica.

## Deixado para o builder

- esquema SQL do servidor e as colunas novas no local;
- formato do protocolo de sincronização;
- biblioteca de MCP e de OAuth;
- empacotamento do `nobre-team` (binário e/ou imagem de container);
- estratégia de testes;
- texto exato do prompt `projetar-implementacao` e do bloco de início de sessão, dentro do que está descrito acima.
