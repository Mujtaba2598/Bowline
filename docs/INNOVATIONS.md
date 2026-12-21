# Bowline Innovations

Bowline is not a re-implementation of Kubernetes with a different name. Eight concrete design decisions shape it, and each is visible in code, API responses, dashboard screens and tests.

## 1. Explainable-by-default orchestration

Every orchestrated outcome answers *why*. Scheduling decisions are stored as `SchedulerDecision` objects and can be replayed on demand (`GET /api/v1/scheduler/explain`) and simulated for hypothetical changes (`POST /api/v1/scheduler/simulate`) without writing state. Workloads expose risk reports with factors, rationale and evidence; allocations expose ranked diagnoses; incidents combine facts and a timeline into hypotheses with uncertainty. The CLI (`bowlinectl explain|risk|diagnose|twin`) and dashboard render the same structured explanations that the API returns — there is no separate "AI text" layer that could drift from the facts.

## 2. Deterministic, dependency-free intelligence

All forecasting, anomaly detection, fragmentation analysis, risk scoring and diagnosis live in `pkg/intelligence` as pure functions: Holt's damped linear trend with prediction intervals, nearest-rank percentiles, median/MAD robust z-scores, dominant-resource fragmentation, weighted multi-factor risk with explicit evidence, and rule-based hypothesis ranking. No model weights, no network calls, no external LLM, no training data leaves the cluster. Results are reproducible for the same inputs and covered by unit tests; confidence and uncertainty are stated, not implied.

## 3. Approval-gated autonomous operations

Autonomy is treated as a consent problem, not a detection problem. The automation engine detects conditions (node loss, failed `Never`-restart allocations, persistent saturation, degraded workloads), selects an action from a fixed vocabulary, and passes it through a policy gate (allowed actions, mode `enforce|observe`, maintenance windows, excluded namespaces, hourly action budget, failure thresholds). Disruptive actions become **Approval objects** — durable, visible in UI/CLI, with observed signal, rationale, evidence, TTL, deduplication and a decision record. Nothing changes until a human approves, the executor re-checks preconditions, and the result is written back to the approval and the action history. Operator actions (cordon, drain, scale, delete) are never silently overwritten.

## 4. Honest, real-time operations with no fabricated metrics

Status is observation, not intention. The agent reports what it actually sees: real PIDs, real exit codes, real `/proc` CPU and memory deltas, real runtime probes (Docker reports unavailable with the real error when no daemon exists), real HTTP health-check results, real log lines. A failed allocation stays failed when policy says so (`Never`); unavailable runtimes are shown as unavailable. Where something cannot be verified in an environment (Docker in the release VM), it is documented as unverified rather than simulated.

## 5. Process runtime as a first-class citizen

Most orchestrators assume containers. Bowline's runtime abstraction has two real implementations: `docker` and `process`. The process runtime launches OS processes with environment, resource requests accounting, log capture, PID-based liveness, HTTP health checks and graceful stop, which makes Bowline usable on bare hosts and in constrained environments where Docker is absent — and makes the whole agent/controller loop testable with real workloads in CI without a container daemon. The same scheduling, restart, logging, adoption and diagnosis paths apply to both runtimes.

## 6. Crash-safe agents with workload adoption

An agent persists each running allocation (`<dataDir>/state/<ns>/<alloc>.json` and log cursors). On graceful shutdown it leaves workloads running; on restart it reads the state, verifies the PID is alive, and adopts the process without restarting it, resuming log shipping from the saved cursor. Combined with the pull-based heartbeat model (no inbound ports, desired state arrives with each heartbeat), agent upgrades and control-plane restarts do not cause duplicate workloads or lost logs.

## 7. Single-binary, zero-external-dependency control plane on an embedded durable event log

API server, scheduler, five controllers, intelligence engine, automation engine, Prometheus metrics, dashboard hosting, RBAC, audit and SQLite storage run in one Go binary. A generic versioned object store with optimistic concurrency, a monotonic global revision and a durable `changes` table powers NDJSON watch streams that survive restarts and resync cleanly. Deployments need one file, one data directory and no external broker, cache or database — while still offering the resource/reconcile/watch mental model operators already know.

## 8. Unified, testable delivery surface: API, CLI, SDK and dashboard from one contract

One REST contract (published at `/api/v1/openapi.json`) feeds the React dashboard, the `bowlinectl` CLI and the typed Go SDK, including streaming endpoints (watch and live logs). Integration tests drive the real server with a real in-process agent and real child processes through the same SDK a user would call: deploy, observe, scale, kill, recover, approve, restart the server, and verify persistence. The dashboard has no chart or state library beyond React/TanStack Query and uses custom SVG components, keeping the bundle small and the supply chain short.
