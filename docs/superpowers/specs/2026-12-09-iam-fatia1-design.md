# IAM Fatia 1: cadastro, primeiro admin e usuário único Produto/Engenharia (NAC-152)

## Intenção

Começar simples. Hoje o servidor do time (módulo Produto) tem uma tabela `members`
usada por cards, backlog, PO, chat e dispositivos, e o cadastro só nasce por
convite criado na linha de comando. O Cockpit local (módulo Engenharia) grava
`owner_id = 'me'` e só conhece o usuário do time depois de parear o dispositivo
(`team.json` guarda o `Member`). O objetivo: um usuário só nos dois módulos, para
que os cards conversem, com o modelo pronto para evoluir a CIAM (SSO, RBAC
configurável, SAML) nas fatias do plano grande, sem refazer o schema.

O plano completo (OIDC, SAML, RBAC, painel root) continua valendo como roadmap:
`/home/nobre/.gemini/antigravity-cli/brain/826c17e4-e6fa-4bb5-865a-5eb261d44956/scratch/iam_plan.html`.
Nada dele entra nesta fatia além do schema marcado abaixo.

## Decisões (2026-12-09)

- Cadastro continua **só por convite**; o primeiro admin nasce por **/setup** na web com token de boot, sem CLI.
- ~~A Engenharia local grava o usuário do time no lugar de `'me'`~~: descartado após ler o código (ver item 3); o ponto segue em aberto.
- Preparo para CIAM **só no schema**: identidades externas e senha opcional. Nenhuma integração, nenhum pacote `iam` ainda.

## Escopo

### 1. Primeiro admin pela web (/setup)

- Ao subir `nobre-team serve` sem nenhum membro admin ativo, o servidor gera um token de boot (256 bits, TTL 30 min), guarda só o hash **em memória** (sem tabela: reiniciar o serviço já gera outro) e imprime a URL `/setup` e o token **uma única vez** no log.
- `GET /api/setup/status` e `POST /api/setup` só respondem enquanto não houver admin. Depois disso respondem `404`.
- O POST recebe token, nome, e-mail e senha; cria o admin, invalida o token, abre a sessão. Reaproveita a política de senha, o semáforo de bcrypt e o rate limit por IP de `internal/team/auth`.
- Tela `/setup` em `web/src/team`. O CLI `nobre-team invite` continua existindo como caminho alternativo.

### 2. Cadastro pela web

- O admin cria, lista e revoga convites na tela de Admin. Hoje só existe `POST /api/invites`: listagem (`GET /api/invites`) e revogação (`DELETE /api/invites/{id}`) são novas (confirmado no código).
- Aceite do convite (`/api/invites/{token}/accept`) não muda.

### 3. Usuário único Produto/Engenharia

**Correção após ler o código (2026-12-09):** a premissa original era trocar o `owner_id = 'me'` local pelo usuário do time. Nenhum código Go lê `owner_id`: é só o default de partição previsto em `docs/spec.md` para times, e mexer nele em todas as tabelas locais não traria nada. A ligação de identidade **já existe**: o dispositivo pareado pertence a um `members.id` (`devices.member_id`) e o servidor deriva o dono de cada card sincronizado dessa relação (`Card.OwnerMemberID`).

Por isso esta fatia **não** reatribui `'me'` nem mexe no schema local. O que falta para "os cards se falarem" de verdade ainda precisa ser apontado pelo usuário (ver "Pergunta em aberto"); nenhuma tarefa do plano cobre este item até lá.

### 4. Schema pronto para CIAM (migração `006_iam.sql`)

- `members.password_hash` passa a aceitar `NULL` (usuário só-SSO no futuro).
- `user_identities(id, member_id, provider, subject, email, created_at, last_login_at, UNIQUE(provider, subject))`. Nesta fatia só existe a identidade `local`, preenchida para os membros atuais.
- `org_id` **não** entra agora nas tabelas de produto. Fica registrado como decisão futura da Fatia de multi-tenant, para não inflar esta migração.
- Migração compatível com bancos existentes (SQLite recria a tabela `members` preservando ids e FKs).

## Fora de escopo

SSO (Google, GitHub, Microsoft, OIDC), SAML, RBAC configurável, papéis customizados, painel root, auditoria, MFA, cofre de segredos, auto-cadastro aberto.

## Riscos e armadilhas

- A migração de `members` mexe numa tabela referenciada por quase tudo; testar com banco real migrado e `PRAGMA foreign_key_check`.
- Migração `006` está livre: `005` é a última no `main` e em todos os worktrees (conferido em 2026-12-09). Reconferir antes de implementar.
- O token de boot no log é segredo: não gravar em arquivo nem no banco em claro.

## Critérios de aceite

1. Servidor limpo: sobe, imprime URL e token; `/setup` cria o admin e passa a responder `404`; token expirado ou reutilizado é recusado.
2. Admin cria convite pela web; a pessoa aceita e entra; revogar convite impede o aceite.
3. (Pendente da pergunta em aberto.)
4. Banco de produção antigo migra sem perder membros, sessões, convites nem cards; `foreign_key_check` limpo.
5. Sem time configurado, o Cockpit local funciona como hoje.

## Pergunta em aberto

Com a identidade já ligada por dispositivo, o que hoje **não** conversa entre Produto e Engenharia? Exemplos possíveis: card do Produto não aparece no Cockpit local; o usuário local não vê quem ele é no time; atribuir card no Produto não chega à máquina da pessoa. Sem essa resposta, o item 3 fica fora da implementação.
