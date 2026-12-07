# Várias contas do Claude por empresa, com troca ao chegar no limite (NAC-162)

Data: 2026-12-07 · Card: NAC-162 · Branch: `feat/contas-rotacao`

## Por quê

O limite de uso da conta do Claude da Bravonix acabou no meio do trabalho. O
usuário tem outra conta e quer seguir com ela sem parar a implementação nem
remontar o contexto à mão. Hoje cada empresa tem uma só conta
(`companies.claude_account`); trocar exige ir em Contas do Claude, religar o
projeto e reabrir o agente.

Junto veio um segundo problema: ao continuar um card com o Antigravity, abriu
uma janela do terminal do sistema em vez de um terminal da plataforma. No
Continuar, a opção "Padrão da plataforma" segue o `launch_mode` da
Configuração, que está em `terminal` (janela do sistema, confirmado em
`/api/settings`). O nome engana.

## Objetivos

1. Uma empresa tem uma lista ordenada de contas do Claude (principal +
   reservas).
2. Quando a conta em uso chega no limite configurado (padrão 90%, janela de 5h
   ou semanal), o Cockpit avisa, espera o turno atual terminar, faz o card ser
   atualizado ("Onde parei") e reabre o agente no mesmo card, já na conta
   reserva, para continuar a implementação.
3. O aviso dá para cancelar enquanto a troca não aconteceu.
4. No Continuar (e nos outros pontos que abrem agente), a escolha entre
   **Terminal da plataforma** e **Terminal do sistema** é explícita e lembrada.

## Não objetivos

- Retomar a mesma conversa na conta nova (`claude --resume` com histórico
  copiado). Fica para depois, se o pacote de retomada não bastar.
- Rotação de contas do Antigravity ou do Kiro (só o Claude tem contas).
- Fechar ou trocar a conta de terminais do sistema (o Cockpit não os controla).
- Limites em dinheiro (spend limit).

## Anti-objetivos (falha mesmo que funcione)

- Interromper o agente no meio de um turno e perder trabalho.
- Trocar para uma conta sem login, ou já no limite, e deixar o card parado.
- Ficar trocando de conta em ciclo (A → B → A) sem nenhuma ter zerado.
- O card terminar a troca sem "Onde parei" e sem registro de que a conta mudou.

## Decidido pelo usuário

- Limite configurável na Configuração, padrão **90%**.
- A troca espera o turno atual terminar ("espera o que está sendo
  implementado") e já continua.
- Aviso cancelável.
- Continuidade pela **opção 1**: o card é atualizado e o agente reabre na conta
  nova com o pacote de retomada (sessão nova).
- A escolha entre terminal da plataforma e do sistema precisa existir.

## Abordagens consideradas

1. **Reabrir com o pacote de retomada (escolhida).** Reaproveita o caminho do
   "recomeçar limpo" (`restart-clean` → `prepareContinue`/`runContinue`). Funciona
   com qualquer agente; o contexto novo não gasta a conta reserva relendo a
   conversa. Perde só o que não estiver registrado no card.
2. **Retomar a mesma conversa** copiando o `.jsonl` da sessão para a pasta da
   conta nova e abrindo com `claude --resume <id>`. Mantém tudo, mas depende do
   layout interno do Claude Code e consome muito limite da conta nova logo de
   início.
3. **Tentar 2 e cair em 1.** Dobra o código sem ganho que justifique agora.

## Como funciona hoje (base)

- Conta efetiva de um projeto: ligação do projeto → do pai → conta da empresa
  → padrão (`accounts.Registry.Effective`). O daemon grava o `contas.map`
  (pasta do projeto → pasta da conta) e o aplica como `CLAUDE_CONFIG_DIR` ao
  abrir terminais (`accounts.Apply`/`EnvMap`); o gancho do zsh lê o mesmo mapa.
- Leituras de limite: a status line do Claude manda `{session_id, config_dir,
  rate_limits}` para `POST /api/plan-limits`; a conta vira a chave
  `plan_limits.account` ("" = padrão). Há `resets_at` por janela e
  `Expired` calculado no servidor. Contas que nenhuma sessão usou não têm
  leitura (o refresh só coleta a cota do Antigravity).
- Fim de turno: `agentcore.turnEnd` pode segurar o turno (`HoldTurn`, que no
  Claude vira `{"decision":"block"}` no Stop). Ele sai cedo quando
  `ev.StopActive` (turno já segurado) ou sem captura completa.
- Terminal da plataforma ↔ sessão: o terminal guarda `CardKey` e `PID`;
  `SessionByPID` liga o PID à sessão (como em `terminal_chat.go`).
- Fim de sessão tem dois caminhos (gancho `sessionEnd` e `board.Reconcile` com
  processo morto); os dois precisam deixar o card retomável.

## Desenho

### 1. Lista de contas da empresa

- Migração **034** (031–033 estão em andamento no main, não commitadas; 028 é
  do branch do Jira): coluna `companies.claude_accounts` (JSON, lista ordenada
  de nomes). A migração copia `claude_account` não vazio para a lista. O código
  passa a ler a lista; o primeiro item é a principal. `claude_account` fica só
  por compatibilidade (escrita espelha o primeiro item) — *decisão do builder se
  remove de vez*.
- Validação: cada nome existe no cadastro (`Registry.Find`), sem repetição.
- Tela da empresa: lista "Contas do Claude" com adicionar, remover e subir/descer;
  a primeira aparece como "principal".

### 2. Configuração

- `domain.Settings.AccountSwitchPct` (int, padrão **90** em `DefaultSettings()`;
  0 = troca desligada; aceita 50–100). Sem migração (regra do projeto).
- Na Configuração: "Trocar de conta do Claude ao chegar em [90]% do limite
  (5h ou semanal)". Texto curto explicando que vale para empresas com mais de
  uma conta.

### 3. Conta ativa da empresa (proposta minha)

- A empresa tem uma **conta ativa**: a primeira da lista que está
  **disponível**. Disponível = tem login, abaixo do limite configurado nas duas
  janelas, e não está marcada como esgotada.
- Uma conta deixada por limite fica **esgotada até o `resets_at`** da janela
  que estourou (evita ciclo). Sem leitura nenhuma = conta livre (0%); se a
  primeira leitura na conta nova já vier acima do limite, ela fica esgotada e a
  troca segue para a próxima.
- Leitura com `resets_at` vencido conta como 0% naquela janela.
- Quando a conta ativa muda, o daemon regrava o `contas.map`: todos os projetos
  da empresa (e os shells com o gancho do zsh) passam a usar a nova. É o que
  faz o terminal reaberto já nascer na conta reserva sem caminho especial no
  Continuar.
- Volta para a principal: um verificador periódico (ex.: a cada minuto e no
  `resets_at` conhecido) recalcula a conta ativa; quando a principal volta a
  estar disponível, sessões **novas** voltam para ela. Sessões vivas não são
  trocadas de volta.
- **Projeto ligado direto a uma conta** (ligação do projeto ou do pai) fica
  fixo: não entra na rotação.
- Empresa com uma conta só: nada muda, só o alerta de limite que já existe.
- Login: no Linux, a conta tem login se existe `<pasta>/.credentials.json`
  (padrão: `~/.claude/.credentials.json`). Em outras plataformas, considerar
  logada — *decisão do builder, com teste da regra no Linux*.

### 4. Troca pendente de uma sessão

Disparo: uma leitura em `POST /api/plan-limits` deixa a conta X em uso
≥ `AccountSwitchPct` numa janela, e existe outra conta disponível na empresa.

- Toda sessão **viva** do Claude que usa a conta X, tem card e pertence a um
  projeto em rotação ganha uma **troca pendente** (em memória no daemon é
  aceitável; *builder decide se persiste*), com: conta de origem, conta
  destino, janela e percentual.
- Aviso publicado (SSE `plan`/`sessions`): faixa no tile e no painel do
  terminal, no card e um alerta (novo `Alert.Kind = "account_switch"`):
  > Conta **bravonix** em 91% do limite de 5h. Ao fim do turno, NAC-162
  > reabre na conta **nobretech**. [Cancelar troca]
- **Cancelar**: a sessão fica na conta atual até terminar; não recebe novo
  aviso pela mesma janela. A conta ativa da empresa muda mesmo assim (as
  sessões novas vão para a reserva).

### 5. Fim do turno → atualizar o card → reabrir

Executado no `TurnEnd` do Claude, **antes** do retorno cedo de `StopActive`:

1. Sessão com troca pendente e turno terminando:
   - Se o card não tem "Onde parei" depois da última edição da sessão
     (mesma regra de `SessionEditedAfter`), segura o turno **uma vez** com o
     pedido de handoff ("A conta vai trocar por limite. Registre onde parou com
     nobre note e encerre."). Essa retenção **substitui** as outras do
     `cardTurnEnd` naquele turno (não empilha).
   - Senão (ou já no turno segurado, `StopActive`), a troca é executada.
2. Execução (depois que o gancho do Stop respondeu — goroutine, nunca dentro
   do gancho):
   - Grava no card um evento/nota: "Conta trocada de bravonix para nobretech
     (limite de 5h em 92%)".
   - Se o agente não registrou "Onde parei", grava um automático com essa
     mesma frase e a última nota do card.
   - Fecha o terminal da plataforma da sessão (mesmo efeito do fechar com
     `remove=1`). Os dois caminhos de fim de sessão deixam o card pausado e
     retomável.
   - Abre de novo pelo caminho do Continuar: mesmo card, mesmo agente,
     `mode=background`, prompt de handoff padrão. A conta vem do `contas.map`
     já regravado. O terminal novo aparece no lugar do antigo na grade.
3. Falha ao abrir: o card fica pausado, aviso com "Continuar no card" (mesma
   mensagem de `restartLaunchFailed`).

**Quando o turno não pode ser segurado** (*decisões minhas*):

- Hoje não há detecção do erro de limite do agente (o Stop provavelmente não
  dispara quando a API recusa). Sem gancho novo nesta entrega: troca pendente
  + leitura **≥ 100%** + **60 s sem atividade** (mesmo com turno aberto) =
  troca sem segurar, com "Onde parei" automático. Um gancho `StopFailure` fica
  para depois, se esse caminho não bastar (exigiria reinstalar os hooks em
  todas as pastas de conta).
- Troca pendente e sessão parada sem turno aberto: a troca acontece depois de
  **60 s** (tempo para cancelar).

**Estados da troca pendente:** `pendente` → `executada`; `pendente` →
`cancelada`. Cancelada vale até a conta chegar a **100%**: aí o agente está
parado de qualquer jeito, e a troca é forçada com novo aviso ("Limite
esgotado, reabrindo em nobretech") — *decisão minha*, para não deixar o card
parado.

**Política da empresa:** `companyPolicyViolation` passa a aceitar qualquer
conta da lista da empresa (hoje compara com a conta única e seguraria os
prompts das sessões que ficaram na conta antiga). A conta de cada sessão sai
do `CLAUDE_CONFIG_DIR` que o gancho recebe.

### 6. Terminal do sistema

O Cockpit não fecha a janela. Sessões em terminal do sistema **não** recebem
a retenção de handoff no fim do turno (o agente pararia e nada reabriria).
Recebem só a faixa/alerta com o botão **Reabrir na plataforma**, que é o
recomeçar limpo com `mode=background`, já na conta ativa: desliga o card da
sessão antiga (a janela segue viva, sem card, na conta antiga) e abre o
terminal da plataforma no mesmo card. Nada é fechado automaticamente
— *decisão minha*.

### 7. Escolha do terminal ao abrir agentes

- Continuar (`ContinuePanel`): "Abrir em" vira **Terminal da plataforma**
  (`background`) / **Terminal do sistema (nova janela)** (`terminal`); "tmux (em
  breve)" continua desabilitado. Padrão: a última escolha (guardada no
  navegador), senão o `launch_mode` da Configuração. Sai o rótulo "Padrão da
  plataforma".
- `useRestartClean` hoje omite `mode` (segue a Configuração): passa a usar a
  mesma escolha lembrada. `TileRestart` e o Novo terminal já usam `background`.
- Configuração: o campo do `launch_mode` ganha os mesmos nomes ("Terminal da
  plataforma" / "Terminal do sistema") como padrão inicial.
- Não muda o valor salvo do usuário.

## Restrições

- pt-BR em toda a UI, mensagens e docs.
- O main tem mudanças não commitadas de outra frente (NAC-146) em
  `continue.go`, `terminals.go`, `pty/manager.go` e migrações 031–033. As
  migrações usam `PRAGMA user_version`: se a 034 entrar antes de 031–033, essas
  nunca rodam nos bancos já migrados. Este branch **só entra no main depois**
  das 031–033, com rebase sobre elas (base a combinar com o usuário).
- Settings sem migração; empresa com migração 034.
- Nunca editar worktrees de outras frentes.

## Testes esperados

- Seleção da conta ativa: ordem, limite, esgotada até `resets_at`, sem leitura,
  sem login, projeto fixo.
- `POST /api/plan-limits` acima do limite cria troca pendente só nas sessões
  certas; cancelar remove.
- `TurnEnd`: segura uma vez sem "Onde parei"; troca no turno seguinte; não
  empilha com o lembrete de handoff; fallback em 100%.
- Troca: fecha o terminal, card retomável nos dois caminhos de fim de sessão,
  terminal novo no mesmo card com `CLAUDE_CONFIG_DIR` da conta nova.
- Web: lista de contas da empresa, campo da Configuração, faixa com cancelar,
  "Abrir em" com as duas opções e a escolha lembrada.

## Fica com o builder

- Persistir ou não a troca pendente; remover ou não `claude_account`.
- Intervalo do verificador periódico.
- Detecção de login fora do Linux.
- Layout da faixa de aviso e do alerta, dentro do padrão visual existente.
- Como a grade troca o terminal antigo pelo novo (evento do servidor
  ligando os dois ids).

## Adendo 1 (2026-12-07, aprovado pelo usuário: "pode seguir com tudo")

1. **Troca recusada fica visível.** Falha antes de qualquer efeito (sem conta disponível, card aberto em outra sessão, limite de terminais, Continuar recusado) deixa a troca no estado `refused` com o motivo em `error`. A faixa continua, mostra o motivo e oferece **Tentar de novo** e **Dispensar**. Exceção: a conta de origem voltou abaixo do limite → a troca sai sem aviso (nada a fazer). Uma `refused` também some sozinha quando a origem volta abaixo do limite. Nova leitura acima do limite numa sessão com `refused` não duplica a troca.
2. **Esc fecha o turno** nos terminais da plataforma: um Esc sozinho (byte `0x1b` isolado na escrita, não sequência de seta) num terminal com sessão do Claude e turno aberto marca o turno como interrompido (evento) e o fecha; a regra de "60 s parada sem turno aberto" passa a valer. Terminal do sistema não é observável (e não troca sozinho).
3. **Sem corrida na grade.** Na troca, o terminal antigo é só encerrado (continua na lista como encerrado) até o novo existir; só então é removido da lista.
4. **Conta visível.** Cada terminal da plataforma guarda e mostra a conta do Claude com que abriu ("Conta: nobretech") no cabeçalho do tile e do painel. Empresas, Contas do Claude e Limites marcam a conta **ativa agora** de cada empresa.
5. **Cancelar no alerta do topo.** O alerta `account_switch` ganha **Cancelar troca** (plataforma) ou **Reabrir na plataforma** (sistema).
