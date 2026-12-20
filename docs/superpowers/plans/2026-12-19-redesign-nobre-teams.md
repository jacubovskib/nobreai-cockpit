# Redesign do Nobre Teams: do protótipo para a web do time (NAC-202)

Fonte do design: `docs/prototipo-nobre-teams.html` (CSS nas linhas 10–1250, marcação e JS depois).
Alvo: `web/src/team/` (bundle `team.html`). O Cockpit local (`web/src/app`, `web/src/pages`) não muda.

## Regras que valem para todas as tarefas

- Só dados reais. O protótipo usa dados simulados; o que não tem endpoint em `internal/team/api/server.go`
  nem hook em `web/src/team/queries.ts` fica de fora (lista em "Cortes"). Nada de mock na aplicação.
- Sem backend novo e sem dependência nova. Ícones em SVG inline (`web/src/team/icons.tsx`).
- Tokens do protótipo entram em `web/src/team/theme.css`, sob `.team-root[data-theme='dark'|'light']`.
  `web/src/styles/tokens.css` não muda (é do Cockpit local também).
- Estilo por classe CSS com prefixo `team-`; cada tela tem o seu arquivo em `web/src/team/styles/`.
  Evitar estilo inline novo e cores fixas em hex: usar os tokens, para o tema claro funcionar.
- Os testes atuais são o contrato de comportamento (318 passando). Manter papéis, rótulos e textos
  sempre que der; quando a marcação mudar de propósito, ajustar o teste na mesma tarefa e dizer o porquê.
- Permissões (`pode(...)`), erro de logout, estado da conexão e a caixa de entrada continuam existindo.
- Textos de interface em pt-BR. Abaixo de 760 px a tela continua usável.
- Verificação de cada tarefa: `pnpm -C web exec tsc --noEmit`, `pnpm -C web exec vitest run src/team`
  e, no fim, `pnpm -C web build`.

## Tarefas

1. Base e casca: `theme.css` (tokens escuro e claro), alternância de tema guardada no `localStorage`,
   primitivas em `ui.tsx` (botão, selo, avatar, painel, abas, barra de progresso, estado vazio), ícones,
   barra lateral nova, barra de topo (busca ⌘K, tema, caixa de entrada, Nova história) e a caixa de
   entrada em popover no lugar dos avisos de triagem empilhados. Paleta de comandos ⌘K sobre
   `/api/cards` e as rotas.
2. Sprint ativo: cabeçalho com resumo, quadro de quatro colunas com os cartões novos, filtros por
   responsável, épico e "com pergunta", modo lista, e o detalhe da história em gaveta (`?historia=KEY`)
   com botão de tela cheia para `/historia/KEY`.
3. Detalhe unificado: `Story` e `CardPage` com a mesma moldura (faixa de metadados, coluna principal,
   lateral), as duas URLs seguem funcionando.
4. Backlog e planejamento: lista com prontidão, sprint planejado, painel de refinamento, busca.
5. Assistente de produto: conversa, rascunho e retorno dos agentes em abas.
6. Board dos agentes e Time: cartões por agente com sinal ao vivo; Time em abas
   (geral, membros e convites, projetos, dispositivos).
7. Pulse do time (página inicial `/pulse`): só com o que `/api/sprint`, `/api/cards`, `/api/inbox` e
   `/api/cards/{key}/story` entregam: resumo do sprint, fila de perguntas para produto com resposta
   na própria tela, agentes ao vivo, progresso dos épicos e custo de IA contra o orçamento.
8. Telas de entrada (login, setup, convite, redefinir senha, dispositivo) e Nova história no visual novo.
9. Revisão final do branch, capturas de tela em escuro e claro, `make test`.

## Cortes (sem dado real hoje)

- Arrastar cartão entre colunas do Sprint: o estado de produto é calculado pelo servidor a partir do dev.
- Estimativa por IA simulada no Backlog: fica só o que `pedir_estimativa` já faz hoje.
- Cargo do membro e cor escolhida do avatar: a cor sai do id; cargo não existe no servidor.
- Simulações "ao vivo" do protótipo (agentes digitando, contadores animados).
- Histórico de velocidade e gráficos que não saem de `/api/sprint` e `/api/backlog`.
