# Issue #44 results: analyser-driven reclamation evaluated

> **Audit note (issue #92).** Methodology caveats from the independent review apply to every ratio and interval here: the confidence intervals are percentile bootstraps of 10 to 12 pairs and are much narrower than the between-session uncertainty (PERF-002); "transformed bytes" is an upper bound on removed bytes (PERF-001); stock and overlay-built binaries differ by about 10% in layout (PERF-008); the holdouts are contaminated (BASE-001, PERF-003). The recorded httpreq 0.888 CPU ratio did not reproduce (0.934 [0.930, 0.939] in a quiet session; about 6.6%), and `compress` is about 2%. After the audit fixes `compress` and `httpreq` have no transformable site. See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Compares the analyser-plan engine (`golife reuse -engine=plan`, **E**) with the
legacy transformer (`-engine=legacy`, **F**), stock (**A**), tuned GC (**B**) and
the hand-written reuse (**C**) on the frozen v2 workloads, and reports the
holdout workloads' analysis. Raw runs, coverage JSON/text, plan reports, native
plan verification and timings are in `bench/results/v3/<workload>/`.

Environment: Go 1.27.5, linux/amd64, 6 CPUs, `GOMAXPROCS=2`, default `GOGC`
(B: 400), seed 1, 10 randomised pairs, `-trust-io-contract` for E and F (the
httpreq and compress sites carry the `io_no_retain` assumption). Reproduce with
`GOMAXPROCS=2 OPS=<n> REUSE_FLAGS=-trust-io-contract bench/reproduce.sh <workload> 10 <outdir>`
(ops: reusebuf 5000, httpreq 5000, compress 3000, pprofparse 1500).

## Allocation-weighted pipeline

Share of the whole allocation profile (exact, rate 1; matches runtime totals).
Stages narrow left to right. "Conditional" rests on the listed trusted
assumption, not on proof; "native observed" is evidence from executed paths and
does not discharge any obligation.

| Workload | Understood | Lifetime inferred | Static (no assumptions) | Conditional | Eligible without / with assumptions | Native observed | Transformed |
|---|---:|---:|---:|---:|---|---|---:|
| reusebuf | 100% | 100% | 100% | 0% | 100% / – | clean (static) | 99.97% |
| httpreq | 60.8% | 60.8% | 0% | 60.8% | 0% / 60.8% | clean (conditional) | 60.8% |
| compress | 99.4% | 99.4% | 0% | 99.4% | 0% / 99.4% | clean (conditional) | 99.4% |
| pprofparse | 0% | 0% | 0% | 0% | 0% / 0% | not run | 0% |

httpreq's remaining 39.2% and pprofparse's allocation are unattributed
(runtime/library samples), so the pipeline's baseline row is below 100%: it
reports what the analysis could see, bounds as in `coverage.json`.

Compared with the issue #20 result (analyser verified byte coverage 0% on all
four), the reusebuf buffer is now **statically satisfied by the analyser**
(per-iteration lifetime with `copy` full-overwrite), so its transformation no
longer rests on the transformer's own escape rules alone. httpreq and compress
still depend on the io no-retain contract and are reported as conditional.

Rejections of the rest are reported per site with the issue §8 categories
(`coverage -pipeline`): mostly `unresolved_backing_storage` (maps, appends,
returned structures) and `loop_carried_alias`, `unknown_call_effect`.

## Paired measurements (ratio to stock; below 1 is lower; 95% CI)

| Workload | Engine | CPU/op | p99 | allocs/op | bytes/op | peak RSS |
|---|---|---:|---:|---:|---:|---:|
| reusebuf | plan | 0.893 [0.884, 0.897] | 0.858 | 0.075 | 0.116 | 0.988 |
| reusebuf | legacy | 0.891 [0.886, 0.894] | 0.831 | 0.075 | 0.116 | 0.985 |
| httpreq | plan | 0.907 [0.872, 0.940] | 0.885 | 0.959 | 0.586 | 1.006 |
| httpreq | legacy | 0.953 [0.898, 0.978] | 0.929 | 0.959 | 0.586 | 1.014 |
| compress | plan | 0.990 [0.961, 1.010] | 0.985 | 0.503 | 0.556 | 0.983 |
| compress | legacy | 0.983 [0.963, 1.124] | 1.005 | 0.502 | 0.556 | 0.988 |

Reading: the plan engine produces the same rewrite as the legacy transformer on
these workloads (identical allocs/op and bytes/op); CPU differences between E
and F are within their overlapping intervals. The reusebuf gain (≈11% CPU,
≈92% fewer allocations) reproduces the hand-written reuse (C: 0.886). httpreq's
CPU gain is the least stable figure (the issue #20 reproduction check already
found an earlier httpreq gain did not reproduce); treat it as unproven. compress
shows no CPU change; its savings are allocations and bytes. Peak RSS does not
improve materially anywhere.

Analysis and transformation time (min of 3, includes package load): reusebuf
analyse 1.2 s, reuse(plan) 1.6 s, reuse(legacy) 1.1 s; httpreq 3.3/4.3/2.9 s;
compress 1.9/2.2/1.9 s. The plan engine costs roughly 0.4–1.4 s more than
legacy because it runs the per-iteration analysis and builds plans.

## Native plan verification

`golife run -shadow=native -plan=reclaim` (reduced workload size, `-ops=20`):

- reusebuf: 1280 generations of the buffer site, plan `observed_clean` (static: satisfied).
- httpreq: 320 generations, `observed_clean` (static: conditional, assumption `io_no_retain`; the assumption is not discharged).
- compress: 80 generations of the buffer site, `observed_clean` (static: conditional, `io_no_retain`). The first v3 run could not verify it: the instrumenter placed a function-scope release after a trailing `return` (non-compiling output), and the loop body ends in an `if`, which had no release point. Both are fixed (release before the return; compound final statements release at the end of the body) and `native-plans.json` for compress was regenerated afterwards. A second plan site in `buildBlocks` (an `append` growth, not a `make`) is `not_executed`: the instrumenter has no allocation event there.
- pprofparse: no buffer-reuse plan to verify.

Each native run also reports three `unknown_access` events for accesses
through values the instrumentation never saw allocated; these are coverage
noise about untracked values, not violations of a plan (every plan site shows
zero violations).

Seeded invalid plans (early release, forced reuse of a loop-carried alias, a
buffer a goroutine still reads) are detected by the fixtures in
`testdata/native_reclaim_*` and `cmd/golife/native_reclaim_test.go`.

## Holdout (analysis only)

jsonparse and mutablecache are returned-structure and long-lived-slot
workloads outside the transformer's scope; by design nothing is transformed:
jsonparse 0 transformed (one plan-eligible site the backend declines, see
below), mutablecache 0 transformed (map store: `unresolved_backing_storage`).
Both retain ordinary Go allocation. Plan and legacy engines agree.

## Limitations observed

- Plan-eligible but untransformed sites exist (compress, jsonparse: one each,
  0 profiled bytes): the backend's own semantic checks
  remain independent of the plan, so some plan-eligible sites are not rewritten.
  The pipeline lists them as `eligible_not_transformed` rather than hiding them;
  the specific backend reason for these two sites was not investigated.
- The conditional sites are only as good as the io no-retain contract.
- Native evidence needs the instrumenter to support the package's code shapes;
  release at the end of the body covers loop bodies ending in compound
  statements, but a `continue` before the end skips that release (the object
  is then simply not observed as released, never a false violation).
- Measurements are on four small synthetic workloads; the frozen holdout does
  not exercise the transformer.
