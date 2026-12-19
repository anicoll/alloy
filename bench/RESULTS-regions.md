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

`golife regions bench/jsonparse` reports **0 regions**. Answers to the questions of §10, with the proof boundary stated:

- *Allocation sites in a common ownership cohort / share of allocated bytes:* none and 0%. In application scope the document is `var p post` passed as `&p` through `interface{}` to `json.Unmarshal`, an out-of-scope callee. Every allocation that makes up the document (strings, the `Comments` and `Tags` backing arrays, the metadata map) and the decoder state are made inside `encoding/json`. The region analysis models in-scope code only, so it neither attributes nor reclaims them. Attributing allocated bytes to the aggregate needs dependency-scope analysis of the decoder, which this iteration does not do.
- *Decoder temporaries versus document-owned allocations, and references preventing closure:* not distinguishable at this boundary; the blocker is the unknown callee receiving `&p`.
- *What storage could be reused without changing semantics:* the input copy (`scratch`) is a pointer-free buffer handled by existing buffer reuse. Reusing the destination document across iterations is what the hand-reuse variant does; it changes which values later `Unmarshal` calls overwrite in place (the caller observes aliasing and mutation), so it is ownership replacement of a retained value, not region reuse, and is not inferred.
- *How much of the manual reduction is automatically recoverable:* the issue's 92.8% comes from the destination reuse above, which this work cannot recover. Unresolved obligations: dependency-scope region inference through `encoding/json`, and proof that the caller never observes the old document after reuse.

## 3. mutablecache holdout (issue #46 §11)

`golife regions bench/mutablecache` finds the cache map and its values as a region and reports `ownership_closure=proven`, `lifetime_safety=proven`, **`bounded_retention=unknown`, `reclamation_progress=unknown`**, declined with `slot_replacement`: each put stores a fresh in-loop allocation into a map that outlives the loop, overwriting an older value. A cache-wide region would keep every historical value until the cache dies, defeating reuse. `testdata/region_cache` pins this, with an append-only accumulation as the control that is not flagged.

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
