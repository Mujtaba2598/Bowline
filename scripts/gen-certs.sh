#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/deploy/certs"
mkdir -p "$OUT"

cat > "$OUT/openssl.cnf" <<'CNF'
[req]
distinguished_name = req_dn
req_extensions = v3_req
prompt = no
[req_dn]
CN = bowline
[v3_req]
keyUsage = keyEncipherment, dataEncipherment
extendedKeyUsage = serverAuth, clientAuth
subjectAltName = @alt_names
[alt_names]
DNS.1 = localhost
DNS.2 = bowline
IP.1 = 127.0.0.1
CNF

openssl genrsa -out "$OUT/ca.key" 4096
openssl req -x509 -new -nodes -key "$OUT/ca.key" -sha256 -days 3650 -out "$OUT/ca.crt" -subj "/CN=Bowline CA"

openssl genrsa -out "$OUT/server.key" 2048
openssl req -new -key "$OUT/server.key" -out "$OUT/server.csr" -config "$OUT/openssl.cnf"
openssl x509 -req -in "$OUT/server.csr" -CA "$OUT/ca.crt" -CAkey "$OUT/ca.key" -CAcreateserial -out "$OUT/server.crt" -days 825 -sha256 -extensions v3_req -extfile "$OUT/openssl.cnf"

openssl genrsa -out "$OUT/agent.key" 2048
openssl req -new -key "$OUT/agent.key" -out "$OUT/agent.csr" -subj "/CN=bowline-agent"
openssl x509 -req -in "$OUT/agent.csr" -CA "$OUT/ca.crt" -CAkey "$OUT/ca.key" -CAcreateserial -out "$OUT/agent.crt" -days 825 -sha256

rm -f "$OUT"/*.csr "$OUT"/*.srl "$OUT/openssl.cnf"
echo "certificates written to $OUT"
