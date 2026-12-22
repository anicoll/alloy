# Issue #128: deterministic reclamation feasibility

How much of ordinary Go heap allocation has a lifetime a compiler could bound?
This is an analysis-only measurement. It implements no reclamation and
authorises none. The conclusion is in [`decision.md`](decision.md).

`golife coverage -reclamation` produces the report. `reproduce.sh` runs it over
the nine development workloads in `bench/`. The frozen holdout v2 (#119) is not
used: its protocol forbids running `golife` on it before Phase B.

## 1. What is being distinguished

| Outcome | Meaning | Where it appears |
|---|---|---|
| Allocation elimination | the allocation does not happen | `already_eliminated`, outside the heap baseline |
| Stack allocation | fits an existing stack lifetime | `stack_eligible` |
| Storage reuse | old storage serves the next logical allocation | `reusable_storage`; what `golife reuse` does. The collector still owns the storage |
| Deterministic lifetime inference | a point after which nothing can access the allocation | `retirement_boundary` with its `outstanding_obligations` |
| Deterministic physical reclamation | storage could be freed at that point | not represented as achieved anywhere: `authorises_reclamation` is always false |
| Runtime-assisted ownership | needs dynamic bookkeeping | `runtime_bookkeeping_required` |
| Tracing fallback | no deterministic strategy established | `unresolved_lifetime`, `implicit_allocation`, `unmatched_allocation` |

Optimisation coverage (`-pipeline`, `transformed_byte_coverage`) counts what a
transformation rewrote. This report counts lifetimes. The two are separate
sections and neither feeds the other. "Unresolved" means Alloy did not
establish a lifetime. It does not mean the program needs a tracing collector.

## 2. The report

- **One primary class per heap site.** The rows add up to the baseline.
  Overlapping possibilities are listed as `opportunities` and never summed
  into it.
- **Denominator.** Every profiled heap byte: analysed sites, implicit
  operations (closures, boxing, append growth) and unmatched samples. Unmatched
  cost is also split by cause (`unattributed`).
- **Static site and dynamic instance.** `allocation_id` is the canonical
  static identity from #118. `objects` counts its instances in the profile.
  One site is never treated as one object.
- **Evidence.** `static_unconditional`, `static_conditional` (holds only under a
  named external contract), `independently_model_checked` and `none` are
  separate rows. Conditional bytes never enter an unconditional total.
- **Obligations.** Each candidate lists what is still unproven, for example
  `panic_cleanup` or `lowered_pointer_liveness`. A candidate release point is
  not promoted because a native run was clean.
- **Blockers.** One primary blocker per byte without a lifetime, all
  contributing ones kept, each in one of the issue's cause groups.

### Ownership shapes

What the analysis concludes for the shapes in section 3 of the issue. Fixtures:
`testdata/reclamation128` and `testdata/reclamation128_classes`, pinned by
`TestReclamationOwnershipShapes` and `TestReclamationClassifiesEachHeapSiteOnce`.

| Shape | Conclusion | Boundary or blocker |
|---|---|---|
| Function-confined | unique owner | release point after the last use |
| Returned, then consumed by the caller | transferred | release point in the caller |
| Handed to a goroutine | transferred | release point in the goroutine |
| Lent to a goroutine and joined by `WaitGroup` | bounded borrow | release after `Wait`. Declined if any other group in the program is added to |
| Loop-local temporary | reusable storage | end of the iteration |
| Aggregate built by `append` | unresolved | `append` may replace the storage |
| Stored in a global, map or cache slot | runtime bookkeeping if pointer-free, else unresolved | `shared_mutable_state` |
| Sent on a buffered channel | runtime bookkeeping if pointer-free, else unresolved | `channel_ownership_unknown` |
| Borrowed header (`d[:16]`) | not an allocation | none |
| Cycle | unresolved | never offered to reference counting |

## 3. Results

Full tables: [`results/all/summary.md`](results/all/summary.md) (every
dependency analysed, the standard library included) and
[`results/application/summary.md`](results/application/summary.md) (the
workload's own package only). Shares of allocated bytes, `all` scope:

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
  figure would mislead.
- **Lifetimes exist, but on sites that allocate little.** In jsondecode 194 of
  2,367 heap sites have an inferred lifetime. They carry none of the bytes.
- **Two workloads look good only with less analysis.** With application scope,
  compress (99.7%) and httpreq (60.8%) have contract-dependent lifetimes: the
  buffer is passed to an `io` call assumed not to keep it. With the
  dependency's body in scope, the analysis follows the call and meets one it
  cannot bound. The contract is an assumption, not a result.
- **Nothing was independently evaluated.** The model checker covered 0 bytes
  in every workload. Every lifetime above is the analyser's own conclusion.

### What blocks a lifetime

| Cause | Where it dominates | Kind of limit |
|---|---|---|
| `reflection_created_storage` | jsondecode 92.7%, tmplrender 38.3% | dynamic: package `reflect` allocates for a type known only at run time |
| `ambiguous_allocation_identity` | slogbench 98.2%, pprofparse 25.3% | Alloy: several allocations on one line, and a Go heap profile records no column |
| `unknown_call_effect`, `unknown_interface_target` | compress 99.7%, httpreq 60.8% | Alloy: summaries and dynamic targets in dependencies |
| `shared_mutable_state` | pprofparse 55.5%, cliparse 31.8%, httpreq 31.4% | the program: the object is stored where others read it |
| implicit operations (`model_unsupported`) | cliparse 42.9%, pprofparse 15.8% | Alloy: closures, boxing and append growth have no lifetime analysis |

The summary's "upper bound" table asks what one added capability could recover
at most, counting only bytes with no other blocker. Averaged over the nine
workloads: identity on shared lines 15.9%, reflection 14.6%, dependency call
effects 11.1%, shared state 9.3%, implicit operations 7.7%. Column-level
identity is the largest single item and is an attribution fix. It would say
which site the bytes belong to. It would not bound their lifetime.

## 4. Tracing or bookkeeping

What else could handle the unresolved cost. A design exercise: none is built.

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
- The summary's "Collector cost" table gives cycles, GC CPU share, scannable
  space, live heap and peak RSS for one ordinary run of each workload. It is
  descriptive: one run, on a shared machine, and no claim rests on it.
- Freeing at a release point also costs something (a size-class lookup, a free
  list, synchronisation). Nothing here measures that.
- `bench/internal/measure` reported `gc_scan_bytes` as the bytes scanned during
  a run. It is not: `/gc/scan/total:bytes` is a gauge, so the field is the
  change in scannable space. The comment is corrected and `scannable_bytes`
  added. The `gc_scan_bytes` rows in `docs/audit/testdata/perf/typed` should
  not be read as collector work.

## 6. Limits of the measurement

- Nine small programs, one input and one seed each. They are not a sample of
  Go applications.
- Operation counts are arbitrary, so pooled figures weight workloads
  arbitrarily. They rank causes within this corpus only.
- The baseline is the profiled operation loop at rate 1.
- An inferred lifetime is only as good as the analysis. #120 and #170 found
  retention the analysis had missed. A later correction can only lower the
  bounded shares.
- Bookkeeping opportunities ignore the cost of the bookkeeping.

## 7. Reproduce

```sh
docs/research/reclamation-128/reproduce.sh /tmp/rc128
```

`compact.py` reduces each JSON report to its aggregates and the sites that
allocated. `KEEP_FULL=1` keeps the full reports. `summarise.py` renders the
tables. Revision, toolchain and commands are in `decision.md`.
