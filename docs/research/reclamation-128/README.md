# Issue #128: deterministic reclamation feasibility

How much of ordinary Go heap allocation has a lifetime a compiler could bound?
This is an analysis-only measurement. It implements no reclamation and
authorises none. The conclusion is in [`decision.md`](decision.md).

`golife coverage -reclamation` produces the report. `reproduce.sh` runs it over
nine of the programs in `bench/`. They are the nine that run their loop through
`bench/internal/measure`, which writes the exact profile, the runtime totals and
the collector figures this needs. Section 6 says what that leaves out. No
holdout is used.

> The figures below were measured before the report's attribution and evidence
> rules were tightened. The text describes the current rules. The next run on a
> pinned commit replaces the figures. The largest expected change: most of the
> unmatched bytes in slogbench move to implicit operations.
<!-- rerun: remove this note once results/ is regenerated -->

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
compiler reports it keeps off the heap. The message must be about that very
operation: same file, same position, same kind. "Does not escape" on a `make`
of variable size, a map or a channel is not enough, because those still use the
heap above a small size. A named variable counts as kept off the heap when
`-escape=auto` compiled its package and the compiler did not report moving it.
The compiler reports only on the packages named on the command line, so in
`all` scope the locals of every dependency stay in the baseline as guesses.
They have no bytes. The site tables count them separately.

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
  unmatched.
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
workload's own package only). Shares of allocated bytes, `all` scope:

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
  reusebuf does. typedreuse has lifetimes that depend on a named contract.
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

### What blocks a lifetime

<!-- rerun: results/all/summary.md, "Cost without an established lifetime, by primary blocker" -->
| Cause | Where it dominates | Kind of limit |
|---|---|---|
| `reflection_created_storage` | jsondecode 92.7%, tmplrender 38.3% | dynamic: package `reflect` allocates for a type known only at run time |
| `ambiguous_allocation_identity` | slogbench 98.2%, pprofparse 25.3% | Alloy: several allocations on one line, and a Go heap profile records no column. In slogbench the current rules settle the class: three operations share the line, the compiler keeps the argument array off the heap, and the other two both box a value |
| `unknown_call_effect`, `unknown_interface_target` | compress 99.7%, httpreq 60.8% | Alloy: summaries and dynamic targets in dependencies |
| `shared_mutable_state` | pprofparse 55.5%, cliparse 31.8%, httpreq 31.4% | the program: the object is stored where others read it |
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

- Nine small programs, one input and one seed each. They are not a sample of
  Go applications.
- Not every program in `bench/`. The nine share a harness that writes an exact
  profile and runtime totals under one set of flags. `appendgrow`,
  `bytepipeline`, `provdecode`, `regioncohort`, `regionretention` and
  `slotcache` have flags of their own and most were written to exercise one
  transformation, so they would add to the built-for-reuse group.
- No retrospective holdout. The issue asks for the existing ones. Holdout v1
  (`jsonparse`, `mutablecache`) cannot run here: it writes no profile and no
  runtime totals, and adding flags would change frozen programs. Its status is
  also not clear enough. `bench/HOLDOUT.md` says it is no longer independent
  evidence, but `bench/README.md` still calls it frozen, and no document
  retires it. The frozen holdout v2 (#119) may not be given to `golife` before
  its Phase B.
- Operation counts are arbitrary, so pooled figures weight workloads
  arbitrarily. They rank causes within this corpus only.
- The baseline is the profiled operation loop at rate 1.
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

For one workload `W` with `OPS` operations and scope `S`, the script runs:

```sh
go build -o golife ./cmd/golife
go build -o W ./bench/W
./W -mode=stock -ops=OPS -seed=1 -memprofile=W.prof -metrics-out=W.metrics.json
./W -mode=stock -ops=OPS -seed=1 > W.run.json
./golife coverage -reclamation -scope=S -escape=auto -profile=W.prof \
  -runtime-metrics=W.metrics.json -format=json -dir bench/W .
```

The operation counts are in `reproduce.sh`. `compact.py` reduces each JSON
report to its aggregates and the sites that allocated. `KEEP_FULL=1` keeps the
full reports. `summarise.py DIR` renders the tables. The script removes the
paths of the repository, of the output directory, of GOROOT and of the module
cache. The revision
and the toolchain are in [`decision.md`](decision.md).
