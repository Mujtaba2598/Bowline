# Phase 8 — Repository Inventory

Bowline is a Go + React infrastructure orchestration control plane with
two runtimes (process + Docker), SQLite persistence, and an in-process
scheduler, intelligence engine and automation engine.

## Executables

- `cmd/bowline-apiserver` — control plane. API server, scheduler,
  controllers, intelligence, automation (optional toggles).
- `cmd/bowline-agent` — node agent. Registers, heartbeats, runs
  allocations, ships logs.
- `cmd/bowlinectl` — CLI client using `pkg/sdk`.

## API surface

- `api/v1/types.go` — all resource types, including SecretKeyRef,
  SecretEnv, Isolation in WorkloadSpec/AllocationSpec.
- `internal/server/routes.go` — all HTTP routes; each carries RBAC
  resource + verb and auth class (public/agent/user).
- `internal/server/middleware.go` — user-agent principal extraction,
  RBAC enforcement via auth.PolicyRule, audit writing, rate limiting,
  JSON trailing-value rejection, request size limits, tracing.

## Authentication and authorization

- `internal/auth/auth.go` — password hashing, JWT tokens, secret
  encryption box, RBAC PolicyRule + Allowed.
- `internal/server/middleware.go` — `wrapUser` enforces RBAC per
  route; `wrapAgent` verifies node credential + node path ownership.
- Built-in roles in `DefaultRoles()` in `server.go`:
  cluster-admin, operator, viewer. No built-in developer role.
- RoleBindings stored in SQLite; user roles resolved at auth time.

## Controllers

- `internal/controllers/runtime.go` — Reconciler interface, Manager,
  workqueue, resync, change pump, panic recovery, status.
- `internal/controllers/workload.go` — WorkloadReconciler: desired
  replicas -> allocations, GC of excess.
- `internal/controllers/scheduler.go` — SchedulerReconciler: pending
  allocations -> `pkg/scheduler.Schedule`, persist decisions.
- `internal/controllers/allocation.go` — AllocationReconciler:
  restart policies + backoff, orphan removal.
- `internal/controllers/node.go` — NodeReconciler: NotReady after
  timeout, adopt/evict.
- `internal/controllers/gc.go` — GarbageCollectionReconciler:
  prune events, logs, samples, changes.

## Scheduler

- `pkg/scheduler/scheduler.go` — pure scheduling engine:
  filters (readiness, cordon, runtime, nodeSelector, affinity,
  anti-affinity, allocatable), scoring (balanced/binpack), predictive
  reservation via PredictedDemand, deterministic tie-break.
- `pkg/scheduler/policy.go` — PolicyDescription for API/dashboard.
- `pkg/scheduling/` — additive wrappers: ResourceAccountant,
  PlacementEngine with idempotency cache, scheduling_test.

## Agent and runtime

- `internal/agent/agent.go` — full agent: register, heartbeat,
  reconcileDesired, startAllocation (resolves secret env, builds
  runtime.Spec with RedactValues, EnvFile, Isolation), pollManaged,
  shipLogs (redacts before ship), reportStatus, saveState/loadPersisted
  for adoption.
- `pkg/runtime/runtime.go` — Runtime interface: Name, Probe, Start,
  Inspect, Logs, Stop, Remove.
- `pkg/runtime/process.go` — ProcessRuntime: child process groups,
  /proc metrics, redactingWriter for on-disk logs, applyProcessIsolation.
- `pkg/runtime/process_linux.go` — /proc stat parsing, CPU/mem sampling.
- `pkg/runtime/docker.go` — DockerRuntime via CLI, fake injectable `run`.
- `pkg/runtime/isolation_linux.go` / `isolation_other.go` — isolation
  levels; strict fails closed; real namespace/cgroup setup not
  implemented. Best-effort sets process group only.
- `pkg/runtime/isolation_test.go` — strict fails, none/best-effort start.

## Persistence and storage

- `internal/storage/store.go` — SQLite WAL, single-writer, optimistic
  concurrency via resourceVersion, change log, audit table, logs,
  samples, node_credentials. Backup via VACUUM INTO.
- `pkg/persistence/backend.go` — Backend abstraction for SQLite and
  PostgreSQL (driver not in go.mod; documented).
- `pkg/ha/lease.go` — database-backed lease manager with fencing token.
- `pkg/backup/backup.go` — backup/restore helpers.
- `pkg/consistency/consistency.go` — consistency helpers.

## Isolation

- `pkg/isolation/` — separate, additive package: Config, Apply,
  Verify, namespace diff check. Not wired into runtime.Start today.
- Runtime's own `applyProcessIsolation` is the path used by
  ProcessRuntime.Start; it only sets process group for best-effort and
  fails closed for strict (not implemented).

## Security (Phase 7, additive, not integrated)

- `pkg/rbac` — deny-by-default RBAC engine.
- `pkg/securitypolicy` — policy definitions, validation, fail-closed
  evaluation.
- `pkg/secretstore` — secret refs, memory backend, redaction, safe
  formatting.
- `pkg/securityaudit` — structured audit events, writer interface,
  redaction.
- `pkg/secureconfig` — validation primitives, path safety, overflow,
  finite checks.
- `pkg/supplychain` — dependency inventory, SBOM.
- `pkg/securitysdk` — composition helpers.
- None of these are imported by existing controllers/server/agent.

## Intelligence

- `pkg/intelligence/` — analytics (forecast, anomaly, fragmentation,
  risk, capacity, schedrec, datasets), eval (MAE/RMSE/confusion/
  calibration), phase6 additions.
- `internal/intel/engine.go` — periodic assessment, persists
  recommendations, feeds forecasts to scheduler + API.
- `internal/intel/twin.go` — digital twin simulation using
  `pkg/scheduler`.

## Automation

- `internal/automation/automation.go` — policy evaluation, approval
  gating, action recording, cooldown, rate limits.

## Event handling and reliability

- `internal/eventbus/bus.go` — emit to store + log.
- `pkg/eventreliability/` — consumer helpers.
- `pkg/controllerownership/` — ownership guard (additive).

## Observability

- `internal/telemetry/metrics.go` — Prometheus registry, HTTP
  metrics, reconcile metrics, scheduler metrics, cluster gauges.
- `/metrics` endpoint (Prometheus), `/api/v1/metrics/cluster` JSON.
- `pkg/observability/` — additive metrics helpers.

## SDK and CLI

- `pkg/sdk/client.go` — typed REST client with APIError.
- `pkg/sdk/agent.go` — agent client: Register, Heartbeat,
  ReportStatus, ShipLogs, GetSecretData.
- `internal/cli/` — bowlinectl with many commands.

## Dashboard

- `web/` — React + React Router, 14 tests pass, build passes.
- API response shapes and unwrap logic covered by tests.

## CI and scripts

- `.github/workflows/ci.yml` — gofmt, vet, test, test -race, build,
  web typecheck/lint/test/build, docker build, docker-runtime
  integration test (skipped without Docker).
- `scripts/build.sh`, `dev.sh`, `e2e.sh`, `gen-certs.sh`.

## End-to-end test coverage

- `internal/server/lifecycle_test.go` — `TestFullLifecycleWithRealAgent`
  uses a real agent + process runtime: register, deploy, logs, scale,
  kill/recover, delete. This is the strongest integration evidence.
- `internal/server/server_test.go` — auth, public endpoints, persistence
  across restart, API shapes.

## Known limitations in existing code

- Strict isolation not implemented (fails closed).
- PostgreSQL backend not wired (driver absent from go.mod).
- New Phase 7/8 security packages not integrated into execution path.
- `pkg/integration` does not exist.
- `tests/phase8` does not exist.

## Phase 7 new packages (additive, not integrated)

- pkg/rbac, pkg/securitypolicy, pkg/secretstore, pkg/securityaudit,
  pkg/secureconfig, pkg/supplychain, pkg/securitysdk, tools/security,
  examples/phase7, docs/security/*, docs/PHASE7_*.

## Phase 6 new packages (additive, not integrated)

- pkg/intelligence forecast/anomaly/risk/capacity/schedrec/datasets
  + phase6_test + docs/PHASE6_*.
