# Bowline Architecture

This document describes how Bowline is put together, what each control loop guarantees, and where the boundaries are.

## 1. Design goals

1. **One control-plane binary.** `bowline-apiserver` embeds the API, scheduler, controllers, intelligence engine and automation engine. No external message broker, database server or AI provider is required.
2. **Real operations only.** A workload is a real OS process or a real Docker container. Status comes from observed facts reported by the agent, never fabricated.
3. **Every decision is explainable.** Scheduling, risk, forecasting, diagnosis and automation all carry structured evidence, rationale and uncertainty. The same code paths power the API, the CLI and the dashboard.
4. **Autonomy is bounded by consent.** The automation engine can only take actions allowed by policy. Disruptive actions create approval requests by default and never override an operator's explicit state (cordon, drain, scale, delete).
5. **Crash-safe by construction.** All state is in SQLite with WAL; the agent persists its running allocations so a restart adopts live workloads; the control plane recovers controllers from stored state, not memory.
6. **Small, auditable dependency surface.** Go standard library, pure-Go SQLite, Prometheus client, cobra, yaml. Frontend: React, TanStack Query, Tailwind.

## 2. Components

```
                       +-----------------------------------------------+
HTTP  ---------------> |  internal/server                              |
                       |   middleware: authn, RBAC, audit, rate limit |
                       |   handlers: workloads, nodes, allocations,    |
                       |     clusters, scheduler, intel, automation,   |
                       |     events, logs, metrics, access, secrets,   |
                       |     system, watch, agent                      |
                       +------+---------------------+------------------+
                              |                     |
            +-----------------v------+    +---------v-------------------+
            | internal/storage       |    | Subsystems                  |
            |  SQLite (WAL)          |    |  internal/scheduler         |
            |  objects + changes     |<-->|  internal/controllers       |
            |  events, audit, logs,  |    |  internal/intel             |
            |  samples, credentials  |    |  internal/automation        |
            +------------------------+    +---------+-------------------+
                                                    |
                                          internal/eventbus (watch fan-out)
```

### `api/v1`
Resource types serialized as JSON and stored in the `objects` table: `Cluster`, `Node`, `Workload`, `Allocation`, `Event`, `Recommendation`, `SchedulerDecision`, `AutomationPolicy`, `Approval`, `AutomationAction`, `AutomationHealth`, `AuditLog`, `User`, `Role`, `RoleBinding`, `Secret`. Constants define phases, actions, scheduling strategies and defaults.

### `internal/storage`
A thin, typed layer over SQLite:

- `objects(kind, namespace, name, uid, resource_version, generation, labels, spec_json, status_json, created_at, updated_at, deleted_at)` — generic resource store with optimistic concurrency (`resourceVersion`) and soft deletes for cascading cleanup.
- `revisions` — a monotonic global revision; every committed write increments it.
- `changes(revision, kind, namespace, name, type, resource_version, at)` — durable change log. Watch streams replay from a revision and then follow live changes.
- `events` — Kubernetes-style events with `reason`, `message`, `involvedObject`, `count`, `first/lastTimestamp`.
- `audit_logs` — every mutating request and every denied request, with actor, verb, resource, status code, source IP.
- `logs` — shipped workload log lines with retention limit (`maxLogLines`).
- `samples` — node and allocation metric samples used by the dashboard charts and intelligence engine.
- `node_credentials` — hashed per-node agent credentials.
- `meta` — persisted signing key, encryption salt/key check, admin password hash, schema version.

Accessors (`storage.Workloads`, `storage.Nodes`, `storage.Allocations`, …) provide typed CRUD; updates use compare-and-swap on `resourceVersion` and return `ErrConflict` to trigger controller requeue.

### `internal/auth`
- Passwords: scrypt with per-password salt; constant-time comparison.
- Sessions: JWT (HS256) signed with a key generated on first start and stored in `meta`; tokens carry user, role and expiry; logout revokes by token ID in memory + `tokens_valid_after` on the user record so a password reset invalidates old tokens.
- Agents: `POST /api/v1/agents/register` validates the join token (constant-time, stored hashed in `meta`), issues a random node credential whose SHA-256 hash is stored; subsequent agent calls use `X-Bowline-Node` + bearer credential, verified on every request.
- RBAC: `Role` and `RoleBinding` objects; built-in roles are created on bootstrap and protected from deletion. Evaluation is `(resource, verb)` against bound rules; `cluster-admin` has `*`. Results are cached per request in the middleware.

### `internal/scheduler`
Pure filter + score logic in `pkg/scheduler` wrapped by `internal/scheduler`:

1. **Filter** — node Ready, not unschedulable/cordoned, runtime available, cluster match, node selector, required node affinity, tainted-style exclusions from anti-affinity (same workload not already on the node when required), sufficient allocatable CPU/memory (minus already-reserved requests of active allocations), port conflicts for HTTP health-check ports, required pod anti-affinity.
2. **Score** — `balanced`: prefer lower utilization after placement (both CPU and memory), then fewer allocations, then node name for determinism. `binpack`: prefer higher utilization but still fitting, then node name.
3. **Reserve** — placement creates an `Allocation` object (not the workload) with resources, command/image, env, health check; the workload controller creates/finalizes allocations based on replica count and generation.
4. **Explain / simulate** — `GET /api/v1/scheduler/explain` replays the decision for a workload or allocation, returning candidates with per-node scores and the reason; `POST /api/v1/scheduler/simulate` runs a dry placement for a hypothetical replica count and optional excluded nodes without writing anything.

Decisions are recorded as `SchedulerDecision` objects for audit and UI display.

### `internal/controllers`
Each controller is a reconciler driven by a rate-limited work queue and periodic resync:

| Controller | Responsibility |
|---|---|
| **Node** | Marks nodes `NotReady` after `--node-timeout` silence, restores `Ready` on heartbeat, records events, updates heartbeat age metric |
| **Workload** | Ensures the number of active allocations equals `spec.replicas`, creates new allocations via the scheduler when slots are missing, deletes surplus allocations deterministically (highest replica index first), rolls allocations when the spec generation changes, derives workload phase (`Pending`, `Running`, `Degraded`, `Failed`, `Stopped`) from allocation observations |
| **Allocation** | Drives allocation phase from agent-reported state (`Pending` → `Starting` → `Running` / `Failed` / `Succeeded`), applies restart policy: `Always` restarts on any exit, `OnFailure` only non-zero exit, `Never` marks it `Failed`; uses exponential backoff (capped) between attempts; records events (`AllocationFailed`, `AllocationRestarting`, `AllocationStarted`, `Scheduled`, …); handles deletion by telling the agent via desired state |
| **Cluster** | Aggregates node counts, capacity, scheduled resources, workload and allocation counts, health |
| **TTL** | Expires stale pending approvals, trims logs to `maxLogLines`, prunes old events/samples/audit by retention |

Controllers are idempotent: every reconcile reads current state and converges. A controller error requeues with backoff; nothing is kept only in memory.

### `internal/agent`
- **Register** — sends node name, cluster, labels, capacity (CPU from `/proc/cpuinfo` or cgroup quota, memory from `/proc/meminfo`, GPU count via `nvidia-smi` when present), runtimes probed by actually checking availability (Docker: ping the daemon socket/CLI; Process: `sh` executable present). Saves node credential to `<dataDir>/credential.json`.
- **Heartbeat loop** — every `--heartbeat-interval`, sends status (observed allocations with PID, exit code, health) and receives desired allocations plus remove list. Missing node → re-register.
- **Reconcile desired** — for each desired allocation not running locally, start it through the runtime (or adopt from persisted state); for allocations no longer desired, stop them and delete state.
- **State persistence** — before starting, writes `<dataDir>/state/<namespace>/<allocation>.json` with PID and start time; on boot, reads them, verifies the PID is still alive and matches the allocation, and adopts it. Graceful shutdown (`SIGTERM`) leaves workloads running so a restarted agent adopts them within one heartbeat.
- **Runtimes** (`pkg/runtime`):
  - `process`: `exec.Command` with env, working directory, combined output appended to a per-allocation log file, PID tracking, `SIGTERM` then `SIGKILL` on stop, liveness by PID existence (and health check). Log lines are stream `combined`.
  - `docker`: `docker run -d` with labels, env, resource limits where supported, log read via `docker logs --since`, stop via `docker stop`/`rm`, inspect for state/exit code, health via workload HTTP check. When the daemon is unreachable, `Probe` reports `available:false` with the real error.
- **Usage sampling** — CPU from `/proc/<pid>/stat` deltas and memory from `/proc/<pid>/status` (VmRSS) for allocations; node usage from `/proc/stat` and `/proc/meminfo`. Samples are sent in heartbeats and stored by the server.
- **Health checks** — `process` (liveness) or `http` (GET `http://127.0.0.1:<port><path>` expecting 2xx/3xx with timeout); consecutive failures reach `failureThreshold` and the agent reports the allocation failed with reason `HealthCheckFailed`.
- **Logs** — tails each allocation's log file from a saved byte cursor, ships batches to the control plane; control plane acknowledges and stores up to retention. A gone allocation returns a terminal error and the cursor is dropped.

### `internal/intel` and `pkg/intelligence`
All deterministic, no network calls.

- **Algorithms (`pkg/intelligence`)**: Holt's linear trend with damping and prediction intervals, p95 via nearest-rank percentile, median/MAD robust z-score, utilization and fragmentation analysis (stranded CPU/memory, dominant resource), weighted risk factor model, rule-based diagnosis ranked by confidence, capacity bin-packing simulation.
- **Engine (`internal/intel`)**: every 5 seconds (configurable) recomputes:
  - node forecasts and saturation risk (predicted CPU/memory at horizons, time-to-saturation),
  - workload per-replica demand forecast (p95 × 1.1) used for predictive scheduling reservations when above the declared request,
  - anomalies (robust z-score ≥ 4 on node or allocation samples),
  - fragmentation report and cluster utilization,
  - recommendations with stable IDs (`rec-<hash>`), observed facts, decision, rationale, evidence, confidence, uncertainty, expected outcome and proposed change; refresh is idempotent (updates existing, resolves stale),
  - incidents are computed on demand from events, allocations, samples and logs (timeline, facts, hypotheses, uncertainty).
- **Twin** — applies hypothetical changes (add/remove/drain/undrain node, scale/add workload) to an in-memory copy of current state and runs the real scheduler and capacity analyzer on it. It never writes to storage and returns `applied:false` with assumptions and uncertainty.
- **Explain / risk / simulate** endpoints call the same logic so UI, CLI and automation reasons agree.

### `internal/automation`
Every 5 seconds and on relevant events the engine evaluates policies (default policy in namespace `default`, plus user-defined policies, each scoped by `excludedNamespaces`, `maintenanceWindows`, `allowedActions`, `requireApprovalFor`, `maxActionsPerHour`, failure thresholds):

1. **Detection** — node NotReady for the configured failure count; failed allocation with `restartPolicy Never`; workload stuck `Degraded`/`Failed`; sustained saturation risk from intelligence; failed health checks.
2. **Proposal** — chooses an action from a fixed vocabulary: `reschedule-allocation`, `cordon-node`, `drain-node`, `restart-workload`, `scale-workload`.
3. **Policy gate** — action must be in `allowedActions`; mode `observe` records a recommendation only; rate limit and action budget are checked; targets that an operator already changed (manually cordoned/drained/scaled, deleted) are skipped.
4. **Approval** — if the action is in `requireApprovalFor` (default: cordon, drain, restart, scale), an `Approval` object is created with observed signal, decision, rationale, evidence, confidence, proposed action and TTL. No state is changed. A human with `automation update` approves or rejects; on approve the action executes once and the result is stored on the approval and as an `AutomationAction`. Expired approvals are closed by the TTL controller.
5. **Execution** — allowed automatic actions execute immediately, recorded as `AutomationAction` with before/after state, and audited.

Safety properties:
- Actions are idempotent and verify preconditions at execution time (target still exists, still in the state that triggered the request; a user's manual scale/cordon is never overwritten without a new approval).
- Deduplication by target + action + observed condition prevents approval storms.
- Every execution and approval decision emits events and audit records.

### `internal/server`
- `net/http` with Go 1.22+ method+pattern routing (`GET /api/v1/workloads/{namespace}/{name}`).
- Middleware chain: recovery → request ID → structured logging → metrics → rate limiter → authn (user JWT or agent credential) → RBAC → audit → handler.
- Responses: JSON envelopes `{items:[...]}` for lists, bare objects for single resources, errors as `{"error":{"code":"...","message":"..."}}`.
- NDJSON watch: `/api/v1/watch?since=<revision>&kind=Workload&kind=Node...` sends `ADDED|MODIFIED|DELETED` events with resourceVersion, `RESYNC` when history is too old, and periodic `HEARTBEAT`s. Per-kind RBAC is checked before subscribing. The dashboard consumes this stream and invalidates TanStack Query caches.
- Static dashboard serving with SPA fallback, immutable cache headers for hashed assets, and CSP/security headers.
- `GET /api/v1/openapi.json` lists every route with method, summary, auth and RBAC resource/verb.

### `internal/eventbus`
In-process pub/sub fed after each committed change; used by watches and automation triggers. Durable replay comes from the `changes` table, so a server restart does not lose watch history.

### `internal/telemetry`
Private Prometheus registry with HTTP, controller, scheduler, automation, scheduler-pending, node/workload/allocation phase gauges, recommendations, heartbeat age, storage objects, approvals pending, intelligence/automation timestamps and build info.

### Web console
React 18 + TypeScript + Vite 5 + Tailwind CSS 3 + TanStack Query 5 + React Router 6. Custom SVG chart components (no chart dependency). Pages: Dashboard, Clusters, Nodes, Workloads, Workload detail, Allocations, Scheduling, Intelligence (assessment/forecast/fragmentation/anomalies/incidents/twin/explain), Recommendations, Automation (policies/approvals/actions/health), Events, Logs (live stream), Access & Audit (users/roles/bindings/audit), Secrets, Runtime, System (health/diagnostics/controllers/config), Login.

## 3. Core data flows

### Deploying a workload
1. `POST /api/v1/workloads` → validation + defaulting → stored with generation 1 → change event.
2. Workload controller sees generation, desired replicas N, active allocations < N → calls scheduler for each missing replica → creates Allocation `Pending`.
3. Agent heartbeat includes new allocation → agent starts process/container → next heartbeat reports `Running` + PID.
4. Allocation controller stores phase/PID, emits `AllocationStarted`; Workload controller recomputes workload phase; intelligence picks up samples; dashboard receives changes via watch.

### Failure and recovery
1. Process crashes → agent observes exit code (or health-check threshold) → reports `Failed` with exit code/reason on next heartbeat; allocation controller persists it.
2. Restart policy decides: `Always`/`OnFailure` → `Restarting` with backoff, increments `restartCount`, re-dispatches the allocation (`attempt` changes → agent starts it again); `Never` → stays `Failed`, workload becomes `Failed`/`Degraded`.
3. Events are emitted; the diagnosis endpoint groups them into hypotheses with evidence; automation may propose `reschedule-allocation` (auto for `Never` under the default policy) or a human-approved restart.

### Node loss
1. Agent stops heartbeating → Node controller marks the node `NotReady` after `--node-timeout`.
2. Automation engine detects per policy (after `nodeFailureThreshold` evaluations) → creates a `cordon-node` approval by default.
3. Operator approves → action executes: node `spec.unschedulable=true`, event/audit/action records written. Allocations on a failed node are not silently deleted; they remain for inspection and can be rescheduled by an approved action or explicit operation.

### Restart/adoption
- **Control plane restart**: SQLite WAL recovery restores all state; controllers resync from storage; keys persist so sessions and secrets still work; watch clients reconnect with `since` revision and get a `RESYNC` if needed.
- **Agent restart**: persisted allocation state is verified against live PIDs and adopted; no duplicate processes; log cursors are kept in agent state so shipping resumes without duplicates or gaps.

## 4. Storage schema (summary)

```sql
objects(kind, namespace, name, uid, resource_version, generation, labels,
        spec_json, status_json, created_at, updated_at, deleted_at)
  PRIMARY KEY(kind, namespace, name)
revisions(id)                       -- single row, monotonic revision
changes(revision, kind, namespace, name, type, resource_version, at)
events(id, namespace, kind, name, reason, message, type, count, first_at, last_at, ...)
audit_logs(id, at, actor, actor_kind, verb, resource, namespace, name, status, source_ip, detail)
logs(id, ts, namespace, workload, allocation, node, stream, message)
samples(id, ts, kind, namespace, name, cpu_used_milli, mem_used_bytes, cpu_percent, mem_percent, cpu_req_milli, mem_req_bytes)
node_credentials(node PRIMARY KEY, hash, created_at, rotated_at)
meta(key PRIMARY KEY, value)
```

All timestamps are UTC. Object deletions are soft (`deleted_at`) to feed watch `DELETED` events, then filtered from reads.

## 5. Concurrency and consistency

- HTTP handlers never hold locks across I/O; storage serializes writes through SQLite transactions.
- Controllers use optimistic concurrency: a write with a stale `resourceVersion` fails with `ErrConflict` and requeues.
- The event bus fan-out is non-blocking; slow watchers are disconnected and reconnect with `since`.
- Agent operations per allocation are serialized; heartbeats are idempotent (desired state is authoritative; reporting is last-writer-wins by attempt number).
- Intelligence and automation run in their own goroutines with snapshots; intelligence refresh is skipped if the previous one is still running.

## 6. Technology choices

| Decision | Why |
|---|---|
| Pure-Go SQLite (`modernc.org/sqlite`) | No CGO, single static binary, easy cross-compilation; WAL gives safe concurrent readers |
| Generic `objects` table + typed accessors | One store for all resource kinds, uniform revisions/watches, simple migrations |
| Pull-based agent | No inbound ports on nodes, NAT-friendly, desired state arrives with every heartbeat |
| Process runtime first-class | Lets Bowline run real workloads anywhere, including environments without Docker |
| Deterministic intelligence | Reproducible, explainable, testable, no data leaves the cluster |
| Approvals as stored objects | Survives restarts, is auditable, is visible in UI/CLI, has TTL and dedup |
| No frontend chart library | Small bundle, full control of rendering, no supply-chain weight |

## 7. Extension points

- New runtime: implement `pkg/runtime.Runtime` and add it to the agent's runtime map.
- New automation action: add to the action constants, policy validation, executor switch, and UI label map.
- New alarm/recommendation: emit through the intelligence engine's `add(...)` helper; ID stability and evidence fields are enforced by tests.
- New resource kind: add to `api/v1`, storage accessor, server routes, OpenAPI route list and watch kind filter.
