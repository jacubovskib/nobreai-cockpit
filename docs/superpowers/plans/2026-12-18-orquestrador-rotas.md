# NAC-158 · CLI e API na mesma equipe

1. Validar rotas e orçamento por persona. Cada alternativa de API exige autorização explícita no perfil e um teto na execução. Conferir cenários de cota esgotada e perfis antigos.
2. Ligar provedores ao executor. Reutilizar LiteLLM, aceitar API direta e transporte de CLI isolado por projeto. Revalidar a rota no despacho. Nunca repetir após efeito incerto.
3. Expor configuração e custos no card. Mostrar modalidade, modelo, conta, prioridade e autorização. Manter credenciais fora da interface de personas.
4. Exercitar uma equipe mista em ambiente descartável. Validar os limites, medir os custos e documentar configuração e restrições.
