# Plano: Integração Produto ↔ Engenharia — descida bidirecional e login na UI (NAC-196)

## Objetivo
Fechar a integração bidirecional entre `nobre-team` (Produto) e `nobred` (Engenharia):
1. Cards atribuídos ao dev no Produto descem automaticamente para o board local nos projetos ligados.
2. Atualizações de produto (título, objetivo, pronto quando, classificação de itens, aprovações/devoluções) e respostas de perguntas (`nobre ask --produto`) voltam ao Cockpit local sem gerar loop de reenvio.
3. Perguntas feitas pelo Produto descem para o card local e a resposta do dev sobe de volta notificando Produto.
4. Quando o dev passa a trabalhar num card nascido no Produto, o `nobred` adota o card no servidor sem conflito (`409`).
5. Em **Configuração › Time** da UI local de Engenharia, o dev pode conectar/desconectar (Device Flow) e ligar/desligar projetos sem depender do CLI.

## Tarefas
1. Servidor e protocolo: `GET /api/sync/v1/cards`, adoção de cards vindos do Produto em `adoptCard` e resposta do dev em perguntas do Produto (`ServerID`).
2. Store local: migração `039_team_pull.sql` (`questions.server_question_id`) e `ApplyRemoteCard` sem ping-pong de outbox.
3. Syncer local: `Client.PullCards`, envio de `ServerID` no `BuildSnapshot`, `pullCards` no `tick` e testes ponta a ponta.
4. UI local (`Configuração › Time`): fluxo de login (Device Flow com código e link), logout e ligar/desligar projetos com prévia.
5. Documentação (`docs/manual.md`) e verificação completa (`make test`, `pnpm -C web build`, `GOOS=windows go vet ./...`).
