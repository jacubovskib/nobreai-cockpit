# NAC-158 · Papéis e chat do time no orquestrador

Hoje a execução só existe em projeto sem ligação com o servidor do time (`flow_config.go` recusa projeto ligado) e as decisões usam chaves locais do arquivo do daemon. O servidor do time conhece apenas `admin` e `membro`, e perguntas aceitam os destinos `product` e `dev`. A descida do servidor para o daemon ainda não existe neste branch nem na main: respostas a perguntas do dispositivo devolvem 409 (`msgDescida`). Ela está no branch `feat/sync-bidirecional-produto-eng` (NAC-146, não mergeado), que também traz a migração `007_inbox.sql`.

Este plano leva aprovações e perguntas ao servidor do time sem enfraquecer as regras da spec: o destino de uma mensagem nunca comprova papel, e resposta de chat nunca aprova gate.

## Pré-requisito

O branch `feat/sync-bidirecional-produto-eng` precisa estar na main antes das tarefas 3 e 4. As tarefas 1 e 2 só usam a subida, que já existe. Sem a descida, decisão e resposta tomadas no servidor não chegam à execução.

## Decisões propostas (aguardam o usuário)

- Papel de aprovação é um atributo próprio do membro no servidor do time, com conjunto fechado: Negócio, Produto e Tecnologia. Um membro pode ter mais de um. Só admin atribui. Não substitui `admin`/`membro` nem antecipa o RBAC configurável do NAC-152.
- A execução continua na máquina do engenheiro. O servidor do time guarda apenas o que precisa de decisão: gate, versão, hash da entrega e resumo por lente. Sem diff, prompt ou saída bruta.
- A decisão é tomada no servidor do time pelo membro autenticado e desce ao daemon pela descida do NAC-146. O daemon revalida papel, versão e hash antes de aplicar.
- Projeto sem ligação com o time mantém as chaves locais. Projeto ligado usa só o servidor do time. Os dois modos não se misturam na mesma execução.
- Nenhuma mensagem sai automaticamente para chat externo. Perguntas vão apenas ao servidor do time.

## Tarefas

1. **Papéis de aprovação no servidor do time.** Migração nova, numerada depois da `007_inbox.sql`, com papéis por membro, atribuição pelo admin na tela de membros e exposição em `/api/me`. Testar atribuição, remoção, membro removido e tentativa de não admin.
2. **Subir o gate pendente.** Ao entrar em espera, o daemon envia execução, etapa, papéis exigidos, versão, hash e resumo por lente. O servidor guarda um pedido por gate e versão. Reenvio é idempotente. Nova versão invalida o pedido anterior. Testar reenvio, versão nova e projeto não ligado.
3. **Decidir no servidor e descer ao daemon.** Tela de decisões pendentes com lente por papel. Aprovar ou pedir ajuste exige papel atual e o hash exibido. A descida entrega decisão, membro e papel. O daemon aplica com as regras existentes e recusa hash antigo, papel revogado ou decisão repetida. Testar a matriz N1 a N3 com dois membros, revogação entre a decisão e a descida e reinício do daemon.
4. **Perguntas bloqueantes pelo chat do time.** `ask_human` cria pergunta com ID estável: Produto vai para `product`, Tecnologia para `dev`, Negócio exige destinatário explícito com esse papel. Sem destinatário válido, a pergunta fica pendente com o motivo. A resposta desce, libera só aquela espera e nunca conta como aprovação. Testar resposta duplicada, autor sem papel e reenvio após desconexão.
5. **Liberar projeto ligado e documentar.** Remover a recusa a projeto ligado quando há papéis suficientes no time para os gates do plano. A prévia mostra quem pode aprovar cada gate. Atualizar o manual e rodar Go, Vitest, build e o ciclo completo com servidor do time em banco temporário.

## Fora deste plano

Lentes de leitura restritas pela API local, SSO, papéis customizados, notificação por e-mail ou chat externo e o piloto de autenticação (fatia 2, em N1).

## Riscos

- Mexe no servidor do time, que é compartilhado: a migração precisa ser aditiva e reversível por restauração de backup.
- A descida do NAC-146 leva cards e respostas; decisão de gate é um tipo novo nesse contrato e depende de como o branch for mergeado.
- O NAC-152 deixou em aberto o que deve conversar entre Produto e Engenharia e adiou RBAC configurável. Papel de aprovação por membro precisa ser confirmado para não conflitar com esse roteiro.
- Um engenheiro com os três papéis pode aprovar sozinho. Aceitável no piloto; registrar no histórico quando o mesmo membro assinar mais de um papel.
