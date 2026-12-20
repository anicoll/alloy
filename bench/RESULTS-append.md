# Append and growth-storage evaluation (issue #75)

> **Audit note (issue #92).** These timings use fixed-order loops with three repetitions and report ranges, not paired order-randomised intervals (PERF-007), and carry the build-layout effect of about 10% (PERF-008). The append concat gain reproduced as about 23%, not 31%. See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Tool: `golife appends`, `golife appends -profile`, `golife reuse -growth`. Go 1.27.5, linux/amd64, one machine. Timings are three alternating runs per variant (`appendgrow-timings.txt`), not a statistical protocol. Exact (rate 1) allocation profiles, seed 1, same operation counts as `bench/eval-deps.sh`. Raw reports: `bench/results/append/`.

## 1. Allocation-weighted append coverage

Bytes are alloc_space. "Growth" is a leaf frame on an analysed append line, an explicit growslice frame, or a named helper (`slices.Grow` and similar). The runtime trims `runtime.growslice` from allocation stacks, so the append statement is normally the leaf; a `make` on the same line as an append would be miscounted, and growth through other helpers is invisible (it appears as ordinary allocation).

| Workload | Total | Growth, application scope | Growth, all scope | Growth reuse eligible (all) |
|---|---:|---:|---:|---:|
| reusebuf | 1.40 GB | 0.0% | 0.0% | 0.0% |
| httpreq | 1.11 GB | 0.0% | 0.0% | 0.0% |
| compress | 262 MB | 0.0% | 0.1% | 0.0% |
| pprofparse | 949 MB | 0.0% | 40.6% | 0.1% |
| jsondecode | 13.5 MB | 87.2% (unattributed) | 87.2% (unattributed) | 0.0% |
| slogbench | 1.8 MB | 0.0% | 0.1% | 0.0% |
| tmplrender | 121 MB | 0.0% | 0.0% | 0.0% |
| cliparse | 93 MB | 0.0% | 13.2% | 0.0% |

Findings:

- **In the eight existing workloads, append growth in application code is about 0% of allocated bytes.** The application loop buffers in these workloads are `make`-based, not append-grown, so growth reuse has nothing to rewrite there.
- **pprofparse**: 40.6% of bytes are append growth, all in `io.ReadAll` (`io.go:734`, `io.go:746`: 13.8% of all bytes, the second with capacity observable) and the pprof `profile` decoder (`proto.go:319`, `encode.go:176`). In each the grown slice escapes to the caller (`result_escapes`), so only generation retirement (record only) is eligible (15.5%). Nothing is transformed automatically.
- **cliparse**: 13.2% is `regexp/exec.go:507`, a result that escapes from a library; ineligible.
- **jsondecode**: 87.2% of bytes grow through `reflect.Value.grow`; the analysis has no site there, so the bytes are reported as unattributed rather than guessed.
- A consequence: the first automatic optimisation (growth reuse) pays off only where an application builds a short-lived buffer by append inside a loop, which none of the eight workloads does. That is what `bench/appendgrow` models.

## 2. The append-heavy workloads (`bench/appendgrow`)

Weighted coverage (`weighted-appendgrow.txt`): concat 99.5%, encoder 99.9%, logline 96.2% of bytes are append growth with a dead previous generation and a local result, all eligible for growth reuse. loghelper 38.4% growth, result escapes through `strconv.AppendInt` reassigning the buffer (not eligible). retained 99.5% growth, result escapes (not eligible).

200 000 operations; ranges are min to max over three runs. "Manual" is `-mode hand` (one buffer reset per operation, bounded). "Tuned" is stock at GOGC=400.

| Workload | Variant | allocs/op | wall time | batch p50 | batch p99 | GCs |
|---|---|---:|---:|---:|---:|---:|
| concat | Stock | 6.00 | 275 to 283 ms | 116 µs | 400 to 436 µs | 102 to 105 |
| concat | Tuned | 6.00 | 251 to 260 ms | 116 µs | 287 to 313 µs | 24 |
| concat | Manual | 0.06 | 212 to 217 ms | 102 to 104 µs | 172 to 190 µs | 1 |
| concat | `golife reuse -growth` | 0.06 | 191 to 196 ms | 93 µs | 144 to 166 µs | 1 |
| encoder | Stock | 9.47 | 1.50 to 1.52 s | 677 to 689 µs | 1.23 to 1.30 ms | 519 to 521 |
| encoder | Tuned | 9.47 | 1.36 to 1.37 s | 639 to 642 µs | 1.12 to 1.14 ms | 119 |
| encoder | Manual | 0.11 | 1.19 to 1.20 s | 580 µs | 807 to 815 µs | 8 |
| encoder | `golife reuse -growth` | 0.11 | 1.11 to 1.13 s | 540 µs | 740 to 858 µs | 8 |
| logline | Stock | 4.00 | 57 to 59 ms | 25 µs | 92 to 102 µs | 12 |
| logline | Tuned | 4.00 | 61 ms | 26 µs | 70 to 82 µs | 3 |
| logline | Manual | 0.04 | 39 to 41 ms | 19 µs | 47 to 48 µs | 0 |
| logline | `golife reuse -growth` | 0.04 | 36 to 42 ms | 17 µs | 46 to 58 µs | 0 |
| loghelper | Stock | 3.00 | 33.6 to 34.1 ms | 14 µs | 48 to 53 µs | 6 |
| loghelper | Manual | 0.03 | 20 to 21 ms | 9.5 µs | 28 to 33 µs | 0 |
| loghelper | `golife reuse -growth` | 3.00 | 34 to 36 ms | 14.5 µs | 53 to 58 µs | 6 |
| retained | Stock | 6.00 | 282 to 284 ms | 117 µs | 417 to 435 µs | 102 to 103 |
| retained | `golife reuse -growth` | 6.00 | 273 to 282 ms | 116 µs | 397 to 428 µs | 102 to 103 |

Findings:

- **On the three eligible workloads the automatic rewrite removes about 99% of allocations and matches the manual reference (0% to 10% faster in these runs: concat 9 to 10%, encoder 6 to 7%, logline within noise; the manual reference carries a per-iteration switch, which is a possible but untested cause).** Against tuned Go the wall-time gain is about 25% (concat), 17% (encoder) and 31% to 41% (logline); p99 drops by about 48% (concat), 23% to 34% (encoder) and 17% to 35% (logline).
- Checksums are identical in every variant (`appendgrow-timings.txt`).
- **loghelper is a coverage miss, not a refusal of correctness**: `buf = strconv.AppendInt(buf, ...)` reassigns the buffer through a callee, which the backend rejects ("reassigned"). The manual variant is 40% faster there, so this is the recoverable cost of the unsupported shape.
- **retained is rejected and unchanged**: 0% difference, the negative control.

Retention: the retained buffer is bounded by `-max-retain` (1 MiB default). heapSys is within noise of stock in every workload (7 to 12 MiB); the encoder's largest buffer is about 6.5 KiB. A single oversized iteration is dropped, not kept (`TestGrowthReuseIsBounded`).

## 3. Research decision

- Growth reuse (Strategy B, loop scope) is **kept**: it is correct (differential tests), bounded, and delivers manual-reuse performance where its precondition holds.
- **Broader append transformation is not justified now.** Evidence: 0% of growth bytes in application code across the eight workloads; the growth that exists sits in `io.ReadAll`, the pprof decoder and `regexp`, where the result escapes to the caller. Capacity preallocation (A) is never applied because no loop establishes a growth bound and changing capacity is observable. Generation retirement (C) stays record only: the stock collector reclaims the dead generation anyway and nothing is freed by Alloy. Bounded rotation (D) is never eligible.
- **Generation-aware `reclaim` plan JSON is not integrated.** The reclaim engine plans per allocation site; append generations are loop-carried abstract nodes with a self edge, which that model cannot express without an invariant for unbounded chains. `golife appends -format=json` is the generation-aware plan, `golife reuse -growth` consumes it directly, and `golife shadow -plan=generations` checks it natively. Revisit if a workload shows application append growth that reuse cannot reach.
- The next recoverable item by weight is the `strconv.Append*` shape (loghelper), and it needs a contract that the callee returns its argument's storage; that belongs with the contract work of #77.
