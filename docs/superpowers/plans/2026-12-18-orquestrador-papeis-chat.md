# NAC-158 · Papéis e chat do time no orquestrador

Hoje a execução só existe em projeto sem ligação com o servidor do time (`flow_config.go` recusa projeto ligado) e as decisões usam chaves locais do arquivo do daemon. O servidor do time conhece apenas `admin` e `membro`, e perguntas aceitam os destinos `product` e `dev`. A descida do servidor para o daemon ainda não existe neste branch nem na main: respostas a perguntas do dispositivo devolvem 409 (`msgDescida`). Ela está no branch `feat/sync-bidirecional-produto-eng` (NAC-146, não mergeado), que também traz a migração `007_inbox.sql`.

Este plano leva aprovações e perguntas ao servidor do time sem enfraquecer as regras da spec: o destino de uma mensagem nunca comprova papel, e resposta de chat nunca aprova gate.

## Pré-requisito

Cumprido em 19/12: a descida (NAC-196) entrou na main pelo PR #20.

## Decisões (aprovadas pelo usuário em 22/12)

- Papel de aprovação é um atributo próprio do membro no servidor do time, com conjunto fechado: Negócio, Produto e Tecnologia. Um membro pode ter mais de um. Só admin atribui. Não substitui `admin`/`membro` nem antecipa o RBAC configurável do NAC-152.
- A execução continua na máquina do engenheiro. O servidor do time guarda apenas o que precisa de decisão: gate, versão, hash da entrega e resumo por lente. Sem diff, prompt ou saída bruta.
- A decisão é tomada no servidor do time pelo membro autenticado e desce ao daemon pela descida do NAC-146. O daemon revalida papel, versão e hash antes de aplicar.
- Projeto sem ligação com o time mantém as chaves locais. Projeto ligado usa só o servidor do time. Os dois modos não se misturam na mesma execução.
- Nenhuma mensagem sai automaticamente para chat externo. Perguntas vão apenas ao servidor do time.

## Tarefas

1. **Papéis de aprovação no servidor do time (feita).** Migração `008_approval_roles.sql`, com papéis por membro, atribuição pelo admin na tela de membros e exposição em `/api/me`. Testar atribuição, remoção, membro removido e tentativa de não admin.
2. **Subir o gate pendente (feita).** O retrato do card leva execução, etapa, papéis exigidos e pendentes, versão, hash e um resumo único (a lente por papel fica para a tela da tarefa 3). Migração `009_orch_gates.sql`. A identidade do gate é execução, etapa e hash; a versão muda a cada aprovação parcial. Reenvio é idempotente e entrega nova encerra a anterior. O daemon não envia gate que o servidor recusaria, porque a recusa tiraria o card da fila.
3. **Decidir no servidor e descer ao daemon (feita, sem a lente por papel).** Tela de decisões pendentes que separa o que espera a pessoa do resto e mostra um resumo único a todos; a lente por papel (Negócio, Produto, Tecnologia vendo recortes diferentes) ficou adiada e não tem tarefa. Uma decisão que chega tarde não prende o papel: outra pode ser tomada. Aprovar ou pedir ajuste exige papel atual e o hash exibido. As decisões ficam em tabela própria, por gate e papel: `orch_gates` continua sendo o espelho do daemon, e o que falta é o pendente menos o já decidido. Descem por rota própria, no padrão de triagens e caixa de entrada (lista e confirmação), sem tocar em `RemoteCard` nem `ApplyRemoteCard`. O servidor confere o papel ao decidir e de novo ao entregar. O daemon casa por execução, etapa e hash, aplica com a versão local atual, uma vez por decisão, e confirma como vencida a que não se aplica mais, sem suspender a execução. Decisão de gate cujo dispositivo foi revogado, membro removido ou projeto desligado não aparece nem é aceita. Testar o endpoint no servidor e a aplicação no daemon sobre um fluxo em espera montado no banco.
4. **Perguntas bloqueantes pelo chat do time.** `ask_human` cria pergunta com ID estável: Produto vai para `product`, Tecnologia para `dev`, Negócio exige destinatário explícito com esse papel. Sem destinatário válido, a pergunta fica pendente com o motivo. A resposta desce, libera só aquela espera e nunca conta como aprovação. Testar resposta duplicada, autor sem papel e reenvio após desconexão.
5. **Liberar projeto ligado e documentar.** Remover a recusa a projeto ligado quando há papéis suficientes no time para os gates do plano. A prévia mostra quem pode aprovar cada gate. Em projeto ligado, cada pessoa inicia e pausa a parte da execução pela qual é responsável, e só o responsável pelo todo cancela (decisão do usuário em 22/12). A confirmar ao implementar: a parte é a etapa cujo papel a pessoa tem, e o responsável pelo todo é o responsável pelo card no time, dono do dispositivo onde a execução roda. Hoje pausar vale para a execução inteira; pausa por etapa é comportamento novo no motor. Só aqui existe execução em projeto ligado, então é nesta tarefa que entram a matriz N1 a N3 com dois membros, a revogação entre a decisão e a descida e o reinício do daemon. Atualizar o manual e rodar Go, Vitest, build e o ciclo completo com servidor do time em banco temporário.

## Fora deste plano

Lentes de leitura restritas pela API local, SSO, papéis customizados, notificação por e-mail ou chat externo e o piloto de autenticação (fatia 2, em N1).

## Riscos

- Mexe no servidor do time, que é compartilhado: a migração precisa ser aditiva e reversível por restauração de backup.
- O NAC-89 (`fix/sync-aprovacao-e-reaberto`, fora da main) usa a migração local 047 e altera `syncproto`, `ApplySnapshot` e `ApplyRemoteCard`. Este plano só acrescenta campos e rotas novas para reduzir o conflito.
- O NAC-152 deixou em aberto o que deve conversar entre Produto e Engenharia e adiou RBAC configurável. Papel de aprovação por membro precisa ser confirmado para não conflitar com esse roteiro.
- Um engenheiro com os três papéis pode aprovar sozinho. Aceitável no piloto; registrar no histórico quando o mesmo membro assinar mais de um papel.
