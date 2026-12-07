#!/usr/bin/env bash
# Ambiente de desenvolvimento local sem precisar rodar `make update`:
# - Sobe o nobred em DEV_ADDR (padrão 127.0.0.1:7422, sem derrubar o serviço em :7420)
#   e recompila/reinicia automaticamente quando qualquer arquivo .go muda.
# - Sobe o Vite em http://127.0.0.1:5173 com HMR instantâneo e proxy de /api (HTTP + WS)
#   para o nobred de dev.
#
# Uso:
#   make dev                 # usa o banco real em DEV_ADDR (127.0.0.1:7422)
#   make dev-demo            # usa o banco de demonstração (--seed-demo)
#   DEV_ADDR=127.0.0.1:7425 make dev

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

DEV_ADDR="${DEV_ADDR:-127.0.0.1:7422}"
BIN_TMP="$(mktemp -t nobred-dev.XXXXXX)"
EXTRA_ARGS=("$@")

DAEMON_PID=""
VITE_PID=""

cleanup() {
  trap - INT TERM EXIT
  echo
  echo "[dev] Encerrando..."
  [[ -n "$VITE_PID" ]] && kill "$VITE_PID" 2>/dev/null || true
  [[ -n "$DAEMON_PID" ]] && kill "$DAEMON_PID" 2>/dev/null || true
  rm -f "$BIN_TMP"
  wait 2>/dev/null || true
}
trap cleanup INT TERM EXIT

go_signature() {
  find cmd internal go.mod go.sum -type f \( -name '*.go' -o -name 'go.mod' -o -name 'go.sum' \) \
    -printf '%T@ %p\n' 2>/dev/null | sort | sha256sum | awk '{print $1}'
}

start_daemon() {
  if [[ -n "$DAEMON_PID" ]]; then
    kill "$DAEMON_PID" 2>/dev/null || true
    wait "$DAEMON_PID" 2>/dev/null || true
    DAEMON_PID=""
  fi
  echo "[dev] Compilando nobred..."
  if go build -o "$BIN_TMP" ./cmd/nobred; then
    echo "[dev] Subindo nobred em http://${DEV_ADDR}"
    NOBRE_ADDR="$DEV_ADDR" "$BIN_TMP" "${EXTRA_ARGS[@]}" &
    DAEMON_PID=$!
  else
    echo "[dev] Erro de compilação Go — aguardando próxima edição..."
  fi
}

echo "[dev] Interface (HMR): http://127.0.0.1:5173"
echo "[dev] API dev:         http://${DEV_ADDR}"
echo "[dev] Ctrl+C para encerrar ambos."
echo

start_daemon
LAST_SIG="$(go_signature)"

API_TARGET="http://${DEV_ADDR}" pnpm -C web dev &
VITE_PID=$!

while kill -0 "$VITE_PID" 2>/dev/null; do
  sleep 1
  CUR_SIG="$(go_signature)"
  if [[ "$CUR_SIG" != "$LAST_SIG" ]]; then
    LAST_SIG="$CUR_SIG"
    echo "[dev] Alteração em arquivos Go detectada — recarregando nobred..."
    start_daemon
  fi
done
