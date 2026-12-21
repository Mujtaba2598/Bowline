#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

./scripts/build.sh
export PATH="$ROOT/bin:$PATH"

PORT="${PORT:-18080}"
DATA="${DATA:-/tmp/bowline-e2e}"
rm -rf "$DATA"
mkdir -p "$DATA/data" "$DATA/agent"

URL="http://127.0.0.1:${PORT}"
bowline-apiserver --data-dir "$DATA/data" --listen "127.0.0.1:${PORT}" --admin-password testpass123 --log-level warn > "$DATA/server.log" 2>&1 &
SPID=$!
echo "$SPID" > "$DATA/server.pid"

for i in $(seq 1 50); do
  curl -fsS "$URL/healthz" >/dev/null 2>&1 && break
  sleep 0.2
done

JOIN="$(cat "$DATA/data/join-token")"
bowline-agent --server "$URL" --token "$JOIN" --name node-e2e --data-dir "$DATA/agent" --runtimes process > "$DATA/agent.log" 2>&1 &
APID=$!
echo "$APID" > "$DATA/agent.pid"

for i in $(seq 1 50); do
  bowlinectl --server "$URL" get nodes 2>/dev/null | grep -q node-e2e && break
  sleep 0.2
done

export BOWLINE_SERVER="$URL"
bowlinectl --server "$URL" login --username admin --password testpass123 >/dev/null
bowlinectl --server "$URL" get nodes
bowlinectl --server "$URL" run ticker --command "sh -c 'echo boot; i=0; while true; do i=\$((i+1)); echo tick \$i; sleep 0.3; done'" --replicas 2
for i in $(seq 1 40); do
  [ "$(bowlinectl --server "$URL" -o json get workloads 2>/dev/null | python3 -c 'import sys,json; d=json.load(sys.stdin); print(sum(1 for x in d.get("items",[]) if x["metadata"]["name"]=="ticker" and x["status"].get("readyReplicas")==2))')" = "1" ] && break
  sleep 0.5
done
bowlinectl --server "$URL" get workloads
bowlinectl --server "$URL" scale ticker 3
bowlinectl --server "$URL" delete workload ticker
bowlinectl --server "$URL" health
bowlinectl --server "$URL" diagnostics >/dev/null
echo "E2E OK"

kill "$APID" "$SPID" 2>/dev/null || true
wait 2>/dev/null || true
