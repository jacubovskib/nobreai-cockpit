# Integração com o Trello: espelho nos dois sentidos (NAC-170)

## Por quê

O usuário quer que o que acontece na plataforma apareça no Trello (criar,
mover, editar, marcar pessoas) e que o que o time faz no Trello chegue à
plataforma. Os quadros do Trello já existem e têm listas próprias, então o
Cockpit precisa se adaptar a eles, e não o contrário. O usuário pediu:

- um scheduler que busque as mudanças do Trello a cada 1 minuto;
- ao conectar, copiar a estrutura do quadro (listas e cartões) para a plataforma;
- uma configuração que diga quem tem prioridade quando os dois lados mudam
  a mesma coisa;
- um de:para dinâmico entre listas e colunas, que o usuário ajusta.

A conta do Trello (chave + token, no chaveiro do sistema, atribuída a empresa
ou projeto) já existe desde o NAC-166 (`platform_accounts`,
`internal/platform`). Falta a integração em si.

## Objetivos

- Ligar um projeto a **um quadro** do Trello, com a conta do Trello atribuída
  ao projeto (ou à empresa dele).
- Importar o quadro ao conectar: cada lista vira uma das 5 colunas do Cockpit
  pelo de:para e cada cartão vira um card.
- **Cockpit para Trello:** criar, mover, editar título/objetivo/"Pronto
  quando", responsável, prazo, etiquetas, tarefas do plano (checklist) e
  arquivar/restaurar.
- **Trello para Cockpit:** a cada 1 minuto, trazer cartões novos, movidos,
  editados, arquivados e mudanças de membros, prazo e etiquetas.
- De:para de listas para colunas editável por projeto, com pré-visualização
  antes de aplicar e reimportação sob demanda.
- De:para de membros do Trello para o nome do responsável do card.
- Conflito configurável por projeto: quem vence (Cockpit, Trello ou o mais
  recente), separado por grupo de campos.
- Modo ensaio: mostra o que mandaria ao Trello e o que traria, sem aplicar.
- Nada trava o board nem o agente: toda comunicação com o Trello é em segundo
  plano, com fila e novas tentativas.

## Fora do escopo

- Webhooks do Trello. O `nobred` escuta só em `127.0.0.1`.
- Colunas personalizadas no Cockpit. As 5 colunas continuam fixas.
- Mais de um quadro por projeto, e um quadro compartilhado por vários projetos.
- Criar ou renomear quadros e listas no Trello a partir do Cockpit. O de:para
  só usa listas que já existem.
- Comentários, anexos, capas, votos, Power-Ups e convites de membros.
- Trazer do Trello checklists, épicos e a hierarquia pai/filho. Etiquetas com
  nome de épico são só texto na volta.
- Trello Enterprise e várias contas no mesmo projeto.

## Anti-objetivos

- **Só o que aparece no card sai da máquina:** título, objetivo, "Pronto
  quando", coluna, responsável, prazo, etiquetas, tarefas do plano. Prompts,
  transcripts, conteúdo de arquivos, comandos, caminhos locais, branch e
  custos nunca vão para o Trello.
- O token nunca aparece em tela, log, arquivo do Cockpit ou URL registrada. O
  Trello recebe chave e token na query; a chamada usa `PlatformHTTPClient`
  (sem redirecionamento) e todo erro registrado é limpo da query.
- Sincronizar nunca apaga trabalho: cartão apagado no Trello não apaga card;
  card excluído no Cockpit não apaga cartão (arquiva).
- Um laço de eco (a mudança que veio do Trello voltar para o Trello) é falha.

## Restrições

- Pacote novo, independente do Jira (`internal/trello`). O NAC-54 continua
  pausado e não entra. Os padrões dele servem de referência: fila com
  tentativas, modo ensaio, só o essencial sai.
- Segredos só pelo `Deps.Secrets`, com a chave `platform:<id>` já existente.
- Migração nova depois da 036 (a última no `main`). Conferir os worktrees
  ativos antes de numerar.
- Compatível com Windows (`internal/paths`, `binutil`; validar com
  `GOOS=windows go vet ./...`).
- Limite da API do Trello: 100 chamadas por 10 s por token. Um quadro por
  minuto cabe com folga; é preciso respeitar `429` com espera crescente.
- Textos de interface, mensagens e docs em português.
- Mudanças vindas do Trello passam pelas regras do domínio (coluna do épico
  segue as filhas, movimentos manuais e o selo "manual"), e não escrevem no
  banco por fora delas.

## Abordagens consideradas

**A. Como o scheduler descobre o que mudou**

1. **Comparar foto com foto (escolhida).** A cada minuto lê as listas e os
   cartões do quadro e compara com a última versão sincronizada guardada.
   Simples e não perde mudança.
2. Ler o histórico de ações com `since`. Gasta menos, mas o histórico tem
   limite de itens e muitos tipos de evento; uma lacuna vira divergência
   silenciosa. Descartada.

**B. Onde o código mora**

1. **Pacote novo e independente (escolhida).** Reaproveita os padrões do
   NAC-54 sem retomar aquele branch.
2. Extrair uma base comum Jira e Trello. Mais elegante, mas puxa o NAC-54 de
   volta e atrasa o Trello. Descartada.

**Colunas.** Colunas personalizadas no Cockpit foram descartadas: tocam a
automação dos agentes, a regra dos épicos e todo o board. As listas do Trello
entram por um de:para para as 5 colunas fixas.

## Desenho

### Mapa dos campos

| Cockpit | Trello | Grupo no conflito |
|---|---|---|
| Coluna | Lista | Coluna |
| Título | Nome do cartão | Texto |
| Objetivo e "Pronto quando" | Descrição (modelo fixo) | Texto |
| Etiquetas, tipo, prioridade | Etiquetas | Texto |
| Épico pai | Etiqueta `Épico: <título>` (só ida) | Texto |
| Responsável | Membro | Pessoas e prazo |
| Prazo | Data de entrega | Pessoas e prazo |
| Tarefas do plano | Checklist "Plano" (só ida) | não entra em conflito |
| Arquivado | Arquivado | Coluna |

A descrição do cartão segue um modelo com os blocos "Objetivo" e "Pronto
quando" e termina com a chave do card (ex.: `NAC-170`). Só esse modelo é
escrito e lido; o resto da descrição que alguém digitar no Trello é guardado
na foto e preservado ao escrever (o Cockpit não apaga texto alheio).

### De:para de listas

Por projeto: lista do Trello para coluna do Cockpit, com **uma lista
principal por coluna** (para onde vai um card novo ou movido). Várias listas
podem apontar para a mesma coluna. O cartão lembra a lista de origem e só
muda de lista quando a coluna muda. Uma lista sem destino aparece como
"pendente" e seus cartões não são importados até ela ser mapeada. Listas
fechadas no Trello são ignoradas. Ao conectar, o Cockpit propõe o de:para
pelo nome (A fazer, Doing, Revisão, Done e variantes em português e inglês);
o usuário revê e confirma. O de:para pode ser refeito a qualquer momento e a
reimportação mostra antes o que muda.

**Mudar o de:para depois (decisão minha).** Remapear uma lista **não move**
cards já ligados; só vale para movimentos e importações dali em diante. A
reimportação mostra na pré-visualização apenas cartões novos, cartões de
listas que acabaram de ser mapeadas e cartões fora do Cockpit. Se um cartão
já ligado for movido no Trello para uma lista sem destino, o card fica onde
está, com aviso "lista sem destino", e nada é enviado até a lista ser
mapeada. Arquivar e restaurar são tratados à parte da lista: arquivar no
Trello arquiva o card (e vice-versa) conforme a prioridade do grupo Coluna;
restaurar devolve o cartão à lista da coluna atual.

### Etiquetas, tipo e prioridade (decisão minha)

Etiquetas livres do Cockpit viram etiquetas do Trello com o mesmo nome. Tipo
e prioridade viram etiquetas com prefixo: `Tipo: Bug`, `Prioridade: Alta`.
Na volta, etiquetas com esses prefixos viram tipo e prioridade (valores
inválidos são ignorados com aviso); as outras viram etiquetas livres; a
etiqueta `Épico: …` não é interpretada. O Cockpit cria no quadro as
etiquetas que faltam, com cor neutra; etiquetas do Trello com cor e sem nome
voltam como a cor em texto. As cores existentes nunca são alteradas.

### Identidade do cartão (decisão minha)

A fonte da verdade é o id do cartão guardado na tabela de vínculo. A chave
`NAC-` no rodapé da descrição serve de dica: antes de criar um cartão, o
envio procura no quadro um cartão com aquela chave no rodapé e, se achar,
liga em vez de duplicar (cobre queda entre criar e gravar o id e rodapé
intacto). Rodapé apagado por alguém não desliga o cartão: a ligação vale
pelo id.

### De:para de membros

Membro do Trello (id, nome de usuário, nome completo) para o texto do
responsável do card. Proposta automática por nome; o usuário ajusta. Cartão
com vários membros: o primeiro mapeado vira o responsável do card; os outros
ficam só na foto e são preservados ao escrever. Se o responsável mudar no
Cockpit, só o primeiro membro é trocado e os extras continuam no cartão.
Responsável sem membro
correspondente no quadro não é enviado e gera um aviso na tela.

### Sincronização

Três partes guardadas por card ligado: o id do cartão, a lista atual e a
**foto da última versão sincronizada**, com um resumo (hash) **por campo**.
Um campo mudou "no Cockpit" se o valor atual do card difere da foto, e "no
Trello" se o valor atual do cartão difere da foto. Os grupos (Coluna, Texto,
Pessoas e prazo) só servem para escolher quem vence; não tornam o grupo
inteiro atômico.

- Mudou só de um lado: aplica no outro. Campos diferentes do mesmo cartão
  mudados em lados diferentes se juntam (ex.: etiqueta no Cockpit e título
  no Trello).
- O mesmo campo mudou nos dois lados: vale a configuração do projeto,
  **Cockpit**, **Trello** ou **o mais recente**, com padrão Cockpit. Para
  "o mais recente" compara-se a hora da última mudança do **cartão inteiro**
  (`updated_at` do card contra `dateLastActivity` do Trello), porque o Trello
  não dá hora por campo. É uma aproximação aceita e dita na tela.
- A configuração é por grupo, com um valor padrão do projeto.
- **Nada se perde em silêncio:** o valor do lado que perdeu é guardado no
  histórico do card (campo, valor sobrescrito, lado, hora), recuperável.
- Mudança aplicada vinda do Trello é marcada com origem `trello`, atualiza a
  foto e não entra na fila de saída (sem eco).
- Épico movido à mão no Trello: o Cockpit recusa pela regra do domínio, mantém
  a coluna e envia a correção de volta no próximo ciclo.
- Cartão apagado no Trello: o card fica "desligado" do Trello, com aviso, e
  não é excluído.

### Scheduler

Uma rotina no `nobred`, tique de 60 s, que percorre os quadros ligados e
ativos. Um ciclo por quadro de cada vez (se o anterior não terminou, pula).
Cada ciclo: ler listas, membros e cartões do quadro (campos mínimos), comparar,
aplicar para o Cockpit e esvaziar a fila de saída. Falha ou `429` aumenta a
espera daquele quadro (até alguns minutos) e mostra o erro na tela; token
ausente desliga o quadro com aviso. Há "Sincronizar agora" por quadro.

### Fila de saída

Cada mudança relevante no card gera um item na fila, no mesmo momento em
que o card muda, e sem esperar o Trello. Itens do mesmo card são fundidos. O
envio é idempotente (cria só se não houver cartão ligado, move só se a lista
difere). Tentativas com espera crescente; depois de N falhas o item vira
"parado" e aparece na tela, sem travar os outros.

### Conexão e importação

Configuração do projeto: escolher a conta do Trello atribuída, escolher o
quadro, ver a proposta de de:para de listas e de membros, escolher
"Importar cartões" (todos os abertos) e ver uma pré-visualização com contagens
e exemplos antes de confirmar. Importar cria cards (com chave NAC- normal) na
coluna mapeada, preenche título, objetivo/"Pronto quando" lidos da descrição
(texto livre vai para o objetivo), prazo, etiquetas e responsável. Depois da
importação o quadro entra em modo ensaio por padrão; o usuário liga o envio
quando estiver seguro.

### Interface e comandos

- Configuração do projeto, seção Trello: conta, quadro, de:para de listas, de:para
  de membros, prioridade no conflito, ensaio, estado (última sincronização,
  fila, erros) e "Sincronizar agora".
- Selo discreto de Trello no card ligado e no painel lateral, com o link do
  cartão e o aviso de pendências.
- CLI para agentes e automação: `nobre trello status`, `sync`, `map`
  (consultar e ajustar), sem nada que o usuário só consiga pela tela.

### Entrega em fatias

1. **Conectar e importar.** Tabelas, cliente do Trello, de:para de listas e de
   membros, importação com pré-visualização, tela de configuração.
2. **Cockpit para Trello.** Fila de saída, modelo da descrição, modo ensaio,
   todos os campos da tabela, arquivar/restaurar, tarefas do plano em checklist.
3. **Trello para Cockpit.** Scheduler de 1 minuto, foto por grupo, conflito
   configurável, ciclo de eco, estado e erros na tela, "Sincronizar agora".

Cada fatia tem plano próprio. Na fatia 1 o quadro já fica ligado e importado,
mas ainda sem envio nem leitura automática. Decisão minha: o vínculo guarda
desde a fatia 1 dois interruptores persistidos que as fatias seguintes
herdam, "envio ligado" (desligado) e "ensaio" (ligado). Na fatia 1 existem
`nobre trello status` e `map` e um botão "Importar de novo". "Sincronizar
agora" e `nobre trello sync` chegam com a fatia 3 e o ensaio ganha efeito
com a fatia 2.

## O que fica para quem for construir

- Numeração e divisão das migrações entre as fatias.
- Nomes de tabelas e pacotes, e a forma de guardar a foto (JSON ou colunas).
- Campos mínimos pedidos ao Trello e paginação.
- O número N de tentativas e as esperas da fila e do `429`.
- Detalhes do modelo da descrição, do selo e dos textos da tela.
- Tratamento de cartão com vários membros além da regra acima.
- Estratégia de testes: simulado do Trello nos moldes do `jiratest`, com
  respostas gravadas de um quadro real sem dados do cliente.
