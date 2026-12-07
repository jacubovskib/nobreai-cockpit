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

Funciona com o **Claude Code**, **Kiro** (kiro-cli 3.1+) e **Antigravity CLI (`agy`)**, em
**Linux com systemd**, **macOS**, **WSL2** e **Windows 10/11 nativo**. Um daemon local
(`nobred`) escuta só em `127.0.0.1`, guarda tudo num banco SQLite e serve a interface web.

Para times, o **servidor do time** (`nobre-team`) roda à parte: o `nobred` de
cada dev sobe os cards dos projetos ligados, e o time acompanha o board dos
agentes, o backlog e o planejamento do sprint pela web.

Próximos passos: integração com o **Jira** (em construção), depois e-mail,
Slack, Teams e Trello, e o resto do lado de produto (sprint ativo, roadmap e
relatórios).

## Começo rápido

Precisa de Go (versão do `go.mod`), Node.js, pnpm e git, além do Claude Code
ou do kiro-cli instalado e autenticado.

```bash
git clone https://github.com/jacubovskib/nobreai-cockpit.git
cd nobreai-cockpit
make setup     # compila, instala em ~/.local/bin e configura hooks, skill e serviço
nobre ui       # abre o Cockpit em http://127.0.0.1:7420
```

No **Windows nativo** (PowerShell, sem precisar de Admin):

```powershell
irm https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.ps1 | iex
nobre ui
```

No **WSL2**, ative `systemd=true` em `/etc/wsl.conf` e instale normalmente com `install.sh` (a interface abre direto no navegador do Windows em `http://127.0.0.1:7420`).

Depois, cadastre os preços dos modelos em **Configuração → Preços e moeda**,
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
