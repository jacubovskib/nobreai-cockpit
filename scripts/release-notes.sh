#!/bin/sh
# Imprime as notas de uma versão do CHANGELOG.md: o corpo da seção
# "## <versão> — <data>" até a próxima seção "## ". Com "unreleased", imprime
# a seção "## Ainda não lançado". Sai com 1 se a seção não existe ou está vazia.
# Uso: sh scripts/release-notes.sh v0.2.0 [CHANGELOG.md]
set -eu

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
	echo "uso: $0 <versão|unreleased> [CHANGELOG.md]" >&2
	exit 2
fi

versao=$1
arquivo=${2:-$(dirname "$0")/../CHANGELOG.md}

if [ ! -f "$arquivo" ]; then
	echo "release-notes: $arquivo não existe" >&2
	exit 1
fi

case "$versao" in
unreleased) titulo="Ainda não lançado" ;;
*) titulo=$versao ;;
esac

# Acha "## <titulo>" seguido de fim de linha, espaço ou travessão, e imprime
# até o próximo "## ", sem as linhas em branco do começo e do fim.
notas=$(awk -v t="$titulo" '
	/^## / {
		if (dentro) exit
		resto = substr($0, 4)
		if (substr(resto, 1, length(t)) == t) {
			depois = substr(resto, length(t) + 1, 1)
			if (depois == "" || depois == " ") { dentro = 1; next }
		}
	}
	dentro { print }
' "$arquivo" | sed -e '/./,$!d' | awk '
	/^[[:space:]]*$/ { brancas = brancas "\n"; next }
	{ printf "%s%s\n", brancas, $0; brancas = "" }
')

if [ -z "$notas" ]; then
	echo "release-notes: seção \"$titulo\" não encontrada ou vazia em $arquivo" >&2
	exit 1
fi

printf '%s\n' "$notas"
