# Issue #128: deterministic reclamation feasibility

How much of ordinary Go heap allocation has a lifetime a compiler could bound?
This is an analysis-only measurement. It implements no reclamation and
authorises none. The conclusion is in [`decision.md`](decision.md).

`golife coverage -reclamation` produces the report. `reproduce.sh` runs it over
four groups of programs. They are never averaged together.

- **Development.** Nine programs in `bench/`. They run their loop through
  `bench/internal/measure`, which writes the exact profile, the runtime totals
  and the collector figures.
- **Retrospective, not independent evidence.** Holdout v1: `jsonparse` and
  `mutablecache`, unmodified. An analysis rule was once changed until
  `jsonparse` passed, so they show nothing about unseen programs.
- **One program of useful size.** `golife` itself, analysing one small package.
- **Two public programs that others wrote.** `gofmt` from the Go toolchain and
  `callgraph` from `golang.org/x/tools`, unmodified.

Section 6 says what this leaves out. Holdout v2 is not used.

> **Which figures are current.** Every figure about the nine development
> workloads, here and in `results/`, was measured before the report's
> attribution and evidence rules were tightened. They wait for the final rerun
> on a pinned commit. Those tables and sentences say **"waits for the final
> rerun"**. The text describes the current rules. The figures for the other
> groups come from one trial run with the current rules. The final rerun
> replaces them too, and puts their tables in `results/`. The largest expected
> change is typedreuse in `all` scope: 99.7% contract-dependent falls to 0.0%,
> because the shared ownership decision of #171 declines the site. It stays at
> 99.5% in application scope. Next is slogbench, where most of the unmatched
> bytes move to implicit operations.
<!-- rerun: remove this note and each "waits for the final rerun" once results/ is regenerated -->

## 1. What is being distinguished

| Outcome | Meaning | Where it appears |
|---|---|---|
| Allocation elimination | the allocation does not happen | `allocation_eliminated`, outside the heap baseline. Today only the argument array of `append(s, a, b)`, which the compiler never builds |
| Stack allocation, reported by the compiler | the compiler's own message keeps it off the heap | `compiler_stack_placed`, outside the heap baseline |
| Stack allocation, guessed | SSA shows a local, and the compiler did not say | `stack_eligible`, inside the baseline and in no lifetime total |
| Storage reuse | old storage serves the next logical allocation | `reusable_storage`; what `golife reuse` does. The collector still owns the storage |
| Deterministic lifetime inference | a point after which nothing can access the allocation | `retirement_boundary` with its `outstanding_obligations` |
| Deterministic physical reclamation | storage could be freed at that point | not represented as achieved anywhere: `authorises_reclamation` is always false |
| Runtime-assisted ownership | needs dynamic bookkeeping | `runtime_bookkeeping_required` |
| Tracing fallback | no deterministic strategy established | `unresolved_lifetime`, `implicit_allocation`, `unmatched_allocation` |

Optimisation coverage (`-pipeline`, `transformed_byte_coverage`) counts what a
transformation rewrote. This report counts lifetimes. The two are separate
sections. By default neither feeds the other. With `-transform` one does: a
site that `golife reuse` rewrites is classed here as `reusable_storage`, or as
`conditional_lifetime` when the rewrite rests on a contract. `reproduce.sh`
does not pass `-transform`.

"Unresolved" means Alloy did not establish a lifetime. It does not mean the
program needs a tracing collector.

**What leaves the baseline.** Only an allocation with no storage, or one the
compiler reports it keeps off the heap. For a literal, a `make` or an argument
array, the message must be about that very operation: same file, same position,
same kind. "Does not escape" on a `make` of variable size, a map or a channel is
not enough, because those still use the heap above a small size.

A named variable is different. The compiler names each one it moves to the heap
and says nothing about the rest, so silence is the only sign that one stays off
it. The message need not be at the declaration:

- for a closure called where it is written, or any other inlined code, it is at
  the call
- past column 255 it has a line and no column
- for a type switch it is at the `case`
- for a range-over-func loop it is at the loop

So silence counts only when `-escape=auto` compiled the package and no message
anywhere says that a variable of that name moved. A variable that shares its
name with a moved one stays a candidate. That keeps some stack variables in the
baseline, which is the safe side.

The compiler reports only on the packages named on the command line, so in
`all` scope the locals of every dependency stay in the baseline as guesses.
They have no bytes. The site tables count them separately.

### Which bytes may have a lifetime

A Go heap profile records a function and a line. It records no column and no
type arguments. So the bytes of a lifetime class are **an estimate by line, not
a proof about each byte**. To keep it honest, the bytes of a (function, line)
key enter a lifetime class, unconditional or conditional, only if the report
finds nothing else on that line that can allocate on the heap, by the rules
below. Otherwise they stay unmatched, under `ambiguous_allocation_identity`. `ambiguous_lines` then says what was in doubt
(`unaccounted`), and `lifetime_withheld` adds up the cost.

The report reads every statement that touches the line, in any function. All of
these must hold:

1. Every operation on the line is a site of the analysis (`make`, `new`, a
   pointer or slice literal, a variable that can move to the heap) or is on a
   list of harmless ones. Whatever is on neither list is a doubt.
2. All of these sites have the same class and the same evidence.
3. Every heap message of the compiler on the line is about one of these sites.
   A message without a column, past column 255, is about none.
4. If the function is generic, every instantiation that can run was analysed.
   The check is that of #171.
5. The package has no `//line` directive.
6. If the line can panic in the runtime (a `make` of a size that is not known to
   fit, a pointer access, a division), no deferred call in the loaded program
   may allocate in a compiler-made wrapper. Such a wrapper runs on top of the
   line that panicked, and the profile charges that line. For a deferred call
   through a variable, every function and literal of a fitting type counts.
7. The profile has no 16-byte block on the line, if one of its sites holds no
   pointers. The runtime packs smaller objects into such a block. It charges the
   block to the line that opened it, and the block lives as long as any of them.

**Harmless** are names (but see `append` below), constants, arithmetic, field and pointer access,
comparisons without interfaces, map reads whose key holds no interface,
conversions that keep the storage, `len`, `cap`, `copy`, `min`, `max`, `print`,
`println`, `real`, `imag`, `complex`, and some direct calls. A call is harmless
if the callee has a loaded Go body or is standard library assembly, is not
generic, is not in package `runtime`, and has no parameter, receiver or result
that can move to the heap. What the body allocates is charged to its own lines,
also when it is inlined.

**So these always withhold a lifetime** from their line: an index or slice bound
that can panic, a conversion to an interface, a string conversion or
concatenation, `append`, the use of a whole slice variable `s` that has an
`s = append(s, ...)`, a map write or literal, a function literal, a method
value, `go`, `defer`, a channel operation, a dynamic type check, a call through
an interface or a function value, and a return from a function that defers. The
slice is there because the compiler can build it on the stack and copy it to the
heap at that use, without a message.

A variable counts as staying off the heap only by the compiler's silence, as
above, and only if no package compiled without messages can inline it. Without
messages the source alone decides.

**What the rule cannot rule out.** Seven reviews each found a construct of Go
that put retained bytes on the line of a buffer that dies. Each one is now
withheld and has a test. There may be more, so no figure here claims that every
credited byte died.

The error can go either way. Bytes of something else on a credited line only add
to a lifetime class, so they cannot turn a real share into 0.0%. Two things
lower a share, and could: the rules above withhold lines in doubt, which
`lifetime_withheld` adds up for each program, and an object of less than 16 bytes
without pointers can be charged to another line, which nothing counts. Read a
share together with its `lifetime_withheld`. Known and left open:

- *The collector's bookkeeping.* The allocation that starts or helps a
  collection makes the runtime's own small objects on its line. In a run of
  20,000 buffers and 10 GB, the buffer's line also held 1,120 bytes that stayed.
- *A wrong lifetime.* The rule says which site made the bytes. That the site's
  lifetime is right rests on the analysis, and for conditional bytes on the
  named contract.
- *Another toolchain.* The rule follows Go 1.27: which frames `runtime/pprof`
  drops, when a closure copies a variable, and that assembly in the standard
  library allocates nothing.
- *Code that was not loaded*, such as a plugin, or a profile of other source.

`TestReclamationNeverCreditsRetainedMemory` attacks the rule. Its programs keep
heap memory on the line of a buffer that dies, by more than 70 routes. The
oracle is the profile alone: what is still in use after two collections is
retained. `ALLOY_ATTACK=full` adds 792 generated functions and repeats all of it
in `all` scope and with other builds.

## 2. The report

- **One primary class per heap site.** The rows add up to the baseline.
  Overlapping possibilities are listed as `opportunities` and never summed
  into it.
- **Denominator.** Every profiled heap byte: analysed sites, implicit
  operations (closures, boxing, append growth) and unmatched samples. Unmatched
  cost is also split by cause (`unattributed`).
- **Lines with several allocations.** A Go heap profile records a line, not a
  column. Candidates that the compiler keeps off the heap are dropped. If one is
  left, the bytes are its own. If several are left and all have the same class
  and the same evidence, the bytes go to that class, and the site stays marked
  ambiguous (`ambiguous_lines`, `ambiguous_class_known`). Otherwise they stay
  unmatched. A lifetime class also needs the whole rule of section 1.
- **Bytes without a lifetime** need less. They stay with their site unless the
  line holds a heap variable that is no site: a parameter or result of an
  inlined call, or a local too large for the stack. The compiler's message
  decides, or the source where there is none.
- **Disproved guesses.** A site guessed to be on the stack that has profiled
  heap bytes is unresolved, with a blocker.
- **Static site and dynamic instance.** `allocation_id` is the canonical
  static identity from #118. `objects` counts its instances in the profile.
  One site is never treated as one object.
- **Evidence.** These are separate rows: `independently_model_checked`,
  `static_unconditional`, `static_conditional`, `static_incomplete`,
  `ssa_placement_guess` and `none`. "Unconditional" means that no contract or
  library summary is assumed. It does not mean that nothing is owed.
  Conditional and incomplete bytes never enter an unconditional total.
- **Contracts and library summaries.** A lifetime is conditional when it rests
  on an `io` or decoder contract, or on a hand-written summary of a library
  function such as `bytes.Equal`. `assumptions` names the function. Effects that
  the analysis inferred from source, or that the language fixes (`len`, `copy`),
  need no assumption.
- **Shared ownership decision** (#171). It is asked about every loop allocation
  that the iteration analysis accepts, also when no rewrite supports its type.
  If it declines, the site has no lifetime. It is `unresolved_lifetime`, it owes
  `shared_ownership_decision`, and what the decision left open is its blocker.
  It is never offered to runtime bookkeeping. There is one exception: if only
  external contracts are open, and the report can name them, the lifetime is
  conditional on them. Slot reuse is not part of this report, so switching it on
  or off changes no class.
- **Regions.** A region is a group of allocations in a loop that would die
  together. The analysis recognises the shape but does not show that the loop
  ends or that the group stays bounded, so its evidence is `static_incomplete`.
  A list that grows across iterations fails the iteration analysis and is
  unresolved.
- **Obligations.** Each candidate lists what is still unproven, for example
  `panic_cleanup` or `lowered_pointer_liveness`. A release point inside a
  spawned function also owes `borrower_completion`: a goroutine that blocks
  first never reaches it. An unresolved site lists the conditions that failed.
  The report ranks obligations by bytes. A candidate release point is not
  promoted because a native run was clean.
- **Blockers.** One primary blocker per byte without a lifetime, all
  contributing ones kept, each in one of the issue's cause groups.
- **Strict GC-free (strategy E).** Its share counts only allocations with an
  unconditional lifetime and no outstanding obligation. A program qualifies only
  if that is all of them. Every candidate today owes something, so none can
  qualify yet. The report lists what is missing.

### Ownership shapes

What the report says for the shapes in section 3 of the issue. Each row is
pinned by `TestReclamationOwnershipShapes`. Fixtures: `testdata/reclamation128`,
`testdata/reclamation128_classes` and `testdata/reclamation128_borrow`.

| Shape | Conclusion | Boundary or blocker |
|---|---|---|
| Function-confined | unique owner | release point after the last use |
| Returned, then consumed by the caller | transferred | release point in the caller |
| Handed to one goroutine, no join | transferred | release point in the goroutine, which owes `borrower_completion` |
| Lent to goroutines and joined | depends on the exact form, see below | see below |
| Loop-local temporary | reusable storage | end of the iteration |
| Aggregate built by `append` | unresolved | `unresolved_pointer_alias`: `append` may replace the storage |
| Stored in a global, a map or a cache slot | runtime bookkeeping if pointer-free, else unresolved | `shared_mutable_state` |
| Sent on a buffered channel | runtime bookkeeping if pointer-free, else unresolved | `channel_ownership_unknown` |
| Borrowed header (`d[:16]`) | not an allocation | none |
| Cycle | unresolved | `shared_mutable_state`. Never offered to reference counting |

**Bounded shared borrowing is mostly not recognised.** One form is: a single
goroutine takes the buffer and the `*sync.WaitGroup` as arguments, the function
that allocates the buffer also calls `Wait`, and no other group in the program
is added to. The issue's own example is not that form.

| Form | Conclusion | Why |
|---|---|---|
| One goroutine, buffer and group as arguments, then `Wait` | bounded borrow | release at `Wait` |
| The same, and the owner reads the buffer after `Wait` | unique owner | release after that read |
| The same, in a program that adds to another group | runtime bookkeeping | `unjoined_goroutine`: the join is not proven |
| One goroutine that captures the buffer, then `Wait` | transferred | the join is not used. Release point in the goroutine, which owes `borrower_completion` |
| Two goroutines take the buffer as an argument, then `Wait` | unresolved | `unjoined_goroutine`: only one transfer is modelled |
| Two goroutines capture the buffer, then `Wait` | unresolved | `unjoined_goroutine` |
| **The issue's example**: a function borrows `data` from its caller, two goroutines capture it, then `Wait` | runtime bookkeeping | `unjoined_goroutine`, at the caller's allocation |

These are limits of the analysis. In every form above the join does bound the
borrow, and a programmer can see it.

## 3. Results

Full tables: [`results/all/summary.md`](results/all/summary.md) (every
dependency analysed, the standard library included) and
[`results/application/summary.md`](results/application/summary.md) (the
workload's own package only).

### Development workloads

Shares of allocated bytes, `all` scope. **This table and the points below it
wait for the final rerun**, except the last point.

<!-- rerun: results/all/summary.md, first table -->
| Workload | Static, unconditional | Static, contract-dependent | Runtime-assisted | Unresolved | Implicit | Unmatched |
|---|---|---|---|---|---|---|
| cliparse | 0.0% | 0.0% | 0.0% | 48.4% | 42.9% | 8.7% |
| compress | 0.0% | 0.0% | 0.0% | 99.8% | 0.0% | 0.2% |
| httpreq | 0.0% | 0.0% | 29.6% | 66.0% | 0.4% | 4.0% |
| jsondecode | 0.0% | 0.0% | 0.0% | 1.2% | 5.9% | 92.8% |
| pprofparse | 0.0% | 0.0% | 5.7% | 53.1% | 15.8% | 25.3% |
| slogbench | 0.0% | 0.0% | 0.0% | 0.1% | 0.7% | 99.2% |
| tmplrender | 0.0% | 0.0% | 0.0% | 47.9% | 3.2% | 48.9% |
| reusebuf (built for reuse) | 100.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| typedreuse (built for reuse) | 0.0% | 99.7% | 0.0% | 0.1% | 0.0% | 0.2% |

- **No ordinary workload has a byte-significant unconditional lifetime.** Only
  reusebuf does. typedreuse has lifetimes that depend on a named contract, and
  with the current rules only in application scope.
  Both were written to exercise the transformations, so a pooled or mean
  figure over all nine would mislead. The summary's "Ordinary workloads and
  those built for reuse" table keeps the two groups apart.
- **Lifetimes exist, but on sites that allocate little.** In jsondecode 194 of
  2,367 heap sites have an inferred lifetime. They carry none of the bytes. <!-- rerun: results/all/summary.md, "Sites", jsondecode row -->
  That count included regions and `append` argument arrays, which the current
  rules leave out, so the next one will be lower.
- **Two workloads look good only with less analysis.** With application scope,
  compress (99.7%) and httpreq (60.8%) <!-- rerun: results/application/summary.md, first table, "Contract-dependent" -->
  have contract-dependent lifetimes: the
  buffer is passed to an `io` call assumed not to keep it. With the
  dependency's body in scope, the analysis follows the call and meets one it
  cannot bound. The contract is an assumption, not a result.
- **Nothing was independently evaluated.** The model checker covered 0 bytes
  in every workload. <!-- rerun: results/all/summary.md, first table, "Independently evaluated" -->
  Every lifetime above is the analyser's own conclusion.
- **One decimal is more than the measurement supports.** Shares move between
  runs of the same binary, because the runtime's own allocations differ. Over
  five runs in application scope typedreuse gave 99.40% to 99.51%, and the
  published run gave 99.71%. The shared line in slogbench gave 97.9% to 98.1%.
  jsondecode moved by less than 0.01 points. The two that moved allocate under
  10 MB in total, so tens of kilobytes show. Read differences below half a
  point as noise.

### Retrospective holdouts: not independent evidence

Trial run with the current rules, `all` scope, share of the profiled bytes.
The final rerun replaces it and writes the full tables to `results/`.

| Workload | Static, unconditional | Static, contract-dependent | Runtime-assisted | Unresolved | Implicit | Unmatched |
|---|---|---|---|---|---|---|
| jsonparse | 0.0% | 0.0% | 0.0% | 8.5% | 12.2% | 79.3%, of it reflection 73.0% |
| mutablecache | 0.0% | 0.0% | 24.4% | 74.9% | 0.0% | 0.6% |
<!-- rerun: results/all/summary.md, "Retrospective holdouts" -->

These two are here because the issue lists them. They cannot support a claim
about unseen programs: an analysis rule was changed until `jsonparse` passed
([`bench/HOLDOUT.md`](../../../bench/HOLDOUT.md)). That case is its
document, 4.4% of the bytes. It has a contract-dependent lifetime in application
scope only. With the decoder in scope it has none. The programs and
`bench/holdout-v1.json` are unmodified. The runs differ from the nine:

- The programs have no profile flag, so the profile is their test binary's.
- The test runs both modes. The stock mode runs once and the hand-reuse mode
  twice. The stock mode makes 71.4% of the bytes in `jsonparse` and 74.9% in
  `mutablecache`, the hand-reuse mode 19.1% and 24.4%. A stock run alone would
  have other shares.
- The fixture and the `testing` package allocate too. The fixture makes 4.9% of
  `jsonparse`. The rest of the process makes 4.6% there and 0.7% in
  `mutablecache`. `testing` is not in the analysed program, so its bytes are
  `outside_analysis_scope`.
- The input is the test's, not the frozen configuration: 25 operations on 9
  comments for `jsonparse`, 5,000 puts for `mutablecache`. `-test.count=100`
  repeats it so that the start of the process carries little weight.
- There are no runtime totals to check the profile against, and no collector
  figures.

### A program of useful size: golife

`golife coverage -reclamation` on `bench/cliparse`, run in process by
`BenchmarkSelfCoverage` in `cmd/golife`. The profile holds 536 MB in 5.1 million
objects. Trial run with the current rules.

| Analysed | Any lifetime | Runtime-assisted | Unresolved | Implicit | Unmatched |
|---|---|---|---|---|---|
| own code | 0.0% | 0.0% | 0.0% | 0.0% | 100.0%, of it outside the scope 99.9% |
| own code and the top five packages | 0.0% | 0.0% | 27.3% | 56.7% | 16.0%, of it outside the scope 5.8% |
<!-- rerun: results/application/summary.md and results/top5/summary.md, "A program of useful size" -->

- **Own code** is `cmd/golife` and `internal/`. It makes almost none of the
  bytes itself. They come from the Go parser and type checker. The type checker
  records its results in maps, and the growth of maps is 47% of all bytes.
- **Top five** adds the five packages that allocate most in the profile:
  `go/types`, `go/parser`, `go/ast`, `os` and `go/scanner`. The rule was fixed
  as "the top five" and not varied.
- **Every dependency** was not measured. The analysis was stopped after 25
  minutes and 5.9 GB of memory.
- The program comes from the same repository as the analysis. It was not used
  to change a rule.
- The profile is a test binary's here too, and there are no runtime totals or
  collector figures.

### Public programs written by others: gofmt and callgraph

Both are unmodified, and their code played no part in any rule. They were picked
before their classes were known: they had to be public, depend on real packages,
and give an exact profile. Trial run with the current rules.

- `gofmt`, from the Go toolchain, formats the files of package `net/http`,
  through its own test `TestAll` with one goroutine. The test formats each file
  twice. 73 MB.
- `callgraph`, from `golang.org/x/tools` in the version of `go.mod`, analyses
  `bench/cliparse` with `-algo=rta`. 506 MB. It is dependency-heavy: `go/ssa`
  and `go/packages` of the same module, `x/mod`, `x/sync`, and `go/types` of the
  standard library.

| Program | Analysed | Any lifetime | Runtime-assisted | Unresolved | Implicit | Unmatched |
|---|---|---|---|---|---|---|
| gofmt | own package | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% |
| gofmt | own package and the top five | 0.0% | 1.8% | 46.0% | 34.7% | 17.5% |
| callgraph | own package | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% |
| callgraph | own package and the top five | 0.0% | 0.0% | 21.5% | 36.8% | 41.7% |
<!-- rerun: results/application/summary.md and results/top5/summary.md, "Public programs written by others" -->

- The rules of section 1 withheld a lifetime from 0 bytes in gofmt and from 768
  bytes in callgraph.
- callgraph has 8 sites with an inferred lifetime and gofmt has 1. They carry
  less than 0.05% of the bytes.
- The Go compiler was tried first as the second program. Its analysis was
  stopped after 6 min 40 s without a result, so it is not in the table.
- callgraph is not independent of `golife` above. Its top five packages include
  `go/types`, `go/parser`, `go/ast` and `os`, as golife's do.
- Both are command-line tools that work on Go source, from the same authors.
  They are not a sample of Go programs either.

### What blocks a lifetime

The shares in this table and in the paragraph after it **wait for the final
rerun**. The text in the last column describes the current rules.

<!-- rerun: results/all/summary.md, "Cost without an established lifetime, by primary blocker" -->
| Cause | Where it dominates | Kind of limit |
|---|---|---|
| `reflection_created_storage` | jsondecode 92.7%, tmplrender 38.3% | dynamic: package `reflect` allocates for a type known only at run time |
| `ambiguous_allocation_identity` | slogbench 98.2%, pprofparse 25.3% | Alloy: several allocations on one line, and a Go heap profile records no column. In slogbench the current rules settle the class: three operations share the line, the compiler keeps the argument array off the heap, and the other two both box a value |
| `unknown_call_effect`, `unknown_interface_target` | compress 99.7%, httpreq 60.8% | Alloy: summaries and dynamic targets in dependencies |
| `shared_mutable_state` | pprofparse 55.5%, cliparse 31.8%, httpreq 31.4% | the program: the object is stored where others read it |
| `unresolved_pointer_alias` | typedreuse in `all` scope | Alloy: among others, the object is stored into a local variable that the trace does not follow (source `store_escape_into_local`). Nothing says that others read it |
| implicit operations (`model_unsupported`) | cliparse 42.9%, pprofparse 15.8% | Alloy: closures, boxing and append growth have no lifetime analysis |

The summary's "upper bound" table asks what one added capability could recover
at most, counting only bytes with no other blocker. Averaged over the nine
workloads: identity on shared lines 15.9%, reflection 14.6%, dependency call
effects 11.1%, shared state 9.3%, implicit operations 7.7%. <!-- rerun: results/all/summary.md, "Upper bound on what lifting one blocker could recover", mean column -->
The current rules move most of the first figure to implicit operations.
Lifetime analysis of implicit operations is then the largest item that Alloy
could address. Column-level identity would say which site the remaining bytes
belong to. It would not bound their lifetime.

## 4. Tracing or bookkeeping

What else could handle the unresolved cost. A design exercise: none is built.
The two shares in the reference counting row **wait for the final rerun**.

<!-- rerun: the two shares in the reference counting row, results/all/summary.md, "Runtime-assisted opportunity" -->
| Mechanism | Covers | Does not cover | Needs |
|---|---|---|---|
| Ownership transfer | returned and handed-off objects with one owner | shared or stored objects | precise call effects across packages |
| Inferred regions | cohorts that die together | members that escape the cohort | a proof that a region's retention is bounded |
| Reference counting | pointer-free objects in shared state (httpreq 29.6%, pprofparse 5.7%) | cycles | a write barrier on every reference store, atomic across goroutines |
| Goroutine-local ownership | hand-offs through a channel or `go` | objects read by several goroutines | knowing every reader |
| Bounded generations | loop storage with a known number of live versions | unbounded retention | generation checks at run time |
| Runtime-assisted borrowing | borrows whose end is dynamic | borrowers that never end | a runtime borrow record |
| Tracing collector | everything | nothing | what Go has today |

Pointer-containing shared objects are left out of the runtime-assisted class
because they can form cycles. That is conservative: many are acyclic, and the
analysis does not try to show it.

## 5. What this says about garbage collection cost

Little, and that is a result. Do not read a byte share as a GC saving.

- The collector's work follows the live pointer-bearing heap and how often it
  runs, not the bytes allocated. A dead pointer-free buffer costs it almost
  nothing beyond bringing the next cycle closer.
- The largest bounded class here is short-lived and pointer-free, the cheapest
  kind for the collector.
- Freeing at a release point also costs something (a size-class lookup, a free
  list, synchronisation). Nothing here measures that.
- `bench/internal/measure` reported `gc_scan_bytes` as the bytes scanned during
  a run. It is not: `/gc/scan/total:bytes` is a gauge, so the field is the
  change in scannable space. The comment is corrected and `scannable_bytes`
  added. The `gc_scan_bytes` rows in `docs/audit/testdata/perf/typed` should
  not be read as collector work.

What the issue's section 8 lists, and what is measured. The tables are in the
summaries. They are descriptive: one ordinary run of each workload, on a shared
machine. No claim rests on them.

| Quantity | Status |
|---|---|
| Allocation rate | measured: bytes over the wall time of the loop |
| GC CPU, cycle frequency, peak RSS | measured in the same run |
| Scannable live memory | measured at the last collection. It includes stacks and globals |
| Pointer density | partly: the share of bytes whose type can hold pointers. How many words of an object are pointers is not measured, and boxed or unmatched bytes have no known type |
| Live heap | not measured. `live_heap_bytes` is the heap allocated when the loop ends. No collection is forced first, so it includes dead objects |
| Heap after drain | not measured, for the same reason |
| Lifetime distribution | not measured. A heap profile records allocations, not ages. The short and long classes in the summary are the analyser's inference, not observed ages |

The relation between these and allocation bytes is not measured either. That
needs runs that change one of them at a time.

## 6. Limits of the measurement

- Nine small programs, two old holdouts, `golife` and two public programs, one
  input each.
  They are not a random sample of Go applications, and nothing here says how
  common any of their shapes is.
- Section 9 of the issue names five kinds of workload. This is what fills each:

  | Kind | Filled by |
  |---|---|
  | Existing development workloads | reusebuf, typedreuse, pprofparse, httpreq, compress, jsondecode, slogbench, tmplrender, cliparse |
  | Existing synthetic workloads | the same nine: each is a driver written here with a generated input. reusebuf and typedreuse were written for a transformation |
  | Existing retrospective holdouts | jsonparse, mutablecache. Not independent evidence |
  | Dependency-heavy public workloads | callgraph, and gofmt with little beyond the standard library. Beside them, pprofparse drives `github.com/google/pprof` and golife drives `golang.org/x/tools`, but those two programs come from this repository. No server or long-running program is among them |
  | The frozen #119 corpus | **nothing**. It may not be given to `golife` before Phase B of #119 |

- Not every program in `bench/`. The nine share a harness that writes an exact
  profile and runtime totals under one set of flags. `appendgrow`,
  `bytepipeline`, `provdecode`, `regioncohort`, `regionretention` and
  `slotcache` have flags of their own and most were written to exercise one
  transformation, so they would add to the built-for-reuse group.
- The retrospective holdouts, `golife` and `gofmt` are profiled through test
  binaries.
  Section 3 lists how that differs. They have no runtime totals to compare the
  profile with, and no collector figures.
- The compiler's messages cover only the packages named on the command line. In
  `all` scope the report judges a dependency's lines from their source.
- The rule of section 1 is strict for lifetimes only. A site without one can
  still take bytes of an operation beside it that is no site.
- The profiled program must be built with the same toolchain and flags as the
  build that produced the messages. The test binaries are built with default
  flags, as that build is.
- "Does not escape" on a literal is about the function's own compilation. An
  inlined copy can still allocate. The site then leaves the baseline without
  bytes, and the copy's bytes stay unmatched or with a neighbour that has no
  lifetime.
- Operation counts are arbitrary, so pooled figures weight workloads
  arbitrarily. They rank causes within this corpus only.
- For the nine, the baseline is the profiled operation loop at rate 1. For the
  others it is the whole process at rate 1: a test binary, or callgraph itself.
- An inferred lifetime is only as good as the analysis. #120 and #170 found
  retention the analysis had missed. A later correction can only lower the
  bounded shares.
- Bookkeeping opportunities ignore the cost of the bookkeeping.

## 7. Reproduce

From the repository root:

```sh
# everything, into a directory of your choice
docs/research/reclamation-128/reproduce.sh /tmp/rc128

# a subset
WORKLOADS="reusebuf slogbench" SCOPES=application \
  docs/research/reclamation-128/reproduce.sh /tmp/rc128
```

For one development workload `W` with `OPS` operations and scope `S`, the script
runs:

```sh
go build -o golife ./cmd/golife
go build -o W ./bench/W
./W -mode=stock -ops=OPS -seed=1 -memprofile=W.prof -metrics-out=W.metrics.json
./W -mode=stock -ops=OPS -seed=1 > W.run.json
./golife coverage -reclamation -scope=S -escape=auto -profile=W.prof \
  -runtime-metrics=W.metrics.json -format=json -dir bench/W .
```

For the other groups there is no `-runtime-metrics`. The profile comes from a
test binary, run in the package's own directory, except for callgraph:

```sh
go test -c -o jsonparse.test ./bench/jsonparse     # or mutablecache
jsonparse.test -test.count=100 -test.memprofilerate=1 -test.memprofile=W.prof

go test -c -o golife.test ./cmd/golife
golife.test -test.run='^$' -test.bench='^BenchmarkSelfCoverage$' \
  -test.benchtime=1x -test.memprofilerate=1 -test.memprofile=W.prof
./golife coverage -reclamation -scope=application -escape=auto \
  -profile=W.prof -dir . ./cmd/golife ./internal/...
# in place of the scope "all": add -top-allocation-packages=5, written to top5/

# in $(go env GOROOT)/src/cmd/gofmt
gofmt.test -test.run='^TestAll$' -n=1 -files=GOROOT/src/net/http/*.go,... \
  -test.memprofilerate=1 -test.memprofile=W.prof

GODEBUG=memprofilerate=1 callgraph -algo=rta -format=digraph \
  -memprofile=W.prof ./bench/cliparse
```

Time per analysis in the trial run, both output formats side by side, on a shared
machine with 4 CPUs. `times.txt` records it for every workload.

| Workload | `application` | `all` |
|---|---|---|
| jsonparse | 5 s | 43 s |
| mutablecache | 4 s | 17 s |
| golife | 12 s | 9 min 15 s for `top5` |
| gofmt | 4 s | 10 s for `top5` |
| callgraph | 8 s | 10 min 20 s for `top5`, one format alone |

The operation counts are in `reproduce.sh`. `compact.py` reduces each JSON
report to its aggregates and the sites that allocated. `KEEP_FULL=1` keeps the
full reports. `summarise.py DIR` renders the tables. The script removes the
paths of the repository, of the output directory, of GOROOT and of the module
cache. The revision
and the toolchain are in [`decision.md`](decision.md).
