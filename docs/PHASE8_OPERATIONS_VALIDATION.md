# Phase 8 — Operations Validation

## Metrics populated by real execution paths

- `bowline_http_requests_total` / `bowline_http_request_duration_seconds`
  — populated by `withTracing` on every HTTP request, including agent
  heartbeats, status, logs, and user API calls.
- `bowline_controller_reconciles_total` / `_duration_seconds` —
  populated by Manager safeReconcile for every controller.
- `bowline_scheduler_decisions_total` + `_duration_seconds` —
  populated by SchedulerReconciler for each pending allocation pass.
- `bowline_allocations_pending` — set by scheduler each pass.
- `bowline_nodes` / `bowline_workloads` / `bowline_allocations` by
  phase — updated by `updateGauges` from storage each loop.
- `bowline_node_heartbeat_age_seconds` — set per node by
  `updateGauges` from `Status.HeartbeatAt`.
- `bowline_intelligence_last_refresh_timestamp_seconds` —
  set when `intel.Assessment` has a non-zero GeneratedAt.
- `bowline_automation_last_evaluation_timestamp_seconds` and
  `bowline_approvals_pending` — set from automation Health.
- `bowline_build_info` — set at startup.

## Metric quality notes

- Route label uses `r.Pattern` when available (Go 1.23+); falls back to
  raw path for unmatched/404 routes. This can produce higher cardinality
  for unknown paths. Low-cardinality for registered routes.
- `NodeHeartbeatAge` is per-node labeled; adds a time series per node,
  which can grow with cluster size.
- No per-workload or per-allocation time series emitted proactively;
  grouping by phase only.

## Logging

- Structured logging via slog throughout server, controllers, agent.
- Agent logs allocation lifecycle and failures.
- Audit records written to SQLite for authz/authn/policy/secrets/admin/
  config/fail categories.

## Correlation

- `X-Request-ID` and `X-Trace-ID` on every HTTP response.
- `Traceparent` header honored for trace ID propagation.
- Audit records include request_id and trace_id.

## Health checks

- `/healthz` — liveness; always 200 unless server closed.
- `/readyz` — readiness; checks storage + controller health when enabled.

## Missing coverage observed

- No live counter of security-policy or RBAC (pkg/rbac) decisions in
  metrics, because those packages are not integrated.
- No metric for isolation strict failures in production, because strict
  not implemented and not wired.
- No HA leader-change metric because HA not wired.
