# NAC-158 · Plano de implementação da Fatia 0

[Especificação das fatias 0 e 1](../specs/2026-12-17-orquestrador-personas-design.md)

**Primeira entrega demonstrável** — após as tarefas 1 a 4, o usuário monta a equipe no projeto e simula um card de convites sem iniciar processos de agentes ou consumir créditos. As tarefas 5 a 7 validam a execução de uma etapa isolada em testes. A interface de produção permanece em prévia durante toda a fatia.

**Ordem** — 1 → 2 → 3 → 4. A 5 depende da 2. A 6 depende da 5. A 7 integra 4, 5 e 6. Executar em ordem numérica para priorizar a demonstração. Cada tarefa começa pelo teste do comportamento ausente e termina com os testes indicados e revisão do diff. Caminhos novos abaixo são propostas.

## 1. Persistir personas e ativação por projeto

- [x] Em `internal/store/personas_test.go` cobrir banco novo, atualização com projetos existentes e reabertura. A migração 042 parte da 039 (renumerada: a main usa 040 e 041 com o NAC-146 e o NAC-196). As migrações 043 e 044 acrescentam prévias e instrumentação.
- [x] Em `internal/domain` e `internal/store/personas.go` modelar personas, persona_versions e project_personas. Usar IDs de projeto do banco local e restringir acesso ao projeto na primeira entrega. Guardar função, nome, retrato opcional, instruções, fontes e rotas por área. Persistir apenas referências de conta. Criar índices únicos para revisão por persona e seleção por projeto e função.
- [x] Criar perfil e primeira revisão em transação. Ao editar, exigir revisão esperada, preservar a anterior e deixar a seleção ativa intacta até ativação explícita. Impedir seleção cruzada entre projetos e arquivamento de versão ativa sem desativação ou substituição.
- [x] Adicionar opção de orquestração desligada por padrão em `internal/store/settings.go` e no tipo Settings. Testar gravação e leitura sem afetar preferências existentes.

**Aceite** — `go test ./internal/store ./internal/domain`. Dois editores concorrentes geram uma revisão nova e um conflito. Um projeto sem equipe continua funcionando.

## 2. Validar e congelar a prévia do card

- [x] Em `internal/orchestrator/plan_test.go` criar fixture de convites com Maia, Theo, James e Nina. Injetar estado de política, cota, preços e base Git. O planejador puro não recebe executor, cliente HTTP ou terminal.
- [x] Em `internal/orchestrator/plan.go` gerar descoberta, arquitetura, engenharia por área, revisão, QA e resumo. Ordenar backend antes de frontend. Remover áreas ausentes e recalcular dependências. Usar N2 por padrão e a matriz de aprovações da especificação.
- [x] Validar funções, dependências, escopo, fontes, capacidades e caminhos, inclusive links simbólicos que saem da raiz. Diferenciar erro de estrutura de indisponibilidade temporária. Exibir rascunho incompleto com erros por campo. Nunca escolher silenciosamente uma conta fora das rotas.
- [x] Acrescentar migração de orch_plans e acesso em `internal/store`. Versionar a representação canônica, ordenar conjuntos e preservar ordem das alternativas. Incluir IDs estáveis, revisões, regras, critérios, orçamento, moeda e base no hash SHA-256. Excluir IDs de requisição e instantes de coleta. Persistir a prévia válida e implementar comparação para uso futuro na partida.

**Aceite** — `go test ./internal/orchestrator ./internal/store`. Mesma entrada com mapas em outra ordem produz mesmo hash. Trocar a revisão ativa, o escopo ou a base invalida a prévia. Ciclo e caminho externo falham. Preço desconhecido com teto obrigatório bloqueia a rota.

## 3. Expor cadastro e prévia na API local

- [x] Em `internal/api/orchestration.go` registrar no servidor local as rotas de personas e plans da especificação, seguindo `internal/api/config.go` e `internal/api/knowledge.go`. Expor a opção nas configurações. Recusar operações quando desligada, inclusive chamadas diretas.
- [x] Resolver projeto pelo card no servidor. Ler revisões, regras e dados de uso locais. Restringir a resposta a dados necessários para a tela. Rejeitar qualquer divergência de escopo entre rota e corpo.
- [x] Persistir chave de idempotência por projeto do usuário local, operação, hash do pedido e resultado na transação da mutação. Repetição igual retorna o resultado anterior. Cobrir acesso negado (403), conflito (409) e plano inválido (422) com diagnóstico por campo.
- [x] Em `internal/api/orchestration_test.go` exercitar criação → edição → seleção → prévia. Garantir que a API de início de execução continue indisponível e que nenhuma chamada de prévia despache trabalho.

**Aceite** — `go test ./internal/api ./internal/store`. Reenviar criação após perda de resposta não duplica o perfil. Acessar outro projeto não revela perfis, credenciais ou conteúdo do card.

## 4. Entregar sala da equipe e simulador no card

- [x] Em `web/src/api` criar tipos, cliente e consultas por projeto e card. Invalidar consultas após mutações. Em `web/src/pages/Config.tsx` expor a opção. Com ela desligada, ocultar entradas e evitar consultas extras.
- [x] Em `web/src/pages/ProjectPage.tsx` abrir a sala da equipe. Criar componentes em `web/src/pages/personas` para cadastrar, editar, comparar revisão ativa e mais recente, selecionar e substituir. Permitir acesso por teclado e identificar pessoas também pelo nome e função.
- [x] Em `web/src/pages/CardPage.tsx` abrir Orquestrar em modo de simulação. Mostrar escopo, autonomia, orçamento, etapas, dependências, rotas alternativas, estimativas e motivos de bloqueio. Mostrar custo desconhecido separadamente de zero. Usar a resposta do servidor como fonte das regras.
- [x] Reproduzir em testes os cenários do protótipo com respostas controladas para cota esgotada, CLI indisponível e devolução de QA. Marcar resultados hipotéticos como simulação. Não oferecer botão de execução real. Testar isolamento ao trocar de projeto e recuperação de 409 sem perder o formulário.

**Aceite** — `npm --prefix web test -- --run` e `npm --prefix web run build`. Demonstrar convites com as duas áreas e depois apenas backend. Confirmar que frontend desaparece, a equipe persiste após recarregar e o número de sessões e lançamentos permanece inalterado.

## 5. Instrumentar uma etapa isolada e controlar custos

- [x] Em `internal/orchestrator` definir ExecutionProvider, StepRequest, ExecEvent e executor falso. Validar sequência de eventos, cancelamento, prazo, entrega e encerramento incerto. O executor recebe somente o contexto permitido.
- [x] Em nova migração de `internal/store/migrations` criar registros de execução, etapa, tentativa, eventos, reservas, custos e spans da especificação. Impor uma execução ativa por card. Usar transação para verificar orçamento e reservar em unidades inteiras de moeda com escala documentada.
- [x] Integrar `internal/usage/cost.go` e `internal/store/planlimits.go`. Deduplicar eventos por origem e tentativa, converter totais acumulados em deltas e preservar reservas de medição pendente. Revalidar política, conta e cota antes de cada tentativa.
- [x] Criar trace por execução e spans de etapa, tentativa e ferramenta. Aplicar lista permitida de atributos antes de gravar ou exportar. Testar SQLite com exportador OTLP indisponível e dados sensíveis fictícios.

**Aceite** — `go test -race ./internal/orchestrator/... ./internal/store ./internal/usage`. Com 100 de teto, 60 gastos e 30 reservados, recusar 11. Entre duas reservas concorrentes de 10, aceitar só uma. Repetir uso sem duplicação. Queda do exportador preserva rastreamento local.

## 6. Integrar MCP e provedores sob testes de contrato

- [x] Criar suíte compartilhada em `internal/orchestrator/runner/providers_test.go` para capacidades, saída válida, erro de partida, cancelamento, evento duplicado, timeout e perda de fluxo. Separar teste simulado de validação real por versão instalada.
- [x] Implementar MCP local limitado à tentativa com consulta autorizada ao Second Brain, ask_human e submit_handoff. Testar expiração, troca de card e entrega repetida. Usar destino de perguntas em memória nos testes. Integração com chat e aprovação humana ficam na Fatia 1.
- [x] Adaptar um CLI por vez via `internal/agents/agents.go` e `internal/adapter`, com transporte de teste isolado. Ordem proposta para diagnóstico individual é Codex, Claude, Antigravity e Kiro. Testar com processos controlados. Registrar por driver quais capacidades foram verificadas. Bloquear execução incompatível ou sem isolamento.
- [x] Implementar driver de API compatível com OpenAI via LiteLLM usando servidor HTTP local de teste. Cobrir streaming interrompido, erros, medição e cancelamento. Impedir nova tentativa automática após efeito incerto.

**Aceite** — `go test ./internal/orchestrator/... ./internal/adapter/... ./internal/launch ./internal/agents`. A suíte cobre os cinco drivers sem credenciais reais. Manter desativada qualquer integração sem validação real e registrar o que falta validar.

## 7. Verificar o fluxo completo e documentar a entrega

- [x] Em `internal/e2e` usar banco temporário e pasta de projeto descartável de convites. Criar equipe, simular, trocar versão, recusar prévia obsoleta e validar a nova. Invocar a etapa falsa apenas pelo teste, fora da rota de prévia.
- [x] Conferir custo, trace e término dos processos de teste. Testar a opção desativada e as revisões preservadas em reabertura do banco. Verificar regressões na suíte de cards e terminais.
- [x] Documentar em `docs/manual.md` ativação, limites da simulação, estados indisponíveis e como desativar sem apagar dados. Registrar matriz de capacidades testadas por provedor e separar evidências simuladas das reais.
- [x] Rodar `go test ./...`, `npm --prefix web test -- --run`, `npm --prefix web run build` e `git diff --check`. Registrar resultados e limitações no NAC-158.

**Saída** — demonstrar a prévia local e uma etapa instrumentada isolada. A Fatia 1 assume o motor persistente, as aprovações por papel e a execução real dentro do card. A definição de destino para Negócio continua pendente antes de habilitar esse encaminhamento.


## Evidências e limites da implementação

- O projeto usa a opção local `orchestration`. A edição preserva a revisão em uso. A troca da seleção exige a versão ativa observada pelo cliente.
- A prévia usa o último identificador Git registrado no card, sem executar Git. O valor estimado assume 1.000 tokens de entrada e 500 de saída por etapa. O despacho real deverá conferir a base de trabalho e o saldo novamente.
- O cenário de convites foi exercitado no Chromium com API local, banco temporário e interface compilada. A suíte de integração mantém a cobertura do hash e do consumo com executor falso.
- O transporte dos quatro CLIs foi testado com subprocessos descartáveis. A montagem de argumentos usa os adaptadores existentes. Não há executor de CLI real habilitado. LiteLLM foi exercitado em servidor HTTP de teste. MCP usa funções de teste em memória.
- O coletor OTLP não recebeu dados reais. Os testes verificam a gravação local em caso de indisponibilidade. Os contadores de consumo no ledger estão em milionésimos de dólar.
- Para reproduzir neste ambiente, terminar o build web antes de `TMPDIR=/var/tmp go test ./...`. O Vite recria `web/dist` e o teste de setup precisa de uma pasta temporária fora de uma árvore Git.
