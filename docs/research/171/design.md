# Issue #171 A1/A2: one ownership decision per allocation and strategy

Status: adopted, slots before bytes; `-slots` is switched off since. What each step did, and where it departs
from this text, is in [results.md](results.md). Evidence:
[inventory.md](inventory.md).

## 1. Problem

The deep flow trace already knows who can reach an allocation. No rewrite reads
it. Each strategy classifies the same instructions again and trusts its own
answer, so one engine printed `store_escape` while another authorised the
rewrite. #170 repaired individual classifiers. The slot defects in inventory
section 3 show that the next gap is found the same way.

## 2. Do we need new IR?

No. `flow` traces and `effects` summaries hold the facts. Three things are
missing around them.

1. **Transfers are not blockers.** Flow lists returns, captures, spawns and
   sends in separate fields. A reader that looks only at `Blockers` misses them
   (224 rows). The facts below include all of them.
2. **Slots need a second starting point.** Tracing the stored allocation stops
   at `c.slots[i] = d`. Starting the same trace at the *addresses of the
   container* answers who can still reach an old slot value.
   `internal/ownership/compare` does this today with `flow.TraceFrom`
   unchanged. On the development fixtures it reports all five defects it can
   see, reports the unscanned accessor in the sixth, and stays silent on the 18
   other rewritten slot stores.
3. **Order.** Flow does not know "next iteration" or "after this store". Those
   queries exist (`iterlife.outlives`, `slotgen.survives`, `appendgen.after`)
   and stay with the strategies as proofs.

Alternatives rejected: extending region's points-to graph to the whole program
(new IR, and it has no order either); and only adding cross-checks between
engines (it keeps six classifiers, and two can be wrong together).

## 3. Representation

New package `internal/ownership`. It imports `analysis`, `flow`, `effects`,
`allocid` and `summary`, and none of the strategies.

```go
// Fact is one thing that may keep storage reachable, or that the analysis
// could not follow. The zero set means nothing was found and all was followed.
type Fact struct {
    Code     string          // flow or effects code, or one of section 4
    Source   string          // flow.trace, effects.summary, ownership.holder, ...
    Instr    ssa.Instruction // the program point; nil only for limits
    Position string
    Path     string
}

type Facts struct { // no exported fields: ID() and List() return copies
    id    allocid.ID
    facts []Fact
    set   *Set
}

func (s *Set) Allocation(site *flow.AllocSite) *Facts // also append growth
func (s *Set) Holder(store *ssa.Store) *Facts         // a slot container

type Operation struct {
    Strategy string          // bytes, growth, slots, typed, regions
    Name     string          // replace-make-with-reuse, ...
    At       ssa.Instruction // the program point being rewritten
}

// Proof discharges one fact for one strategy. Holds looks at the instruction
// itself; a strategy cannot simply assert it.
type Proof struct {
    Name    string
    Assumes string // contract code when the proof is a trusted assumption
    Holds   func(*Facts, Fact, Operation) bool
}

var proofs map[string]map[string][]Proof // strategy -> fact code -> proofs

func (s *Set) Decide(f *Facts, op Operation, own ...Obligation) Decision
```

`Decide` authorises only if every fact is discharged by a proof in the table
and every strategy obligation passed in `own` is discharged. A code that is not
in the table blocks. There is no way to remove a fact.

`Decide` also checks that the operation is one the facts can answer for. If not,
the obligation `operation_valid` is open:

| Blocker | Rule |
|---|---|
| `unknown_strategy` | the strategy is one of the five |
| `operation_not_identified` | `At` is set |
| `operation_not_about_allocation` | bytes, growth, typed, regions: `At` is the instruction that allocates. slots: `At` stores that allocation, and the container facts are about the container it writes to. growth: every append in `Group` is in the same function. The facts come from the same `Set` |
| `holder_not_traced` | slots: the facts include those about the container |

A strategy owes the obligations that the facts cannot settle (`ownership.Owed`,
[decision-table.md](decision-table.md)). One that it does not pass is open:
`obligation_not_passed`. `With` accepts only a container that the same `Set` traced
(`holder_from_another_analysis`).

`Facts` for an allocation is the union of the deep trace and the local trace
plus callee summaries. Both exist already. Either one holding a fact is enough,
so a gap in one is covered by the other. The trace is computed once per site
and kept on the `Set`; `lifetime` then reuses it, so the extra cost is the local
trace.

### Identity

- The key is `allocid.ID` + strategy + operation + position of `Operation.At`.
  Growth uses the existing `append_growth` IDs from `flow.ImplicitSites`.
- `allocid.DynamicInstance` and `allocid.Generation` never appear in a decision.
- The rewriter joins by exact file, line, column. A file whose positions a line
  directive can move declines. All IDs at one position must
  authorise. Several IDs with the same generic origin and ordinal are
  instantiations. Anything else at one position is
  `ambiguous_allocation_identity`. No match is `no_decision_for_allocation`.
- `reuse.Site` gains the ID, so reports stop joining on position strings.

## 4. How facts propagate

| Topic | Rule |
|---|---|
| Aliases | Every value the trace visits: slices, element and field addresses, phis, call results, loads of references, local variable cells |
| Repeated arguments | every position is followed (#170) |
| Retention | `store_escape`, `store_to_map` (key or value), `interface_box`, `panic_escape`, `closure_capture_escape`; through calls by the trace and by `Retained` |
| Publication | returns from the allocating function (`returned`), `go` arguments (`spawned`), captures (`captured`), sends |
| Borrowed storage | the value is not allocated here: `borrowed_storage`. A holder with any store of borrowed or unknown storage has it for all its sites |
| Surviving readers | holder trace: any load whose value is still used after `Operation.At` (`surviving_reader`), is returned or retained |
| Holder identity | `holder_published` (its address leaves), `holder_copied`, `holder_type_converted`, `accessor_not_analysed`, `holder_reaches_reflect_or_unsafe` |
| Loop-carried | alias reaches a loop-header phi or a use after the back edge: `loop_carried_alias` |
| Unknown effects | dynamic call, no body, no summary, unmodelled instruction, summary not known: the flow or effects code. Each blocks |
| Joins | A phi or a parameter is the union of its inputs. Facts on either branch count. Nothing is removed at a join |
| Contracts | a `ContractUse`, or a proof with `Assumes`, makes the decision conditional; default trust declines it |

**Termination.** A trace visits each SSA value at most once, so cycles and
recursion end. Recursive callees share one parameter value, which merges their
contexts and only adds facts. Summaries start unknown and a known summary is
built only from known ones, so stopping early leaves unknown.

**Limits.** 20000 values per trace gives `analysis_limit_exceeded`; 12 summary
rounds gives `summary_not_converged` (today it reads as `callee_unknown`); an
unstable region summary is discarded. All three are facts without a proof, so
they can never authorise. That holds for the copy proofs as well: a trace that
stopped early does not show that a fact is only about a copy. A callee, closure
or caller cut off by `MaxFunctions` is a fact too.

## 5. Which proof may discharge what

These are all the proofs. Everything not listed blocks every strategy.

| Fact at instruction | Proof | Strategies | Condition checked |
|---|---|---|---|
| `append_may_replace` | `append_source_copied` | bytes, regions, typed, growth | the value is only the last argument, and elements hold no pointers |
| `append_may_replace` | `self_append` | growth | the instruction is one of the rewritten appends and the value is its first argument |
| `unmodelled_callee` | `audited_summary` | bytes, regions, growth | the callee is in the `summary.Package` table |
| `unmodelled_callee`, `dynamic_call` | `io_no_retain` (assumption) | bytes, regions, growth | `Read`/`Write` shape or a listed forwarding function; no retaining implementer in the program |
| `interface_box`, `unmodelled_callee` | `decoder_no_retain` (assumption) | typed | the record's own pointer, only used as the destination of a listed decoder, no custom decoding methods |
| `store_escape` | `slot_store_is_operation` | slots | the instruction *is* `Operation.At`, and the holder facts are all clear |
| any fact about a value loaded from the storage | `loaded_value_is_not_the_storage` | typed | no reference to the storage is in memory, and the value at the instruction is not one ([results.md](results.md), step 4). The array of a slice field that is kept has a decision of its own, `keep-field-array` |
| any fact whose path crosses `string([]byte)` | `string_conversion_copies` | all | the conversion is on every path to the fact; a language rule |

The last proof needs the trace to keep string copies apart. It is applied when
facts are collected for a decision. `flow` and `effects` stay as they are,
because changing them would widen what callers accept.

An escape can be a legitimate transfer, but only through a row here. A strategy
that finds a positive local pattern has nothing it can cancel.

Obligations every record lists: `identity_unique`, `no_retention`,
`no_publication`, `no_unknown_effect`, `not_loop_carried` (loops) or
`old_value_dead` (slots), `owned_storage`, `analysis_complete`.

Strategy obligations, kept where they are now:

| Strategy | Kept checks |
|---|---|
| bytes | iteration confinement, no re-entry, length type, zeroing, retention bound |
| growth | capacity, nil-ness and overlap not observed; previous generation dead |
| slots | fresh and fully owned stores, no concurrency, capacity not observed, pointer-free elements, no panic between make and store |
| typed | reset supported, post statement, retained fields not leaked, pointer clearing |
| regions | cohort in one loop, pointer-free members; each member also needs its bytes decision |

## 6. Decision record

One JSON object per ID, strategy and operation, as in the handoff contract.
`blockers` holds every fact. A discharged one names its proof in the matching
obligation. A record that says `authorise` with an undischarged blocker cannot
be built, because `Decide` is the only constructor.

```json
{"schema":1,"revision":"<sha>","allocation_id":{"package":"example.com/slot_global_addr","file":"main.go","line":8,"column":11,"kind":"make_slice","function":"example.com/slot_global_addr.put","ordinal":1},"strategy":"slots","operation":"replace-slot-value-in-place","source_position":"main.go:10:7","obligations":[{"name":"no_retention","status":"open","evidence":["main.go:10:7"]},{"name":"old_value_dead","status":"open","evidence":["main.go:13:32"]}],"decision":"decline","assumptions":[],"blockers":[{"name":"store_escape","source":"flow.trace","position":"main.go:10:7"},{"name":"returned","source":"ownership.holder","position":"main.go:13:32"}],"emitted_diff":""}
```

## 7. F120-4: two releases on one path

`check.releasePoints` puts a release after the last read in a branch and an
`exit` release at the shared return, because the branch does not dominate the
return. Path by path:

- branch that reads: release at the read, then again at the return (two);
- branch that does not read: release at the return (one).

Rule: walk each terminal function forward and carry the minimum and maximum
number of releases passed. At every return both must be 1. A release at a block
adds one; a join takes the smaller minimum and the larger maximum. The walk is
bounded by capping the count at 2. If a return has any other answer, the site
gets the named condition `release_not_unique_on_path` and is not a candidate.

No instruction in the source stands for "the edge that skipped the read", so
moving the release is not possible without a new kind of release point. That is
not proposed. Releases stay diagnostic. No rewrite reads them;
`golife run -plan` does, and it stays observation only.

Expected loss: 2 of the development sites, `research120/own003` and
`adversarial/surviving_subslice`. Both change from `candidate` to `unknown`.

## 8. Migration

One commit per step. From step 2 on, a site is rewritten only if the current
checks **and** `Decide` accept it, so a step can only remove sites. The
comparison test reports newly accepted, newly declined and unchanged sites for
each step. Newly accepted must be 0.

| Step | Change | Files | Expected change |
|---|---|---|---|
| 1 | Facts, proofs, `Decide`, records. Comparison only. `golife reuse -decisions=FILE` writes the records and changes nothing else | `internal/ownership/*.go`, `internal/ownership/compare`, `cmd/golife/reuse.go` | none |
| 2a | Bytes consult `Decide` | `internal/reclaim/reclaim.go`, `internal/reuse/reuse.go`, both drivers | none on fixtures; `iterlife/main.go:175` needs `append_source_copied` |
| 2b | Slots consult `Decide` and holder facts | `internal/slotgen/analyse.go`, `internal/reuse/slots.go` | the 5 slot defects decline; the library-only case declines |
| 3 | Growth | `internal/appendgen/uses.go`, `internal/reuse/growth.go` | none on fixtures |
| 4 | Typed | `internal/reclaim/reclaim.go`, `internal/reuse/typed.go` | none on fixtures |
| 5 | Regions | `internal/region/derive.go`, `internal/reuse/reuse.go` (`cohortOf`) | none on fixtures |
| 6 | F120-4 | `internal/check/check.go` | 2 release candidates decline |
| 7 | Remove superseded decisions; reports use IDs | `iterlife.go`, `uses.go`, `slotgen/analyse.go`, `reuse.go`, `cmd/golife/reuse.go`, `cmd/alloy/preview.go`, `internal/suggest` | none allowed |

Step 2b should go first, or the slot flag should be frozen, because `-slots`
changes output today. That order is the orchestrator's decision.

Step 6 does not depend on the others.

Step 7 is off: a review showed that deleting the old checks is not safe
([results.md](results.md), "What step 7 can delete"). It is also
where eligibility could grow by accident. The fixtures show what the
shared facts do not cover and must stay as named strategy obligations:
loop-carried aliases, capacity, overlap, previous generation, foreign storage,
concurrency, reflection and pointer elements. In 19 development slot stores only
such a check declines the site.

### Tests per step

Each step adds a transformed positive control (built, run, output compared) and
an adversarial control (declined with the named fact). Existing tests are not
changed.

| Step | Positive | Adversarial |
|---|---|---|
| 1 | none; `Decide` unit tests: each proof holds where it should | unknown code blocks; a proof at another instruction does not discharge; recursion and a forced limit decline |
| 2a | `cohort_key` (`b`), `append(dst, b...)`, `string(b)`, two makes on one line | deep chain, map key, `dup_arg`, returned alias, retained through a method receiver, one generic instantiation retaining |
| 2b | `slot_reuse` (`Put`), `slotgen` `PutTable` (global), `PutEvicting` | the six `ownership171` programs, `slot_fieldaddr`, `own004_slot`, `arch008_effects` |
| 3 | `growth_loop:18` | `growth_chain`, `growth_key`, `arch008_appendgen`, callee returns the buffer |
| 4 | `typed_reuse:55`, `:81` | `typed_chain`, `typed_key_*`, a kept field retained by a callee, interior pointer |
| 5 | `region_cohort:23`, `:24` | `cohort_chain`, `cohort_key`, one member captured |
| 6 | `branch_two_exits` keeps its candidate | `own003`, `surviving_subslice`, three-way branch into one return |
| 7 | all of the above | all of the above, with 0 newly accepted |

Controls that need new programs go under `testdata/ownership171`.

## 9. Known limits of this design

- `_test.go` files are not loaded. `alloy test -optimise -slots` must either load
  them or decline when the package has test files. Declining would remove slot
  reuse from most real packages under `alloy test`. This is unsettled.
- An exported container field or variable in a non-main package can be reached
  by code that is not loaded. Step 2b declines it (`accessor_not_analysed`) unless
  a main package that covers its importers is loaded. Named here because it is an
  eligibility loss the fixtures do not show.
- The deep trace merges calling contexts, so a helper shared by a retaining and
  a harmless caller can carry facts from one to the other. That loses precision
  and is safe.
- The union of two fact sources that share the flow walker is not independent
  evidence. Workstream B supplies that.
- Timing and peak memory are not measured yet. Step 1 records them.
