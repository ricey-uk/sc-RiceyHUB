#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BIN="$REPO_DIR/sc-riceyhub"
URL="${SC_RICEYHUB_URL:-http://127.0.0.1:8080}"
STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/sc-riceyhub"
LOG_FILE="$STATE_DIR/hub.log"

OPEN_ONLY=0
ARGS=()
for arg in "$@"; do
  if [[ "$arg" == "--open-only" ]]; then
    OPEN_ONLY=1
  else
    ARGS+=("$arg")
  fi
done

open_ui() {
  if command -v xdg-open >/dev/null 2>&1; then
    nohup xdg-open "$URL" >/dev/null 2>&1 &
  fi
}

is_running() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 0.5 "$URL/api/deck/state" >/dev/null 2>&1
    return $?
  fi
  return 1
}

if [[ "$OPEN_ONLY" -eq 1 ]]; then
  open_ui
  exit 0
fi

cd "$REPO_DIR"

if [[ ! -x "$BIN" ]]; then
  go build -ldflags="-s -w" -o "$BIN" .
fi

if is_running; then
  open_ui
  exit 0
fi

mkdir -p "$STATE_DIR"
nohup "$BIN" "${ARGS[@]}" >"$LOG_FILE" 2>&1 &

# Wait briefly for the HTTP server before opening the browser.
for _ in $(seq 1 20); do
  if is_running; then
    break
  fi
  sleep 0.15
done

open_ui
