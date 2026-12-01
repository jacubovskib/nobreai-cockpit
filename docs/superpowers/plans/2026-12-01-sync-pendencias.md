# Pendências da sincronização 2a (NAC-35)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** fechar as pendências que a revisão final do plano 2a deixou abertas: URL do servidor comparada como texto, logout sem rede, desligamento pendente sem espera crescente, adoção de card que o PM mexeu, limite por IP no início do login de dispositivo e prefixo `NAC` no time.

**Architecture:** duas tarefas. A primeira é só do servidor do time (`internal/team/...`). A segunda é só do lado local (`internal/team/syncproto`, `internal/store`, `internal/teamsync`, CLI e Configuração › Time). Nada muda nas rotas de sync além de uma mensagem de erro nova; o decoder delas segue tolerante.

**Tech Stack:** Go 1.26 (net/http, modernc.org/sqlite), React 18 + TypeScript + Vitest.

**Plano de origem:** `docs/superpowers/plans/2026-12-01-sincronizacao-subida.md` (mesmas Global Constraints). **Spec:** `docs/superpowers/specs/2026-11-18-cockpit-do-time-design.md`.

**Fora desta fatia (plano 2b):** coluna coalescida desfazendo aprovação, card movido entre projetos, card concluído na ligação e reaberto.

## Global Constraints

- As do plano 2a continuam valendo. Em especial: o `nobred` só em loopback; hooks e comandos `nobre` de agente nunca esperam o servidor do time; token só em arquivo 0600 (nunca no banco); textos e erros em português, curtos; comentários em português; nunca "hub" para o servidor do time.
- Migrações: `001_init.sql` e `002_sync.sql` do servidor e `024_team_sync.sql` local já estão no main. **Não editar nenhuma delas.** Se precisar de esquema novo, criar `003_...sql` no servidor ou `025_...sql` no local. (De preferência, resolver sem esquema novo.)
- Espera crescente igual à do worker: `min(5s·2^(n-1), 10min)`.

---

### Task 1: Servidor do time: adoção, limite por IP e prefixo

**Files:**
- Modify: `internal/team/store/sync.go` (`adoptCard` e o caminho em que o próprio dispositivo volta depois de `sync_stopped_at`), `internal/team/store/sync_test.go`
- Modify: `internal/team/auth/` (expor uma checagem por IP para o início do login de dispositivo, reaproveitando `limiteIP`), `internal/team/api/devices.go`, testes
- Modify: `internal/team/api/admin.go` (prefixo), teste

**Regras:**
1. **Adoção não religa card que o PM mexeu.** `adoptCard` recusa com `ErrConflict` e a mensagem `o card <KEY> foi reatribuído ou cancelado no servidor do time` quando o card tem `canceled_at` ou tem `assignee_id` diferente do membro do dispositivo. A mesma regra vale quando o dispositivo dono reenvia um card que estava com `sync_stopped_at` (unlink e relink): se no intervalo o PM reatribuiu a outro membro ou cancelou, o envio é recusado com a mesma mensagem e o card fica como está. Sem responsável (`assignee_id` nulo) não conta como reatribuído.
2. **Limite por IP em `POST /api/device/start`.** 10 pedidos por IP a cada 10 min, no mesmo esquema de baldes do login (IPv4 por endereço, IPv6 por /64 e /48), com o IP do cliente vindo de `ClientIP` com os proxies confiáveis, como no login. Estouro → 429 `muitos pedidos; tente de novo em alguns minutos`. O teto de 50 códigos pendentes continua.
3. **Prefixo `NAC` recusado.** `PUT` das configurações com `key_prefix` igual a `NAC` (sem diferença de maiúsculas) → 400 `NAC é a chave local do Cockpit; escolha outro prefixo`.

- [ ] **Step 1: Write the failing tests**
  - `TestAdoptCard_RecusaReatribuidoOuCancelado`: dispositivo revogado, PM reatribui o card a outro membro → o novo dispositivo do dono antigo recebe `ErrConflict` com a mensagem; idem com o card cancelado; card sem responsável é adotado.
  - `TestApplySnapshot_RelinkDepoisDeReatribuirRecusa`: `StopSync`, PM reatribui, o mesmo dispositivo reenvia → `ErrConflict`, o responsável continua o do PM e `synced` continua falso.
  - `TestDeviceStart_LimitePorIP`: o 11º pedido do mesmo IP em 10 min → 429; outro IP passa; depois de 10 min (relógio falso) passa de novo.
  - `TestSettings_RecusaPrefixoNAC`: `NAC` e `nac` → 400; `PRD` → 200.
- [ ] **Step 2: Run** `go test ./internal/team/...` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./internal/team/... ./cmd/nobre-team/` — Expected: PASS.
- [ ] **Step 5: Commit** `fix(team): adoção respeita o PM, limite por IP no login de dispositivo e prefixo NAC recusado (NAC-35)`

### Task 2: Lado local: URL normalizada, logout pendente e desligamento com espera

**Files:**
- Modify: `internal/team/syncproto/syncproto.go` (`NormalizeServerURL`), teste
- Modify: `internal/store/team.go` (`ClaimTeamSync` compara URLs normalizadas; desligamentos pendentes com tentativas e próxima tentativa), `internal/store/team_test.go`
- Modify: `internal/teamsync/config.go`, `login.go`, `syncer.go` (logout pendente, desligamento com espera), testes
- Modify: `cmd/nobre/team.go` e `web/src/pages/config/Team.tsx` (aviso de logout pendente), testes

**Interfaces:**
```go
// syncproto
func NormalizeServerURL(raw string) (string, error)
// aplica CheckServerURL; esquema e host em minúsculas; tira a porta padrão (80 em http, 443 em https);
// localhost vira 127.0.0.1; tira a barra final; descarta query e fragmento.
```
- `teamsync.Config` ganha `PendingLogouts []PendingLogout` (`json:"pending_logouts,omitempty"`), com `PendingLogout{URL, Token string}`.
- `teamsync.Status` ganha `PendingLogout bool` (`json:"pending_logout"`).

**Regras:**
1. **URL normalizada.** `StartLogin` grava a URL normalizada. `ClaimTeamSync` compara a URL guardada e a nova depois de normalizar as duas (o que já está gravado também é normalizado na hora de comparar; se a guardada não normalizar, compara o texto como hoje). `https://Time.X:443/`, `HTTPS://time.x` e `https://time.x` são o mesmo servidor; `http://localhost:7430` e `http://127.0.0.1:7430` também.
2. **Logout sem rede fica pendente.** Quando o aviso de logout ao servidor falha por rede, 5xx, 408 ou 429, o `team.json` não é apagado: fica sem login (URL, token e membro vazios) e com a entrada `{url, token}` em `pending_logouts`. O token nunca vai para o banco nem para o log. A cada volta, o worker reenvia `POST /api/sync/v1/logout` com cada token pendente (mesmo sem login atual), com espera crescente em memória. 2xx, 401 ou outro 4xx final tiram a entrada. Os logouts pendentes saem **antes** dos envios de card na volta, e quando um deles é confirmado (2xx ou 401), os cards recusados (`team_cards.error <> ''`) voltam para a fila, porque a recusa "pertence a outro dispositivo" pode ter deixado de valer. Um novo login preserva as entradas pendentes. Sem nenhuma entrada e sem login, o arquivo é apagado como hoje. `nobre team status` e Configuração › Time mostram `logout ainda não chegou ao servidor do time; tentando de novo`.
3. **Desligamento pendente com espera e sem travar a fila.** Cada entrada de `team_pending_unlinks` passa a guardar `team_project_id`, tentativas e próxima tentativa em ms. O decoder aceita também a lista antiga de números. Falha de rede, 5xx, 408 ou 429 aumenta as tentativas e marca a próxima com a espera crescente; a volta segue para a fila de cards. 401 continua marcando revogado. 2xx ou 4xx final tiram a entrada. Entradas que ainda não venceram são puladas.

- [ ] **Step 1: Write the failing tests**
  - `TestNormalizeServerURL`: os pares acima dão o mesmo resultado; `http://time.x` continua recusado.
  - `TestClaimTeamSync_URLEquivalenteNaoApaga`: dono `http://localhost:7430`, novo login `http://127.0.0.1:7430/` com o mesmo dispositivo → nada apagado; com outro dispositivo → só o caminho de "novo dispositivo".
  - `TestSyncer_LogoutSemRedeFicaPendente`: servidor parado → `Logout` deixa `team.json` sem login e com a entrada; `Status().PendingLogout`; servidor volta → o worker revoga o dispositivo no servidor e apaga o arquivo.
  - `TestSyncer_LogoutPendenteSobreviveANovoLogin`: logout sem rede, novo login, servidor volta → o dispositivo antigo é revogado e o novo segue ativo; os cards são adotados (regra 1 da Task 1 não atrapalha: o responsável é o próprio membro).
  - `TestSyncer_UnlinkPendenteComEsperaNaoTravaFila`: a rota de unlink devolve 500 → a entrada fica com tentativas 1 e espera de 5 s, e um card da fila sobe na mesma volta; com o relógio andando 5 s ela é reenviada.
  - `TestPendingUnlinks_LeFormatoAntigo`.
  - CLI e web: o aviso aparece quando `pending_logout` é verdadeiro.
- [ ] **Step 2: Run** `go test ./internal/team/syncproto/ ./internal/store/ ./internal/teamsync/ ./cmd/nobre/` e `cd web && npx vitest run src/pages/config` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go vet ./... && go test ./...`, `go test -race ./internal/teamsync/ ./internal/store/`, `cd web && npx vitest run && npx tsc --noEmit -p .` — Expected: PASS.
- [ ] **Step 5: Commit** `fix(teamsync): URL do servidor normalizada, logout pendente e desligamento com espera (NAC-35)`
