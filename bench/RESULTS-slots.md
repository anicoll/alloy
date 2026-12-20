# Persistent slot ownership evaluation (issue #76)

> **Audit note (issue #92).** After the slot-reuse fixes (`ST-001`, `ST-002`, `CC-004`) `bench/slotcache` has no transformable slot site (a call sits between the `make` and the store), so `bench/eval-slots.sh` no longer exercises the slot transformation and its "generated" variant is stock code. The untouched `mapcache` control is 1.109 times slower in a differently built binary, a layout artefact of about 10% (PERF-008). See [`docs/audit/performance.md`](../docs/audit/performance.md). Historical results below are unchanged.

Tool: `golife slots`, `golife run -shadow=native -plan=slots`, `golife reuse -slots`. Go 1.27.5, linux/amd64, one machine, GOMAXPROCS 6. Timings are three alternating repetitions per variant (`bench/eval-slots.sh`), ranges are min to max, not a statistical protocol. Raw output and the generated-code report are in `bench/results/slots/`. Every variant of every workload and operation count prints the same checksum (`slotcache-summary.txt` reports no mismatch).

## 1. The original mutablecache workload

`golife slots bench/mutablecache` (`slots-mutablecache.txt`) finds one root, the hand-written `handCache.vals`, and no store to transform: its value comes from existing storage (`stored_value_unknown`), which is the manual reuse the issue measures against. The stock path builds a **map** (`cache := make(map[int][]byte)`) inside `runStock`: a local container, not a persistent ownership root, and map slots are outside the supported subset (`unbounded_slot_identity`). So Alloy does not rewrite the original program, and the automatic result below is on a structurally equivalent workload with the slots in an array held by a struct (`bench/slotcache`, 1024 slots, 64-byte values), which is the shape the issue's section 2 asks to start from. The manual reference on the original (`mutablecache-map.txt`, 200 000 puts): stock 17.6 million ops/s, hand-reuse 46.9 million ops/s, live heap 2.2 MB against 0.24 MB.

## 2. Automatic per-slot reuse on `bench/slotcache`

200 000 and 2 000 000 puts (20 000 in the raw file). "Tuned" is stock at GOGC=400. "Manual" is `-mode hand` (reuse the slot's buffer if it fits, otherwise allocate). ns/op is wall time of one single-threaded run; allocs/op and bytes/op are Go runtime counters.

| Workload | Puts | Stock ns/op | Tuned | Manual | `golife reuse -slots` | allocs/op stock → generated |
|---|---:|---:|---:|---:|---:|---|
| uniform | 200 000 | 79 to 83 | 87 to 92 | 50 to 52 | 44 to 47 | 1.000 → 0.005 |
| uniform | 2 000 000 | 68 to 69 | 82 to 85 | 46 to 49 | 41 to 42 | 1.000 → 0.001 |
| skewed (90% on 10 slots) | 2 000 000 | 69 to 71 | 82 to 86 | 46 | 41 | 1.000 → 0.001 |
| hot (one slot) | 2 000 000 | 68 to 71 | 81 to 82 | 47 | 41 to 42 | 1.000 → 0.000 |
| variable (16 to 256 bytes) | 2 000 000 | 131 to 134 | 153 to 157 | 109 to 110 | 106 to 107 | 1.000 → 0.003 |
| oversized (1 in 200 is 8 KiB) | 2 000 000 | 97 to 100 | 121 to 124 | 74 to 76 | 70 to 71 (bound 1 MiB), 77 to 79 (bound 4 KiB) | 1.000 → 0.001 / 0.010 |
| read-heavy (9 reads per put) | 2 000 000 | 238 to 239 | 258 to 262 | 215 to 217 | 213 | 1.000 → 0.001 |

Findings:

- **Generated reuse matches or beats the manual reference** (uniform 200 000: 44 to 47 ns against 50 to 52 ns; the generated code skips the redundant `clear` when a copy overwrites the value and the manual reference does not). Against stock, wall time falls by about 40% on the uniform, skewed and hot workloads, 20% on variable-size values, 28% on the oversized mix and 11% on read-heavy (a put is then a tenth of the work).
- **Tuning the collector does not help here**: GOGC=400 is 10% to 20% slower than stock in wall time and uses about twice the peak RSS (181 MB against 97 MB at 2 000 000 puts).
- **Peak RSS** at 2 000 000 puts: stock 97 MB, tuned 181 MB, manual and generated 50 MB. About 48 MB of every figure is the benchmark's own operation array, so the garbage-driven part falls from about 49 MB to about 2 MB.
- **Noise floor**: the generated binary measures 10% slower than stock on `mapcache` (97 to 101 ns against 87 to 91 ns), a workload the rewrite does not touch. The cause was not identified (build layout is the suspect), so differences below about 10% in this table, such as read-heavy, are not claims.
- Rejected workloads are unchanged, as they must be: `retained` (a reader keeps what `Get` returned; the kept values are checked to be intact), `lockedget` (a lock-protected `Get` returns the slot) and `worker` (a single-owner goroutine performs the puts) all report 1.000 allocs/op with and without the tool, and `golife reuse -slots` names the blocker for each (`reader_returns_alias`, `reader_retains`, `concurrent_access_possible`).

## 3. Retention across operation counts

Live heap after a forced GC, with the cache still reachable (`liveAfterDrain` in the raw file), uniform 64-byte values, 20 000 / 200 000 / 2 000 000 puts: stock 252 / 252 / 252 KiB, generated 252 / 252 / 252 KiB. The retained storage is independent of the number of replacements. The negative control from #46 on the original access pattern (`regionretention.txt`, a cache-wide region): 144 KB for the stock cache against 1.9 MB, 17.8 MB and 174 MB, 13x, 125x and 1216x more and growing with puts.

Retained *capacity* is bounded by the bound, not by the live data. With 8 KiB values arriving one in 200, the 1 MiB default bound lets a slot keep an 8 KiB buffer once it has held one: live heap after drain is 0.93 MiB, 5.3 MiB and 8.2 MiB at the three counts (saturating at 1024 slots times 8 KiB) against 0.28 MiB for stock. With `-max-retain=4096` the oversized buffer is dropped at the next replacement and the live heap is 291, 291 and 284 KiB, at the price of a slower run (77 to 79 ns against 70 to 71 ns, still 20% under stock). The bound is therefore the knob that trades speed for retained capacity; the default is not a safe choice for caches whose value sizes have a long tail.

## 4. Maps and concurrent containers

- **Maps**: not extended. A hand-written per-key reuse over a map (`mapcache`, 2 000 000 puts) runs at 75 to 76 ns against 87 to 91 ns stock, a 14% gain, against 40% for array slots, because the extra lookup of the previous value costs about as much as the allocation it saves. Map slots also have unbounded identity, observable iteration order, deletion and key-evaluation effects, and a lookup that may be a returned alias. Decision: keep maps declined with `unbounded_slot_identity`; revisit only if a workload shows map-held fresh values where the allocation dominates.
- **Concurrent containers**: not extended. Any store or reader reachable from a `go` statement is declined (`concurrent_access_possible`), and a lock is recorded but does not make a reader's lifetime bounded. The seeded plans in `testdata/native_slots` show the failure the decision avoids: a goroutine holding a slot's value across a replacement is caught only by the retirement, not by the lock. Safe concurrent reuse would need reader lifetime evidence (epochs or ownership transfer through channels), which is a separate research issue.

## 5. Not measured

Tail latency (batch percentiles) and peak outstanding generations were not measured; only throughput, allocation counts, GC counts, live heap after drain and peak RSS were. Native verdicts are on fixtures (`testdata/native_slots`), not on `bench/slotcache`: the instrumenter follows the statement shapes of the fixtures, and the benchmark's stores and readers go through helper methods it does not plan.
