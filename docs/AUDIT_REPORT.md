# Bowline Engineering Audit Report

Date: December 21, 2026
Branch: `freebuff/c53ba84ac5b42499fcec81a6`
Scope: complete repository audit per the production-readiness mission.

## 1. Executive summary

Bowline is a Go control plane plus node agent for workload orchestration.
It has a real, tested core: scheduling engine, reconciliation controllers,
SQLite persistence with optimistic concurrency and change streams, JWT/RBAC
auth, AES-GCM secret storage, process and Docker runtimes, intelligence
heuristics, automation with approvals, a React dashboard, and a Go SDK.

The audit found no failing tests and no `go vet` findings in the baseline.
The most important gaps are not crashes but **unverified claims**: several
packages have no tests (`internal/agent`, `internal/automation`,
`internal/controllers`, `internal/eventbus`, `pkg/sdk`, `internal/telemetry`),
the Docker runtime is only exercised by an integration test that requires a
Docker daemon, native process workloads run without OS-level isolation, and
intelligence outputs are heuristic rather than measured.

This report records findings, the fixes applied during this pass, the
verification performed, and the remaining limitations.

## 2. Verification performed

| Check | Command | Result |
|---|---|---|
| Format | `gofmt -l .` | Clean (no files listed) |
| Vet | `go vet ./...` | Pass (no output) |
| Unit tests | `go test ./...` | Pass (all packages with tests) |
| Race tests | `go test -race ./...` | Pass (all packages with tests) |
| Frontend typecheck | `npm run typecheck` | Pass |
| Frontend lint | `npm run lint` | Pass (0 warnings) |
| Frontend tests | `npm test` | Pass (14 tests, 4 files) |
| Frontend build | `npm run build` | Pass (production bundle built) |
| Go build | `go build ./...` | Pass |

Coverage (statement coverage, packages with tests only):
- `internal/auth` 72.5%
- `internal/cli` 5.4%
- `internal/intel` 64.5%
- `internal/server` 40.2%
- `internal/storage` 63.6%
- `internal/workqueue` 87.0%
- `pkg/intelligence` 77.8%
- `pkg/runtime` 70.3%
- `pkg/scheduler` 80.8%
- `pkg/validation` 56.7%

Packages with 0% coverage and no test files: `internal/agent`,
`internal/automation`, `internal/controllers`, `internal/eventbus`,
`internal/telemetry`, `pkg/sdk`, `api/v1`, `cmd/*`, `pkg/version`.

## 3. Findings and fixes applied in this pass

### 3.1 Dead code removal (LOW)

- `pkg/runtime/process.go`: removed an unused `startCtx`/`cancel` pair that
  was created but never used to start the process.
- `internal/controllers/scheduler.go`: removed `_ = fmt.Sprintf("")` and
  `_ = wl` dead statements and the now-unused `fmt` import.
- `internal/intel/engine.go`: removed `_ = key`.
- `internal/automation/automation.go`: removed `_ = processed` and
  `_ = lastActionAt`.
- `internal/intel/twin.go`: removed a duplicate `_ = beforeAbsent`.

Impact: smaller, clearer code; no behavior change. Build and tests pass.

### 3.2 Existing audit fixes already present (HIGH/CRITICAL, verified)

The repository already contained fixes from the prior audit pass, verified by
reading the code:

- Docker log timestamps and stderr collection (`pkg/runtime/docker.go`).
- Rate limiting keyed only on client IP, not bearer tokens
  (`internal/server/middleware.go`, `rateKey`).
- JSON trailing-value rejection and request-size enforcement (`decodeJSON`).
- Health-check redirect rejection (agent HTTP health checks).
- Docker secret CLI exposure avoided via temporary env files.
- Secret value redaction in shipped and on-disk logs.
- Intelligence assessment unwrap shape (`{"assessment": ...}`) and frontend
  unwrap of `assessment.data.assessment`.

### 3.3 Findings not yet fixed (recorded)

Severity levels: CRITICAL, HIGH, MEDIUM, LOW, IMPROVEMENT.

#### CRITICAL

1. **Native process runtime has no OS-level isolation or resource enforcement.**
   - Files: `pkg/runtime/process.go`, `internal/agent/agent.go`.
   - Problem: process workloads run as the agent user with no cgroups,
     namespaces, or limits. CPU/memory limits are reported but not enforced.
   - Consequence: a workload can consume all host resources or escape.
   - Correction: document as "trusted workloads only" until cgroups/namespaces
     are implemented; do not claim production readiness for process runtime
     isolation. (Documented in `docs/BUILD_STATUS.md`.)

2. **Docker runtime production readiness is not verified against a real daemon.**
   - Files: `pkg/runtime/docker.go`, `pkg/runtime/docker_integration_test.go`.
   - Problem: only error-path/unit tests run in this VM; no Docker daemon
     present, so the integration test is skipped.
   - Consequence: Docker-specific behavior (log streaming, env files, cleanup)
     is not proven.
   - Correction: run the integration test in CI with a Docker daemon; document
     the limitation. (Done in prior CI workflow.)

#### HIGH

3. **Zero test coverage for core control-plane packages.**
   - Files: `internal/agent`, `internal/automation`, `internal/controllers`,
     `internal/eventbus`, `pkg/sdk`.
   - Problem: these packages contain scheduling, reconciliation, agent
     lifecycle, automation decisions, and SDK calls with no automated tests.
   - Consequence: regressions in the most important paths are not caught.
   - Correction: add unit and integration tests; start with pure functions
     (workqueue, scheduler helpers, validation) and agent state persistence.

4. **Secret encryption key and JWT secret handling.**
   - Files: `internal/server/server.go` (`initSecrets`).
   - Problem: JWT secret and encryption key are stored as plaintext metadata
     / files in the data directory. This is acceptable for a single-node dev
     deployment but there is no key rotation or external KMS.
   - Consequence: compromise of the data directory exposes all secrets.
   - Correction: document; evaluate KMS integration as a future item. Do not
     claim audited security.

5. **No leader election or high availability.**
   - Files: `internal/server/server.go`.
   - Problem: single control-plane instance; no HA.
   - Consequence: control-plane restart interrupts orchestration.
   - Correction: documented as out of scope for v0.1; SQLite single-writer
     model. Evaluate leader election only with a concrete multi-node use case.

#### MEDIUM

6. **Intelligence features are heuristic, not measured.**
   - Files: `pkg/intelligence/*`, `internal/intel/engine.go`.
   - Problem: forecasting (Holt smoothing), anomaly detection, risk scoring,
     fragmentation analysis use fixed thresholds with no published error
     metrics.
   - Consequence: recommendations may be misleading if presented as
     predictions.
   - Correction: label features as heuristic/experimental in docs and UI;
     add evaluation tests with synthetic datasets (already partially present).

7. **Controller reconciliation has no admission of partial failure visibility.**
   - Files: `internal/controllers/runtime.go`.
   - Problem: `safeReconcile` recovers panics but records only the error
     string; no structured diagnostics.
   - Consequence: hard to debug repeated failures.
   - Correction: improve logging and controller status (already exposes
     `LastError`); consider adding error classification later.

8. **Storage read/write connection split can serve stale reads briefly.**
   - Files: `internal/storage/store.go`.
   - Problem: readers use a separate read-only connection; WAL gives
     snapshot isolation but a read started before a commit may miss it.
   - Consequence: eventual consistency within milliseconds; acceptable for
     this system.
   - Correction: document; no change needed for v0.1.

#### LOW

9. **`clientIP` does not honor `X-Forwarded-For`.**
   - Files: `internal/server/middleware.go`.
   - Problem: behind a reverse proxy, all clients share the proxy IP for
     rate limiting.
   - Consequence: rate limiting ineffective behind a proxy.
   - Correction: optionally trust proxy headers when configured (not yet
     implemented; document).

10. **Static file serving path check uses prefix string compare.**
    - Files: `internal/server/middleware.go` (`serveStatic`).
    - Problem: `strings.HasPrefix(full, filepath.Clean(WebDir))` is a
      reasonable guard but relies on cleaned paths.
    - Consequence: low risk; already cleaned with `filepath.Clean`.
    - Correction: none required; keep as is.

#### IMPROVEMENT

11. **No OpenAPI-driven validation; request structs validated manually.**
12. **No database migration framework beyond a single schema version.**
13. **No backup restore automation (backup exists, restore is manual).**
14. **No SBOM or dependency vulnerability scanning in CI.**
15. **Social preview image cannot be set via API (manual upload).**

## 4. Architecture assessment

Strengths:
- Clear separation: API types, storage, controllers, scheduler, agent,
  runtime, intel, automation.
- Pure scheduling engine with deterministic output and explanations.
- Optimistic concurrency via resourceVersion.
- Change-stream based controller triggers.
- Secret injection keeps values out of allocation specs.

Weaknesses:
- Single-node control plane, no HA.
- SQLite only; no PostgreSQL.
- Process runtime lacks isolation.
- Docker runtime unverified in this environment.
- Intelligence is heuristic.

## 5. Security assessment

Implemented:
- bcrypt password hashing.
- HMAC-SHA256 JWT with issuer and method checks.
- AES-256-GCM secret encryption at rest.
- RBAC with wildcard matching.
- Rate limiting by client IP.
- Input validation and unknown-field rejection.
- Path traversal guard in static serving.
- Audit logging.
- Secret redaction in logs.
- Agent credential hashing (SHA-256) at rest.

Not implemented / not verified:
- mTLS is optional and not enforced by default.
- No OIDC/OAuth2.
- No key rotation or KMS.
- No dependency vulnerability scanning.
- No fuzz tests (recommended for parsers).
- No independent security audit.

## 6. Testing assessment

Strengths: scheduler, storage, auth, validation, runtime, intelligence,
workqueue, server (integration-style), intel, and frontend have tests.
Race detector passes.

Gaps: agent, automation, controllers, eventbus, sdk, telemetry, cli (low
coverage), api types, cmd binaries. Docker integration test requires a
daemon.

## 7. Performance assessment

No benchmarks exist beyond scheduler throughput tests inside
`pkg/scheduler`. No invented numbers are reported. Recommended: add
`go test -bench` targets for API, scheduler, storage, and agent heartbeat.

## 8. Documentation assessment

Present: README, CHANGELOG, CONTRIBUTING, CODE_OF_CONDUCT, SECURITY,
docs/BUILD_STATUS, docs/SECURITY, OpenAPI endpoint, CLI help.
Missing: ADRs, migration guide, API versioning policy, performance
methodology, threat model.

## 9. Scores (out of 10)

| Area | Score | Evidence |
|---|---|---|
| Architecture | 7 | Clean package boundaries, pure scheduler, change-driven controllers; single-node/SQLite only |
| Code quality | 7 | gofmt/vet clean, dead code removed this pass, but large files and ignored errors remain |
| Security | 6 | bcrypt/JWT/AES/RBAC/audit present; no KMS, no fuzz, no independent audit |
| Reliability | 6 | Reconciliation, backoff, adoption, graceful shutdown; no HA, untested agent/automation |
| Scheduling | 8 | Deterministic, explainable, predictive reservation, anti-affinity; no GPU enforcement verification |
| Scalability | 5 | Single SQLite writer, no HA, no benchmarks |
| Performance | 5 | No published benchmarks; no measured bottleneck analysis |
| Testing | 5 | Good core coverage; zero coverage for agent/automation/controllers/sdk/eventbus |
| Documentation | 7 | README, security, build status, OpenAPI; missing ADRs, threat model, perf methodology |
| Developer experience | 7 | CLI, SDK, Makefile, dev script, tests; onboarding docs adequate |
| Production readiness | 5 | Core works; isolation and Docker unverified; no HA/PostgreSQL |
| Overall engineering quality | 6 | Solid foundation with honest limitations; needs tests and hardening |

A 10/10 is not awarded: several core packages are untested, process
isolation is unimplemented, Docker runtime is unverified in this
environment, and intelligence is heuristic without measured accuracy.

## 10. Remaining limitations (honest)

- No Docker daemon in this VM; `pkg/runtime/docker_integration_test.go`
  could not run locally (CI job exists).
- No OS-level isolation for native process workloads.
- No PostgreSQL, leader election, or HA.
- Social preview image must be uploaded manually in GitHub Settings.
- Image generation service was busy; raster banner not produced
  (SVG banner exists).
- No release tagged yet.

## 11. Recommended next priorities

1. Add tests for `internal/agent`, `internal/automation`,
   `internal/controllers`, `internal/eventbus`, `pkg/sdk`.
2. Run and fix the Docker integration test in a Docker-enabled CI runner.
3. Implement or document OS-level isolation for process workloads.
4. Add fuzz tests for JSON parsers and auth inputs.
5. Add benchmark suite and publish methodology.
6. Evaluate PostgreSQL and leader election with a concrete use case.
7. Label intelligence features as heuristic in the UI and docs.