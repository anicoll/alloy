# Issue #20 results: coverage, paired measurements and the §8 decision

> **Audit note (issue #92).** Methodology caveats from the independent review apply to every ratio and interval here: the confidence intervals are percentile bootstraps of 10 to 12 pairs and are much narrower than the between-session uncertainty (PERF-002); "transformed bytes" is an upper bound on removed bytes (PERF-001); stock and overlay-built binaries differ by about 10% in layout (PERF-008); the holdouts are contaminated (BASE-001, PERF-003). The recorded httpreq 0.888 CPU ratio did not reproduce (0.934 [0.930, 0.939] in a quiet session; about 6.6%), and `compress` is about 2%. After the audit fixes `compress` and `httpreq` have no transformable site. See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Supersedes the single-workload write-up in `bench/REUSE.md`, whose peak-RSS
figure (−50%) came from a different corpus size and **did not reproduce** on
the frozen v2 workloads (see below). The workload set was frozen in
`bench/WORKLOADS-v2.md` before these measurements.

Environment (pinned): Go 1.27.5, linux/amd64, 6 CPUs, `GOMAXPROCS=2`, default
`GOGC` for A/C/E, `GOGC=400` for B, no `GOMEMLIMIT`, seed 1, 12 randomised
pairs per workload, source revision recorded in each `raw.json`. Reproduce one
workload with
`GOMAXPROCS=2 OPS=<n> REUSE_FLAGS=-trust-io-contract bench/reproduce.sh <workload> 12 <outdir>`
(ops: reusebuf 5000, httpreq 5000, compress 3000, pprofparse 1500).
Raw runs, per-workload paired tables, coverage output and the transformer
report are in `bench/results/v2/`.

Baselines: **A** stock, **B** tuned GC (`GOGC=400`), **C** hand-written reuse,
**D** Alloy analysis (coverage, below), **E** `golife reuse` generated. C and
E are reported separately. `-trust-io-contract` was used for E: the sites that
need it carry an explicit assumption (below).

## Allocation-weighted coverage (D)

From an exact (rate 1) allocation profile of a separate run per workload; the
profile total matched `runtime/metrics` totals to 1.00 on bytes and objects in
every case (no sampling error to correct for). Shares are of baseline
allocated heap bytes.

| Workload | Transformed bytes | Unknown (analyser/transformer) bytes | Unmatched bytes | Bounds on transformed share |
|---|---:|---:|---:|---|
| reusebuf | 99.96% | 0.04% | 0.002% | [99.96%, 99.96%] |
| compress | 99.5% | 0.02% | 0.5% | [99.5%, 100%] |
| httpreq | 60.8% | 0.02% | 39.2% | [60.8%, 100%] |
| pprofparse | 0% | ~0% | 99.99% | [0%, 100%] |

The analyser's own candidate and checked byte coverage is **0%** on all four:
it cannot prove these loop-buffer sites (`copy` and dynamic callees are
unmodelled). Every transformed byte therefore rests on the transformer's own
escape rules, not on an analyser proof; verified byte coverage is 0%.

Unmatched bytes in `httpreq` (39%) are allocations made inside `net/http`
and `bufio`; in `pprofparse` all hot allocations are inside the pinned public
library, so ownership analysis of the application sees nothing. This is the
main finding for the approach: **where the cost lives in dependencies,
application-level analysis and transformation have no purchase**.

Unsupported patterns ranked by allocated bytes (non-transformed, non-stack
sites): in `reusebuf`, `compress` and `httpreq` the remaining unknown bytes are
below 0.1% of the total (`append_may_replace`, `interface_box`); the ranking
is informative only for `pprofparse`, where it is empty because the cost is
unmatched, not unsupported.

## Paired results (median paired ratio to A, 95% bootstrap CI)

| Workload | Config | CPU/op | p99 | p99.9 | Peak RSS | Bytes/op | GC cycles |
|---|---|---|---|---|---|---|---|
| reusebuf | B tuned GC | 0.994 [0.982, 1.066] | 0.990 | 0.881 | **2.27** | 1.00 | 0.25 |
| reusebuf | C hand | 0.877 [0.834, 0.895] | 0.832 | 0.700 | 0.989 | 0.116 | 0.11 |
| reusebuf | E generated | 0.874 [0.844, 0.901] | 0.816 | 0.706 | 0.983 | 0.116 | 0.11 |
| httpreq | B tuned GC | 0.894 [0.884, 0.968] | 0.738 | 0.866 | **1.73** | 1.00 | 0.22 |
| httpreq | C hand | 0.892 [0.823, 0.912] | 0.814 | 0.913 | 1.005 | 0.586 | 0.55 |
| httpreq | E generated | 0.888 [0.849, 0.925] | 0.803 | 0.875 | 0.996 | 0.586 | 0.55 |
| compress | B tuned GC | 0.991 [0.982, 0.998] | 0.936 | 0.963 | **2.04** | 1.00 | 0.19 |
| compress | C hand | 0.986 [0.979, 0.995] | 0.913 | 0.958 | 0.986 | 0.556 | 0.54 |
| compress | E generated | 0.984 [0.976, 0.992] | 0.905 | 0.932 | 0.998 | 0.556 | 0.54 |
| pprofparse | B tuned GC | 0.928 [0.926, 0.932] | 0.919 | 0.936 | **2.17** | — | 0.21 |

(A/E generated = the rewritten source built with `go build -overlay`; E equals
C within noise on every workload: the generated code recovers what the manual
change recovers, for the sites it accepts. `pprofparse` has no C or E.)

Reading it:

- Generated reuse lowers CPU/op by about 11–13% on `reusebuf` (reproduced) and
  by 7–11% on `httpreq` (see the reproduction check), and p99 by 11–20%,
  without any tail regression. On
  `compress` the gain is small (1.6%): the work is dominated by the
  compressor, though bytes allocated still fall 44%.
- **Peak RSS does not fall** (0.98–1.00). Reuse removes garbage but these
  workloads' footprint is set by their live data and GC pacing. The earlier
  −50% RSS claim was an artifact of a corpus large enough that the stock heap
  grew far past live data; it is withdrawn.
- Tuned GC (B) recovers part of the CPU only where GC is a large share
  (`httpreq` −10.6%) and pays for it with +73% to +127% peak RSS. Generated
  reuse reaches the same CPU on `httpreq` at unchanged RSS.

## Reproduction check

The results were re-run from merged `main` with the same script. `reusebuf`
reproduced (generated CPU/op 0.892 [0.876, 0.908] vs 0.874 recorded; peak RSS
0.982). `httpreq` did **not**: generated CPU/op 0.929 [0.925, 0.937] on a
12-pair, 5000-op rerun, and 0.941 [0.917, 0.960] on a 10-pair, 2000-op run,
against 0.888 recorded. The recorded run's stock baseline was slower
(262 µs/op vs 219 µs/op on rerun), so machine state, not the transformation,
most likely inflated the original gain. Directional results held in every run:
no tail regression, peak RSS unchanged, tuned GC +73% RSS. The recorded
`httpreq` CPU figure should be read as an upper estimate; ~7% is the better
one. Reruns are in `bench/results/v2/rerun/`. Consequence for the decision: it
is the same (Continue research), on firmer ground.

## Correctness

`internal/reuse` tests compare stock and transformed output for zero-init,
len/cap/nil-ness, negative-length panics, oversize fallback, reslices, closures
and labeled loops, integer length widths, and the io-contract sites, and
check that 14 escaping patterns are rejected. `bench/pair` aborts a run if a
configuration's checksum differs from A's in any pair; none did.

Assumption surfaced: the `httpreq` and `compress` sites are transformed only
under the documented `io.Reader`/`io.Writer` no-retain rule
(`flate.Writer.Write`, `io.ReadFull` via `Body.Read`). This is a contract, not
a proof; a conforming standard library satisfies it, a nonconforming
third-party `Write` would not.

## Frozen holdouts (v1)

`golife reuse` finds **no opportunity** in either: `jsonparse` has no
loop-local byte buffer (nested returned structures) and `mutablecache`'s value
is stored in a map (rejected: assigned to another variable). Their manual
results in `bench/HOLDOUT.md` (1.11× and 2.9× throughput) are real but are
outside what the automatic transformation can reach, so their automatically
recoverable share is 0%.

## §8 backend investment decision

Criteria: ≥10% lower CPU/op or ≥20% lower peak RSS across ≥2 workloads, no
tail regression.

| Workload | CPU/op ≥10% lower | Peak RSS ≥20% lower | Tail regression |
|---|---|---|---|
| reusebuf (development) | median yes (12.6%); CI upper bound 0.901, just misses | no | no (better) |
| httpreq | recorded run 11.2%, **not reproduced**: reruns give 7.1% (CI [0.925, 0.937]) | no | no (better) |
| compress | no (1.6%) | no | no |
| pprofparse | not transformable | — | — |
| jsonparse, mutablecache (holdout) | not transformable | — | — |

**Outcome: Continue research. Do not invest in a compiler backend yet.**

On medians one workload (`reusebuf`, the development workload) reliably passes
the CPU threshold and nothing regresses the tail; `httpreq` passed in the
recorded run but not on rerun (see below), and both were written with a
loop-local byte buffer in mind. The two frozen holdouts and the one public workload together
show zero automatically recoverable cost, because the cost there is stored
state, nested returns, or allocation inside dependencies. A backend is
justified only if a broader sample shows the recoverable share is common; the
evidence says it is a narrow, real pattern. What is justified now: keeping the
source-level transformer as an opt-in research tool, and the next measurements
the criteria call for — more public workloads of the frozen-before-tuning
kind, and a decision on whether the io-contract assumption is acceptable.

## Limits

One machine, `GOMAXPROCS=2`, shared desktop, no cpuset isolation; 12 pairs.
`reusebuf` was the development workload. Worker-pool, graph-builder and
logging workloads from the issue's list were not built. Peak RSS is
`ru_maxrss` of the whole process including setup. Latencies are per batch
operation. The coverage run is a separate rate-1 profile run, not the timed
run. `compiler_eliminated` allocations are not observable (LIMITATIONS §10).
