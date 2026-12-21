# Phase 5 — Distributed Scheduling and Multi-Node Architecture

## Boundaries

New additive packages:
- `pkg/scheduling` — resource accounting, placement engine, idempotency, concurrency safety.
- `pkg/nodehealth` — node health state machine.
- `pkg/controllerownership` — leader guards with fencing tokens.
- `pkg/workloadrecovery` — recovery decisions respecting stateful workloads.
- `pkg/eventreliability` — idempotent event consumer.
- `pkg/observability` — metrics registry.

Existing scheduler (`pkg/scheduler`) is reused, not duplicated.

## Resource accounting

`ResourceAccountant` tracks capacity/used/reserved per node with a mutex.
Reserve checks capacity against used+reserved. Commit converts reservation
to used. Release frees used. CancelReservation frees reserved.

## Placement safety

`Engine.Place` serializes decisions with a mutex and caches by idempotency
key. `Simulate` provides dry-run placement.

## Controller ownership

`Guard` wraps `pkg/ha.Manager`. Operations call `CheckFencing` to reject
stale tokens and non-leaders.

## Node health

States: Ready, NotReady, Unknown, Draining, Terminating.
Explicit transition table prevents invalid transitions.

## Workload recovery

Distinguishes desired/observed/allocated/actual. Stateful workloads are
never auto-rescheduled; they wait or restart in place.

## Event reliability

At-least-once delivery with idempotent consumer tracking processed IDs.

## Known integration gaps

Integration into existing runtime/controllers requires modifying existing
files (documented in docs/ISOLATION_INTEGRATION.md pattern). Not applied.