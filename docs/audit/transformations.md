# Audit §6: transformation semantic equivalence

Issue #92, section 6. Reviewer area prefix `TR-`.
Pinned revision: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc` (origin/main, 2026-12-20). Toolchain go1.27.5 linux/amd64.
Reproducers: `docs/audit/testdata/TR-*/` (each has a README with the exact command and the observed output).
Harness: `docs/audit/testdata/_storage-transform-runtime-harness.sh <dir> [golife reuse flags]`. It builds golife from the checkout, runs `golife reuse -out`, builds the original and the `-overlay` program, runs both and diffs stdout and exit code.

## 1. Scope and method

I inventoried every transformation reachable from `golife` at the pinned revision, located where each plan is decided and where the rewrite is emitted, and wrote down the semantic contract the code actually implements (section 2). I then attacked each one with differential execution: valid Go programs, original versus rewritten, comparing stdout, exit status, panics, nil-ness, len/cap, aliasing and, for runtime questions, `runtime.MemStats`. About 60 programs were run; those that produced a finding are kept as reproducers, the rest are summarised in the positive-control table.

I did not read other reviewers' work, I did not trust the existing tests or LIMITATIONS.md, and I changed no implementation file. Two scratch binaries under `cmd/` were created and removed during the native-transform check; `git status` is clean apart from `docs/audit/`.

Evidence classifications follow issue #92: Implemented, Tested, Observed, Bounded verified, Conditionally established, Statically established, Formally proven, Unsupported, Unknown.

## 2. Inventory of transformations and their semantic contracts

Only `golife reuse` changes a program. It writes rewritten files plus a `go build -overlay` file (`cmd/golife/reuse.go:50-298`). Everything else (`analyse`, `appends`, `slots`, `regions`, `reclaim`, `provenance`, `run -shadow`, `verify`) only reports. The transformations selectable on `golife reuse`:

| # | Transformation | Flag | Lifetime decided by | Rewrite emitted by | Status |
|---|---|---|---|---|---|
| T1 | Per-iteration byte buffer reuse: `buf := make([]byte, n)` in a loop body becomes one retained buffer | default (`-engine=plan`) | `reclaim.Build` plans (`cmd/golife/reuse.go:156-160`), looked up by `planEligible` (`internal/reuse/reuse.go:912`) | `internal/reuse/reuse.go:321-470` | Implemented, Tested |
| T1l | Same, with built-in escape rules | `-engine=legacy` | `escapes`/`checkUses` (`reuse.go:610`) | same | Implemented, not default |
| T2 | Region slab: cohort of >=2 pointer-free buffers in one iteration carved from one retained slab | `-regions` | `region.Analyse` via `cohortOf` (`reuse.go:1006`) | `reuse.go:432-449` | Implemented |
| T3 | Growth buffer: `var buf []byte` in loop body grown only by `buf = append(buf, ...)` becomes one retained variable reset each iteration | `-growth` | `appendgen.Analyse` via `growthPlanEligible` (`growth.go:165`) | `internal/reuse/growth.go:39-120` | Implemented |
| T4 | Slot reuse: fresh `make([]byte, n)` stored into `container[i]` reuses the slot's previous storage | `-slots` | `slotgen.Analyse` via `slotPlanFor` (`slots.go:162`) | `internal/reuse/slots.go:42-150` | Implemented |
| T5 | Typed record reuse: `&T{}`, `new(T)`, `var x T` in a loop body becomes one hoisted variable reset by assignment | `-typed` | `reclaim` typed plans via `typedEligible` (`typed.go:281`) | `internal/reuse/typed.go:35-270` | Implemented |
| T6 | Typed slice reuse: `make([]T, n)` of a pointer-containing T becomes one retained, cleared, capped backing array | `-typed` | same | same | Implemented |
| T7 | Native shadow instrumentation (verification only; adds tracker calls, frees nothing) | `verify -differential`, `run -shadow -exec` | `buildReleasePlan` etc. (`cmd/golife/plan.go`) | `internal/nativetransform/transform.go` | Implemented; not a deployable transform |

`internal/typedreset` derives the per-type reset action; it emits no code itself. `internal/iterlife` and `internal/region` are analyses. There is no runtime library in generated code: rewrites use only `make`, `cap`, `clear`, `int`, `copy`, slicing and one package-level constant, so generated programs contain no `unsafe`, no `reflect` and no hidden pointers (Statically established by reading every format string in `reuse.go`, `growth.go`, `slots.go`, `typed.go`).

### Semantic contract actually implemented (and the code that establishes it)

T1 byte reuse. For each iteration the rewritten loop gives the body a slice with the same length, a capacity equal to the length (`storage[:n:n]`, `reuse.go:455`), non-nil, zero-filled (explicit zeroing loop unless the next statement is `copy(buf, x)` with `n == len(x)` and `x` a pure selector chain, `overwritesAll`, `reuse.go:524`). Lengths outside `[0, MaxRetain]` take the original `make`, which reproduces the original panic. The length expression is evaluated exactly once (`alloyReuseN := ...`). Lifetime is entirely the plan's job; the backend owns shape, length type, zeroing and the retention bound. Preconditions that are NOT checked by the backend and so rest wholly on the plan: that every instantiation of the site is safe (see TR-001), that the identifiers the rewrite introduces mean what it assumes (TR-002, TR-003).

T2 region slab. As T1, but buffers of one cohort are `slab[off:off+m:off+m]` with `off` reset each iteration; the slab regrows by doubling up to `MaxRetain`. Contract claims cap == len and non-nil; the non-nil claim is false for `m == 0` on an unallocated slab (ST-005).

T3 growth. The declaration is replaced by `if cap(g) > Max { g = nil }; g = g[:0]` and every use is renamed to the retained variable. Backend-owned preconditions: the buffer is only grown by `x = append(x, ...)`, never self-appended, capacity, nil-ness and bounded reslices are rejected (`strictObserve`, `growth.go:73`). Verified tight (positive controls below).

T4 slots. The previous value of `container[i]` is read at the `make` and, when `n <= cap(old)`, becomes the new value (`old[:n]`, capacity NOT restricted); cleared unless fully overwritten. Contract claim: "the previous value is dead by the analysis ... writing into it is invisible" (`slots.go:34-36`) and "keeps the original panic order" (`slots.go:32`). Both claims have counterexamples (ST-001 to ST-004).

T5/T6 typed. Records: `alloyRec = <literal>` every iteration, `r := &alloyRec`, the record and typed storage cleared at the end of each iteration and before `continue` (RT-001, #121); a record is never written after the loop, and only post statements `ident++`/`ident--` are accepted. Slice fields used only by len/range/index keep their backing array, cleared over full capacity when the iteration ends. Slices: `clear(buf[:used])`, `id = buf[:n:n]`. Contract: no field of a previous iteration is visible. Between iterations the storage holds nothing of the previous one (LIMITATIONS §9).

T7 native. Evidence-only. One differential check (side-effecting index expressions, deferred recover, named result, shadowed variable, map append) printed identical stdout and exit status for the original and the instrumented program, with tracker events interleaved on stdout. Treated as a positive control; the translation soundness question belongs to section 8.

## 3. Findings

Severity per issue section 15. "Practical likelihood" is my own note and does not change the severity.

### 3.1 Confirmed

#### TR-001 (P0, Confirmed): one source site, several instantiations; the first plan wins

Description. T1, T2 and T5/T6 find the lifetime plan for a source allocation with `planWithin`, which returns the first plan whose allocation position lies inside the source range (`internal/reuse/reuse.go:971-987`; `cohortOf` at `reuse.go:1006-1025` does the same for regions; `typedEligible` at `typed.go:281-283` reuses `planWithin`). A generic function has one plan per instantiation (`run[*Drop]`, `run[*Keep]`) at the same source position. The backend rewrites the one source text using whichever plan is listed first; the other instantiation, which retains the buffer, is never consulted. `-growth` is not affected (`growthPlanEligible` requires every matching site, `growth.go:165-190`) and `-slots` declines ("several slot stores on one line", `slots.go:177`).

Reproducers: `docs/audit/testdata/TR-001/{byte_plan_first,typed,regions}`.
Observed (default engine): the retaining instantiation stores `buf` into a list; original prints `aa bb cc`, rewritten prints `cc cc cc`. Typed: original `1 2 3`, rewritten `0 0 0`. Plan order is not the cause: swapping the call order (`run(k, ...)` before `run(d, ...)`) gave the same wrong output.
Why it matters. Generic code with an interface-constrained type parameter whose methods differ in retention is ordinary. The `-engine=legacy` path declines the same program ("callee is not statically known"), so the plan engine is strictly less safe here.
Impact. Silent data corruption (stored buffers overwritten by later iterations).
Likelihood. Medium: needs a generic function plus one retaining instantiation.
Recommended remediation (for the fix phase, not applied). Reduce over all plans in range and require every one to satisfy the strategy (or decline when more than one plan matches); add a generic fixture with a retaining and a non-retaining instantiation to every backend's tests.

#### ST-001, ST-002, ST-005 are P0 and are listed in `storage.md`; they are transformation-equivalence failures as well.

#### TR-002 (P1, Confirmed): every transformed file declares the same package-level constant

`fresh()` is computed per file (`reuse.go:264-296`), but the constant `alloyReuseMaxRetain` is package level and appended to each rewritten file (`reuse.go:512`). Two transformed files in one package fail to compile: `alloyReuseMaxRetain redeclared in this block`. golife exits 0 and reports both sites TRANSFORMED.
Reproducer `TR-002/` (two files, one loop each). The same collision occurs between a transformed file and any other file that already uses that identifier.
Impact. The feature cannot be applied to any package with two or more transformed files; the failure is loud at build time, but the tool reports success.
Remediation. Emit the constant once per package, or inline the literal, or derive the name from a package-wide used-identifier set.

#### TR-003 (P1, Confirmed): rewrite uses predeclared identifiers that the program may have shadowed

The rewrite emits `cap(...)`, `int(...)`, `clear(...)`, `make(...)` and `len(...)` by name in the scope of the loop. A local variable named `cap` gives a build failure (`TR-003/local_cap`: `cannot call cap (variable of type int)`). A package-level `func cap([]byte) int` is accepted by the compiler and silently changes behaviour: with `cap` returning a constant, the retained buffer is never reallocated and the second iteration panics `slice bounds out of range [::5] with capacity 1` where the original prints `597` (`TR-003/pkg_cap`).
Likelihood. Low for the silent variant; local variables named `cap` or `len` are common enough for the build failure.
Remediation. Resolve each predeclared name through `types.Universe` and refuse the site (or qualify) when the use scope shadows it.

#### TR-005 (P1, Confirmed): composition of `-growth` with a site that mentions the growth variable

Edits are collected from independent passes and applied by byte offset without overlap detection (`reuse.go:506-510`). When a statement rewritten by T1 or T4 contains the growth variable (for example `make([]byte, len(line))`), the growth pass renames the identifier inside a range the other pass then replaces using the original text.
- `TR-005/growth_with_make`: golife aborts the whole run: `golife reuse: main.go: formatting rewritten source: 33:2: expected ';', found row`, exit 1, no overlay written, nothing transformed in any file.
- `TR-005/growth_with_slot`: golife exits 0, claims two transformed sites, and the rewritten program does not build: `undefined: lineBytes`.
- `TR-005/growth_with_slot_shadowed_global`: same input plus a package-level `var lineBytes` (shadowed by the loop-local variable in the original). The rewritten program builds and prints `462 308 8 371` where the original prints `458 303 0 366` (silent miscompile through the shadowed global).
Remediation. Detect overlapping edits and decline both sites, or run passes sequentially on re-parsed source. A transformation-composition regression fixture is missing.

#### TR-004 (P2, Confirmed): type declared in the loop body is hoisted out of its scope

T5 emits `var alloyRec Loc` before the loop using the type text of the allocation. When `Loc` is declared inside the loop body the result does not compile: `undefined: Loc` (`TR-004/`, `-typed -typed-escape=false`; reported TRANSFORMED). Without `-typed-escape=false` the stock compiler keeps this record on the stack, which masks the defect for small cases.
Remediation. Decline when the type's declaring scope is the loop body or a nested scope.

#### TR-006 (P2, Confirmed): cgo packages report TRANSFORMED but the rewrite is never applied

`Transform` reads `pkg.CompiledGoFiles` (`reuse.go:170-173`), which for a cgo file is the generated `*.cgo1.go` in the build cache. The overlay therefore replaces a cache path, and the compiler does not use it. `TR-006`: golife prints TRANSFORMED, `go build -overlay ... -gcflags=-m` shows the original `make([]byte, len(m)) does not escape` and no `alloyReuse` identifier, and the program behaves as the original. No unsafety, but the report is false and a user would believe a rewrite was applied.
Remediation. Decline cgo files, or map generated files back to `GoFiles`.

#### TR-007 (P3, Confirmed, assumption by design): `-trust-io-contract` ignores implementers visible in the program

With `-trust-io-contract` an interface `Write([]byte)` call is accepted on the documented io contract. `TR-007` defines a `recorder` that retains `p` (a contract violation) in the same program; the rewrite prints `cc cc` where the original prints `aa bb`. The assumption is reported per site and opt-in, so this is Conditionally established by design. The program being analysed contains the violating implementer, which golife could see.
Remediation. Under the assumption, still decline when a method implementing the interface in the analysed packages retains its parameter.

### 3.2 Hypotheses (not reproduced)

- H-TR-1 (P3): sources with `//line` directives. `planWithin` compares `fset.Position` filenames, which honour directives, while edits use raw offsets of the compiled file. Expected to fail closed (no plan matches); unverified. Confirm with a generated file containing `//line other.go:1`.
- H-TR-2 (P2): range-over-func loops with an iterator that calls `yield` from several goroutines. Today these sites are declined (`unsupported_transformation/no_backend`), so no defect; re-check if a backend is added.
- H-TR-3 (P3): `planWithin` accepts a plan whose allocation lies anywhere inside the call range, so an allocation nested in the length argument (`make([]byte, len(f(make(...))))`) could pick the wrong plan. Not exercised.

### 3.3 Positive controls (Alloy correctly declines or preserves behaviour)

| Probe | Result |
|---|---|
| `defer consume(buf)`, closure capture, `go func(){ use(buf) }()`, subslice stored in package slice | declined (`deferred_use`, `closure_capture`, `alias_stored`) |
| `unsafe.String`, `unsafe.Pointer(&buf[0])`, `unsafe.SliceData`, `&buf[0]`, `reflect.ValueOf(buf)`, `sync.Pool.Put(buf)`, `runtime.KeepAlive(buf)`, boxing into `any`, `(*[2]byte)(buf)` | declined |
| `bytes.NewBuffer`, `bytes.NewReader`, `bufio.NewReader(bytes.NewReader)` | declined (no summary) |
| channel send, array/struct/map store, `[][]byte{buf}` range, return, `append(buf[:0], ...)`, address of the slice variable `&buf` | declined |
| callee that retains / spawns a goroutine / returns a closure over its parameter; callee in a package not loaded | declined (`callee_retains`, `no_summary`) |
| `make([]byte, 0)`, `make([]byte, n)` with negative or `1<<63` length, side-effecting length `make([]byte, f())`, cap argument | same output, same panic text, length expression evaluated once |
| labeled `continue`, `for i := range 3`, goto-containing function | transformed correctly / declined |
| typed record: finalizer, `weak.Make`, `runtime.AddCleanup`, `uintptr(unsafe.Pointer(r))`, pointer compare, loop-carried pointer, method value, goroutine capture, deferred closure | declined |
| typed record decoded by `json.Unmarshal` with `-trust-decoders`, then copied (`*r`) or marshalled | identical output |
| growth buffer: `cap`, nil check, `buf[:2]`, callee reslice/append, self-append, `&line` | declined (`strictObserve`) |
| composition without `-growth`: T1 + T2 + T4 + T5 in one function (`c4`) | identical output |
| repeated transformation: rewriting the rewritten output of five fixtures with all flags | 0 further transformations; idempotent in practice, but not enforced (no marker; a second pass over output that still contains an eligible `make` would transform again) |
| T7 differential on a program with side-effecting indexes, recover, named result, shadowing | identical output |

### 3.4 Transformation-composition and ordering conclusion

Passes run per function in a fixed order (slots, typed, growth, then make-reuse per loop, `reuse.go:306-318`), all append to one edit list, and edits are applied from the highest offset down with no overlap check. Composition is therefore only safe when the passes touch disjoint source ranges. T1+T2+T4+T5 composed correctly in my tests; T3 with T1/T4 does not (TR-005). Conflicting reclamation plans are not arbitrated: a site that is both slot-eligible and loop-eligible is separated only because the loop plan declines stored aliases.

## 4. Required outcome status

- Every enabled transformation has a stated contract (section 2). Regression coverage of the preconditions is incomplete: there is no fixture for generics, multi-file packages, shadowed predeclared names, locally declared types, cgo, or composed passes (all five defects above).
- "A valid ownership plan must never bypass transformation-specific correctness checks": violated by TR-001 (plan lookup) and by ST-001/ST-002/ST-004 in `storage.md` (the slot backend defers entirely to the slot analysis).
- Repeated transformation is not prevented; it happens to be idempotent on the fixtures tried.
