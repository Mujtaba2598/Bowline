# Phase 5 — Operations Guide

## Leader election

Use `pkg/ha` or `pkg/controllerownership`. Each control-plane instance has a
unique owner ID. Only the leader runs protected operations. Check fencing
tokens before writes.

## Node health

Configure heartbeat interval and failure threshold. Transitions follow
`pkg/nodehealth`. A node that misses heartbeats becomes NotReady; it is not
deleted automatically.

## Workload recovery

Stateless workloads may be rescheduled after node failure. Stateful
workloads wait for node recovery or restart in place. Never auto-reschedule
stateful workloads.

## Events

Delivery is at-least-once. Consumers must be idempotent using
`pkg/eventreliability`.

## Metrics

Use `pkg/observability` registry with low-cardinality names such as
`sched_attempts_total`, `sched_failures_total`, `node_transitions_total`.

## Limitations

- New packages are not yet wired into existing controllers/runtime.
- PostgreSQL multi-instance HA not verified (no PostgreSQL in this VM).
- SQLite tests do not prove PostgreSQL behavior.