# bench — synthetic workloads and the measurement protocol

`bytepipeline` is a deterministic workload runner (no network, fixed
sizes) comparing three shapes over identical payloads:

- `sequential` — build + checksum in the calling goroutine
- `spawn-scalar-out` — build, `go consume`, scalar byte back on a channel
- `channel-transfer` — build, slice over a channel to a 4-worker pool

Two further deterministic runners represent substantially different
ownership patterns and each includes a hand-reuse control whose output
is test-pinned to the stock mode:

- `jsonparse` — nested allocations returned as a tree; stock allocates
  a fresh document per operation, hand-reuse reuses input/document buffers.
- `mutablecache` — long-lived cache entries; stock allocates a fresh
  value per put, hand-reuse reuses fixed slot buffers.

`jsonparse` and `mutablecache` are the frozen holdout v1 corpus (see
`HOLDOUT.md` and `holdout-v1.json`). Do not tune inference rules
against them before recording an evaluation.

```sh
go run ./bench/bytepipeline -n=20000 -size=4096
# vary -size over 64, 4096, 1048576 to separate bookkeeping from bandwidth
```

Each line reports wall time, ops/s, a checksum (all modes must agree),
live heap and total allocated bytes for the mode. This runner exists so
paired trials are reproducible; it makes **no** performance claim.

## Protocol for any future claim (design §06/§07)

1. Pin toolchain, flags, CPU quota, memory limit, worker count and
   input seed. Freeze a holdout set before tuning rules.
2. Baselines: stock Go defaults, then tuned stock Go at the same
   memory budget. A bounded GC-disabled run is diagnostic only.
3. Compare ordinary builds to instrumented builds for checking
   overhead; measure speedups only on uninstrumented release builds
   once actual reclamation exists (it does not yet — golife is
   analysis-only).
4. Report allocation sites, objects and bytes separately; checked
   bytes ÷ *all* baseline heap bytes in the same interval; pointer-
   scannable live bytes separately; ambiguous/unmatched bytes
   explicitly. Use `-gcflags=-m` escape diagnostics and allocation
   profiles as separate evidence, matched with inlining context.
5. Paired randomized trials (start: 10 pairs/configuration), CPU per
   completed operation, throughput, peak RSS, steady-state live
   bytes, build cost, binary size. Latency claims need fixed offered
   load and tail intervals — microbenchmarks alone cannot establish
   p99.
6. Decision thresholds (investment criteria, not correctness): proceed
   to a restricted backend only if checked sites materially affect
   the workload and the hand-reuse control beats tuned Go by ≥10%
   CPU/op or ≥20% peak RSS with no meaningful tail regression, on at
   least two distinct workloads. Otherwise continue analysis (rank
   unknown reasons by recoverable cost), pivot to regions/reference
   counting as separate experiments, or keep the tracing fallback
   and record that the strict goal remains unmet.
