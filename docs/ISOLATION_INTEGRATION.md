# Isolation Integration Requirements

The new `pkg/isolation` package is additive. Integrating it into the existing
process runtime would require modifying these existing files (not done):

- `pkg/runtime/runtime.go` — add isolation config to `Spec`.
- `pkg/runtime/process.go` — call `isolation.Apply` before start and
  `isolation.ApplyLimits` after start; handle errors.
- `internal/agent/agent.go` — pass isolation level from workload/agent config.
- `internal/controllers/allocation.go` — propagate isolation settings.
- `api/v1/types.go` — add isolation fields to workload spec.
- `pkg/validation/validation.go` — validate isolation levels.

Current strict mode in `pkg/runtime` (Phase 2) remains fail-closed. The new
package provides real namespace isolation on Linux via `unshare`.