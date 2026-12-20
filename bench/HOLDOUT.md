# Frozen holdout corpus v1

> **Audit note (issue #92).** Holdout v1 is not independent evidence. `jsonparse` was observed to be rejected (`callee_retains`) and a typed-reuse rule was then changed until it transformed (BASE-001, PERF-003). `bench/jsondecode` is labelled holdout in `RESULTS-typed.md` but is not in `holdout-v1.json`. The `mutablecache` 2.9x speedup below bundles removal of a `map` with allocation reuse; a map-preserving hand version gives 15% (PERF-006). Stock-against-overlay binaries carry about a 10% layout effect, so smaller differences are not attributable to a transformation (PERF-008). See [`docs/audit/performance.md`](../docs/audit/performance.md). A fresh holdout (v2) must be frozen before any further rule change; the criteria are in [`docs/audit/decision.md`](../docs/audit/decision.md). Also, the sentence below that "Alloy-generated reclamation does not exist yet" is out of date: `golife reuse` exists and the results are in `bench/RESULTS-*.md`.

Frozen on 2026-12-19 when the workloads were introduced. The holdout
workloads are not to be used for tuning inference rules before their
results are recorded; `bytepipeline` remains the public development
workload.

| Workload | Pattern | Frozen configuration |
|---|---|---|
| `bench/jsonparse` | Nested allocations returned as a tree | `-comments=50 -n=20000`, modes `stock` and `hand-reuse` |
| `bench/mutablecache` | Long-lived mutable cache with eviction by slot reuse | 1024 slots × 64-byte values, `-n=200000`, modes `stock` and `hand-reuse` |

Machine-readable manifest: `bench/holdout-v1.json`.

Reproduce a single mode with:

```sh
go build -o /tmp/jsonparse ./bench/jsonparse
/tmp/jsonparse -mode=stock -n=20000 -comments=50
/tmp/jsonparse -mode=hand-reuse -n=20000 -comments=50

go build -o /tmp/mutablecache ./bench/mutablecache
/tmp/mutablecache -mode=stock -n=200000
/tmp/mutablecache -mode=hand-reuse -n=200000
```

Each runner prints the Go version, `GOMAXPROCS`, `GOGC`, wall time,
ops/s, checksum (modes must agree), live heap, allocs/op and
bytes/op. Equivalent outputs are pinned by each workload's
`main_test.go`.

## Initial hand-reuse proxy trial

Seven alternating stock/hand-reuse pairs per workload were run
locally on 2026-12-19 (go1.27.5, linux/amd64, GOMAXPROCS=6, default
GC). Using the median paired ops/s ratio as CPU/op improvement:

- `jsonparse`: hand-reuse median paired speedup ≈1.11× (≈9.6% lower
  CPU/op), just below the 10% threshold. Checksums matched
  (168140000); bytes/op fell from ≈6883 to ≈497.
- `mutablecache`: hand-reuse median paired speedup ≈2.9× (≈66% lower
  CPU/op), above the threshold. Checksums matched (8421376);
  bytes/op fell from ≈64.4 to ≈0.3.

Peak RSS was not measured by these runners. Because the JSON
workload does not clear the CPU threshold in this trial and
Alloy-generated reclamation does not exist yet, the §07 backend
investment criteria are **not established** across two workloads at
this point—only the finite cache pattern clears its proxy threshold.
