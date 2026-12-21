# Phase 8 — Known Limitations

## Isolated but not enforced
- Strict isolation mode is fail-closed but does not implement real
  namespace/cgroup enforcement. Best-effort gives a process group only.

## Not wired
- pkg/rbac, pkg/securitypolicy, pkg/secretstore, pkg/securityaudit,
  pkg/secureconfig, pkg/supplychain, pkg/securitysdk, pkg/integration,
  pkg/controllerownership, pkg/eventreliability, pkg/workloadrecovery,
  pkg/nodehealth (as a scheduler input), pkg/scheduling accountant, and
  pkg/ha are additive and not integrated into the execution path.

## Not available in this environment
- Docker daemon: Docker integration tests skip explicitly.
- PostgreSQL: multi-instance HA and PostgreSQL persistence cannot be
  validated; driver absent from go.mod.
- GitHub social preview API: no public API; must be set manually in repo
  settings.

## Security integration gaps
- Existing auth RBAC and audit exist and are enforced on API routes, but
  the new Phase 7 security packages do not yet protect the execution
  path. See docs/PHASE8_SECURITY_INTEGRATION_GAPS.md.

## Metrics
- Route label may be higher cardinality for unregistered paths.
- NodeHeartbeatAge is per-node labeled.
- No per-workload live metrics.

## Intelligence
- Heuristic only; no measured accuracy published.
- Predictive scheduling only when DemandProvider is set; default server
  leaves it nil.

## Persistence
- Single-writer SQLite only in practice; PostgreSQL backend exists as an
  abstraction but is not usable without a driver.
- No migration framework tested.

## Release
- No release cut. v1.0 not justified.
