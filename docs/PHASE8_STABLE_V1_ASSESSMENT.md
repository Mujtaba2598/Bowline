# Phase 8 — Stable v1.0 Assessment

Recommendation: DO NOT CUT v1.0.

Reasoning:
- The system has a coherent core and a real-agent lifecycle test, but
  key production expectations are not met.
- Strict isolation is not implemented; strict mode fails closed with an
  explicit error. This is honest, but not "container-grade isolation".
- High availability (multi-instance, PostgreSQL-backed lease) is not
  wired and cannot be validated here.
- The PostgreSQL persistence backend cannot be used because the driver
  is not in go.mod and go.mod/go.sum cannot be modified under the
  file-preservation rule.
- Phase 7 and Phase 8 security packages are additive and not integrated
  into the execution path; they do not yet protect existing APIs,
  controllers, runtimes, or workloads.
- No production runbook, upgrade/rollback validation, or disaster
  recovery test exists.
- No measured accuracy for intelligence features is published; they are
  heuristic.

If a release is desired, cut v0.1.0 or a pre-release and document the
open items explicitly. v1.0 should wait until at least:
- strict isolation implementation or an explicit decision not to provide it
- HA wiring and validation, or an explicit single-instance product stance
- persistence backend decision (SQLite-only or PostgreSQL wired)
- security-foundation integration or explicit deferral
- backup/restore validation
- operational runbook

No release has been created, published, or pushed in this phase.
