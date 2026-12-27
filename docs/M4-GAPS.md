# Where the gains are on the Apple M4 Max

Investigation into the M4 Max numbers in `docs/PERFORMANCE.md`
(PR #299): timings, memory and compile time, all measured on the same
machine (Apple M4 Max, 16 cores, 48 GiB, macOS 27.3.1, Apple clang
21.0.0, Go 1.27.5, Rust 1.101.0, 2026-12-27), so the three tables are
directly comparable. The i5-8600 tables are not used as evidence here:
different CPU, OS and malloc, and several gaps below are platform
effects, not language effects.

Method: variants of the benchmark programs were built in a temporary
directory with `alloyc -O3` and timed best-of-7 in the same session as
their unmodified counterparts (absolute times drift between sessions;
the ratios within a session are the evidence). Outputs were checked
identical. Memory is `/usr/bin/time -l` peak resident set size. Source
was inspected with `--emit=mir`, `--emit=mir-opt`, `--emit=asm` and
`--no-mir-opt`. One experiment patched `runtime/alloc.c` and was
reverted; nothing in this branch changes compiler behaviour.

## 1. `jsonparse` memory: 52.3 MB against C's 12.4 MB

The only large memory gap (next worst is `wordmap`, 6.0 against 4.2).
It is not the strings, and not the allocator's small blocks. It is
unreserved growth of the `items` slice, repeated once per round.

Evidence, all with identical output:

- Peak grows with rounds at fixed size: 18.9 MB for 1 round,
  53.5 MB for 10 rounds at `document(100000)`; no growth at
  `document(10000)` (3.5 MB either way). Each extra round adds about
  3.8 MB, the size of the final `items` array (131072 capacity ×
  32 bytes).
- Removing every key allocation (reading the key straight from `s`
  with byte comparisons) leaves the peak identical to the byte,
  54,788,096. The compiler already elides those, as
  `docs/PERFORMANCE.md` claims for `s[a:b]` views.
- Storing no names at all leaves the peak at 53.2 MB. Document
  generation alone peaks at 8.4 MB.

Why it grows: `parse` appends in `for s[pos] == '{'`, a condition
loop. `check/room.go` reserves room only for `range` loops and
`for i := 0; i < n; i++` loops, so `items` doubles by `rt_realloc`
every round and the freed arrays stay resident on macOS. The
i5-8600 number (11.9 MB) is the same code: glibc returns the freed
heap to the system; macOS malloc does not. Replacing large-to-large
`realloc` in `rt_realloc` with alloc + copy + free changed the peak
not at all, so the growth path through `realloc` is not the cause.

Reserving does fix it, but not any reserve: `make([]Item, 0, 100000)`
and `make([]Item, 0, 1000)` both peak at 17.5 MB, while
`make([]Item, 0, 65536)` still peaks at 52.1 MB. The difference is
which allocation creates the large array first, not the amount
reserved. Speed barely moves (0.043 s to 0.040 s): this is a memory
gain, not a speed gain.

Gains to pursue, in order:

1. Give `rt_realloc` / large blocks an allocator of their own, like
   the small-block size classes, instead of passing them to `malloc`.
   Freed large blocks would be reused by size rather than left in
   the zone, on every platform.
2. Extend `check/room.go` to condition loops, but only with a small
   initial room (at most the 32 KiB small-block boundary): the
   experiments above show a large initial room does not help, and
   the bound for a condition loop is not known.
3. Until then, the documented advice stands and is now proven:
   give a list its size. `make([]T, 0, n)` is worth 36 MB here.

## 2. `nbody`: 1.52× slower than C

The only large speed gap against C. The generated code is not the
problem: `advance` is already versioned and vectorised two-wide, and
`--no-mir-opt` is no slower (0.316 s against 0.308 s in one session).
A structure-of-arrays rewrite is slower (0.286 s against 0.261 s).
The C and Alloy hot loops have the same number of `fsqrt`s.

The cause is the trip count. `advance` takes `[]Body` and loops to
`len(bodies)`, so LLVM cannot fully unroll or promote the five
bodies; it keeps them in memory and loops. Hard-coding the bound to
5 (the only change, same output) gives 0.161 s against C's 0.147 s
in the same session, against 0.230 s with `len(bodies)`. C gets the
constant for free from `Body bodies[5]`.

Gain: a fixed-size array type (or a constant length the compiler can
prove from construction) would let such state be kept in registers.
This is a language feature, not pass tuning, and it only helps
genuinely fixed-size state: a program whose `n` really is dynamic
gains nothing. No other benchmark in the table is shaped like this.

## 3. `spmv`: 1.11× slower than C — confirmed, no new lever

The versioned fast copy does fire: `--emit=mir-opt` shows it with
only one bounds check left, the gather `x[m.cols[i]]`, which the
language must keep (the index is data). `--no-mir-opt` is the same
time. The remaining cost is the check and the gather itself, which
is what `docs/PERFORMANCE.md` already says about this benchmark.
Short of `rawptr` or proving the range of `cols` (a scan, not
cheaper), there is nothing to take here.

## 4. `inflate` and `deflate`: standard library, not the language

`inflate` is 1.18× the system zlib; `deflate` is 1.43× Go. Both
compare against system implementations, not like-for-like ports.
The Alloy inflater is table-driven with a bit buffer
(`std/compress/flate/inflate.alloy`), not bit-by-bit, so the
language and the optimiser are not implicated. Any gain is in
`std/compress/flate` itself (larger lookup tables, faster match
search), which is ordinary library work, lower priority than the
two items above.

## 5. Compile time: parse is a fixed 22 ms of stdlib parsing

For `examples/pipeline.alloy`, clang takes 196.6 ms of a 242.7 ms
`-O3` build; the Alloy phases take 46.1 ms. The largest of those,
parse at 21.3 ms, does not depend on the program: a program with
no imports parses in 23.8 ms, one importing only `fmt` in 21.8 ms.
`embedded()` (`driver/frontend.go`) parses all 85 std files
(844 KiB) before the checker picks what is imported; the prelude
is only 14 files (100 KiB). Most of the parse time is for packages
the program does not use.

Gain: parse lazily — prelude always, other packages on first import.
The `runtime` phase (16.8 ms in the PR measurement) is a cache
lookup once the runtime is compiled; a cold runtime build dominates
the first compile, which is a separate, one-off cost. The `-O0`
build (0.104 s against 0.241 s at `-O3`) already avoids inlining
the runtime, as documented.

## Summary

| Gap | Cause | Gain |
|---|---|---|
| `jsonparse` memory, 4.2× C | Unreserved growth in a condition loop; freed large blocks stay resident under macOS malloc | Large-block allocator of our own; small-room reservation for condition loops |
| `nbody` speed, 1.52× C | Runtime trip count stops unrolling/promotion of 5 bodies | Fixed-size array type or proven constant length |
| `spmv` speed, 1.11× C | Data-dependent gather check that must stay | None found (documented already) |
| `inflate` / `deflate` | System library implementations | `std/compress/flate` maturity |
| Compile time, 22 ms parse | All 85 std files parsed on every build | Lazy parsing of non-prelude packages |

Apart from the four gaps above, timing is within about 15% of C
(mostly within a few percent, and several ahead of it), and memory
is within 17% of C except `jsonparse` and
`wordmap` (1.43×, the string-list key layout already described in
`docs/PERFORMANCE.md`).
