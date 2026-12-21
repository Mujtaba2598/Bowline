# Phase 8 — Performance Report

Environment:
- Go 1.27.5
- linux/amd64
- Hardware: AMD EPYC 7402 24-Core Processor (from benchmark output)
- Command: `go test -bench=. -benchmem -count=1 ./pkg/...`

## Scheduling placement engine

BenchmarkPlacement: ~472005 ops/sec, ~2678 ns/op, ~744 B/op, ~19 allocs/op
(on a single-node, single-workload input; real scheduling loops process
many pending allocations and many nodes).

BenchmarkAccountantReserve: ~10047741 ops/sec, ~123 ns/op, 0 B/op, 0 allocs/op.

These numbers are one snapshot on one machine and must not be treated as
representative of production. No comparison to previous releases is
available here.

## Interpretation

- Placement engine allocation count (~19) and bytes (~744) per decision
  are modest for the tested input.
- Accountant reserve is allocation-free.
- No optimization work performed; no performance regression test
  baseline established.

## Notes

- Benchmark input is minimal (one node, one workload). Real scheduling
  batches many pending allocations.
- Intelligence and securitypolicy/secureconfig packages have no
  benchmarks in this phase; their unit tests run fast.
- No end-to-end latency measurement under load performed.
