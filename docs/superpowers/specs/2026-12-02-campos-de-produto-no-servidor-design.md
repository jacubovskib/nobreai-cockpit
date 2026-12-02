# Tipo, épico, prioridade, pontos e labels no servidor do time (NAC-88 parte 1)

Status: aprovada pelo usuário em 2026-12-02, com as escolhas marcadas com
**(escolha do Claude)**.

## Por quê

O Cockpit local já tem tipo, épico, prioridade, pontos e labels (NAC-55). O
servidor do time ainda não tem nenhum desses campos: um card que sobe do dev
chega sem eles, e o PM não consegue dar a um card da web tipo, épico,
prioridade ou pontos.

A camada Scrum (NAC-53) precisa desses campos. A Parte B da fatia 1
(`docs/superpowers/plans/2026-12-01-scrum-fatia-1.md`, Tasks 5 a 14) está
bloqueada enquanto eles não existem. Esta spec entrega só o que destrava a
Parte B.

## Fora do escopo

- **Resumo em linguagem de produto na página do card e filtro "Esperando
  produto."** Também são do NAC-88, mas a camada Scrum não depende deles (spec
  do NAC-53, "Dependências"). Viram a parte 3 do NAC-88. **(escolha do Claude)**
- **Descida (NAC-89).** O servidor não manda nada para o dev aqui. Isso decide
  a regra de dono abaixo.
- Item, critérios, sprint e backlog: são da Parte B do NAC-53.

## O que a Parte B do NAC-53 já assume (nomes fixos)

- `store.Card`: `Type string` (`epico`, `historia`, `tarefa`, `bug`),
  `ParentID *int64` (o épico), `Priority string` (`mais_alta`, `alta`, `media`,
  `baixa`, `mais_baixa`), `Points *float64` e labels.
- Os mesmos campos em `store.NewCard` e `store.CardPatch`.
- Toda mudança de `points` gravada em `card_changes` com `field = "points"` (o
  burndown lê isso).
- A regra de dono: num item, tipo, épico, prioridade e pontos são de produto;
  num card de implementação ou avulso, seguem o local.

Esta spec usa exatamente esses nomes.

## Design

### Regra de dono: quem pode mudar cada campo

Existem dois tipos de card no servidor:

| card | como nasce | dono de tipo, épico, prioridade, pontos e labels |
|---|---|---|
| **da web** | criado pelo PM (`owner_device_id` nulo) | produto: edita pela web |
| **do dispositivo** | sobe do nobred (`owner_device_id` preenchido) | o local: chega no retrato |

**Num card do dispositivo, a web não edita esses cinco campos.** Ela mostra os
valores, e o `PATCH` que tenta mudar algum deles recebe 409 com
`tipo, épico, prioridade, pontos e labels deste card vêm do dev`. A tela mostra
os campos sem botão de editar e com a frase
`vem do dev; muda no Cockpit dele`. **(escolha do Claude)**

Por quê: sem a descida, uma edição na web não chega ao dev, e o próximo retrato
apagaria a edição sem aviso. A alternativa, aceitar a edição e deixar o
retrato sobrescrever, mostra ao PM um valor que some sozinho. Quando o NAC-89
trouxer a descida, a regra pode virar "o mais recente vence", como já é com
título, objetivo e "pronto quando".

**O retrato sempre vence nesses cinco campos** de um card do dispositivo. Não há
data por campo nem comparação de horário: o servidor grava o que chegou. Por
isso não há `type_at` nem colunas parecidas.

**Card desligado.** Quando o projeto é desligado (`POST /api/sync/v1/unlink`) ou
o dispositivo é revogado, o card para de receber retrato. Ele continua do
dispositivo para esta regra: os campos ficam como chegaram por último, e a web
não edita. **(escolha do Claude: evita que o PM edite e o card volte a mudar
quando o dev religar.)**

### Identidade do épico na sincronização

O `parent_id` local é o id de uma linha no banco do dev e não serve no
servidor. O retrato leva a **chave do time** do épico:

- `Snapshot.EpicKey string`, vazio quando o card não tem épico ou quando o
  épico ainda não tem chave do time.
- O nobred acha a chave em `team_synced_cards` do épico (o mesmo lugar onde
  guarda a chave do próprio card).

No servidor, `ApplySnapshot` resolve `EpicKey`:

| situação | o que o servidor grava |
|---|---|
| `EpicKey` vazio | `parent_id` nulo |
| a chave existe e é um card `epico` não cancelado | `parent_id` = id desse card |
| a chave não existe, é cancelada ou não é `epico` | `parent_id` nulo; o resto do retrato entra |

O retrato nunca é recusado por causa do épico. **(escolha do Claude: um épico
que o PM cancelou ou um card fora de ordem não podem travar a sincronização do
card.)**

**Épico que sobe depois da filha.** A filha pode subir antes do épico (por
exemplo, quando o projeto é ligado). Ela chega sem épico. Quando o épico recebe
a chave do time, o nobred marca as filhas dele como sujas, e elas sobem de novo
com `EpicKey`. Um gatilho local cuida disso (veja "Lado do dev").

**Épico em projeto não ligado.** Se o épico local está num projeto que não está
ligado ao time, ele nunca recebe chave do time e a filha fica sem épico no
servidor. É aceito: a tela do card no servidor não mostra épico. **(escolha do
Claude)**

**Card do dispositivo com épico da web.** Não acontece nesta parte: sem
descida, o dev não vê os épicos que só existem no servidor.

### Coluna do épico no servidor

- **Épico do dispositivo:** a coluna chega no retrato, como hoje. O local já
  recalcula a coluna pelas filhas (NAC-55).
- **Épico da web:** o servidor recalcula com a mesma tabela do NAC-55 ("A
  coluna do épico"), sempre que uma filha muda de coluna, entra no épico ou sai
  dele, na mesma transação. **(escolha do Claude: sem isso, um épico da web
  ficaria parado em Backlog.)**
  - A função pura vai para `internal/domain`, se ainda não estiver lá, e os
    dois lados a usam.
  - O épico da web nunca vai para Pausado. Mover à mão só é aceito para
    Concluído (com todas as filhas concluídas) e para reabrir.

### Validação (as regras do NAC-55, valendo no servidor)

Valem para a criação e o `PATCH` na web:

- `type` é um dos quatro valores, e `priority` é um dos cinco.
- `parent_id`, quando vem, aponta para um card `epico` não cancelado e
  diferente do próprio card. Um `epico` não tem pai.
- Não dá para virar `epico` com pai, nem deixar de ser `epico` com filhas. A
  mensagem diz o que fazer: `remova as N filhas do épico antes` ou
  `tire o card do épico antes`.
- `points` é ≥ 0 e aceita meio ponto (0.5).
- Label: sem espaços, sem vazio, até 50 caracteres e guardada como foi
  digitada. Repetida no mesmo card é ignorada. No máximo
  `syncproto.MaxListItems` labels por card.
- Épico e filha podem estar em projetos diferentes do time.

No retrato, um valor inválido (tipo ou prioridade fora da lista, pontos
negativos, label fora da regra) faz o servidor manter o valor anterior daquele
campo e seguir com o resto. O nobred já valida pelas mesmas regras, então isso
só acontece com versões diferentes dos dois lados.

### Dados (servidor do time)

Uma migração nova, com o próximo número livre na hora do merge. Hoje existem
`001` e `002`, e o NAC-89 também quer o próximo número. A migração só faz
`ALTER TABLE ... ADD COLUMN` e `CREATE TABLE`, sem recriar `cards`, porque a
Task 5 do NAC-53 recria `cards` depois, com todas as colunas.

| tabela | coluna | tipo | padrão |
|---|---|---|---|
| `cards` | `type` | TEXT NOT NULL, CHECK nos quatro | `'tarefa'` |
| `cards` | `parent_id` | INTEGER NULL REFERENCES cards(id) | NULL |
| `cards` | `priority` | TEXT NOT NULL, CHECK nos cinco | `'media'` |
| `cards` | `points` | REAL NULL | NULL |

- Índice `idx_cards_parent(parent_id)`.
- Tabela `card_labels(card_id INTEGER NOT NULL REFERENCES cards(id), label TEXT
  NOT NULL, UNIQUE(card_id, label))`.
- Modo C do NAC-82: nenhum `strftime`, `julianday` nem `json_extract`.

**Histórico.** Entram em `card_changes`, venham da web ou do retrato:

- `type`, `parent_id` (com a chave do épico em `old` e `new`), `priority` e
  `labels` (a lista inteira, separada por vírgula);
- `points`, com o número como texto e vazio para "sem pontos". O burndown do
  NAC-53 lê este campo.

Um retrato que repete os mesmos valores não grava nada.

### Protocolo (`syncproto.Snapshot`)

Campos novos, todos opcionais:

```go
Type     *string   `json:"type,omitempty"`
EpicKey  *string   `json:"epic_key,omitempty"`  // "" = sem épico
Priority *string   `json:"priority,omitempty"`
Points   **float64 `json:"points,omitempty"`    // ver abaixo
Labels   *[]string `json:"labels,omitempty"`
```

- **Campo ausente (nil) = o servidor não mexe.** Assim, um nobred antigo, que
  não manda esses campos, não volta tipo e prioridade ao padrão.
- `Points` precisa distinguir "não mandou" de "sem pontos". No JSON, o campo
  ausente quer dizer "não mandou", e `"points": null` quer dizer "sem pontos".
  O tipo exato em Go (ponteiro duplo ou um tipo próprio com `UnmarshalJSON`)
  fica para o plano.
- O nobred novo manda os cinco campos em todo retrato. Eles são pequenos e não
  precisam do esquema "só o que mudou" dos campos de produto.
- O servidor de hoje já ignora campos desconhecidos no retrato (`decodeSync` e
  `decodeSnapshot`). Um nobred novo conversa com um servidor velho sem erro.

### Lado do dev (nobred)

- `internal/teamsync/snapshot.go` preenche os cinco campos a partir do card
  local. `EpicKey` sai de `team_synced_cards` do pai.
- **Migração local nova** com o próximo número livre na hora do merge. A
  `024_team_sync.sql` não pode ser editada, e a `025` já está pedida pelo Jira
  (NAC-54) e pelo plano do NAC-78. A migração cria:
  - um gatilho que suja o card na fila quando `type`, `parent_id`, `priority`
    ou `points` mudam (mesma forma do `team_sujo_cards`: só cards já
    sincronizados);
  - gatilhos de insert e delete em `card_labels` que sujam o card;
  - um gatilho em `team_synced_cards`: quando um card ganha a chave do time,
    as filhas dele que já estão sincronizadas ficam sujas, para subirem com o
    `EpicKey`.

### Web do time

- **Board:** o cartão mostra tipo, prioridade, pontos e labels. A forma segue o
  board local do NAC-55.
- **Página do card:** mostra os cinco campos e o épico, com link para ele.
  - Card da web: edição pelos mesmos controles do Cockpit local.
  - Card do dispositivo: só leitura, com a frase `vem do dev; muda no Cockpit
    dele`.
- **Épico:** a página mostra as filhas, com coluna e pontos. A soma de pontos
  e o progresso ficam para a camada Scrum (roadmap), que já tem regra de custo
  por pessoa (D53).
- **Novo card na web:** ganha tipo, épico, prioridade, pontos e labels.
- **Colar markdown:** nesta parte, continua com título, objetivo e "pronto
  quando". Tipo, épico e pontos no markdown são da Task 8 do NAC-53.

### API

| rota | muda |
|---|---|
| `GET /api/cards`, `GET /api/cards/{key}` | o card ganha `type`, `parent_id`, `parent_key`, `priority`, `points` e `labels`; o épico ganha `children` (chave, título, coluna, pontos) |
| `POST /api/cards` | aceita os cinco campos |
| `PATCH /api/cards/{key}` | aceita os cinco campos; 409 num card do dispositivo |
| `PUT /api/sync/v1/cards/{local_id}` | aplica os campos novos do retrato |

As rotas de escrita continuam passando por `s.allow`, com as ações do NAC-53:
`editar_backlog` no card e `editar_epico` quando o card é ou vira `epico`.

## Critérios de pronto

1. A migração do servidor roda sobre um banco com cards e não perde nada. Os
   cards existentes ficam `tarefa`, `media`, sem pontos, sem épico e sem labels.
2. Um card que sobe do dev com tipo, épico, prioridade, pontos e labels aparece
   assim no servidor. Mudar qualquer um deles no local muda no servidor no
   próximo envio.
3. Um nobred antigo (sem os campos) não muda tipo nem prioridade de um card já
   no servidor.
4. Filha enviada antes do épico ganha o épico no servidor depois que o épico
   sobe, sem ação do dev.
5. O `PATCH` de tipo, épico, prioridade, pontos ou labels num card do
   dispositivo dá 409 com a frase da regra de dono. Num card da web, ele grava.
6. Toda mudança de `points`, da web ou do retrato, aparece em `card_changes`
   com `field = "points"`.
7. A coluna de um épico da web segue as filhas pela tabela do NAC-55.
8. A suíte inteira passa (`make test`) e a web compila (`pnpm -C web build`).

## O que fica para quem constrói

- O nome da função pura da coluna do épico, e se ela já está em
  `internal/domain` ou precisa sair de `internal/store`.
- O tipo Go de `Points` no retrato.
- A ordem das migrações do servidor e locais em relação ao NAC-89, ao Jira e ao
  NAC-78: quem entra primeiro pega o número.
- Depois do merge, as Interfaces da Parte B do NAC-53 (Task 5, passo 0)
  conferem os nomes no código.
