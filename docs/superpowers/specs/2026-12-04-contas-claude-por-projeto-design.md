# Contas do Claude por projeto — design

Card: NAC-101 · Data: 2026-12-04

## Intenção

O usuário tem uma conta pessoal do Claude e outra que a empresa fornece. Ele quer cadastrar as duas no Cockpit, usar as duas ao mesmo tempo e ligar cada projeto a uma delas. O motivo, nas palavras dele: **separar o pessoal da empresa e poder ter mais contas**. Por isso a separação precisa ser rígida: código da empresa não roda com a conta pessoal, nem o contrário, e isso vale também quando ele digita `claude` no próprio terminal, fora do Cockpit.

## Objetivos

- Cadastrar N contas de assinatura do Claude (Pro/Max/Team). Hoje são duas, mas o modelo aceita mais.
- Ligar cada projeto a uma conta. Os subprojetos herdam a conta do grupo.
- Os terminais do Cockpit abrem o Claude Code com a conta do projeto.
- O `claude` digitado no zsh, dentro da pasta de um projeto, usa a conta do projeto.
- Se uma sessão começar com a conta errada, o Cockpit recusa os prompts e explica o que fazer.
- Todas as contas ficam com o Cockpit integrado (hooks, status line, skill). As sessões de qualquer conta aparecem no board.
- O medidor de plano mostra uma linha por conta.

## Fora do escopo

- Uso por API (chave da Anthropic) e Bedrock. O usuário decidiu começar sem API. O modelo não deve fechar a porta (ver "Tipo" abaixo), mas nada de API entra agora.
- Contas para Kiro e Codex.
- Gancho para bash e fish. Só zsh, que é o shell do usuário e o padrão do macOS.
- Contas no servidor do time (nobre-team).
- Trocar de conta sozinho quando uma bater no limite.

## O que não pode acontecer (anti-objetivos)

- Uma sessão num projeto da empresa rodar com a conta pessoal sem ninguém perceber, ou o contrário.
- Credenciais do Claude no banco, nos logs ou nas respostas da API do Cockpit. O Cockpit só conhece o caminho da pasta de cada conta.
- Mudar o comportamento de quem não cadastrou nenhuma conta. Sem contas cadastradas, o Cockpit funciona exatamente como hoje.

## Como o Claude Code separa as contas

O Claude Code guarda login, configuração, histórico e `.claude.json` em `~/.claude`. Com `CLAUDE_CONFIG_DIR=<pasta>`, ele usa essa pasta no lugar. São duas pastas, dois logins, e os dois rodam ao mesmo tempo sem conflito.

**Risco a verificar ao vivo antes do resto (tarefa 1 do plano):** no macOS, o login vai para o Keychain. É preciso confirmar, na versão instalada do Claude Code, que duas pastas resultam em duas entradas separadas no Keychain. Faça login na conta B e confirme que a conta A continua logada. No Linux o login fica em `<pasta>/.credentials.json`, e isso também precisa ser verificado. Se o macOS não separar os logins, o design para e volta ao usuário.

## Abordagens consideradas

- **A) Uma pasta por conta, com a separação garantida dentro e fora do Cockpit.** Os terminais do Cockpit recebem `CLAUDE_CONFIG_DIR`, um gancho no zsh troca a conta pela pasta em que você está, e o hook do Cockpit recusa prompts quando a conta não é a do projeto. **Escolhida pelo usuário.**
- **B) Só os terminais do Cockpit trocam de conta.** É mais simples, mas um `claude` digitado no terminal dentro do repositório da empresa usaria a conta pessoal sem aviso. Isso quebra o motivo do pedido. Descartada.
- **Chaves de API por projeto.** Não serve para contas de assinatura. Ficou para depois, quando o usuário quiser API.

## Design

### Conta

```
Account { ID, Name, ConfigDir, Default bool, Kind }
```

- `Name`: um nome curto que o usuário escolhe ("pessoal", "empresa"), único.
- `ConfigDir`: caminho absoluto. A conta que usa o `~/.claude` de hoje guarda esse caminho, mas o Cockpit **não** define `CLAUDE_CONFIG_DIR` para ela. Assim ela continua idêntica ao que o usuário tem hoje.
- `Default`: a padrão é **sempre a conta do `~/.claude`** e não muda. É a usada por projetos sem conta e fora de projetos, tanto nos terminais do Cockpit quanto no zsh (o `unset` do gancho leva exatamente a ela). Na primeira conta cadastrada, o Cockpit cria antes a conta do `~/.claude` com o nome pedido ao usuário. Em cada máquina, ela recebe o nome de quem está logado no `~/.claude`: "pessoal" nesta, e talvez "empresa" no computador da empresa. **Minha decisão:** uma padrão que pudesse mudar faria o terminal do Cockpit e o zsh discordarem fora de projetos, e trocá-la levaria junto, sem aviso, todos os projetos sem conta. Para usar outra conta como base, liga-se a conta ao projeto ou ao grupo.
- `Kind`: só existe `"subscription"` por enquanto. O campo está aí para a API entrar depois sem migração de modelo.
- Banco: tabela `accounts`, com `projects.account_id` anulável (nil = herda do pai; projeto de topo nil = conta padrão), `sessions.account_id` e `plan_limits.account_id`. A migração recebe o próximo número livre **depois** das que estão em branches abertos (hoje a 028 está reservada pelo `feat/jira-fatia-1`). Confira com `git worktree list` na hora.
- Pastas novas vão por padrão em `~/.nobre/contas/<nome>`. O `nobre conta add` aceita `--pasta` para usar outro lugar.

### Cadastro: tudo pela tela, e o CLI como alternativa

**Decisão do usuário:** tudo pode ser feito pela tela. Na criação, ele escolhe entre começar vazia ou selecionar o que copiar de outra conta.

Fluxo "Adicionar conta" na Configuração › Contas:

```
Adicionar conta                                    passo 1 de 3
  Nome   [empresa        ]
  Pasta  [~/.nobre/contas/empresa]   (pode mudar)

Começar com                                        passo 2 de 3
  (•) Vazia: só o Cockpit integrado
  ( ) Copiar de [pessoal ▾] o que eu marcar:
        [x] CLAUDE.md global
        [ ] settings.json   ⚠ leva env, permissões e modelo da outra conta
        [x] Skills    ▸ 12   (abre a lista, uma por uma)
        [x] Plugins   ▸ 8    (abre a lista, um por um)
        [ ] Agents    ▸ 3
        [ ] Commands  ▸ 5
      Nunca copiamos: login, histórico, memórias.

Login                                              passo 3 de 3
  ┌ terminal do Cockpit: claude (conta empresa) ──────────┐
  │ faça /login e escolha a conta da empresa              │
  └───────────────────────────────────────────────────────┘
  Status: aguardando login…  →  logada ✓
```

- **Passo 1:** cria a pasta (0700) e instala nela hooks, status line e skill do Cockpit, igual ao `nobre setup` faz no `~/.claude`.
- **Passo 2:** a cópia é por categoria. Skills, plugins, agents e commands também abrem a lista de itens, um por um. **Minha decisão:** a lista é por item porque foi o que o usuário pediu ("selecionar o que ele quer adicionar"), e categorias inteiras costumam trazer coisa pessoal junto. Regras:
  - O `settings.json` copiado perde as entradas do Cockpit, que são reinstaladas pelo passo 1. O aviso dele sempre aparece.
  - Plugins guardam caminhos absolutos da pasta de origem (`installed_plugins.json`, `known_marketplaces.json`). A cópia reescreve esses caminhos para a pasta nova. Copiar um plugin leva junto o marketplace dele.
  - Nunca copia `.credentials.json`/login, `projects/` (histórico e memórias), `.claude.json` nem caches.
  - Também é possível copiar mais itens depois, pela tela da conta ("Trazer de outra conta…"), com as mesmas regras.
- **Passo 3 (automático):** **decisão do usuário:** o login roda sozinho assim que a conta é adicionada, sem botão nem ação a mais. Ao criar a conta, o daemon já abre um terminal do Cockpit rodando `claude auth login --claudeai` com o `CLAUDE_CONFIG_DIR` da conta, e a tela o mostra embutido. O usuário só faz o login no navegador. A tela acompanha o status até "logada" e fecha o terminal sozinha. O mesmo vale para o `nobre conta add`, que roda o login no próprio terminal logo depois de criar. "Refazer login" na tela da conta continua existindo para quando o login expirar.
- Remover conta pela tela: recusa se algum projeto usa a conta e nunca apaga a pasta, só o cadastro. A tela diz onde a pasta ficou.
- Não existe trocar a conta padrão (ver `Default`).

O CLI faz o mesmo, para quem prefere o terminal: `nobre conta add <nome> [--pasta] [--copiar-de <conta> --itens <lista>]`, `nobre conta list`, `nobre conta login <nome>`, `nobre conta rm <nome>` e `nobre conta usar <nome>` (liga a pasta atual a uma conta). A tela e o CLI usam as mesmas rotas do daemon.

### Tela de Configuração

```
Configuração › Contas
  pessoal  (padrão)  ~/.claude               logada   2 projetos
  empresa            ~/.nobre/contas/empresa logada   1 projeto
  [+ Adicionar conta]   → fluxo de 3 passos acima

Configuração › Projetos
  nobreai-cockpit     Conta: [pessoal ▾]
  cliente-x (grupo)   Conta: [empresa ▾]
    api               Conta: herda (empresa)
```

- A tela cria, loga, copia itens, remove contas e muda a conta do projeto.
- Trocar a conta de um projeto que tem sessão viva vale para as próximas sessões. A sessão viva passa a ser recusada (ver "Recusa").
- "Logada" vem de `claude auth status --json` rodado com a pasta da conta. Funciona no Linux e no macOS. Só `loggedIn`, `email`, `orgName` e `subscriptionType` saem do daemon, e o e-mail e a organização aparecem na tela para o usuário confirmar qual conta é qual. O Cockpit nunca lê o arquivo de login.

### Terminais do Cockpit

- O `terminalEnv` (`internal/api/terminals.go`) resolve a conta pela pasta do terminal: o projeto que contém a pasta, depois a conta do projeto ou do pai, e por fim a padrão. Se não for a conta do `~/.claude`, define `CLAUDE_CONFIG_DIR`.
- Vale para todos os caminhos que abrem o Claude: Novo terminal, `nobre run`, Continuar/retomada (incluindo o script do Terminal.app no macOS) e o executor da pergunta do Conhecimento (`internal/knowledge/runner.go`), que usa a conta do projeto quando há um e a padrão quando não há.

### Gancho no zsh

- `nobre shell-init zsh` imprime uma função para o `~/.zshrc` (`eval "$(nobre shell-init zsh)"`). Ela roda em `chpwd` e na abertura do shell.
- Pela tela: a Configuração › Contas mostra se o gancho está ativo e tem um botão "Ativar no zsh". O botão acrescenta ao `~/.zshrc` um bloco marcado (`# >>> nobre contas >>>` … `# <<< nobre contas <<<`), só depois de confirmação, sem duplicar e com remoção pelo mesmo botão. A tela avisa que o gancho só vale para shells abertos depois disso. Enquanto o gancho não estiver ativo e houver mais de uma conta, a tela mostra um alerta: sem ele, o `claude` digitado no terminal usa sempre a conta padrão (a recusa ainda pega o erro).
- O Cockpit mantém um arquivo de mapa `~/.config/nobreai-cockpit/contas.map` (linhas `<pasta do projeto>\t<pasta da conta ou vazio>`) e o reescreve sempre que contas ou ligações mudam. A função faz a busca pelo prefixo mais longo em zsh puro, sem abrir processo e sem chamar o daemon. Trocar de pasta continua instantâneo, mesmo com o nobred parado.
- Dentro de um projeto com conta diferente da do `~/.claude`, faz `export CLAUDE_CONFIG_DIR=…`. Fora de projetos, ou em projeto da conta do `~/.claude`, faz `unset`, mas só se o valor atual foi o gancho que definiu. Um `CLAUDE_CONFIG_DIR` que o usuário exportou à mão não é mexido.
- Worktrees em `.worktrees/*` estão dentro da pasta do projeto e herdam a conta pelo prefixo. Worktrees fora da pasta do projeto ficam a cargo do builder, que pode resolver pelo `git rev-parse --git-common-dir`.

### Como o Cockpit sabe a conta de uma sessão

- O hook (`nobre hook …`) e a status line (`nobre statusline`) rodam como filhos do `claude` e herdam o `CLAUDE_CONFIG_DIR` dele. Os dois mandam esse valor (vazio = `~/.claude`) junto do evento e da leitura de limites.
- O daemon associa o valor a uma conta pela pasta. Uma pasta desconhecida não quebra nada: a sessão fica com `account_id` nulo e aparece um alerta de "conta não cadastrada".
- Sem nenhuma conta cadastrada, nada disso muda o comportamento atual.

### Recusa por conta errada

- No `UserPromptSubmit`, se a conta da sessão não é a conta do projeto da sessão, o hook responde `{"decision":"block","reason":…}`. Exemplo de motivo: "Este projeto usa a conta empresa e esta sessão está na conta pessoal. Saia e abra o claude de novo nesta pasta (com o gancho do zsh a conta troca sozinha) ou mude a conta do projeto na Configuração."
- Não recusa sessões fora de projetos, nem sessões de conta não cadastrada quando o projeto está na conta padrão.
- O card da sessão recebe uma nota do bloqueio para que ele apareça no board.
- O hook não pode travar o Claude se o daemon não responder. Em caso de falha de comunicação, deixa passar (comportamento atual dos hooks) e registra.

### Integração por conta

- O `nobre setup`, a instalação de hooks, status line e skill (`internal/adapter/claude/install.go`) e o monitor de integração (`internal/integration/monitor.go`) passam a percorrer todas as contas, não só o `~/.claude`. Os alertas dizem de qual conta é o problema ("Os hooks do Cockpit sumiram da conta empresa").
- A desinstalação também percorre todas as contas.

### Medidor de plano

- `plan_limits` passa a ter `account_id`. O cabeçalho mostra uma linha por conta (nome, 5h e 7d), e o tile do terminal continua mostrando só o contexto. Com uma conta só, a tela fica igual à de hoje.
- O alerta de limite diz a conta: "A conta empresa passou de 90% na janela de 5h".

## Decisões do usuário

- Separar pessoal e empresa, com espaço para mais contas.
- Abordagem A (separação dentro e fora do Cockpit, com recusa).
- Só contas de assinatura. API fica para depois.
- Tudo pode ser feito pela tela, incluindo criar a conta e fazer o login.
- Na criação, escolher entre conta vazia ou selecionar o que copiar de outra conta.
- O login roda sozinho, sem ação a mais, quando uma conta é adicionada.

## O que fica com o builder

- O formato exato das rotas da API e dos comandos internos.
- O texto final das mensagens, seguindo o tom das mensagens atuais do Cockpit.
- A ordem das fatias no plano. A verificação do Keychain vem primeiro.
