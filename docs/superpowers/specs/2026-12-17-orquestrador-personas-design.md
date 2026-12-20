# NAC-158 · Orquestração por card com personas

Especificação proposta em 17/12/2026. Consolida o [plano original](../../plano-orquestrador.html) e a [sala da equipe](../../personas-e-orquestracao.html). Os nomes e rotas de exemplo são substituíveis. O HTML da sala é um protótipo local.

O usuário escolhe uma equipe no projeto, abre **Orquestrar** em um card, confere etapas e custos e inicia uma execução. Ao voltar ao card, consegue identificar quem trabalhou, qual versão foi avaliada, quanto foi consumido e quem precisa agir. Uma execução termina com evidências para revisão humana. Publicar, fazer merge e concluir o card continuam ações separadas.

## Fatia 0 · Equipe, prévia e execução instrumentada

### Do projeto à prévia

Em Projeto → Personas, cadastrar nome, retrato opcional, função, missão, instruções, fontes permitidas e rotas por área. Cada rota contém provedor, modelo, referência de conta, capacidades necessárias e alternativas ordenadas. Editar cria revisão imutável. Arquivar impede novas seleções e preserva o histórico. Exigir uma versão ativa por função para o fluxo completo.

| Função | Exemplo | Entrega e acesso máximo |
| --- | --- | --- |
| lead | Maia | Descoberta de produto, proposta e resumo em leitura |
| arch | Theo | Contratos e critérios técnicos em leitura |
| engineer | James | Alterações nos caminhos aprovados de backend ou frontend |
| qa | Nina | Testes permitidos e evidências sobre a revisão candidata |

Reviewer é uma etapa em leitura com rota própria, sem exigir uma quinta persona. O principal coordena e propõe. O daemon valida cada despacho. Instruções de persona nunca ampliam permissões.

A prévia local usa um modelo determinístico por escopo, sem abrir terminal, chamar API paga ou criar worktree. Propostas posteriores do principal passam pelo mesmo validador. Mostrar dependências, áreas, caminhos, entregas, critérios, rotas, limites e aprovações. Rejeitar ciclos, referências ausentes, caminhos fora da raiz, escopo sem executor e capacidades incompatíveis. Permitir salvar rascunho incompleto, indicando o campo a corrigir.

Congelar na prévia o card e seus critérios, revisões das personas, rotas, base Git, autonomia, orçamento e versão das regras. Calcular o hash da serialização canônica sem horários ou IDs aleatórios. Na partida, divergência exige nova prévia. Depois da partida, mudanças de perfil só afetam execuções futuras. Revogações de acesso e bloqueios de provedor valem imediatamente.

### Contrato de execução

Criar pacote Go interno de orquestração junto ao daemon. Reutilizar [registro](../../../internal/agents/agents.go), [adaptadores](../../../internal/adapter/adapter.go) e [lançamento](../../../internal/launch/launch.go). Manter terminais avulsos independentes. A fatia 0 exercita uma etapa isolada em testes de contrato.

- ExecutionProvider expõe Kind, Name, Capabilities e Run(ctx, StepRequest) retornando fluxo de ExecEvent ou erro de partida. Um driver por CLI (Claude, Antigravity, Codex, Kiro) e um de API compatível com OpenAI via LiteLLM. Habilitar cada rota só após validar suas capacidades reais.
- StepRequest identifica execução, etapa, tentativa, revisão, contexto permitido, diretório, ferramentas, prazo e limites. Resolver credenciais no despacho. Diferenciar execução interativa, saída estruturada, cancelamento, isolamento e medição. Se faltar isolamento obrigatório, bloquear. Saída interativa sem contrato verificável exige validação humana.
- Eventos têm sequência por tentativa, origem, trace e span. Normalizar início, ferramenta, mensagem, uso, artefato e um terminal done ou error. Canal fechado sem terminal deixa resultado incerto. Sucesso exige entrega validada, mesmo após saída com código zero.
- MCP local vincula a tentativa ao card e expõe consulta ao Second Brain autorizado, ask_human e submit_handoff. Validar identidade, escopo e validade da tentativa em cada chamada. Entrega contém revisão de entrada, resumo, caminhos, hashes, testes, resultados e pendências. Repetir a mesma entrega é idempotente. Conteúdo diferente sob a mesma chave gera conflito.

### Consumo e diagnóstico

Antes de despachar, conferir política do projeto, conta, cota recente e [PlanLimits](../../../internal/store/planlimits.go). Selecionar a primeira rota habilitada e compatível. Registrar a razão de cada descarte. Dados vencidos significam cota desconhecida. Com teto obrigatório, exigir preço e limite executável. Se nenhuma rota atender, suspender e mostrar o motivo.

Em uma transação, reservar o máximo da tentativa apenas se gasto confirmado + reservas abertas + nova reserva couber no orçamento. Guardar tokens por categoria, moeda, versão do preço e origem da medição. Distinguir custo informado, estimado e desconhecido. Deduplicar por tentativa e ID de origem, converter contadores acumulados em deltas. Liquidar a reserva com o consumo final. Manter pendente se a medição atrasar. Troca de conta preserva o gasto acumulado.

Um trace OpenTelemetry por execução, spans por etapa e tentativa, filhos por ferramenta ou comando. Persistir localmente em SQLite e exportar via OTLP quando configurado. Falha de exportação não interrompe a execução. Excluir segredos, prompts completos e saídas brutas da telemetria.

### Aceite da fatia 0

1. Prévia de convites com a equipe de exemplo gera o mesmo hash em duas chamadas e zero processos ou chamadas pagas. Editar James invalida a prévia antiga.
2. Rodar a mesma suíte por driver com respostas controladas para sucesso, cancelamento, capacidade ausente, perda de fluxo e evento duplicado. Validar cada integração real separadamente antes de anunciá-la disponível.
3. Com orçamento de 100 unidades, 60 gastas e 30 reservadas, rejeitar reserva de 11. Repetir evento de uso sem duplicar o saldo. Conferir o trace local com OTLP indisponível.

## Fatia 1 · Motor linear e aprovações

### Fluxo de referência

Para o card de convites, Maia descreve quem convida e os critérios de aceite. Theo especifica a API e o tratamento de duplicidade. James implementa servidor e depois interface no mesmo worktree isolado. O revisor lê o diff. Nina verifica sucesso, duplicidade e recusa. Maia consolida evidências e decisões no próprio card. Omitir áreas fora do escopo.

Persistir dependências como grafo acíclico, com uma tentativa em execução por vez. Usar uma base Git registrada e um worktree por execução. Só Engenharia escreve no código. Executar testes em ambiente descartável sobre o conteúdo candidato identificado por hash. Se a revisão mudar, descartar o aceite anterior e repetir as verificações afetadas.

| Autonomia | A · Após descoberta | B · Antes de escrever | C · Após revisão e QA |
| --- | --- | --- | --- |
| N1 Supervisionado | Negócio e Produto | Tecnologia | Produto e Tecnologia |
| N2 Guiado (padrão) | Escopo segue para B | Produto e Tecnologia | Produto e Tecnologia |
| N3 Autônomo | Dispensado | Dispensado | Produto e Tecnologia |

Registrar dispensas com a regra aplicada. Exigir todas as aprovações indicadas sobre a mesma versão. Vincular decisão a ator autenticado, papel, gate, revisão do plano e hash da entrega. Revalidar autorização no servidor. Alteração de escopo reabre desde A ou B conforme o nível. Alteração técnica reabre B quando exigido e invalida C. Um pedido de ajuste preserva a justificativa e volta à etapa responsável.

### Perguntas e papéis

A lente de Negócio mostra objetivo, impacto e dúvidas. Produto vê critérios e evidências funcionais. Tecnologia vê contrato, diff, testes e diagnóstico. Aplicar autorização também à leitura pela API.

O [servidor de cards](../../../internal/team/api/cards.go) aceita destinos product e dev. Proposta de compatibilidade para perguntas com destino product ou tech usa respectivamente product e dev e preserva a audiência original. Para business, exigir destino explícito autorizado antes de enviar. Sem mapeamento ou identidade verificável, manter pendente e informar o bloqueio. O lado de uma conversa não comprova papel de aprovação.

Correlacionar ask_human com a pergunta no Chat de Produto pelo ID estável. Pergunta bloqueante impede a próxima etapa dependente em qualquer nível. Resposta autorizada libera só essa espera. Pergunta informativa aparece no resumo. Resposta de chat nunca vale como aprovação de gate. Reenvio após desconexão mantém o mesmo ID.

### Estado, falhas e recuperação

- Estados da execução são preparada, em execução, aguardando decisão, pausada, em reconciliação, cancelada, falhou e concluída. Persistir motivo e próxima ação. Conclusão exige C aprovado sem bloqueios. Estados terminais preservam o histórico.
- Gravar intenção e reserva antes de iniciar o processo. Vincular sessão e processo à tentativa. Na retomada, conferir sessão, artefatos e efeitos antes de tentar novamente. Se incertos, manter em reconciliação para inspeção humana. Nunca relançar automaticamente uma escrita incerta.
- Pausar impede novos despachos. Cancelar sinaliza a tentativa ativa, confirma a parada e preserva diff e custos. Eventos tardios podem ajustar a contabilidade sem reabrir a execução.
- Falha antes da partida permite a próxima rota aprovada da mesma persona. Após efeitos externos, exigir reconciliação. QA reprovado devolve evidência à área responsável, cria nova tentativa de Engenharia e repete revisão e QA. Na terceira reprovação, pausar para intervenção. Não criar arestas de retorno no grafo.
- Na aba Orquestrador do card, mostrar etapa atual, persona, CLI e conta, acesso ao terminal, fila de decisões, linha do tempo, custo realizado e reservado, saldo e trace. Reabrir a página recupera o estado persistido.

## Persistência e fronteira HTTP propostas

Adicionar migrações incrementais em SQLite. Manter a funcionalidade desativada por padrão durante o piloto.

| Registros | Invariante |
| --- | --- |
| personas, persona_versions, project_personas | Revisão única por persona e seleção única por projeto e função |
| orch_plans, orch_runs | Configuração congelada e índice único parcial para uma execução ativa por card |
| orch_steps, orch_attempts | Etapa lógica separada de tentativas numeradas e sessões |
| orch_artifacts, orch_gates, orch_questions | Evidência versionada, decisão por papel e correlação de pergunta |
| orch_events, orch_spans, orch_cost_events, orch_reservations | Ordem por execução, rastreio e consumo deduplicado |

Na fatia 0 expor cadastro, versões e prévia. Na fatia 1 habilitar início e controle. Rotas relativas a /api.

| Operação | Resultado |
| --- | --- |
| GET ou POST /projects/{id}/personas | Listar ou criar perfil |
| POST /personas/{id}/versions | Gravar revisão |
| PUT /projects/{id}/personas/{role} | Selecionar revisão ativa |
| POST /cards/{key}/plans | Validar e devolver prévia com hash |
| POST /cards/{key}/runs | Iniciar pela revisão e hash confirmados |
| GET /runs/{id} e GET /runs/{id}/events | Estado e SSE retomável pelo último ID |
| POST /runs/{id}/decisions | Aprovar ou pedir ajuste com justificativa |
| POST /runs/{id}/actions | Pausar, retomar ou cancelar |

Exigir chave de idempotência nas mutações e versão esperada ao alterar estado existente. Repetição idêntica devolve o resultado original. Em uma transação, verificar versão, gravar a mudança e anexar evento. Retornar 403 para papel insuficiente, 409 para versão divergente ou execução concorrente e 422 para plano inválido.

## Aceite da fatia 1

1. Em repositório descartável, executar convites nos três níveis e verificar a matriz inteira. Em N2, nenhuma escrita antes das duas aprovações de B. Em N3, nenhuma conclusão sem ambas em C.
2. Enviar dois inícios concorrentes para o mesmo card. Observar uma execução e um worktree. Reiniciar o daemon durante B e conferir decisões preservadas, sem novo processo.
3. Simular resposta duplicada, ator sem papel, aprovação sobre hash antigo e dúvida bloqueante em N3. Só a resposta válida libera a dúvida. Nenhuma dessas mensagens aprova C.
4. Forçar indisponibilidade de CLI antes da partida e depois de uma escrita. Verificar alternativa no primeiro caso e reconciliação no segundo. Cancelar e conferir diff preservado.
5. Reprovar a interface, corrigir e repetir revisão e QA. Conferir tentativas, custo total e evidências da última revisão. Reprovar três vezes e verificar pausa.
6. Com a opção desligada, criar card e abrir terminal pelos fluxos existentes sem criar execução.

O piloto real de autenticação gerenciada e OIDC fica na fatia 2, em N1. Paralelismo por frente, integração de múltiplos worktrees e execução distribuída ficam fora destas duas fatias.
