# NobreAI OS

**O contexto do seu trabalho num lugar só, para você e seus agentes
entregarem mais rápido e mais barato.**

Cada entrega vira um card que guarda o objetivo, as decisões com o porquê, os
arquivos que importam, onde o trabalho parou e quanto custou. Quando você ou
um agente pega a tarefa, esse contexto já está lá: ninguém começa do zero nem
refaz o que já foi decidido.

O **Cockpit** é a interface do NobreAI OS: o board das entregas, os agentes
rodando agora, o custo de cada card e o que está esperando uma decisão sua.
Tudo roda na sua máquina.

![Board do Cockpit com os cards deste próprio repositório](docs/screenshots/board.png)

<sub>O board com os cards do desenvolvimento do próprio NobreAI OS, que é
gerenciado por ele mesmo.</sub>

## O que ele faz

- **Contexto que passa de uma sessão para outra.** Os hooks do agente
  registram prompts, arquivos editados, comandos e tokens; a skill ensina o
  agente a anotar decisões e onde parou. Outra sessão, ou outro agente,
  continua com `nobre resume NAC-7`.
- **Board que anda sozinho.** O card vai para Em andamento quando uma sessão
  pega a tarefa, para Pausado quando ela acaba e para Revisão quando o agente
  termina. Épicos, histórias, tarefas e bugs, com o épico seguindo as filhas.
- **Custo real de cada entrega.** Tokens e custo por sessão, card, projeto e
  agente, com limite diário e por card que pausa o agente antes de estourar.
- **O que precisa de você.** Perguntas em aberto, revisões e handoffs
  incompletos aparecem como "esperando você", para você entrar só onde a sua
  decisão é necessária.
- **Memória entre sessões.** Regras e aprendizados do projeto que valem para
  as próximas sessões de qualquer agente.

## Estado atual

Funciona com o **Claude Code**, **Kiro** (kiro-cli 3.1+), **Antigravity CLI (`agy`)** e **Codex CLI**, em
**Linux com systemd**, **macOS**, **WSL2** e **Windows 10/11 nativo**. Um daemon local
(`nobred`) escuta só em `127.0.0.1`, guarda tudo num banco SQLite e serve a interface web.

Para times, o **servidor do time** (`nobre-team`) roda à parte: o `nobred` de
cada dev sobe os cards dos projetos ligados, e o time acompanha o board dos
agentes, o backlog e o planejamento do sprint pela web.

Próximos passos: a importação do quadro do **Trello** já existe (só leitura); o
espelho nos dois sentidos vem a seguir, junto da integração com o **Jira** (em
construção), depois e-mail, Slack e Teams, e o resto do lado de produto
(sprint ativo, roadmap e relatórios).

## Instalação

Escolha o seu sistema (precisa do **Claude Code**, **Kiro**, **Antigravity CLI (`agy`)** ou **Codex CLI** instalado e autenticado):

### Linux

Requisitos: `systemd` do usuário ativo, `git` e `curl`.

```bash
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | sh
nobre ui       # abre o Cockpit em http://127.0.0.1:7420
```

O instalador baixa os binários da última release para `~/.local/bin`, configura os hooks/skills e ativa o serviço de usuário (`systemctl --user status nobred`).

### macOS

Requisitos: macOS (Apple Silicon ou Intel), `git` e `curl`.

```bash
curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | sh
nobre ui       # abre o Cockpit em http://127.0.0.1:7420
```

O instalador grava o `LaunchAgent` (`io.nobretech.nobred`) na sessão gráfica do usuário (logs em `~/Library/Logs/nobred.log`). Ao usar o botão **Continuar** pela primeira vez, autorize o `nobred` a controlar o Terminal em **Ajustes do Sistema → Privacidade e Segurança → Automação**.

### Windows (nativo)

Requisitos: Windows 10 (1809+) ou Windows 11, `git` e PowerShell (não precisa de permissão de Administrador).

```powershell
irm https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.ps1 | iex
nobre ui       # abre o Cockpit em http://127.0.0.1:7420
```

O instalador coloca `nobre.exe` e `nobred.exe` em `%LOCALAPPDATA%\nobreai-cockpit\bin`, adiciona a pasta ao `Path` do usuário e registra a tarefa agendada `\NobreAICockpit\nobred` no Task Scheduler (logs em `%LOCALAPPDATA%\nobreai-cockpit\logs\nobred.log`). Para controlar o daemon:

```powershell
nobre daemon status | start | stop | restart
```

### Windows com WSL2

Se seus repositórios e agentes rodam dentro do WSL2:

1. Habilite o `systemd` em `/etc/wsl.conf`:
   ```ini
   [boot]
   systemd=true
   ```
   Depois rode `wsl --shutdown` no PowerShell do Windows e reabra o terminal WSL.
2. Dentro do WSL2, instale normalmente:
   ```bash
   curl -fsSL https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.sh | sh
   nobre ui       # abre http://127.0.0.1:7420 direto no navegador do Windows
   ```
   *(Opcional: rode `loginctl enable-linger` para manter o daemon vivo entre sessões WSL. Se rodar no WSL2 e no Windows nativo ao mesmo tempo, defina `NOBRE_ADDR=127.0.0.1:7421` em um deles para evitar conflito na porta `7420`.)*

### Compilar do código-fonte

Precisa de Go (versão do `go.mod`), Node.js, pnpm e git.

- **Linux, macOS e WSL2:**
  ```bash
  git clone https://github.com/jacubovskib/nobreai-cockpit.git
  cd nobreai-cockpit
  make setup     # compila, instala em ~/.local/bin e configura hooks, skill e serviço
  nobre ui
  ```
- **Windows (PowerShell):**
  ```powershell
  git clone https://github.com/jacubovskib/nobreai-cockpit.git
  cd nobreai-cockpit
  pnpm -C web install; pnpm -C web build
  $bin = "$env:LOCALAPPDATA\nobreai-cockpit\bin"
  New-Item -ItemType Directory -Path $bin -Force | Out-Null
  go build -o "$bin\nobre.exe" ./cmd/nobre
  go build -o "$bin\nobred.exe" ./cmd/nobred
  & "$bin\nobre.exe" setup
  & "$bin\nobre.exe" ui
  ```

### Próximos passos

Depois da instalação, cadastre os preços dos modelos em **Configuração → Preços e moeda**,
rode `nobre project add` em cada repositório e trabalhe normalmente: o agente
cria e mantém os cards.

## Manual

Instalação pela release, uso no dia a dia, monorepos, referência completa do
comando `nobre`, atualização, desinstalação e problemas comuns estão em
[`docs/manual.md`](docs/manual.md).

| Para | Veja |
|---|---|
| Entender as peças (daemon, hooks, skill, board) | [Como funciona](docs/manual.md#como-funciona) |
| Instalar e configurar | [Instalação](docs/manual.md#instalação) e [Primeiros passos](docs/manual.md#primeiros-passos) |
| Comandos do `nobre` e do `make` | [Referência](docs/manual.md#referência-do-comando-nobre) |
| Montar o servidor do time | [Servidor do time](docs/manual.md#servidor-do-time) |
| Atualizar ou remover | [Atualizar](docs/manual.md#atualizar) e [Desinstalar](docs/manual.md#desinstalar) |
| Contribuir | [Desenvolvimento](docs/manual.md#desenvolvimento) |
| Algo não funciona | [Problemas comuns](docs/manual.md#problemas-comuns) |

## Licença

MIT. Veja [LICENSE](LICENSE).
