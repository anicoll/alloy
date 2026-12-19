# Region inference evaluation (issue #46)

Tool: `golife regions`, `golife reuse -regions`. Go 1.27 dev toolchain, Linux, one machine; the runs below are single-box timings, three alternating repetitions, not a statistical protocol.

## 1. Restricted region reuse (`bench/regioncohort`)

Three pointer-free scratch buffers per operation (1 KiB, 513 B, 64 B), 200 000 operations.

| Variant | allocs/op | bytes/op | GC cycles | wall time (3 runs) |
|---|---:|---:|---:|---|
| Stock Go | 2.00 | 1600 | 84 | 292 / 293 / 300 ms |
| Individual buffer reuse (`golife reuse`) | 0.00 | 0 | 0 | 226 / 221 / 228 ms |
| Region slab (`golife reuse -regions`) | 0.00 | 0 | 0 | 220 / 226 / 218 ms |

Checksums are identical in all variants. The constant 64-byte buffer is already stack allocated, so two of three sites allocate in stock Go. Both transformations remove all allocations and about 24% of wall time. **The slab is indistinguishable from per-site reuse here**: it retains one slab instead of two buffers, which is a memory detail, not a measurable gain. The comparison cells "Compiler-inferred region reuse" versus "existing individual buffer reuse" therefore show no benefit of regions for pointer-free cohorts. Stock vs tuned (GOGC) vs hand reuse for this synthetic workload were not measured; the manual-reuse reference for the holdouts is in `RESULTS-v3.md`.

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

Measured on the mutablecache access pattern (`bench/regionretention`, 1024 slots, 64-byte values; live heap after a forced GC): the stock cache holds 142 to 149 KB at every size, while a cache-wide region that releases values only when the cache dies holds 1.9 MB, 17.8 MB and 174 MB after 20 000, 200 000 and 2 000 000 puts, 13x, 125x and 1170x more and growing linearly with puts. That is the retention the analysis reports as `unknown`.

The strategies the issue lists (per-slot storage reuse, ownership replacement on eviction, bounded generation reuse, exclusive mutation, independent value regions) all need to know that no reader still holds the previous value. That is a read-set and aliasing proof over a long-lived mutable container, which region analysis does not provide. It is documented as a separate research issue in the decision below.

## 4. Metrics (issue #46 §12)

- Region candidate coverage on this repository (`golife regions ./...`): 506 regions, 9 eligible (all pointer-free iteration cohorts), 497 declined, 1 with a static cycle.
- Analysis cost: 0.45 s for `bench/jsonparse`, 4.5 s wall (8.4 s CPU) for the whole repository, including loading; peak memory was not measured.
- Verified ownership closure: static only. Native region events (PR #63) and the behaviour test (PR #64) verify executed paths; no native region verdict for the benchmark programs was produced.
- Retention and drain (`bench/regioncohort`, 200 000 operations, `getrusage` peak RSS, heap after a forced GC at completion): peak RSS 12 028 KB stock, 12 032 KB individual reuse, 12 084 KB region slab; live heap after completion 0.18 MB stock vs 0.17 MB for both reuse variants. The reuse variants retain at most their buffers or slab (about 1.6 KiB) and nothing accumulates after completion, so completed regions are reclaimed; the workload is too small for RSS to separate the variants.
- Tuned Go (200 000 operations, wall time): stock at GOGC=100 / 400 / off 298 / 276 / 364 ms with 84 / 20 / 0 GC cycles; region slab 222 / 224 / 223 ms with 0 GC cycles in every setting. Tuning the collector narrows the gap (about 19% at GOGC=400) but does not close it, and GOGC=off is slower than stock because every operation then touches fresh memory. Individual reuse was within noise of the slab throughout (section 1), so the table is stock vs tuned vs the inferred reuse; a hand-written reuse variant of this synthetic workload was not written.
- Tail latency (batches of 100 operations, three runs): stock p50 126 µs, p99 394 to 408 µs, max 615 to 681 µs; region slab p50 107 to 109 µs, p99 183 to 235 µs, max 381 to 569 µs. The slab roughly halves p99 here, consistent with removing GC cycles. Single machine, three runs, no confidence intervals.
- Pointer-scannable live memory is zero by construction (all members are pointer-free).
- Native verdict on this workload (PR #67): `golife run -shadow=native -plan=regions` observes the three members clean over 2000 generations of one region, with 3 `unknown_access` events from untracked values (instrumentation noise, as in earlier native runs).

## 5. Decision

Region inference is worth keeping as an **analysis and diagnostic** (ownership roots, escaping children, retention hazards such as slot replacement), because it explains why storage reuse is or is not safe and found a real aliasing bug in the existing transformation. It is **not worth further investment as a pointer-free slab optimisation**: it matched per-site reuse and did not help either holdout.

Further work is justified only as two separate research issues, neither started here:

1. **Pointer-containing regions**: a typed slab with exact pointer layout and a zeroing pass (design in `LIMITATIONS.md` 12.3), needed for returned documents like `jsonparse`'s, plus dependency-scope inference through packages such as `encoding/json`.
2. **Retained-state reuse** (`mutablecache`): ownership replacement or per-slot reuse with a proof that no reader holds the previous value.
