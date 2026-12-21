#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

DEV="${DEV_DIR:-$ROOT/.dev}"
mkdir -p "$DEV/data" "$DEV/agent"
SERVER_PORT="${SERVER_PORT:-8080}"
SERVER_URL="http://127.0.0.1:${SERVER_PORT}"

# build binaries if needed
[ -x bin/bowline-apiserver ] || ./scripts/build.sh
export PATH="$ROOT/bin:$PATH"

ADMIN_PW="$(cat "$DEV/data/admin-password" 2>/dev/null || true)"
JOIN_TOKEN="$(cat "$DEV/data/join-token" 2>/dev/null || true)"

echo "=> starting apiserver on :${SERVER_PORT}"
bowline-apiserver --data-dir "$DEV/data" --listen ":${SERVER_PORT}" --web-dir "$ROOT/web/dist" --log-level info > "$DEV/server.log" 2>&1 &
SERVER_PID=$!
echo "$SERVER_PID" > "$DEV/server.pid"

# wait for health
for i in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:${SERVER_PORT}/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.2
done

ADMIN_PW="$(cat "$DEV/data/admin-password")"
JOIN_TOKEN="$(cat "$DEV/data/join-token")"

echo "=> starting agent node-dev"
bowline-agent --server "$SERVER_URL" --token "$JOIN_TOKEN" --name node-dev --data-dir "$DEV/agent" --runtimes process > "$DEV/agent.log" 2>&1 &
AGENT_PID=$!
echo "$AGENT_PID" > "$DEV/agent.pid"

echo
echo "Server:  $SERVER_URL"
echo "Admin:   admin / $ADMIN_PW"
echo "CLI:     BOWLINE_CONFIG=$DEV/cli.json bowlinectl --server $SERVER_URL login --username admin --password '$ADMIN_PW'"
echo
echo "Logs:    $DEV/server.log  $DEV/agent.log"
echo "Stop:    kill \$(cat $DEV/server.pid $DEV/agent.pid)"

cleanup() {
  echo "=> stopping"
  kill "$(cat "$DEV/agent.pid")" 2>/dev/null || true
  kill "$(cat "$DEV/server.pid")" 2>/dev/null || true
}
trap cleanup EXIT INT TERM
wait
