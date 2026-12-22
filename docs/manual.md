# Manual do NobreAI OS

Como instalar, usar e manter o NobreAI OS e o Cockpit. A apresentação está
no [README](../README.md).

## Sumário

- [Como funciona](#como-funciona)
- [Requisitos](#requisitos)
- [Instalação](#instalação)
- [Primeiros passos](#primeiros-passos)
- [Usando no dia a dia](#usando-no-dia-a-dia)
- [Monorepo e sub-projetos](#monorepo-e-sub-projetos)
- [Contas do Claude por projeto](#contas-do-claude-por-projeto)
  - [Várias contas por espaço e troca no limite](#várias-contas-por-espaço-e-troca-no-limite)
  - [Trocar a conta ou o agente de um terminal](#trocar-a-conta-ou-o-agente-de-um-terminal)
- [Codex](#codex)
- [Trello (importar o quadro, fatia 1)](#trello-importar-o-quadro-fatia-1)
- [Second Brain (Confluence)](#second-brain-confluence)
- [Referência do comando `nobre`](#referência-do-comando-nobre)
- [Atualizar](#atualizar)
- [Onde ficam os arquivos](#onde-ficam-os-arquivos)
- [Servidor do time](#servidor-do-time)
- [Desinstalar](#desinstalar)
- [Desenvolvimento](#desenvolvimento)
- [Problemas comuns](#problemas-comuns)

## Como funciona

```mermaid
flowchart LR
    subgraph Claude Code
        S[Sessão do agente]
        H[Hooks]
        K[Skill nobre-cockpit]
    end
    S -- eventos --> H
    H -- nobre hook --> D
    S -- "nobre start / note / done…" --> D
    K -. ensina a usar .-> S
    D[(nobred<br/>127.0.0.1:7420)] --- DB[(SQLite)]
    D --> UI[Interface web]
    D -- "Continuar com o agente" --> S
```

São dois binários:

| Peça | O que faz |
|---|---|
| `nobred` | Daemon local. Guarda tudo num banco SQLite, serve a API HTTP, o stream de eventos e a interface web (embutida no binário). Escuta só em loopback (`127.0.0.1:7420`) e recusa qualquer outro endereço. Roda como serviço de usuário do systemd. |
| `nobre` | CLI. O agente usa para criar e atualizar o card; você usa para administrar (projetos, prompts, setup). Os hooks do Claude Code também chamam o `nobre`. |

O registro acontece por dois caminhos, e um cobre o outro:

1. **Hooks (automático).** O `nobre setup` instala hooks no Claude Code
   (`SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, `Notification` e
   `SessionEnd`). Eles registram a sessão, os prompts, os arquivos editados, os
   comandos e os tokens gastos, mesmo que o agente esqueça de anotar. No início
   de cada sessão o hook injeta no contexto do agente as regras do Cockpit e os
   cards pausados daquele repositório e branch. Os hooks nunca quebram o
   agente: se o daemon estiver fora do ar, eles simplesmente não registram.
2. **Skill (o agente escreve).** A skill `nobre-cockpit` ensina o agente a
   criar o card (`nobre start`) quando começa uma tarefa de várias etapas, a
   atualizar "Onde parei" a cada passo, a registrar decisões, arquivos e
   pendências, e a marcar o card como pronto (`nobre done`) no final.

### O board

As colunas são **Backlog → Em andamento → Pausado → Revisão → Concluído**, e o
card se move sozinho conforme o que acontece de fato:

- uma sessão liga o card a ela → **Em andamento**;
- a sessão termina sem concluir → **Pausado** (pronto para handoff);
- o agente roda `nobre done` → **Revisão**;
- você aprova na interface → **Concluído**.

Você também move cards à mão (arrastando, pelo menu "⋯", pelo painel lateral ou
pela página do card), com ou sem agente. Um card em "Em andamento" sem nenhuma
sessão de agente aberta leva o selo **manual**, com o nome da pessoa se houver.
Quando um agente se liga a ele, passam a valer as regras acima. Um reconciliador
encerra as sessões cujo processo sumiu; enquanto isso não acontece, o card
aparece como "processo encerrado há N min", não como manual. A coluna do épico
segue as filhas: à mão, só dá para concluí-lo com todas concluídas ou reabri-lo.

- **Criar:** o **+ Criar** do Backlog (também em cada raia, com o board
  agrupado) pede título, tipo e épico, e o projeto quando o filtro ou a raia não
  o definem. O épico já vem preenchido pelo filtro ou pela raia de épico. A
  **Nova tarefa** abre o formulário completo: título, projeto, tipo, épico,
  prioridade, pessoa, prazo, objetivo e "Pronto quando".
- **Editar:** clique no card (ou "⋯" → **Editar**) para abrir o painel lateral,
  que altera título, objetivo, "Pronto quando", épico, status, prioridade, tipo,
  pontos, pessoa e prazo.
- **Arquivar:** pelo menu "⋯" ou pela página do card. O card sai do board e das
  listas, mas sessões, custo e decisões ficam. Um épico leva as filhas junto.
  Não dá para arquivar com sessão não encerrada ou terminal aberto. Para
  reencontrar, marque **Arquivados** na página Cards; a página do card tem
  **Restaurar**, que o devolve à coluna em que estava. Restaurar um épico traz
  as filhas arquivadas junto com ele; restaurar uma filha traz também o épico,
  sem as irmãs.
- **Excluir:** também pelo menu "⋯" ou pela página do card. Apaga de vez um
  card criado por engano, só se ele não tem histórico de agente, filhas
  (arquivadas ou não) nem terminal aberto. A chave excluída nunca é reutilizada.

Arquivar e excluir valem só no seu Cockpit: um card já enviado ao servidor do
time continua lá com o último estado enviado.

### Handoff

Há duas formas de continuar um card:

- **Pela interface:** no card, clique em **Continuar**. O daemon abre o Claude
  Code num terminal novo (ou em segundo plano, com a saída na própria
  interface), no worktree do branch do card quando ele existe, com o pacote de
  retomada já no contexto.
- **Pelo terminal:** peça ao agente para retomar `NAC-12`, ou rode
  `nobre resume NAC-12` dentro da sessão. O comando imprime o pacote de
  retomada e liga a sessão ao card.

### Interface web

Abra com `nobre ui` (ou em `http://127.0.0.1:7420`):

| Página | Para quê |
|---|---|
| Sala de controle | Agentes rodando agora, alertas, custo do dia, limites do plano |
| Board | O kanban, com sinais como "bloqueado por NAC-x", "parado" e "aguardando você" |
| Cards | Lista pesquisável; cada card abre como um documento de handoff |
| Projetos | Repositórios cadastrados, com custo e cards por projeto |
| Worktrees | Worktrees ligados a agentes e o consumo de recursos de cada um |
| Terminais | Agentes rodando dentro da plataforma (`nobre run` ou "Continuar" em segundo plano) |
| Prompts | Prompts salvos com variáveis (inclusive `{{bloco.N}}`, um bloco do Second Brain) |
| Second Brain | Perguntas à curadoria do Confluence, Curadoria, Base, Revisar e as Memórias |
| Analytics | Tokens e custo por sessão, card, agente e dia |
| Configuração | Agentes detectados, projetos, preços, moeda, limites e regras de handoff |

<table>
  <tr>
    <td width="50%"><img src="screenshots/card.png" alt="Card NAC-15 como documento de handoff: onde parei, objetivo, decisões, arquivos essenciais e sessões"><br><sub><b>Card como documento de handoff:</b> onde parou, decisões com o porquê, arquivos essenciais, sessões e custo.</sub></td>
    <td width="50%"><img src="screenshots/analytics.png" alt="Analytics com custo por dia, por agente e cards mais caros"><br><sub><b>Analytics:</b> tokens e custo por dia, agente, card e sessão.</sub><br><br><img src="screenshots/cards.png" alt="Lista de cards com projeto, coluna, último agente e custo"><br><sub><b>Cards:</b> todos os cards com coluna, último agente e custo.</sub></td>
  </tr>
</table>

### Design

As telas foram desenhadas no Claude Design, no canvas
[NobreAI Cockpit](https://claude.ai/artifact/VZs84mPU4RS1rWCPQg2K8L) (acesso
restrito). Ele tem três páginas:

- **Beta 1 · PT:** Sala de controle, Board, Card (handoff), Analytics,
  Configuração e Prompts. É a base da interface atual.
- **Beta 2 · EN:** o roadmap, com privacidade, setup guiado, inbox de
  aprovações, sessão ao vivo, projetos, times, cobrança, login e celular. A
  maior parte ainda não está implementada.
- **Brand & site:** propostas de ícone e quatro direções de site.

## Requisitos

### Para instalar a versão pronta

- **macOS** ou **Linux com systemd** (o daemon roda como serviço de usuário:
  LaunchAgent do launchd no macOS, unidade do systemd no Linux).
- **curl**.
- **Claude Code**, **kiro-cli** (3.1 ou mais novo), **Antigravity CLI** (`agy`) ou **Codex CLI** (`codex`), instalado e autenticado.

### Para compilar do código

- **Linux com systemd** ou **macOS**.
- **Go** na versão do `go.mod` (hoje 1.26.5) ou mais nova.
- **Node.js** e **pnpm**, para compilar a interface (testado com Node 24 e
  pnpm 11).
- **git** e **curl**.
- **Claude Code**, **kiro-cli**, **Antigravity CLI** ou **Codex CLI** instalado e autenticado.
- Um terminal gráfico (gnome-terminal, konsole, xfce4-terminal, terminator,
  xterm, alacritty, kitty…) para o botão "Continuar" abrir janelas. No macOS
  ele usa o Terminal.app.

## Instalação

Um comando instala a versão pronta (binários compilados da última release):

```bash
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | sh
```

O script faz, em ordem:

1. descobre o sistema (macOS ou Linux) e a arquitetura (arm64 ou amd64);
2. baixa o pacote da release e o `checksums.txt`;
3. confere o sha256 e para se não bater;
4. instala `nobre` e `nobred` em `~/.local/bin` (o pacote também traz o `nobre-team`, o
   [servidor do time](#servidor-do-time), que o script não instala);
5. acrescenta `~/.local/bin` ao PATH do seu shell de login, se faltar;
6. roda `nobre setup`: hooks, skill e serviço de usuário;
7. se o nobred que responde depois do setup está em outra versão, reinicia o serviço;
8. espera a API responder e mostra `nobre version`.

Variáveis opcionais:

| Variável | Para quê |
|---|---|
| `NOBRE_VERSION` | Versão a instalar (ex.: `v0.1.0`). Padrão: a última release. |
| `NOBRE_BINDIR` | Onde instalar. Padrão: `~/.local/bin`. |
| `NOBRE_SETUP_ARGS` | Opções extras do `nobre setup`, separadas por espaço. Ex.: `--sem-statusline`. Passe de novo a cada atualização: o script roda o setup toda vez. |

```bash
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | NOBRE_VERSION=v0.1.0 sh
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | NOBRE_SETUP_ARGS=--sem-statusline sh
```

Para usar o Kiro ou o Codex, instale o kiro-cli ou o `codex` antes. Se ele não
estiver instalado, o script avisa: instale-o e rode `nobre setup` de novo. No
Codex, depois do setup ainda falta aprovar os ganchos (veja [Codex](#codex)).

### Windows nativo

No PowerShell (Windows 10 1809+ / Windows 11, sem permissão de Administrador):

```powershell
irm https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.ps1 | iex
```

O `install.ps1` baixa o pacote `.zip` da release (`windows/amd64` ou `windows/arm64`), confere o SHA-256, para o `nobred.exe` se estiver rodando, instala em `%LOCALAPPDATA%\nobreai-cockpit\bin`, adiciona a pasta ao `Path` do usuário e executa `nobre.exe setup`.

- **Serviço de usuário:** o `nobre setup` registra a tarefa agendada `\NobreAICockpit\nobred` no Task Scheduler (sessão interativa do usuário, sem UAC), gravando logs em `%LOCALAPPDATA%\nobreai-cockpit\logs\nobred.log`.
- **Gerenciar o daemon:** `nobre daemon status`, `nobre daemon start`, `nobre daemon stop` e `nobre daemon restart`.
- **Banco e configurações:** banco em `%LOCALAPPDATA%\nobreai-cockpit\cockpit.db`; credenciais e mapa de contas em `%APPDATA%\nobreai-cockpit\`.
- **Terminais:** terminais embutidos da interface usam ConPTY nativo; "Continuar" em terminal externo usa Windows Terminal (`wt.exe`), PowerShell (`pwsh.exe`/`powershell.exe`) ou `cmd.exe`.

### WSL2 (Linux dentro do Windows)

Se os seus repositórios e agentes moram no WSL2:

1. Ative o systemd em `/etc/wsl.conf`:
   ```ini
   [boot]
   systemd=true
   ```
   Depois rode `wsl --shutdown` no PowerShell do Windows e reabra o terminal WSL.
2. Instale normalmente com o `install.sh` (ou `make setup`).
3. Acesse `http://127.0.0.1:7420` direto no navegador do Windows (`nobre ui` já abre o navegador do host e o botão "Continuar" abre uma nova aba no Windows Terminal via `wt.exe`).
4. Opcional: rode `loginctl enable-linger` se quiser manter o daemon ativo entre abas WSL.

> **Uso misto (WSL2 + Windows nativo na mesma máquina):** cada ambiente tem kernel, PIDs e caminhos próprios (`/home/...` vs `C:\...`), então o daemon deve rodar onde os agentes rodam. Como o *localhost forwarding* do WSL2 compartilha a porta `127.0.0.1:7420`, quem quiser manter os dois daemons ativos ao mesmo tempo deve definir `NOBRE_ADDR=127.0.0.1:7421` em um deles.

### Compilar do código

```bash
git clone https://github.com/jacubovskib/nobreai-cockpit.git
cd nobreai-cockpit
make check     # confere as dependências
make setup     # compila, instala em ~/.local/bin e configura tudo
```

O `make setup` faz, em ordem:

1. `make build`: compila a interface web (`pnpm`) e os binários `nobre`,
   `nobred` e `nobre-team` (o servidor do time), com a interface embutida.
2. `make install`: copia os três binários para `~/.local/bin`.
3. Roda `~/.local/bin/nobre setup`, que:
   - instala os hooks e a status line no `~/.claude/settings.json`, depois de
     gravar um backup `settings.json.bak-<data>` ao lado. O arquivo é regravado
     com as chaves em ordem alfabética, mas o seu conteúdo é preservado;
   - instala a skill em `~/.claude/skills/nobre-cockpit/SKILL.md`;
   - grava `~/.config/systemd/user/nobred.service` e roda
     `systemctl --user enable --now nobred` (no macOS, grava
     `~/Library/LaunchAgents/io.nobretech.nobred.plist` e o carrega com
     `launchctl bootstrap`);
   - pergunta se o repositório atual deve ser cadastrado como projeto.

O setup roda sempre a partir do binário instalado, nunca do clone: os hooks e
o serviço gravam o caminho absoluto de quem rodou o setup.

Para ver o que mudaria antes de gravar qualquer coisa:

```bash
make setup-dry-run
```

Opções:

```bash
make setup PREFIX=/opt/nobre               # instala em /opt/nobre/bin
make setup SETUP_ARGS=--sem-statusline     # não mexe na status line do Claude Code
```

Para conferir:

```bash
make status    # serviço ativo e API respondendo
nobre ui       # abre a interface
```

Na interface, em **Configuração → Agentes detectados**, o Claude Code deve
aparecer como detectado e com os hooks instalados. Se faltar algo, use
**Instalar o que falta**.

### O PATH do daemon

Vale para as duas formas de instalar. O daemon não guarda o `PATH` do terminal
onde o setup rodou (pelo script ou pelo `make setup`). Toda vez que abre um
agente ("Continuar" ou `nobre run`) ou procura o `claude` ou o `kiro-cli`, ele
pergunta o `PATH` ao seu shell de login (bash ou zsh). Assim, trocar a versão
do Node, de um venv ou do mise não quebra nada, e não é preciso reinstalar. A
unidade do systemd (ou o LaunchAgent, no macOS) guarda o `PATH` do setup só
como reserva, para quando o shell não puder ser consultado (fish, por exemplo).

## Primeiros passos

1. **Cadastre os preços dos modelos.** Em **Configuração → Preços e moeda**,
   adicione o modelo que você usa e preencha entrada, saída e cache (US$ por
   milhão de tokens). Sem preço, o custo aparece como "sem preço", nunca como
   zero.
2. **Cadastre seus repositórios.** Dentro de cada repositório:

   ```bash
   nobre project add
   nobre project list
   ```

   Também dá para cadastrar em **Configuração → Projetos**. Se o agente abrir
   uma sessão num repositório ainda não cadastrado, a skill o cadastra sozinha
   e sugere cards a partir dos branches e planos em andamento.
3. **Trabalhe normalmente.** Abra o agente no repositório (`claude` ou
   `kiro-cli chat --v3`) e peça uma tarefa de várias etapas. O agente cria o
   card, e você acompanha no **Board** sem recarregar a página.

Para conhecer a interface sem dados reais, rode no clone do repositório (veja
[Compilar do código](#compilar-do-código)):

```bash
make demo      # sobe um nobred de demonstração em http://127.0.0.1:7421
```

A demonstração usa um banco separado (`cockpit-demo.db`) e nunca toca no banco
real.

## Usando no dia a dia

Você quase não digita comandos `nobre`: o agente cuida disso. Um ciclo típico:

```text
você:    "Adicione login com Google, com testes"
agente:  nobre start "Login com OAuth" --goal "entrar com Google" --done-when "testes passam"
agente:  nobre branch feat/oauth
agente:  nobre decide "PKCE em vez de segredo no cliente" --why "o app é público"
agente:  nobre file auth/oauth.go --why "fluxo do callback"
agente:  nobre note "callback pronto; falta validar o state"
         ... a sessão acaba: o card vai para Pausado ...
você:    (outra sessão) "retome NAC-7"
agente:  nobre resume NAC-7     → recebe o pacote e continua
agente:  nobre test "go test ./auth/..."
agente:  nobre done             → card vai para Revisão
você:    aprova na interface    → Concluído
```

O `nobre done` é recusado se "Como testar" estiver vazio ou mais antigo que a
última edição de arquivo, ou se houver pergunta sem resposta.

### Ver o agente na plataforma

```bash
nobre run claude
```

Roda o Claude Code no seu terminal e, ao mesmo tempo, na página **Terminais**.
`Ctrl+]` solta o terminal local sem encerrar o agente. Na interface, o terminal
abre em "Somente assistir" até você clicar em **Interagir**.

### Limites de custo

Em **Configuração → Limites de custo**, defina para cada agente um limite diário e um
limite por card, em US$. O aviso aparece no percentual configurado (padrão
80%). Em 100%, com a ação "bloquear", o hook nega as
ferramentas do agente (só os comandos de handoff do `nobre`, como `note`, `status` e `done`, sem nada encadeado, continuam liberados, para ele registrar
o handoff) e move o card para Pausado com o motivo "limite de custo".

## Monorepo e sub-projetos

Um monorepo pode ter um sub-projeto por app. Cadastre a raiz e ligue cada app a ela:

```sh
nobre project add ~/workspace/loja
nobre project add ~/workspace/loja/apps/web --pai ~/workspace/loja   # ou --pai <id>
nobre project pai <projeto> <pai>                        # liga um projeto que já existe (id, pasta, ou nome de grupo)
nobre project pai <projeto> --nenhum                     # desliga
nobre project grupo "Clientes"                           # grupo de repositórios, sem pasta
nobre project scan                                       # sugere os apps
nobre project scan --nao-sugerir apps/old,packages/x      # recusa pastas relativas, separadas por vírgula
```

- A sessão cai no app cuja pasta contém o `cwd`; na raiz, cai no projeto principal.
- O agente põe o card no app certo com `nobre app <nome>` (`nobre app --geral` devolve ao principal). Na página do card, o campo Projeto também troca o app.
- A captura é do projeto principal e vale para os apps. Os filtros e as somas de um monorepo ou grupo juntam os filhos.
- Na Configuração, Projetos: "Novo grupo", "Mover para…", "Desligar do projeto principal" e as sugestões ("Adicionar selecionados", "Não sugerir estes").

Grupo com pasta: uma pasta que não é repositório git (por exemplo `~/workspace/clientes`, com vários repositórios dentro) também pode virar um grupo.

```sh
nobre project add ~/workspace/clientes                   # pasta sem git: cadastra um grupo com pasta e liga a ele os repositórios que achar dentro dela
nobre project add ~/workspace/clientes --sem-filhos      # só o grupo; os repositórios ficam como sugestão
```

- `nobre start` e `nobre card add` criam o card no projeto da pasta onde o comando rodou: o projeto cadastrado mais específico que a contém. Numa sessão aberta na pasta do grupo (ou numa pasta-mãe sem cadastro), rode o comando dentro do repositório filho para o card nascer nele, com o branch de lá. Se a pasta do comando não tem projeto, vale o projeto da sessão.
- Os repositórios do grupo são ligados sem `--pai`: `nobre project add` na pasta do grupo liga os que achar (de novo, acrescenta os novos); `nobre project add <repositório>` dentro do grupo liga só ele; e `nobre start` ou `nobre card add` rodado dentro de um repositório do grupo ainda não cadastrado o liga na hora, a menos que você o tenha recusado em "Não sugerir estes". Fora de um grupo cadastrado, nada é cadastrado sozinho.
- `nobre start` numa sessão sem projeto (aberta numa pasta sem cadastro) liga a sessão ao projeto do card, com a captura dele.
- O grupo com pasta não usa git: não tem branch, worktree nem base. Ele aceita cards (o grupo sem pasta continua recusando) e aparece em Worktrees só como cabeçalho, com os repositórios dos filhos abaixo.
- Na Configuração, "Adicionar projeto" abre o seletor de pasta. Escolha a pasta e o Cockpit varre os sub-projetos (repositório, monorepo ou grupo) e cadastra tudo de uma vez, com os sub-projetos que você marcar. "Varrer de novo" repete a varredura numa pasta já cadastrada.
- Na página do projeto principal, a linha "geral" da tabela "Por app" mostra `(raiz)`: é o que caiu no principal e não em um app.

## Contas do Claude por projeto

Dá para usar mais de uma conta do Claude ao mesmo tempo (por exemplo, a pessoal e a da empresa) e ligar cada projeto a uma delas. Cada conta é uma pasta de configuração do Claude Code (`CLAUDE_CONFIG_DIR`). A conta do `~/.claude` é a padrão e vale para tudo o que não estiver ligado a outra conta.

**Pela tela (Configuração › Contas):** a tela tem o limite de troca no topo, um cartão por conta do Claude (uso de 5 h e semanal, onde a conta está atribuída e as ações), a seção Plataformas e o **+ Adicionar conta**, que pergunta o provider: Claude, GitHub ou Trello.

1. **+ Adicionar conta.** Dê um nome (por exemplo, "empresa") e, se quiser, a pasta (o padrão é `~/.nobre/contas/<nome>`). Na primeira vez, dê também um nome à conta atual do `~/.claude` (por exemplo, "pessoal").
2. **Começar com:** "Vazia" (só o Cockpit integrado) ou "Copiar de" outra conta, marcando o que levar: `CLAUDE.md`, `settings.json` (traz permissões, modelo e env da outra conta; chaves, tokens e `apiKeyHelper` ficam de fora) e cada skill, plugin, agent e command. Login, histórico e memórias nunca são copiados.
3. **Criar conta e fazer login.** O Cockpit cria a pasta, integra hooks, status line e skill e já abre ali mesmo o `claude auth login`. Faça o login no navegador. Quando a conta aparecer como logada (com o e-mail e a organização), o terminal fecha sozinho.
4. **Atribuir…** No cartão da conta, escolha os espaços (a conta entra na lista de contas do espaço, em ordem) e os projetos que usam essa conta. Os sub-projetos herdam a conta do grupo. Você também pode editar as contas do Claude de um espaço direto em **Configuração › Espaços e projetos**.
5. **Gancho do zsh:** "Ativar no zsh" acrescenta ao `~/.zshrc` um bloco marcado (com backup), depois de você confirmar.

**Plataformas (GitHub e Trello).** O **+ Adicionar conta** também cadastra contas do GitHub e do Trello, que podem ser atribuídas a espaços ou projetos como as do Claude. O token é digitado só no formulário e fica na área segura do sistema; ele não aparece na tela depois de salvo, nem em arquivos do Cockpit nem em logs. Sem área segura (no modo demo, por exemplo), o GitHub e o Trello ficam desligados no **+ Adicionar conta**.

**Assistente de configuração (Primeiros passos) e Espaços e projetos.** Em **Configuração › Primeiros passos** (também sugerido no Overview quando ainda não há projetos cadastrados), um assistente em 3 passos configura agentes encontrados em um clique, varre e cadastra pastas de projetos e permite criar espaços. No dia a dia, **Configuração › Espaços e projetos** reúne em um só lugar o CRUD completo de espaços (criar, editar agentes permitidos e contas do Claude, remover movendo ou desvinculando projetos) e de projetos/sub-projetos (adicionar, varrer, renomear, mudar branch base/espaço e remover preservando sessões e histórico de custos).

O Cockpit gera o `~/.config/nobreai-cockpit/contas.map` a partir da tela. Ainda não existem a recusa de prompt na conta errada nem o medidor separado por conta. Até lá, as contas alimentam o mesmo medidor de plano.

**Sem a tela (mapa escrito à mão).** Enquanto nenhuma conta for cadastrada pela tela, o Cockpit não toca no `contas.map`, e você pode prepará-lo à mão:

**1. Prepare a pasta da outra conta** (exemplo com a conta "empresa"):

```sh
mkdir -p -m 700 ~/.nobre/contas/empresa
cp ~/.claude/settings.json ~/.nobre/contas/empresa/   # leva os hooks e a status line do Cockpit
cp -r ~/.claude/skills ~/.nobre/contas/empresa/       # opcional: as skills, os plugins e o CLAUDE.md que quiser
CLAUDE_CONFIG_DIR=~/.nobre/contas/empresa claude auth login --claudeai
CLAUDE_CONFIG_DIR=~/.nobre/contas/empresa claude auth status --text   # confira o e-mail e a organização
```

Não copie `.credentials.json`, `.claude.json` nem `projects/`: são o login, a configuração da máquina e o histórico da outra conta.

**2. Ligue os projetos** em `~/.config/nobreai-cockpit/contas.map` (respeita `XDG_CONFIG_HOME`). Cada linha tem a pasta do projeto, um TAB e a pasta da conta:

```
# pasta do projeto<TAB>pasta da conta (vazio = conta padrão, a do ~/.claude)
~/workspace/empresa	~/.nobre/contas/empresa
~/workspace/empresa/meu-teste
```

Escreva caminhos absolutos limpos (sem `..` nem `//`): o gancho do zsh compara com a pasta atual do jeito que está escrito. A entrada mais funda vence, e o limite é de pasta: `~/workspace/empresa` não pega `~/workspace/empresa-x`. As worktrees em `.worktrees/` ficam dentro da pasta do projeto e seguem a conta dele. No Cockpit, um worktree fora da pasta do projeto também segue a conta do projeto do card. No zsh, só se a pasta dele estiver no mapa.

**3. Ative o gancho no zsh** acrescentando ao `~/.zshrc`:

```sh
eval "$(nobre shell-init zsh)"
```

Em terminais abertos depois disso, entrar numa pasta do mapa troca a conta, e sair dela volta à padrão. Um `CLAUDE_CONFIG_DIR` que você exportou à mão não é apagado ao sair.

**O que segue a conta do projeto:** o Novo terminal, o Continuar (no Cockpit ou no Terminal) e o `nobre run` usam o mapa. A conta do mapa vence um `CLAUDE_CONFIG_DIR` repassado pelo `nobre run`. Fora do mapa, nada muda. O mapa é lido a cada terminal aberto, então não é preciso reiniciar o `nobred` depois de editar.

### Várias contas por espaço e troca no limite

Quando o espaço tem mais de uma conta do Claude (por exemplo, a principal e uma reserva), o Cockpit pode trocar de conta sozinho quando a principal chega perto do limite.

- **Lista ordenada no espaço.** Em Configuração › Contas (pelo botão **Atribuir…**) ou direto em **Configuração › Espaços e projetos** (ao editar o espaço), cada espaço tem a lista de contas do Claude em ordem: a primeira é a principal e as seguintes são as reservas.
- **Limite de troca.** Em Configuração › Contas, "Trocar de conta do Claude ao chegar em N%". O padrão é 90%, e 0 desliga a troca. Vale para a janela de 5 h e para a semanal.
- **Troca desligada.** Com o limite em 0, as sessões ficam na conta principal, e as trocas que ainda esperavam deixam de valer, sem fechar terminal nenhum. Em Configuração › Espaços e projetos e em Limites do plano aparece "Troca automática desligada (limite 0 em Configuração › Contas)" para espaços com mais de uma conta. Quando uma conta desses espaços chega a 100%, o alerta do topo avisa que ela esgotou e que a troca está desligada, com o link Configuração › Contas.
- **Aviso com Cancelar.** Ao chegar no limite, o card e o terminal mostram uma faixa: "Conta X em N% do limite de 5h. Ao fim do turno, o card reabre na conta Y." Dá para apertar **Cancelar troca** enquanto o aviso estiver na tela. Se a conta esgotar de vez, a faixa avisa que está reabrindo e não há o que cancelar.
- **Fim de turno.** A troca espera o agente terminar o turno e registrar o "Onde parei". Nada é cortado no meio.
- **Reabertura no mesmo card levando a conversa.** Na troca automática de um terminal da plataforma, o Cockpit leva a mesma conversa (tratada) e a memória do projeto para a conta reserva, mantendo o card e a grade de Terminais mostrando o terminal novo no lugar do antigo. Se a conversa ainda não existe no disco ou está aberta em duas janelas, ela cai no pacote de retomada (conversa nova).
- **Volta à principal.** Quando a janela da conta principal zera, os próximos terminais (e o **Limpar e continuar**) voltam a abrir na conta ativa do espaço.
- **Projeto com ligação própria fica fixo.** Um projeto ligado a uma conta específica (pela tela ou pelo `contas.map`) não troca: só segue a conta dele.
- **Terminal do sistema.** Uma sessão aberta no terminal do sistema (fora da plataforma) só recebe o aviso, com o botão **Reabrir na plataforma**: ele abre o card na conta reserva num terminal da plataforma **sem** levar a conversa (usa o pacote de retomada, porque a janela do sistema segue viva). O Cockpit não fecha nem reabre janelas do seu sistema.
- **Troca recusada.** Se a troca falha antes de mexer em algo (por exemplo, sem outra conta logada), a sessão segue como estava e a faixa diz "Troca de conta recusada: <motivo>", com **Tentar de novo** e **Dispensar**. No terminal da plataforma, **Tentar de novo** troca já se o agente está parado; com um turno em andamento, a troca volta a esperar o fim do turno, como no primeiro aviso. **Dispensar** esconde o aviso pelo resto da janela da conta: se ela chegar a 100%, a troca é forçada uma vez; quando a janela zera, um novo aviso volta a valer. **Cancelar troca** também vale só pela janela: quando a janela que disparou o aviso zera, a troca recusada ou cancelada some, mesmo que a primeira leitura da janela nova já venha acima do limite. Sem leitura da conta, a troca recusada ou cancelada não some antes disso: ela espera uma leitura abaixo do limite ou o reinício da janela. Se a conta de origem sai do cadastro ou da lista de contas do espaço, a troca que ainda não rodou some. O alerta do topo mostra o mesmo motivo e os mesmos botões, e também **Cancelar troca** (terminal da plataforma) ou **Reabrir na plataforma** (terminal do sistema) enquanto a troca espera. Se uma ação não puder ser feita, o motivo aparece ao lado dos botões.
- **Esc fecha o turno.** No terminal da plataforma, apertar só Esc numa sessão com turno aberto (Claude, Antigravity, Kiro ou Codex, com ou sem card) interrompe o agente, e o Cockpit fecha o turno e dispara a troca manual pendente, se houver. Setas, Alt+tecla e texto colado não contam.
- **Conta à vista.** O cabeçalho do terminal (na grade, no painel e no modo foco) mostra `Conta: <nome>` com a conta do Claude em que ele abriu — ou um seletor para trocar de conta do Claude ou mudar para outro agente permitido pelo espaço (como Antigravity, Kiro ou Codex). Em Configuração › Espaços e projetos e › Contas, a conta em uso de cada espaço leva a etiqueta **ativa**, e em Limites do plano a conta leva **ativa em <espaços>**.

### Trocar a conta ou o agente de um terminal

Num terminal da plataforma (grade, painel ou modo foco), dá para trocar à mão entre as **contas do Claude permitidas pelo espaço** e os **outros agentes instalados e permitidos pelo espaço** (como Antigravity, Kiro e Codex).

- **Onde está o seletor.** No cabeçalho do terminal, o texto `Conta: <nome>` (ou `Trocar agente…` em terminais de outros agentes) vira um seletor agrupando as contas do Claude e os outros agentes disponíveis, com o uso atual de cada um quando houver leitura. Conta sem login aparece desabilitada; conta acima do limite pode ser escolhida, com aviso (e a troca automática não tira o terminal dela até chegar a 100%).
- **Quando o seletor não aparece.** Em terminal do sistema, terminal encerrado, terminal aberto com `nobre run`, ou quando não há outra conta do Claude nem outro agente instalado e permitido pelo espaço. Em projeto com ligação própria a uma conta fixa do Claude, não dá para trocar de conta do Claude, mas dá para alternar com outros agentes permitidos pelo espaço (e voltar para a conta fixa do projeto).
- **Troca entre agentes (Claude ↔ Antigravity ↔ Kiro ↔ Codex).** Como cada agente tem formato próprio de histórico, o Cockpit abre uma conversa nova no agente escolhido (no mesmo diretório e na mesma vaga da grade/painel/foco) levando:
  - O **pacote de retomada do card** (`NOBRE_RESUME`), gravando `"Agente trocado de X para Y."` no card e pedindo `nobre note` antes de encerrar se houve edições no turno aberto (ou gravando "Onde parei" automático se o agente estava parado);
  - As **últimas trocas reais** (mensagens do usuário e respostas do agente, até ~6 KB) extraídas do transcript anterior (`claude`, `agy` ou `kiro`/eventos) como contexto inicial.
  - Funciona também em terminais sem card. A troca automática por limite continua sendo só entre contas do Claude (nunca muda de agente sozinha).
- **Vale só para aquele terminal.** A conta ativa do espaço e o `contas.map` não mudam; o terminal escolhido segue na conta escolhida inclusive depois de reiniciar o `nobred` (`make update`), enquanto novos terminais e o **Limpar e continuar** abrem na conta ativa do espaço. Funciona com a troca automática desligada (limite 0) e também em terminais sem card.
- **Fim de turno e Esc.** Sem turno aberto, a troca começa na hora. Com turno aberto, a faixa avisa que o terminal passa para a conta escolhida ao fim do turno (com **Cancelar troca**); apertar Esc interrompe o turno e inicia a troca pendente. Se houver uma troca automática pendente na sessão, a escolha manual a substitui.
- **O que vai na conversa e o que se perde.** O Cockpit copia o arquivo da conversa (`.jsonl`) e a pasta auxiliar dela para a conta de destino, sem alterar a origem (e guardando uma cópia `.antes-da-troca-*` no destino se a conversa já existiu lá, na ida e volta). Na cópia: tudo anterior à última compactação sai (mantendo o resumo e o segmento preservado), e resultados antigos de ferramenta maiores que 2 KB e imagens viram o marcador `"saída omitida na troca de conta; leia de novo se precisar"` — os 20 resultados mais recentes, relatórios de subagentes, mensagens, chamadas e blocos de pensamento ficam inteiros. A medição de custo e contexto acompanha o novo arquivo sem somar de novo. Comandos e subagentes em segundo plano do terminal antigo são encerrados, e opções passadas na abertura do terminal (como `--model`) não são replicadas na retomada.
- **Atenção à organização.** Ao trocar, o histórico tratado da conversa e a memória do projeto passam para a pasta da conta de destino (que pode pertencer a outra organização no Claude). Só contas colocadas por você na lista do espaço entram como opção.
- **Memória do projeto compartilhada.** Na troca, as pastas `memory/` das contas participantes naquele projeto (sempre pelo repositório principal, mesmo rodando em worktree) passam a apontar para uma pasta única em `<dados do cockpit>/memoria-contas/<slug>`, usando ligação simbólica (ou sincronização por cópia quando o sistema não permite ligações). Antes da primeira junção, cada pasta original é salva em `<dados do cockpit>/memoria-contas/backup/<slug>`; arquivos com o mesmo nome e conteúdo diferente viram `<nome>.de-<conta>.md` e o `MEMORY.md` reúne as linhas dos dois, sem sobrescrever nada. Se `memory/` já era uma ligação simbólica sua para outro lugar, o Cockpit não mexe nela e avisa. Quando uma conta sai da lista do espaço ou do cadastro, a ligação dela vira uma cópia estática e deixa de ser atualizada.
- **Reservas em caso de falha.** Antes de fechar o terminal antigo, o Cockpit prepara a cópia; se falhar, nada muda e o motivo aparece. Se a retomada na conta nova fechar sozinha logo ao abrir, o Cockpit desfaz a cópia e a medição e aplica a reserva: com card, abre conversa nova na conta escolhida com o pacote de retomada e avisa que o histórico não foi; sem card, reabre na conta de origem com a conversa original e avisa.
- **Automática e "Reabrir na plataforma".** A troca automática por limite nos terminais da plataforma usa o mesmo mecanismo (leva a conversa tratada, compartilha a memória e tem as mesmas reservas). Já o **Reabrir na plataforma** de um terminal do sistema continua usando o pacote de retomada, sem copiar a conversa.

**Onde abrir o Continuar.** No card, o Continuar pergunta "Abrir em": **Terminal da plataforma** ou **Terminal do sistema**. A escolha fica lembrada no navegador e vale mais que o padrão da Configuração.

## Codex

O Codex (o agente de linha de comando da OpenAI, `codex`) trabalha no Cockpit
como os outros agentes: as sessões aparecem no Board, o card guarda o
histórico e o gasto entra na Analytics. Esta entrega suporta **uma conta do
Codex** (a de `~/.codex`).

### Instalar

Com o `codex` instalado e com login feito (`codex login`), rode `nobre setup`
ou clique em **Instalar o que falta** na Configuração. Na pasta do Codex
(`~/.codex`, ou a de `$CODEX_HOME`), o Cockpit grava só isto:

- os ganchos do Cockpit, mesclados no `hooks.json`;
- a regra `rules/nobreai-cockpit.rules`;
- um bloco marcado com as instruções do Cockpit no `AGENTS.md`, ou no
  `AGENTS.override.md` quando este existe e não está vazio (é o arquivo que o
  Codex lê).

Antes de alterar um `hooks.json` que já existia, ou um `AGENTS.md`/
`AGENTS.override.md` com conteúdo seu, o Cockpit guarda ao lado uma cópia
`<arquivo>.bak-<data e hora>`. A regra é um arquivo só do Cockpit: ela é
trocada sem cópia.

`nobre setup --dry-run` mostra o que mudaria sem gravar nada.

> **Atenção ao `hooks.json`.** Quando o Cockpit grava esse arquivo, ele o
> reescreve inteiro: o conteúdo dos seus próprios ganchos é mantido, mas a
> ordem das chaves e o recuo podem mudar. O Codex pode pedir de novo a
> aprovação dos seus ganchos (não confirmado).

### Aprovar os ganchos

O Codex ignora em silêncio ganchos novos ou alterados até você aprová-los.
Depois de instalar:

1. Abra uma sessão **nova** do Codex. (`codex resume <id>` sem prompt não
   dispara o gancho de início de sessão.)
2. Rode `/hooks` e aprove os ganchos do Cockpit.
3. Mande um prompt qualquer.

Em **Configuração**, o item **Ganchos aprovados no Codex** fica pendente até o
Cockpit receber os quatro ganchos que todo turno dispara (início da sessão,
prompt, pedido ao modelo e fim do turno). É uma evidência indireta: o Cockpit
não lê a aprovação em si. Aprove de novo sempre que o item voltar a ficar
pendente, por exemplo depois de um novo `nobre setup` que altere os ganchos
(o `nobre` mudou de lugar, por exemplo).

### O que a regra libera

O Codex roda os comandos numa área restrita (sandbox) que bloqueia a conexão
local com o daemon. A regra libera para rodar fora dela, sem pedir aprovação,
**só os subcomandos do `nobre` que o agente usa para registrar o trabalho no
card**: `answer`, `app`, `ask`, `block`, `blocos`, `branch`, `card`, `decide`,
`done`, `file`, `note`, `plan`, `status`, `task`, `test` e `todo`. Eles só
conversam com o daemon: o `nobre` não executa outro programa nem grava
arquivos nesses comandos.

`nobre start`, `nobre resume` e `nobre project` **não** são liberados: no
Codex eles pedem a sua aprovação. O motivo: eles registram uma pasta como
projeto e retomam um card nela, e aí o daemon roda `git` que lê os arquivos
dessa pasta. Um repositório preparado de propósito (por exemplo, com um filtro
`clean` no `.git/config`) faria esse `git` executar um programa fora da área
restrita. Aprove esses três só em pastas em que você confia.

**Não** são liberados `nobre run`, `nobre setup`, `nobre hook`,
`nobre shell-init`, os comandos do daemon (`nobre daemon`), os outros
subcomandos nem o `nobre` sozinho: para o Codex eles são comandos como
quaisquer outros e seguem as regras normais dele. A regra vale para o `nobre`
chamado pelo nome (o do `PATH`); `./nobre` ou um caminho completo não casam com
ela.

Uma versão anterior desta integração liberava qualquer `nobre`. Se você a
instalou, o item **Regra de liberação do nobre** aparece desatualizado na
Configuração: rode `nobre setup` de novo para trocar a regra.

### Abrir e continuar pelo Cockpit

Em **Terminais**, abra um terminal novo com o agente **Codex**, ou use
**Continuar** num card. Dá para escolher o modelo e o esforço de raciocínio (o
seletor lista os modelos disponíveis); "Mais barato" usa o GPT-6 Luna.

### Como o gasto aparece

- O Cockpit multiplica os tokens pelo preço do modelo e mostra um valor em
  dólar. Em planos por assinatura ele é uma **estimativa**, como no Claude.
- Como no Claude, o valor em dólar e os limites em dólar só funcionam para um
  modelo depois que o preço dele está em **Configuração → Preços e moeda**. Os
  preços oficiais da API da OpenAI vêm no catálogo: aplique com **Aplicar
  preços oficiais** (ou **Usar oficial**, modelo a modelo) e edite se quiser.
  Até lá o modelo aparece como "sem preço" e não conta para os limites em
  dólar.
- As janelas de 5 horas e semanal do plano aparecem no medidor do plano.

### Remover

`nobre setup --remover` tira só o que o Cockpit instalou: os ganchos dele do
`hooks.json` (com cópia de segurança), o arquivo de regra e o bloco marcado do
`AGENTS.md`/`AGENTS.override.md` (com cópia quando o arquivo tem conteúdo
seu). O resto dos seus arquivos fica como está.

### Limites desta entrega

- **Uma conta só** (`~/.codex`). Várias contas do Codex ficam para depois.
- As leituras de arquivo podem não aparecer em "arquivos lidos": o Codex lê
  arquivos por comandos de shell.
- **Trocar de agente a partir do Codex** leva o resumo do card e os prompts e
  notas já gravados, não um trecho lido do histórico do Codex.
- Se `CODEX_HOME` estiver definido só no seu shell, o daemon (iniciado pelo
  systemd ou launchd) não o enxerga e continua usando `~/.codex`.
- Uma sessão do Codex encerrada sem sair direito é fechada pelo conciliador do
  Cockpit (a rotina que confere periodicamente se o processo da sessão ainda
  existe) quando o processo termina.
- **Chamadas ao modelo feitas com o `nobred` parado ou reiniciando não são
  contadas.** O Cockpit só fica sabendo do gasto pelo gancho, na hora da
  chamada; ele não relê o histórico do Codex depois.
- O Cockpit não lê ganchos declarados em `[hooks]` no `~/.codex/config.toml`.
  Não foi confirmado se o Codex mantém esses ganchos ativos quando existe o
  `hooks.json`: se você tem ganchos lá, confira com `/hooks` depois de
  instalar.

## Trello (importar o quadro, fatia 1)

Um projeto liga a **um** quadro do Trello, e um quadro liga a **um** projeto. Na fatia 1 o Cockpit **só lê** o Trello: ele traz os cartões do quadro para o board como cards. **Nada é enviado ao Trello** (nenhum cartão, comentário ou movimento é criado ou alterado lá), e nada é apagado, nem no Trello nem no Cockpit. O token fica no chaveiro do sistema, como nas outras plataformas.

**Conectar (Configuração › Trello).**

1. Cadastre a conta do Trello em Configuração › Contas (**+ Adicionar conta**, provider Trello, com a chave e o token) e **atribua-a** ao projeto, ou ao espaço dele, no cartão da conta. Sem isso, a seção Trello só mostra o aviso e o link para Contas.
2. Na seção Trello, escolha o projeto (grupo sem pasta não aparece: ele não recebe cards comuns), a conta e o quadro, e clique em **Conectar**. Os sub-projetos herdam a conta do grupo.
3. Ao conectar, o Cockpit lê as listas e os membros do quadro e já propõe o de:para abaixo. Trocar de quadro num projeto já ligado apaga os mapas antigos; os cards já importados ficam, mas perdem o vínculo com a lista.

**De:para de listas para colunas.** Cada lista do Trello vai para uma coluna do Cockpit (ou fica **sem destino**).

- Só os cartões **abertos** de listas **abertas e mapeadas** são importados. Lista sem destino fica **pendente** e os cartões dela não entram.
- Uma coluna pode receber várias listas, mas só uma é a **principal** da coluna. Marcar uma como principal desmarca as outras da mesma coluna, e trocar a coluna de uma lista tira o "principal" dela. A principal é a lista que receberá os cards novos criados no Cockpit (isso só passa a valer em fatia futura).
- **Remapear não move cards já ligados.** Mudar a coluna de uma lista afeta só as próximas importações; os cards que já vieram ficam onde estão.

**De:para de membros.** Cada membro do quadro pode ser ligado a um responsável do Cockpit (texto livre, o mesmo nome usado no campo de responsável do card). Membro sem responsável simplesmente não gera responsável no card.

**Quando os dois lados mudam.** A tela guarda a regra de conflito (Cockpit, Trello ou o mais recente), com um padrão do projeto e ajustes por coluna, texto e pessoas/prazo. Ela fica **salva, mas só passa a valer em fatias futuras**, quando houver sincronização nos dois sentidos.

**Pré-visualizar e importar.**

1. **Salvar mapa.** Alterações no mapa precisam ser salvas antes de pré-visualizar.
2. **Pré-visualizar** lê o quadro e mostra o que seria criado (por coluna), o que seria pulado e os avisos de cada cartão. Nenhum card é criado, mas a leitura atualiza a lista de listas e de membros do mapa: lista nova do Trello aparece na tabela como **Sem destino**. Se o quadro mudar entre abrir a tela e salvar o mapa, o Cockpit avisa que o quadro mudou e pede para recarregar o mapa.
3. **Importar** relê o quadro na hora e cria os cards do que está nele agora (não do que foi pré-visualizado, que pode ter mudado) e mostra "N cards criados, M pulados". Importar de novo não duplica os cards que já vieram: o vínculo cartão↔card é guardado, e os cartões já ligados são pulados.
4. Dos cartões vêm: título, descrição (objetivo e "pronto quando", quando a descrição tem esses blocos), data de entrega, responsável (pelo de:para de membros) e etiquetas.
5. **Tipo e prioridade** vêm de etiquetas com o nome `Tipo: <valor>` e `Prioridade: <valor>` (por exemplo, `Tipo: Bug` e `Prioridade: Alta`). Valor inválido é ignorado e aparece como aviso na pré-visualização. Etiquetas `Épico: …` são **ignoradas**, e **nenhum épico é importado**: importar nunca cria card do tipo épico. As demais etiquetas viram etiquetas do card, ajustadas às regras do Cockpit (espaço vira `-`, vírgula sai, no máximo 50 caracteres), com aviso na pré-visualização.
6. Ao fim da importação o vínculo fica com **envio desligado** e **ensaio ligado**. Os dois interruptores aparecem na tela, desabilitados: só passam a ter efeito em fatias futuras.

**Desconectar** tira o vínculo e o mapa. Os cards já importados ficam.

**Pelo terminal.** O `nobre trello` lê e ajusta o vínculo; quem fala com o Trello é o `nobred`.

```sh
nobre trello status [--projeto <id|nome>]      # quadro, listas mapeadas/pendentes, cards ligados, envio e ensaio
nobre trello map [--projeto <id|nome>]         # mostra as tabelas de listas e de membros
nobre trello map --lista "Fazendo" --coluna em_andamento --principal
nobre trello map --lista "Ideias" --coluna -   # "-" deixa a lista pendente
nobre trello map --membro ana --responsavel "Ana Souza"   # "-" limpa o responsável
```

- `--projeto` aceita o id ou o nome; sem ele vale o projeto do card da sessão.
- `--lista` e `--coluna` andam juntas (a lista pode ser dada pelo nome ou pelo id; o nome não diferencia maiúsculas); `--principal` torna a lista a principal da coluna e, sem ele, a lista deixa de ser principal. `--membro` e `--responsavel` também andam juntos.
- O quadro é conectado, pré-visualizado e importado só pela tela.

**O que a fatia 1 não faz.**

- Não envia nada ao Trello. As chaves "envio" e "ensaio" e a regra de prioridade em conflito ficam **guardadas, mas só passam a valer nas próximas fatias**.
- Não sincroniza mudanças depois da importação: é uma importação sob demanda, e importar de novo só traz cartões novos.

**Limites conhecidos (fatia 1).**

- **Desconectar e ligar de novo o mesmo quadro, e importar outra vez, pode duplicar cards.** A tabela que liga cartão a card é apagada ao desconectar, então o Cockpit não reconhece os cartões já importados. Se precisar religar, evite reimportar, ou arquive os cards repetidos.
- **Card excluído no Cockpit volta na próxima importação.** A ligação cartão↔card cai junto com o card, então o cartão, ainda aberto no Trello, é importado de novo.
- **Quadro muito grande pode falhar.** Se a resposta de cartões do Trello passar de 4 MiB, a leitura falha com "não consegui falar com o Trello".
- **Conta do Trello usada por um quadro não pode ser excluída.** O Cockpit recusa e pede para desconectar o quadro antes.
- Tipo e prioridade só vêm das etiquetas `Tipo: …` e `Prioridade: …`; `Épico: …` é ignorada e nenhum épico é importado.

## Second Brain (Confluence)

A página **Second Brain** (`/conhecimento`) guarda no seu computador uma
curadoria das páginas do Confluence que você escolheu e responde perguntas com
ela. A pergunta pode usar também páginas Para revisar e ir ao Confluence (veja
**Pergunte**, abaixo). Já os agentes, pelo `nobre blocos`, pelo pacote e pelos
prompts, só recebem blocos Verificados.

> **Aviso:** o cliente do Confluence ainda não rodou contra um site real. Ele
> foi montado pela documentação e testado contra um Confluence simulado.
> Antes de confiar na curadoria, rode `bash scripts/conferir-confluence.sh`
> com uma conta de teste. O script só faz leituras, lê o token sem eco e não
> o grava em arquivo. As perguntas pelo `claude -p` e pelo Kiro foram
> conferidas com saídas gravadas e uma rodada real do Kiro; o `claude -p` não
> rodou de verdade de ponta a ponta.

1. **Login, pelo terminal:** `nobre conhecimento login` pede o site
   (`empresa.atlassian.net`), o e-mail e um API token (crie em
   id.atlassian.com, Segurança, Tokens de API). Só Confluence Cloud. O token
   fica em `~/.config/nobreai-cockpit/confluence.json`, 0600, e nunca no
   banco, no log ou na web. Um arquivo com permissão mais aberta é recusado:
   rode `chmod 600` nele.
2. **Base:** marque espaços, páginas (com as filhas) e labels, ou cole o link
   de uma página. Cada item vale para todos os projetos ou para um. O que
   entra pela base ou pelo link já é **Verificado**, o que quer dizer que você
   escolheu a fonte, não que o Cockpit conferiu o texto.
3. **Atualização:** o `nobred` atualiza a curadoria sozinho, de hora em hora
   (de 15 a 1.440 minutos em **Configuração → Second Brain**), só com o que
   mudou e sem chamar modelo nenhum. **Atualizar agora**, na Base, ou
   `nobre conhecimento atualizar` atualizam na hora. Sem rede ou sem login, a
   curadoria continua servindo, e o pé da página mostra `sem conexão desde`.
4. **Revisar:** a página que mudou muito vai para **Revisar** e sai de tudo o
   que vai para os agentes até você clicar em **Aceitar a versão nova**.
5. **Pergunte:** o Claude Code (ou o Kiro) responde só com os blocos que o
   Cockpit mandou e cita cada um. Com **Só blocos verificados entram na
   resposta** desligado (o padrão), a resposta também pode usar blocos Para
   revisar. Quando a curadoria acha poucos blocos, ou com **Buscar também no
   Confluence**, o Cockpit lê algumas páginas no Confluence, e elas entram na
   curadoria como Para revisar. Os blocos citados vão para um pacote, e **Ver o
   que o agente lê** mostra o texto exato. Do pacote, o texto vai para
   **Pôr na barra do terminal**, **Salvar em Prompts** (com as linhas
   `{{bloco.N}}`) ou **Copiar o texto**.

Os agentes consultam sozinhos com `nobre blocos <termos>`. O início da sessão
entrega só a contagem de páginas e as chaves dos espaços, nenhum bloco.
Pacote, prompt e `nobre blocos` entregam só blocos de páginas Verificadas.

A curadoria e o login ficam só nesta máquina, e nada vai para o servidor do
time. O `make uninstall` não apaga o banco nem o `confluence.json`. Para tirar
tudo, use **Apagar a curadoria**, na Base, e `nobre conhecimento logout`.

## Referência do comando `nobre`

Comandos para o agente (dentro de uma sessão):

| Comando | O que faz |
|---|---|
| `nobre start "<título>" [--goal …] [--done-when …]` | Cria um card e liga esta sessão a ele |
| `nobre resume <KEY> [--force]` | Liga a sessão ao card e imprime o pacote de retomada |
| `nobre card add "<título>" [--goal …] [--done-when …] [--branch …] [--where …] [--column backlog\|pausado]` | Cria um card sem ligar a sessão |
| `nobre note "<onde parei>"` | Atualiza "Onde parei" |
| `nobre decide "<decisão>" --why "<porquê>"` | Registra uma decisão |
| `nobre file <caminho> --why "<motivo>" [--lines L12-96]` | Marca um arquivo essencial |
| `nobre todo add "<texto>"` / `nobre todo done <id>` | Adiciona ou conclui uma pendência |
| `nobre plan <arquivo> --task "<tarefa>" … [--risco baixo\|medio\|alto]` / `nobre task <n> <estado>` | Registra as tarefas do plano (e o risco, com `--risco`) e muda o estado de cada uma |
| `nobre ask "<pergunta>" [--produto]` / `nobre answer <id> "<resposta>"` | Abre ou responde uma pergunta para você; com `--produto`, a pergunta vai para produto no servidor do time, a resposta vem de lá e ela não segura o `nobre done` |
| `nobre block <KEY> [--why …]` / `nobre block --clear` | Marca que o card depende de outro |
| `nobre branch <nome>` | Informa o branch de trabalho do card |
| `nobre trello status` / `nobre trello map [--lista … --coluna … [--principal]] [--membro … --responsavel …]` | Mostra e ajusta o vínculo do projeto com o quadro do Trello (veja a seção Trello) |
| `nobre test "<como testar>"` | Registra como testar |
| `nobre done [--force]` | Marca o card como pronto para revisão |
| `nobre blocos <termos>` / `nobre blocos <id>` / `nobre blocos --pagina <id>` | Lista os blocos Verificados do Second Brain que valem para esta sessão; com o id (com ou sem `#`, como a lista mostra), imprime o bloco no formato que o agente lê; com `--pagina`, a página inteira do bloco |
| `nobre status` | Mostra o card e o que falta para o handoff |

Comandos de administração:

| Comando | O que faz |
|---|---|
| `nobre project add [caminho] [--name <nome>] [--pai <id\|pasta>] [--sem-filhos]` | Cadastra um repositório (ou um app de monorepo, com `--pai`). Numa pasta que não é git e tem repositórios dentro, cadastra um grupo com pasta e liga a ele os repositórios que achar (`--sem-filhos` cadastra só o grupo; não aceita `--pai`). Um repositório dentro de um grupo com pasta é ligado ao grupo sem `--pai` |
| `nobre project pai <projeto> <pai\|--nenhum>` | Liga ou desliga um projeto de um pai |
| `nobre project grupo "<nome>"` | Cria um grupo de repositórios |
| `nobre app <nome>` / `nobre app --geral` | Põe o card no app do monorepo, ou no principal |
| `nobre project scan [caminho]` | Levanta branches, planos, sessões e cards (só leitura) |
| `nobre project base <branch> [caminho]` | Define o branch base do projeto |
| `nobre project list` | Lista os projetos |
| `nobre prompt list` / `use <slug> [--card KEY]` / `save --name <n> --tag <t>` | Prompts salvos |
| `nobre run <agente> [args…]` | Roda o agente com o terminal visível na plataforma |
| `nobre conhecimento login` | Entra no Confluence: pergunta o site, o e-mail e o API token (o token não aparece ao digitar; fora de um terminal, vêm três linhas do stdin). O token fica em `confluence.json` (0600) |
| `nobre conhecimento logout` | Apaga a credencial do Confluence; a curadoria fica |
| `nobre conhecimento status` | Mostra site, conta, estado da conexão, última atualização e páginas |
| `nobre conhecimento atualizar` | Atualiza a curadoria agora (o mesmo que **Atualizar agora** na Base) |
| `nobre ui` | Abre a interface no navegador |
| `nobre setup [--dry-run] [--sem-statusline]` | Instala hooks, skill e status line e ativa o daemon |
| `nobre setup --remover-statusline` | Desfaz só a integração da status line |
| `nobre setup --remover [--dry-run]` | Desfaz o setup: hooks, status line, skill e serviço (binários e banco ficam) |

`nobre help` e `nobre <comando> --help` mostram a ajuda completa. O daemon é
procurado em `NOBRE_ADDR` (padrão `127.0.0.1:7420`).

### Alvos do `make`

| Alvo | O que faz |
|---|---|
| `make` / `make help` | Lista os alvos |
| `make check` | Confere go, node, pnpm, git, curl, systemd (ou launchd), claude ou kiro-cli e o `PATH` |
| `make setup` | Compila, instala e configura (primeira instalação) |
| `make setup-dry-run` | Mostra o que o setup mudaria, sem gravar nada |
| `make build` | Compila `./nobre`, `./nobred` e `./nobre-team` com a interface embutida |
| `make build-team` | Compila só o `./nobre-team` |
| `make install` | Copia `nobre`, `nobred` e `nobre-team` para `$(BINDIR)` (padrão `~/.local/bin`) sem reiniciar o daemon |
| `make update` | Reinstala e reinicia o daemon |
| `make restart` | Reinicia o daemon |
| `make status` | Mostra o serviço e se a API responde |
| `make logs` | Acompanha o log do daemon (`journalctl`; no macOS, `~/Library/Logs/nobred.log`) |
| `make demo` | Sobe um daemon de demonstração em `127.0.0.1:7421` (no clone) |
| `make uninstall` | Desfaz o setup e apaga os binários (o banco fica) |
| `make uninstall-dry-run` | Mostra o que o `make uninstall` removeria |
| `make test` | `go vet`, testes Go e testes da interface |
| `make clean` | Apaga os binários e o build da interface |

### No macOS

Os mesmos comandos valem no macOS (testado no CI em `macos-latest`). O que
muda:

- O `nobred` roda como LaunchAgent (`io.nobretech.nobred`): o `make restart`
  usa `launchctl kickstart -k`, o `make status` mostra o `launchctl print` e o
  log fica em `~/Library/Logs/nobred.log`.
- O "Continuar" abre o agente numa janela do Terminal.app (via `osascript`).
  Na primeira vez o macOS pede permissão para o `nobred` controlar o Terminal
  (Ajustes do Sistema → Privacidade e Segurança → Automação). Para outro
  terminal (kitty, alacritty), troque o comando em **Configuração**. O modo
  "em segundo plano" (terminal dentro da plataforma) funciona igual.
- O monitor de CPU e memória por worktree ainda depende do `/proc` e fica
  vazio no macOS. O resto (sessões, cards, custo, hooks) funciona igual.

Para migrar de um daemon rodado na mão: pare-o, rode `make setup` e confira
com `make status`.

## Atualizar

Atualizar reinicia o serviço `nobred`. **Reiniciar encerra os terminais
abertos pela plataforma** (`nobre run` e agentes em segundo plano). As sessões
abertas em janelas de terminal normais continuam. Se houver agentes rodando na plataforma, atualize quando
eles terminarem.

Quem instalou pelo script roda o mesmo comando da instalação de novo. Ele
baixa a última release e só reinicia o serviço se a versão em execução for
outra:

```bash
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | sh
nobre version    # confere as versões do nobre e do nobred
```

Quem compila do código:

```bash
git pull
make update
```

O `make update` recompila, reinstala os binários e reinicia o `nobred`. Para
adiar o reinício, use `make install` agora e `make restart` depois.

Só é preciso rodar `make setup` de novo se a skill ou os hooks mudarem (o
`PATH` o daemon pega do seu shell na hora). O setup é idempotente: o que já está certo fica como está.

## Onde ficam os arquivos

| Caminho | Conteúdo |
|---|---|
| `~/.local/bin/nobre`, `~/.local/bin/nobred` | Binários |
| `~/.local/share/nobreai-cockpit/cockpit.db` | Banco (respeita `XDG_DATA_HOME`) |
| `~/.local/share/nobreai-cockpit/cockpit-demo.db` | Banco da demonstração |
| `~/.config/systemd/user/nobred.service` | Serviço do daemon |
| `~/.claude/settings.json` | Hooks e status line (backup em `settings.json.bak-<data>`) |
| `~/.claude/skills/nobre-cockpit/SKILL.md` | Skill do agente |
| `~/.config/nobreai-cockpit/contas.map` | Pasta do projeto → pasta da conta do Claude (respeita `XDG_CONFIG_HOME`) |
| `~/.nobre/contas/<nome>/` | Pastas das outras contas do Claude (sugestão do manual; pode ser outro lugar) |
| `~/.config/nobreai-cockpit/confluence.json` | Login do Confluence do Second Brain, 0600 (respeita `XDG_CONFIG_HOME`) |
| `~/.local/share/nobreai-cockpit/conhecimento/` | Pasta onde o agente da pergunta roda (os hooks dela são ignorados) |

Para fazer backup dos seus dados, copie o `cockpit.db` com o daemon parado.

## Servidor do time

O `nobre-team` é um servidor separado do `nobred`, para o time compartilhar
cards (login por e-mail e senha, convites por link). Ele escuta em HTTP; rode-o
atrás de um proxy reverso com HTTPS (Caddy, nginx) e informe a URL pública.

O binário vem nos pacotes da release (`nobreai-cockpit_<versão>_<sistema>_<arq>.tar.gz`, ao lado
do `nobre` e do `nobred`) e é instalado em `~/.local/bin` pelo `make install`; o `install.sh` não o
instala. Para compilar só ele, `make build-team` gera `./nobre-team` no clone.

```bash
# escuta em 127.0.0.1:7430 (padrão); o proxy na mesma máquina conecta por 127.0.0.1
nobre-team serve --public-url https://time.exemplo.com --trusted-proxy 127.0.0.1
# escutando em [::1], o proxy conecta por ::1
nobre-team serve --public-url https://time.exemplo.com --addr '[::1]:7430' --trusted-proxy ::1
```

O banco fica em `$XDG_DATA_HOME/nobre-team/team.db` (`--db` muda; `--addr` muda a porta).
Com `--public-url` sem `https://` o cookie de sessão não leva `Secure` (o servidor avisa no log se
escutar fora do loopback). O `invite` precisa usar o mesmo `--db` do `serve`.

Atrás do proxy, informe em `--trusted-proxy` o endereço por onde ele conecta (IPs ou CIDRs
separados por vírgula). Com o proxy na mesma máquina, é o endereço de loopback da escuta: o
`127.0.0.1` do `--addr` padrão, ou `::1` se a escuta for em `[::1]`. Assim o IP do cliente vem do
`X-Forwarded-For` e os limites de login valem por cliente; sem isso, todos dividem o limite do IP
do proxy. Quando a URL é https e a escuta é loopback, o `serve` avisa no log se falta a opção ou se
ela não cobre o endereço da escuta, com o valor a usar.

Além do limite por IP, há um limite global de tentativas de login, somando todas as origens
(rajada de 300, cinco por segundo). Quando ele se esgota, o `serve` avisa no log (no máximo uma
vez por minuto) e, até recarregar, só entra quem já entrou daquele IP (login certo, convite aceito
ou link de redefinição usado de lá); os outros recebem "muitas tentativas". Para quem ficou barrado
num IP novo, a saída é um link de redefinição: `nobre-team reset-password --public-url ... --email
x@y` no servidor, que abre a sessão e torna aquele IP conhecido.

O primeiro admin nasce na web, em `/setup`. No primeiro `serve` com o banco sem nenhum admin, o
log imprime uma linha como:

```
Primeiro acesso: abra https://time.exemplo.com/setup com o token <token> (vale 30 min)
```

Abra o endereço, informe o token, o nome, o e-mail e a senha (mínimo de 10 caracteres). O token
aparece só nesse log, uma vez: não vai para arquivo nem banco. Se vencer (30 min) ou se perder, reinicie
o `serve` para gerar outro. Com um admin ativo, `/api/setup/*` responde 404 e a tela `/setup` avisa que a configuração já foi concluída. Os demais
membros entram por convite (link de uso único), que o admin cria, lista e revoga na página **Time**
(`/time`) da web, ou cria na linha de comando:

```bash
nobre-team invite --public-url https://time.exemplo.com --email voce@exemplo.com --role admin
# imprime https://time.exemplo.com/convite/<token> (vale 7 dias, uso único)
```

### Web do time (Nobre Teams)

A web do servidor do time leva a marca **Nobre Teams**. O tema é escuro ou claro: o botão
**Claro**/**Escuro** da barra de topo alterna, e a escolha fica guardada no navegador (começa no
escuro). Na mesma barra ficam a busca rápida (`Ctrl+K`, ou `⌘K` no macOS), que leva a uma tela ou
abre uma história ou card pela chave ou pelo título, o sino da [caixa de entrada](#caixa-de-entrada-notificações-produto--engenharia)
e o botão **Nova história**, para quem pode criar.

A barra lateral agrupa as telas:

| Grupo | Tela | Endereço | O que tem |
|---|---|---|---|
| Produto | **Pulse do time** | `/pulse` | Página inicial (`/` leva a ela, com ou sem sprint ativo): indicadores do sprint (pontos aceitos, em revisão, dias, custo de IA), a fila de decisão de produto, os agentes ao vivo, os épicos e o que pede atenção. Na fila, cada pergunta aberta para produto pode ser respondida ali mesmo |
| Produto | **Sprint ativo** | `/sprint` | Resumo do sprint e as histórias por estado, com **Encerrar sprint**. Filtros por responsável, por épico e **Só com pergunta para produto**; visão em **Quadro** ou **Lista**. Sem sprint ativo, a tela aponta para o Backlog |
| Produto | **Backlog** | `/backlog` | Próximo sprint e backlog, com busca por chave ou título, resumo (histórias, pontos, prontas para sprint) e o painel **Refinamento** da história clicada |
| Produto | **Assistente** | `/chat` | Conversa com o assistente de produto, com as abas **Rascunho** (o card a enviar) e **Retorno dos agentes** (resumos e erros de triagem) |
| Engenharia | **Board dos agentes** | `/agentes` | Cards de engenharia como chegam dos Cockpits dos devs, com filtros por projeto, responsável e agente, **Só ao vivo** e **Cancelados** |
| Gestão | **Time** | `/time` | Abas **Geral**, **Membros e convites**, **Projetos** e **Dispositivos**; cada aba só aparece para quem pode usá-la |

No Sprint ativo, clicar numa história abre a gaveta lateral (`/sprint?historia=<KEY>`), sem sair
do quadro; **Tela cheia** leva à página **História** (`/historia/<KEY>`). A história tem os
critérios de aceite, Aceitar, Devolver e Reabrir, as perguntas entre produto e dev, a atividade e
o esforço. A página do card (`/card/<KEY>`) usa a mesma moldura.

**Nova história** (`/novo`) tem duas abas: **Formulário** e **Colar Markdown**, que lê o markdown
escrito pelo seu assistente e preenche o formulário para você conferir antes de criar.

### Papéis de aprovação do orquestrador

Em **Time → Membros e convites**, cada membro tem a opção **Aprova por**, com **Negócio**, **Produto** e **Tecnologia**. Ela define em nome de qual área a pessoa pode decidir as etapas do orquestrador. É separada de `admin` e `membro`: não muda o que a pessoa faz no restante do time, e um membro pode ter mais de um papel. Só administradores alteram. Ao remover o membro, os papéis dele são apagados.

### Decisões do orquestrador

A tela **Decisões** da web do time lista as aprovações que as execuções do orquestrador esperam. **Aguardando você** mostra as que pedem um papel que você tem; o menu lateral indica quantas são. Cada decisão traz o card, a etapa, o resumo da entrega e o identificador da entrega. Para ver objetivo e critérios, abra o card. O conteúdo completo, com diff e testes, fica no Cockpit de quem roda a execução.

Você decide em nome de um papel seu: **Aprovar** ou **Pedir ajuste**, este com justificativa obrigatória. O servidor confere de novo o papel e a entrega no momento da decisão. Se a entrega mudou ou outra pessoa já decidiu por aquele papel, a decisão é recusada e a lista é recarregada.

A decisão segue para o Cockpit dono do card na sincronização seguinte. Até lá aparece como **a caminho do Cockpit**. Depois vira **aplicada** ou **chegou tarde, não foi aplicada**, quando a execução já não esperava aquela decisão. Uma decisão que chegou tarde não ocupa o papel: se a execução ainda espera, outra decisão pode ser tomada. A justificativa aceita até 4.000 bytes; letras acentuadas contam mais de um. Se você perder o papel antes de a decisão ser entregue, ela é descartada e o papel volta a ficar em aberto. Uma decisão some da tela quando o dispositivo dono do card é revogado ou o projeto deixa de sincronizar.

Responder a uma pergunta no chat nunca vale como aprovação.

**Limite desta versão.** As execuções do orquestrador ainda só começam em projetos sem ligação com o time, com as chaves do arquivo do daemon. Por isso a tela fica vazia em uso normal. O caminho completo, do Cockpit ao time e de volta, está coberto por testes e passa a valer quando a execução em projeto ligado for liberada.

### Caixa de entrada (notificações Produto ↔ Engenharia)

O servidor do time mantém uma caixa de entrada por membro, exibida no **sino** da barra de topo da web do time e sincronizada para o **banner** do Cockpit local (`nobred`). Marcar um aviso como lido em qualquer um dos lados reflete no outro. Avisos já lidos com mais de 90 dias são removidos automaticamente.

Na web, o sino abre um painel com duas listas: **Retorno dos agentes** (resumos e erros de triagem que produto ainda não viu, com **Abrir história** e **Dispensar**) e **Avisos**. O número no sino soma os avisos não lidos e esses retornos. Os mesmos retornos ficam na aba **Retorno dos agentes** do Assistente.

O autor da ação nunca é notificado e membros removidos não recebem avisos. O "produto" do card é quem o atribuiu (`assigned_by`, ou quem o criou quando não há atribuição) e o engenheiro é o responsável (`assignee_id`):

| Tipo (`kind`) | Quando dispara | Quem recebe |
|---|---|---|
| `card_assigned` | Card atribuído ou reatribuído a um engenheiro | Novo engenheiro |
| `card_unassigned` | Engenheiro deixa de ser o responsável | Engenheiro anterior |
| `card_canceled` | Card cancelado | Engenheiro responsável |
| `scope_changed` | Produto altera título, objetivo, "pronto quando" ou critérios (agrupa enquanto não lido) | Engenheiro responsável |
| `question_to_dev` | Nova pergunta endereçada ao dev | Engenheiro responsável |
| `question_answered` | Alguém responde a uma pergunta (nos dois sentidos) | Quem perguntou |
| `question_to_product` | Nova pergunta endereçada a produto (`nobre ask --produto`) | Produto do card (ou todos os admins se não houver) |
| `ready_for_review` | Card entra na coluna **Revisão** | Produto do card |
| `blocked` | Campo "bloqueado por" passa de vazio a preenchido | Produto do card |
| `triage_done` | Resumo técnico da triagem conclui (só no sino da web) | Produto que pediu |
| `triage_error` | Resumo técnico da triagem falha (só no sino da web) | Produto que pediu |

No Cockpit local, os avisos `triage_done` e `triage_error` não são duplicados porque a triagem já aparece pelo fluxo próprio. Na aba **Configuração › Terminais e som**, também é possível ativar avisos sonoros para quando um agente começa a implementar, fica aguardando você ou conclui. Os selos de estado nas abas, na grade e no painel de terminais (`Aguardando`, `Trabalhando`, `Terminou` e `Idle`) mostram o estado de cada terminal.

### Sincronização nos dois sentidos (Produto ↔ Engenharia)

Nos projetos ligados ao servidor do time, a sincronização funciona nos dois sentidos:

- **Engenharia → Produto:** cards locais, progresso (`Onde parei`, plano, decisões, arquivos, sessões), perguntas (`nobre ask --produto`) e respostas do dev sobem automaticamente para o `nobre-team`. Quando o dev começa a trabalhar em um card nascido no Produto e atribuído a ele, o dispositivo adota o card no servidor sem duplicar.
- **Produto → Engenharia:** cards ativos atribuídos a você (nos projetos ligados) descem para o board local com título, objetivo, critérios de aceite (em *Pronto quando*) e perguntas; atualizações de escopo, aprovações/devoluções de coluna e respostas de Produto (`nobre ask --produto`) voltam automaticamente para o card local sem gerar reenvio em loop.
- **Conectar e vincular pela interface:** em **Configuração › Time** do Cockpit local, é possível conectar ao servidor do time (Device Flow com código e link de aprovação no navegador), desconectar e ligar/desligar projetos diretamente pela tela, sem precisar do CLI. O menu lateral também mostra o membro conectado (ou o aviso para reconectar se o dispositivo for revogado).

## Desinstalar

Quem instalou pelo script:

```bash
nobre setup --remover
rm ~/.local/bin/nobre ~/.local/bin/nobred
```

Quem compilou do código:

```bash
make uninstall-dry-run   # mostra o que seria removido
make uninstall
```

O `make uninstall` roda `nobre setup --remover` e depois apaga os binários de
`~/.local/bin`: `nobre`, `nobred` e também o `nobre-team`. O `--remover` desfaz o
setup na ordem certa:

1. tira os hooks do Cockpit do `~/.claude/settings.json` e devolve a status
   line original, mantendo os hooks e as configurações de outras ferramentas
   (com backup `settings.json.bak-<data>` antes de gravar);
2. apaga a skill `~/.claude/skills/nobre-cockpit`;
3. para o `nobred` e apaga a unidade do systemd.

O banco em `~/.local/share/nobreai-cockpit/` fica, caso você queira guardá-lo.

O setup não conhece o servidor do time: se você criou um serviço próprio para o
`nobre-team` (unidade do systemd, LaunchAgent), pare e remova esse serviço antes do
`make uninstall`, que só apaga o binário. O banco do time
(`$XDG_DATA_HOME/nobre-team/team.db`, ou o `--db` que você usou) também fica.
Depois, reinicie as sessões do Claude Code que estiverem abertas: cada sessão
guarda os hooks de quando começou e continuaria chamando o `nobre` apagado.

## Desenvolvimento

```bash
go run ./cmd/nobred          # daemon em :7420 (use NOBRE_ADDR para outra porta)
pnpm -C web dev              # Vite em :5173, com proxy de /api para o daemon
make test                    # go vet, go test e vitest
make dist                    # empacota nobre, nobred e nobre-team de macOS e Linux em dist/
make test-install            # testa o install.sh com binários falsos
make test-release-notes      # testa a extração das notas do CHANGELOG.md
```

Para publicar uma versão:

1. No `CHANGELOG.md`, troque `## Ainda não lançado` por `## v0.X.Y — AAAA-MM-DD`
   e abra um `## Ainda não lançado` vazio acima. Confira o texto com
   `sh scripts/release-notes.sh v0.X.Y`.
2. Faça o commit no `main`, crie e envie a tag:

```bash
git tag v0.3.0 && git push origin v0.3.0
```

O CI usa a seção da tag como notas da release (e falha se ela não existir),
roda os testes, empacota com `make dist` e publica os pacotes e o
`checksums.txt`. Durante o trabalho, anote as mudanças em **Ainda não
lançado**; o começo do `CHANGELOG.md` explica os grupos.

Estrutura:

| Pasta | Conteúdo |
|---|---|
| `cmd/nobre` | CLI, hooks, setup, `nobre run` e status line |
| `cmd/nobred` | Daemon |
| `cmd/nobre-team` | Servidor do time |
| `internal/team` | Banco, login, API e markdown do servidor do time |
| `internal/adapter/claude` | Adaptador do Claude Code: hooks, skill, ingestão dos transcripts |
| `internal/api` | API HTTP, stream SSE e WebSocket dos terminais |
| `internal/board` | Regras do kanban e reconciliação |
| `internal/store` | Banco SQLite e migrações |
| `internal/pty`, `internal/launch` | Terminais da plataforma e abertura do "Continuar" |
| `internal/e2e` | Teste de ponta a ponta do handoff |
| `web` | Interface (React + Vite), embutida no `nobred` |
| `docs` | Spec, planos e status do piloto |

Um binário compilado sem `make web` funciona, mas a interface mostra só uma
página pedindo para rodar `make web` e `make build`.

O design está em [`docs/spec.md`](spec.md), o estado atual em
[`docs/status-piloto.md`](status-piloto.md) e o roteiro de teste manual em
[`docs/piloto-checklist.md`](piloto-checklist.md).

## Problemas comuns

**`make check` diz que `~/.local/bin` não está no PATH.** Acrescente ao
`~/.zshrc` ou `~/.bashrc`: `export PATH="$HOME/.local/bin:$PATH"`.

**O "Continuar" não acha o `claude`.** O daemon procura o `claude` no `PATH`
do seu shell de login. Confira em **Configuração → Agentes detectados** se o
item "CLI encontrado" está ok. Se não estiver, coloque o diretório do `claude`
no `PATH` do seu `~/.zshrc` ou `~/.bashrc` (não precisa reiniciar o daemon). Com
um shell que não seja bash nem zsh, o daemon usa o `PATH` de reserva da
unidade: rode `make setup` num terminal onde o `claude` funciona. Se a consulta
ao shell falhar, o motivo aparece em `make logs`.

**A Sala de controle mostra um alerta de integração.** O Cockpit confere
os hooks, a skill e a status line do Claude Code e avisa quando algo que já
funcionou parou (por exemplo, hooks removidos do `~/.claude/settings.json`).
O botão **Reinstalar** mostra antes o que vai mudar e só altera o arquivo
depois de **Confirmar**. **Ignorar** silencia o alerta enquanto aquele item
continuar como estava: ele só volta se o próprio item mudar de novo (outro
comando na status line, a skill reescrita, outros hooks faltando). Mexer em
outras partes do `~/.claude/settings.json` não traz o alerta de volta. O
histórico fica em **Configuração → Histórico de mudanças**.

**O "Continuar" não abre o terminal.** Confira em **Configuração** o comando do
terminal. O daemon o procura no `PATH` do seu shell de login.

**A interface diz que o binário foi gerado sem a interface.** Rode
`make build` (ele compila a interface antes) e `make update`.

**O custo aparece como "sem preço".** Falta o preço do modelo em
**Configuração → Preços e moeda**.

**Os cards não aparecem.** Confira `make status`; veja `make logs`; confirme
que o repositório está em `nobre project list` e que o Claude Code mostra os
hooks em **Configuração → Agentes detectados**.

## Personas e simulação de orquestração

A opção começa desligada. Em **Configuração → Criação de cards**, marque **Ativar personas e simulação de orquestração nos projetos e cards** e salve. Desmarcar e salvar oculta as telas e bloqueia a API de orquestração. As versões continuam no banco local.

1. Abra o projeto em **Projetos**. Na **Sala da equipe**, escolha **Criar persona** e informe um nome, função e rota padrão. O avatar aceita um emoji. Fontes são caminhos existentes dentro da pasta do projeto. Nunca inclua chaves, senhas ou tokens nas instruções.
2. Salve e clique em **Ativar v1**. Repita para Principal, Arquitetura, Engenharia e QA. Há uma versão ativa por função no projeto. A versão anterior continua ativa depois de editar até você ativar a nova. É possível arquivar uma persona que não tenha versão ativa.
3. Em Engenharia, personalize backend, frontend e revisão se precisar. Uma área vazia usa a rota padrão. O ID de conta 0 indica a padrão. Um ID explícito precisa corresponder a uma rota de execução autorizada pelo operador do projeto.
4. Abra um card desse projeto e expanda **Orquestrar · Simulação e execução**. Escolha escopo, autonomia e cenário. O teto em dólares é opcional. Clique em **Simular**. A lista segue a ordem de dependências. Uma etapa bloqueada mostra o que precisa ser configurado.
5. Para testar, use um card de convites. Simule as duas áreas e depois apenas backend. Em **QA pede ajuste**, veja a correção e a repetição de revisão e testes. Em **Engenharia sem cota**, confira a alternativa definida ou o bloqueio.

N1 pede aprovações após escopo, contrato e entrega. N2, o padrão, pede aprovação do contrato e da entrega. N3 mantém a aprovação final. São indicações na prévia. A simulação não cria terminais, não executa comandos no projeto, não envia perguntas e não usa créditos.

A estimativa usa preços locais por modelo e uma hipótese fixa de 1.000 tokens de entrada e 500 de saída por etapa. Sem preço, a estimativa fica desconhecida. Com teto informado, a rota sem preço é descartada. O aviso de excesso compara a soma conhecida ao teto. Leituras locais de cota esgotada com reinício futuro podem excluir a rota padrão. A ausência de leitura não confirma disponibilidade. No piloto configurado, a prévia também lê o HEAD do Git para detectar mudanças da base.

### Cobertura dos provedores na Fatia 0

| Integração | O que foi exercitado | Limite atual |
| --- | --- | --- |
| Codex, Claude, Antigravity e Kiro | Montagem dos argumentos pelo adaptador e eventos de transporte simulado | Sem execução real, isolamento e medição por versão ainda precisam de validação |
| LiteLLM | HTTP local, fluxo de texto, medição e interrupção | Nenhuma chamada a uma conta paga |
| MCP | Servidor em memória por tentativa, escopo e repetição de entrega | Consulta e perguntas recebem funções locais, sem ligação ao chat do time |
| OpenTelemetry | SQLite e indisponibilidade do coletor OTLP | Instrumentação de etapa isolada, sem coletor externo em produção |

### Execução no piloto local

O botão **Iniciar execução** só aparece depois de uma prévia válida. O piloto roda em projetos Git locais sem vínculo com o servidor do time. Comece em um repositório descartável. O daemon de demonstração permanece em simulação.

**Preparar o projeto com LiteLLM**

Para usar CLIs ou APIs diretamente, veja a seção de rotas por persona abaixo. A configuração simples a seguir continua disponível.

1. Configure um serviço compatível com LiteLLM em um endereço IP de loopback com HTTP, rota `/v1/chat/completions`, streaming e retorno de uso. O serviço precisa aceitar requisições locais sem chave de provedor no Cockpit. Confira onde ele processa os dados. Um proxy local pode encaminhar conteúdo a um provedor externo e gerar cobranças.
2. Defina o mesmo modelo e a rota `litellm` com conta padrão para todas as etapas. Cadastre preços positivos de entrada e saída por milhão de tokens no Cockpit. Confira a política da empresa.
3. No diretório que contém o banco do daemon, crie `orchestration/<id-do-projeto>.json`. O número aparece no endereço da página do projeto. O campo `project` deve ser idêntico ao caminho cadastrado. Mantenha essa configuração fora do repositório.
4. Configure uma identidade por chave pessoal. Use uma chave aleatória longa e distinta por pessoa, com pelo menos 32 caracteres. Grave em `sha256` o resumo SHA-256 hexadecimal da chave sem quebra de linha. A pessoa digita a chave original no card. Os marcadores no exemplo são inválidos de propósito. O papel vem desse arquivo e é conferido pelo daemon em cada ação. A leitura do histórico continua acessível na interface local.

```json
{
  "project": "/caminho/para/convites",
  "endpoint": "http://127.0.0.1:4000/v1/chat/completions",
  "model": "modelo-do-piloto",
  "files": {
    "README.md": "read",
    "internal/invites.go": "back",
    "web/src/Invites.tsx": "front"
  },
  "signers": [
    {"name": "Ana", "role": "Tecnologia", "sha256": "<hash individual de Ana>"},
    {"name": "Bia", "role": "Produto", "sha256": "<hash individual de Bia>"},
    {"name": "Caio", "role": "Negócio", "sha256": "<hash individual de Caio>"}
  ]
}
```

Use até 40 arquivos de texto com no máximo 128 KiB somados. Os caminhos devem ser relativos ao repositório. Arquivos ocultos e links simbólicos não são aceitos. O modelo recebe objetivo, critérios, instruções da persona, histórico das etapas e conteúdo dos arquivos autorizados. A lista de fontes da persona restringe os arquivos lidos diretamente. Se vazia, valem os arquivos configurados no projeto. A área `read` permite apenas leitura. Engenharia pode criar arquivos ou substituir o conteúdo completo dos caminhos declarados para sua área. Não inclua segredos.

**Acompanhar a execução**

No card, escolha o cenário normal, um teto em USD, a autonomia e o escopo. Simule, confira os arquivos e use a chave de Tecnologia para iniciar. Se a configuração mudou, refaça a prévia. Um segundo início no mesmo card é recusado enquanto houver uma execução ativa.

O daemon cria um worktree em `worktrees/run-<id>` ao lado do banco, com um branch `orch/run-…` a partir do HEAD registrado. Mudanças não commitadas do checkout principal não entram nessa base. O histórico mostra etapa, responsáveis, decisões e custo. A reserva estimada considera o tamanho do pedido e até 4.096 tokens de saída. A medição depende da contagem fornecida pelo serviço. Uma chamada interrompida pode manter saldo reservado até conferência.

As perguntas bloqueantes aguardam resposta no próprio card. Responder a uma pergunta não aprova a entrega. A aprovação final exige Produto e Tecnologia em todos os níveis. Revise o worktree antes de aprovar. Se os arquivos autorizados mudarem enquanto uma aprovação estiver pendente, o daemon invalida a entrega. **Pedir ajuste** exige justificativa. A terceira reprovação de revisão ou QA pausa o fluxo.

**Pausar** impede o início da próxima etapa. **Cancelar** interrompe a chamada em andamento e preserva os arquivos. Após reinício durante uma etapa ou resultado incerto, confira o worktree e o consumo antes de cancelar e iniciar outra execução. As decisões pendentes sobrevivem ao reinício. Concluir a execução mantém o card e o branch para revisão humana. Não há commit, merge ou publicação automática.

**Limites do piloto** — por padrão, o QA faz análise estática. No Linux, também pode executar testes autorizados conforme a seção de QA isolado. Confira os testes que ficaram fora do escopo antes de aprovar. O piloto não abre terminais interativos nem encaminha perguntas para o chat do time. Não há aprovação por conta do servidor do time nesta versão.

### Rotas por persona · CLI e API direta

O LiteLLM é opcional. Em **Projeto → Sala da equipe**, escolha a modalidade de cada rota, o provedor, o modelo e a conta. A primeira rota é a principal. Use **Subir prioridade** para ordenar as demais. Salve a versão e ative-a. Uma equipe pode ter Principal no Codex, Arquitetura no Claude Code e QA em uma API direta.

**Autorização para troca automática**

- Toda alternativa de API começa bloqueada. Marque a autorização na própria alternativa se aceitar uma possível cobrança. Trocar modelo, conta ou provedor exige autorizar novamente. Uma rota de API promovida à primeira posição passa a ser a principal e será apresentada para confirmação no início da execução.
- Informe o teto em USD no card. O teto opcional de cada persona é cumulativo durante a execução, inclusive correções, mudanças de área e trocas de conta. O primeiro limite atingido interrompe o despacho. Uma cobrança já iniciada pode ultrapassar a reserva estimada. Os limites efetivos do provedor continuam valendo.
- A troca só ocorre antes da partida, por exemplo, se faltar o executável ou a chave, a cota estiver esgotada ou a política barrar a rota. Resposta interrompida, medição ausente ou saída inválida suspendem a execução para conferência. Não há nova chamada automática depois de um possível consumo.
- O histórico mostra as rotas usadas. A medição converte tokens em USD pelo preço do modelo. Em assinatura CLI, esse valor é uma estimativa de consumo equivalente, e não uma fatura da assinatura. Cadastre preços positivos para entrada e saída e preços de cache quando aplicáveis. Se o mesmo modelo tiver preços diferentes por provedor, use identificadores distintos no catálogo e no serviço.

**Configurar as rotas no daemon**

No arquivo `orchestration/<id-do-projeto>.json`, mantenha `project`, `files` e `signers` do exemplo anterior. Substitua os campos globais `endpoint` e `model` por uma lista `routes`. Cada combinação de provedor, modelo e conta é única por projeto. Este fragmento exemplifica quatro rotas. Ajuste caminhos e nomes conforme a instalação.

```json
{
  "routes": [
    {"provider":"codex","model":"modelo-codex","account_id":0,"binary":"/opt/bin/codex"},
    {"provider":"claude","model":"modelo-claude","account_id":2,"binary":"/opt/bin/claude","account_home":"/opt/contas/claude-equipe"},
    {"provider":"openai","model":"modelo-openai","account_id":7,"endpoint":"https://api.openai.com/v1/chat/completions","credential_env":"NOBRE_ORCH_OPENAI_EQUIPE"},
    {"provider":"ollama","model":"modelo-local","account_id":0,"endpoint":"http://127.0.0.1:11434/v1/chat/completions"}
  ]
}
```

A conta 0 é a padrão. Os demais números identificam contas de execução no arquivo deste projeto. Não reutilize tokens das contas de integração do GitHub ou Trello. Defina o valor de cada chave apenas no ambiente do daemon. No JSON indique só o nome da variável, com prefixo `NOBRE_ORCH_`. Reinicie o serviço se mudar o ambiente. A interface e o histórico não precisam do segredo. Use apenas servidores e executáveis de confiança. Revise as permissões em **Configuração → Empresas** antes de liberar uma API externa. O conteúdo autorizado, incluindo histórico, pode sair da máquina.

| Provedor | Endpoint ou transporte |
| --- | --- |
| `openai` | `https://api.openai.com/v1/chat/completions` |
| `anthropic` | `https://api.anthropic.com/v1/messages` |
| `gemini` | `https://generativelanguage.googleapis.com/v1beta/openai/chat/completions` |
| `azure` | `https://<recurso>.openai.azure.com/openai/v1/chat/completions`, com o nome da implantação como modelo |
| `ollama` | Loopback por IP, caminho `/v1/chat/completions` |
| `compatible` | URL completa terminada em `/chat/completions`, resposta JSON com uso de tokens |
| `litellm` | URL terminada em `/chat/completions`, fluxo SSE com uso de tokens |
| `codex`, `claude` | Executável absoluto em `binary`. Para conta específica, informe `account_home` absoluto |
| `agy`, `kiro` | Adaptador externo em `binary`, com `bridge` igual a `true` |

OpenAI, Anthropic, Gemini e Azure exigem `credential_env`. O transporte HTTP sem TLS só é aceito em IP de loopback. O cliente não segue redirecionamentos. A prévia exclui rotas incompatíveis com o cadastro do daemon.

**Transporte de CLI**

Codex e Claude Code são chamados em modo não interativo em diretório temporário com instruções na entrada padrão. Configure a conta da assinatura no próprio CLI. O daemon não injeta chaves de API do ambiente nesses processos. Verifique a forma de cobrança da conta selecionada no próprio provedor antes de iniciar. As opções disponíveis dependem da versão instalada. Codex usa JSONL e sandbox de leitura. Claude usa saída JSON e ferramentas desabilitadas. As alterações são aplicadas pelo Cockpit no worktree após validar o resultado.

Para Kiro e Antigravity, o operador precisa fornecer um adaptador executável. O Cockpit não presume compatibilidade com a saída interativa desses CLIs. O adaptador recebe na entrada padrão um objeto JSON com `model`, `prompt` e `maximum_micro_usd`. Se houver uma pasta de conta, recebe também `NOBRE_ORCH_ACCOUNT_HOME`. Ele deve respeitar o limite, executar de forma isolada, encerrar com sucesso e devolver somente JSON. Exemplo de saída para uma etapa de análise:

```json
{"result":"{\"summary\":\"Critérios conferidos\",\"outcome\":\"pass\"}","usage":{"input_tokens":120,"output_tokens":40}}
```

A validação automatizada usa servidores locais, respostas de contrato e subprocessos descartáveis. Valide a versão, o isolamento e a cobrança de cada provedor com um card de teste antes de adotar a rota em um projeto real.

Referências de integração consultadas para os formatos de requisição e endpoints — [OpenAI Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create), [Anthropic Messages](https://platform.claude.com/docs/en/api/messages/create), [Gemini com interface OpenAI](https://ai.google.dev/gemini-api/docs/openai), [Azure OpenAI v1](https://learn.microsoft.com/en-us/azure/ai-foundry/openai/api-version-lifecycle) e [Ollama com interface OpenAI](https://docs.ollama.com/api/openai-compatibility).

### QA executável em cópia isolada

No Linux, o operador do projeto pode incluir testes na etapa de QA. Sem `checks`, o card informa que o QA é estático. Com testes configurados, o Cockpit executa os testes antes da avaliação do modelo de QA. O modelo não escolhe comandos ou arquivos de teste.

No arquivo `orchestration/<id-do-projeto>.json`, acrescente os testes a `files` com permissão `read` e defina `checks`. Preserve os demais campos da configuração. Exemplo de fragmento para um projeto de convites:

```json
{
  "files": {
    "invites.py": "back",
    "test_invites.py": "read",
    "web/invites.js": "front",
    "web/invites.test.js": "read"
  },
  "checks": [
    {"file": "test_invites.py", "target": "back", "seconds": 15},
    {"file": "web/invites.test.js", "target": "front", "seconds": 20}
  ]
}
```

Use somente testes revisados e já presentes no commit de base. Cada teste tem uma área responsável pela correção. A prévia inclui os testes do escopo escolhido. Se o projeto exige testes e nenhum se aplica à área escolhida, o início fica indisponível. São aceitos até 12 testes, com prazo individual entre 1 e 120 segundos.

| Arquivo | Execução |
| --- | --- |
| `.py` | Python 3 e classes de teste do módulo padrão `unittest` |
| `.js`, `.mjs`, `.cjs` | Node com `--test` e relatório TAP |
| `_test.go` | Testes Go do pacote da pasta do arquivo, sem cgo e sem baixar módulos |

**Ambiente necessário.** O piloto foi validado em Linux com Bubblewrap, namespaces de usuário disponíveis e `prlimit` em `/usr/bin`. Também são necessários o Python em `/usr/bin/python3`, Node no PATH do daemon ou o SDK Go no GOROOT reconhecido pelo daemon, conforme o teste. O teste recebe uma cópia temporária de leitura dos arquivos declarados em `files` e espaço temporário para escrita. Inclua os módulos, fixtures e manifestos necessários no escopo. A cópia exclui o repositório Git e o restante do checkout. O ambiente não herda as variáveis do daemon e não tem acesso à rede externa. As restrições de arquivos do piloto continuam valendo. Essa etapa cobre testes pequenos e autocontidos, sem instalação de dependências e sem serviços externos.

**Interpretar o resultado.** O card registra nome, área, duração, horário e identificador da versão testada. A saída bruta não é enviada ao modelo. Uma falha interrompe a sequência de testes e devolve a etapa à área correspondente. Depois da correção, o motor repete a revisão e os testes aplicáveis, preservando a implementação da outra área. Na terceira reprovação, a execução pausa para intervenção. O histórico distingue versões anteriores da versão atual.

Se faltar o runtime, o arquivo de teste, o isolamento ou um resultado válido, ou se houver timeout, confira o ambiente antes de cancelar e iniciar novamente. O piloto não executa o comando diretamente no checkout como alternativa. O QA do modelo e as aprovações humanas continuam obrigatórios conforme a autonomia escolhida.

Para reproduzir a integração Linux com Go, Node e Python instalados:

```sh
NOBRE_TEST_BWRAP=1 go test ./internal/orchestrator/runner ./internal/api -run TestQA -count=1
```
