# Phase 7 — Integration Gaps

## Existing files requiring future changes

- `internal/server/*` — wire RBAC and policy evaluation into handlers.
- `internal/agent/agent.go` — apply secure config and policy.
- `pkg/runtime/*` — enforce security policy at runtime.
- `internal/controllers/*` — use controller ownership guards.
- `internal/automation/automation.go` — audit security events.
- `pkg/storage` — no changes needed for in-memory backends.

## Current state

New security packages are independent and not integrated. Existing APIs,
controllers, runtimes, and workload execution remain unprotected by these
packages until a reviewed integration phase.