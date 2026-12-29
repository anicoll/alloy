# Performance

Speed of the compiled program comes second only to memory safety. The yardstick
is natural C built with `clang -O3 -march=native`. A program is compiled as one
module, for the CPU of the building machine (`-cpu baseline` or a CPU name to
ship elsewhere), and linked with the runtime by full LTO.

## What the compiler does

You can rely on these. The passes that could change behaviour (hoisting, alias
marks, check and drop removal) have tests that they don't fire when they mustn't.

- **No hidden costs.** No garbage collector, reference counts (except
  `shared`), boxing, dictionaries or type information at run time. Generic
  functions and closures passed to `map`, `filter`, `fold`, `sort_by` and so on
  are compiled for each use; with the closure written in place no call through a
  pointer is left.
- **Moves are copies of at most the header.** Drops of moved or empty values
  disappear.
- **Bounds checks stay unless proven redundant.** `for i := 0; i < len(xs); i++`,
  `range`, a second use of the same index, and a binary-search midpoint
  `lo + (hi-lo)/2` with `lo < hi <= len(xs)` need none; dividing a proven
  non-negative value by a power of two becomes a shift. In the usual counted
  loops the remaining checks don't stop vectorisation: LLVM runs the vector loop
  up to the first index that would fail. There is no switch to turn checks off.
- **List headers leave loops** (`opt/hoist.go`). In `c[i][j] += x * b[k-1][j]` the
  rows `c[i]` and `b[k-1]` and the checks of `i` and `k-1` are done once before the
  loop, if nothing in the loop can replace the row or change the index. The
  program still panics at the same check with the same message. This works for
  what the loop does before its first branch or call.
- **Counted loops get a copy without checks** (`opt/version.go`). For `for i := lo; i
  < hi; i++ { s += xs[i+k] * m[r][i] }` a test in front of the loop asks once whether every
  index of every round is in range; if so the copy runs, otherwise the loop as
  written, which panics where it must. The bounds, offsets, factors and lengths must not
  change in the loop, the counter only by a constant at the end of a round. An index looked
  up in a list (`x[cols[i]]`) keeps its check. A loop left with such a check can't be
  vectorised, so its copy is made for any number of rounds; other loops need four.
- **Interpreters jump from each instruction to the next** (`opt/dispatch.go`). In `for { op :=
  code[pc]; pc++; match op { .. } }` each arm gets its own copy of the check of `pc`, the load of
  `op` and the jump, up to 16 statements, if at least six arms go back to the switch. The
  processor then predicts a jump for each instruction instead of one for all. This holds for
  loops with a condition and a step too.
- **Small functions with a check are copied into loops first** (`opt/inline.go`), so that the
  checks inside `img.at(x, y)` or `grid.set(x, y, v)` count as the loop's own. This holds for
  functions of up to 40 statements that check a bound or return an `int` (`g.idx(x, y)`), without
  loops, drops or other calls, and which don't store through one borrow while they have another.
  LLVM inlines the rest: for arithmetic on floats and for closures ours gained nothing, or lost.
  Stack traces still show the function, its line and the line of the call.
- **No gather instructions** on x86. LLVM vectorises lookups such as `t[idx[i]]` and strides
  with them, and they are slow on many CPUs: such loops took 2 to 5 times as long as without.
- **Numbers and headers never alias** (`codegen/alias.go`). Storing into a list
  of numbers, or of structs of numbers, doesn't make the program reload any
  list's address or length. Borrowed parameters are `noalias`.
- **`?` costs a compare and a branch**, and disappears with inlining. Arms that
  make an `Err` are laid out away from the main path (`opt/likely.go`).
- **Copies nobody can tell from a borrow or a move are not made** (`own/improve.go`).
  `total[string(b)] += 1`, `f(x.clone())` where `f` only reads, and `x.clone()` at
  the last use of `x` copy nothing. The parts that `strings.Split`, `SplitN` and
  `Fields` return stay views of the string where they are only read and the string
  doesn't change before their last use (`own/pieces.go`). The compiler makes the change and runs the
  borrow checker on the result: it stays only if the program would also have been
  accepted written that way. Types with a `clone` or `drop` method are left alone.
- **`a + b + c` allocates once**, and `s += a + b` appends twice.
- **Large values are passed by address**, without a copy if the caller's can't
  change during the call. A callee that writes to its parameter makes the copy.
- **Small lists live in the frame** (`opt/stack.go`): literals, and `make([]T, n)`
  with a constant `n` up to 256 bytes, if they are never appended to, moved or
  lent mutably as a whole.
- **Boxes and environments live in the frame** (`opt/frame.go`): a `box(v)`,
  `&T{..}` or the captures of an `own func` of up to 256 bytes that can't outlive
  the function cost no allocation. Reading, changing and lending one (to tasks
  too) is fine, and so is moving it to another local. Returning, storing,
  sending or capturing it, or passing it to an `own` parameter, puts it on the
  heap; a func value may also go to an `own` parameter of a function that only
  calls it. A frame takes 1 KiB of them, that of a function that may call itself
  (through a func value or an interface too) 64 bytes, so that recursion doesn't
  need much more stack.
- **Loops that append every round reserve first** (`check/room.go`): `for _, x := range
  xs { out = append(out, f(x)) }` allocates `out` once. Not if the loop has a
  `break`, `continue`, `return` or `?`: then give `out` its room yourself.
- **`make([]T, n)` asks for zeroed memory in one call**, so a large list comes
  from `calloc` and its fresh pages are zeroed by the kernel as they are first
  touched, not by an eager `memset`.
- **`error` is one pointer**, so `Result[void]` and `Option[error]` are too.
- **Maps keep string keys of up to 23 bytes in the entry.** `m[k] += 1` allocates
  only for a new key that is longer.
- `a * b + c` on floats may become one fused multiply-add, as with clang.
  Floats are otherwise never reordered, so a sum over `[]float64` is not
  vectorised, just as in C without `-ffast-math`.

## What to write for best speed

- `for _, x := range xs`, or an index compared with `len(xs)`. A bound that
  comes from elsewhere costs a check for each index.
- Give a list its size: `make([]T, 0, n)`, `reserve(n)`. `map` does so itself.
- Keep results of helper calls out of the first statements of hot loops: a call
  that isn't inlined ends the part that can be hoisted.
- Clone late. `s[a:b]`, `strings.TrimSpace`, `Scanner.Text` and borrows of
  elements allocate nothing; `.clone()` and `string(..)` do. `strings.Split`
  allocates the list, and the parts too if you change them, move them out or
  return the list.
- Give a map its size too, if you know it: `make(map[string]int, n)`, `m.reserve(n)`.
  Keys over 23 bytes cost an allocation and one more cache miss per lookup.
  Integer keys are the cheapest.
- `parallel(items, f)` or a task for each large piece. A task costs well under a
  microsecond, so a piece of work should take several.

## Results

Best of 7 runs in seconds, process start included, from `bench/run.sh -n 7`.

### Intel Core i5-8600

The machine:

- CPU: Intel Core i5-8600, 6 cores, 3.10 GHz base, 4.30 GHz max, turbo on,
  no governor tuning
- RAM: 31 GiB
- OS: Linux 7.3.10, x86_64
- Toolchains: clang 23.1.5, Go 1.27.5, Rust 1.99.1
- Date: 2026-12-27, the machine was otherwise idle

Go and Rust are shown where a version exists. calcexpr, lz, logagg, dijkstra, lru,
bigint, sha256, csvagg, raytrace and editdist are the larger programs.

| Benchmark | Alloy | C | Go | Note |
|---|---|---|---|---|
| bigint | 0.175 | 0.176 | 0.172 | C++ |
| binarytrees | 0.671 | 2.246 | 1.372 |  |
| blur | 0.023 | 0.038 | - |  |
| bsearch | 0.446 | 0.440 | - |  |
| calcexpr | 0.159 | 0.313 | 0.313 |  |
| closures | 0.057 | 0.073 | - |  |
| csvagg | 0.069 | 0.121 | 0.208 | C++ |
| deflate | 1.307 | 4.131 | 1.006 | C is the system's zlib |
| deflate1 | 1.124 | 2.631 | 1.418 | C is the system's zlib |
| dijkstra | 0.121 | 0.104 | 0.136 | C++, Rust: 0.095 |
| editdist | 0.294 | 0.425 | 0.291 | C++, Rust: 0.429 |
| fannkuch | 1.992 | 2.032 | 2.315 |  |
| fft | 0.065 | 0.058 | - |  |
| histogram | 0.073 | 0.078 | - |  |
| inflate | 0.790 | 1.350 | 2.240 | C is the system's zlib |
| interp | 0.199 | 0.227 | - |  |
| intmap | 0.070 | 0.108 | - |  |
| jsonparse | 0.065 | 0.068 | 0.110 |  |
| kmeans | 0.058 | 0.060 | - |  |
| linkedlist | 0.063 | 0.132 | - |  |
| logagg | 0.078 | 0.121 | 0.174 | C++ |
| lru | 0.191 | 0.347 | 0.307 | C++ |
| lz | 0.155 | 0.155 | 0.184 |  |
| mandelbrot | 0.106 | 0.105 | 0.146 |  |
| matmul | 0.097 | 0.098 | 0.308 |  |
| matrix2d | 0.057 | 0.061 | - |  |
| nbody | 0.208 | 0.206 | 0.446 |  |
| parsum | 0.178 | 0.177 | - |  |
| pingpong | 0.033 | 1.155 | 0.069 | the same |
| prefixsum | 0.080 | 0.080 | - |  |
| printints | 0.084 | 0.272 | - |  |
| raytrace | 0.021 | 0.020 | 0.101 | C++ |
| readlines | 0.130 | 0.292 | - |  |
| runes | 0.081 | 0.102 | - |  |
| sha256 | 0.099 | 0.097 | 0.127 | Rust: 0.094 |
| sieve | 0.315 | 0.308 | 0.318 |  |
| sortints | 0.818 | 1.222 | 0.861 | C is `qsort`, which can't inline the comparison. C++ `std::sort`: 0.704 |
| spawn | 0.020 | 2.057 | 0.041 | C starts OS threads: not like for like, compare with Go |
| spectralnorm | 0.093 | 0.089 | 0.122 |  |
| spmv | 0.092 | 0.086 | - |  |
| stencil | 0.116 | 0.110 | - |  |
| strbuild | 0.089 | 0.090 | 0.152 |  |
| structlist | 0.137 | 0.138 | - |  |
| tryresult | 0.027 | 0.024 | - |  |
| vecmath | 0.083 | 0.084 | - |  |
| wordmap | 0.109 | 0.123 | 0.167 | C: hand-written fixed-size table that borrows its keys. C++ `std::unordered_map`: 0.259, Rust `HashMap`: 0.225 |

Where Alloy is behind:

- **fft** (about 12%): the butterfly loop runs from a checked copy. Its
  per-block test and its three pointer bumps with a countdown cost more than
  C's unchecked loop, which shares one offset between its two accesses.
- **spmv** (about 7%): inside `times`, not in `normalize` (the same time in
  both). The index `x[m.cols[i]]` keeps its check, by design, but adding that
  check to the C loop costs nothing measurable — the loop is bound by the
  multiply-add chain. A validation scan of `cols` per row costs far more
  (about 30%) than the check does, so the check stays. The `vals[i]` and
  `cols[i]` checks are proven once per row, and that per-row test is the
  likely remainder.
- **wordmap**: the C version is a fixed-size table written for this
  program, and its words are rows of 16 bytes. In Alloy the words are strings in a
  list, so each lookup first follows a pointer to the word. The same C program with
  its words behind pointers takes as long as Alloy. Go's map was even in this
  run, and slower in others. Rust's default hash is made to resist attacks.
- **sieve**, **stencil** and **spectralnorm** are a few percent behind C. Sieve's
  loops match C's instruction for instruction; the difference is in loop shape
  (LLVM unrolls Alloy's outer loop by two) and is within run-to-run noise.

### Apple M4 Max

The machine:

- CPU: Apple M4 Max, 16 cores
- RAM: 48 GiB
- OS: macOS 27.3.1, arm64
- Toolchains: Apple clang 21.0.0, Go 1.27.5, Rust 1.101.0
- Date: 2026-12-27, the machine was otherwise idle

Go and Rust are shown where a version exists. calcexpr, lz, logagg, dijkstra, lru,
bigint, sha256, csvagg, raytrace and editdist are the larger programs.

| Benchmark | Alloy | C | Go | Note |
|---|---|---|---|---|
| bigint | 0.165 | 0.158 | 0.146 | C++ |
| binarytrees | 0.463 | 0.713 | 0.511 |  |
| blur | 0.032 | 0.034 | - |  |
| bsearch | 0.161 | 0.155 | - |  |
| calcexpr | 0.097 | 0.186 | 0.123 |  |
| closures | 0.041 | 0.045 | - |  |
| csvagg | 0.035 | 0.070 | 0.087 | C++ |
| deflate | 0.792 | 2.315 | 0.554 | C is the system's zlib |
| deflate1 | 0.718 | 1.382 | 0.895 | C is the system's zlib |
| dijkstra | 0.051 | 0.056 | 0.072 | C++, Rust: 0.051 |
| editdist | 0.085 | 0.088 | 0.126 | C++, Rust: 0.128 |
| fannkuch | 1.357 | 1.480 | 1.514 |  |
| fft | 0.028 | 0.027 | - |  |
| histogram | 0.066 | 0.077 | - |  |
| inflate | 0.458 | 0.389 | 1.461 | C is the system's zlib |
| interp | 0.112 | 0.152 | - |  |
| intmap | 0.030 | 0.072 | - |  |
| jsonparse | 0.045 | 0.039 | 0.045 |  |
| kmeans | 0.017 | 0.017 | - |  |
| linkedlist | 0.058 | 0.061 | - |  |
| logagg | 0.038 | 0.082 | 0.075 | C++ |
| lru | 0.076 | 0.158 | 0.161 | C++ |
| lz | 0.085 | 0.086 | 0.092 |  |
| mandelbrot | 0.034 | 0.033 | 0.039 | C and Go differ; Alloy matches C |
| matmul | 0.071 | 0.071 | 0.146 |  |
| matrix2d | 0.051 | 0.052 | - |  |
| nbody | 0.214 | 0.141 | 0.591 |  |
| parsum | 0.032 | 0.032 | - |  |
| pingpong | 0.025 | 0.862 | 0.044 | the same |
| prefixsum | 0.070 | 0.071 | - |  |
| printints | 0.066 | 0.224 | - |  |
| raytrace | 0.013 | 0.013 | 0.051 | C++ |
| readlines | 0.116 | 0.426 | - |  |
| runes | 0.071 | 0.068 | - |  |
| sha256 | 0.066 | 0.065 | 0.094 | Rust: 0.066 |
| sieve | 0.112 | 0.112 | 0.100 |  |
| sortints | 0.501 | 0.773 | 0.648 | C is `qsort`, which can't inline the comparison. C++ `std::sort`: 0.193 |
| spawn | 0.020 | 0.765 | 0.034 | C starts OS threads: not like for like, compare with Go |
| spectralnorm | 0.073 | 0.074 | 0.084 |  |
| spmv | 0.061 | 0.055 | - |  |
| stencil | 0.320 | 0.299 | - |  |
| strbuild | 0.066 | 0.065 | 0.092 |  |
| structlist | 0.079 | 0.080 | - |  |
| tryresult | 0.013 | 0.016 | - |  |
| vecmath | 0.051 | 0.047 | - |  |
| wordmap | 0.045 | 0.059 | 0.090 | C: hand-written fixed-size table that borrows its keys. C++ `std::unordered_map`: 0.131, Rust `HashMap`: 0.105 |

Where Alloy is behind, on this machine:

- **nbody** is the clearest gap: 0.214 against C's 0.141, where the two were
  level on the i5-8600. **spmv** and **stencil** are a few percent behind C,
  as on the i5-8600.
- **wordmap** goes the other way here: Alloy 0.045 against C's 0.059, where
  the fixed-size C table was ahead on the i5-8600.

### Cost of `-overflow=panic`

Best of 7 interleaved runs (plain and flagged alternating, order reversed
every other round), Alloy only at `-O3`, on the i5-8600 machine above
(clang 23.1.5, 2026-12-29). The machine was not idle: other work ran during
the measurement (load average between 5 and 9 on 6 cores), so ratios near
1.0 are within noise. Every program printed the same output with the flag
as without it, except `interp` below.

| | Flagged / plain |
|---|---|
| median (45 benchmarks) | 1.05x |
| geometric mean | 1.25x |
| blur | 37x |
| stencil | 5.4x |
| prefixsum | 1.9x |
| closures | 1.9x |
| runes | 1.8x |
| histogram | 1.7x |
| spectralnorm | 1.6x |
| parsum | 1.6x |

Most programs hardly notice the checks. The loop benchmarks above are hit
hard; the likely reason is that the overflow checks stop LLVM vectorising
them, which assembly inspection has not confirmed. The loop-versioning
pass is also skipped under the flag (its range-test sums assume wrapping
arithmetic), which costs more on some of these loops. `editdist` measured
0.91x — faster with the checks — and that is unexplained.

`interp` does not finish with the flag. Its program computes
`sum = sum * 3 + i - 1` for ten million rounds, which passes the largest
`int` at about round 40 and then relies on wrapping, like the C version it
must match. That is deliberate wrapping arithmetic, not a bug in the
benchmark, so the program is left as it is: under `-overflow=panic` it
panics with `integer overflow: ... * 3`. Code that means to wrap should
use unsigned types (which keep wrapping) or stay unflagged.

### How to measure

`bench/run.sh [-n runs] [name...]` builds everything, checks that all versions
print the same and shows the best time. On a busy machine compare instruction
counts instead: build with `-cpu x86-64-v3` (valgrind doesn't know AVX-512) and
run `valgrind --tool=callgrind`. `alloyc build --emit=mir-opt`, `--emit=llvm` and
`--emit=asm` show what became of a loop.

Numbers on different machines are not comparable: the C and Rust sides are built
`-march=native`, and every CPU, OS and toolchain differs. Record what you
measured on, as above: CPU model and core count, RAM, OS and version, the
version of each toolchain (`clang --version`, `go version`,
`rustc --version`), the date and whether the machine was idle. One table per
machine, never two machines on one scale.

To reduce the noise on each platform:

- **Linux**: set the governor to performance before timing
  (`cpupower frequency-set -g performance`).
- **macOS**: there is no governor switch; close other apps, let the machine idle
  for a minute, and time after the first warm-up run.
- **Windows**: set the power plan to High performance, and close other apps the
  same way.

### Profiles

```sh
alloyc build --pgo=collect -o app   # needs clang's compiler-rt
./app typical input                 # adds to app.profile/
alloyc build --pgo=app.profile -o app
```

The counts steer inlining and the order of the code. On `interp` this saved about
a fifth; on calcexpr, jsonparse and lru nothing beyond the noise.

## Memory

Peak resident memory in MB.

### Intel Core i5-8600

Median of three runs from `bench/mem.sh` (peak via GNU `time -v`),
2026-12-27.

| | Alloy | C or C++ | Go |
|---|---|---|---|
| binarytrees | 18.1 | 34.1 | 36.3 |
| csvagg | 43.7 | 46.6 | 63.6 |
| editdist | 118.7 | 72.4 | 139.7 |
| jsonparse | 11.9 | 12.3 | 25.1 |
| logagg | 41.8 | 37.3 | 56.2 |
| lru | 3.7 | 5.0 | 6.4 |
| sieve | 21.3 | 21.3 | 40.7 |
| wordmap | 5.9 | 5.0 | 6.7 |

Blocks up to 32 KiB come from lists of each thread, by size class. Spans of 64 KiB
belong to one class while any of their blocks is in use. When the program would
grow although a quarter or more of its memory lies free, spans that are free as a
whole are taken back for any class. A program that fills 32 MB with blocks of
one size, frees them and goes on to the next, for 32 sizes, stays at 55 MB (C 70,
Go 110; it was 529 before). One live block still keeps its span, and memory of
small blocks is never handed back to the system.

### Apple M4 Max

Median of three runs from `bench/mem.sh` (peak via `/usr/bin/time -l`),
2026-12-27, the machine otherwise idle.

| | Alloy | C or C++ | Go |
|---|---|---|---|
| binarytrees | 17.7 | 17.6 | 41.7 |
| csvagg | 47.4 | 49.8 | 65.0 |
| editdist | 119.8 | 124.3 | 145.6 |
| jsonparse | 24.5 | 12.4 | 28.2 |
| logagg | 54.0 | 46.2 | 59.4 |
| lru | 3.8 | 3.3 | 9.4 |
| sieve | 20.7 | 20.6 | 43.5 |
| wordmap | 6.0 | 4.2 | 9.7 |

`jsonparse` is still the outlier, but by half as much: Alloy peaks at
24.5 MB here against 11.9 MB on the i5-8600, with C and Go as before.
The large-block allocator reuses freed blocks by size instead of
leaving them resident in the system malloc zone, which is what the
52.3 MB was; the rest is the `items` list doubling through its
intermediate sizes, each kept once by the class pool.

## Compile time

### Intel Core i5-8600

`examples/pipeline.alloy` (86 lines, no arguments or input), from
`bench/compile.sh`: best of 5 runs, `ALLOYC_CACHE=off` for the builds,
2026-12-27.

| | `-O0` | `-O1` | `-O3` |
|---|---|---|---|
| Build | 0.194 s | 0.221 s | 0.236 s |

A second `alloyc run`, taken from the cache, takes 0.109 s. The `--time`
breakdown of one `-O3` build: clang takes 139.1 ms of the 235.1 ms total,
the Alloy phases together 96.0 ms.

| Phase | ms |
|---|---|
| parse | 60.0 |
| check | 4.0 |
| lower | 1.3 |
| borrow | 2.5 |
| opt | 5.0 |
| runtime | 16.6 |
| codegen | 6.6 |
| clang | 139.1 |

`-O0` and `-O1` link without inlining the runtime. The cache keeps the last
100 programs; `ALLOYC_CACHE=off` turns it off.

### Apple M4 Max

`examples/pipeline.alloy` (86 lines, no arguments or input), from
`bench/compile.sh`: best of 5 runs, `ALLOYC_CACHE=off` for the builds,
2026-12-27, the machine otherwise idle.

| | `-O0` | `-O1` | `-O3` |
|---|---|---|---|
| Build | 0.104 s | 0.113 s | 0.241 s |

A second `alloyc run`, taken from the cache, takes 0.066 s. The `--time`
breakdown of one `-O3` build: clang takes 196.6 ms of the 242.7 ms total,
the Alloy phases together 46.1 ms.

| Phase | ms |
|---|---|
| parse | 21.3 |
| check | 0.7 |
| lower | 0.6 |
| borrow | 1.3 |
| opt | 2.9 |
| runtime | 16.8 |
| codegen | 2.5 |
| clang | 196.6 |