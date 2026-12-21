# Deploying Bowline

## Topology

- **One control plane** (`bowline-apiserver`) per Bowline installation. It owns the SQLite database and serves the API, dashboard, metrics and agent endpoints.
- **One agent per node** (`bowline-agent`) that should run workloads. Agents connect outbound to the control plane over HTTP(S) and never listen on a port.
- A reverse proxy (nginx, Caddy, Traefik) is recommended for TLS termination and access control.

## Data directory

The control plane's `--data-dir` contains:

| File | Purpose |
|---|---|
| `bowline.db` (+ `-wal`, `-shm`) | All state, events, audit, logs, samples |
| `jwt.key` | Session signing key (unless `BOWLINE_JWT_SECRET`) |
| `encryption.key` | Secrets encryption key (unless `BOWLINE_ENCRYPTION_KEY`) |
| `join-token` | Generated join token (unless `--token`/`BOWLINE_JOIN_TOKEN`) |
| `admin-password` | Generated initial admin password |

Set ownership to the service user and mode `0700`. Back up the database frequently and keep the encryption key separately if restored databases must decrypt existing secrets.

## systemd

Unit files are in `deploy/systemd/`. Example:

```ini
# /etc/systemd/system/bowline-apiserver.service
[Unit]
Description=Bowline control plane
After=network-online.target
Wants=network-online.target

[Service]
User=bowline
Group=bowline
ExecStart=/usr/local/bin/bowline-apiserver \
  --data-dir /var/lib/bowline \
  --listen 127.0.0.1:8080 \
  --web-dir /usr/share/bowline/web \
  --log-format json
Restart=on-failure
RestartSec=2
StateDirectory=bowline
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/bowline

[Install]
WantedBy=multi-user.target
```

```ini
# /etc/systemd/system/bowline-agent.service
[Unit]
Description=Bowline node agent
After=network-online.target bowline-apiserver.service
Wants=network-online.target

[Service]
User=root
EnvironmentFile=/etc/bowline/agent.env
ExecStart=/usr/local/bin/bowline-agent \
  --server https://bowline.example.internal:8443 \
  --token ${BOWLINE_JOIN_TOKEN} \
  --name %H \
  --data-dir /var/lib/bowline-agent \
  --runtimes process
Restart=always
RestartSec=2
StateDirectory=bowline-agent

[Install]
WantedBy=multi-user.target
```

The agent needs privileges to run the workloads you assign to it (root for system processes or access to `/var/run/docker.sock` for Docker). A `User=bowline` agent without Docker access can still run `process` workloads as that user.

```bash
systemctl daemon-reload
systemctl enable --now bowline-apiserver bowline-agent
```

## TLS and agent mTLS

Generate a local CA and certificates:

```bash
./scripts/gen-certs.sh    # writes deploy/certs/{ca.crt,server.crt,server.key,agent.crt,agent.key}
```

- Server: `--tls-cert deploy/certs/server.crt --tls-key deploy/certs/server.key` serves HTTPS on `--listen`.
- Agent (server verification only): `--server https://host:8443 --cacert deploy/certs/ca.crt`.
- Agent mTLS: add `--client-ca deploy/certs/ca.crt` to the server and `--cert deploy/certs/agent.crt --key deploy/certs/agent.key --cacert deploy/certs/ca.crt` to each agent. With mTLS enabled, agent routes require a valid client certificate **and** a valid node credential and node name header.

Certificates must be valid for the hostname agents use (SAN DNS/IP). `--insecure-skip-verify` exists for testing only.

## Reverse proxy (nginx)

```nginx
server {
    listen 443 ssl;
    server_name bowline.example.com;
    ssl_certificate     /etc/ssl/bowline/fullchain.pem;
    ssl_certificate_key /etc/ssl/bowline/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;          # required for watch and log streams
        proxy_read_timeout 1h;
    }
}
```

Disable proxy buffering on `/api/v1/watch` and `/api/v1/logs/stream` so NDJSON events arrive immediately. Restrict `/metrics` and `/api/v1/system/backup` at the proxy if only internal monitoring should reach them.

## Docker

`deploy/Dockerfile` builds the dashboard and Go binaries in one multi-stage image and runs `bowline-apiserver` as a non-root user with `/data` as the data directory:

```bash
docker build -f deploy/Dockerfile -t bowline:0.1.0 .
docker run -d --name bowline -p 8080:8080 -v bowline-data:/data bowline:0.1.0
```

`deploy/docker-compose.yml` runs the control plane with a named volume and health check. Run agents on the host or as separate containers with the Docker socket mounted and `--server http://bowline:8080` on a shared network.

## Configuration via environment

| Variable | Used by | Notes |
|---|---|---|
| `BOWLINE_DATA_DIR`, `BOWLINE_LISTEN`, `BOWLINE_WEB_DIR` | server | See README |
| `BOWLINE_ADMIN_PASSWORD`, `BOWLINE_JOIN_TOKEN` | server | Initial values; join token rotation is stored in the database |
| `BOWLINE_JWT_SECRET`, `BOWLINE_ENCRYPTION_KEY` | server | Base64/32-byte values from a secret manager for ephemeral containers with a persistent volume |
| `BOWLINE_TLS_CERT`, `BOWLINE_TLS_KEY`, `BOWLINE_CLIENT_CA` | server | TLS paths |
| `BOWLINE_SERVER`, `BOWLINE_TOKEN`, `BOWLINE_CONFIG` | CLI | Connection defaults |

## Backups and restore

- **Online backup:** `bowlinectl backup -f bowline-backup.db` or `GET /api/v1/system/backup` (admin only). Uses SQLite `VACUUM INTO` for a consistent snapshot while running.
- **Restore:** stop the server, replace `bowline.db` with the backup (remove `-wal`/`-shm`), keep the same `jwt.key`/`encryption.key` (or env values) if you need sessions and secrets to remain valid, start the server.
- Test a restore into a separate data directory before relying on it.

## Upgrades

1. Back up the database.
2. Stop the agent(s) or leave them running (they re-register/heartbeat automatically after a short server outage).
3. Replace binaries and `web/` files, restart the server. Controllers resync from storage; watch clients reconnect and resync.
4. Restart agents one at a time: they adopt running workloads from their state files.

## Sizing

The control plane is light: 1 vCPU and 256–512 MiB RAM is enough for dozens of nodes and hundreds of allocations in 0.1. SQLite and the log/sample retention bounds dominate disk use; monitor the database size in the System page.

## High availability

Not available in 0.1. Run a single control plane, keep the data directory on reliable storage, monitor `/healthz` and `/readyz`, and use the backup endpoint for disaster recovery. See [ROADMAP.md](ROADMAP.md).
