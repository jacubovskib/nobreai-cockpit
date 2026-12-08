# Kanban redondo: trabalhar com cards, épicos e tarefas sem tropeços (NAC-168)

Data: 2026-12-08. Card: NAC-168. Status: aprovada pelo usuário em 2026-12-08.

## Por quê

Nas palavras do usuário: "Primeiro, vamos deixar redondo o Kanban, quero que uma pessoa consiga trabalhar sem problemas com os cards, criando os épicos, tasks, precisamos estar 100% com essa funcionalidade." Vem antes de fechar a parte de produto e demonstrá-la.

Alvo: o Board do Cockpit local (`nobred`, web em `web/src`), não o board do servidor do time.

## Como está hoje (conferido em instância isolada, `main` a88f50a)

Funciona: criar épico e tarefa, "Nova filha" na página do épico, ligar tarefa a épico, agrupar e filtrar por épico e tipo, mover para Backlog, Pausado, Revisão e Concluído.

Falta:

1. Não existe excluir nem arquivar (nem tela, nem rota, nem CLI).
2. Mover para Em andamento sem sessão de agente é recusado (`patchCard` em `internal/api/cards.go`, `msgInProgressNeedsLive`).
3. O "+ Criar" da coluna não escolhe épico. O "Nova tarefa" só pede título, objetivo, projeto, tipo e épico. `POST /api/cards` já aceita os demais campos.
4. O painel lateral (`web/src/pages/board/CardDrawer.tsx`) não edita título, objetivo, critério de pronto nem épico. `PATCH /api/cards/{key}` já aceita todos.
5. O menu "⋯" do card só move.
6. O aviso de erro do Board fica na tela até o próximo movimento; a recusa de épico diz só "a coluna do épico segue as filhas", sem dizer o que é permitido.
7. O Overview conta épicos em "Cards em andamento", mas os ignora ao contar "sem sessão viva", e por isso diz "todos com sessão viva" quando não é verdade.

## Objetivos

- Uma pessoa cria, edita, move, arquiva e exclui cards, épicos e tarefas pelo Board, com ou sem agente.
- O board continua honesto: só diz "ao vivo" quando há sessão de agente.
- Nada de histórico ou custo se perde ao arquivar.

## Fora do escopo

Sprint, comentários, anexos, o board do servidor do time, levar arquivamento ou exclusão ao servidor do time, ações em lote e comandos novos de CLI.

## Abordagens consideradas

- **Completar as telas existentes (escolhida).** Acrescentar o que falta ao Board, ao painel lateral e à página do card. Menor risco ao que já funciona.
- **Refazer o Board com um editor único de card** (o mesmo componente para criar, painel e página). Mais elegante, bem mais demorado e arrisca regressões. Descartada por agora.

## Desenho

### 1. Em andamento manual (decidido pelo usuário)

- Pessoa pode mover um card não épico para Em andamento sem sessão, por arrastar, menu, painel ou página. A recusa atual sai.
- Ao entrar em Em andamento caem motivo de pausa, marca de handoff incompleto e bloqueio, como já acontece hoje.
- **Selo "manual"**: card não épico em Em andamento sem nenhuma sessão aberta ligada a ele. Mostra a pessoa responsável, se houver. É derivado do estado, sem campo novo. Aparece no card do Board, no painel e na página.
- Card cujo processo do agente morreu e está na carência (`pid_dead_at`) **não** é manual: continua com "processo encerrado há N min", o alerta e a contagem em "sem sessão viva", como hoje.
- Quando um agente se liga ao card, vira "ao vivo" e vale a regra atual: ao encerrar a sessão, o card vai para Pausado. Não se guarda que antes era manual (chamada de projeto: mais simples; a pessoa arrasta de volta).
- Card manual não entra em "sem sessão viva" no Overview. O sinal "parado" por falta de atividade continua valendo.
- Os textos que dizem que Em andamento exige sessão (rodapé do Board, dica da coluna, mensagens) são atualizados.

### 2. Arquivar e excluir

**Arquivar** (reversível):

- O card some do Board, da lista de Cards, do Overview, das telas de worktrees e do bloco de início de sessão do agente.
- Sessões, custo, decisões e arquivos ficam. Analytics e totais de custo continuam contando.
- Card com sessão viva não pode ser arquivado.
- Épico: arquivar leva as filhas junto, depois de uma confirmação que diz quantas são. Recusado se alguma filha tiver sessão viva. (Chamada de projeto.)
- Filha arquivada não conta para a coluna nem para o progresso do épico.
- Onde reencontrar: a lista de Cards ganha o filtro "Arquivados". A página de um card arquivado abre normalmente, avisa que está arquivado e oferece **Restaurar**.
- Restaurar devolve o card à coluna em que estava. Restaurar um épico traz de volta as filhas arquivadas junto com ele, não as arquivadas antes uma a uma, o que exige guardar essa origem. (Chamada de projeto.)
- Restaurar uma filha de épico arquivado restaura também o épico, sem as irmãs. (Chamada de projeto.)
- `nobre resume` de card arquivado é recusado com a instrução de restaurar pela web. (Chamada de projeto.)

**Excluir de vez** (irreversível):

- Só para card sem nenhuma sessão de agente e sem filhas (arquivadas ou não). Serve ao card criado por engano.
- Pede confirmação com a chave e o título.
- Apaga o card e o que pertence só a ele (pendências, decisões, arquivos, perguntas, labels).
- Cards que o apontavam como bloqueio perdem o bloqueio.
- **A chave excluída nunca é reutilizada.** Já vale hoje (`cards.id` é `AUTOINCREMENT`); falta só um teste que garanta.
- Quando não é permitido, a tela oferece Arquivar e diz por quê.

**Servidor do time:** arquivar e excluir são locais. Um card já enviado continua lá com o último estado conhecido, e a exclusão local não pode deixar a fila de sincronização com erro.

### 3. Criar e editar sem trocar de tela

- **"+ Criar"**: continua só na coluna Backlog, e passa a existir também no Backlog de cada raia quando o board está agrupado (hoje some ao agrupar). Pede título, tipo e épico. O épico vem preenchido quando o board está filtrado por um épico ou quando o "+ Criar" está na raia dele.
- **"Nova tarefa"**: formulário com título, projeto, tipo, épico, prioridade, pessoa, prazo, objetivo e critério de pronto. Só título e projeto são obrigatórios. Hoje é uma faixa apertada no topo; passa a ter espaço próprio (painel ou diálogo, à escolha de quem constrói).
- **Painel lateral**: edita título, objetivo, critério de pronto e épico, além do que já edita.
- **Menu "⋯"**: Editar (abre o painel), Mover para, Arquivar, Excluir.
- A página do card ganha Arquivar e Excluir.

### 4. Avisos claros

- Movimento recusado de épico mostra a regra: a coluna segue as filhas; só dá para concluir com todas concluídas, ou reabrir.
- O aviso de erro do Board some sozinho ou no próximo movimento que der certo.

### 5. Overview

"Cards em andamento" passa a contar só cards que não são épicos, o mesmo conjunto usado em "sem sessão viva". Com cards manuais, o subtítulo diz quantos são manuais.

## Restrições

- Migração nova numerada depois da maior no `main` no momento do merge. Hoje a maior é `034`; há outra sessão ativa no repositório, então conferir antes.
- Textos de interface em pt-BR.
- Funcionar em Linux, macOS e Windows como o resto do projeto.
- `make test` verde.

## Como saber que está pronto

Numa instância limpa, uma pessoa sem nenhum agente consegue: criar um épico; criar filhas pelo "+ Criar" e pelo "Nova tarefa"; editar título, objetivo, critério e épico pelo painel; levar uma tarefa de Backlog a Concluído passando por Em andamento; concluir o épico; arquivar e restaurar um card; excluir um card criado por engano e ver que o número não volta.

## Deixado para quem constrói

Formato do "Nova tarefa" (painel ou diálogo), como representar o arquivamento no banco, nomes das rotas e como organizar os componentes.
