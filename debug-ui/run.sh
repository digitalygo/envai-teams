#!/usr/bin/env bash
set -euo pipefail

# Configurazione: modifica qui se la porta dell'edge e' diversa.
PORT="${PORT:-3333}"
EDGE_URL="${EDGE_URL:-http://localhost:8111}"
OPEN_BROWSER="${OPEN_BROWSER:-1}"

cd "$(dirname "$0")"

if ! command -v node >/dev/null 2>&1; then
  echo "Errore: node non trovato. Serve Node.js installato e nel PATH." >&2
  exit 1
fi

URL="http://localhost:${PORT}"

echo "Debug ui:"
echo "  pagina: ${URL}"
echo "  edge:   ${EDGE_URL}"
echo
echo "Ctrl+C per fermare."

if [ "${OPEN_BROWSER}" = "1" ]; then
  (
    sleep 1
    if command -v open >/dev/null 2>&1; then
      open "${URL}"
    elif command -v xdg-open >/dev/null 2>&1; then
      xdg-open "${URL}" >/dev/null 2>&1
    fi
  ) &
fi

exec env \
  PORT="${PORT}" \
  EDGE_URL="${EDGE_URL}" \
  node server.mjs
