#!/usr/bin/env bash
# Testa o scripts/release-notes.sh com um CHANGELOG de exemplo e confere que o
# CHANGELOG.md de verdade tem a seção "Ainda não lançado".
# Uso: bash scripts/test-release-notes.sh

ROOT=$(cd "$(dirname "$0")/.." && pwd)
NOTES="$ROOT/scripts/release-notes.sh"
BASE=$(mktemp -d)
trap 'rm -rf "$BASE"' EXIT

N=0
FALHAS=0

confere() { # nome, esperado, obtido
	N=$((N + 1))
	if [ "$2" = "$3" ]; then
		echo "ok   $1"
	else
		FALHAS=$((FALHAS + 1))
		echo "FALHA $1"
		echo "  esperado: $(printf '%s' "$2" | head -c 300)"
		echo "  obtido:   $(printf '%s' "$3" | head -c 300)"
	fi
}

cat >"$BASE/CHANGELOG.md" <<'EOF'
# Notas de versão

Texto de introdução com ## no meio da linha.

## Ainda não lançado

### Novidades

- Coisa nova. (NAC-9)

## v0.2.0-rc1 — 2026-11-30

- Só no candidato.

## v0.2.0 — 2026-12-01


### Novidades

- Item um. (NAC-1)

- Item dois,
  em duas linhas. (NAC-2)


## v0.1.0 — 2026-11-25

- Primeira.

## v0.0.9 — 2026-11-01

EOF

saida=$(sh "$NOTES" v0.2.0 "$BASE/CHANGELOG.md")
esperado='### Novidades

- Item um. (NAC-1)

- Item dois,
  em duas linhas. (NAC-2)'
confere "seção da versão sem brancas nas pontas e sem a do candidato" "$esperado" "$saida"

saida=$(sh "$NOTES" v0.2.0-rc1 "$BASE/CHANGELOG.md")
confere "prerelease tem a própria seção" "- Só no candidato." "$saida"

saida=$(sh "$NOTES" v0.1.0 "$BASE/CHANGELOG.md")
confere "seção do meio para na próxima" "- Primeira." "$saida"

saida=$(sh "$NOTES" unreleased "$BASE/CHANGELOG.md")
confere "unreleased lê Ainda não lançado" "### Novidades

- Coisa nova. (NAC-9)" "$saida"

sh "$NOTES" v0.2 "$BASE/CHANGELOG.md" >/dev/null 2>&1
confere "prefixo de versão não casa com outra" "1" "$?"

sh "$NOTES" v0.0.9 "$BASE/CHANGELOG.md" >/dev/null 2>&1
confere "seção vazia sai com 1" "1" "$?"

sh "$NOTES" v3.0.0 "$BASE/CHANGELOG.md" >/dev/null 2>&1
confere "versão ausente sai com 1" "1" "$?"

sh "$NOTES" v0.2.0 "$BASE/nao-existe.md" >/dev/null 2>&1
confere "arquivo ausente sai com 1" "1" "$?"

sh "$NOTES" >/dev/null 2>&1
confere "sem argumento sai com 2" "2" "$?"

grep -q '^## Ainda não lançado$' "$ROOT/CHANGELOG.md"
confere "CHANGELOG.md tem a seção Ainda não lançado" "0" "$?"

echo "$((N - FALHAS))/$N casos passaram"
[ "$FALHAS" -eq 0 ]
