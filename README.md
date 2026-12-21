# Bowline

![Bowline banner](docs/banner.svg)

[![CI](https://github.com/Mujtaba2598/Bowline/actions/workflows/ci.yml/badge.svg)](https://github.com/Mujtaba2598/Bowline/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Website](https://img.shields.io/badge/website-live-6ea8fe)](https://bowline-ytitr9-preview.freebuff.site)

**Bowline** is an open-source, single-binary intelligent infrastructure orchestration platform written in Go. It schedules and runs real workloads (native processes or Docker containers), keeps them healthy through controller loops, explains every placement decision, forecasts resource pressure, diagnoses failures, and automates remediation **only through an explicit, auditable approval model**.

> A bowline is the knot that holds a line under load without slipping. This project aims for the same property in infrastructure: simple, dependable, and easy to untie when you need to.

- License: MIT
- Module: `github.com/Mujtaba2598/Bowline`
- Version: `0.1.0-dev` (first release)
- Stack: Go 1.27.5+ (standard library HTTP, pure-Go SQLite), React 18 + TypeScript + Vite + Tailwind dashboard

---

## What it does

| Area | Capability |
|---|---|
| **Orchestration** | Workloads with replicas, restart policies (`Always`, `OnFailure`, `Never`), resource requests/limits, node selectors, node affinity, anti-affinity, priority and scheduling strategy (`balanced`, `binpack`) |
| **Scheduling** | Capacity-aware placement with filtering (ready, schedulable, runtime, labels, resources, port/anti-affinity) and scoring; deterministic tie-breaks; `explain` and `simulate` for every decision |
| **Controllers** | Node lifecycle, Workload controller (replica reconciliation, rolling spec updates), Allocation controller (failure detection, restart backoff, `Never` handling), Cluster status aggregation, TTL expiry for approvals and logs |
| **Agent** | Pull-based node agent: registers with a join token, heartbeats desired state, runs workloads via the `process` or `docker` runtime, reports real `/proc` CPU/memory usage, runs HTTP health checks, ships logs with cursors, adopts running workloads after restart |
| **Intelligence** | Pure-Go forecasting (Holt double exponential smoothing), fragmentation analysis, multi-factor risk scores, deterministic failure diagnosis, incident timelines, scenario twin, explainable recommendations, anomaly detection, capacity simulation — **no external LLM** |
| **Autonomy** | Policy-governed remediation with approvals, maintenance windows, rate limits, action budgets, full execution history. Destructive or disruptive actions always require human approval by default |
| **Security** | Local users (scrypt password hashes), JWT sessions, RBAC (built-in `cluster-admin`, `operator`, `viewer` + custom roles/bindings), hashed node credentials, join tokens with rotation, AES-256-GCM secrets at rest (never returned via API), audit log, per-client rate limiting, optional TLS and agent mTLS |
| **Observability** | Prometheus `/metrics`, structured logs (`text`/`json`), redacted config/status, system diagnostics, live workload log stream, NDJSON watch stream, persisted metric history |
| **Dashboard** | 15-page React console: overview, clusters, nodes, workloads & detail, allocations, scheduling, intelligence workspace (7 tabs), recommendations, automation (policies, approvals, actions), events, live logs, access & audit, secrets, runtime, system |
| **CLI & SDK** | `bowlinectl` with table/JSON/YAML output, and a typed Go SDK (`pkg/sdk`) plus an agent client |
| **Storage** | Single SQLite database (pure-Go `modernc.org/sqlite`), optimistic concurrency (`resourceVersion`), revision counter, durable change log for watches, events, audit, logs and metric samples |

---

## Architecture at a glance

```
                    +--------------------------------------------+
   bowlinectl / SDK |            bowline-apiserver               |
   Dashboard  ----->|  REST API  +  RBAC  +  Audit  +  /metrics  |
                    |  NDJSON watch  +  Prometheus  +  Static UI |
                    +-----+----------------+---------------------+
                          |                |
                    +-----v-----+    +-----v------------------+
                    |  Storage  |    | Control loops          |
                    |  SQLite   |<-->| Scheduler              |
                    | objects,  |    | Controllers            |
                    | changes,  |    | Intelligence engine    |
                    | events,   |    | Automation engine      |
                    | audit,    |    +------------------------+
                    | logs,     |
                    | samples   |
                    +-----------+
                          ^
                          | HTTP (heartbeat / status / logs)
                    +-----+--------------------------------------+
                    |              bowline-agent  (one per node) |
                    |  runtime: process | docker                |
                    |  real processes / containers, /proc stats  |
                    |  health checks, log shipping, adoption     |
                    +--------------------------------------------+
```

Everything in the control plane is a single process (`bowline-apiserver`). There is no external queue, no external database, and no external AI service. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for details and data flows.

---

## Quick start

### 1. Build

Requirements: Go 1.27.5+, Node.js 20+ (tested with 24) and npm for the dashboard.

```bash
make build          # or: ./scripts/build.sh
# Binaries in ./bin:
#   bowline-apiserver, bowline-agent, bowlinectl
```

The dashboard is built separately (`cd web && npm ci && npm run build` → `web/dist`). `make build` does both when npm is available.

### 2. Start the control plane

```bash
./bin/bowline-apiserver \
  --data-dir ./.bowline \
  --listen :8080 \
  --admin-password 'choose-a-strong-password' \
  --web-dir ./web/dist
```

On first start with no `--admin-password`, a random password is generated and written to `<data-dir>/admin-password`, and a join token is generated in `<data-dir>/join-token`. The JWT signing key and the secrets encryption key are generated and persisted in `<data-dir>` (mode 0600).

### 3. Start an agent

```bash
./bin/bowline-agent \
  --server http://127.0.0.1:8080 \
  --token "$(cat .bowline/join-token)" \
  --name node-1 \
  --label zone=local \
  --runtimes process,docker
```

The agent registers, reports real CPU/memory capacity and runtimes, then heartbeats. `docker` is reported unavailable (with the reason) when no Docker daemon is reachable; the node still runs `process` workloads.

### 4. Use the CLI

```bash
export BOWLINE_SERVER=http://127.0.0.1:8080
./bin/bowlinectl login --username admin --password 'choose-a-strong-password'
./bin/bowlinectl get nodes
./bin/bowlinectl run web --runtime docker --image nginx:1.27 --replicas 2
./bin/bowlinectl run ticker --command "sh -c 'i=0; while true; do i=\$((i+1)); echo tick \$i; sleep 1; done'"
./bin/bowlinectl get workloads
./bin/bowlinectl describe workload ticker
./bin/bowlinectl logs ticker --follow
./bin/bowlinectl scale ticker 3
./bin/bowlinectl explain ticker
./bin/bowlinectl risk ticker
./bin/bowlinectl forecast
./bin/bowlinectl diagnose ticker-0
./bin/bowlinectl twin add-node --name sim-2 --cpu 4 --memory 8Gi
./bin/bowlinectl delete workload ticker
```

### 5. Open the dashboard

Browse to `http://localhost:8080` (served from `--web-dir`). Log in with the admin password. The dashboard uses the same REST API and an NDJSON watch stream for live updates.

---

## Configuration

### `bowline-apiserver`

| Flag | Env | Default | Description |
|---|---|---|---|
| `--data-dir` | `BOWLINE_DATA_DIR` | `./.bowline` | Database, keys, runtime state |
| `--listen` | `BOWLINE_LISTEN` | `:8080` | Listen address |
| `--tls-cert` / `--tls-key` | `BOWLINE_TLS_CERT` / `BOWLINE_TLS_KEY` | – | Enable HTTPS |
| `--client-ca` | `BOWLINE_CLIENT_CA` | – | Require agent client certificates signed by this CA |
| `--admin-password` | `BOWLINE_ADMIN_PASSWORD` | generated file | Initial admin password |
| `--token` | `BOWLINE_JOIN_TOKEN` | generated file | Agent join token |
| `--web-dir` | `BOWLINE_WEB_DIR` | – | Built dashboard directory |
| `--token-ttl` | – | `12h` | Session token lifetime |
| `--node-timeout` | – | `15s` | Silence before a node is marked `NotReady` |
| `--rate-limit` / `--rate-burst` | – | `200` / `400` | Per-client HTTP rate limit |
| `--disable-controllers` / `--disable-intelligence` / `--disable-automation` | – | `false` | Turn off a subsystem (for debugging) |
| `--log-level` | `BOWLINE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | – | `text` | `text` or `json` |

Environment variables `BOWLINE_JWT_SECRET` and `BOWLINE_ENCRYPTION_KEY` override the generated keys (useful for ephemeral containers with a persistent volume; see [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)).

### `bowline-agent`

| Flag | Default | Description |
|---|---|---|
| `--server` | `http://127.0.0.1:8080` | Control plane URL |
| `--token` | – | Join token |
| `--name` | hostname | Node name |
| `--cluster` | `local` | Cluster name |
| `--label k=v` | – | Node label (repeatable) |
| `--data-dir` | `./.bowline-agent` | Persisted agent state for adoption |
| `--runtimes` | `process,docker` | Enabled runtimes |
| `--cacert`, `--cert`, `--key`, `--insecure-skip-verify` | – | TLS options |
| `--heartbeat-interval` | `2s` | Heartbeat / desired-state poll period |

### `bowlinectl`

Global flags: `--server`, `--token`, `--username`, `--password`, `-o/--output table|json|yaml`, `--cacert`, `--insecure-skip-verify`, `--config` (default `~/.bowline/config.json`; env `BOWLINE_CONFIG`, `BOWLINE_SERVER`, `BOWLINE_TOKEN`).

---

## Security model (short version)

1. **Authentication** — local users with scrypt hashes; JWT session tokens (HS256, persisted signing key, revocation on logout/password change). Agents authenticate with a per-node credential issued at registration (only its hash is stored) and the join token.
2. **Authorization** — RBAC evaluated on every API route. Built-in roles: `cluster-admin`, `operator`, `viewer`. Custom roles and bindings are supported. Secrets and access management are admin-only.
3. **Secrets** — encrypted at rest with AES-256-GCM using a key stored outside the database (file or env). API responses never include plaintext or ciphertext; only key names are listed. *Secrets cannot yet be injected into workloads — see limitations.*
4. **Automation safety** — high-impact actions (`cordon-node`, `drain-node`, `restart-workload`, `scale-workload`, and `reschedule-allocation` when configured so) create an **Approval** object with observed signal, evidence, decision, rationale and expiry. Only an operator with `automation update` can approve or reject; the decision and result are audited. Default policy allows only `reschedule-allocation` automatically.
5. **Transport** — HTTPS with optional agent mTLS (`--client-ca`), per-client rate limiting, body size limits, constant-time comparisons for tokens, and a strict Content-Security-Policy on the dashboard.

Full threat model and reporting process: [docs/SECURITY.md](docs/SECURITY.md) and [SECURITY.md](SECURITY.md).

---

## Testing

```bash
# Go: formatting, vet, unit + integration tests, race detector
make test            # go test ./...
make test-race       # go test -race ./...

# Web
cd web && npm run typecheck && npm run lint && npm test && npm run build
```

Test coverage highlights:

- `pkg/runtime` — process runtime lifecycle, logs, kill, adoption; docker runtime error paths.
- `pkg/scheduler` — filter/score, balanced vs binpack, affinity/anti-affinity, insufficient capacity, determinism.
- `pkg/intelligence` — forecasting, percentiles, robust z-score, fragmentation, risk factors, diagnosis ranking.
- `internal/server` — real HTTP API + real in-process agent + real child processes: register → deploy → Running → logs → scale up/down → `SIGKILL` recovery → delete; `restartPolicy: Never` failure with exit code 7; node heartbeat loss → approval created → node cordoned only after approval; RBAC denials and audit; secret redaction; backup is a valid SQLite database; watch stream; persistence across a full server restart.
- `internal/intel` — forecasts, demand forecast, fragmentation, twin (no state mutation), recommendation idempotency.
- `internal/storage`, `internal/auth`, `internal/workqueue`, `pkg/validation`, `internal/cli`.
- `web` — formatters, primitives and login flow (vitest + Testing Library).

See [docs/BUILD_STATUS.md](docs/BUILD_STATUS.md) for the exact commands run and their results.

---

## Known limitations (honest list)

- **Docker runtime is implemented but not exercised against a real Docker daemon in the build environment used for this release.** Process runtime, agent, scheduler and controllers are verified end to end with real OS processes. Docker paths are covered only by unit tests that assert clear errors when no daemon is available.
- **Process runtime merges stdout and stderr** into one stream; such lines are stored with stream `combined`.
- **Secrets are consumable by workloads** as environment variables via `spec.secretEnv`; secret values are redacted in shipped and on-disk logs.
- **Single control-plane instance.** There is no leader election or HA replication; SQLite is the only datastore.
- **Federation across clusters is not implemented.** A cluster object exists and nodes are grouped by cluster name, but there is no multi-cluster control plane.
- **No self-service password change** for non-admin users (admins can reset passwords).
- **GPU capacity is discovered and reported but not enforced** by the scheduler.
- **Intelligence is statistical and heuristic**, deterministic and explainable, but not a substitute for domain monitoring; confidence values are approximations, not calibrated probabilities.
- **Dashboard** passed typecheck, lint, unit tests and production build; it was not visually reviewed page by page in a real browser during the automated release run.
- The repository has been pushed to GitHub (branch `main`).

---

## Documentation

| Document | Contents |
|---|---|
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Components, data model, control loops, scheduling, agent, intelligence, automation, security |
| [docs/API.md](docs/API.md) | REST API reference, resource shapes, watch/log streams, errors |
| [docs/SECURITY.md](docs/SECURITY.md) | Threat model, authn/z, secrets, hardening, disclosure |
| [docs/INNOVATIONS.md](docs/INNOVATIONS.md) | The eight design ideas that distinguish Bowline |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Direction after 0.1 |
| [docs/BUILD_STATUS.md](docs/BUILD_STATUS.md) | Release evidence, test results, known gaps |
| [docs/INSTALL.md](docs/INSTALL.md) | Install options |
| [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) | Local development workflow |
| [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) | systemd, Docker, reverse proxy, backups |
| [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) | Common failure modes |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to contribute |

---

## Repository layout

```
api/v1/                 Shared types, constants, defaults helpers
cmd/bowline-apiserver/  Control-plane entrypoint
cmd/bowline-agent/      Node agent entrypoint
cmd/bowlinectl/         CLI entrypoint
internal/agent/         Agent: registration, heartbeat, runtimes, metrics, logs
internal/auth/          Password hashing, JWT, node credentials, RBAC evaluation
internal/automation/    Policy-driven remediation engine and approval flow
internal/controllers/   Node, Workload, Allocation, Cluster, TTL controllers
internal/eventbus/      Change-stream hub for watches
internal/intel/         Intelligence engine, twin, incidents, recommendations
internal/scheduler/     Scheduler filter/score/explain/simulate
internal/server/        HTTP API, middleware, handlers, static UI serving
internal/storage/       SQLite store, object accessors, samples, logs, audit
internal/telemetry/     Prometheus metrics
internal/workqueue/     Rate-limited work queue for controllers
pkg/intelligence/       Pure algorithms: forecast, stats, risk, diagnosis, fragmentation
pkg/runtime/            Runtime abstraction: process, docker
pkg/scheduler/          Pure scheduling types and scoring
pkg/sdk/                 Go client (user + agent)
pkg/validation/         Manifest validation and defaulting
web/                    React + TypeScript dashboard
docs/, examples/, scripts/, deploy/, .github/
```

## License

MIT — see [LICENSE](LICENSE).
