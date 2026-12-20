# Region inference evaluation (issue #46)

> **Audit note (issue #92).** These timings use fixed-order loops with three repetitions and report ranges, not paired order-randomised intervals (PERF-007), and carry the build-layout effect of about 10% (PERF-008). See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Tool: `golife regions`, `golife reuse -regions`. Go 1.27 dev toolchain, Linux, one machine; the runs below are single-box timings, three alternating repetitions, not a statistical protocol.

## 1. Restricted region reuse (`bench/regioncohort`)

Three pointer-free scratch buffers per operation (1 KiB, 513 B, 64 B), 200 000 operations, all five variants built from the same source and giving identical checksums. Three alternating runs per variant; ranges are min to max. "Tuned" is stock at GOGC=400. "Manual" is `-mode hand`: the three buffers are allocated once and cleared per operation.

| Variant | allocs/op | wall time | batch p50 (100 ops) | batch p99 |
|---|---:|---:|---:|---:|
| Stock Go | 2.00 | 328 to 337 ms | 141 µs | 427 to 478 µs |
| Tuned Go (GOGC=400) | 2.00 | 302 to 304 ms | 141 µs | 284 to 339 µs |
| Manual reuse | 0 | 243 to 251 ms | 117 to 118 µs | 189 to 219 µs |
| Individual buffer reuse (`golife reuse`) | 0 | 226 to 228 ms | 108 to 110 µs | 183 to 187 µs |
| Region slab (`golife reuse -regions`) | 0 | 270 to 277 ms | 131 to 132 µs | 200 to 235 µs |

The constant 64-byte buffer is already stack allocated, so two of three sites allocate in stock Go. Findings:

- Both automatic transformations remove all allocations, and individual reuse is as fast as the hand-written reference (it avoids the manual variant's explicit `clear` of buffers the program then fully overwrites).
- **The region slab is not better than individual reuse; in this build it is about 20% slower** (270 to 277 ms against 226 to 228 ms). An earlier build of the same workload, before the manual-reuse mode was added to the file, measured the two within noise (about 220 to 226 ms each), so the slab's cost is sensitive to compiler decisions around the carving code; either way it never wins. The slab still beats stock by 16 to 18% and tuned Go by about 10%.
- Cause of the slab gap: not identified. Replacing the generated zeroing loops with `clear()` changes nothing (p50 131 to 132 µs for both), the slab grows once (2048 B) and then allocates nothing, so the cost is in the carving code or in code generation around it, not in zeroing or growth. Because the slab never wins and the decision is not to invest in it, no further investigation was done.
- Tuning the collector (GOGC=400) cuts stock p99 but does not approach the reuse variants.

Retention: the slab is bounded by `MaxRetain` (1 MiB default; 1.6 KiB used here). Region release delay is 0 iterations by construction (reset at the next creation). Static retention gaps (source lines between a member's last use and the region release) are in `golife regions -format json` under `retention`.

## 2. jsonparse holdout (issue #46 §10)

Two runs. In application scope `golife regions bench/jsonparse` reports 0 regions (the document reaches `json.Unmarshal` through `&p` as `interface{}`). With dependency scope, `golife regions -include='encoding/json/...,reflect,strconv,unicode/utf8,sync,slices,maps' bench/jsonparse` (1.5 s) analyses the Go 1.27 `encoding/json` and `encoding/json/v2` bodies: 529 regions, **0 eligible**; by lifetime scope 394 returned aggregates, 85 unknown, 28 function-scoped, 17 unbounded, 3 iteration-scoped and 2 loop-carried. Every one is declined: the function and iteration regions hold pointers (`pointer_containing_region`), the returned aggregates belong to callers, and the rest have escaping children or unknown callees.

Attribution of allocated bytes (memory profile of 3000 `runStock` operations at `-memprofilerate=1`, 19.85 MB):

| Allocation frame | Share of bytes | Belongs to |
|---|---:|---|
| `reflect.growslice` (backing arrays of `Comments` and `Tags`) | 85.8% | the returned document |
| `encoding/json/v2.makeString` (decoded strings) | 6.2% | the returned document |
| `reflect.mapassign_faststr` and `makemap` (metadata map) | 4.8% | the returned document |
| `runStock` (`var p post`) | 1.9% | the document root |

Answers to the questions of §10:

- *Sites in a common cohort / share of bytes attributable to the aggregate:* every profiled byte (about 98.7% in the top frames; the remainder is below the profile's drop threshold) is a document-owned allocation: the root, its slice backing arrays, strings and map. The decoder's own temporaries do not appear in the profile (its state is pooled). The aggregate is therefore a single ownership cohort rooted at `p`.
- *What prevents closure and transformation:* the document is written through `reflect` (`growslice`, `mapassign`) and `interface{}` values, whose element and destination types are not visible statically, and its members contain pointers. The static analysis sees no allocation site for the slice and map storage at all, because the runtime allocates it on behalf of `reflect`. So even the dependency-scope analysis yields no eligible region, and a pointer-containing region is declined by design.
- *Which storage could be reused without changing semantics:* only the input copy. The document storage could be reused only if the old document is provably dead, which is the ownership-replacement problem of the hand-reuse variant (the decoder reuses the destination slices' capacity), not a region.
- *How much of the manual reduction is automatically recoverable:* none, by this work. The manual 92.8% corresponds to the 85.8% + 6.2% + 4.8% document-owned bytes above being reused in place.

Unresolved obligations, recorded as the follow-up research item: modelling `reflect` growth and map writes as allocation sites owned by the destination, a GC-compatible typed slab for pointer-containing members (LIMITATIONS 12.3), and a proof that the caller does not observe the previous document after reuse.

## 3. mutablecache holdout (issue #46 §11)

`golife regions bench/mutablecache` finds the cache map and its values as a region and reports `ownership_closure=proven`, `lifetime_safety=proven`, **`bounded_retention=unknown`, `reclamation_progress=unknown`**, declined with `slot_replacement`: each put stores a fresh in-loop allocation into a map that outlives the loop, overwriting an older value. A cache-wide region would keep every historical value until the cache dies, defeating reuse. `testdata/region_cache` pins this, with an append-only accumulation as the control that is not flagged.

Measured on the real `bench/mutablecache` binary with a cache-wide region applied by hand through a build overlay (every stored value is also appended to a region slice that is released only when the cache dies; the transformation itself is declined by the analysis, so it is applied manually to show what accepting it would cost). Live `heapAlloc` at exit, stock against region: 1.5 MB against 3.8 MB at 20 000 puts, 2.2 MB against 18.4 MB at 200 000, and 1.4 MB against 178.7 MB at 2 000 000, with throughput falling from 13 to 20 million ops/s to 6 million ops/s. The stock heap is bounded by the cache's slots; the region heap grows linearly with puts, so the `slot_replacement` retention hazard is real in the actual workload and not only in a replay.

Measured on the mutablecache access pattern (`bench/regionretention`, 1024 slots, 64-byte values; live heap after a forced GC): the stock cache holds 142 to 149 KB at every size, while a cache-wide region that releases values only when the cache dies holds 1.9 MB, 17.8 MB and 174 MB after 20 000, 200 000 and 2 000 000 puts, 13x, 125x and 1170x more and growing linearly with puts. That is the retention the analysis reports as `unknown`.

The strategies the issue lists (per-slot storage reuse, ownership replacement on eviction, bounded generation reuse, exclusive mutation, independent value regions) all need to know that no reader still holds the previous value. That is a read-set and aliasing proof over a long-lived mutable container, which region analysis does not provide. It is documented as a separate research issue in the decision below.

## 4. Metrics (issue #46 §12)

- Region candidate coverage on this repository (`golife regions ./...`): 506 regions, 9 eligible (all pointer-free iteration cohorts), 497 declined, 1 with a static cycle.
- Analysis cost: 0.45 s for `bench/jsonparse`, 4.5 s wall (8.4 s CPU) for the whole repository, including loading; peak memory was not measured.
- Verified ownership closure: static only. Native region events (PR #63) and the behaviour test (PR #64) verify executed paths; no native region verdict for the benchmark programs was produced.
- Retention and drain (`bench/regioncohort`, 200 000 operations, `getrusage` peak RSS, heap after a forced GC at completion): peak RSS 12 028 KB stock, 12 032 KB individual reuse, 12 084 KB region slab; live heap after completion 0.18 MB stock vs 0.17 MB for both reuse variants. The reuse variants retain at most their buffers or slab (about 1.6 KiB) and nothing accumulates after completion, so completed regions are reclaimed; the workload is too small for RSS to separate the variants.
- Tuned Go: stock at GOGC=100 / 400 / off 298 / 276 / 364 ms (earlier build) with 84 / 20 / 0 GC cycles; the slab needed 0 GC cycles in every setting. Tuning narrows the gap but does not close it, and GOGC=off is slower than stock because every operation then touches fresh memory. The five-way comparison is in section 1.
- Tail latency (batches of 100 operations, three runs per variant, single machine, no confidence intervals): see the p50 and p99 columns in section 1; the reuse variants cut p99 by 50 to 60% against stock, consistent with removing GC cycles.
- Pointer-scannable live memory is zero by construction (all members are pointer-free).
- Native verdict on this workload (PR #67): `golife run -shadow=native -plan=regions` observes the three members clean over 2000 generations of one region, with 3 `unknown_access` events from untracked values (instrumentation noise, as in earlier native runs).

## 5. Decision

Region inference is worth keeping as an **analysis and diagnostic** (ownership roots, escaping children, retention hazards such as slot replacement), because it explains why storage reuse is or is not safe and found a real aliasing bug in the existing transformation. It is **not worth further investment as a pointer-free slab optimisation**: it was no better than per-site reuse (about 20% slower in the latest build) and did not help either holdout.

Further work is justified only as two separate research issues, neither started here:

1. **Pointer-containing regions**: a typed slab with exact pointer layout and a zeroing pass (design in `LIMITATIONS.md` 12.3), needed for returned documents like `jsonparse`'s, plus dependency-scope inference through packages such as `encoding/json`.
2. **Retained-state reuse** (`mutablecache`): ownership replacement or per-slot reuse with a proof that no reader holds the previous value.
