> **Superseded by `bench/RESULTS-v2.md`.** The peak-RSS reduction reported here (−50%) did not reproduce on the frozen v2 workloads and is withdrawn; the numbers below are kept as the first end-to-end run. The raw files cited below were replaced by `bench/results/v2/`.

# Backend example: automatic byte-buffer reuse (issue #20 §6–§8)

`golife reuse` rewrites a loop-body `buf := make([]byte, n)` into reuse of one
retained buffer, source-to-source, keeping the stock garbage collector. This
document records the first end-to-end measurement of that transformation.

## What was measured

Workload: `bench/reusebuf` — a message pipeline over 20 000 deterministic
messages (64 B – 8 KiB, seed 1), 20 passes, one temporary buffer per message
(`make`, `copy`, checksum). One *operation* is one message.

| Configuration | How it is built |
|---|---|
| stock | the source as written |
| generated | the same source rewritten by `golife reuse`, built with `go build -overlay` |
| hand-reuse | the manual optimisation, `-mode=hand-reuse` |

The transformer rewrote the pipeline's loop (zeroing elided, because the next
statement is `copy(buffer, message)`) and **rejected** the corpus builder's
`m := make(...)` (stored in `msgs`). The analyser classifies both sites as
`unknown` (see `bench/results/reusebuf-reuse-report.txt`): the transformation
is justified by the transformer's own escape rules, not by an analyser proof.

## Protocol

Paired trials, 12 pairs, order randomised per pair (seed 1), three
configurations per pair. The harness (`bench/pair`) records the environment,
keeps every raw run (`bench/results/reusebuf-gomaxprocs2-raw.json`) and
reports the median paired ratio with a bootstrap 95% confidence interval. It
aborts if any configuration's output checksum differs from the baseline's in a
pair, so every ratio below is between runs that computed the same result.

Pinned: Go 1.27.5, linux/amd64, 6 CPUs, `GOMAXPROCS=2`, default `GOGC`, no
`GOMEMLIMIT`, source revision recorded in the raw file. CPU time is
`getrusage` user+system over the measured loop; peak RSS is `ru_maxrss`.

Reproduce:

```sh
GOMAXPROCS=2 bench/reusebuf/reproduce.sh 12 /tmp/reusebuf
```

## Results (generated vs stock)

| Metric | Stock (median) | Generated (median) | Paired ratio | 95% CI |
|---|---:|---:|---:|---|
| CPU ns/op | 4 974 | 4 337 | 0.872 | [0.871, 0.873] |
| Wall ns/op | 4 807 | 4 343 | 0.904 | [0.902, 0.905] |
| Throughput (ops/s) | 208 020 | 230 281 | 1.107 | [1.105, 1.109] |
| Allocs/op | 1.00 | 0.0006 | 0.001 | [0.001, 0.001] |
| Bytes/op | 4 396 | 4.35 | 0.001 | [0.001, 0.001] |
| Peak RSS (KB) | 189 764 | 94 020 | 0.496 | [0.490, 0.498] |
| GC cycles | 20 | 0 | 0 | — |
| GC pause total (ns) | 676 866 | 0 | 0 | — |

Generated and hand-reuse are indistinguishable on every metric (full tables:
`bench/results/`, regenerate with the script). Build cost: `golife reuse`
takes about 1.1 s on this package (dominated by loading and the analyser);
the rewritten program builds in the same time as the original and its binary
is 112 bytes larger.

**Candidate coverage is not realised savings.** The savings above come from
the one site the transformer rewrote; the report lists what it rejected.

## §8 backend investment decision

Criteria: ≥10% lower CPU/op **or** ≥20% lower peak RSS, without meaningful
tail-latency regression, **across at least two distinct workloads**.

| Workload | CPU/op | Peak RSS | Clears a threshold |
|---|---|---|---|
| `reusebuf` (this PR) | −12.8% | −50.4% | yes, both |
| `jsonparse` (holdout) | manual only: ≈ −9.6% | unmeasured | not evaluated with generated code |
| `mutablecache` (holdout) | manual only: ≈ −66% | unmeasured | not evaluated with generated code |

**Outcome: Continue research.** One synthetic workload that was written to
contain the target pattern clears both thresholds, and the generated code
matches the manual optimisation there. That is not evidence across two
distinct workloads, the workload was not frozen before the transformer was
written, tail latency was not measured, and the holdout workloads
(`jsonparse`: nested returned structures; `mutablecache`: long-lived slots)
are outside the transformer's pattern, so their automatic recoverable
opportunity is currently zero. The criteria require, before any backend
investment: a second distinct workload with generated code, a pinned public Go
workload, peak RSS/tail-latency measurements on both, and a larger share of
allocation cost reaching verified coverage.

## Limits of this measurement

- One workload, synthetic, written with the pattern in mind; the effect size
  is an upper-end illustration, not a prediction for real programs.
- Peak RSS includes the resident message corpus (about 140 MB live heap in the
  stock run) in both configurations; the difference is real but is a share of
  a large baseline.
- `GOMAXPROCS=2` on a shared desktop; one machine; no `cpuset` isolation.
- No tail-latency distribution (a per-op latency recorder is future work).
- With `GOGC` default the generated program never reaches a GC cycle for this
  corpus size, which flatters the GC columns; `GOGC` and `GOMEMLIMIT` sweeps
  are future work.
