// Package confluencetest guarda as respostas do Confluence Cloud que o
// cliente (internal/knowledge/confluence) e o Confluence simulado seguem.
//
// As respostas em testdata/ foram montadas pela documentação pública da
// Atlassian (esquemas OpenAPI da REST API v1 e v2 e a página de limites de
// taxa), com conteúdo sintético: site exemplo.atlassian.net, espaços ENG e
// OPS, conta Pessoa Exemplo. Ainda não foram conferidas contra um site real.
// A conferência é scripts/conferir-confluence.sh, que roda o TestLive de
// internal/knowledge/confluence; se algo vier diferente, corrija o
// decodificador e estes arquivos juntos.
//
// Arquivos (os achados e as URLs da documentação estão no plano
// docs/superpowers/plans/2026-12-01-conhecimento-fatia-1.md, seção
// "Achados da Tarefa 1"):
//
//   - page.json: GET /wiki/api/v2/pages/12?body-format=atlas_doc_format,
//     com o ADF como texto em body.atlas_doc_format.value.
//   - page_v2.json: a mesma página na versão seguinte, com uma seção a mais.
//   - search.json: GET /wiki/rest/api/content/search?cql=…&limit=2&expand=version,space,
//     primeira página, com _links.next.
//   - search_page2.json: a página seguinte da mesma busca, sem _links.next.
//   - account.json: GET /wiki/rest/api/user/current.
//   - spaces.json: GET /wiki/api/v2/spaces, sem próxima página.
//   - 429.txt: linha de status e cabeçalhos de um 429, copiados do exemplo
//     da documentação (sem corpo).
//
// O Confluence simulado (Fake, em fake.go) monta as respostas a partir
// destes arquivos.
//
// Este pacote só usa a biblioteca padrão: não importa internal/knowledge nem
// internal/knowledge/confluence, para que os testes de ambos possam
// importá-lo sem ciclo.
package confluencetest

import "embed"

// Recorded tem os arquivos de testdata/, lidos com
// Recorded.ReadFile("testdata/page.json").
//
//go:embed testdata/*
var Recorded embed.FS
