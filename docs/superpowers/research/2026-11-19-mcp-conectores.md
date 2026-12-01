# MCP remoto nos assistentes web/desktop (estado em 2026-11-19)

Escopo: o que cada assistente exige de um servidor MCP remoto proprio (Go, self-hosted). Fontes primarias; onde so achei fonte secundaria ou a pagina nao diz, esta marcado **[nao confirmado]**.

## Resumo

| Assistente | Remoto MCP? | Planos | Transporte | Auth | URL publica HTTPS? | Escrita |
|---|---|---|---|---|---|---|
| Claude (web/Desktop) | Sim ("custom connectors") | Free (1 conector), Pro, Max, Ultra, Team, Enterprise | nao nomeado na pagina [nao confirmado] | OAuth, headers fixos (API key/bearer) ou sem login | Sim, porta 443, acessivel dos IPs da Anthropic | Sim |
| ChatGPT (web) | Sim ("plugins" > "Add custom MCP server", developer mode) | Conflito entre docs, ver abaixo | SSE e streaming HTTP | OAuth (CIMD, DCR ou credenciais estaticas), sem auth, ou misto | Nao exigido explicitamente; aceita "Secure MCP Tunnel" | Sim, com confirmacao |
| Gemini (gemini.google.com) | Sim ("custom apps"), restrito | Conta Google pessoal, 18+, EUA, ingles, historico ligado | "padrao MCP" (nao detalha) | DCR; senao credenciais manuais | Implicito (URL do servidor) | Sim, confirmacao manual |
| Gemini Enterprise | Sim (admin) | Pre-GA | Somente Streamable HTTP | Sem auth ou OAuth 2.0 (client id/secret) | Sim, publico | via escopos OAuth |
| Microsoft Copilot Studio | Sim | licenca Copilot Studio [nao confirmado] | Somente Streamable (SSE removido apos ago/2025) | Nenhuma, API key (header/query), OAuth 2.0 (dynamic discovery/DCR, dynamic, manual) | Sim | Sim (sujeito a DLP) |
| Microsoft 365 Copilot (plugin) | Sim, via plugin `agentConnectors` | tenant + aprovacao de admin | "suportado pelo host" | None, OAuthPluginVault, ApiKeyPluginVault, DynamicClientRegistration, AzureKeyVault | Sim, HTTPS, TLS 1.2+ | Sim |

## 1. Claude (claude.ai e Claude Desktop)

- Suportado em claude.ai, Claude Desktop, Cowork e mobile. Planos: Free (limitado a 1 conector custom), Pro, Max, Ultra, Team, Enterprise. https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp
- Conexoes de conectores remotos partem dos servidores da Anthropic, nao da maquina do usuario. O servidor precisa ser alcancavel pela internet publica a partir dos IPs da Anthropic, em HTTPS porta 443 (outras portas nao suportadas). Para rede privada, liberar os IPs da Anthropic no firewall. Servidores locais em `claude_desktop_config.json` (stdio) nao valem para claude.ai. Mesma fonte.
- Auth: "Sign in now", "Sign in when needed" ou "No sign in". Cliente OAuth: "Use Claude's published identity (Recomendado)", "Register automatically" ou "Use your own OAuth client" (Client ID + secret opcional; redirect `https://claude.ai/api/mcp/auth_callback`). Alternativa: headers fixos (API key, bearer). A pagina nao usa os termos DCR/CIMD/PKCE; "Register automatically" corresponde a DCR por inferencia [nao confirmado]. Mesma fonte.
- Admin: em Team so Owner/Primary Owner adicionam conectores; em Enterprise, papel customizado com "Manage access to Libraries". Membros depois clicam em Connect individualmente. Conector com credencial compartilhada da o mesmo acesso a todos. Mesma fonte.
- Limite de numero de tools: a pagina nao informa. Transporte: a pagina nao nomeia; Streamable HTTP e o caminho previsto pela spec, SSE esta deprecado (ver secao 5).

## 2. ChatGPT (web)

- Adicionar: Plugins > "+" > "Add custom MCP server" > nome, URL (ou Secure MCP Tunnel), auth > "Create as a plugin" > instalar. https://developers.openai.com/api/docs/guides/developer-mode e https://developers.openai.com/api/docs/mcp
- Transporte: "SSE and streaming HTTP". Exemplos oficiais usam `/mcp` (Streamable HTTP). Mesma fonte.
- Auth: OAuth, sem auth, ou misto (initialize/list tools sem auth, cada tool declara seu security scheme). Com OAuth: credenciais estaticas se informadas; senao CIMD (Client ID Metadata Documents, `none` ou `private_key_jwt`) se o AS suportar; senao DCR se configurado. Mesma fonte.
- Leitura vs escrita: escrita exige confirmacao por padrao; tools sem anotacao `readOnlyHint` sao tratadas como escrita. Aprovar/negar pode ser lembrado so dentro da conversa. Nao precisa de tools `search`/`fetch` (so para deep research/company knowledge, onde sao read-only com schema definido). Mesmas fontes.
- Planos: **fontes divergem**. A doc de desenvolvedor lista Pro, Plus, Business, Enterprise e Education (web); o help center ("Developer mode and full MCP connectors") cita Business e Enterprise/Edu. Nao consegui abrir o help center (403); o resumo vem de busca. Business: so admin/owner habilita developer mode e implanta o app; Enterprise/Edu: RBAC. https://help.openai.com/en/articles/12584461-developer-mode-and-full-mcp-connectors-in-chatgpt (nao acessado diretamente). Tratar Plus/Pro como **nao confirmado** e validar numa conta real.
- Desktop: a doc fala em ChatGPT web; app desktop nao documentado separadamente [nao confirmado].
- URL publica: nao ha exigencia escrita, mas a conexao parte da infraestrutura da OpenAI, entao localhost nao funciona sem tunnel (inferencia).

## 3. Google Gemini

- App Gemini (consumidor): "custom apps" aceitam URL de servidor MCP remoto. Requisitos: 18+, EUA, conta Google pessoal (nao trabalho/escola), historico (Keep Activity) ligado, so ingles, conectar somente em gemini.google.com (depois funciona no mobile). Se o servidor nao suporta DCR, "Advanced features" permite informar credenciais manualmente. Escrita exige confirmacao manual. https://support.google.com/gemini/answer/17209137?hl=en&co=GENIE.Platform%3DDesktop
- A pagina nao diz transporte nem planos pagos. Nao ha suporte em contas Workspace nesse caminho.
- Gemini Enterprise (admin): somente Streamable HTTP (SSE nao), URL geralmente `/mcp`; sem auth ou OAuth 2.0 com Client ID/Secret; redirect `https://vertexaisearch.cloud.google.com/oauth-redirect`; endpoint HTTPS publico; conexao desativada por padrao, admin habilita; Pre-GA. https://support.google.com/g/answer/17106276?hl=en

## 4. Microsoft Copilot

- Copilot Studio (agentes): wizard MCP (Tools > Add a tool > New tool > Model Context Protocol). Somente transporte Streamable; SSE nao e mais suportado desde ago/2025. Auth: None, API key (header ou query), OAuth 2.0 com "Dynamic discovery" (DCR + discovery, o mais simples), "Dynamic" ou "Manual" (client id/secret, URLs, scopes; gera callback URL). Politicas de DLP do Power Platform regulam o acesso. Alternativa: conector custom OpenAPI com `x-ms-agentic-protocol: mcp-streamable-1.0`, ou registro via Agent 365 com aprovacao de admin. https://learn.microsoft.com/microsoft-copilot-studio/mcp-add-existing-server-to-agent
- Microsoft 365 Copilot (plugin): `agentConnectors[].toolSource.remoteMcpServer` no manifesto do app, endpoint HTTPS publico, TLS 1.2+. Auth: None, OAuthPluginVault (redirect `https://teams.microsoft.com/api/platform/v1.0/oAuthRedirect`), ApiKeyPluginVault, DynamicClientRegistration (RFC 7591; Entra ID nao fornece DCR, use OAuth estatico), AzureKeyVault. Requer aprovacao de admin; Copilot Cowork ainda exige arquivo de descricao de tools. A doc avisa que suporte varia por experiencia/host. https://learn.microsoft.com/en-us/microsoft-365/copilot/extensibility/configure-plugin-mcp-servers e https://learn.microsoft.com/en-us/microsoft-365/copilot/extensibility/plugin-type-mcp-servers
- App Copilot consumidor (copilot.microsoft.com): nao encontrei documentacao de MCP remoto custom [nao confirmado]. Limite de numero de tools: nao encontrado.

## 5. Spec de autorizacao MCP (versao mais recente: 2026-07-28)

Fonte: https://modelcontextprotocol.io/specification/latest/basic/authorization (e subpaginas `/specification/2026-07-28/basic/authorization/...`), changelog https://modelcontextprotocol.io/specification/2026-07-28/changelog

- Autorizacao e OPCIONAL, mas para HTTP deve seguir a spec. Servidor MCP = resource server OAuth 2.1; AS implementa OAuth 2.1.
- Servidor MUST implementar Protected Resource Metadata (RFC 9728), com `authorization_servers` (>=1). MUST oferecer ao menos um: header `WWW-Authenticate: Bearer resource_metadata="..."` no 401, ou well-known `/.well-known/oauth-protected-resource[/path]`. Recomendado SHOULD incluir `scope` no challenge.
- AS MUST ter metadata RFC 8414 (`/.well-known/oauth-authorization-server`) ou OIDC Discovery; clientes tentam ambos, e validam `issuer`.
- Registro de cliente: ordem SHOULD = pre-registro, depois CIMD (`client_id_metadata_document_supported: true`), depois DCR (RFC 7591) como fallback. **DCR esta deprecado** na 2026-07-28 (mantido por compatibilidade); CIMD (draft-ietf-oauth-client-id-metadata-document-00) e o caminho novo. Hoje clientes reais ainda usam DCR (Copilot Studio, Gemini; ChatGPT aceita CIMD ou DCR).
- Cliente MUST enviar `resource` (RFC 8707) nas requisicoes de autorizacao e token; servidor MUST validar que o token foi emitido para ele (audience) e NAO aceitar/repassar outros tokens. PKCE: exigido por OAuth 2.1 (S256); o fluxo da spec inclui code_challenge/code_verifier. Token so no header `Authorization: Bearer`, nunca na query; 401 para token invalido/expirado, 403 `insufficient_scope` com `scope`. AS SHOULD incluir `iss` (RFC 9207).
- Transporte 2026-07-28: sessoes e `Mcp-Session-Id` removidos, sem handshake `initialize` (versao/capabilities em `_meta` de cada request), `server/discover` obrigatorio, headers `Mcp-Method`/`Mcp-Name` em POSTs, SSE legado deprecado, sem resumabilidade (`Last-Event-ID`). Clientes atuais ainda falam 2025-11-25/2025-06-18, entao o servidor deve aceitar versoes antigas tambem.

## 6. Bibliotecas Go

- `github.com/modelcontextprotocol/go-sdk` (oficial). Pagina pkg.go.dev mostra v1.8.0 (2026-09-04, nao e a ultima); README: v1.7.0+ cobre spec 2026-07-28 e anteriores (2025-11-25, 2025-06-18, 2025-03-26, 2024-11-05). Tem `mcp.NewStreamableHTTPHandler`. Pacote `auth`: `RequireBearerToken(verifier, opts)` (401 + WWW-Authenticate), `ProtectedResourceMetadataHandler` (RFC 9728 com CORS), `TokenInfoFromContext`, `GetAuthServerMetadata`; lado cliente (`AuthorizationCodeHandler`, CIMD, DCR) marcado experimental. Pacote `oauthex` com `ProtectedResourceMetadata`. Fontes: https://github.com/modelcontextprotocol/go-sdk, https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/auth, https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp. Nao verifiquei opcao stateless do handler.
- `github.com/mark3labs/mcp-go`. README: implementa spec 2025-11-25 (compat. com 2025-06-18, 2025-03-26, 2024-11-05); `StreamableHTTPServer` e um `http.Handler`; publica PRM RFC 9728 (`WithProtectedResourceMetadata`, `NewProtectedResourceMetadataHandler`). Sem middleware de validacao de token documentado (so middleware de tool); validacao de token fica por nossa conta. Nao menciona 2026-07-28. Fonte: https://github.com/mark3labs/mcp-go
- Nenhuma das duas e um Authorization Server: `/authorize`, `/token`, `/register` ou CIMD precisamos implementar (ou delegar a um IdP externo).

## 7. O que nosso servidor precisa implementar para cobrir os quatro

1. Endpoint MCP unico em HTTPS publico, porta 443, dominio com TLS valido (Claude exige 443 e IPs publicos; Copilot exige TLS 1.2+). Localhost so serve para dev local (stdio/CLI), nunca para os apps web/desktop. Em dev, usar tunnel.
2. Transporte Streamable HTTP em `/mcp`. Nao implementar SSE legado (Copilot Studio e Gemini Enterprise o recusam; deprecado na spec). Aceitar protocolo 2025-11-25 e 2026-07-28 (go-sdk v1.7+).
3. Papel de resource server: 401 com `WWW-Authenticate: Bearer resource_metadata=...` e `scope`; `/.well-known/oauth-protected-resource` (e variante com path) com `authorization_servers`; validar token (assinatura, expiracao, audience = URL do MCP), 403 `insufficient_scope`.
4. Authorization server (proprio ou IdP externo) com: metadata RFC 8414 (e idealmente OIDC `openid-configuration`), `authorization_code` + PKCE S256, refresh token, suporte a `resource` (RFC 8707), `iss` (RFC 9207).
5. Registro de cliente em tres vias: DCR RFC 7591 (`registration_endpoint`; exigido na pratica por Copilot Studio "Dynamic discovery", Gemini consumidor e M365 DCR; "Register automatically" do Claude), CIMD (ChatGPT e caminho da spec; anunciar `client_id_metadata_document_supported`) e clientes pre-registrados (client id/secret estaticos; Claude "own OAuth client", ChatGPT estatico, Copilot Studio Manual, Gemini Enterprise). Permitir cadastrar redirect URIs conhecidos: `https://claude.ai/api/mcp/auth_callback`, `https://teams.microsoft.com/api/platform/v1.0/oAuthRedirect`, `https://vertexaisearch.cloud.google.com/oauth-redirect`, mais o que a conta ChatGPT/Gemini exibir.
6. Opcao de fallback sem OAuth: aceitar API key por header (Claude headers fixos, Copilot Studio API key header/query) para ambientes onde OAuth atrapalhe; documentar que e menos seguro (credencial compartilhada, sem identidade por usuario). Nunca aceitar token na query de forma geral (a spec proibe; API key em query so se Copilot Studio exigir, e tratar como excecao).
7. Tools: anotar `readOnlyHint: true` nas de leitura (ChatGPT trata o resto como escrita e pede confirmacao; Gemini tambem confirma escrita). Nomes/descricoes claros (Copilot Studio orquestra pela descricao; Cowork pede arquivo de descricao de tools). Manter conjunto de tools pequeno e deterministico (spec 2026-07-28: ordem deterministica, `ttlMs`/`cacheScope` em listas). Opcionalmente expor `search` e `fetch` read-only para deep research do ChatGPT.
8. Operacao: CORS no PRM e AS metadata; permitir IPs da Anthropic/OpenAI/Google/Microsoft no firewall se houver; documentar para o admin o passo a passo por plano (Claude Owner em Team; ChatGPT admin em Business; Gemini Enterprise admin; Copilot admin approval).
9. Riscos de produto: Gemini consumidor so EUA/ingles/conta pessoal (inviavel para time brasileiro em conta Workspace); ChatGPT Plus/Pro nao confirmado; M365 Copilot e Copilot Studio exigem tenant e admin. Prioridade de suporte sugerida: Claude, ChatGPT (Business), Copilot Studio, depois Gemini.

## Lacunas a validar manualmente

- Plano minimo do ChatGPT (Plus/Pro vs so Business/Enterprise) e se o desktop app tem o mesmo recurso.
- Se Claude usa DCR ou CIMD por padrao em "Use Claude's published identity", e transporte exigido.
- Limites de quantidade de tools em qualquer um dos quatro (nenhuma pagina consultada informa).
- Copilot consumidor (copilot.microsoft.com) e licenciamento do Copilot Studio.
- Opcao stateless e comportamento da 2026-07-28 no handler do go-sdk.
