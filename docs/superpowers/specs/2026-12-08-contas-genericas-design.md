# Contas: uma tela só, por conta, com provider e área segura para plataformas (NAC-166)

## Intenção

A configuração de contas está espalhada e confusa. "Contas do Claude" fica numa seção, a lista de contas de cada empresa fica em Empresas, os limites ficam em Limites e o limite de troca fica em Fluxo. O usuário quer um lugar só para:

- ver cada conta e quanto do limite ela já usou;
- atribuir uma conta de um provider a uma empresa (NobreTech, Bravonix) ou a um projeto (mscloud, turing);
- cadastrar com segurança contas de plataformas. O GitHub vai alimentar o Second Brain no futuro; o Trello vai servir ao MVP de integração com o board de produto, tecnologia e engenharia.

A entrega começa só com o Claude entre os agentes, mas cada conta já tem um provider, para os outros entrarem depois sem refazer a tela.

## O que o usuário decidiu

- Uma tela só, organizada **por conta** (esboço A). Cada conta é um cartão com:
  - o uso nas janelas de 5h e semanal;
  - as empresas e os projetos a que está atribuída;
  - as ações da conta.
- **Atribuir** a uma empresa ou direto a um projeto, a partir da própria conta.
- Agentes: **só o Claude** nesta entrega.
- **Área segura** para contas de plataformas: GitHub e Trello. Nesta entrega elas só são cadastradas, conferidas e atribuídas; as integrações vêm depois.
- **Fora:** limite por modelo, limite diário, limites de custo nesta tela, contas de outros agentes, e as integrações com GitHub e Trello em si.
- As propostas do esboço A detalhado foram aprovadas com "pode implementar":
  - "Contas" substitui "Contas do Claude" no menu da Configuração;
  - o limite de troca vai para o topo desta tela;
  - o diálogo **Atribuir…** é por conta e mostra a ordem de troca da empresa;
  - projeto com conta própria não entra na troca automática;
  - a conta de plataforma mostra só "conectada" e os 4 últimos caracteres do token;
  - o token é conferido ao salvar;
  - GitHub e Trello também se atribuem a empresa ou projeto.

## Decisões minhas (a revisar na leitura)

1. **Onde o Claude guarda suas contas não muda.** Cadastro em `accounts.Registry` (KV), lista ordenada em `companies.claude_accounts` e ligação própria do projeto em `Registry.Projects`. A tela nova lê e escreve esses mesmos dados. Motivo: a troca automática do NAC-162 nunca rodou em uso real, e mexer no armazenamento agora tornaria impossível saber a causa de uma falha. A camada genérica por provider fica na API e na tela; o armazenamento genérico das contas de agentes fica para quando entrar o segundo agente.
2. **O % de aviso do plano continua em Limites.** Ele vale também para o Antigravity, que não tem contas. Só o limite de troca vem para a tela de Contas.
3. **Onde ficam os tokens:**
   - **Primeiro, o chaveiro do sistema**, pela biblioteca `github.com/zalando/go-keyring`. No Linux ela usa o Secret Service: o gnome-keyring desta máquina atende o serviço `nobred` pela sessão D-Bus do usuário. No macOS usa o Keychain; no Windows, o Credential Manager.
   - **Se o chaveiro não estiver disponível** (WSL, máquina sem Secret Service), o token vai para um arquivo 0600 numa pasta 0700, no mesmo padrão de `knowledge/creds.go`. Isso nunca acontece sem avisar: a conta mostra "arquivo protegido (chaveiro indisponível)".
   - **Chaveiro bloqueado** é erro, com a mensagem pedindo para desbloquear. Não cai para o arquivo.
4. **O Trello pede chave da API e token** (os dois vão em cada chamada). O GitHub pede um token de acesso pessoal.
5. **Conta de plataforma não tem ordem.** Uma empresa pode ter várias contas do GitHub, e nenhuma é a "principal". A ordem só existe no Claude, porque é a ordem de troca.
6. **A tabela "conta por projeto" e o campo de contas em Empresas saem.** Em Empresas fica só um resumo, "Contas do Claude: nobretech, bravonix · editar em Contas", com link. Isso evita dois lugares que editam a mesma coisa.
7. **O gancho do zsh fica na tela de Contas,** abaixo dos cartões do Claude, como hoje.

## Restrições

- **O token nunca aparece** em:
  - respostas da API e eventos do stream;
  - logs do daemon;
  - o Histórico de configuração;
  - o arquivo SQLite e seus backups;
  - mensagens de erro, inclusive de validação.

  Cada um desses lugares tem um teste.
- **O repositório é público.** Os testes usam tokens falsos, e a validação usa servidores falsos locais (`httptest`). Nunca se chama o GitHub nem o Trello nos testes.
- **Portável.** O chaveiro fica atrás de uma interface, com uma versão em memória nos testes. Os testes rodam no macOS e no Windows da CI. Antes de subir:
  - `GOOS=windows GOARCH=amd64 go vet ./...`;
  - `NOBRE_TEST_FAKEAGENT=1 go test ./internal/api/`.
- **Próxima migração:** 035.
- **Textos:** em pt-BR, no tom da plataforma. Leitura ausente aparece como "sem leitura", nunca como 0%.

## Abordagens consideradas

- **A) Camada genérica sobre o que existe, mais armazenamento novo só para plataformas.** Escolhida. Não mexe na troca recém-instalada, e a tela e a API já falam em provider.
- **B) Uma tabela genérica de contas para tudo,** migrando o cadastro do Claude, `claude_accounts` e as ligações de projeto. É o modelo mais limpo, mas reescreve o armazenamento que a troca do NAC-162 usa, antes de ela ter rodado em uso real. Fica para quando houver um segundo agente com contas.
- **C) Só refazer a tela,** guardando as plataformas em arquivo, como o Confluence. É o menor trabalho, mas não atende à "área segura" que o usuário pediu, e deixaria a atribuição de plataformas sem lugar no banco.

## O que construir

### Dados (migração 035)

- **`platform_accounts`:**
  - `id`;
  - `provider` (`github` | `trello`);
  - `name` (nome dado pelo usuário, único por provider);
  - `login` (usuário devolvido pela validação);
  - `hint` (4 últimos caracteres do token);
  - `storage` (`keychain` | `file`);
  - `checked_at` (última validação com sucesso);
  - `check_error` (último erro de validação, sem o token);
  - `created_at`.
- **`platform_account_links`:**
  - `account_id`, `company_id`, `project_id`;
  - exatamente um dos dois últimos preenchido;
  - único por par;
  - apagado em cascata com a conta, a empresa ou o projeto.
- O segredo fica no chaveiro, com o serviço `nobreai-cockpit` e o usuário `platform:<id>`, ou no arquivo `paths.ConfigDir("secrets/platform-<id>.json")`. O conteúdo é JSON `{token, key?}`.

### Segredos (`internal/secrets`)

- **Interface:** `Set(key, value string) error`, `Get(key string) (string, error)`, `Delete(key string) error`.
- **Implementações:** o chaveiro, o arquivo 0600 e uma em memória para os testes.
- **Escolha do armazenamento:** um `Open` tenta o chaveiro e, se ele não existir, devolve o arquivo junto com o tipo usado. Chaveiro bloqueado vira erro.

### Validação (`internal/platform`)

- **GitHub:** `GET {base}/user` com `Authorization: Bearer <token>` e `Accept: application/vnd.github+json`. Com 200, guarda `login`.
- **Trello:** `GET {base}/1/members/me?key=<key>&token=<token>`. Com 200, guarda `username`.
- **Endereços base injetáveis**, para os testes usarem servidores falsos.
- **Tempo limite** de 10 s.
- **Mensagem de erro** pelo código: 401 vira "token recusado", e assim por diante. Nunca o corpo nem a URL com o token.

### API

**Plataformas:**
- `GET /api/platform-accounts`: lista sem segredo, com `links`.
- `POST /api/platform-accounts` com `{provider, name, token, key?}`: valida, guarda o segredo, depois grava a linha e devolve a conta. Se a gravação da linha falhar, apaga o segredo.
- `PUT /api/platform-accounts/{id}/secret` com `{token, key?}`: valida e troca o segredo.
- `POST /api/platform-accounts/{id}/check`: valida de novo e atualiza `checked_at` ou `check_error`.
- `PUT /api/platform-accounts/{id}/links` com `{companies: [id], projects: [id]}`: substitui as atribuições.
- `DELETE /api/platform-accounts/{id}`: apaga o segredo e a linha.

**Claude:**
- `PUT /api/accounts/{name}/assignments` com `{companies: [{id, position}], projects: [id]}`.
  - **Tudo ou nada:** as listas das empresas (a conta entra na posição pedida ou sai) e as ligações de projeto do cadastro mudam juntas, numa transação.
  - Empresa que não permite o Claude dá 400, com o motivo.
  - Depois de salvar, roda o recálculo da conta ativa, como as rotas atuais fazem.

**Geral:**
- Cada mudança publica o tópico `accounts`.
- O Histórico registra "conta GitHub ‘x’ criada", "atribuições de ‘bravonix’ mudaram" e afins, sem segredo.

### Tela (Configuração › Contas)

- O menu troca "Contas do Claude" por **Contas**.
- **No topo:** "Trocar de conta ao chegar em [90]% do limite (5h ou semanal) · 0 desliga", com Salvar. O campo sai do formulário de Fluxo.
- **Agentes · Claude:** um cartão por conta.
  - Nome e situação: logada ou não, plano e e-mail.
  - Barras de 5h e semanal, com o horário de reinício, vindas de `/api/plan-limits`. Leitura vencida ou ausente aparece como "sem leitura".
  - "Atribuída a": empresas com o papel (principal, reserva 2, …) e projetos com conta própria.
  - Botões **Atribuir…**, **Entrar de novo** e **Remover**.
- **+ Adicionar conta:** escolhe o provider. O Claude abre o fluxo atual de cadastro com o terminal de login; GitHub e Trello abrem o formulário de token. O Trello tem dois campos e um link para onde se gera a chave.
- **Diálogo Atribuir…:**
  - Empresas com caixa de marcar. A empresa que não permite o Claude aparece desabilitada, com o motivo.
  - Para empresa com mais de uma conta, a ordem de troca aparece ali, com subir e descer.
  - Projetos com busca, mostrando a conta que herdam hoje.
  - Salvar faz uma única chamada.
- **Plataformas:** um cartão por conta.
  - Mostra provider e nome, "conectada · ••••hint" ou "erro: …", onde está guardada e quando foi conferida.
  - Botões **Atribuir…** (empresas e projetos, sem ordem), **Trocar token**, **Conferir** e **Remover**.
- **Gancho do zsh:** continua abaixo dos cartões do Claude.
- **Empresas:** o campo de contas vira um resumo com link para Contas.
- **Referências antigas a atualizar:**
  - `SWITCH_OFF_TEXT` passa a dizer "limite 0 em Configuração › Contas";
  - o alerta do Go passa a dizer "ligue em Configuração › Contas";
  - o link do alerta no HeaderBar;
  - a linha de contas do `NewTerminal.tsx`;
  - `docs/manual.md`.

## Como testar

1. Na tela de Contas, conferir as barras de 5h e semanal das duas contas do Claude, e "sem leitura" numa conta sem leitura.
2. Atribuir a `bravonix` como reserva da NobreTech e a um projeto. Abrir um terminal novo no projeto e conferir que ele abre na conta esperada.
3. Cadastrar um token do GitHub e um do Trello. Conferir que só aparece `••••xxxx`, que o token não está na resposta da API nem no banco, e que fica no chaveiro (`secret-tool search service nobreai-cockpit`).

## O que fica para quem constrói

- A forma exata dos componentes e dos testes.
- A forma da transação das atribuições no store.
- Os textos de erro de cada código HTTP da validação.
