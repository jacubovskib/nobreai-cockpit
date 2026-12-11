# Troca manual de conta com a conversa (NAC-191): plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Escolher a conta do Claude de um terminal da plataforma e continuar a mesma conversa na conta nova, com a memória do projeto valendo nas duas.

**Architecture:** Funções puras em `internal/accounts` tratam e copiam o `.jsonl` e compartilham a memória; o store e o adaptador do Claude mudam a medição de contexto para o arquivo novo; `internal/api` reusa o livro de trocas (NAC-162) para a troca manual e para a automática, abrindo `claude --resume <id>` com a conta passada por fora do `contas.map`. A web troca o texto "Conta: X" por um seletor.

**Tech Stack:** Go (stdlib, SQLite do `internal/store`), React + TanStack Query + Vitest.

**Spec:** `docs/superpowers/specs/2026-12-11-troca-manual-de-conta-design.md`

## Global Constraints

- pt-BR em UI, mensagens, comentários e docs; `docs/manual.md` atualizado.
- A conversa original nunca é alterada; nenhum arquivo de memória é sobrescrito sem cópia de segurança.
- Nunca interromper o agente no meio de um turno.
- O card não pode ficar sem terminal porque a retomada falhou.
- O custo e a medição de contexto da conversa copiada não são somados de novo.
- Marcador exato: `saída omitida na troca de conta; leia de novo se precisar`. Resultado grande = mais de 2048 bytes. Os 20 resultados de ferramenta mais recentes ficam inteiros.
- Só contas da lista da empresa do projeto; a troca manual vale só para aquele terminal (conta ativa e `contas.map` não mudam).
- **Sem migração de banco**: estado novo em KV (`PutKV`/`GetKV`), no livro em memória e nas tabelas existentes. (Se uma tarefa descobrir que precisa de uma, use `039_`: o main tem `037_trello` e os branches `feat/caixa-local` e `feat/notificacoes-produto-eng` têm um `037_` que vai virar `038`.)
- Fixtures de teste sintéticas (repositório público): nada copiado de uma conversa real, nenhum uuid real.
- Não rodar `claude` nem `nobre`, nem tocar em `~/.claude` ou `~/.nobre`; testes usam `t.TempDir()` e o agente falso.

## Decisões que o design deixou em aberto

| Ponto | Decisão |
|---|---|
| Mesmo `session_id` volta a viver | No caminho com conversa o card **não** é desligado da sessão: o fim do processo antigo pausa o card (`EndSession`, pelo gancho ou pelo `board.Reconcile`) e o primeiro hook do novo chama `ReopenSession`, que o devolve a em andamento. `NOBRE_RESUME` não religaria, porque `--resume` chega com source `resume`. O novo só abre com o antigo morto, senão `claude.route` cria uma sessão filha. |
| Livro de trocas | Entrada `done`/`failed` passa a ser substituível por nova oferta ou pedido; `done` com `Pinned` só volta quando a conta escolhida chega a 100%. |
| Custo | `usage` tem chave (sessão, message_id): reler a cópia regrava, não soma. A medição de contexto tem o caminho na chave: as linhas são **movidas** para o caminho novo (Task 3). |
| Slugs | Conversa: o nome da pasta onde o `.jsonl` está (não é recalculado). Memória: `ProjectSlug` do repositório principal. |
| Migração | Nenhuma. |
| Falha da retomada | Sucesso: a sessão do mesmo id fica viva com o PID do terminal novo. Falha: o processo sai sozinho antes disso. Sem nenhum dos dois em 15 s: vale como aberta, com aviso. |
| Memória | Pasta única em `<dados do cockpit>/memoria-contas/<slug>`, com ligação simbólica em cada conta; se a ligação falhar, sincronização por cópia a cada troca. |

## Review Focus

1. A mesma conversa aberta em duas janelas (sessão filha): o pedido manual é recusado e a automática cai no pacote de retomada (Tasks 7 e 8).
2. `make update` depois de uma troca manual: o terminal volta na conta escolhida, não na do mapa (Task 5).
3. `.jsonl` com linha que não é JSON ou última linha pela metade: copiada byte a byte (Task 1).
4. Terminal que ainda não recebeu nenhum pedido (sem `.jsonl`): recusa com motivo, nada é fechado (Task 8).
5. `memory/` que o usuário já ligou a outro lugar (dotfiles): não é substituída, e o aviso diz isso (Task 4).

---

### Task 1: Tratador da conversa

**Files:**
- Create: `internal/accounts/treat.go`
- Test: `internal/accounts/treat_test.go`

**Interfaces:**
- Produces:
  - `const OmittedMarker = "saída omitida na troca de conta; leia de novo se precisar"`
  - `type TreatStats struct{ Lines, Dropped, Omitted int }`
  - `func TreatTranscript(w io.Writer, r io.Reader) (TreatStats, error)`

Regras:
- Linha não alterada sai **byte a byte** (inclusive a que não é JSON). Só linha com resultado omitido é regravada (via `map[string]json.RawMessage`, sem escapar HTML).
- Corte: o último `system`/`compact_boundary`. O Claude 2.1 preserva mensagens **anteriores** a ele (`compactMetadata.preservedSegment.headUuid` e `preservedMessages.uuids`/`allUuids`): o corte começa na primeira linha entre essas, se vier antes do boundary. Antes do corte saem só os tipos `user`, `assistant`, `attachment` e `system`; os demais ficam.
- Candidato a omitir: bloco `tool_result` cujo `content` é string com mais de 2048 bytes, ou lista só de `text`/`image` com imagem ou mais de 2048 bytes de texto. Lista com outro tipo (`tool_reference`) fica.
- Nunca omitir: os 20 últimos `tool_result` mantidos; o resultado de `tool_use` com `name` `Agent` ou `Task`.
- Na linha omitida, `content` vira a string do marcador (`tool_use_id` e `is_error` ficam) e em `toolUseResult` toda string com mais de 2048 bytes vira o marcador, **mantendo o formato** (a tela interativa lê as chaves).

- [ ] **Step 1: Escrever os testes**

```go
// jl monta um transcript sintético; use(id,name) e res(id,content) geram as linhas.
func use(id, name string) string {
	return `{"type":"assistant","uuid":"a-` + id + `","message":{"content":[{"type":"thinking","thinking":"t","signature":"s"},{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":{"command":"ls"}}]}}`
}
func res(id, content string) string {
	b, _ := json.Marshal(content)
	return `{"type":"user","uuid":"r-` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":` + string(b) + `}]},"toolUseResult":{"stdout":` + string(b) + `,"interrupted":false}}`
}
func recent() []string { /* 20 pares use/res pequenos, ids "n0".."n19" */ }

func treat(t *testing.T, lines ...string) ([]string, TreatStats)

func TestTreatOmiteResultadoGrandeAntigo(t *testing.T) {
	big := strings.Repeat("x", 2049)
	out, st := treat(t, append([]string{use("t1", "Bash"), res("t1", big)}, recent()...)...)
	// out[1]: content == OmittedMarker, toolUseResult.stdout == OmittedMarker, interrupted presente
	// out[0] idêntica à entrada; st.Omitted == 1
}
func TestTreatMantem2048BytesEOsVinteRecentes(t *testing.T)  // 2048 fica; grande entre os 20 últimos fica
func TestTreatMantemRelatorioDeSubagente(t *testing.T)       // use("t1","Agent") e use("t2","Task") grandes ficam
func TestTreatImagem(t *testing.T)                           // tool_result [{"type":"image",...}] antigo vira marcador; imagem em mensagem do usuário (bloco image fora de tool_result) fica
func TestTreatNaoTocaToolReference(t *testing.T)
func TestTreatCorteNaCompactacao(t *testing.T) {
	// u1, u2, h(uuid "h"), tail("p"), {"type":"ai-title"}, boundary(preservedSegment.headUuid="h", preservedMessages.uuids=["h","p"]), resumo(isCompactSummary), u3
	// saída: ai-title, h, p, boundary, resumo, u3; Dropped == 2
}
func TestTreatCompactacaoSemSegmentoPreservado(t *testing.T) // corta no boundary; duas compactações: vale a última
func TestTreatLinhaDesconhecidaEIncompleta(t *testing.T) {
	// "não é json", `{"type":"novidade","x":1}` e `{"type":"user","message":` (sem \n no fim):
	// bytes de saída == bytes de entrada
}
```

- [ ] **Step 2:** `go test ./internal/accounts -run TestTreat` — falha (função não existe).
- [ ] **Step 3: Implementar `TreatTranscript`**, lendo com `bufio.Reader.ReadBytes('\n')` (linhas passam de 64 KB) em duas passadas sobre as linhas em memória.
- [ ] **Step 4:** `go test ./internal/accounts` — passa.
- [ ] **Step 5:** commit `feat(accounts): trata a conversa para levar a outra conta (NAC-191)`.

---

### Task 2: Achar e copiar a conversa

**Files:**
- Create: `internal/accounts/carry.go`
- Test: `internal/accounts/carry_test.go`

**Interfaces:**
- Consumes: `TreatTranscript` (Task 1); `SameDir`.
- Produces:
  - `func ProjectSlug(dir string) (string, bool)` — todo caractere fora de `[a-zA-Z0-9]` vira `-`; `false` para dir vazio ou slug com mais de 200 caracteres (o Claude trunca com hash).
  - `func FindConversation(configDir, sessionID string) (string, bool, error)` — `<configDir>/projects/*/<id>.jsonl`, o de mtime mais novo; id vazio, com separador ou `..` é erro.
  - `func ConversationDir(path string, candidates ...string) (string, bool)` — o primeiro candidato existente cujo `ProjectSlug` é o nome da pasta de `path`; depois os valores `cwd` das linhas do arquivo, do fim para o começo.
  - `type CarryFile struct{ From, To string; FromSize, ToSize int64 }`
  - `type Carry struct{ Files []CarryFile }` (privado o resto); `Files[0]` é a conversa principal, depois `<id>/subagents/agent-*.jsonl`.
  - `func PrepareCarry(srcConfig, dstConfig, sessionID string, now time.Time) (*Carry, error)` — `ErrNoConversation` se não há arquivo; trata para um temporário ao lado do destino (`.<id>.jsonl.tmp*`).
  - `func (c *Carry) Commit() error`, `func (c *Carry) Undo() error`, `func (c *Carry) Discard()`
  - `var ErrNoConversation = errors.New("a conversa deste terminal ainda não existe no disco")`

Regras: destino em `<dstConfig>/projects/<mesma pasta>/`. `Commit` roda com o agente antigo já morto: se a origem mudou de tamanho ou mtime desde o preparo, trata de novo; se o destino já tem `<id>.jsonl` ou `<id>/`, renomeia para `<nome>.antes-da-troca-<20060102-150405>` (nunca terminando em `.jsonl`); copia a pasta `<id>/` sem tratar; preenche `FromSize`/`ToSize`. `Undo` tira o que `Commit` gravou e devolve o que renomeou. Arquivos 0600, pastas 0700. Mesma pasta de origem e destino é erro.

- [ ] **Step 1: Testes**

```go
func TestProjectSlug(t *testing.T) {
	for dir, want := range map[string]string{
		"/w/app":                 "-w-app",
		"/w/app/.worktrees/x":    "-w-app--worktrees-x",
		"/w/meu_app v2":          "-w-meu-app-v2",
		`C:\w\app`:               "C--w-app",
	} { /* got, ok == want, true */ }
	// "" e "/"+strings.Repeat("a", 201) → ok false
}
func TestCarryCopiaTrataENaoAlteraAOrigem(t *testing.T) // origem idêntica byte a byte; destino tratado; subagents/ e tool-results/ copiados
func TestCarryIdaEVoltaGuardaOAnterior(t *testing.T) {
	// A→B, acrescenta linha em B, B→A: A tem a linha nova e existe
	// <A>/projects/<slug>/<id>.jsonl.antes-da-troca-* com o conteúdo antigo de A
}
func TestCarryCommitPegaLinhaEscritaDepoisDoPreparo(t *testing.T)
func TestCarryUndoDevolveODestino(t *testing.T)
func TestCarrySemConversa(t *testing.T)             // errors.Is(err, ErrNoConversation)
func TestFindConversationEscolheAMaisNova(t *testing.T)
func TestConversationDir(t *testing.T)              // candidato certo vence; nenhum bate → cwd da linha; nada → false
```

- [ ] **Step 2:** `go test ./internal/accounts -run 'Carry|ProjectSlug|Conversation'` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/accounts` — passa.
- [ ] **Step 5:** commit `feat(accounts): copia a conversa entre contas (NAC-191)`.

---

### Task 3: A medição acompanha o arquivo sem somar de novo

**Files:**
- Create: `internal/store/transcript_move.go`
- Modify: `internal/adapter/claude/ingest.go`
- Test: `internal/adapter/claude/rehome_test.go`

**Interfaces:**
- Produces:
  - `type store.TranscriptFile struct{ From, To string; FromSize, ToSize int64 }`
  - `func (s *Store) MoveTranscript(sessionID string, files []TranscriptFile) error`
  - `func (a *claude.Adapter) RehomeTranscript(sessionID string, files []store.TranscriptFile) error`

`MoveTranscript`, numa transação, por arquivo: muda `path` de `From` para `To` em `context_turns`, `tool_outputs`, `window_lines`, `context_compactions` e `subagent_windows` da sessão; grava em `transcript_offsets` (sessão, `To`) `offset` e `tool_offset` = `ToSize` com o `segment` de `From`; deixa (sessão, `From`) com `offset` e `tool_offset` = `FromSize` (um hook atrasado do processo antigo não relê). Para `files[0]`, troca `sessions.transcript_path` na sessão e nas filhas (`parent_session_id`) — hoje nada o atualiza no Claude, e o chat e o backfill leem a coluna.

`RehomeTranscript` toma o mutex de leitura da sessão (o de `readLocked`), roda uma última `readTranscripts` do arquivo `files[0].From` (o rabo não lido não se perde) e então chama `MoveTranscript`. Chamar com `From`/`To` invertidos desfaz.

- [ ] **Step 1: Teste**

```go
func TestRehomeNaoSomaDeNovo(t *testing.T) {
	// transcript sintético com 2 mensagens assistant (usage) e 1 tool_use/tool_result de 3000 bytes;
	// ler; guardar somas: SUM de usage, COUNT/SUM(tokens) de context_turns, SUM(bytes) de tool_outputs
	// copiar com accounts.PrepareCarry/Commit (resultado vira marcador), RehomeTranscript, ler o arquivo novo
	// → somas idênticas; sessions.transcript_path == files[0].To
	// acrescentar uma mensagem no destino e ler → usage e context_turns crescem exatamente 1 (turn continua a numeração)
	// ler o arquivo antigo de novo (hook atrasado) → nada muda
	// RehomeTranscript invertido → transcript_path e linhas voltam, mesmas somas
}
```

- [ ] **Step 2:** `go test ./internal/adapter/claude -run Rehome` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/store ./internal/adapter/claude` — passa.
- [ ] **Step 5:** commit `feat(store): medição segue a conversa levada de conta (NAC-191)`.

---

### Task 4: Memória do projeto compartilhada

**Files:**
- Create: `internal/accounts/memshare.go`, `internal/api/memshare.go`
- Modify: `internal/api/server.go` (`Deps.DataDir string`; `pruneSharedMemory` no ticker de `RotationTick`), `cmd/nobred/main.go` (`DataDir` = pasta do banco; vazio no demo)
- Test: `internal/accounts/memshare_test.go`, `internal/api/memshare_test.go`

**Interfaces:**
- Consumes: `ProjectSlug` (Task 2).
- Produces:
  - `type MemoryDir struct{ Account, Dir string }` (`Dir` = `<config>/projects/<slug>/memory`)
  - `type MemoryReport struct{ Linked, Copied, Skipped []string }` (nomes de conta)
  - `func ShareMemory(canonical, backupDir string, members []MemoryDir, symlink func(target, link string) error, now time.Time) (MemoryReport, error)`
  - `func DetachMemory(canonical, dir string) error` — troca a ligação por uma cópia; pasta que não é ligação para `canonical` fica como está.
  - `func (s *server) shareMemory(projectID int64, cwd, from, to string) (notice string)`
  - `func (s *server) pruneSharedMemory()`

Regras de `ShareMemory`, por membro: ligação já apontando para `canonical` → `Linked`; ligação para outro lugar → `Skipped`, intocada; pasta real → copiar inteira para `backupDir/<conta>-<data>`, juntar em `canonical`, trocar pela ligação. Junção arquivo a arquivo (recursiva): iguais, um só; diferentes, o que chega entra como `<nome>.de-<conta>.md` (não repetir se o conteúdo já existe numa variante); `MEMORY.md` recebe as linhas que faltam, na ordem. Se `symlink` falhar: o membro vira cópia de `canonical` (`Copied`) e `canonical+".sync.json"` guarda o hash de cada arquivo entregue; na próxima vez, só um lado mudou desde o hash → vale ele; os dois → variantes.

Na API: slug de `Locate(cwd).Main` (sem git, o próprio `cwd`); estado no KV `claude_shared_memory`: `map[slug]struct{ ProjectID int64; Accounts []string }`; membros = os já registrados mais `from` e `to`. `canonical` = `DataDir/memoria-contas/<slug>`; cópias em `DataDir/memoria-contas/backup/<slug>`. `pruneSharedMemory` solta (`DetachMemory`) a conta que não está mais em `CompanyAccountsOf(projectID)` ou saiu do cadastro. `DataDir` vazio ou erro: devolve aviso, nunca impede a troca.

- [ ] **Step 1: Testes**

```go
func TestShareMemoryJuntaSemSobrescrever(t *testing.T) {
	// A: MEMORY.md "- a\n", x.md "um"; B: MEMORY.md "- b\n", x.md "dois", y.md
	// canonical: x.md "um", x.de-b.md "dois", y.md, MEMORY.md "- a\n- b\n"
	// A e B são ligações para canonical; backup tem o conteúdo antigo dos dois
	// segunda chamada: nada muda (sem variantes novas)
}
func TestShareMemoryNaoMexeEmLigacaoDoUsuario(t *testing.T) // Skipped, destino e conteúdo intactos
func TestShareMemoryContaSemMemoria(t *testing.T)           // pasta inexistente vira ligação
func TestShareMemorySemLigacao(t *testing.T) {
	// symlink devolve erro: os dois ficam com cópia; editar x.md em B e sincronizar → A recebe a edição, sem variante;
	// editar nos dois → os dois conteúdos presentes
}
func TestDetachMemory(t *testing.T)                          // vira pasta real com o mesmo conteúdo; canonical intacta
func TestSharedMemoryUsaRepositorioPrincipal(t *testing.T)   // Git falso com Locate(wt).Main=projDir → <brav>/projects/<slug(projDir)>/memory ligada
func TestPruneSharedMemory(t *testing.T)                     // tirar "nobretech" da lista da empresa → a pasta dela deixa de ser ligação
```

(No Windows os testes de ligação usam `t.Skip` se `os.Symlink` falhar.)

- [ ] **Step 2:** `go test ./internal/accounts ./internal/api -run 'Memory'` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/accounts ./internal/api ./cmd/...` — passa.
- [ ] **Step 5:** commit `feat: memória do projeto compartilhada entre as contas (NAC-191)`.

---

### Task 5: Conta por fora do `contas.map`

**Files:**
- Modify: `internal/api/accounts.go`, `internal/api/continue.go`, `internal/api/terminals_restore.go`
- Test: `internal/api/terminals_restore_test.go`, `internal/api/continue_test.go`

**Interfaces:**
- Produces:
  - `func withAccount(env []string, reg accounts.Registry, name string) []string` — conta do cadastro define `CLAUDE_CONFIG_DIR`; a padrão o tira; nome vazio ou desconhecido devolve `env`.
  - `continueInput.Account string \`json:"-"\`` — só no modo background, aplicado depois de `accounts.Apply`.
  - `SavedTerminal.Account string \`json:"account,omitempty"\``

- [ ] **Step 1: Testes**

```go
func TestWithAccount(t *testing.T)                 // nomeada define; padrão remove um valor herdado; "" não muda
func TestContinueComContaForaDoMapa(t *testing.T)  // mapa aponta nobretech, in.Account="bravonix" → tm.Info().Account == "bravonix"
func TestRestoreReabreNaContaDoTerminal(t *testing.T) // salvar terminal com Account "bravonix", mapa diz nobretech → o reaberto tem Account "bravonix"
```

- [ ] **Step 2:** `go test ./internal/api -run 'WithAccount|ForaDoMapa|ContaDoTerminal'` — falha.
- [ ] **Step 3:** implementar (`SaveTerminalsSnapshot` copia `info.Account`).
- [ ] **Step 4:** `go test ./internal/api` — passa.
- [ ] **Step 5:** commit `feat(api): terminal recebe a conta por fora do mapa (NAC-191)`.

---

### Task 6: Livro de trocas aceita o pedido manual

**Files:**
- Modify: `internal/accounts/switchbook.go`
- Test: `internal/accounts/switchbook_test.go`

**Interfaces:**
- Produces:
  - Campos novos em `Switch`: `Manual bool \`json:"manual"\``, `TerminalID string \`json:"terminal_id"\``, `Pinned bool \`json:"pinned"\``, `Notice string \`json:"notice"\``, `OverLimit bool \`json:"-"\``
  - `var ErrSwitchRunning = errors.New("a troca já começou")`
  - `func (b *SwitchBook) Request(sw Switch) (Switch, error)` — grava `Manual`, `Platform`, `pending`, substituindo qualquer entrada que não esteja `running`.
  - `func (b *SwitchBook) SetStarted(sessionID, oldTerminalID, newTerminalID string)` — só em `running`; atualiza também `TerminalID` para o novo.
  - `func (b *SwitchBook) SetNotice(sessionID, notice string)`

Mudanças de comportamento:
- `Offer`: entrada `done`/`failed` sem `Pinned` é substituída. `done` com `Pinned`: só se `sw.Pct >= 100` e `sw.From == cur.To`; vira a oferta nova, `pending` e `Forced`. O resto como hoje.
- `Finish`: sem erro e com `OverLimit` → `Pinned`; `newTerminalID` também em `TerminalID`.
- `Cancel` de entrada `Manual`: sai do livro.
- `TurnEnd` de entrada `Manual`: inicia na hora, sem segurar (`hold == ""`, `handled`).
- `Dismiss` de `done` `Pinned`: limpa `Notice` e mantém.
- `DropBelowLimit`: também tira `done` `Pinned`.

- [ ] **Step 1: Testes**

```go
func TestRequestSubstituiPendente(t *testing.T)        // auto pending → Request: Manual, To novo; running → ErrSwitchRunning
func TestOfferDepoisDeTerminada(t *testing.T)          // done e failed não bloqueiam nova oferta
func TestPinnedSoSaiEm100(t *testing.T) {
	// Request{From:"a",To:"b",OverLimit:true}, Start, Finish("t2","") → Pinned
	// Offer{From:"b",To:"a",Pct:95} false; Offer{...Pct:100} true, State pending, Forced, Manual false
}
func TestCancelDeManualSome(t *testing.T)
func TestTurnEndDeManualNaoSegura(t *testing.T)        // needsWhereStopped=true: hold "", handled, executor chamado
func TestDismissDePinnedMantemATrava(t *testing.T)
func TestSetStarted(t *testing.T)
```

- [ ] **Step 2:** `go test ./internal/accounts -run 'Request|Pinned|Manual|Terminada|SetStarted'` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/accounts ./internal/api` — passa (nenhum teste da NAC-162 muda).
- [ ] **Step 5:** commit `feat(accounts): livro de trocas aceita pedido manual (NAC-191)`.

---

### Task 7: Executar a troca levando a conversa, com reserva

**Files:**
- Create: `internal/api/switch_resume.go`
- Modify: `internal/api/switches.go` (`performSwitch`, `endOldTerminal` devolve `bool` = encerrou, `lastNote`), `internal/api/server.go` (campo `resumeWait time.Duration`, 0 = 15 s)
- Test: `internal/api/switch_resume_test.go`

**Interfaces:**
- Consumes: Tasks 2 a 6.
- Produces:
  - `type resumePlan struct{ carry *accounts.Carry; bin, dir, convID string; env []string; old pty.Info }`
  - `func (s *server) planResume(sess domain.Session, old pty.Info, from, to string) (*resumePlan, error)` — sem efeitos além do temporário do `PrepareCarry`.
  - `func (s *server) awaitResume(tm *pty.Terminal, sessionID string, wait time.Duration) resumeResult` com `resumeOK`, `resumeExited`, `resumeClosed`, `resumeUnconfirmed`.
  - `func switchPrompt(from, to string, hasCard bool) string`
  - `func (s *server) sharedConversation(sess domain.Session) bool` — outra sessão viva com o mesmo `provider_session_id`.

`switchPrompt` (texto exato; sem card, tirar a frase do `nobre note`):

```
NobreAI Cockpit: a conta deste terminal mudou de "<from>" para "<to>" e a conversa veio junto (saídas grandes de ferramentas foram omitidas; leia de novo se precisar). Comandos e subagentes em segundo plano foram encerrados. Registre onde parou com nobre note "<onde parei>". Grave na memória do projeto o que vale guardar e continue o trabalho.
```

Fluxo de `performSwitch`:
1. `sw.Manual`: pula a checagem de limite 0, `switchTarget` e o moot; destino = `sw.To`, que precisa estar em `CompanyAccountsOf` e logado; card opcional. Automática: como hoje.
2. Com terminal antigo (`closeOld`) e sem `sharedConversation`: `planResume`. `bin` do adaptador `claude`; `dir` = `ConversationDir(arquivo, old.Dir, sess.Cwd)` (não achar é erro); `env` = `terminalEnv` + `NOBRE_RESUME` se há card + `withAccount(to)`. `ErrNoConversation`: automática segue o caminho atual; manual recusa. Qualquer outro erro: recusa, nada muda. `Full()` não conta contra, porque o antigo libera a vaga.
3. Sem `resumePlan` (também o reopen de terminal do sistema): caminho atual, agora com `in.Account = to`.
4. Com plano: nota no card (`Conta trocada de X para Y.`; a automática mantém o sufixo do limite) e, só na automática, o "Onde parei" de hoje. **Não** desligar o card. `run.applied = true`. Encerrar o antigo; se não morrer em `switchKillWait`, `Discard` e ir para a reserva sem retomar (sem card: falha com motivo).
5. `carry.Commit()`, `RehomeTranscript` (adaptador por type assertion), `shareMemory` (aviso vai para `SetNotice`). Abrir `[bin, "--resume", convID, "--", switchPrompt]` em `dir`, com o título dado pelo usuário e `Cols`/`Rows` do antigo; `SetStarted(old, novo)`.
6. `awaitResume`: `resumeOK` = `GetSession(id)` viva com `PID` do novo; `resumeExited` = `Done()` com `EndReason == pty.EndAgent`; `EndKilled`/`EndDaemon` = `resumeClosed` (o usuário fechou: nada a fazer). `resumeUnconfirmed`: aviso `Não consegui confirmar a retomada; confira o terminal.`
7. Reserva (`resumeExited` ou erro no passo 5): `carry.Undo()` e `RehomeTranscript` invertido. Com card: "Onde parei" automático se `needsAutoWhereStopped` (manual: `Troca de conta pedida (<from> → <to>). Última nota: …`; `lastNote` desaninha os dois prefixos), `DetachSessionCard`, `continueStart` com `Account: to`; aviso `A retomada não abriu: a conversa nova na conta <to> não leva o histórico.` Sem card: `--resume convID` (sem prompt) com `withAccount(from)`; aviso `A retomada na conta <to> não abriu: o terminal voltou para a conta <from> com a conversa original.` O terminal que falhou só sai da lista depois de o substituto existir (`SetStarted(falho, substituto)`).

- [ ] **Step 1: Testes** (estender `newExecEnv`: o claude falso grava também os argumentos em `e.argsOut`, e com um arquivo `fail-resume` presente sai com código 1 quando recebe `--resume`; novo modo equivalente no `testdata/fakeagent`. `e.conversation(t)` escreve o `.jsonl` sintético em `<brav>/projects/<ProjectSlug(dir do terminal antigo)>/claude-sess-1.jsonl`; `e.hookStart(t)` espera os argumentos e chama `ReopenSession("s1", pidNovo, now)`.)

```go
func TestResumeLevaAConversa(t *testing.T) {
	// done; args começam com "--resume claude-sess-1 --"; env = e.nobre|cardKey; destino existe e a origem está intacta;
	// s1 continua com o card; card em em_andamento após o hook; nota "Conta trocada de bravonix para nobretech (limite de 5h em 92%)."
}
func TestResumeCardVoltaPeloGanchoEPeloReconcile(t *testing.T) // t.Run nos dois fins do processo antigo (board.FinishSession e board.Reconcile) antes do hookStart
func TestResumeFalhaComCardAbreConversaNova(t *testing.T)   // done; terminal vivo com o card; Account nobretech; sem --resume; Notice com "não leva o histórico"; destino desfeito; transcript_path de volta
func TestResumeFalhaSemCardVoltaParaAOrigem(t *testing.T)   // Account bravonix; args "--resume claude-sess-1"
func TestResumeSemConfirmacao(t *testing.T)                 // resumeWait=300ms, sem hook: done com Notice
func TestCopiaFalhaNaoFechaNada(t *testing.T)               // destino projects/ é um arquivo → refused, terminal antigo vivo, card intacto
func TestAutoSemConversaSegueOPacote(t *testing.T)          // sem .jsonl: args sem --resume (comportamento da NAC-162)
func TestConversaEmDuasJanelasUsaOPacote(t *testing.T)      // segunda sessão viva com o mesmo provider_session_id
```

- [ ] **Step 2:** `go test ./internal/api -run 'Resume|CopiaFalha|AutoSem|DuasJanelas'` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/api` — passa, com os `TestSwitch*` inalterados.
- [ ] **Step 5:** commit `feat(api): a troca de conta leva a conversa, com reserva (NAC-191)`.

---

### Task 8: Pedido manual, fim de turno, Esc e varredura

**Files:**
- Create: `internal/api/switch_manual.go`
- Modify: `internal/api/switches.go` (rotas, `sweepSwitches`, `switchAlerts`), `internal/api/terminal_esc.go`, `internal/agentcore/core.go` (`accountSwitch`)
- Test: `internal/api/switch_manual_test.go`, `internal/api/terminal_esc_test.go`, `internal/agentcore/switch_test.go`

**Interfaces:**
- Consumes: `Request`, `Start`, `sharedConversation`, `ErrNoConversation`, `FindConversation`.
- Produces (contrato da web):
  - `GET /api/account-options` → `map[terminalID]TerminalAccounts`
    `{"session_id":"…","current":"bravonix","turn_open":false,"options":[{"name":"nobretech","pct":42,"logged_in":true,"over_limit":false}]}`
  - `POST /api/account-switches` `{"terminal_id":"t-…","to":"nobretech"}` → 202 com o `Switch`.

Um terminal entra em `account-options` só se: vivo, agente `claude`, origem `plataforma`, com sessão (`SessionByPID`), projeto (`sess.ProjectID`, senão `ProjectForPath(dir)` — sessão sem captura não tem projeto) cuja conta vem da empresa (`EffectiveFrom`) e lista com 2 ou mais. `pct` é o `accountPct` (0 sem leitura); `over_limit` = `pct >= AccountSwitchPct`, ou `>= 100` com o limite 0. `options` não traz a atual.

Recusas do POST: 404 terminal; 409 `este terminal não permite trocar de conta`; 409 `a conta <x> não está na lista da empresa do projeto`; 409 `a conta <x> está sem login`; 409 `esta conversa está aberta em outra janela`; 409 `ErrNoConversation`; 409 `ErrSwitchRunning`. Aceito: `Request` com `From: term.Account`, `CardKey` (vazio sem card), `TerminalID`, `OverLimit`; sem turno aberto, `Start`.

Demais mudanças:
- `agentcore.accountSwitch`: sai a exigência de card (sem card, `needs=false`).
- `interruptTurn`: sai a exigência de card; depois de fechar o turno, `Start` se a troca da sessão é `Manual`.
- `sweepSwitches`, entradas `Manual`: não caem com limite 0 nem por a origem estar abaixo; a checagem de cadastro/lista é sobre `To`; recusada fica até Tentar de novo ou Dispensar. A espera com turno aberto segue a regra atual (só inicia parada há `switchIdle` com a origem em 100%). `done` `Pinned`: `switchSettled` sobre `To` → `DropBelowLimit`; some também se a sessão não existe.
- `switchAlerts`, `Manual` pendente: `Troca de conta de <card ou "terminal sem card"> para <to> ao fim do turno.`; recusada: `Troca de conta recusada: <motivo>`.

- [ ] **Step 1: Testes**

```go
func TestAccountOptions(t *testing.T)                 // lista a outra conta com pct e login
func TestAccountOptionsSemSeletor(t *testing.T)       // t.Run: projeto com ligação própria, empresa com uma conta, agente agy, origem "nobre run", encerrado
func TestManualSemTurnoTrocaNaHora(t *testing.T)      // limite 0, origem em 10%: done, --resume
func TestManualComTurnoEsperaOFim(t *testing.T)       // pending; terminal vivo; TurnEnd do livro → done
func TestManualSemCard(t *testing.T)
func TestManualContaAcimaDoLimiteFica(t *testing.T)   // escolher a 95%: done e Pinned; leitura de 96% não cria troca; 100% cria Forced
func TestManualSubstituiAutomatica(t *testing.T)
func TestManualRecusas(t *testing.T)                  // t.Run para cada 409; em todos o terminal segue vivo e o card intacto
func TestManualSemConversa(t *testing.T)              // sem .jsonl: 409, nada fechado
func TestManualConversaEmDuasJanelas(t *testing.T)    // 409
func TestSweepNaoDescartaManual(t *testing.T)         // limite 0 e origem abaixo: segue pending
// terminal_esc_test: tirar o caso "sem card" de TestEscNaoMudaNadaSemCardSemTurnoOuAgy e criar
func TestEscSemCardFechaOTurnoEIniciaATrocaManual(t *testing.T)
// agentcore/switch_test:
func TestSwitchSemCardConsultaOLivro(t *testing.T)    // needs == false, handled respeitado
```

- [ ] **Step 2:** `go test ./internal/api ./internal/agentcore -run 'AccountOptions|Manual|Esc|Switch'` — falha.
- [ ] **Step 3:** implementar; publicar `switches` no pedido.
- [ ] **Step 4:** `go test ./internal/...` — passa.
- [ ] **Step 5:** commit `feat(api): pedido manual de troca de conta (NAC-191)`.

---

### Task 9: Seletor e faixa na web

**Files:**
- Create: `web/src/pages/terminals/AccountPicker.tsx`
- Modify: `web/src/api/types.ts`, `web/src/api/queries.ts`, `web/src/api/useStream.ts` (`'account-options'` em `terminals`, `switches`, `plan`, `accounts`, `companies`, `sessions`), `AccountSwitchBanner.tsx`, `GridTile.tsx`, `TerminalPanel.tsx` (os dois "Conta:"), `TerminalFocusLayout.tsx`, `web/src/pages/Terminals.tsx`
- Test: `AccountPicker.test.tsx`, `AccountSwitchBanner.test.tsx`, testes existentes de `Terminals`

**Interfaces:**
- Consumes: contrato da Task 8; campos da Task 6.
- Produces:
  - `AccountSwitch` ganha `manual`, `terminal_id`, `pinned`, `notice`; `TerminalAccounts`, `AccountOption` como no JSON.
  - `useAccountOptions()`, `useRequestAccountSwitch()`
  - `<AccountPicker terminalId={string} account={string | undefined} />`
  - `latestSwitch(list, sessionId?, cardKey?, terminalId?)`; `<AccountSwitchBanner terminalId? …>`

Comportamento:
- Sem opções para o terminal: o `Conta: X` de hoje. Com opções: `<select aria-label="Conta do terminal">`, cada item `nome · N%`; sem login: desabilitado, `nome (sem login)`.
- Escolher abre confirmação no lugar (botões **Trocar** e **Cancelar**): `Trocar este terminal para a conta <x>? A conversa e a memória do projeto passam para ela. Comandos e subagentes em segundo plano deste terminal serão encerrados.` Acima do limite, mais `A conta <x> está em N%.`; com turno aberto, mais `A troca acontece ao fim do turno.` Erro do POST em `role="alert"`.
- Faixa: casa também por `terminal_id`, aparece em terminal sem card e no modo simples quando `manual` ou com `notice`. Textos manuais: pendente `Ao fim do turno, este terminal passa para a conta <to>.` com **Cancelar troca**; rodando `Trocando para a conta <to>…`; `done` com `notice`: o aviso e **Dispensar**; `done` sem aviso: nada.
- `Terminals.tsx`: troca com `new_terminal_id` presente na lista vale como substituição também em `running`.

- [ ] **Step 1: Testes** (mesmo estilo de `AccountSwitchBanner.test.tsx`, com `fetch` falso)

```tsx
it('sem opções mostra o texto da conta')
it('lista as contas com uso e desabilita a sem login')
it('confirma antes de pedir e envia terminal_id e to')   // POST /api/account-switches com {"terminal_id":"t1","to":"nobretech"}
it('avisa conta acima do limite e turno aberto')
it('manual pendente em terminal sem card: texto e Cancelar troca')
it('done com notice mostra o aviso e Dispensar')
it('a grade troca o tile já com a troca em running e o novo terminal na lista')
```

- [ ] **Step 2:** `pnpm -C web test --run AccountPicker AccountSwitchBanner Terminals` — falha.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `pnpm -C web test --run && pnpm -C web build` — passa.
- [ ] **Step 5:** commit `feat(web): escolher a conta do terminal (NAC-191)`.

---

### Task 10: Manual, CHANGELOG e suíte

**Files:**
- Modify: `docs/manual.md` (seção "Várias contas por empresa e troca no limite" e uma subseção "Trocar a conta de um terminal"), `CHANGELOG.md`

- [ ] **Step 1:** documentar: onde está o seletor e quando ele não aparece; fim de turno e Esc; o que vai na conversa (o corte e o marcador) e o que se perde (processos em segundo plano, opções como `--model` com que o terminal foi aberto); memória compartilhada, onde ficam as cópias e o que acontece com a conta que sai da lista; a conversa passa para a outra organização; as duas reservas; a automática também leva a conversa; "Reabrir na plataforma" não leva; "Limpar e continuar" abre na conta ativa da empresa. Corrigir no texto antigo o que dizia que a automática abre conversa nova.
- [ ] **Step 2:** `make test` — tudo passa.
- [ ] **Step 3:** commit `docs: troca manual de conta (NAC-191)`.

---

## Teste real (do usuário, depois do `make update`; não é tarefa de agente)

Num projeto de teste com as contas A e B, as duas logadas:

1. Abrir um terminal na A, pedir para ler um arquivo grande, mandar um subagente e gravar uma memória.
2. Rodar `/compact`, trabalhar mais um pouco e trocar para B pelo seletor. Esperado: mesma conversa, sem tela de erro, sem pedir login; o agente grava `nobre note` e continua. Perguntar algo de antes e de depois da compactação.
3. Rodar `/context` e comparar o tamanho com o de antes (registros de requisição que ficaram podem anular parte do tratamento).
4. Pedir uma memória nova na B. Anotar se o Claude pede permissão para gravar na pasta ligada; se pedir, vale trocar a ligação pela sincronização por cópia.
5. Voltar para A: conversa com o que foi feito na B, memória nova presente, cópia `.antes-da-troca-*` na pasta da A.
6. Trocar durante um turno (espera o fim) e outra vez com Esc. Trocar um terminal sem card.
7. `make update` e conferir que o terminal volta na conta escolhida.
8. Conferir no card o custo (sem salto na troca) e o "Onde parei".

Não verificado até aqui, e coberto por este roteiro: conversa compactada, subagentes, modo interativo, `--resume` com pedido inicial e o registro `session-owner` com a conta antiga. Erro da API só aparece no primeiro pedido, com o processo vivo: a reserva automática não o detecta.
