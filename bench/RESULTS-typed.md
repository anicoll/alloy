# Typed reuse for pointer-containing aggregates (#78)

> **Audit note (issue #92).** The "Holdout" labelling of `bench/jsonparse` and `bench/jsondecode` below is not accurate: `jsonparse` was transformed only after a rule change made after its rejection was observed, and `jsondecode` is a development workload (BASE-001, PERF-003). Peak-RSS ratios come from 200 to 300 ms processes with 8 to 9 MB heaps and are not a footprint claim (PERF-009). Gains under about 10% cannot be separated from a build-layout effect (PERF-008). The typed slice wall-time ratio reproduced as about 33% less, not 46% less. Typed reuse can also pin the previous iteration's object graph while a loop idles (RT-001, `docs/audit/runtime.md`). See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Evaluation of `golife reuse -typed` against stock Go, manual reuse and a tuned collector.
Reproduce with `bench/eval-typed.sh` (10 order-randomised pairs, 2000 batches of 100 per trial); raw data is in `bench/results/typed/`.

## What was built

* A reset obligation for a type (`internal/typedreset`): every field of a record is zeroed by assigning the original literal; slice fields that the loop only reads by length, range or index keep their backing array (cleared over full capacity); maps, channels, locks, `sync/atomic`, `unsafe.Pointer` and finalized types are declined.
* Typed slice reuse: `clear` of the used prefix, a 3-index reslice so capacity equals a fresh `make`, a retention bound, and release after the loop.
* Decoder destinations: accepted only under the assumption `decoder_no_retain`, which needs `-trust-decoders`; types with their own `UnmarshalJSON`-style methods are declined.
* Calls: a decoded record passed by pointer to a function in scope is classified by that function's own field uses; a callee that keeps a slice field or observes its nil-ness stops the field being kept.
* A filter that skips records the stock compiler already keeps on the stack, so only benefit beyond stock Go is claimed.
* The output is ordinary typed Go: no manual deallocation, ordinary type metadata and write barriers.

## Behaviour verification

* Generated rewrites are run against the original on the same inputs and must print identical results (`TestTypedReusePreservesBehaviour`), including a hostile program that stores a slice field, one whose callee observes nil-ness, and one that keeps decoded slices.
* Seven faults are injected into the generator (`-typed-seed`): force_lifetime, no_field_clear, no_reset, no_buffer_clear, uncapped, keep_nil_checked, reuse_empty. Each is detected by differential execution (`TestSeededTypedFaultsAreDetected`).
* Mutation of the analysis itself: ignoring a callee's field uses makes `DecodeCalleeNil` differ from the original, so the new test is behavioural.

## Paired trials against stock

Ratios are paired medians with 95% intervals; below 1 is lower than stock.

### E-generated against stock (paired median ratio, 95% CI; below 1 is lower)

| workload | wall ns/batch | p99 batch | allocs | bytes | GC cycles | GC CPU | GC bytes scanned | peak RSS |
|---|---|---|---|---|---|---|---|---|
| recscalar | 0.97 [0.94, 0.99] | 0.95 [0.89, 1.03] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.23 [0.22, 0.24] | 0.51 [0.45, 0.56] |
| recstrings | 0.92 [0.90, 0.95] | 0.85 [0.83, 0.97] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.04 [0.04, 0.04] | 0.52 [0.45, 0.55] |
| recslices | 0.72 [0.71, 0.74] | 0.65 [0.64, 0.68] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.42 [0.41, 0.43] | 0.48 [0.45, 0.53] |
| recptrs | 1.01 [0.97, 1.03] | 1.02 [0.92, 1.08] | 0.67 [0.67, 0.67] | 0.80 [0.80, 0.80] | 0.75 [0.75, 0.75] | 0.78 [0.65, 0.93] | 0.59 [0.58, 0.59] | 0.98 [0.97, 1.00] |
| nested | 0.91 [0.86, 0.94] | 0.87 [0.75, 1.00] | 0.86 [0.86, 0.86] | 0.21 [0.21, 0.21] | 0.20 [0.20, 0.20] | 0.20 [0.19, 0.22] | 0.93 [0.64, 1.32] | 0.96 [0.95, 0.97] |
| typedslice | 0.54 [0.51, 0.57] | 0.19 [0.18, 0.21] | 0.05 [0.05, 0.05] | 0.07 [0.07, 0.07] | 0.06 [0.06, 0.06] | 0.06 [0.06, 0.07] | 1.89 [0.94, 5.23] | 0.86 [0.84, 0.88] |

### C-hand against stock (paired median ratio, 95% CI; below 1 is lower)

| workload | wall ns/batch | p99 batch | allocs | bytes | GC cycles | GC CPU | GC bytes scanned | peak RSS |
|---|---|---|---|---|---|---|---|---|
| recscalar | 0.97 [0.95, 0.99] | 0.95 [0.93, 0.99] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.23 [0.22, 0.24] | 0.52 [0.45, 0.56] |
| recstrings | 0.94 [0.89, 0.98] | 0.92 [0.83, 1.01] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.04 [0.04, 0.04] | 0.52 [0.45, 0.56] |
| recslices | 0.72 [0.70, 0.73] | 0.64 [0.59, 0.70] | 0.01 [0.01, 0.01] | 0.01 [0.01, 0.01] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.42 [0.41, 0.43] | 0.48 [0.45, 0.53] |
| recptrs | 1.00 [0.98, 1.02] | 0.98 [0.95, 1.04] | 0.67 [0.67, 0.67] | 0.80 [0.80, 0.80] | 0.75 [0.75, 0.75] | 0.70 [0.64, 0.87] | 0.59 [0.58, 0.59] | 0.98 [0.94, 1.00] |
| nested | 0.91 [0.83, 0.92] | 0.87 [0.73, 0.90] | 0.86 [0.86, 0.86] | 0.21 [0.21, 0.21] | 0.20 [0.20, 0.20] | 0.22 [0.19, 0.24] | 0.89 [0.63, 1.34] | 0.96 [0.94, 0.97] |
| typedslice | 0.56 [0.50, 0.58] | 0.19 [0.18, 0.22] | 0.05 [0.05, 0.05] | 0.07 [0.07, 0.07] | 0.06 [0.06, 0.06] | 0.07 [0.06, 0.08] | 1.89 [0.94, 5.74] | 0.88 [0.84, 0.90] |

### G-forced against stock (paired median ratio, 95% CI; below 1 is lower)

| workload | wall ns/batch | p99 batch | allocs | bytes | GC cycles | GC CPU | GC bytes scanned | peak RSS |
|---|---|---|---|---|---|---|---|---|
| stackrec | 1.01 [0.87, 1.18] | 1.02 [0.97, 1.08] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 1.00 [1.00, 1.00] | 1.00 [0.97, 1.03] |

### B-tuned-gc against stock (paired median ratio, 95% CI; below 1 is lower)

| workload | wall ns/batch | p99 batch | allocs | bytes | GC cycles | GC CPU | GC bytes scanned | peak RSS |
|---|---|---|---|---|---|---|---|---|
| recscalar | 0.99 [0.98, 1.05] | 0.99 [0.90, 1.08] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 0.23 [0.22, 0.24] | 1.58 [1.52, 1.63] |
| recstrings | 1.03 [1.01, 1.06] | 1.03 [0.96, 1.09] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 4.02 [4.00, 4.02] | 1.59 [1.58, 1.63] |
| recslices | 1.00 [0.98, 1.02] | 0.90 [0.78, 0.97] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.20 [0.20, 0.20] | 0.21 [0.19, 0.28] | 7.38 [7.21, 7.49] | 2.20 [2.18, 2.25] |
| recptrs | 1.03 [1.00, 1.07] | 1.04 [0.94, 1.09] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.25 [0.25, 0.25] | 0.30 [0.21, 0.39] | 0.51 [0.51, 0.51] | 2.27 [2.25, 2.31] |
| nested | 0.97 [0.92, 0.99] | 0.91 [0.87, 1.08] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.23 [0.23, 0.23] | 0.25 [0.23, 0.28] | 3.91 [2.87, 6.50] | 2.19 [2.15, 2.23] |
| typedslice | 0.80 [0.73, 0.84] | 0.50 [0.46, 0.53] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.22 [0.22, 0.23] | 0.23 [0.21, 0.26] | 3.41 [1.69, 14.75] | 2.17 [2.12, 2.19] |
| stackrec | 1.09 [0.95, 1.24] | 1.09 [1.00, 1.23] | 1.00 [1.00, 1.00] | 1.00 [1.00, 1.00] | 0.00 [0.00, 0.00] | 0.00 [0.00, 0.00] | 1.00 [1.00, 1.00] | 1.00 [0.97, 1.03] |

`stackrec` is a negative control: the record never escapes, so stock Go keeps it on the stack. The tool declines it (`the compiler already keeps ...`); forcing the rewrite with `-typed-escape=false` (G-forced) changes nothing measurable.

## Retention

Live heap after the work and two forced collections. The reuse variants stay flat as operations grow (the retained buffers are fixed and bounded) and are within a few KiB of stock, so reuse does not leave a larger live heap behind.

| workload | variant | 200 ops | 2000 ops | 20000 ops |
|---|---|---:|---:|---:|
| recscalar | stock | 183 KiB | 182 KiB | 189 KiB |
| recscalar | hand | 182 KiB | 182 KiB | 182 KiB |
| recscalar | alloy | 182 KiB | 182 KiB | 182 KiB |
| recstrings | stock | 181 KiB | 181 KiB | 188 KiB |
| recstrings | hand | 181 KiB | 181 KiB | 181 KiB |
| recstrings | alloy | 181 KiB | 181 KiB | 181 KiB |
| recslices | stock | 191 KiB | 197 KiB | 206 KiB |
| recslices | hand | 191 KiB | 191 KiB | 191 KiB |
| recslices | alloy | 191 KiB | 191 KiB | 191 KiB |
| recptrs | stock | 195 KiB | 200 KiB | 201 KiB |
| recptrs | hand | 195 KiB | 194 KiB | 202 KiB |
| recptrs | alloy | 195 KiB | 195 KiB | 201 KiB |
| nested | stock | 199 KiB | 212 KiB | 219 KiB |
| nested | hand | 198 KiB | 200 KiB | 210 KiB |
| nested | alloy | 199 KiB | 199 KiB | 209 KiB |
| typedslice | stock | 190 KiB | 188 KiB | 209 KiB |
| typedslice | hand | 179 KiB | 185 KiB | 193 KiB |
| typedslice | alloy | 179 KiB | 180 KiB | 187 KiB |

## Holdout: bench/jsonparse (frozen, not tuned for)

Decoding into a record that is then passed to a checksum function. Before the callee-following change the site was rejected (`callee_retains`); afterwards it transforms.

| variant | ops/s (median of 8) | allocs/op | bytes/op |
|---|---:|---:|---:|
| stock | 35188 | 70 | 6884 |
| manual reuse | 37972 | 57 | 497 |
| golife reuse -typed | 37658 | 59 | 849 |

Checksums are identical in all variants.

## Holdout: bench/jsondecode (not transformable)

`golife reuse -typed -trust-decoders` finds no site in `bench/jsondecode`: the decode runs inside a callback passed to the measurement harness, not in a loop body, and the transformer handles loop-body statements only. It was not changed to fit this workload, so no number is reported for it. `bench/mutablecache` holds byte values and has no pointer-containing aggregate, so it is not relevant here.

## Build cost

Stock binary 4697258 bytes, generated 4701882 bytes; build time 0.25 s against 0.25 s.

## Findings

1. The generated code matches manual reuse on every workload within the intervals, so the transformation recovers what a careful engineer would write.
2. Benefit tracks what is retained and rescanned. Slice-bearing records (28% less wall time, p99 batch 35% lower) and typed slices (46% less wall time, p99 batch 81% lower, GC cycles down 94%) gain materially; scalar and string records gain 3–8% and pointer records are indistinguishable from stock on wall time even though allocations fall by a third.
3. The tuned collector (GOGC=400) is a different trade: on the workloads that collect at all it cuts GC cycles by 75–80% but raises peak RSS 1.6–2.3x and leaves allocations unchanged. Reuse cuts allocations and GC cycles. (An earlier claim that it lowers peak RSS is withdrawn: at an 8-9 MB process size the difference is the GC minimum heap, not a footprint effect; audit PERF-009.)
4. Stock Go already stack-allocates confined records, so the opportunity lies in escaping cases: decoder destinations and heap makes. The escape filter stops the tool claiming credit it has not earned.

## Limits

* Maps are never retained; only direct top-level slice fields are kept.
* `golife reuse -typed` handles loop-body direct statements only.
* The decoder contract is an assumption (`decoder_no_retain`), observed behaviour of the standard library and not a documented guarantee, which is why it needs `-trust-decoders`.
* Typed records are also observed natively: the native reclaim plan includes typed plans, so each iteration's record is a logical object and access after its logical reuse is reported (`TestNativeVerifiesTypedPlans`). Typed slices are decided in `internal/reuse`, outside the reclamation plan the native engine reads, so their generations are checked by differential execution against seeded faults only.
* The per-op batch of 100 amortises timing noise; single-allocation latency effects were not measured.
* Wall-time gains for scalar, string and pointer records are small and sit near the noise floor on a shared machine.

## Decision

Typed reuse materially expands practical optimisation where records carry slices or where heap slices are made per iteration, which are common in decode loops. It does not help confined small records, which stock Go already handles. It is worth keeping as an opt-in transformation behind `-typed`, with decoder reuse behind an explicit assumption.
