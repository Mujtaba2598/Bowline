# Changelog

All notable changes to Bowline are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] — 2026-12-21

First release.

### Added

- **Control plane** (`bowline-apiserver`): REST API, RBAC, audit, rate limiting, NDJSON watch stream, Prometheus `/metrics`, optional TLS and agent mTLS, static dashboard hosting, SQLite persistence with optimistic concurrency and a durable change log.
- **Scheduler**: capacity/runtime/label/affinity/anti-affinity/port filtering, `balanced` and `binpack` scoring, decision history, `explain` and dry-run `simulate`, predictive reservations from demand forecasts.
- **Controllers**: Node lifecycle and `NotReady` detection, Workload replica reconciliation and rolling updates, Allocation restart policies (`Always`, `OnFailure`, `Never`) with backoff, Cluster aggregation, TTL expiry for approvals and log trimming.
- **Agent** (`bowline-agent`): join-token registration with hashed node credentials, heartbeat desired-state sync, `process` and `docker` runtimes, real `/proc` CPU/memory sampling, process and HTTP health checks, log shipping with cursors, persisted allocation state and adoption after restart, graceful shutdown without killing workloads.
- **Intelligence** (`internal/intel`, `pkg/intelligence`): Holt forecasting with intervals, p95 demand forecast, robust-z anomaly detection, fragmentation analysis, multi-factor risk scores, deterministic diagnosis hypotheses, incident timelines, scenario twin, explainable recommendations with stable IDs — no external services.
- **Automation**: policy engine (allowed actions, mode `enforce|observe`, approval requirements, maintenance windows, excluded namespaces, hourly budget, thresholds), approval objects with TTL and dedup, action history, default policy where only `reschedule-allocation` is automatic and cordon/drain/restart/scale need approval.
- **Security**: scrypt passwords, JWT sessions with logout/password-change revocation, built-in roles (`cluster-admin`, `operator`, `viewer`) and custom roles/bindings, AES-256-GCM secrets with redacted API responses, hashed join token with rotation, audit log of mutations and denials.
- **CLI** (`bowlinectl`): login/logout/whoami, get/describe for all resources, apply/run/delete/scale/logs (follow), cordon/uncordon, approve/reject, diagnose/explain/simulate/risk/forecast/anomalies/fragmentation/twin, access and automation management, backup, join-token rotation, table/JSON/YAML output.
- **Go SDK** (`pkg/sdk`): typed user client, watch/log stream helpers, agent client.
- **Dashboard** (`web/`): 15 pages — Dashboard, Clusters, Nodes, Workloads and detail, Allocations, Scheduling, Intelligence workspace, Recommendations, Automation, Events, Logs, Access & Audit, Secrets, Runtime, System — React 18 + TypeScript + Vite + Tailwind + TanStack Query with custom SVG charts and NDJSON live updates.
- **Docs, examples, deploy and CI**: README, architecture, API, security, innovations, roadmap, install/development/deployment/troubleshooting guides, manifest examples, build/dev/e2e/cert scripts, Dockerfile, compose file, systemd units, GitHub Actions workflows.

### Verified

- Go unit and integration tests pass, including with `-race`; the integration suite drives the real API server, real agent and real OS processes through deploy, logs, scale, kill-and-recover, `Never` failure, approval-gated node cordon, RBAC denials, secret redaction, backup restore, watch stream and persistence across a server restart.
- Frontend typecheck, lint, vitest tests and production build pass.
- Live demonstration on port 3000 with the built dashboard, agent and real workload.

### Known limitations

- Docker runtime is implemented and unit-tested for error handling, but not verified against a live Docker daemon in the release environment.
- Process runtime merges stdout and stderr (stream `combined`).
- Secrets cannot be injected into workloads yet.
- Single control-plane instance; no HA or leader election. No multi-cluster federation.
- No self-service password change; GPU capacity is reported but not enforced by the scheduler.
- Dashboard was not visually reviewed page by page in a browser during the release run.
