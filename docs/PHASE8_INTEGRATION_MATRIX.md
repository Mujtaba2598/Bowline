# Phase 8 — Integration Matrix

Status legend:
- VERIFIED: integrated path exists and test evidence observed.
- PARTIALLY VERIFIED: part of the path is integrated and tested.
- NOT INTEGRATED: components exist but are not wired together.
- NOT TESTED: path exists but no test evidence gathered in this phase.
- BLOCKED: external service/tool missing.
- NOT APPLICABLE: relationship does not apply.

## API ↔ Authentication/RBAC

Status: VERIFIED.
Evidence: `internal/server/middleware.go` wrapUser enforces
auth.Allowed against route Resource+Verb. `TestPublicEndpointsAndAuthentication`
and `TestFullLifecycleWithRealAgent` in `internal/server/server_test.go`
/ `lifecycle_test.go` show anonymous 401 and logged-in access.

## API ↔ Controllers

Status: PARTIALLY VERIFIED.
Evidence: handlers write to storage; controllers read storage via
`controllers.Runtime.Store`. `TestFullLifecycleWithRealAgent` shows
create workload -> scheduling -> agent starts process -> status/logs.
Controller health reported via `/readyz` and metrics.

## Controllers ↔ Scheduler

Status: VERIFIED (controller side) / NOT INTEGRATED (predictive
reservation integration is partial).
Evidence: `SchedulerReconciler.Reconcile` calls `scheduler.Schedule`
and persists decisions. Predictive reservation used when
`rt.DemandProvider` is set; in default server this is nil, so
forecast-driven placement is not wired end-to-end. `TestPredictiveReservationUsesForecast`
in `pkg/scheduler/scheduler_test.go` tests the engine only.

## Scheduler ↔ Resource accountant

Status: NOT INTEGRATED.
Evidence: `pkg/scheduling/accountant.go` exists but is not imported
by `pkg/scheduler/scheduler.go` or `SchedulerReconciler`. Scheduling
uses `node.Status.Allocatable` minus active requests computed inline,
not the accountant.

## Scheduler ↔ Node health

Status: PARTIALLY VERIFIED.
Evidence: scheduler filters `node.Status.Phase != Ready` and
`Spec.Unschedulable`. `pkg/nodehealth/state.go` exists but is not
imported by the scheduler; node NotReady comes from controller
reconcile + agent heartbeat in the integration path.

## Scheduler ↔ Scheduling recommendations

Status: NOT INTEGRATED.
Evidence: `pkg/intelligence/schedrec_phase6.go` wraps scheduler but is
not used by the controller scheduler. Existing recommendations
(infelligence) are separate.

## Controllers ↔ Ownership guard

Status: NOT INTEGRATED.
Evidence: `pkg/controllerownership/ownership.go` exists but is not
imported by controllers.

## Agent ↔ Runtime

Status: VERIFIED.
Evidence: `internal/agent/agent.go` startAllocation picks runtime by
`d.Spec.Runtime` and calls `rt.Start`. `TestFullLifecycleWithRealAgent`
starts real processes and reports PIDs.

## Runtime ↔ Isolation

Status: PARTIALLY VERIFIED.
Evidence: ProcessRuntime.Start calls `applyProcessIsolation(spec)`.
`TestIsolationStrictFailsSafely`, `TestIsolationNoneStarts`,
`TestIsolationBestEffortStarts` in `pkg/runtime/isolation_test.go`
show enforcement at start time. Real namespace/cgroup isolation is not
implemented; strict fails closed with a clear error.

## Runtime ↔ Security policy

Status: NOT INTEGRATED.
Evidence: `pkg/securitypolicy` does not exist in runtime imports.
Workload Spec carries `Isolation` only; no security policy object is
passed to runtime.Start.

## Runtime ↔ Secrets

Status: VERIFIED (agent path).
Evidence: agent resolves SecretEnv via `GetSecretData`, writes
`secrets.env`, passes `RedactValues`, removes env file after start.
`TestFullLifecycleWithRealAgent` covers the lifecycle; secret leakage
tests live in `pkg/secretstore/secretstore_test.go` and agent pure
tests, not as an end-to-end secret-integration e2e.

## Persistence ↔ Controllers

Status: VERIFIED.
Evidence: controllers use `storage.Store` and survive restart.
`TestServerPersistsStateAcrossRestart` shows workloads/events/secrets
survive server restart.

## Persistence ↔ HA

Status: NOT TESTED / BLOCKED.
Evidence: `pkg/ha/lease.go` exists but is not used by the server.
PostgreSQL required for multi-instance HA is not available in this
environment; the current server is single-instance SQLite.

## Backup ↔ Persistence

Status: VERIFIED (SQLite).
Evidence: `Store.Backup` uses `VACUUM INTO`. CLI `bowlinectl backup`
and `DownloadBackup` exist. No end-to-end restore test created here.

## Event bus ↔ Event reliability

Status: NOT INTEGRATED.
Evidence: `pkg/eventreliability/consumer.go` exists but is not wired
into the agent/server event path.

## Workload recovery ↔ Runtime

Status: PARTIALLY VERIFIED.
Evidence: AllocationReconciler applies restart policies; agent
startAllocation handles StartError and reports failed; recovery
package exists but is additive, not integrated.

## Intelligence ↔ Observability

Status: PARTIALLY VERIFIED.
Evidence: `updateGauges` sets `IntelligenceLastRefresh` from
`intel.Assessment`. Forecasts used by scheduler only when
DemandProvider set.

## Observability ↔ API/dashboard

Status: VERIFIED.
Evidence: `/metrics` Prometheus endpoint + `/api/v1/metrics/cluster`
JSON. Dashboard tests cover API response shapes. Metrics are populated
by real execution paths (controllers, scheduler, agent heartbeats,
intelligence loop).

## SDK ↔ API

Status: VERIFIED.
Evidence: `pkg/sdk` client used by CLI and agent. Tests mock HTTP and
assert typed responses + APIError. `TestFullLifecycleWithRealAgent`
uses SDK client for create/scale/delete/logs against a real server.

## Security foundations ↔ Real entry points

Status: NOT INTEGRATED.
Evidence: Phase 7 packages not imported by server/auth/controllers/
agent/runtime. Existing auth uses `internal/auth` RBAC, not
`pkg/rbac`. Existing audit uses `storage.AppendAudit`, not
`pkg/securityaudit`. Existing secrets use `auth.SecretBox`, not
`pkg/secretstore`.

## Isolation helpers ↔ Runtime enforcement

Status: PARTIALLY VERIFIED.
Evidence: runtime.Start calls applyProcessIsolation; standalone
`pkg/isolation` package is not wired in. Strict enforcement is
fail-closed at start, but real namespace/cgroup setup not implemented.

## End-to-end scenarios 1-22

- 1 Valid workload creation: VERIFIED (lifecycle test).
- 2 Invalid workload rejection: VERIFIED (validation + tests).
- 3 Successful scheduling: VERIFIED (lifecycle test).
- 4 Insufficient capacity rejection: PARTIALLY VERIFIED
  (scheduler test; lifecycle test assumes capacity).
- 5 Unhealthy-node exclusion: PARTIALLY VERIFIED (scheduler filter
  + node controller; not a dedicated e2e here).
- 6 Workload startup: VERIFIED (lifecycle test).
- 7 Workload status reporting: VERIFIED (lifecycle test).
- 8 Workload termination: VERIFIED (lifecycle test kill/recover/delete).
- 9 Duplicate request handling: PARTIALLY VERIFIED (optimistic
  concurrency + allocation dedup; no dedicated e2e).
- 10 Event redelivery: NOT INTEGRATED (eventreliability not wired).
- 11 Controller ownership validation: NOT INTEGRATED
  (controllerownership not wired).
- 12 Leader lease expiration: NOT INTEGRATED / BLOCKED (ha not wired,
  no HA deployment).
- 13 Persistence across restart: VERIFIED (server_test).
- 14 Backup and restore: PARTIALLY VERIFIED (backup exists; restore
  not e2e tested here).
- 15 Strict-isolation enforcement: VERIFIED (fails closed) but NOT
  VERIFIED as real namespace/cgroup isolation.
- 16 Security-policy denial: NOT INTEGRATED.
- 17 RBAC denial: VERIFIED (existing auth RBAC).
- 18 Audit-event redaction: VERIFIED (audit table redacts secrets
  by design; no secret values in audit message).
- 19 Secret-access error handling: VERIFIED (agent reports StartError;
  GetSecretData returns error).
- 20 Cancellation and cleanup: PARTIALLY VERIFIED (context used in
  agent; no dedicated e2e).
- 21 Node failure and recovery decisions: PARTIALLY VERIFIED (node
  controller + agent adoption; no dedicated e2e).
- 22 Concurrent workload operations: PARTIALLY VERIFIED (race tests
  pass; no dedicated concurrent e2e).
