# Issue #45 results: attribution and ownership inference across dependencies

Workloads: `bench/WORKLOADS-DEPS.md` (8 workloads). Revision: main at the merge of
#58 (`fe8e8ec`) plus this change. Environment: Go 1.27.5, linux/amd64, one exact
(rate 1) allocation profile per workload, seed 1, one run each. Reproduce with
`bench/eval-deps.sh`; raw reports are in `bench/results/deps/<workload>/`
(`attribution.txt`, `depreport-{application,dependencies,all,all-builtin}.txt`,
`depreport-all.json`, `cache-timing.txt`).

All percentages are of allocated **bytes**; the JSON reports also give objects,
which are never converted into bytes.

## 1. Who allocates

| Workload | Total | application | stdlib | third party | runtime / generated |
|---|---:|---:|---:|---:|---:|
| reusebuf | 1336.5 MiB | 100.0% | 0.0% | 0.0% | 0.0% |
| httpreq | 1055.1 MiB | 60.8% | 39.2% | 0.0% | 0.0% |
| compress | 250.3 MiB | 99.7% | 0.3% | 0.0% | 0.0% |
| pprofparse | 905.6 MiB | 0.0% | 32.2% | 67.8% | 0.0% |
| jsondecode | 12.9 MiB | 1.2% | 98.6% | 0.0% | 0.2% |
| slogbench | 1.8 MiB | 96.5% | 2.0% | 0.0% | 1.5% |
| tmplrender | 115.7 MiB | 0.3% | 99.7% | 0.0% | 0.0% |
| cliparse | 89.0 MiB | 8.7% | 91.3% | 0.0% | 0.0% |

Dependency or standard-library code performs most allocation in 5 of 8
workloads (pprofparse, jsondecode, tmplrender, cliparse, and 39% of httpreq).
This reproduces and generalises the issue #20 finding for `httpreq` and
`pprofparse`. (`slogbench` allocates little: `log/slog` avoids per-record allocation.)

## 2. How much can be attributed to a static site

Allocation matched to a static allocation site, by analysis scope:

| Workload | application | dependencies | all (incl. stdlib) |
|---|---:|---:|---:|
| reusebuf | 100.0% | 100.0% | 100.0% |
| httpreq | 60.8% | 60.8% | 95.6% |
| compress | 99.7% | 99.7% | 99.8% |
| pprofparse | 0.0% | 49.0% | 64.4% |
| jsondecode | 1.2% | 1.2% | 1.2% |
| slogbench | 96.5% | 96.5% | 96.6% |
| tmplrender | 0.0% | 0.0% | 31.0% |
| cliparse | 0.0% | 0.0% | 11.0% |

The dependency-heavy public workload (`pprofparse`) goes from 0% (issue #20:
99.99% unmatched) to 49% with dependency scope and 64% with the standard
library. `httpreq` goes from 60.8% to 95.6% with the standard library in scope.

Remaining gap: `jsondecode` (1.2%), `tmplrender` (31%), `cliparse` (11%) stay
mostly unmatched even at full scope. Their allocations are made through
`reflect`/runtime helpers whose frames the profile attributes to a call, not to
a source `make`/`new` the analyser models; matching them needs allocation
models for those helpers, not more scope.

## 3. Where a change would have to live, and how far allocations get

Attributed allocation by highest rung reached (scope `all`, no contracts):

| Workload | transformed or eligible | lifetime inferred | explicit contract | unsupported |
|---|---:|---:|---:|---:|
| reusebuf | 0.0% | 100.0% | 0.0% | 0.0% |
| httpreq | 0.0% | 0.0% | 0.0% | 95.6% |
| compress | 0.0% | 0.0% | 0.0% | 99.8% |
| pprofparse | 0.0% | 0.0% | 0.0% | 64.4% |
| jsondecode | 0.0% | 0.0% | 0.0% | 1.2% |
| slogbench | 0.0% | 0.0% | 0.0% | 96.6% |
| tmplrender | 0.0% | 0.0% | 0.0% | 31.0% |
| cliparse | 0.0% | 3.3% | 0.0% | 7.7% |

By where the transformation would live (share of total bytes):

| Workload | caller-transformable | dependency-transformable | cross-boundary lifetime | contract-dependent | non-transformable |
|---|---:|---:|---:|---:|---:|
| httpreq | 0.0% | 0.0% | 2.3% | 0.0% | 32.5% |
| compress | 0.0% | 0.0% | 0.1% | 0.0% | 0.0% |
| pprofparse | 0.0% | 0.0% | 14.9% | 0.0% | 49.4% |
| tmplrender | 0.0% | 0.0% | 23.4% | 0.0% | 7.6% |
| cliparse | 3.3% | 0.0% | 0.0% | 0.0% | 7.7% |
| others | 0.0% | 0.0% | 0.0% | 0.0% | 0.0–0.1% |

* Improved attribution did **not** improve transformation eligibility: no
  workload has any byte rated eligible by the analyser's own proof at any
  scope. `reusebuf` shows 100% "lifetime inferred" (bounded flow, no blocker)
  but no proven release point, as in issue #20 (its 99.96% transformed share
  rests on the transformer's own rules, not the analyser).
* `dependency-transformable` is 0.0% everywhere: no allocation in imported
  code was both contained in that code and free of blockers.
* The largest dependency-side categories are `cross_boundary_lifetime`
  (pprofparse 14.9%, tmplrender 23.4%: values stored where another package
  can see them) and `non_transformable` (pprofparse 49.4%, httpreq 32.5%:
  `append` growth of decode/read buffers, which `append_may_replace` cannot
  model).
* The one caller-side opportunity is `cliparse` (3.3%): a standard library
  function returns a fresh value that the application's own use bounds.
* Explicit contracts (`-contracts=builtin`, io contracts and audited
  summaries) move at most 0.02% (pprofparse) into the contract rung and make
  nothing eligible.

## 4. Cost of cross-package analysis (`-scope=all`, summaries only)

| Workload | packages | cold | warm | cold memory | warm memory |
|---|---:|---:|---:|---:|---:|
| reusebuf | 87 | 1.27 s | 0.11 s | 500 MiB | 378 MiB |
| httpreq | 205 | 2.70 s | 0.07 s | 1195 MiB | 796 MiB |
| compress | 87 | 0.67 s | 0.04 s | 491 MiB | 383 MiB |
| pprofparse | 91 | 0.78 s | 0.04 s | 544 MiB | 419 MiB |
| jsondecode | 87 | 0.69 s | 0.04 s | 499 MiB | 378 MiB |
| slogbench | 92 | 0.70 s | 0.04 s | 507 MiB | 386 MiB |
| tmplrender | 97 | 0.80 s | 0.06 s | 536 MiB | 419 MiB |
| cliparse | 89 | 0.72 s | 0.04 s | 524 MiB | 387 MiB |

Time is the summary computation only (`golife summaries -cache`); memory is the
Go runtime's `Sys` at the end, an upper-bound proxy for peak. Loading and
building SSA for the dependency graph is not cached and dominates end-to-end
time (several seconds at `-scope=all`). No package was widened to unknown by a
resource limit in these runs.

## 5. Answers to the research questions

1. **Allocation inside dependencies:** the majority in 5 of 8 workloads; 100% of
   `pprofparse`; 99.7% of `tmplrender`.
2. **Attributable to individual source allocations:** with full scope 64–100%
   for six workloads; only 1–31% for the three reflection-heavy standard
   library workloads (§2).
3. **Imported functions proven non-retaining:** the summaries do this
   (`golife summaries`; paired fixtures in `testdata/xpkg`), but on these
   workloads the proof does not reach a release point (§3).
4. **Lifetime information across package boundaries:** survives for fresh
   returns, aliases, tuples, methods, generics, recursion and publication
   (tests); it is consumed correctly when the callee body is in scope.
5. **Additional eligibility from summaries:** none measured (0.0% on all 8
   workloads). The blockers are analyser limits (`append`, reflection),
   not missing callee summaries.
6. **Dependency-local transformation need:** 0.0% dependency-transformable;
   14.9–23.4% cross-boundary in the two workloads that have any.
7. **Cost:** below 3 s cold, below 0.12 s warm for the summaries (§4).
8. **Caching practical for large applications:** the summary phase, yes (≥10x
   warm speedup, 47x on the largest); load/SSA build is the remaining cost.

## 6. Decision: does dependency transformation warrant further investment?

**Continue with attribution, summaries and caching. Do not invest in automatic
dependency rewriting (source overlays, §7) now.**

Evidence for continuing the analysis side: cost is low and the information is
decisive for placing work (§1, §2); it already shows that for 5 of 8 workloads
application-level transformation cannot reach the cost.

Evidence against dependency rewriting now: across 8 workloads, 0.0% of bytes are
dependency-transformable and 0.0% are eligible by the analyser's own proof at
any scope. Where dependency allocations are attributable they fall into
`append`-growth patterns (non-transformable) or are stored across packages
(cross-boundary). A rewriting overlay would have no eligible site to rewrite.

Cheaper next steps that could change this decision, in order of expected value:
1. Model `append` growth of a buffer the function owns (dominant non-transformable
   share in `pprofparse` and `httpreq`).
2. Model allocation through `reflect` and runtime helpers so `jsondecode`,
   `tmplrender` and `cliparse` can be matched to sites at all.
3. Re-run this evaluation (`bench/eval-deps.sh`); reconsider §7 only if
   dependency-transformable bytes become material.

## 7. Limitations of this evaluation

One run per workload and one seed; allocation attribution is exact, but these
are bytes of a single input, not a distribution. Wall-clock effects of any
transformation were not re-measured (no new transformation was added); the
issue #20 paired measurements in `RESULTS-v2.md` stand unchanged. `-scope=all`
includes analyser output over standard library code containing `unsafe` and
runtime internals; "lifetime inferred" there means no blocker was recorded, not
a proof. Protobuf encoding was not built (it needs a new pinned module).
