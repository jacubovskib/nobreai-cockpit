# Trocar a conta de um terminal sem perder o contexto (NAC-191)

Data: 2026-12-11 · Branch: `feat/troca-manual-de-conta`

## Por quê

Num projeto com mais de uma conta do Claude habilitada, o usuário precisa mudar a
conta de um terminal e continuar a implementação. Pedido dele: a troca atualiza o
card e a memória, e a conta nova tem "o contexto para seguir a implementação
corretamente". Hoje a troca só é automática (por limite, NAC-162), o destino é
calculado, abre conversa nova com o pacote de retomada e a memória do Claude fica
presa na pasta da conta antiga.

## Objetivos

1. Escolher a conta de destino num terminal da plataforma, quando quiser.
2. A conta nova continua **a mesma conversa**.
3. O histórico levado é tratado para não carregar o desnecessário.
4. Card atualizado e memória do projeto valendo nas duas contas, ida e volta.

## Não objetivos

Contas de outros agentes; fechar ou assumir terminais do sistema; resumir o
histórico com um modelo; rever as regras de oferta da troca automática.

## Anti-objetivos (falha mesmo que funcione)

- Perder ou sobrescrever a conversa original ou um arquivo de memória.
- Interromper o agente no meio de um turno.
- Deixar o card parado sem terminal porque a retomada falhou.
- Contar duas vezes o custo da conversa copiada.

## Abordagens

- **A. Mesma conversa na conta nova (escolhida pelo usuário, com histórico
  tratado).** Contexto fiel e não depende de a conta antiga responder. Gasta mais
  na primeira resposta e depende do formato interno do Claude Code.
- B. Conversa nova com resumo escrito pelo agente. Barata, mas perde o que não
  for escrito e falha com a conta em 100%.
- C. O usuário escolhe A ou B na hora. Mais código e testes.

## Decidido pelo usuário

Abordagem A, com tratamento do histórico. A troca atualiza card e memória.

## Verificado em 2026-12-11

Conversa descartável (haiku, com bloco de pensamento) criada na conta padrão,
copiada para `<outra conta>/projects/<slug>/<id>.jsonl` com o resultado de uma
ferramenta trocado por um marcador, retomada com `claude -p --resume <id>`: a
conta nova respondeu com o contexto e **manteve o mesmo `session_id`**. Não
testado: conversa compactada, subagentes, modo interativo.

Nas 5 maiores conversas deste projeto, depois da última compactação, os
resultados de ferramenta são cerca de 85% do conteúdo de mensagens.

## Desenho (decisões minhas, salvo onde dito acima)

### Onde se pede
- O texto "Conta: X" (tile, painel, modo foco) vira um seletor com as outras
  contas da lista da empresa do projeto, com o uso de cada uma. Conta sem login
  aparece desabilitada; conta acima do limite pode ser escolhida, com aviso.
- Sem seletor: projeto com ligação própria, empresa com uma conta só, outro
  agente, terminal do sistema (esse segue só com o "Reabrir na plataforma") e
  terminal aberto com `nobre run` (a troca encerraria o agente na janela do
  usuário; reconectar o CLI ao terminal novo fica para depois).
- Vale **só para aquele terminal**. A conta ativa da empresa e o `contas.map`
  não mudam, então o novo terminal precisa receber a conta por fora do mapa.
- Terminal sem card também pode trocar (sem a parte do card).

### Quando acontece
- Sem turno aberto: na hora. Com turno aberto: ao fim do turno, com faixa para
  cancelar. Esc já encerra o turno em terminal com card; estender isso ao
  terminal sem card (`terminal_esc.go` o ignora hoje).
- A confirmação avisa que comandos e subagentes em segundo plano são
  encerrados junto com o terminal antigo.
- A troca manual não depende do limite configurado, funciona com a troca
  automática desligada e não é descartada por a origem estar abaixo do limite.
- Se há troca automática pendente na sessão, a escolha manual a substitui.
- Quem escolhe à mão uma conta acima do limite não é tirado dela pela troca
  automática até ela chegar a 100% (mesma regra da troca cancelada).

### Levar a conversa
- Copiar da pasta da conta de origem para a de destino o `.jsonl` da sessão e a
  pasta `<id>/` ao lado dele, se existir. O terminal reabre no **mesmo
  diretório** da sessão (o slug depende dele) com `--resume <id>`.
- A origem nunca é alterada. Se o destino já tem esse id (volta A→B→A), guardar
  o arquivo anterior antes de gravar.

### Tratamento do histórico (só na cópia)
- Descartar o que é anterior à última compactação (o resumo dela fica).
- Trocar resultados de ferramenta maiores que 2 KB, e imagens, por um marcador:
  "saída omitida na troca de conta; leia de novo se precisar". Também a cópia
  `toolUseResult`.
- Manter inteiros: os 20 resultados mais recentes, os relatórios de subagentes,
  todas as mensagens do usuário e do agente, as chamadas de ferramenta (com os
  argumentos) e os blocos de pensamento.
- Registros que não vão para o modelo (telemetria de requisição e afins) só saem
  se um teste mostrar que a retomada continua funcionando sem eles.
- Linha que o tratador não reconhece é copiada como está.

### Card e memória
- O Cockpit grava no card o evento "Conta trocada de X para Y".
- A conta **nova**, que tem o contexto, recebe como primeiro pedido: registrar
  `nobre note` com onde parou, gravar na memória o que vale guardar e continuar.
  Assim funciona mesmo com a conta antiga em 100%.
- A memória do projeto (`projects/<slug>/memory/` de cada conta) passa a ser uma
  só entre as contas que já participaram de uma troca naquele projeto. Conta que
  sai da lista da empresa fica com uma cópia e deixa de ser atualizada. O slug da
  memória é o do **repositório principal**, mesmo quando a conversa roda num
  worktree (o slug da conversa é o do diretório). Na primeira vez, juntar sem sobrescrever: nomes
  iguais com conteúdo diferente ficam os dois, e o índice `MEMORY.md` recebe as
  linhas dos dois. Guardar cópia do que existia antes.

### Falha
- Antes de fechar o terminal antigo: copiar e tratar. Se falhar, nada muda e o
  motivo aparece.
- Se a retomada não abrir (o processo sai logo), cair no caminho atual: conversa
  nova com o pacote de retomada, com aviso de que o histórico não foi. Sem card,
  reabrir na conta de origem com a conversa original.

### Troca automática
A troca por limite passa a levar a conversa do mesmo jeito, com a mesma reserva.
Quando e para onde ela troca não muda. O "Onde parei" antes de fechar continua.
O "Reabrir na plataforma" do terminal do sistema **não** leva a conversa (a
janela antiga segue viva e o mesmo id ficaria em duas contas): continua com o
pacote de retomada.

## Restrições

- pt-BR em UI, mensagens e docs; atualizar `docs/manual.md`.
- Como a retomada mantém o `session_id`, a sessão antiga encerra e **o mesmo id
  volta a viver**: banco, livro de trocas e reconciliação precisam aceitar isso.
- A leitura de uso e custo não pode somar de novo as mensagens copiadas.
- A conversa e a memória do projeto passam para a outra conta (outra
  organização, se for o caso). Só contas que o usuário pôs na lista da empresa.

## Testes esperados

Tratador com conversas de exemplo (compactada, subagente, imagem, linha
desconhecida); origem intacta; volta A→B→A; junção de memória sem sobrescrever;
troca manual com e sem turno aberto; reserva quando a retomada falha; custo sem
duplicar; web: seletor e faixa. Um teste real, interativo, com as duas contas
antes de dar por pronto.

## Fica com o builder

Como compartilhar a memória (ligação simbólica ou sincronização; no Windows a
ligação pode falhar); como detectar a falha da retomada; rotas e estados no
livro de trocas; layout do seletor.
