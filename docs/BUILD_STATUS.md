# Build Status — Bowline 0.1.0

Date of this report: 2026-12-21.

## Environment

- OS: Linux (cloud VM), 2 CPUs, ~4 GiB RAM
- Go: 1.27.5 at `$HOME/tools/go/bin`
- Node: v24.22.1, npm 11.19.1
- Docker: **not installed** in the build VM (no daemon available)
- gcc and openssl are available
- Network is available

## Build commands and results

All commands were run from the repository root (`/workspace/chats/c53ba84ac5b42499fcec81a6`) unless noted.

| Command | Result |
|---|---|
| `gofmt -w cmd internal pkg api` | OK |
| `go build ./...` | OK |
| `go vet ./...` | OK |
| `go test ./...` | OK (all packages with tests pass; packages without tests report `[no test files]`) |
| `go test -race ./...` | OK (race detector clean) |
| `cd web && npm install` | OK (353 packages) |
| `cd web && npm run typecheck` | OK |
| `cd web && npm run lint` | OK (0 warnings, exit 0) |
| `cd web && npm test` | OK (3 files, 13 tests passed) |
| `cd web && npm run build` | OK (`web/dist`, index 0.84 kB, CSS 29.19 kB, JS 424.41 kB) |
| `make build` (Go binaries + web) | OK (`bin/bowline-apiserver`, `bin/bowline-agent`, `bin/bowlinectl`) |

## CI

- `.github/workflows/ci.yml` runs three jobs on `ubuntu-latest`: `go` (gofmt, vet, test, race, build), `web` (typecheck, lint, test, build) and `docker` (builds `deploy/Dockerfile`).
- `docker-runtime` runs `go test -tags=integration ./pkg/runtime/` against the GitHub Actions Docker daemon, exercising the real container lifecycle.

## Test coverage actually exercised

### Go tests

- `internal/storage` — store CRUD, resource versions, change log, samples, logs, audit.
- `internal/auth` — password hashing, JWT, node credentials, RBAC evaluation.
- `internal/workqueue` — rate-limited queue behaviour.
- `pkg/runtime` — process runtime start/stop/logs/kill/adoption; docker runtime error paths when no daemon.
- `pkg/scheduler` — filter/score, balanced vs binpack, affinity/anti-affinity, insufficient capacity, determinism.
- `pkg/intelligence` — forecasting, percentiles, robust z-score, fragmentation, risk factors, diagnosis ranking.
- `pkg/validation` — defaulting and validation rules for workloads, names, labels and automation policies.
- `internal/cli` — command-line parsing, quantity parsing, helper functions.
- `internal/intel` — forecasts, demand forecast, fragmentation, twin (no state mutation), recommendation idempotency.
- `internal/server` — real HTTP API with a real in-process agent and real child processes:
  - authentication, RBAC denials and audit
  - secret creation and redaction (plaintext and ciphertext absent from responses)
  - system health, diagnostics and info
  - metrics endpoint with populated gauges
  - NDJSON watch stream filtering and delivery
  - backup is a valid SQLite database with users
  - persistence across a full server restart
  - full lifecycle: node registration → deploy → Running → logs → scale up/down → `SIGKILL` recovery → delete
  - `restartPolicy: Never` failure with exit code 7 and stderr capture
  - node heartbeat loss → approval created → node cordoned only after approval; viewer cannot approve
- `internal/automation` — no dedicated unit tests yet; exercised through the integration suite above.

### Web tests

- `web/src/test/format.test.ts` — formatting helpers.
- `web/src/test/ui.test.tsx` — UI primitives.
- `web/src/test/login.test.tsx` — login flow.

### Live end-to-end (manual)

- Server started on `127.0.0.1:18080` with data under `/tmp/bowline-e2e`.
- Agent `node-e2e` registered with real capacity (2 CPUs, 4 GiB memory) and runtimes: `process` available, `docker` reported unavailable with the real error ("docker daemon is not reachable").
- Workload `ticker` (process runtime, 2 replicas) reached `Running` with 2/2 ready and real log output ("tick N").
- Scale to 3 replicas: 3/3 running; scale to 1: 1 running.
- `kill -9` of a ticker process → allocation `Failed` (exit code 137) detected → restarted (attempt 1) → `Running` with a new PID; events recorded (`AllocationFailed`, `AllocationRestarting`, `Scheduled`, `AllocationStarted`).
- Diagnostics, health, explain, risk, forecast, recommendations, policies and metrics endpoints returned real data.
- Twin simulation rejected an unknown field (`addNodes`) and succeeded with the documented schema (`changes:[{op,...}]`).
- Dashboard serving on port 3000 with `--web-dir web/dist` (see final demo section).

## Known gaps and limitations

- Docker runtime is implemented in `pkg/runtime/docker.go`. Error paths are unit-tested; a real-daemon lifecycle test lives in `pkg/runtime/docker_integration_test.go` behind the `integration` build tag and runs in CI on `ubuntu-latest` (`.github/workflows/ci.yml`, job `docker-runtime`). No Docker daemon was available in this build VM, so it was not executed locally.
- Process runtime merges stdout and stderr into one stream, labelled `combined`.
- `internal/automation` has no dedicated unit tests; its main path (node loss → approval → cordon) is covered by `internal/server` integration tests.
- `internal/controllers`, `internal/agent`, `pkg/sdk`, `internal/eventbus` and `internal/telemetry` have no dedicated unit tests; they are exercised indirectly through `internal/server` and `internal/intel`.
- The dashboard passed typecheck, lint, unit tests and production build. Every route was opened against the live demo data in a browser and rendered with real data (Dashboard, Clusters, Nodes, Workloads, Workload detail, Allocations, Scheduling, Intelligence, Recommendations, Automation, Events, Logs, Access & audit, Secrets, Runtime, System).
- The repository has been pushed to GitHub on branch `main`.
- No self-service password change, no namespace-scoped RBAC, no HA, no multi-cluster federation. Secret injection into workloads is now implemented (env vars via `spec.secretEnv`, with redaction in shipped and on-disk logs).
EOF
echo written
## Phase 2 updates (2026-12-21)

### Implemented
- Process runtime isolation policy (`pkg/runtime/isolation_linux.go`,
  `pkg/runtime/isolation_other.go`) with `IsolationNone` (default),
  `IsolationBestEffort`, and `IsolationStrict` levels. Strict mode fails
  safely when the host cannot provide real isolation (no root / no cgroup v2
  / not implemented). Added `Spec.Isolation` field.
- New tests:
  - `pkg/runtime/isolation_test.go` (strict fails safely; none/best-effort start).
  - `internal/agent/agent_pure_test.go` (percentOf, redactSecrets, keyOf).
  - `internal/agent/agent_state_test.go` (state persistence round-trip).
  - `internal/automation/automation_pure_test.go` (actionHash, parseClock,
    contains, inMaintenance).
  - `internal/controllers/controllers_pure_test.go` (restartBackoff).
  - `internal/eventbus/bus_test.go` (Emit stores event with defaults).
  - `pkg/sdk/sdk_pure_test.go` (New validation, decodeAPIError).

### Verification
- `go test ./...` passes (all packages with tests).
- `go test -race ./...` passes.
- `go vet ./...` and `gofmt -l .` clean.

### Remaining limitations
- No Docker daemon in this VM; integration test remains CI-only.
- Process runtime isolation is policy + fail-safe only; real namespace/cgroup
  enforcement is not implemented (strict mode fails closed).
- PostgreSQL, leader election, and HA not implemented.
- Intelligence remains heuristic; no measured accuracy published.
