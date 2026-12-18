# NAC-158 · Motor linear e decisões humanas

A execução começa por adesão explícita no daemon. A simulação continua independente. Primeira rota de execução via LiteLLM local com orçamento e uma área de arquivos delimitada. A autenticação das decisões usa identidades configuradas pelo operador do daemon enquanto o servidor de equipe não expõe papéis equivalentes. Nunca inferir papel a partir do destino de uma mensagem.

1. **Persistir o fluxo e as decisões**. Transições versionadas, uma execução ativa por card, resumo de cada etapa, aprovações vinculadas à entrega e devolução do QA. Testar concorrência, N1 a N3 e limite de correções.
2. **Executar etapas em worktree isolado**. Validar configuração, revalidar prévia e políticas, congelar base e equipe, aplicar apenas entregas estruturadas autorizadas. Suspender efeitos incertos e preservar diffs. Testar em repositório temporário.
3. **Integrar controle e histórico ao card**. Expor início, consulta, decisões e controle. Levar o estado persistido à interface. Testar autorização e bloqueios.
4. **Validar e documentar o piloto local**. Exercitar convites sem credenciais de produção. Rodar testes Go, Vitest e build. Documentar limites, configuração e retomada.

A integração de identidade e perguntas com o servidor do time requer mapeamento explícito de papéis. Manter a execução local independente de chat e não enviar mensagens externas automaticamente.
