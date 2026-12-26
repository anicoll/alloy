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
  `range` and a second use of the same index need none. In the usual counted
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
- **Strided structs of `float64` aren't vectorised** (`strides` in `opt/version.go`). In `b :=
  w[k*step]` with a variable `step`, LLVM fills a vector for each field one number at a time. If a
  counted loop reads neighbouring `float64` fields that way, its copy without checks asks LLVM not
  to. It still packs the fields of one element. Six such loops took 7 to 60 % less time. Loops
  that read one field, or `float32`, are left alone, because there the vectors often pay.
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
A cloud machine with 4 virtual CPUs, clang 18.1.3, Rust 1.97, 2026-12-24.
**The machine was shared with other jobs. Differences under 15 % are noise.**
Go and Rust are shown where a version exists. calcexpr, lz, logagg, dijkstra, lru,
bigint, sha256, csvagg, raytrace and editdist are the larger programs.

| Benchmark | Alloy | C | Go | Note |
|---|---|---|---|---|
| bigint | 0.219 | 0.200 | 0.245 | C++ |
| binarytrees | 0.653 | 1.338 | 3.625 |  |
| bsearch | 0.580 | 0.620 | - |  |
| calcexpr | 0.140 | 0.218 | 0.468 |  |
| closures | 0.065 | 0.065 | - |  |
| csvagg | 0.068 | 0.106 | 0.230 | C++ |
| dijkstra | 0.159 | 0.176 | 0.207 | C++, Rust: 0.148 |
| editdist | 0.284 | 0.399 | 0.448 | C++, Rust: 0.449 |
| fannkuch | 1.769 | 2.113 | 2.218 |  |
| histogram | 0.059 | 0.068 | - |  |
| interp | 0.258 | 0.281 | - |  |
| intmap | 0.099 | 0.130 | - |  |
| jsonparse | 0.063 | 0.062 | 0.152 |  |
| linkedlist | 0.087 | 0.150 | - |  |
| logagg | 0.110 | 0.106 | 0.205 | C++ |
| lru | 0.168 | 0.249 | 0.352 | C++ |
| lz | 0.170 | 0.144 | 0.223 |  |
| mandelbrot | 0.159 | 0.163 | 0.141 |  |
| matmul | 0.171 | 0.171 | 0.313 |  |
| matrix2d | 0.120 | 0.110 | - |  |
| nbody | 0.200 | 0.176 | 0.405 |  |
| parsum | 0.186 | 0.196 | - |  |
| pingpong | 0.035 | 5.112 | 0.093 | the same |
| prefixsum | 0.091 | 0.088 | - |  |
| printints | 0.109 | 0.236 | - |  |
| raytrace | 0.020 | 0.016 | 0.106 | C++ |
| readlines | 0.147 | 0.237 | - |  |
| runes | 0.073 | 0.099 | - |  |
| sha256 | 0.089 | 0.100 | 0.134 | Rust: 0.097 |
| sieve | 0.341 | 0.329 | 0.367 |  |
| sortints | 0.766 | 1.454 | 1.106 | C is `qsort`, which can't inline the comparison. C++ `std::sort`: 0.719 |
| spawn | 0.057 | 3.360 | 0.092 | C starts OS threads: not like for like, compare with Go |
| spectralnorm | 0.105 | 0.119 | 0.100 |  |
| stencil | 0.220 | 0.205 | - |  |
| strbuild | 0.109 | 0.094 | 0.207 |  |
| structlist | 0.080 | 0.086 | - |  |
| tryresult | 0.015 | 0.020 | - |  |
| vecmath | 0.089 | 0.089 | - |  |
| wordmap | 0.203 | 0.126 | 0.201 | see below. C++ `std::unordered_map`: 0.288, Rust `HashMap`: 0.402 |

Where Alloy is behind:

- **wordmap** (1.6 times the C): the C version is a fixed-size table written for this
  program, and its words are rows of 16 bytes. In Alloy the words are strings in a
  list, so each lookup first follows a pointer to the word. The same C program with
  its words behind pointers takes as long as Alloy. Go's map was even in this
  run, and slower in others. Rust's default hash is made to resist attacks.
- **lz**, **nbody**, **raytrace** and **bigint** were 10 to 25 % behind in this run. In the
  later one below they are within 5 %. bigint lost its time to a branch on the carry that the
  processor can't predict; the C++ chose without a branch, and now the Alloy does too.

### Numeric programs

Best of 15 runs in milliseconds, 2026-12-25, on another, also shared machine. Alloy, the
compiler before the last changes and C took turns in random order. clang was used with its
defaults, so with gather instructions, which is why it loses fft: without them it takes about 56.

| Benchmark | Alloy | Alloy before | C |
|---|---|---|---|
| bigint | 229 | 230 | 232 |
| blur | 47 | 53 | 43 |
| fft | 70 | 58 | 136 |
| kmeans | 73 | 75 | 75 |
| lz | 186 | 192 | 185 |
| mandelbrot | 365 | 436 | 351 |
| matmul | 173 | 172 | 173 |
| matrix2d | 111 | 111 | 102 |
| nbody | 245 | 249 | 262 |
| raytrace | 20.4 | 21.0 | 19.4 |
| sha256 | 118 | 120 | 118 |
| spmv | 108 | 106 | 93 |
| stencil | 189 | 201 | 187 |

- **spmv** was 16 % behind: with rows of 1 to 16 numbers what is done once for each row counts, and
  the first round's checks were done twice, and short rows went through the loop with all checks.
  Without that it is about 7 % behind. `x[cols[i]]` is still checked each time, which
  costs nothing measurable: the same C with that check takes as long as without.
- **blur** lost its 7 % when small functions came to be copied into loops first: its checks were
  inside `img.at(x, y)`. It now takes 25 ms where the compiler before took 46 and the C 43 (best of
  11, taking turns, another machine), and runs 55 % fewer instructions.
- **fft** lost against the compiler before: its loop is now free of checks, so LLVM vectorises it,
  which doesn't pay here; `clang -fno-vectorize` makes the C faster too. Alloy now asks for that
  itself: 38.6 ms, where the compiler before took 49.2 and the C 41.9 (median of 61, taking
  turns, another machine).
- **matrix2d**: the same instructions, but its rows of 5600 bytes were given 6144. There are now eight
  size classes per power of two from 1 KiB on, not four, so they take 5632, and it is 0 to 4 % behind (5 to 11 % before).
- **interp** isn't in this table: it was 7 to 13 % behind C and now takes about a quarter less time than C.

### Text and maps since then

The table is older than these changes: views from `Split` and `Fields`, decimal
numbers written and text scanned eight bytes at a time, lists that grow without
their header going to memory, and a table for size classes. Milliseconds, best of 11
runs that took turns, on 2026-12-25, on a busier machine: compare only within a row.
For csvagg, logagg and lru the last column is C++.

| Benchmark | Before | Now | C |
|---|---|---|---|
| calcexpr | 155 | 147 | 298 |
| csvagg | 67 | 61 | 115 |
| jsonparse | 72 | 69 | 71 |
| logagg | 110 | 72 | 121 |
| lru | 206 | 180 | 329 |
| printints | 133 | 110 | 314 |
| strbuild | 129 | 106 | 114 |
| wordmap | 178 | 171 | 130 |

readlines, runes, linkedlist, binarytrees, intmap, structlist, histogram, dijkstra,
editdist, tryresult and closures did not change beyond the noise.

### Maps

A lookup reads two slots of the index at once and picks the right one without a branch,
an insert uses the free slot the lookup found, and keys of up to 16 bytes are hashed with
one multiplication and compared with two loads. Milliseconds, best of 31 runs that took
turns, 2026-12-25, on a busy shared machine: compare only within a row. For csvagg, logagg
and lru the last column is C++. The other 37 benchmarks compile to the same bytes as before.

| Benchmark | Before | Now | C |
|---|---|---|---|
| calcexpr | 151 | 150 | 329 |
| csvagg | 70 | 66 | 123 |
| intmap | 70 | 83 | 132 |
| logagg | 93 | 89 | 130 |
| lru | 175 | 165 | 320 |
| wordmap | 203 | 158 | 162 |

- **wordmap**: before, 78 % of the time was spent waiting for memory, about evenly for the
  header of a word in the list, its text, the slot of the index and the entry. The first two are the
  program's; the C has its words in one array and waits only for the word and the slot.
  Measured again on 2026-12-26, best of 41 runs that took turns: Alloy 131 ms, the C 112 ms, the
  same C with each word in its own allocation, as in a list of strings, 176 ms, and with a table
  that also copies its keys into its entries, as Alloy's does, about 210 ms.
- **intmap** lost 18 %. Its keys are the numbers from 0 to 99999, which never collide, so the
  processor predicted every branch of the old lookup, and the new one runs about ten
  instructions more. That costs under 1 ns for a key that is there. Integers with gaps gain up
  to 7 ns.
- Tried and dropped: a branch for each of the two slots (slower whenever the map fits the
  cache), marks that are not rotated (no gain), homes from the top bits of the hash (runs of
  integers cluster), and hashing integers without the first XOR (some strides then need
  hundreds of probes).

### Compression

`compress/flate` against zlib and Go 1.27. Best of 7 runs in seconds, 2026-12-25, on a
shared machine. The data is 4 MB of made-up log text. zlib is the distribution's build,
not one compiled for this CPU as the Alloy programs are.

| Benchmark | Alloy | zlib | Go |
|---|---|---|---|
| deflate (level 6, 20 times) | 1.23 | 4.33 | 1.10 |
| deflate1 (level 1, 60 times) | 1.12 | 2.82 | 1.76 |
| inflate (100 times) | 0.76 | 1.39 | 2.74 |

Times on this machine vary by up to one and a half times from run to run and from core to
core, so only larger differences say anything. Single calls, the lowest and highest of the
best rates of 6 runs, in MB of input a second (compression) and of output a second
(decompression), with the size of the output, on 4 MB of Go source code:

| Level | Alloy | Go | zlib (best of 3) |
|---|---|---|---|
| 1 | 136 to 217, 1264 kB | 121 to 139, 1249 kB | 106, 1246 kB |
| 4 | 76 to 123, 1072 kB | 88 to 139, 1121 kB | 70, 1077 kB |
| 6 | 67 to 116, 1043 kB | 69 to 114, 1056 kB | 33, 1024 kB |
| 9 | 29 to 47, 1027 kB | 21 to 29, 1019 kB | 20, 1019 kB |
| decompress (level 6) | 665 to 870 | 189 to 213 | 361 |

- At level 6 Alloy and Go are about equal on the source code, at levels 1 and 4 too.
  Decompression is clearly faster than Go's and zlib's.
- On the log text Go is ahead at most levels. At level 6, on the same core, Go's best
  call reached 64 to 105 MB/s and Alloy's 54 to 62; the means of 20 calls were 51 to 85
  and 47 to 51.
- The table of whole programs above shows a smaller lead for Go than single calls do. Each
  of its figures is the quickest of 7 runs, and a run adds up 20 calls, so a quick call
  counts for little; it also includes making the text and one decompression.
- Levels 4 to 9 leave out matches of 4 bytes from more than 4 KB back. That makes the
  output smaller on text, which lets level 6 try 16 earlier positions, not 64.
- `gzip` adds `hash/crc32`, which uses carry-less multiplication: about 25 GB/s from 4 KB
  on, and 4 GB/s on 64 bytes. Go does 36 to 40 GB/s on large inputs.
- One `gzip.Compress` call at level 4 on a small piece of the source code takes about 9 us
  for 1 KB, 24 us for 4 KB and 116 us for 16 KB. Go, reusing one Writer, takes 10, 24 and
  104 us.

### How to measure

`bench/run.sh [-n runs] [name...]` builds everything, checks that all versions
print the same and shows the best time. On a busy machine compare instruction
counts instead: build with `-cpu x86-64-v3` (valgrind doesn't know AVX-512) and
run `valgrind --tool=callgrind`. `alloyc build --emit=mir-opt`, `--emit=llvm` and
`--emit=asm` show what became of a loop.

### Profiles

```sh
alloyc build --pgo=collect -o app   # needs clang's compiler-rt
./app typical input                 # adds to app.profile/
alloyc build --pgo=app.profile -o app
```

The counts steer inlining and the order of the code. On `interp` this saved about
a fifth; on calcexpr, jsonparse and lru nothing beyond the noise.

## Memory

Peak resident memory in MB:

| | Alloy | C or C++ | Go |
|---|---|---|---|
| binarytrees | 18 | 34 | 49 |
| csvagg | 52 | 46 | 64 |
| editdist | 119 | 72 | 145 |
| jsonparse | 11 | 13 | 54 |
| logagg | 53 | 37 | 61 |
| lru | 3.4 | 4.5 | 7.5 |
| sieve | 21 | 21 | 41 |
| wordmap | 5.4 | 4.8 | 7.5 |

Blocks up to 32 KiB come from lists of each thread, by size class. Spans of 64 KiB
belong to one class while any of their blocks is in use. When the program would
grow although a quarter or more of its memory lies free, spans that are free as a
whole are taken back for any class. A program that fills 32 MB with blocks of
one size, frees them and goes on to the next, for 32 sizes, stays at 55 MB (C 70,
Go 110; it was 529 before). One live block still keeps its span, and memory of
small blocks is never handed back to the system.

## Compile time

A program of a hundred lines, on the machine above: about 0.25 s with `-O0`, 0.2 to
0.4 s with `-O1` and 0.4 to 0.7 s with `-O3`, of which clang and the linker take
nine tenths. Our own phases take 30 to 60 ms, half of it reading the standard
library. `-O0` and `-O1` link without inlining the runtime. A program that hasn't
changed is taken from the user cache directory, so a second `alloyc run` takes about
0.05 s. The cache keeps the last 100 programs; `ALLOYC_CACHE=off` turns it off.
