#!/usr/bin/env bash
# Confere as respostas gravadas do Confluence (internal/knowledge/confluencetest/testdata)
# contra um Confluence Cloud real, com o TestLive de internal/knowledge/confluence.
# Só faz leituras (GET). O token é lido sem eco e só vai para o ambiente do
# go test; não entra no histórico, na tela nem em arquivo.
# Uso: bash scripts/conferir-confluence.sh

ROOT=$(cd "$(dirname "$0")/.." && pwd)

echo "Conferência das respostas do Confluence contra um site real."
echo "Use uma página de teste num espaço com pelo menos duas páginas."
echo

printf 'Site (ex.: exemplo.atlassian.net): '
read -r SITE
printf 'E-mail da conta Atlassian: '
read -r EMAIL
printf 'Id da página de teste (o número depois de /pages/ no link): '
read -r PAGE
printf 'Chave do espaço da página (ex.: ENG): '
read -r SPACE
printf 'Link curto da mesma página, /wiki/x/... (opcional, Enter para pular): '
read -r SHORT
printf 'Token da API (não aparece na tela): '
read -rs TOKEN
echo

if [ -z "$SITE" ] || [ -z "$EMAIL" ] || [ -z "$PAGE" ] || [ -z "$SPACE" ] || [ -z "$TOKEN" ]; then
	echo "Faltou site, e-mail, id da página, chave do espaço ou token. Nada foi conferido."
	unset TOKEN
	exit 2
fi

cd "$ROOT" || exit 1
CONFLUENCE_SITE="$SITE" \
	CONFLUENCE_EMAIL="$EMAIL" \
	CONFLUENCE_TOKEN="$TOKEN" \
	CONFLUENCE_PAGE="$PAGE" \
	CONFLUENCE_SPACE="$SPACE" \
	CONFLUENCE_SHORT="$SHORT" \
	go test -tags confluence_live -run TestLive -count=1 -v ./internal/knowledge/confluence/
STATUS=$?
unset TOKEN

echo
if [ "$STATUS" -eq 0 ]; then
	echo "Tudo ok: as respostas gravadas têm a forma do site real."
	echo "Anote o resultado na seção \"Achados da Tarefa 1\" do plano"
	echo "(docs/superpowers/plans/2026-12-01-conhecimento-fatia-1.md), trocando"
	echo "\"da documentação, não conferido ao vivo\" por \"conferido ao vivo\"."
else
	echo "Algum item veio diferente, ausente ou falhou (veja as linhas \"item\" acima)."
	echo "Para cada linha \"diferente\" ou \"ausente\":"
	echo "  1. ajuste o decodificador (internal/knowledge/confluence/client.go) e, se"
	echo "     mudar o caminho do campo, as listas *Paths de internal/knowledge/confluence/shape.go;"
	echo "  2. ajuste a resposta gravada em internal/knowledge/confluencetest/testdata/;"
	echo "  3. rode go test ./internal/knowledge/... -count=1 e este script de novo."
	echo "Status 401 é e-mail ou token errado; 404 é id da página ou chave do espaço errado."
fi
exit "$STATUS"
