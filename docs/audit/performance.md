# Audit §12: performance and experimental methodology

Issue #92, section 12 (performance specialist). Pinned revision `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`, go1.27.5 linux/amd64, Intel i5-8600 (6 cores, no SMT), CPU governor `powersave` (not pinned), Linux 7.3.6.

## 1. Scope and method

Reviewed: `bench/RESULTS-v2.md`, `RESULTS-v3.md`, `RESULTS-DEPS.md`, `RESULTS-regions.md`, `RESULTS-append.md`, `RESULTS-slots.md`, `RESULTS-typed.md`, `RESULTS-provenance.md`, `HOLDOUT.md`, `holdout-v1.json`, `WORKLOADS-*.md`, `bench/results/**`, `bench/reproduce.sh`, `bench/eval-*.sh`, `bench/pair`, `bench/internal/measure`, `internal/coverage`, `internal/attribution`, and `git log` on `bench/`.

Independent reproduction used the repo's own scripts where they exist (`bench/reproduce.sh`, `bench/pair`). Where a recorded result came from an ad hoc script (append, slots), I wrote an interleaved, order-randomised driver (`testdata/perf/scripts/drv.py`). All comparisons are paired, order-randomised, 10-20 pairs, `GOMAXPROCS=2`. My CIs are t intervals on log paired ratios; I also report the harness's percentile bootstrap for comparison. A speedup is claimed only if the 95% CI excludes 1.

Load protocol. Other reviewers shared the 6-core machine. Load averages are in `testdata/perf/log*.txt`:

| batch | load avg at start | status |
|---|---|---|
| reusebuf, httpreq (20 pairs) | 0.9 -> 3.7 | collected under load |
| typed corpus, 6 workloads (20 pairs) | 3.5 -> 1.8 | collected under load (first four workloads), then lighter |
| append and slot drivers (15 pairs) | 1.8 -> 1.5 | near the 1.5 limit |
| httpreq rerun (20 pairs) | 0.6 -> 1.2 | quiet |
| compress (10 pairs), mutablecache/mapcache control | 1.1 and 0.7 | quiet |

Raw data and scripts: `docs/audit/testdata/perf/`. Finding reproducers: `docs/audit/testdata/PERF-00N/`.

Evidence classes used below are the issue's (Implemented, Tested, Observed, and so on). Every performance number in the repo is "Observed" on one machine; none is "established" in a statistical sense beyond that machine and session.

## 2. 12.1 Reproducibility

| Item | State at the pinned revision | Evidence |
|---|---|---|
| Toolchain | `go 1.27.5` in `go.mod`; version printed in each `raw.json`. No checksum of the toolchain, no `GOTOOLCHAIN=local` guard. | `go.mod:3`, `bench/pair/main.go:121` |
| One-command rerun | Works. `bench/reproduce.sh <workload> <pairs> <outdir>` ran end to end for reusebuf, httpreq and compress at the pinned revision with no manual steps. | my runs |
| CPU allocation / GOMAXPROCS | Not set by the script (doc says "pin first"). v2/v3 raw files record `GOMAXPROCS=2`; typed and slot/append evaluations ran with it unset (6). No cpuset, no governor pinning, no frequency or turbo capture. Governor here is `powersave`. | `bench/results/typed/*/raw.json` (`gomaxprocs_env` empty), `environment.txt` |
| GOGC / GOMEMLIMIT | Recorded (empty = default). GOMEMLIMIT is never set anywhere; no memory-pressure experiment exists. | `RESULTS-v2.md:9`, `grep GOMEMLIMIT bench` |
| Seeds | Input seed fixed (`SEED=1`) and trial order seeded (`bench/pair/main.go:89`). Only one input seed per workload, so input variance is not sampled. | `reproduce.sh:22` |
| Revision capture | `git rev-parse HEAD` only; no dirty-tree flag, no hash of the overlay or generated source. | `bench/pair/main.go:135` |
| Trial design | One fresh process per trial, order randomised within each pair, checksum equality enforced per pair (void on mismatch). This is sound. No warm-up trial is discarded; each process does one `runtime.GC()` before timing. | `bench/pair/main.go:87-118`, `measure.go:123` |
| Trial independence | Trials are independent processes, but all share machine state; the harness does not record load, temperature or frequency. | |
| Sample size | 10-12 pairs (v2/v3/typed), 3 unrandomised repetitions (slots, append, regions: "not a statistical protocol", stated in each doc). Typed trials last 46-324 ms, 4-13 ms for mutablecache. | `RESULTS-slots.md:3`, `RESULTS-append.md:3`, `typed-*.json` |
| Statistics | Median of paired ratios, percentile bootstrap CI of the median over 10-12 values. See PERF-002. | `bench/pair/main.go:224` |
| Peak RSS | `ru_maxrss` of the whole process including setup. For typed workloads the absolute difference is about 4 MB (8.2 MB -> 4.5 MB) at the GC minimum heap, so the "0.5x" ratio is not a footprint claim. See PERF-009. | `measure.go:77`, `typed-recscalar.json` |
| CPU/op | `getrusage` user+sys delta of the process, includes GC worker threads. Good. | `measure.go:74-78` |
| Tail latency | Per-operation (or per-batch of 100) latencies from an unloaded closed loop. RESULTS-v2 correctly says latency claims need fixed offered load; none was done. p99/p99.9 ratios are batch-latency percentiles over 2000-5000 ops. | `README.md` protocol item 5 |
| Output equivalence | Checksum gate in `bench/pair` (`main.go:100-118`) and `-mode` checksums in slots/append raw files. | positive control |
| Instrumentation overhead | Timed runs are uninstrumented release builds; native instrumentation only on separate `-ops=20` runs. | `reproduce.sh:41` |
| Compilation overhead | Analysis/transform wall time is reported (min of 3 including package load). Only reuse/analysis cost, not build cost, except typed (`build.json`). | |
| Dependency versions | pprofparse pins `google/pprof` through `go.sum`; stdlib versions follow the toolchain. | `WORKLOADS-v2.md` |
| Coverage run vs timed run | The allocation profile run is a separate run with hard-coded `-ops=2000` while the timed run uses `OPS` (3000-5000), so coverage shares assume the allocation mix is independent of run length (setup allocations weigh more in the shorter run). | `reproduce.sh:36` |

Conclusion for 12.1: the claims that have a `reproduce.sh`/`eval-typed.sh` path (v2, v3, typed) are re-runnable. The append, slots, regions and holdout timing claims were produced by shell loops without pairing, randomisation or CIs (documented as such) and cannot be re-derived as statistical statements; I re-ran several with the interleaved driver (section 5).

## 3. 12.2 Allocation attribution

Code: `internal/attribution/attribution.go` (leaf-frame class placement), `internal/coverage/coverage.go:473-560` (`attributeProfile`), `internal/coverage/pipeline.go` (funnel).

| Requirement | Verdict | Evidence |
|---|---|---|
| Transformed bytes vs eliminated bytes | **Gap.** "Transformed" is profiled bytes at a rewritten site in the stock run; it is not bytes removed. Documents report bytes/op separately but never reconcile the two; compress is 99.5% transformed and 44% eliminated. | PERF-001 |
| Checked vs observed coverage | Separate: `checked` category, `native_observed_*` stages labelled "evidence, not proof" (`pipeline.go:166-167`). Positive. | read, `coverage.txt` |
| Conditional eligibility separate | `conditional_obligations`, `transformation_eligible_with_assumptions` stages. Positive. | `pipeline.go` stages |
| Unmatched stays in denominator | Yes: shares are over the whole profile (`pipeline.go:150`); `[low, high]` bounds add unmatched and ambiguous bytes (`coverage.go:324`). My httpreq run reports 60.8% with bounds [60.8%, 100%]. Positive. | `testdata/perf/httpreq/coverage.txt` |
| Ambiguous attribution preserved | Yes for allocation sites sharing function and line: key is `function|file|line` without column, so two sites on one line are reported ambiguous (3,072,000 B in my probe) rather than split. | PERF-004 probe |
| Inlining double counting | None found. Each sample lands on one key (innermost inlined frame) and `index[key]` is de-duplicated (`coverage.go:493-503`); a sample matches 0, 1 or many sites and is added once. Class totals in `attribution` sum to the total by construction. | probe, `coverage.go:528-559` |
| Stack allocations excluded | Only with `-escape`: `compilerKeepsOnStack` needs compiler diagnostics. Without `-escape` a stack-allocated `ssa.Alloc` is still `Heap` by the SSA flag. Stack sites have zero profile bytes anyway, so byte shares are unaffected; site-count coverage is. The reproduce script passes `-escape=auto`. | `coverage.go:268` |
| Profile sampling uncertainty | **Gap.** Any pprof file is accepted; no check of `Period`/sampling rate, no interval. The experiments rely on `MemProfileRate=1` set inside the workload and a `runtime/metrics` ratio of 1.00, which is only verified when `-runtime-metrics` is passed. | PERF-004 |
| Single-input measurements not general | Documents say "one run, one seed" (`RESULTS-DEPS.md:5,166`). The pipeline report prints no such caveat. 8-workload corpus is small and author-written. | |

What the denominator actually is: the profile total (matches `runtime/metrics` to within 0.3% in v3: reusebuf 0.9998, httpreq 0.9997, compress 1.003, pprofparse 1.0002, per `bench/results/v3/*/coverage.json`).

## 4. 12.3 Representativeness

1. Workloads were written for the transformation. The reuse transformer (#38, `99383ff`) predates the "frozen" v2 set (#41, `bb4d1eb`); reusebuf is the development workload; RESULTS-v2 says httpreq and compress "were written with a loop-local byte buffer in mind". `bench/appendgrow` was built because "none of the eight workloads" has application append growth (`RESULTS-append.md:36`); `bench/slotcache` is "structurally equivalent" to mutablecache because Alloy could not rewrite the original (`RESULTS-slots.md:5`); `bench/typedreuse` is a staged corpus built for #78. Gains on those are best-case gains on the target pattern, which the documents mostly acknowledge; the mix of patterns in real programs is not measured.
2. Holdout independence. `git log -- bench/jsonparse bench/mutablecache bench/holdout-v1.json bench/HOLDOUT.md` shows one commit (`100742c`, 2026-12-19): the workloads were not edited after freezing. The v2 and v3 results correctly report 0% transformable on both. However the typed-reuse work (#78) changed the analysis ("follow records into callees") specifically after the jsonparse site was rejected, then reported the result under "Holdout: bench/jsonparse (frozen, not tuned for)". See PERF-003.
3. Manual controls. Hand-reuse variants match generated code (E equals C within noise), so the generator is judged against the same idea. But the mutablecache control swaps a map for an array (PERF-006), and in compress the manual and generated variants both hoist only to the per-operation scope (PERF-001).
4. Gain from the intended optimisation. The overlay-built generated binary differs in code layout from the stock binary. RESULTS-slots reports a 10% slowdown on an unchanged workload (mapcache); I reproduced it (1.109 [1.097, 1.122]). Any gain below about 10% between differently built binaries is confounded (PERF-008).
5. Retained capacity. Reported honestly where measured (RESULTS-slots section 3, RESULTS-typed retention table, mutablecache heapAlloc 0.7-1.2 MB stock vs 2.7-2.9 MB manual in `jsonparse-holdout.txt`), but peak RSS is measured with whole-process `ru_maxrss` on tiny heaps.
6. Memory pressure. No GOMEMLIMIT or constrained-heap experiment exists; "tuned GC" (GOGC=400) is the only memory-budget comparator and it is not matched in memory to the reuse variant (it uses 1.7-2.3x the RSS by design).
7. Single machine, single toolchain, single seed.

## 5. 12.4 Independent reproduction

Conventions: ratio = generated (or other) / stock, below 1 is lower. Recorded values are from the cited document; mine are `testdata/perf/analysis-paired.txt` (t95 on log ratios). "Load" marks the batch.

| # | Claim (source) | Recorded | Reproduced (mine) | Class |
|---|---|---|---|---|
| 1 | reusebuf generated CPU/op (RESULTS-v2:56; v3) | 0.874 [0.844, 0.901]; v3 0.893 | 0.886 [0.852, 0.922] (load) | **Reproduced.** The upper bound 0.922 does not support "at least 10%" at 95%. |
| 2 | reusebuf p99, bytes/op, RSS | 0.816, 0.116, 0.983 | 0.828 [0.790, 0.869], 0.116, 0.978 [0.968, 0.988] | Reproduced |
| 3 | httpreq generated CPU/op, recorded run (RESULTS-v2:56) | 0.888 [0.849, 0.925] | 0.934 [0.904, 0.966] (load); 0.934 [0.930, 0.939] (quiet, 20 pairs) | **Not reproduced** (my quiet CI excludes 0.888 and the 0.925 upper bound). |
| 4 | httpreq revised estimate "about 7%" (RESULTS-v2 reproduction check) | 0.929 [0.925, 0.937] | 0.934 [0.930, 0.939] | Reproduced. The gain is real, about 6.6%, and below the 10% criterion. |
| 5 | httpreq p99 | 0.803 / rerun 0.882 | 0.918 [0.902, 0.934] quiet; 0.880 [0.808, 0.958] loaded | Direction reproduced; magnitude varies by session |
| 6 | httpreq tuned-GC CPU (RESULTS-v2:48: "-10.6%") | 0.894 [0.884, 0.968]; rerun 0.943 | 0.956 [0.952, 0.960] quiet; 0.962 [0.923, 1.004] loaded | Not reproduced at 10%; a 4% gain reproduces. RSS +76% reproduced (1.758 [1.745, 1.772]) |
| 7 | httpreq RSS unchanged | 0.996 | 1.012 [1.005, 1.019] quiet | Reproduced (no benefit; a 1% increase) |
| 8 | compress CPU/op (RESULTS-v2) | 0.984 [0.976, 0.992] | 0.978 [0.970, 0.986] | Reproduced (2%) |
| 9 | compress bytes/op | 0.556 | 0.556 | Reproduced exactly |
| 10 | typed recslices wall (RESULTS-typed) | 0.72 [0.71, 0.74] | 0.734 [0.722, 0.747] (load) | Reproduced |
| 11 | typed typedslice wall | 0.54 [0.51, 0.57]; p99 0.19 | 0.665 [0.651, 0.679]; p99 0.355 [0.330, 0.381] | Direction reproduced; **magnitude not reproduced** (recorded 46% -> 33%). |
| 12 | typed nested wall | 0.91 [0.86, 0.94] | 0.928 [0.921, 0.935] | Reproduced |
| 13 | typed recscalar wall ("near the noise floor") | 0.97 [0.94, 0.99] | 0.948 [0.916, 0.982] | Reproduced, small (about 5%); excludes 1 narrowly; within the 10% layout confound (PERF-008) |
| 14 | typed recstrings wall | 0.92 [0.90, 0.95] | 0.956 [0.918, 0.995] | **Inconclusive** (CI upper bound 0.995, point estimate differs from recorded) |
| 15 | typed recptrs wall "indistinguishable from stock" | 1.01 [0.97, 1.03] | 0.992 [0.963, 1.022] | Reproduced (null). Allocation/bytes 0.80 reproduced |
| 16 | typed generated equals manual | within CIs | all six workloads: generated CI overlaps manual | Reproduced |
| 17 | typed peak RSS 0.5x for scalar/string/slice records | 0.51 | 0.559 [0.521, 0.600] (8.2 MB -> 4.5 MB) | Reproduced as a ratio; not a footprint claim (PERF-009) |
| 18 | append concat, generated vs stock wall (RESULTS-append: 191-196 ms vs 275-283 ms, about 31%) | 0.69 | 0.770 [0.755, 0.786]; manual 0.859 [0.837, 0.881] | Direction reproduced; magnitude about 23% not 31% |
| 19 | append logline wall (36-42 vs 57-59 ms) | about 0.65 | 0.651 [0.635, 0.668]; manual 0.715 | Reproduced |
| 20 | generated at least as fast as manual (append, slots uniform) | yes | alloy < hand for concat and logline (CIs disjoint); slots uniform 0.564 vs 0.542 (hand faster) | Mixed: append claim reproduced; "beats manual" does not hold for slots uniform in my run |
| 21 | slots uniform 2M wall (44-47 vs 79-83 ns/op, about 40%) | 0.55-0.60 | 0.564 [0.557, 0.572] | Reproduced |
| 22 | slots readheavy (about 11%) | 0.89 | 0.869 [0.853, 0.885] | Reproduced as a number, but **inconclusive as an effect of reuse** (below the 10% layout-artefact floor) |
| 23 | mapcache untouched control: generated binary 10% slower (RESULTS-slots:21) | 1.10 | 1.109 [1.097, 1.122] | Reproduced (an artefact unexplained by the transformation) |
| 24 | mutablecache hand-reuse 2.9x (HOLDOUT.md) | 2.9x | 2.6x (0.381 [0.364, 0.400]) | Reproduced as a number; attribution to reuse is wrong (PERF-006) |

Not re-run: pprofparse, jsondecode/slogbench/tmplrender/cliparse, regions, provenance, jsonparse holdout, native verification (`reproduce.sh` native step was invoked for reusebuf and httpreq with the default timeout and produced `native-plans.json`; not assessed here). Their documents either report no timing (attribution) or are marked non-statistical.

Variability observed: the quiet httpreq CI is 13x narrower than the loaded one for the same code (t95 width 0.009 vs 0.062). Typed slice ratios moved by 12 points against the recorded session. The recorded httpreq CPU gain moved from 0.888 to 0.934 across sessions.

Conclusions that stand: reusebuf byte reuse (about 11% CPU, 88% fewer bytes), httpreq (about 6.6% CPU, 41% fewer bytes, no RSS gain, no tail regression), typed slice reuse (large), nested/slice records (7-27%), array-slot reuse and append growth reuse (20-40% on workloads built for them), tuned GC trades RSS for 0-4% CPU. Conclusions needing qualification: the 10% CPU criterion is not met by any public workload (httpreq 6.6%, compress 2%); typed scalar/string gains; all numbers under 10% on separately built binaries. Withdraw or qualify: the recorded httpreq 0.888 (already flagged), tuned GC "-10.6%" on httpreq, typedslice 46%.

## 6. Findings

### 6.1 Confirmed

#### PERF-001
Severity: P2
Review area: 12.2 allocation attribution
Affected revision: 8025452
Affected files: `internal/coverage/pipeline.go` (stage `automatically_optimised`), `internal/coverage/coverage.go` (`transformed_byte_coverage`), `bench/RESULTS-v3.md`, `RESULTS-v2.md`
Summary: "Transformed bytes" (profiled bytes at a site the transformer rewrote) is reported next to results as if it were the share of allocation removed. It is an upper bound on the removable share.
Violated invariant: §12.2 "Transformed bytes are distinguished from eliminated bytes".
Minimal reproducer: `docs/audit/testdata/PERF-001/README.md` (`bench/reproduce.sh compress 10 ...`).
Expected behaviour: pipeline output states the eliminated share (or flags the gap), or the label says "bytes at rewritten sites".
Actual behaviour (my runs, paired bytes/op): reusebuf transformed 99.97% -> 88.4% eliminated; httpreq 60.8% -> 41.4%; compress 99.5% -> 44.4% (allocs/op 4.0 -> 2.0). Cause for compress: the generated storage variable is declared inside `compress()` (called once per operation), so only the inner block loop reuses it (`testdata/perf/compress/generated_main.go.txt:16`).
Evidence: `testdata/perf/compress/coverage.txt`, `summary.md`; v3 raw data agrees (`bench/results/v3/compress/raw.json`: bytes/op 87319 -> 48569).
Affected transformation strategies: byte-buffer reuse (`golife reuse`, plan and legacy engines).
Root cause: coverage counts the site's stock-run bytes; it has no model of how much the rewrite retains.
Recommended remediation: report "eliminated" as the measured paired bytes/op delta; have the pipeline output the hoisting scope of each rewrite; rename the stage.
Regression test: none needed in code; a docs check that every coverage table also carries bytes/op ratios.
Verification status: Confirmed.

#### PERF-002
Severity: P2
Review area: 12.1 statistical methodology
Affected files: `bench/pair/main.go:224` (`bootstrapMedian`), all CIs in RESULTS-v2/v3/typed
Summary: The 95% CI is a percentile bootstrap of the median of 10-12 paired ratios. With so few values the resample medians take few distinct values and the interval is much narrower than the true uncertainty, and it covers only within-session noise. Decision text relies on it (for example "CI upper bound 0.901 just misses").
Minimal reproducer: `docs/audit/testdata/PERF-002/README.md`; `python3 testdata/perf/scripts/an.py testdata/perf/httpreq/raw.json A-stock cpu_ns_per_op`.
Expected: an interval whose width reflects between-run and between-session variance, with a stated n.
Actual: on the loaded httpreq batch, harness-style bootstrap [0.923, 0.935] versus t interval [0.904, 0.966] (3.6x wider); recorded sessions gave 0.888 [0.849, 0.925] and then 0.929 [0.925, 0.937] for the same code: the second CI excludes the first point estimate.
Evidence: `testdata/perf/analysis-paired.txt`, `bench/results/v2/rerun/httpreq/summary.md`.
Affected strategies: all performance claims.
Root cause: small-n percentile bootstrap, single session per claim.
Recommended remediation: report a t or BCa interval on log ratios, require two sessions, and use at least 20 pairs for any threshold decision.
Verification status: Confirmed.

#### PERF-003
Severity: P2
Review area: 12.3 holdout independence
Affected files: `bench/RESULTS-typed.md` (section "Holdout: bench/jsonparse (frozen, not tuned for)"), `bench/HOLDOUT.md`, commit `d41e290`
Summary: The jsonparse holdout is described as "frozen, not tuned for", yet the same section says the site "was rejected (`callee_retains`); afterwards it transforms" after the "follow records into callees" change, whose commit message ends "the jsonparse holdout is transformed and measured". HOLDOUT.md says the corpus is "not to be used for tuning inference rules before their results are recorded"; the earlier results were recorded (RESULTS-v2: nothing transformable), so the rule is not literally broken, but the later improvement was made against an observed holdout failure, and the holdout is no longer independent evidence for typed reuse. The 6-7% jsonparse gain (ops/s 35188 -> 37658) is also reported without a CI, from eight fixed-order (stock, hand, alloy) runs.
Minimal reproducer: `git show d41e290 -- bench/RESULTS-typed.md | grep -n -i 'callee\|holdout'`; `bench/results/typed/jsonparse-holdout.txt`.
Expected: either the section says "tuned after observing" or a fresh holdout is frozen.
Actual: heading says not tuned for.
Evidence: commit message and diff above. jsonparse source itself was not edited after freeze (`git log` shows one commit).
Verification status: Confirmed (documentary). Remediation: re-label; freeze a new holdout (v2) before the next typed change; keep jsondecode as an example of honest negative reporting.

#### PERF-004
Severity: P2
Review area: 12.2 profile sampling uncertainty
Affected files: `internal/coverage/coverage.go:473` (`attributeProfile`), `internal/attribution/attribution.go` (`FromProfile`)
Summary: The tools accept any pprof allocation profile, including the default 512 KiB-rate sampled ones, and print byte shares and bounds as if exact. The profile's sampling period is ignored and no uncertainty is reported. Exactness in the published runs comes from `measure.Run` setting `MemProfileRate=1` and from an optional `-runtime-metrics` ratio.
Minimal reproducer: `docs/audit/testdata/PERF-004/main.go` (usage in its header): three default-rate profiles of the same program give 4,370 / 41,432 / 70,482 allocation objects and unmatched bytes of 7.9 / 8.9 / 9.5 MB, each reported by `golife coverage` with the same "[0.0%, ~50%]" bounds and no warning.
Expected: warn, or report an interval, when the profile period is not 1.
Verification status: Confirmed.

#### PERF-005
Severity: P3
Review area: 12.2 attribution completeness
Summary: Allocations in generic functions never match a site. `normalizeFunction` does not map pprof's `F[...]` to SSA's `F[int]`/`F[string]`, so those bytes (8,192,000 of 19.5 MB in the probe) fall in `unmatched/other`. This fails conservatively (they stay in the denominator) but is classed `other`, not "generic instantiation", and cannot be improved by analysis.
Reproducer: `docs/audit/testdata/PERF-004` (function `generic`); site list shows `generic[int]` and `generic[string]` with 0 bytes.
Verification status: Confirmed.

#### PERF-006
Severity: P2
Review area: 12.3 manual controls
Affected files: `bench/mutablecache/main.go`, `bench/HOLDOUT.md`, `bench/RESULTS-v2.md` ("1.11x and 2.9x are real")
Summary: stock mutablecache stores values in a `map[int][]byte`; hand-reuse stores them in a `[1024][]byte` array. The 2.9x speedup therefore bundles map removal with allocation reuse. A manual reuse that keeps the map gives 15% on the sibling slotcache `mapcache` workload.
Minimal reproducer and numbers: `docs/audit/testdata/PERF-006/README.md` (hand/stock 0.381 [0.364, 0.400]; map-preserving hand/stock 0.853 [0.840, 0.867]).
Impact: the holdout "proxy trial" that clears the 10% criterion (HOLDOUT.md) is not evidence of allocation-reuse benefit. RESULTS-slots section 4 states the right conclusion; HOLDOUT.md and RESULTS-v2 were not updated.
Verification status: Confirmed (different workloads for the two numbers; the code difference is unambiguous).

#### PERF-007
Severity: P3
Review area: 12.1 environment capture and protocol drift
Summary: (a) `raw.json` omits CPU model, governor, load, frequency; the machine here runs `powersave` with turbo, so cross-session drift is not diagnosable. The v2 rerun attributed a 5% shift to "machine state" without any captured state. (b) `GOMAXPROCS` differs between evaluations (2 for v2/v3, unset for typed, 6 for slots/holdout). (c) `eval-slots.sh`, `RESULTS-append.md`, `RESULTS-regions.md` use fixed-order loops (stock, tuned, hand, alloy) with three repetitions and report ranges. (d) revision capture has no dirty flag. (e) Several typed and holdout trials last 46-300 ms; mutablecache trials last 4-13 ms.
Evidence: `testdata/perf/environment.txt`, raw files cited in section 2.
Remediation: record `/proc/cpuinfo` model, governor, `uptime`, and `git status --porcelain` in `bench/pair` output; pin one `GOMAXPROCS` per protocol; ban unpaired timing tables from decision text.
Verification status: Confirmed.

#### PERF-008
Severity: P2
Review area: 12.3 gain from the intended optimisation
Summary: Differently built binaries (stock vs `go build -overlay`) carry a code-layout effect of about 10% that the repo has observed (`RESULTS-slots.md:21`, "cause not identified") and I reproduced (mapcache: 1.109 [1.097, 1.122], untouched code path). Gains below that size between a stock and a generated binary cannot be attributed to the transformation. Claims affected: typed scalar/string records (3-8%), slots readheavy (11%), httpreq (6.6%), compress (2%), jsonparse typed (6-7%). The only negative control in the typed corpus (`stackrec`, 1.01 [0.87, 1.18]) is too wide to bound the artefact.
Recommended remediation: add an untouched-workload control per build (a function-level A/A: same source built via an empty overlay), report the A/A ratio beside every generated-vs-stock ratio.
Evidence: `testdata/perf/append-slots-raw.json` (case `slots-mapcache(untouched control)`).
Verification status: Confirmed (artefact); its effect on the small claims is a Hypothesis (needs an A/A run).

#### PERF-009
Severity: P3
Review area: 12.3 memory claims
Summary: `RESULTS-typed.md` finding 3 says reuse "lowers peak RSS". On the typed workloads this is `ru_maxrss` of 200-300 ms processes whose stock RSS is 8-9 MB (4 MB higher than reuse, the GC's minimum heap), whereas RESULTS-v2 already withdrew an RSS claim for exactly this kind of artefact. Real RSS benefit (httpreq, reusebuf, compress) is 1.00 +/- 0.02.
Evidence: `testdata/perf/typed/typed-recscalar.json` (rss 8204 kB vs 4460 kB) and `analysis-paired.txt`.
Verification status: Confirmed.

### 6.2 Hypotheses

| ID | Severity | Concern | What would confirm |
|---|---|---|---|
| PERF-H1 | P3 | Coverage uses a 2000-op profile and a separate timed run of 3000-5000 ops; setup allocations (pre-`Run`) are scaled-sampled and weigh more in the short run, so shares may differ from the timed mix. v3 ratios of 0.9998-1.003 suggest the effect is below 0.3%. | Profile at the timed op count and compare shares. |
| PERF-H2 | P3 | `place()` in attribution assigns any package named `main` to an arbitrary main module when several exist (`attribution.go`, map iteration) | Analyse a workspace with two main modules. |
| PERF-H3 | P2 | A/A layout artefact (PERF-008) may account for the entire 3-5% typed scalar/string gains | Build stock via an empty overlay and compare paired. |
| PERF-H4 | P3 | Pipeline "primary reason" uses `Declines[0]` only (`pipeline.go:129`); multiple blockers per site are collapsed, so the ranking of reasons by bytes may misorder fix priorities (the output labels it "primary"). | Compare with full decline lists on pprofparse/cliparse. |

### 6.3 Positive controls

| Behaviour | Evidence |
|---|---|
| Unmatched and ambiguous bytes stay in the denominator and widen the bounds | `httpreq/coverage.txt`: 60.8%, bounds [60.8%, 100%]; PERF-004 probe |
| Two sites on one line are reported ambiguous, not double counted | probe: 3,072,000 ambiguous bytes, both sites 0 |
| Profile vs `runtime/metrics` totals cross-check | reusebuf 0.9998, httpreq 0.9997, compress 1.003 |
| Checksum equality enforced in every pair | `bench/pair/main.go:101` |
| Trial order randomised, process per trial | `main.go:89` |
| Retracted claims retracted in the text (REUSE.md RSS -50%, httpreq CPU 11%) | `RESULTS-v2.md` |
| Negative controls kept (stackrec, retained, mapcache, pprofparse) | RESULTS-typed, RESULTS-append, RESULTS-slots |
| Honest negative on holdouts in v2/v3 | `RESULTS-v2.md` Frozen holdouts |
| jsondecode not edited to fit | `RESULTS-typed.md` |
| Retained capacity disclosed | `RESULTS-slots.md` section 3, typed retention table |

## 7. Assessment

Demonstrated: automatic buffer, slice, record and slot reuse reproduces what the hand-written control does on workloads built for the pattern, with large allocation reductions and, for slice-bearing and slot-based workloads, 20-45% less wall time. Not demonstrated: that this generalises (no workload selected independently of the transformations; holdouts either untransformable or tuned after the fact), that gains under about 10% are caused by the transformation (build-layout confound), a peak-RSS benefit anywhere beyond tiny-heap artefacts, behaviour under memory pressure, or the 10% CPU criterion on any public workload (httpreq is 6.6%, compress 2%). The recorded decision "Continue research; no backend investment" is consistent with my reproduction; the decision-critical numbers (reusebuf about 11%, httpreq about 7%) reproduced.
