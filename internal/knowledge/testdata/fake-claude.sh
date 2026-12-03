#!/bin/sh
# Claude Code de mentira para os testes da pergunta: nunca chama modelo
# nenhum. Lê o prompt do -p e responde como o --output-format json.
#
# FAKE_CLAUDE_MODE:
#   ok (padrão)  responde "ok" citando como [1] o primeiro bloco [bN] do prompt
#   sleep        fica parado (com um filho em segundo plano) até ser morto
#   big          escreve 2 MB que não são JSON
#   out          imprime o arquivo FAKE_CLAUDE_OUT
# FAKE_CLAUDE_PIDFILE: onde gravar o próprio pid (o pgid, com Setpgid).
if [ -n "$FAKE_CLAUDE_PIDFILE" ]; then
	echo $$ > "$FAKE_CLAUDE_PIDFILE"
fi
prompt=""
while [ $# -gt 0 ]; do
	case "$1" in
	-p)
		prompt="$2"
		shift 2
		;;
	*) shift ;;
	esac
done
case "${FAKE_CLAUDE_MODE:-ok}" in
sleep)
	sleep 30 &
	sleep 30
	wait
	;;
big)
	head -c 2097152 /dev/zero | tr '\0' x
	;;
out)
	cat "$FAKE_CLAUDE_OUT"
	;;
*)
	id=$(printf '%s\n' "$prompt" | grep -o '^\[b[0-9]*\]' | head -n 1 | tr -d '[]')
	printf '{"type":"result","subtype":"success","is_error":false,"modelUsage":{"modelo":{"inputTokens":1000,"outputTokens":234}},"structured_output":{"situacao":"ok","resposta":"Resposta de teste [1].","citacoes":[{"n":1,"bloco":"%s"}]}}\n' "$id"
	;;
esac
