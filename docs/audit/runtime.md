# Audit §7: Go runtime and garbage collector compatibility

Issue #92, section 7. Reviewer area prefix `RT-`.
Pinned revision: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`. Toolchain go1.27.5 linux/amd64.
Reproducers: `docs/audit/testdata/RT-*/`; harness `docs/audit/testdata/_storage-transform-runtime-harness.sh`.
Companion reports: `storage.md` (§5), `transformations.md` (§6).

## 1. Scope and method

The only code that changes a program is `golife reuse` (see `transformations.md` section 2). The questions are therefore: does generated code obey the ordinary runtime contracts, and what does reuse do to what the garbage collector can free. I read every format string that emits code, then measured with `runtime.GC()` plus `runtime.ReadMemStats` (`HeapAlloc`, `Mallocs`, `TotalAlloc`) in paired original/rewritten programs. Finalizers, `weak.Make` and `runtime.AddCleanup` were exercised to see whether reuse changes their behaviour. I did not need `GODEBUG` settings: `ReadMemStats` after a forced collection was precise enough, and results were reproducible across runs (retained sizes are exact multiples of the object sizes).

The compiler (not Alloy) stays responsible for physical memory: no generated code frees, pools or reinterprets memory.

## 2. Runtime interactions

| Topic | What generated code does | Classification |
|---|---|---|
| Pointer visibility, typed storage, pointer-containing aggregates | Typed reuse is ordinary typed assignment (`alloyRec = T{...}`, `clear(buf[:used])`); `internal/typedreset` states that it "never reinterprets memory, bypasses write barriers or hides pointers" (`typedreset.go:1-12`). No `unsafe`, `reflect` or `sync.Pool` is emitted. | Statically established (all emitted strings read) |
| Compiler stack maps, stack growth and relocation, write barriers | Not touched: the rewrite is Go source compiled by the stock compiler; locals keep compiler-generated maps and barriers. | Statically established |
| Interior pointers | Reused arrays are addressed only through slices of a retained variable; plans decline any `&buf[i]`, `unsafe.Pointer(&buf[0])`, `unsafe.SliceData`, `&buf`. | Tested (positive controls) |
| Interface-held pointers | Boxing an alias into `any` is declined (`interface_box`), including `runtime.KeepAlive`, `sync.Pool.Put`, `reflect.ValueOf`, `SetFinalizer`. | Tested |
| Finalizers, cleanups, weak references | Typed records passed to `runtime.SetFinalizer`, `weak.Make`, `runtime.AddCleanup` are declined, so finalizer counts (`5`), weak liveness (`0 alive after GC`) and cleanup counts (`5`) are unchanged. For byte buffers there is no way to attach a finalizer without declined constructs. | Tested |
| `runtime.KeepAlive` | `KeepAlive(buf)` is declined (boxing). | Tested |
| Reflection, unsafe | Declined for T1/T3/T5/T6; NOT modelled as readers of slot containers (ST-004). | Tested; ST-004 |
| Cgo and assembly | cgo files are not rewritten at all although reported as transformed (TR-006); a buffer passed to C through `unsafe.Pointer(&buf[0])` is declined. Assembly callees have no body and decline (`no_summary`). | Tested |
| Unused capacity hiding pointers | T1/T2/T3 buffers are `[]byte` (pointer-free); typed slices and kept slice fields are `clear`ed over the full capacity before reuse (`typed.go:232` for kept fields, `typed.go:198` for slices). The clear happens at the start of the next iteration, not at the end of the current one, which is the root of RT-001. | Statically established, with RT-001 |
| Escape analysis versus Alloy | Typed reuse consults `go build -gcflags=-m` and skips allocations the compiler keeps off the heap (`StackAllocated`, `typed.go:168`). The byte-buffer path has no such check (RT-003). | Implemented, partial |
| Allocator-reserved / resident memory | Not measured. HeapAlloc and Mallocs were used; resident-set effects of retained storage are bounded by the same retained sizes. | Unknown |

## 3. Retention analysis

Distinguishing the six levels from the issue, for one reuse site:

| Level | Original | Rewritten |
|---|---|---|
| Logical object lifetime | one iteration | unchanged (the program cannot tell) |
| Physical storage lifetime | until unreachable | one retained variable: lives from loop entry until its last use in the function |
| GC reachability | after the iteration, unreachable | reachable through the retained variable for the whole loop, including the idle interval before the next iteration clears it |
| Reusable retained capacity | none | up to `MaxRetain` (1 MiB default, `reuse.go:44`) per byte-buffer/growth/region site and per typed-slice site; typed records retain the record plus kept field arrays |
| Allocator-reserved memory | n/a | one array per site, not released to the OS earlier than before |
| Resident memory | n/a | not measured |

The bound `MaxRetain` limits the size of the retained array. It does not bound (a) what the retained typed array or record points to, nor (b) how many activations of the enclosing function are live at once. Both produce retention that grows with program state inside an enabled optimisation.

Reviewed questions:

- Retains oversized backing arrays? No: lengths above `MaxRetain` take the plain `make` and growth buffers over the bound are dropped (`growth.go:91`).
- Increases pointer-scannable memory? Only for typed reuse (the retained array and records are scanned); byte reuse adds pointer-free arrays.
- Keeps children reachable after their logical lifetime? Yes (RT-001).
- Introduces process-lifetime storage? No: every retained variable is a local; the typed post-loop reset (`alloyRec = T{}`, `typed.go:49-53`, `262-266`) runs only when the loop can fall through (not for `for {}`), and local liveness limits the rest.
- Retains previous cache generations? Slot reuse overwrites the previous generation in place rather than retaining it (but see ST-001/002/004 for lifetime safety).
- Unbounded region growth? The slab doubles up to `MaxRetain` (`reuse.go:444`) and is then replaced by plain `make`; bounded per cohort.
- Prevents otherwise collectible objects from becoming unreachable? Yes (RT-001, RT-002).

## 4. Findings

### 4.1 Confirmed

#### RT-001 (P1, Confirmed): typed reuse keeps the previous iteration's object graph reachable while the loop is idle

Retention growth inside an enabled optimisation is P1 per issue section 15.

Mechanism. The hoisted `alloyRec`/`alloyBuf` variable holds the last iteration's record or array until the next iteration's reset runs. `clear(...)` and `alloyRec = lit` execute at the top of the next iteration, after the loop has waited for its next input. For `for {}` loops the post-loop reset is not emitted at all (`typed.go:51-53`).
Reproducers.
- `RT-001/typed_record` (`-typed -trust-decoders`, default escape filter): a server-style loop `for b := range reqs { ...; r := &Rec{}; json.Unmarshal(b, r) }` where each request decodes a 24 MiB `Child` blob. Heap measured after `runtime.GC()` at the top of each iteration: original `96, 96, 32` MiB; rewritten `96, 120, 56` MiB. The extra 24 MiB is exactly the previous request's child.
- `RT-001/typed_slice` (`-typed`, default flags): `items := make([]Item, n)` where each item points to an 8 MiB blob. Original `0, 0` MiB at the top of iterations 2 and 3; rewritten `32, 32` MiB (4 items of 8 MiB).
Impact. One full iteration's pointer graph stays alive for as long as the loop waits, so an idle worker pins its largest batch. The bound `MaxRetain` does not apply because it limits the array, not its referents.
Remediation. Reset the retained record/array at the end of each iteration (or in a `defer`-free epilogue on every exit edge), or restrict typed reuse to pointer-free referents.

#### RT-002 (P1, Confirmed): retained storage multiplies with recursion depth

The retained variable lives for the whole loop, including the call to a recursive function made from the loop body, while the original buffer is dead during that call.
Reproducer `RT-002/`: `walk(depth)` allocates `make([]byte, 1<<20)` per iteration, recurses, and at the deepest frame forces a GC. Original heap at the deepest point `0` MiB; rewritten `101` MiB (one retained 1 MiB buffer per live frame, depth 100).
Impact. Retention proportional to depth times `MaxRetain`; for a recursive walker with 1 MiB-class buffers this is a heap-size regression that scales with input shape. Default `MaxRetain` is a per-site bound, not a per-process one.
Remediation. Decline reuse when the loop body contains a call that may reach the enclosing function (recursion, from the call graph), or retain only buffers below a small size.

#### RT-003 (P2, Confirmed): the byte-buffer path turns a stack allocation into a heap allocation

The stock compiler keeps `make([]byte, 64)` off the heap when it does not escape. The rewrite uses `make([]byte, alloyReuseN)` with a non-constant size, which the compiler always heap-allocates, plus a retained variable.
Reproducer `RT-003/`: 100000 calls of a function with such a loop. Original `mallocs per call: 0 bytes per call: 0`; rewritten `1.00004` and `64`. Typed reuse has the `StackAllocated` filter ("only benefit beyond stock Go counts", `reuse.go` options comment); T1/T2/T3 do not.
Impact. The optimisation is a regression for small constant-size buffers, contrary to the stated design rule.
Remediation. Run the same compiler-escape check for T1/T3, and never transform constant sizes the compiler already keeps on the stack.

### 4.2 Hypotheses

- H-RT-1 (P2): resident memory and allocator behaviour (size-class rounding of retained arrays, span retention after a transformed loop). Not measured; confirm with `GODEBUG=gctrace=1` and `/proc/self/status` on the RT-002 program.
- H-RT-2 (P3): `sync.Pool`-style reuse is never emitted, so no pool-eviction interplay exists; if a future backend adds pooling this section must be redone.

### 4.3 Positive controls

Finalizer, cleanup and weak-pointer programs unchanged (typed sites declined); `KeepAlive` declined; no `unsafe`/`reflect` in any rewrite; growth buffers dropped above `MaxRetain`; lengths above `MaxRetain` take plain `make`; the typed post-loop reset releases the last record when the loop falls through (`final heap MiB: 0` in `RT-001/typed_record`, rewritten run).

## 5. Required outcome

Supported storage types: `[]byte` (T1, T2, T3, T4), and structs or slices of pointer-containing structs for T5/T6 with per-type reset actions (`typedreset`). Explicit retention limits today: `MaxRetain` bytes per retained array, nothing else. Remaining assumptions that must be written down: that a retained array's referents are acceptable to keep alive between iterations (RT-001), that the enclosing function is not recursive through the loop (RT-002), and that the compiler would have heap-allocated the buffer anyway (RT-003). The ordinary Go garbage collector remains responsible for all physical heap management; no finding involves unsafe memory behaviour.
