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
- **List headers leave loops** (`opt/hoist.go`). In `c[i][j] += x * b[k][j]` the
  rows `c[i]` and `b[k]` and the checks of `i` and `k` are done once before the
  loop, if nothing in the loop can replace the row or change the index. The
  program still panics at the same check with the same message. This works for
  what the loop does before its first branch or call.
- **Numbers and headers never alias** (`codegen/alias.go`). Storing into a list
  of numbers, or of structs of numbers, doesn't make the program reload any
  list's address or length. Borrowed parameters are `noalias`.
- **`?` costs a compare and a branch**, and disappears with inlining. Arms that
  make an `Err` are laid out away from the main path (`opt/likely.go`).
- **Small list literals that are only read live in the frame.**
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
  elements allocate nothing; `.clone()`, `string(..)` and `strings.Split` do.
- A map with string keys owns copies of its keys. A lookup reads the index, the
  entry and the key's bytes. An integer key saves the last step and the copy:
  in the benchmarks below such a lookup takes about a third of the time.
- `parallel(items, f)` or a task for each large piece. A task costs well under a
  microsecond, so a piece of work should take several.

## Results

Best of 7 runs in seconds, process start included, from `bench/run.sh -n 7`.
Intel Xeon 2.1 GHz with AVX-512, 4 virtual CPUs, clang 18.1.3, 2026-12-24.
**The machine was shared with other jobs. Differences under 15 % are noise.**
A rerun of the merged compiler on 2026-12-25, with nothing else running, gave the
same picture: single results moved by up to 30 % between runs, and only wordmap
and tryresult were clearly behind C each time. Go is shown where a version exists.

| Benchmark | Alloy | C | Go | Note |
|---|---|---|---|---|
| binarytrees | 0.716 | 1.277 | 1.703 | |
| bsearch | 0.526 | 0.622 | - | |
| closures | 0.075 | 0.065 | - | |
| fannkuch | 1.680 | 2.293 | 2.672 | |
| histogram | 0.078 | 0.083 | - | |
| interp | 0.223 | 0.259 | - | |
| intmap | 0.128 | 0.158 | - | |
| jsonparse | 0.058 | 0.071 | 0.175 | |
| linkedlist | 0.096 | 0.164 | - | |
| mandelbrot | 0.139 | 0.145 | 0.151 | |
| matmul | 0.196 | 0.201 | 0.359 | |
| matrix2d | 0.125 | 0.137 | - | |
| nbody | 0.231 | 0.226 | 0.418 | |
| parsum | 0.154 | 0.145 | - | |
| prefixsum | 0.095 | 0.094 | - | |
| printints | 0.123 | 0.293 | - | |
| readlines | 0.171 | 0.334 | - | |
| runes | 0.115 | 0.085 | - | |
| sieve | 0.342 | 0.369 | 0.380 | |
| spectralnorm | 0.094 | 0.122 | 0.122 | |
| stencil | 0.204 | 0.207 | - | |
| strbuild | 0.112 | 0.102 | 0.216 | |
| structlist | 0.081 | 0.093 | - | |
| tryresult | 0.025 | 0.019 | - | |
| vecmath | 0.059 | 0.087 | - | |
| sortints | 0.790 | 1.590 | 1.021 | C is `qsort`, which can't inline the comparison. C++ `std::sort`: 0.890 |
| spawn | 0.028 | 3.584 | 0.083 | C starts OS threads: not like for like, compare with Go |
| pingpong | 0.038 | 4.900 | 0.096 | the same |
| wordmap | 0.218 | 0.129 | 0.250 | see below. C++ `std::unordered_map`: 0.293 |

Where Alloy is behind:

- **wordmap**: the C version is a fixed-size table written for this program that
  points at keys stored inline elsewhere. The Alloy map owns its keys and grows.
  It executes fewer instructions than the C (567 against 712 million) but misses
  the cache far more often: about 5.6 against 0.13 million misses in a simulated
  2 MB cache.
- **runes** (0.115 against 0.085), **tryresult**, **closures** and **strbuild**
  were behind by 10 to 35 % in this run. Alloy executes fewer instructions in
  runes and strbuild; the cause of the time difference isn't known. tryresult
  executes 19 % more, mostly because `c - '0'` on bytes must wrap at 8 bits. In
  closures, `filter` grows its result while the C allocates the full size.

The allocator probably explains the lead in binarytrees and linkedlist: `malloc` is
general, ours knows the size when freeing. In readlines and printints it is
probably stdio's locking and format parsing that cost C its time.

### How to measure

`bench/run.sh [-n runs] [name...]` builds everything, checks that all versions
print the same and shows the best time. On a busy machine compare instruction
counts instead: build with `-cpu x86-64-v3` (valgrind doesn't know AVX-512) and
run `valgrind --tool=callgrind`. `alloyc build --emit=mir-opt`, `--emit=llvm` and
`--emit=asm` show what became of a loop.
