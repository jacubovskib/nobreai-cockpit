# NAC-158 · QA executável no piloto local

1. Isolar os testes no Linux com Bubblewrap. Executar apenas testes declarados pelo operador em arquivos de leitura. Usar cópia descartável sem rede, credenciais, Git ou escrita no checkout. Diferenciar falha de teste de indisponibilidade do ambiente.
2. Vincular o resultado à versão do código. A falha retorna à área responsável antes de chamar o modelo de QA. Preservar a outra área, repetir revisão e testes após correções e manter o limite de três reprovações.
3. Exibir escopo, duração, resultado e versão testada no card. Testar falha, sucesso, timeout, cancelamento e regressão. Documentar configuração e restrições.

Sem testes configurados, manter o QA estático identificado na tela. Se configurados, nunca substituir os testes por análise estática em caso de erro do isolamento.
