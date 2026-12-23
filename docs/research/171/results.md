# Issue #171 A3: results per step

> **`-slots` is switched off** ([below](#slot-reuse-switched-off)). What each strategy
> has to show, and its state, is in [decision-table.md](decision-table.md).

go1.27.5 linux/amd64, 4 CPUs. Inputs: the development fixtures (`testdata`,
`internal/reuse/testdata`, without `challenge172`) and `bench/slotcache`,
`reusebuf`, `appendgrow`, `typedreuse`, `regioncohort`.

## Step 1: comparison only

`internal/ownership` has the facts, the proof table, `Decide`, the holder trace
and the records. `golife reuse -decisions=FILE` writes the records. Nothing
reads a decision.

**Nothing changed.** `golife reuse` built at `8c13d337a` and at this commit gave
the same report, overlay and rewritten files in 722 of 722 runs: 361 patterns,
once with the default flags and once with
`-growth -slots -typed -regions -stack-filter=false`. 89 rewritten files were
compared.

**What enforcing the decision would change** (no trust flags, no stack filter):

| Strategy | Records | Rewritten today | Newly accepted | Newly declined | Unchanged |
|---|---|---|---|---|---|
| bytes | 641 | 59 | 0 | 0 | 59 |
| growth | 117 | 28 | 0 | 0 | 28 |
| slots | 82 | 23 | 0 | 5 | 18 |
| typed | 359 | 25 | 0 | 0 | 25 |
| regions | 32 | 21 | 0 | 0 | 21 |

The typed row is wrong: it leaves out rewrites on a line with two allocations (step 4).

The five are the confirmed defects in `testdata/ownership171`:

| Fixture | Open fact |
|---|---|
| `slot_elemaddr_store`, `slot_elemaddr_arg`, `slot_global_addr` | `holder_published` |
| `slot_global_copy` | `holder_copied` |
| `slot_convert` | `holder_type_converted` |

`slot_open_world` is not in the table because the fixtures are loaded with
`./...`, where nothing calls its `Put`. Loaded as `./lib` it has
`accessor_not_analysed`.

An accepted site needs the strategy's own checks as well as every shared fact,
so a decision cannot accept more than today. In 137 records no shared fact is
open and only the strategy's own obligation declines (bytes 75, growth 11, typed
42, regions 9): loop-carried uses, capacity, overlap, previous generation,
allocations outside a loop. Those obligations must stay with the strategies in
step 7. Another 128 are authorised and not emitted, because the backend supports
no such statement or keeps a stack allocation; the record says which.

```
ALLOY_OWNERSHIP_ALL=1 go test ./internal/ownership/compare -run TestEnforcement -v
```

The test fails if an allocation is rewritten that `baseline-rewrites.txt`, taken
at `8c13d337a`, does not list.

**Departures from the design**

- A copy (`string(b)`, `append(dst, b...)`) is told apart by walking the trace
  again without following it (`flow.TraceCut`). A fact that is then gone is only
  about the copy. The design had this in the collector; `TraceFrom` is unchanged.
- The holder trace follows neither copy, so `append(out, c.slots[i]...)` stays
  harmless for slots, as it is today.
- Loop-carried aliases, borrowed storage and surviving readers are obligations of
  the strategies, not facts.
- `summary_not_converged` is read off the summaries: one that still calls a
  summarised callee unknown was cut off by the round limit.

**Cost.** Mean CPU time per program (highest peak memory over the programs),
each run a process of its own on an otherwise idle machine
(`TestAnalysisCost`). `slots` is analysis only; `reuse` runs every strategy and
includes the compile check of the rewritten source.

| Command, input (runs) | `8c13d337a` | This step | This step, `-decisions` |
|---|---|---|---|
| `slots`, `./cmd/demo` (3) | 0.98 s (157 MiB) | 0.97 s (155 MiB) | |
| `slots`, bench (5) | 1.04 s (190 MiB) | 1.05 s (202 MiB) | |
| `slots`, fixtures (363) | 0.75 s (376 MiB) | 0.75 s (398 MiB) | |
| `reuse`, `./cmd/demo` (3) | 1.92 s (322 MiB) | 1.91 s (316 MiB) | 1.90 s (317 MiB) |
| `reuse`, bench (5) | 2.69 s (378 MiB) | 2.72 s (383 MiB) | 2.69 s (382 MiB) |
| `reuse`, fixtures (363) | 1.62 s (734 MiB) | 1.62 s (744 MiB) | 1.62 s (739 MiB) |

The differences are within the noise of the collector. These programs are small;
no large one was measured.

## Step 2b: slots

A slot store is rewritten only if the slot analysis has no blocker **and**
`Decide` authorises it with the facts about its container. The decision is part
of `slotgen.Site.Eligible`, so `reuse.slotPlanFor` still has one condition to
look at.

**The holder trace.** It accepts four uses of the container and reports every
other one, so a shape nobody thought of declines:

- the container's address is indexed, or overwritten with an empty container;
- a slot's address is loaded from or stored through;
- a container, or a struct that holds it, moves by value only while its slots are
  provably nil;
- a loaded slot value goes where the deep trace follows it and finds no escape.

Everything else has a name:

| Fact | Reported for |
|---|---|
| `holder_published` | any other use of the address of a slot or of the container |
| `holder_copied` | a value that holds the slots, in any instruction or parameter; `append` and `copy` of such elements |
| `holder_type_converted` | a conversion after which the memory has another type |
| `holder_reaches_reflect_or_unsafe` | boxing anything that leads to the container; any `unsafe.Pointer` conversion in the analysed code |
| `accessor_not_analysed` | see the next paragraph |
| flow codes | whatever the deep trace reports for a loaded slot value |

Types are compared by identity, so an alias is the same container.

**Code that was not looked at.** Three kinds count now:

- Functions that no static call reaches, such as a method called through an
  interface. The slot analysis runs a second time over every declared function
  (`flow.BuildDeclared`) and both runs must accept. The second run never adds a
  store.
- Test files. `golife reuse -slots` and `alloy analyse/diff/build/test -slots`
  load the packages as `go test` builds them when a loaded package has test
  files, and require the store to be eligible in every variant. If that load
  fails the store declines with `test_files_not_analysed`. `T.Parallel` counts as
  concurrency.
- Importers. A container in a library that other packages can copy or read
  declines with `accessor_not_analysed` unless a program that imports it is
  loaded together with every package in between. A declared function without a Go
  body in the container's package declines as well.

**Tests.** The seven reproducers (the six fixtures and `slot_test_accessor`) and
six further ones found here fail at the previous commit and decline now:

| Fixture | Route |
|---|---|
| `slot_complit_copy` | `snap := *p` with `p := &cache{}` |
| `slot_outer_copy` | the struct around the container is copied |
| `slot_slice_append` | `append([]cache(nil), xs...)` |
| `slot_global_assign` | `x := [4][]byte{b}; slots = x` puts borrowed storage into a package variable |
| `slot_alias_type` | the reader takes a `type alias = cache` |
| `slot_iface_method` | the reader is a method called only through an interface |

`slot_control` is the positive control: a library, a program that uses it, and a
test file. It is rewritten, prints what stock prints, its tests pass on the
rewritten source, and a put no longer allocates.

**Differences against `8c13d337a`**

| Strategy | Newly accepted | Newly declined | Unchanged |
|---|---|---|---|
| bytes, growth, typed, regions | 0 | 0 | 133 |
| slots | 0 | 5 (the defects above) | 18 |

**Eligibility lost.** No correct rewrite is lost on the fixtures or the bench
workloads (`bench/slotcache` was already declined: `fill(v, seed)` may panic).
Programs outside them will lose:

- library packages analysed without a program that imports them, also under
  `alloy test ./lib`;
- programs with any `unsafe.Pointer` conversion in the analysed packages;
- containers held in another package's generic type (`atomic.Pointer[T]`);
- slices of containers grown with `append`;
- containers used in `t.Run`, benchmarks that run in parallel, or tests that call
  `t.Parallel`.

**Left open by this step.** Four programs still changed their output, because the
old value is read after the store that replaced it. The next section closes them.

**Cost**, measured as in step 1:

| Command, input (runs) | `8c13d337a` | This step |
|---|---|---|
| `slots`, `./cmd/demo` (3) | 0.98 s (157 MiB) | 0.97 s (154 MiB) |
| `slots`, bench (5) | 1.04 s (190 MiB) | 1.07 s (203 MiB) |
| `slots`, fixtures (363) | 0.75 s (376 MiB) | 0.75 s (398 MiB) |
| `reuse`, `./cmd/demo` (3) | 1.92 s (322 MiB) | 1.86 s (312 MiB) |
| `reuse`, bench (5) | 2.69 s (378 MiB) | 2.63 s (375 MiB) |
| `reuse`, fixtures (363) | 1.62 s (734 MiB) | 1.61 s (799 MiB) |

A program with an eligible store and test files is loaded and analysed twice. The
inputs have few of those, so the means do not show it: `slot_control`, which is
one, takes 1.6 s (155 MiB) before and 3.1 s (373 MiB) now.

## Step 2c: `old_value_dead`

Step 2b answers who can reach the container. It left the question of order to
`slotgen.survives`, which looks only at slot loads, only at uses it classifies as
touches, and only at static calls. Four programs read an old value late and got the
new contents, with `old_value_dead: discharged` in the record.

**The rule.** No value that may share storage with an earlier value of any slot of
the container is live across a program point that can run a store into it.

- *Values* (`ownership.Set.OldValues`): everything the deep trace reaches from a
  slot load or from an allocation that is stored into a slot. That covers headers,
  subslices, element pointers, phis, local cells and the parameters of callees. If
  the trace cannot follow one, `old_value_dead` stays open with the trace's code.
- *Program points* (`internal/slotgen/order.go`): the `make` and the store, a call
  that may lead to a store, and the deferred calls of a return. The `make` counts
  because the rewrite writes to the old storage there, not at the store.
- *Calls* (`internal/slotgen/calls.go`): static calls, defers and recursion at any
  depth. A call of a function value may run every function value of that type. A call
  through an interface may run every method of that name of a boxed type. Either may
  also run code that is not loaded. That code may run every function value that
  leaves the program's sight and every exported method of a type that reflection
  reaches from a boxed value.
- *Order inside a statement*: go/ssa evaluates operands from left to right, the
  compiler does not. `string(old) + c.replace()` reads `old` after the call. A read
  in the same statement as a call that may replace it counts as late, unless the
  read is a function call itself.

The answer is for the container. One late read declines all its stores.

| Blocker | Meaning |
|---|---|
| `surviving_reader` | static calls lead to the store |
| `replacement_order_unknown` | it depends on a function value, an interface or code that is not loaded |
| `concurrent_access_possible` | also through interfaces and boxed types now, not only static calls |
| `callers_not_analysed` | the container is in a library and no program that uses it is loaded |
| `analysis_limit_exceeded` | more than 200000 uses to order |

The position is the late use. The evidence of `old_value_dead` also has where the
value was obtained and where it may be replaced.

**Tests.** `testdata/ownership171/order_*` has the four reported programs and ten
found while fixing them. All 14 print something else when rewritten at `f3ecd338c`.
Now they decline, and `TestSlotReuseKeepsValuesReadLate` checks the late use that
the record names. `TestOldValueDead` has pairs that differ only in order or target.

**Eligibility lost, although stock and rewritten output agree:**

- a value of one slot is held while another slot, or a container of the same type,
  gets a store. Slot indexes and instances are not told apart;
- `d := make([]byte, len(old)); copy(d, old); c.slots[i] = d`, which refreshes a slot
  from itself or another one;
- a read and a call that may store in one statement, when the compiler happens to
  read first;
- a slot value is held over any library call, or any call through a function value
  or an interface, in a program where such code could come back to a store;
- the store or a reader is reachable from an exported method of a boxed type, such
  as `String` or `ServeHTTP`, also when nothing runs concurrently;
- an unexported container of a library analysed without a program that uses it.

**Differences against `8c13d337a`** (`TestEnforcement`): slots 0 newly accepted, 5
newly declined (the step 2b defects), 18 unchanged. The other strategies: 0, 0, 133.
So no fixture or bench site that step 2b kept is lost. The fixtures have few of the
shapes above, so this says little about other programs.

**Challenge programs.** 113 small programs, written while trying to break this step,
were built and run with and without the overlay. None changes its output; 13 are
rewritten. They were written by the author of the change and are not independent
evidence. Whether `-slots` stays frozen is for the independent review to say.

**Limits.** The rule relies on the loaded program being all of the program:
functions entered through `//go:linkname` or cgo exports from other packages are not
seen as callers. Cost was not measured again.

## Step 2d: findings of the independent review

An independent review of step 2b (`f3ecd338c`) rejected it. Step 2c had closed some
of the findings. The rest were reproduced at `84450b441` and are closed here.

**What was wrong and what holds now**

| Finding | Rule now | Test |
|---|---|---|
| Methods of generic types that are only called through an interface were never scanned (6 programs) | `flow.Runnable` lists every function that can run without looking for calls: declarations, what a listed body refers to, and the methods of every type that a listed body, signature or declaration mentions. Generic bodies without an instance are scanned too. If a type has no listable methods, or there are more than 100000 types, the store declines with `methods_not_enumerated` | `TestRunnable`, `slot_generic_*`, `slot_test_generic` |
| `g = mk(b).a` counted as an empty container, because a field of another struct type was skipped | A container is empty only if every array of slices in the value is proved to be. A use that is not understood is not empty | `TestHolder`, `slot_result_field` |
| One allocation in several slots declined as `surviving_reader`, because the store counts as a use of the value. No rule said that each run of a store needs its own allocation | `stored_value_not_fresh`: the store can run again before the allocation does. It counts as foreign storage for the whole container | `slot_shared_*` |
| A trace that hit its limit could authorise: the limit counted as a fact about a copy | No proof discharges `analysis_limit_exceeded`, `summary_not_converged` or `methods_not_enumerated`. A trace that stopped early proves nothing by what it lacks | `TestLimitIsNotAboutACopy`, `TestHolderLimit`, `TestFunctionLimitIsAFact` |
| `Decide` did not check the operation | `operation_valid` (design, section 3) | `TestDecideChecksTheOperation` |
| `TestEnforcement` passed with enforcement removed | See below | mutations below |
| `golife slots` said ELIGIBLE where `golife reuse -slots` declines | Both use `AnalyseForRewrite` | `TestSlotReuseCountsTestFiles` |
| Blockers without a position, a blocker without a proof, details never shown | Every blocker has a position: its own, or that of an operand, the operation or the allocation. Details appear in the reports, not in the JSON record | `TestRecordTiesBlockersToProofs`, `TestEnforcement` |
| The growth group held every append of the function | It holds the `x = append(x, ...)` of one variable | `TestGrowthGroupIsOneVariable` |

One more output change was found here: a variable with a second name through
`go:linkname` (`slot_linkname`). Any such directive about a variable or a function
body now blocks slot reuse in the program.

**`TestEnforcement`** fails when a declined allocation is rewritten, when a store of
a program in `testdata/ownership171` other than the control is, when a strategy
rewrites nothing in its control, and when a record has a blocker without a position
or, if authorised, without a proof. The default run has 17 programs and needs about
30 seconds of CPU time. Mutations in a scratch copy:

| Mutation | Result |
|---|---|
| the slot analysis ignores the decision | fails |
| `Decide` authorises everything | fails |
| the backend ignores eligibility | fails |
| every slot store declines | fails |
| `Runnable` leaves out the methods of generic instances | passes: the scan of generic bodies declines these programs as well. `TestRunnable` covers it |

**Differences against `8c13d337a`** (`TestEnforcement`, all programs)

| Strategy | Records | Rewritten | Newly accepted | Newly declined | Authorised, not emitted |
|---|---|---|---|---|---|
| bytes | 686 | 59 | 0 | 0 | 95 |
| growth | 119 | 28 | 0 | 0 | 12 |
| slots | 125 | 19 | 0 | 5 | 9 |
| typed | 384 | 25 | 0 | 0 | 9 |
| regions | 32 | 21 | 0 | 0 | 2 |

The five are the defects of step 2b. The 19 slot rewrites are the 18 that step 2b
kept and `slot_control`, which the baseline does not have. No strategy rewrites an
allocation that its decision declines.

**Eligibility lost, although stock and rewritten output agree**

- an uncalled method of an instantiated generic type returns or keeps a slot, as
  with plain types before;
- a generic function that touches the container is never instantiated;
- a loaded package has a `go:linkname` directive about a variable or about a
  function with a body;
- the container is assigned or copied from a value with another array of slices in
  it that is not provably empty.

None of these occurs in the fixtures or the bench workloads.

**Challenge programs.** 74 new small programs (function reachability 29, emptiness 22,
freshness 10, several packages 12, cgo 1) were built and run with and without the
overlay. One changed its output, the `go:linkname` one, and declines now. They were
written by the author of the change and are not independent evidence.

**Cost.** `golife slots`, CPU time, two runs each on a busy machine: `./cmd/demo` 0.96 s
before and 1.03 s now, `./cmd/golife` 2.5 s and 2.8 s. The difference includes noise.

**Limits.** cgo exports are not seen as callers. A program that calls C converts
through `unsafe.Pointer` and declines for that reason. The disagreement table in
[inventory.md](inventory.md) is the measurement of step A1 and was not taken again
with the shared holder trace.

## Steps 2a, 3 and 5: bytes, growth and regions

A loop allocation is rewritten only if the strategy's own checks **and** `Decide`
accept it. `internal/loopown` asks `Decide` for the loop strategies and adds one
obligation of its own, described below. Each strategy has one place where the
answer is applied:

| Strategy | The decision is taken in | It becomes part of | The backend reads it in |
|---|---|---|---|
| bytes | `reclaim.Plan.authorise` | the plan: strategy, declines, assumptions | `reuse.planEligible` |
| growth | `appendgen.decider.authorise` | the append site's eligible strategies | `reuse.growthPlanEligible` |
| regions | `region.authorise` | the cohort's eligibility | `reuse.cohortOf` |
| typed (step 4) | `reclaim.Plan.authorise` | the plan | `reuse.typedEligibleOne` |

Every command builds its plans through these packages, so `golife reuse` and `alloy
analyse`, `diff`, `build`, `test` and `suggest` decline a site with the same named
blocker. `TestLoopOwnershipReasonIsTheSameEverywhere` checks that.

**Growth** passes the exact appends that grow one variable. The backend declines with
`append_outside_rewrite` when one of them is not among the appends it replaces.

**Regions** ask for every allocation of a cohort. One open member declines the cohort,
and the other members keep a buffer each if their own plans allow it. A single region
is reported as eligible without a decision: no backend acts on it.

**Assumptions.** `Decide` is asked with both trusted assumptions available. The plan
names the ones it needs and is conditional on them, so the default still declines.

### An output change, found and closed

At `8c13d337a`, and up to `84450b441`, `golife reuse` with its **default flags** changed
the output of a program like this one:

```go
func (l *log[T]) run(n int) { // T is string or []byte
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.lines = append(l.lines, T(b)) // copies for string, keeps b for []byte
	}
}
```

There is one source text and one plan for each instantiation. The plan list held only
the instantiations that static calls reach. If `log[[]byte]` runs only through an
interface, it had no plan, and the plan of `log[string]` authorised the shared source.
The same happened when the other instantiation was in a package that was not loaded, or
in a test file.

`every_instantiation_analysed` closes it:

| Blocker | Meaning |
|---|---|
| `instantiation_not_analysed` | the loaded program can run another instantiation: through an interface, reflection, an embedded field or a method value |
| `callers_not_analysed` | the function is in a library and no program that uses it is loaded, or a package of the module that uses it is not (step 4b) |
| `test_files_not_analysed` | a test file uses another instantiation, or the test files do not load |

Functions without type parameters do not have this problem. A method that no static call
reaches has no plan at all and was always declined.

### Tests

`testdata/ownership171` has a positive control per strategy (`*_control`, and
`bytes_same_line` for two makes on one line), built, run and compared with stock, and the
adversarial controls of the design (`TestLoopReuseOwnershipDeclines`). Each names the
reason in the report and the shared fact in the decision record.

### Differences against `8c13d337a`

Source sites over the 361 development fixtures and bench workloads, stack filter off,
each strategy run alone, `decoder_no_retain` accepted for typed:

| Strategy | Newly accepted | Newly declined | Unchanged, rewritten | Unchanged, declined |
|---|---|---|---|---|
| bytes | 0 | 0 | 58 | 110 |
| growth | 0 | 0 | 13 | 5 |
| typed (not enforced at this step) | 0 | 0 | 27 | 206 |
| regions (sites in a slab) | 0 | 0 | 21 | |

The reasons of the declined sites did not change either. This compares what the backend
reports, by position. `TestEnforcement` compares decision records, one for each
instantiation and append, and left out some typed sites until step 4, so its numbers
differ. It also finds 0 gained and 0 lost for these four strategies.

**Challenge programs.** 152 small programs were written while trying to break these
steps. At `8c13d337a` 8 of them change their output, all through the defect above. Now none
does; 53 are rewritten and 99 are declined. They were written by the author of the change
and are not independent evidence.

**Cost.** `golife reuse -growth -typed -regions ./cmd/demo`, CPU time, three runs each on
a machine shared with other work: 1.9 to 2.7 s at `8c13d337a`, 2.2 to 2.5 s here. No
difference can be told from the noise.

### Eligibility lost

- a loop in a generic function when any instantiation is reached only through an
  interface, reflection or a method value, also when every instantiation is right
  (`growth_generic_iface`);
- a loop in a generic function of a library that is analysed without a program that uses
  it, also under `alloy test ./lib`;
- a loop in a generic function whose test files instantiate it with other types.

Looking at the test files costs one more load. It happens only when an otherwise eligible
loop is in a generic function and a loaded package has test files.

## Step 4: typed reuse

A typed allocation is rewritten only if typed reuse's own checks **and** `Decide` accept
it. The decision is taken in `reclaim.Plan.authorise`, as for bytes, and the backend reads
it in `reuse.typedEligibleOne`. The rule about generic instantiations applies too.

### Three output changes at `8c13d337a`, closed

`golife reuse -typed`, without any trust flag, changed the output of these programs. They
are in `testdata/ownership171`.

| Program | What happens | Stock | Rewritten |
|---|---|---|---|
| `typed_self_reference` | a callee does `r.next = r`; the loop keeps `r.next` | `0 1 2` | `0 0 0` |
| `typed_child_parent` | a callee does `r.c.parent = r`; the loop keeps the child under its own name | `0 1 2` | `0 0 0` |
| `typed_generic_iface` | `&r.xs[0]` is kept; `xs` is a slice in the analysed instantiation and an array in the one that only an interface reaches | `1 3` twice | `1 3`, `0 0` |

The first two have one cause. The trace takes a store into memory that it follows for an
access, so neither the trace nor the summary of the callee says that the record is
retained. `iterlife` rejects such a store only in the loop's own function. The full trace
does not see the second program either: the kept child is not a value that it reached from
the record. So enforcing `Decide` alone would not have closed it.

### The rule

The deep trace follows a value loaded from a field as if it were the record. Enforced as
it was, it would decline `typed_reuse/main.go:81`, which keeps a child, and
`r.xs = append(r.xs, x)`. The proof `loaded_value_is_not_the_storage` tells them apart:

1. Walk again and follow a load only if it may read a local variable that holds a
   reference to the storage. A field, an element, a struct or an array is no such variable.
   What this walk reaches are the references to the storage.
2. If one of them is stored anywhere but in a local variable that the walk follows, that
   is a fact, `stored_in_followed_memory`, and no proof discharges it. A store out of
   reach is `store_escape`, as before.
3. A fact is discharged for typed if only the full walk finds it, and the value at its
   instruction is not one of the references or the instruction only moves elements
   (`append(x, ps...)`, `copy`, `clear`).

**Why that is sound.** Without a fact of rule 2 no memory holds a reference to the
storage, except local variables, and a load from those is followed. So a load that was
left out yields a reference to something else. The rewrite never writes to that object: it
assigns every field of the record, or clears the slice, before the next iteration reads
it. Interfaces, map entries, closures, channels and calls without a body are facts of
their own and stay open. So is a struct or an array that the walk meets as a value
(`held_in_aggregate`), because it could hold a reference among others.

| Value | Answer |
|---|---|
| pointer, slice, interface or function loaded from a field; an array or an embedded struct copied by value; the whole record copied | may outlive the iteration |
| address of a field, of an element of an array field, or of an embedded struct; a slice of an array field | is a reference to the storage |
| the record stored in itself, in a child, or in its interface field; a method value | declines, also if nothing is kept |
| elements of a slice of references, one or all at once | may outlive the iteration; the slice may not |

**One loaded value does refer to storage that is reused:** the array of a slice field that
typed reuse keeps between iterations. That is a second operation, `keep-field-array:F`,
with a decision and a record of its own (`ownership.FieldArrays`). It declines if the
program sets the field or takes its address (`field_not_only_read`), copies the whole
record, or keeps the array or a part of it. The backend keeps an array only if this
decision and `retainableFields` both allow it. The record may be reused either way.

So an allocation can have several typed records, told apart by `operation`. In
`typed_kept_field` the record's own decision authorises and that of the array declines
with `store_escape`. The existing test asks for a typed record that declines so, and finds
it there; before this step the record's own decision declined. Nothing is rewritten in
that program, because its decoder is `retained_across_unproven_call`.

The full trace merges the loaded values of all callers of a helper, and a summary that says
a callee returns its argument also says so for a field of it. Both only add facts.

A prototype of this rule, mentioned in an earlier version of this section, had no rule 2.
It said that a store is always a fact of its own. That is wrong for the first two programs
above, and the prototype would have authorised both.

### The baseline list

`decisions.Joiner` gave no answer for a line with two allocations, as in
`&Parent{Child: &Child{}}`. It now goes from the statement to its allocation through the
source. `baseline-rewrites.txt` was made again from the strategies of `8c13d337a`: the tree
of step 1 (`15e2989`), whose `reuse`, `reclaim`, `iterlife`, `effects`, `lifetime`,
`region` and `appendgen` are those of `8c13d337a`, with this `Joiner` and today's fixtures.

```
git archive 15e2989                # then: today's fixtures and bench, and this Joiner
ALLOY_OWNERSHIP_ALL=1 ALLOY_OWNERSHIP_BASELINE=FILE \
  go test ./internal/ownership/compare -run 'TestEnforcement$' -timeout 50m
```

In the 361 programs that the list already had, it gains two rewrites and loses none:

| Added | Allocation |
|---|---|
| `testdata/typed_reuse` typed | `ChildEscapes`, `main.go:81:15` |
| `testdata/native_typed_ok` typed | `process`, `main.go:31:12` |

It also gains the 72 programs of `testdata/ownership171` that did not exist then. Their
rewrites include every defect that was found since, so `TestEnforcement` with all fixtures
reports those as no longer rewritten.

### Differences against `8c13d337a`

Every typed statement that the backend reports in the 433 fixtures and bench workloads,
`decoder_no_retain` accepted, stack filter off. 157 programs have one. The strategies of
`8c13d337a` and of this commit ran on the same sources.

| | Newly accepted | Newly declined | Unchanged, rewritten | Unchanged, declined |
|---|---|---|---|---|
| 361 programs of the first list | 0 | 0 | 27 | 206 |
| `testdata/ownership171` | 0 | 3 | 7 | 36 |

| Newly declined | Why | Output at `8c13d337a` |
|---|---|---|
| `typed_self_reference/main.go:18` | `stored_in_followed_memory` | wrong |
| `typed_child_parent/main.go:21` | `stored_in_followed_memory` | wrong |
| `typed_generic_iface/main.go:17` | `instantiation_not_analysed` | wrong |

The fields whose arrays are kept did not change. No command keeps one today: every
decoder is `retained_across_unproven_call`.

**Challenge programs.** 128 small typed programs, stock against rewritten, `-typed
-trust-decoders`, stack filter off:

| At `8c13d337a` | Here | Programs |
|---|---|---|
| rewritten, output changed | declined | 36 |
| rewritten, same output | rewritten, same output | 36 |
| declined | declined | 56 |

They found two faults in earlier versions of this rule. `append(out, ps...)` and
`copy(out, ps)` declined without need. A struct returned by a callee switched off the
check for rule 2, and the output still changed. Both are closed and have unit tests. The
programs were written by the author of the change and are not independent evidence.

**Eligibility lost.** A generic loop that some instantiation reaches only through an
interface, as in the other strategies. A record that a callee stores in itself or in an
object it points to, also if nothing outlives the iteration.

### What typed reuse still decides on its own

- that no alias reaches the next iteration or is read after it (`iterlife`), and the post
  statement;
- that the loop is not entered again from a call (`retained_across_unproven_call`);
- the type: no lock, no finalizer, a name the hoisted declaration can use, its size;
- the reset, and in `retainableFields` that length, range and element are all that is read
  from a field whose array is kept. This also covers nil-ness and capacity, which the
  shared decision does not look at.

## Step 4b: findings of the second independent review

An independent review of `27bba76` rejected bytes and regions. Its programs were
reproduced at `8c13d337a` and at `23417c5` and are closed here. All of them changed the
output without a trust flag; two needed `-typed`, one `-regions`, the rest no flag at all.

| Cause | Rule now | Tests |
|---|---|---|
| **Instances.** The list of instantiations that can run came from go/ssa's reachable functions. Only root packages have bodies, so an instance that is named only as a type argument (`reflect.TypeFor[log[[]byte]]`), or called only by a dependency's generic code, was missing | Below | `TestEveryInstantiationIsAnalysed`, `bytes_generic_typefor`, `bytes_generic_dependency`, `regions_generic_typefor`, `typed_generic_iface` |
| **Names.** `d := make([]byte, len(d)); copy(d, d)` was taken for a full overwrite, because the two operands are spelled alike. The buffer kept its old bytes. `-slots` uses the same helper | Zeroing is dropped only if both operands are the same variable or constant, or the same path of fields from one, and that is not the new variable. The copy must be the next statement, so nothing can change the operand in between | `TestZeroingIsKeptUnlessTheCopyIsOfTheMeasuredValue`, `bytes_shadowed_length` |
| **Positions.** Plans are joined by file, line and column, and a `//line` directive chooses these | A file with a `//line` or `/*line*/` comment declines for every strategy with `line_directive`. So does a file that a directive in any loaded package names | `bytes_line_directive`, `bytes_line_other_file`, `typed_line_directive` |
| **A second program.** `golife reuse ./cmd/a ./lib` counted as full coverage of the library, and the overlay was then used for `./cmd/b` | Below | `TestLoopReuseCountsOtherPrograms`, `bytes_second_main` |
| **A panic.** `-typed` asked for the size of `[]entry[K]`'s element in a generic function | Declines with `generic_element_size`. The bound on what is kept is computed once for all instances | `typed_generic_element` |

### Which instances can run

A loop in a generic function, or in a method of a generic type, is authorised only if every
instance of it that can run has a plan. The list is the union of three sources:

1. `flow.Runnable`: every declared function, what a listed body names, and the methods of
   every type that a listed body, signature or declaration mentions, type arguments
   included. How a method is called makes no difference.
2. go/ssa's reachable functions, as before.
3. The instantiations that the type checker recorded in the source of the root packages.

Dependencies stay without bodies. They can only run an instance that a root package
mentions: to name another, they must import the package of the generic function. Then the
next rule declines.

- `flow.Runnable` gives up after 100000 types. Then the loop declines.
- A function that was analysed with free type parameters declines.
- Within one load the functions themselves are compared. For the test files, which are a
  second load, a key is: package paths, struct tags, and for local types the real position
  and the definition. The old key was the same for the local type of two instances of one
  generic function, so an instance could count as analysed because of the other.

A generic function in a package other than main needs more:

- a program that uses the package is loaded, with every package in between (as before);
- every package of the module, or of every module of the workspace, that uses it directly or
  not is loaded, whether its own code or only its test files do
  (`load.Program.UnloadedUser`, one `go list` without type checking);
- its package belongs to that module.

### Comparisons of names in `internal/reuse`

Every place that compares spelled names, printed expressions or position strings:

| Place | Compares | Verdict |
|---|---|---|
| `overwritesAll` | was: the text of two expressions | wrong, fixed. It was the only comparison of printed expressions that authorised anything |
| `plansAt`, `cohortOf`, `growthPlanEligible`, `slotPlanFor` | positions as strings | wrong with a line directive, fixed by declining the file |
| `retainableFields`, `fieldUses`, `Keepable`, `litSets` | field names of one struct | sound: names are unique in a struct, and promoted or embedded fields switch keeping off. A blank slice field did not compile; it is not kept now |
| `typeTextHazard`, `declaresAny` | names in a copied type with names declared in the loop | sound: one name in common is enough to decline or to use the hoisted zero value |
| `typedSites`, `slotSites`, the length in `transformFile` | copy source text to another place | sound: the length and the literal stay in their statement, before the new variable is declared; types go through `typeTextHazard` and `hoistableType` |
| `shadowedInEdits`, `fresh`, `constName` | names in generated text with names of the package or file | sound: a match declines or picks another name |
| `continuesOf` | label names | sound: labels are unique in a function, and function literals are skipped |
| `useOK` | `nil` by name, then by object | sound |
| `nonRetaining`, `leafStdlib`, `fmtPrint`, `summary.DecoderTarget` | import path and function name | sound: for the last two of `reuse` the package must also be in GOROOT; an import path of the standard library cannot name another package |
| `isByteSliceIOMethod`, `retainingImplementer` | method name and signature | by design: that is what the io contract is about |
| `simpleExpr` (slots) | `len` by name only | a redeclared `len` is caught later by `shadowedInEdits`. Better by object |
| `slotBetween`, `mayReadContainer` (slots) | the container's text, and any use of its last name | only choose between two reasons for declining |
| `unlistedMakes` | positions | report only |

### Controls that only the shared decision declines

Most adversarial controls also fail a check of the strategy itself, so they did not show
whether the strategy still asks. `bytes_shared_helper` and `regions_shared_helper` are
harmless programs that the strategies accept and the deep trace declines, because it merges
two callers of one helper. Mutations in a scratch copy, `TestLoopReuseOwnershipDeclines`:

| Mutation | Fails |
|---|---|
| bytes does not ask | `bytes_shared_helper`, `bytes_generic_iface`, `bytes_generic_typefor`, and the three regions programs |
| growth does not ask | `growth_generic_iface` |
| typed does not ask | `typed_self_reference`, `typed_child_parent`, `typed_generic_iface` |
| regions does not ask | `regions_shared_helper` only |
| every fact is dropped, only the instance rule is kept | `bytes_shared_helper`, `regions_shared_helper`, `typed_self_reference`, `typed_child_parent` |

For growth no program was found in which a fact of the shared decision alone declines: its
own checks and `appendgen` are stricter at every use that was tried. Only the instance rule
shows that growth asks.

### Challenge programs

111 new programs: 59 about how an instance is reached, 17 about names, 14 about types,
generic records and plain loops, 10 about line directives, 11 about packages, tests and
workspaces. By flag:
65 with the default flags, 35 with `-typed`, 6 with `-regions`, 5 with `-growth`. Each was
built and run with and without the overlay, and its tests where they matter.

| | Output differs | Panics | Same output, rewritten | Nothing rewritten |
|---|---|---|---|---|
| `8c13d337a` | 66 | 2 | 33 | 9 |
| Now | 0 | 0 | 29 | 82 |

One more did not compile when rewritten at `8c13d337a` (the blank field) and is rewritten
correctly now. No other site is gained. They were written by the author of the change and are
not independent evidence.

### Differences against `8c13d337a`

`TestEnforcement` with every program, and the programs of `testdata/ownership171` that the
baseline lists:

| Strategy | Records | Rewritten | Newly accepted | No longer rewritten | Authorised, not emitted |
|---|---|---|---|---|---|
| bytes | 790 | 73 | 0 | 4 | 107 |
| growth | 177 | 31 | 0 | 2 | 17 |
| typed | 451 | 35 | 0 | 3 | 19 |
| regions | 44 | 26 | 0 | 2 | 2 |
| slots | 125 | 19 | 0 | 41 | 9 |

Every site that is no longer rewritten is in a program of `testdata/ownership171` that was
written to decline. No other fixture or bench workload loses one, and this step loses none
that step 4 kept: those programs have no line directives and hardly any generic loops, so
this says little about generic code elsewhere. `golife reuse` with every strategy over
`./cmd/demo`, five internal packages and `./bench/...` rewrites 9 sites before and after.

### Eligibility lost

All of it is in generic code, except the first line:

- any file with a line directive, so the output of `goyacc`, `templ` and similar generators,
  and any file such a directive names;
- a generic loop when the program mentions another instantiation of its type and never calls
  the method statically. An unused method of a type that is only mentioned is enough;
- a generic loop in a library, unless every package of the module that uses it is loaded. In
  practice: load `./...`, not one command. A package that uses it only in its tests counts;
- a generic loop in a library of another module, also a replaced one, even if named on the
  command line;
- typed: `make([]T, n)` in a generic function where the size of T depends on a type parameter,
  which panicked before.

### Limits

- Files that the build tags leave out are not listed: `go run -overlay=... gen.go` with a
  `//go:build ignore` file that instantiates the library's loop is not covered. Neither is a
  build with other tags than the analysis.
- Modules that use this one and are not in its workspace are not seen.
- **Open, not closed here:** `-slots` has the same gap for a second program. A container of a
  library counts as covered by one loaded program that uses it, and another program of the
  module may still hold an old slot value. The holder analysis can ask `UnloadedUser`.

## Slot reuse switched off

Each of five review rounds found programs whose output `-slots` changes. The causes were
different every time: who can reach the container, which code is loaded, the order of
reads, which statement the plan belongs to. `docs/audit/decision.md`, section 6, stops the
flag in that case.

| Command | With `-slots` |
|---|---|
| `golife reuse`; `alloy analyse`, `diff`, `suggest`, `explain`, `build -optimise`, `test -optimise` | The flag is accepted. Every slot store is declined with `strategy_disabled`. A line on stderr says so, and the `slots` field of the JSON report (a note in `suggest` and `explain`). Exit statuses and other strategies do not change |
| `golife reuse -decisions` | The slot records decline with the blocker `strategy_disabled` under `strategy_enabled`. The facts are recorded as before |
| `golife slots` | The analysis is unchanged. Its report says that the rewrite is off |

`ALLOY_UNSAFE_SLOTS=1` turns the rewrite on again. It is for verification only; the reports
then say `UNSAFE`, and the record's flags have the variable. `slotgen.CurrentSwitch` is the one
place that decides, and `slotgen.ForCommand` applies it for both commands. The packages
below them are as before, so their unit tests still exercise the rewrite.

### Causes of the last round

The code stays in the tree, so the causes that were cheap to close are closed. The programs
are in `testdata/ownership171`, `TestSlotReuseRewritesTheAnalysedStore` runs them.

| Program | Cause | Now |
|---|---|---|
| `slot_copy_moves_container`, `_star`, `slot_copy_multi_dst`, `slot_copy_nil_out`, `slot_copy_pkg_level_chain` | a `copy` between the `make` and the store changes which container the store names; the rewrite takes storage from the first one | `slot_may_move`: such a copy may only write to the new value |
| `slot_line_dup` | a `//line` directive gives a store that the analysis never saw the position of an accepted one | `line_directive` for the file, `store_not_analysed` for the other store |
| `slot_line_other_file` (found here) | the same, with the directive in another file | `store_not_analysed`: a store is matched by its place in the source, not by its position as text |
| `slot_unsafe_slice_neighbour` | `unsafe.Slice` from a field next to the container reaches it without an `unsafe.Pointer` conversion | `holder_reaches_reflect_or_unsafe` for all functions of package `unsafe` |

The check that a copy fills the new value compared names, so `d := make([]byte, len(d));
copy(d, d); X[i] = d` kept old bytes, for slots and for bytes. It compares variables since
step 4b (`overwritesAll`, `TestZeroingIsKeptUnlessTheCopyIsOfTheMeasuredValue`).

Five rounds with a new cause each say more than this list does: expect others.

**Eligibility lost**, with the variable set: a `copy` into anything but the new value before
the store; files with a line directive; packages that use a function of package `unsafe`. No
fixture or bench workload loses a rewrite.

### The shared decision

| Finding | Now | Test |
|---|---|---|
| An obligation that the strategy does not pass counted as discharged | `ownership.Owed` lists what each strategy owes. One that is missing, or has neither a proof nor a blocker, is open as `obligation_not_passed`. For growth and regions, `not_loop_carried` is derived from the obligation that answers for it | `TestObligationNotPassedIsOpen` |
| Keeping the array of a field was decided without asking whether the record is reused | open as `record_not_reused` until the record's own decision authorises | `TestFieldArraysNeedTheRecord` |
| `With` took a container from another `Set` | `holder_from_another_analysis`, which no proof discharges; `Decide` refuses facts of another `Set` as well | `TestWithRefusesAnotherSet` |
| `Facts` could be changed from outside | no exported fields; `List` returns a copy | `TestFactsCannotBeChanged` |

`TestEnforcement` now also names nine facts that a record has to leave open, at least one for
bytes, growth, typed and slots. Mutations, default run:

| Mutation | Result |
|---|---|
| `With` drops the facts about the container | fails |
| `Decide` discharges every fact | fails |
| `Decide` authorises everything; the slot analysis ignores the decision; the backend ignores eligibility | each fails |
| the scan of uncalled functions (`BuildDeclared`) is skipped | passes, because the container then has `accessor_not_analysed` and more declines. `TestUncalledFunctionsCount` (`internal/slotgen`) fails |

All programs (`ALLOY_OWNERSHIP_ALL=1`, for slots the test calls the
analysis, which the switch does not concern): 0 newly accepted in every strategy, and no allocation rewritten
that its decision declines. Everything that is no longer rewritten is in
`testdata/ownership171`.

| Strategy | Records | Rewritten | No longer rewritten, against `8c13d337a` |
|---|---|---|---|
| bytes | 776 | 70 | 4 |
| growth | 169 | 31 | 2 |
| typed | 443 | 35 | 3 |
| regions | 39 | 26 | 2 |
| slots | 133 | 19, and 0 by the commands | 41 |

The default runs of `internal/ownership/...` take 52 s of CPU time, `TestEnforcement` about
28 s of it.

The modules in `testdata/ownership171` do not slow down `go vet ./...`: the go tool does not
enter `testdata`. It takes 1.7 s with them and without them.

## Findings of the third independent review

A review of `ce7ecaf` found programs whose output changes with the default flags, at
`8c13d337a` as well. Causes and rules:

| Cause | Rule now | Tests |
|---|---|---|
| **Pointer arithmetic.** An alias went through `unsafe.Pointer` to an integer, and the trace ended at the arithmetic | A tracked reference converted to an integer blocks at the conversion (`reference_to_integer`), and one converted from or to `unsafe.Pointer` as well (`unsafe_conversion`): in the deep trace, the local trace, the callee summaries and the regions. No proof discharges either | `TestConversionsThatLoseAReference`, `TestLostReferencesDecline`, `bytes_`, `growth_`, `typed_` and `regions_pointer_integer`, `bytes_reinterpreted` |
| **Length context.** `make([]byte, 'a'<<k>>k)` became `N := 'a'<<k>>k`, where `'a'` is a rune and overflows | The length is declared with the type it has in `make`: `var N int = ...` unless the expression has type `int` wherever it is written | `bytes_length_type`, `regions_length_type`, `typed_length_type` |
| **File names.** A backslash was taken for a slash on every system, so `a\b.go` and `a/b.go` shared a plan | A backslash separates only on Windows, and in a path that starts with a drive | `TestNormalizeFileKeepsNamesApart`, `TestLoopReuseTellsBackslashNamesApart` |
| **Test files** were looked up with a glob pattern made from the directory name | The directory is listed, by one function for slots and loops (`load.Program.HasTestFiles`) | `TestLoopReuseFindsTestFilesInAnyDirectory` |

Why `unsafe.Pointer` blocks by itself: memory seen as another type can hand a reference out as
a plain number (`bytes_reinterpreted` converts no pointer to an integer), and a slab member can
be aligned otherwise than a fresh buffer, which only `unsafe` can see.

Failures of the whole run that are now one named decline: `-typed` with `new(value)`
(`new_of_value`, `typed_new_value`) and with `clear` before Go 1.21
(`go_version_without_clear`, `typed_no_clear`, `TestTypedReuseWithoutClear`).

### What the trace does with each instruction

Every kind of instruction in go/ssa that can use a tracked value (`flow.Graph.step`).
`TestEveryInstructionKindIsTreated` fails when go/ssa has one that is not in its table, and
an instruction without a case blocks as `unmodelled_use`.

| Instruction | Treatment |
|---|---|
| `ChangeType`, `Extract`, `Field`, `FieldAddr`, `Index`, `IndexAddr`, `Lookup`, `Next`, `Range`, `Slice`, `SliceToArrayPointer`, `TypeAssert` | the result is followed |
| `Phi` | the result is followed, because it may be the reference. It may also be any other edge, so a store through it is judged on all of them (next row) |
| `UnOp` | a load that yields a reference, and a receive, are followed; a load of a number is an access; `!`, `-` and `^` take scalars |
| `Convert` | followed. Also blocks: to an integer (`reference_to_integer`), from or to `unsafe.Pointer` (`unsafe_conversion`) |
| `BinOp` | a comparison or arithmetic yields no reference. String concatenation is followed, because `x + ""` may be `x` |
| `If`, `DebugRef` | nothing: a condition, a note |
| `MakeSlice`, `MakeMap`, `MakeChan` | nothing: a size |
| `Store` | through the reference: an access. Of the reference: internal if every memory that the address can denote is the storage itself, memory reached by loading from it, or a local variable that is followed; otherwise `store_escape` ([rule](#a-store-through-an-address-that-can-mean-several-things)). For a decision, a store into memory reached from the storage is `stored_in_followed_memory` |
| `Call` | into the callee, by trace and by summary. Without a body `unmodelled_callee`, through an interface `dynamic_call`. Builtins: `len`, `cap` and the parts of a complex number read no element; `copy` and `clear` are accesses, or block if the elements hold references; `append` blocks; `print` blocks on a reference; every other one, all of package `unsafe` included, blocks as `unmodelled_builtin` |
| `Go` | `spawned` |
| `Defer` | `deferred_use` |
| `Return` | followed to every caller, `returned` |
| `MakeClosure` | `captured`, and followed into the closure |
| `MakeInterface` | `interface_box`, and followed |
| `Send`, `Select`, `MapUpdate`, `Panic` | block. A string or a number that is sent is a copy |
| `ChangeInterface`, `MultiConvert` | block as `unmodelled_use` |
| `Alloc`, `Jump`, `RunDefers` | have no operands |

The other walks have a default that blocks (`iterlife`, `appendgen`, `slotgen`,
`effects.keepsSlice`), and all but `region` reject every conversion that does not copy.
`region` now treats a conversion from or to `unsafe.Pointer` as an escape. A blocker code that
the summaries do not know counts as retained.

### User paths

`filepath.Glob` on the test-file lookup was the only pattern made from a user path. The go tool
gets the user's own patterns, and otherwise import paths. Modules in directories named
`br[ack]`, `st*r`, `q?`, `sp ace`, `a=b`, `at@v1.2`, `dots...`, `üñ`, `co:lon`, `col:3:4`,
`back\slash`, `{a,b}`, `per%20cent` and `qu'ote"`, with matching file names where the go tool
allows them, were analysed, built with the overlay and tested: the overlay applies, output and
tests are those of stock Go, and a generic loop that only a test instantiates otherwise is
declined. go/packages refuses file names with `#`, `$` or a bracket, and names that start with a dash.

### Own programs

Stock against rewritten, no filter, without flags and with `-growth -typed -regions`:

- 56 whose reference leaves a buffer or a record through `unsafe`, integers, floats, strings,
  maps, channels, closures, iterators, method values, panics, pools or cleanups: 9 change
  their output at `ce7ecaf`, none now;
- 21 about lengths: 3 changed and 6 failed to build at `ce7ecaf`, none now;
- 293 random length expressions in two loops each: none differs. At `ce7ecaf` the program does
  not build;
- the 14 directories above, each with and without the test file.

### Smaller changes

- A slot report without a switch rewrites nothing. The tests about the slot rewrite set it.
- The growth records keep a grouping of their own. It is narrower than the append chain of the
  growth analysis, which also has `k = append(a, ...)`. The rewrite does not replace that
  append, and `TestGrowthGroupIsOneVariable` wants it open in the record.
- `-decisions` still asks again for the loop strategies, because a record answers under the
  assumptions this run accepts. `TestRecordsAgreeWithObeyedDecisions` compares both answers for
  every record of nine fixtures.

### Differences against `8c13d337a`

All fixtures and five bench workloads, all strategies:

```
ALLOY_OWNERSHIP_ALL=1 go test ./internal/ownership/compare -run 'TestEnforcement$' -v -timeout 50m
```

`baseline-rewrites.txt` got the fixtures of `testdata/ownership171` that it did not have,
from `golife reuse` built at `8c13d337a`, one run per strategy, with the compiler's stack
filter off (`-stack-filter=false`). With the default flags some of these sites keep a stack
allocation and are not rewritten, at either revision.

| Strategy | Records | Rewritten | Newly accepted | No longer rewritten | Authorised, not emitted |
|---|---|---|---|---|---|
| bytes | 814 | 81 | 0 | 17 | 108 |
| growth | 183 | 31 | 0 | 2 | 22 |
| typed | 471 | 40 | 0 | 6 | 22 |
| regions | 60 | 34 | 0 | 9 | 2 |
| slots | 133 | 19, and 0 by the commands | 0 | 49 | 14 |

No allocation is rewritten that its decision declines. Everything that is no longer
rewritten is in `testdata/ownership171`; the numbers are higher than in the tables before
because eighteen older programs there are now compared as well. Of these, `ce7ecaf` still
rewrote only what the new `*_pointer_integer`, `bytes_reinterpreted` and `typed_no_clear`
hold: 5 for bytes, 2 for typed, 2 for regions. Not compared: `typed_new_value` and
`typed_generic_element`, for which `8c13d337a` has no result, because it fails there with an
error and a panic.

**Loud failures that are now correct rewrites.** The baseline list counts them as rewritten,
because the old backend did emit them; the program then did not build:

| Site | What it is |
|---|---|
| `bytes_length_type/main.go`, 6 sites, as many with `-regions` | of a program that did not build because of `1.0<<j`, `1e3` and `min(n, 9.0)` |
| `typed_length_type/main.go`, 3 sites | `'a'<<k>>k`, and two of a type defined as `int` |
| `typed_no_clear/main.go:27` | a record that needs no `clear`, next to a slice that does |
| `typed_new_value/main.go:17` | `new(rec)`, next to a `new(rec{...})` for which the whole run failed. Not in the list |

### Eligibility lost

- A buffer or a record that a callee converts to `unsafe.Pointer`, harmless or not, such as
  reading four bytes as a `uint32`. The loop's own function already declined it. The same for a
  record when the conversion is of an array that one of its fields refers to.
- Files compiled as Go 1.20 or older: typed slices and records with a kept field.
- No fixture or bench workload outside `testdata/ownership171` loses a rewrite.

### Cost

`golife reuse`, CPU time of the command with the go tool it runs (least of three) and peak
memory of the largest process, on a shared machine:

| Program | No flag, `8c13d337a` | No flag, now | `-growth -typed -regions`, `8c13d337a` | the same, now |
|---|---|---|---|---|
| `./cmd/demo` | 3.2 s, 321 MiB | 2.9 s, 317 MiB | 3.0 s, 306 MiB | 3.1 s, 316 MiB |
| `./bench/reusebuf` | 4.7 s, 351 MiB | 4.3 s, 357 MiB | 4.8 s, 353 MiB | 4.0 s, 356 MiB |
| `./bench/appendgrow` | 3.5 s, 357 MiB | 3.4 s, 353 MiB | 3.8 s, 357 MiB | 4.1 s, 357 MiB |
| `./bench/typedreuse` | 3.9 s, 381 MiB | 3.7 s, 374 MiB | 4.4 s, 380 MiB | 4.2 s, 380 MiB |

The differences are within the noise of the machine.

## Test files that change what other code calls

`go test` compiles in-package test files into their package. It then compiles every
package that the test binary has, and that depends on this one, against the result. So code
outside the test files can call something else than in the program that was analysed.
Confirmed for `260b5be`: a method in a test file hid a promoted one and kept the buffer,
and a passing test failed on the rewritten source.

### What a test file can change

| Change in the test build | What the analysis does with it |
|---|---|
| A method on a type of the package hides one that the type, or a type that embeds it at any depth in any package, gets by promotion. `x.M()`, `x.M` as a value and `T.M` then mean it | **was missed**; now `test_files_change_callee` |
| The same where `x` has a type parameter as its type, and the type argument embeds the type | the decision missed it, a check of the backend declined; now `test_files_change_callee` |
| The method hides a promoted field, or a promoted method of an embedded interface | declined as `dynamic_call` before; now the selection counts as well |
| A package-level declaration has a predeclared name (`copy`, `append`, `len`). The whole package then means it, and so does what the rewrite adds (`cap`, `make`, `clear`) | **was missed**; now `test_files_change_callee` |
| A method makes a type satisfy an interface, so that a type assertion or switch succeeds or `fmt` calls `String` | declines: a call through an interface is `dynamic_call`, and `fmt` gets the storage as `interface_box` or `unmodelled_callee` |
| A type of the test file goes into an interface or function parameter | declines: `dynamic_call`. `-trust-io-contract` accepts `Read` and `Write` in the decision, but the backend does not rewrite across a dynamic call |
| `UnmarshalJSON` or another decoding method on a type in a record that is decoded (`-trust-decoders`) | the decision missed it, a check of the backend declined; now `test_files_change_callee` |
| `init`, `TestMain` or a test assigns a package variable | declines: a call of a function variable is `dynamic_call`; storage that a variable can hold is `store_escape` |
| A test calls a function with other arguments, from other goroutines or in a callback | the storage is a local variable of the loop's function. What a parameter keeps or calls is unknown to the analysis in any build |
| A test instantiates a generic loop with other type arguments | declines: `test_files_not_analysed` |
| `//go:linkname` in a test file gives access to a variable or function of another package | as assigning the variable or calling the function. It cannot replace a function that has a body: the program does not link |
| The method makes a selection ambiguous, or a declaration collides with one of the package or an import | the test build does not compile, with or without the rewrite |
| A method with an unexported name on a type of another package than the hidden one | changes nothing: the two names differ |
| Declarations of the external test package | change nothing: the package cannot add methods or names to another one. Its test binary matters, because it compiles its imports against the in-package files |
| Fields, underlying types, constants, method bodies, build tags | a test file cannot change them |

### The rule

`internal/loopown/testbuild.go`. Before a loop strategy is authorised, it looks at the
function with the allocation and at every function that this one leads to by static calls and
function values. The decision declines (`same_callees_in_test_build`) if

- a selection in one of them finds its method or field in an embedded field, and a test file
  declares a method of that name on a type that is embedded less deeply. This is Go's rule for
  selections, so methods that hide nothing cost nothing;
- the same holds for a method of a type argument of one of them;
- its package uses a predeclared name that a test file declares, or the rewrite may add one to
  the package of the allocation;
- the proof rests on `decoder_no_retain` and a type in the record gets a decoding method.

The test files are those in the directory of the package that declares the type or the
function, whether that package was named on the command line or only imported. They are parsed,
not type-checked or loaded, and only for packages that a question is about. A file counts
whatever its build constraints say, and one that cannot be parsed declines.

### Tests

`TestLoopReuseCountsCalleesOfTheTestBuild` runs `go test` on nine fixtures, stock and
rewritten: `bytes_test_override`, `_deep` (two levels, an alias, in a callee), `_dep` (the loop
is in `q`, the type and the test file in `p`), `_typearg`, `bytes_test_builtin`,
`growth_test_override`, `typed_test_override`, `typed_test_decoder` and
`regions_test_override`. Before the change seven were rewritten and their tests failed; the
other two were authorised and stopped by the backend. The control `test_files_control` has test
files with methods and functions that hide nothing. All four strategies rewrite it, and output
and tests stay the same. `TestCalleesOfTheTestBuild` has the variants of one declaration.

Fifty-six more programs were run outside the repository, with all strategies and both trust
flags. At `260b5be`, 23 of them failed a passing test after the rewrite. Now none does.

### Eligibility lost

- Of the fixtures only the new ones, and nothing in `bench/reusebuf`, `appendgrow`,
  `typedreuse` and `regioncohort`. Nothing is newly accepted.
- A package with a test file that does not parse, also one that a build constraint leaves out.
- A test file under a build constraint counts, although a test without that tag is not affected.

### Slot tests that compared stock with stock

`internal/audit/research120/hypotheses_test.go` called the slot rewrite without the switch:
`TestARCH008SlotReusePreservesRetainedValue`, `TestOWN004SlotReusePreservesMapKeyTarget` and
`TestSlotReuseDeclinesStoredContainerAddress`. They set `ALLOY_UNSAFE_SLOTS=1` now, and the slot
analysis declines all three programs. `TestAnalysisCost` sets it as well.
`TestLoopReuseSmoke` in `internal/audit/difftest` still passes `-slots` without it, so that flag
does nothing there; the test belongs to #120. The other tests that use `-slots` set the switch
or are about its being off.

### Open

Slot reuse, which is off, analyses the test files of the loaded packages, not those of a
package that is only imported. The rule above is not applied to it.

## A store through an address that can mean several things

At `260b5be`, and at `8c13d337a`, these programs changed their output with the default flags,
and with `-typed` for a record without references:

```go
func (c *cache) put(b []byte, keep bool) {
	cur := b
	dst := &cur
	if keep { dst = &c.last }
	*dst = cur
}
```

The set of values that a trace follows says what **may** be a reference to the storage, or the
address of a variable that holds one. `stepStore` read it as "points only into followed
memory". `dst` is in the set because of `&cur`, so the store counted as internal, in the deep
trace and in the summary of the callee.

### The rule

A store of a reference is internal only if **every** memory that its address can denote is the
storage itself, memory reached by loading from it, or a local variable that the walk follows
(`internal/flow/inside.go`). The question is asked when the walk is complete. A store that the
walk did not take for internal before is not looked at again, so the rule only adds facts.

| Address | Internal if |
|---|---|
| the traced allocation or parameter; `nil` | yes |
| a local variable | it is followed: its address is only loaded from, stored through, captured or merged |
| `Phi` | every edge is; a loop is proved together with itself |
| `FieldAddr`, `IndexAddr`, `Slice`, `SliceToArrayPointer`, `ChangeType`, `Field`, `Index` | the operand is |
| a load from the storage | yes, see below |
| a load from a local variable | everything that the program stores there is, through every alias of its address and in closures |
| a parameter, in the deep trace | the argument is, in every call that passes a followed value. No, if the storage is made in the function or returned to it: then any caller counts |
| a parameter, in a summary | it is the one the summary is about |
| a captured variable | what every closure is bound to is |
| the result of a call, one of several results | every `return` of the callee is, with its parameters standing for the arguments of this call |
| the result of `append` | the first argument is: a new array has no other reference |
| a package variable, a map entry, a received value, a type assertion, an iterator, any other conversion, an unknown callee, recursion deeper than 6 calls, more than 4000 steps | no |

**A load from the storage.** `r.child.parent = r` stores the record in memory that the record
leads to, which other code may hold as well. That is only possible if the storage holds
references, and for such storage every store of a reference other than into a local variable is
the fact `stored_in_followed_memory` (step 4). The summary of a callee still does not call it
retained, so the fact is needed: a decision must not rest on summaries alone.

**Storage without references** cannot hold a reference to itself. There a decision asks for
more: the address of a store must be a followed local variable, or a merge of nothing but such
variables and `nil` (`ownership.Set.strayStores`), or the store is `stored_in_followed_memory`.
This does not use the rule above, so each covers a mistake in the other.

### Every place that reads "followed" or an equivalent

| Place | Reads | Verdict |
|---|---|---|
| `flow.stepStore`: address among the values, its root among the values (`RootOfAddr`), `isTrackedStoreBase` | may as must | **wrong**, fixed by the rule. The three checks now only choose which stores are asked about |
| `flow.stepStore`: `*p = p` | an address, and never as the stored value | asked about too |
| `flow.isVarSlot` | uses of a variable's address | right: a use it does not list makes the variable unfollowed. A merged or captured address is followed itself |
| `flow.stepCall`: `copy`, `clear`, `append` | the kind of the elements | right: with reference elements each blocks, whatever the destination |
| `flow`: `MapUpdate`, `Send`, `Select`, `Panic` | nothing | right: they block |
| `flow.expandReturn`, captures, spawns | the callers | right: they add values and facts, and take none away |
| `flow.ChannelRoot` | one root of a channel | right: it adds receivers. The send blocks in any case |
| `effects.computeOne`, `traceParam` | blockers and accesses of the local trace | wrong through the trace, fixed there. The results that a callee returns may be the argument; as an address they are judged by the callee's returns |
| `effects.keepsSlice` | any store of the slice | right: every store keeps it |
| `iterlife.use` | any store of an alias | right: every one declines. It relied on the summary for callees |
| `appendgen.classify`, `rootOf` | any store of a header; reslices of one value | right: every store escapes. `rootOf` passes no merge |
| `region.funcAnalysis.store` | the points-to set of the address | right for a set with several targets: each gets the value. **Wrong** for an empty one, which means that the target is lost: now an escape |
| `region.freshResults`, `callResult` | what a callee returns | **wrong**: a result that is the argument or a package variable counted as the argument. Now it is both. The result of a call with several results had the type of all of them, and was lost when read back from a variable |
| `ownership.about`, `collect` | both traces | right with the rule; `strayStores` is new |
| `ownership.storedInside`, `keptBy` | the store's address is a followed variable, by name | right: it does not accept a merged address |
| `ownership.loadsContent`, `maybeVariable` | whether an address may be that of a variable | right: may is what it needs, and it follows the load when in doubt |
| `ownership.aboutLoadedValue` | the value of the fact is no reference | right: a merged value is a reference |
| `ownership.selfAppend`, `everyArg` | the operand is among the values | right: they pick the instruction. The fact at every other one stays |
| `ownership.holderTrace` | every use of a container's address | right: a merge is `holder_published`. `empty` and `emptyCell` accept a list of uses |
| `slotgen.classify`, `containerUse` | any store or merge | right: they retain, publish or are unknown |
| `slotgen.orderCheck.cell` | stores that name the variable | **incomplete**: one through a merged or captured address was not ordered. Now such a variable counts as written at any time. Slot reuse is off, and other checks declined the programs that were tried |
| `lifetime.rootOfValue`, `flow.usePosition` | the root of an address | only words and positions of reports |
| `check`, `depclass` | the blockers of the deep trace | get the new facts. For the load rule they have no second check: a release candidate may still be stored in an object that it leads to and other code holds (`r.c = get(); r.c.parent = r`), at the baseline as well. **Open.** No rewrite reads candidates |

### Smaller fixes

- **Local types of generic functions.** `type L struct{ n int }` in a generic function is another
  type in every instance, even if the definitions are alike. The key of a type argument now has
  the type arguments of the function around it, so a test that runs another instance is seen.
  Such a type named in uninstantiated source is no instance.
- **`FieldArrays`** declines every field of a record whose pointer is converted to another type:
  `(*rec2)(r).xs` was not seen as a use of `xs`.
- **`&(r.F[0])`** is `&r.F[0]`: the parentheses hid that an element's address is taken.
- **`Keepable`** has a test: the backend keeps the field arrays that the plan allows and no other.
- **`-max-retain`** above what the length's type can represent (`int32` and `uint32` lengths, `int` on
  a 32-bit target) did not compile. The site declines with `retention_bound_exceeds_length_type`.

### Tests

`TestStoreIsInternalOnlyIfEveryTargetIsFollowed`, `TestStoreThroughAMergedParameter`,
`TestStoreTargetsHaveABudget` (`internal/flow`), `TestStoreThroughAPointerToOneOfSeveral`
(`internal/ownership`), `TestStoreGoesToEveryTarget` (`internal/region`); the fixtures
`bytes_cond_dest`, `growth_cond_dest`, `typed_cond_dest`, `typed_cond_owner` and
`regions_cond_dest`, and the control `bytes_local_pointer`. The growth fixture was not rewritten
before either: the backend has a check of its own for callees. In the regions fixture the member
that is kept had a buffer of its own, not a part of the slab.

### Own programs

Stock against rewritten, stack filter off. They were written by the author of the change and
are not independent evidence.

- 75 callees: conditional destinations, pointers to pointers (in variables, arrays, slices, maps,
  structs, channels, interfaces, closures), callers merged in one helper, out-parameters,
  returned addresses. Each with a byte buffer, a grown buffer, a cohort of two, and a record
  with and without a field for a reference: 375 programs. At `8c13d337a` 19 of the 75 change
  the output of the byte buffers, 19 of the cohorts and 19 of the records without references.
  Now none does. The five controls in which nothing is kept are rewritten as before for the
  buffers, the cohorts and the records. Of the grown buffers one is rewritten, before and now.
- Random callees with pointers to two local variables and to memory that outlives the call,
  60 loops a program:

  | 30 programs, 1800 loops, each for buffers and for records | Loops rewritten | Output changes |
  |---|---|---|
  | `8c13d337a` | 1264 | 27 |
  | now | 1231 | 0 |

  Of the 33 that are no longer rewritten 6 were right: the store that keeps the buffer is on a
  path that does not happen, or there it stores another value.

### Differences against `8c13d337a`

`TestEnforcement` with every program, as in the section on the third review.
`baseline-rewrites.txt` has the six new fixtures.

| Strategy | Records | Rewritten | Newly accepted | No longer rewritten | Authorised, not emitted |
|---|---|---|---|---|---|
| bytes | 844 | 86 | 0 | 27 | 110 |
| growth | 186 | 32 | 0 | 3 | 22 |
| typed | 489 | 41 | 0 | 9 | 22 |
| regions | 64 | 36 | 0 | 11 | 2 |
| slots | 133 | 19, and 0 by the commands | 0 | 49 | 14 |

Everything that is no longer rewritten is in `testdata/ownership171`. This change adds
`bytes_cond_dest` (3), `regions_cond_dest` (1), `typed_cond_dest` (1) and `typed_cond_owner` (1,
declined since step 4). `golife reuse -growth -typed -regions` built before and after it rewrites
the same sites in all other fixtures there.

### Eligibility lost

- A callee that stores the buffer or the record through a pointer that may also lead to memory
  that is not followed, although that path never happens.
- A callee whose pointer leads only to local variables, if the analysis cannot see that: the
  address comes from a map, an interface or a type assertion, or from deep recursion.
- Two helpers' callers are merged as before: a helper that stores through its parameter counts
  for every caller that passes the storage.
- With `-max-retain` of 2 GiB or more, sites whose length is an `int32`, which did not compile.
- No fixture or bench workload outside `testdata/ownership171` loses a rewrite.

## A load through the address of memory that holds the storage

At `f9f4d29`, and at `8c13d337a`, these programs changed their output with the default flags,
with `-typed` and with `-regions`:

```go
func pick(v []byte, i int) *[]byte {
	tmp := v
	var none []byte
	d := &none
	if i < 3 { d = &tmp }
	return d
}
// in the loop, with got declared outside it:
b := make([]byte, n)
if i == 0 { got = *pick(b, i) }
```

An analysis follows two kinds of value: references to the storage, and addresses of memory
that may hold such a reference. Both must be followed, because either one leaving is an escape.
`iterlife` kept them in one set and took every load through a member for a read of the
storage's contents, so `*pick(b, i)` was dropped there, and nothing reached the loop header. The
summary of `pick` said "returns its parameter" and not that the result is an address that leads
to it. The shared facts were right: the trace follows the load. Only the loop order, which each
strategy proves by itself, was wrong. `region` had the same mistake in another form: a result
that is a variable of the callee was no node at all, and the loaded value was "the result of a call".

### The rule

Every followed value has the number of loads through it that may still yield the reference
(`flow.Trace.Loads`, `internal/flow/loads.go`): 0 for a reference to the storage, 1 for the address
of a variable that holds it, 2 for the address of that address.

- A load takes one off, and a value put into memory gives the memory's address one more. An element,
  a field address, a reslice, a capture, an extracted result leave the number as it is. What is loaded
  from the storage itself is below 0, so storing it and loading it again does not bring it above.
- A merge has the largest number of its operands. The number is an upper bound and larger is the
  safe side. From 4 on it means any number, and a load leaves it.
- A store through an address that was followed already counts for every followed value whose
  memory has room for the stored type.
- A summary says, with "result r may be parameter p", how many loads through r may still yield p
  (`returns_address`, left out when 0). The caller adds the argument's own number.
- `iterlife`: a load through a value above 0 is followed as a reference. A load through one at 0 is a
  read of the contents. As a second check, storage without references cannot yield one: if such a load
  gives a value that can carry a reference, that is followed too, with any number of loads.
- `region`: the result of a call that is not an argument but leads to one is a node that holds the
  argument (`holder`). A load from it yields what it holds, the node again, and unknown memory. A
  callee may load from and store into everything that its arguments lead to. A region outlives its
  iteration if a value that leads to a member does.

### Every place that classifies a load

| Place | What it takes a load for | Verdict |
|---|---|---|
| `iterlife.use`, `load` | contents, whatever the address | **wrong**, fixed by the rule. `outlives`, the header merge and the uses after the loop see the loaded value now |
| `iterlife.userCall` | the result is a reference to the storage | **wrong**: may be the address of one. Now it has the number of the summary |
| `iterlife.call`: `append`, `copy` as a source | copies of plain elements | **wrong** for elements that are references: now `alias_stored` |
| `effects.traceParam`, `computeOne` | result is the parameter or not | **incomplete**: now with the number |
| `flow.stepUnOp` | followed if the loaded type can have a pointer, whatever the address | right: it does not tell the two apart, and follows both. It is what kept the shared facts right |
| `flow.step`: `Lookup`, `Next`, `Range`, `Field`, `Index`, `TypeAssert`, receive | the result is followed | right. They leave the number as it is, which is too large at most |
| `flow.step`: results of calls, returns | followed in every caller | right |
| `flow.isTrackedStoreBase`, `isVarSlot` | which stores are asked about; a load keeps a variable followed | right: `inside.go` decides |
| `flow.denotes.only`, `cells`, `stored` | from the storage: memory reached through it; from a variable: what was stored there | right: it tells them apart, by looking up the stores |
| `effects.keepsSlice` | a read of a byte | right: a store and a return of the slice count as keeping it, so no address of a variable that holds it is ever looked at |
| `region.load` | the contents of the node, by type | right for a node. **Wrong** for results of calls, which had none, fixed by `holder` |
| `region.callResult`, `call` | a callee returns, stores into and publishes its arguments, not what they lead to | **wrong**: `load(&v)`, `set(&p, y)` and `at = &v` were not seen. Fixed |
| `region.confine` | a value that refers to a member | **wrong** for one that only leads to a member. Fixed |
| `appendgen.classify` | a load through an element's address | right: that address is made from the slice itself. A callee that returns the argument, or an address that leads to it, is `result_escapes`, and so is every store of the header |
| `ownership.loadsContent`, `maybeVariable` | contents, only if the address cannot be a variable's | right: a result of a call, a parameter, a captured variable and a merge with one of them may be. A field or an element cannot, because a reference stored in one is a fact of its own |
| `ownership.aboutLoadedValue`, `storedInside`, `keptBy` | the set that the walk above gives | right with it |
| `ownership.FieldArrays` | a load of a field gives its array | right: that array is what it asks about, as storage of its own |
| `ownership.strayStores`, `variables` | nothing: an address that was loaded is no variable | right: it declines |
| `ownership.holderTrace` | a slot's value, followed by the deep trace | right. Slot reuse is off |
| `reuse.useOK`, `paramSafe` (growth) | nothing: a header that is assigned, stored, returned or has its address taken declines, in callees as well | right |
| `reuse.fieldUses` (typed) | which arrays of fields may be kept, under the decision about the field | right |
| `lifetime`, `check`, `depclass` | the deep trace | right with `stepUnOp` |
| `model/frontend` | names of channels and locks | not about storage |

### Tests

`TestResultLoads` (`internal/effects`); `TestLoadYieldsTheHeldReference` (`internal/iterlife`): 16
ways to the reference, 6 ways to keep it, for a buffer, a record and a slice of records;
`TestCallsLeadToTheirArguments` (`internal/region`); `TestGrownBufferLoadedThroughAnAddress`
(`internal/appendgen`). The second and ten cases of the third fail before the change, and the
last passed. The first asks for what is new. Fixtures `bytes_held_address`, `typed_held_address`, `regions_held_address`,
`growth_held_address` with 18 loops each, and a control for each of the first three. Before the
change the first three had changed output. The growth fixture was not rewritten before either.

### Sweep

Programs composed of 27 ways to put the reference into memory, 16 ways to pass that on (inline; one,
two and three callees; tuples; generic functions and methods; an interface; an iterator; an
out-parameter), 7 ways to take it back and 16 ways to use or keep it. Stock against rewritten, stack filter
off. "Wrong if reused" is measured: the same loop with one buffer written by hand prints something else.
The generator is by the author of the change, so this is not independent evidence.

| Strategy | Functions | Wrong if reused | Rewritten, before -> now | Of these wrong, before -> now |
|---|---|---|---|---|
| bytes | 2043 | 1449 | 157 -> 84 | 69 -> 0 |
| typed, slices | 2055 | 1404 | 170 -> 92 | 71 -> 0 |
| typed, records | 2056 | 1423 | 163 -> 87 | 69 -> 0 |
| regions (the member that is passed on) | 1596 | 1075 | 132 -> 75 | 57 -> 0 |
| growth | 2203 | 1587 | 0 -> 0 | 0 -> 0 |

The growth line is from a run with another seed: 11105 functions over all strategies, 310 wrong before and
0 now. The run that the regions line is from had 3176 of bytes and slices as well, 108 and 0. The runs share
up to 1296 combinations per strategy: every way in and way on, with three of the uses.
For growth the sweep shows only that the backend declines all of them, not that the analysis is right.

### Differences against `8c13d337a`

`TestEnforcement` with every program. `baseline-rewrites.txt` has the seven new fixtures, from `golife
reuse` built at `8c13d337a`.

| Strategy | Records | Rewritten | Newly accepted | No longer rewritten | Authorised, not emitted |
|---|---|---|---|---|---|
| bytes | 945 | 119 | 0 | 43 | 131 |
| growth | 204 | 32 | 0 | 3 | 22 |
| typed | 513 | 47 | 0 | 17 | 22 |
| regions | 76 | 48 | 0 | 27 | 2 |
| slots | 133 | 19, and 0 by the commands | 0 | 49 | 14 |

Everything that is no longer rewritten is in `testdata/ownership171`. Against the table before this one,
the difference is the new fixtures: 16 for bytes, 8 for typed, 16 for regions.

### Eligibility lost

- A buffer taken back through a returned address and used after a `break`, in the same iteration, or
  compared with the one before. In two sweeps, of 10926 functions, 26 harmless ones are of this kind or
  of the next.
- A child read from a record that a callee loaded through such an address: the summary does not say that
  the callee's load brought the number down, so the child counts as the record.
- No fixture or bench workload outside `testdata/ownership171` loses a rewrite.

## Recursion, types that lead back to themselves, and guards without a test

An independent review of `9aa1aa8` found no output change, and two ways in which the analysis itself
gives up. Six guards could be removed without a failing test.

### Summaries of regions that never settled

`region.AnalyseWith` computed all summaries again in every round, from those of the round before, until
two rounds agreed. In `f(a, b) { f(b, a) }` a round says of `a` what the last one said of `b`. If the two
start with different escapes, they change places for ever. Since `076d6e2` an escape through a variable
is a reason of its own, so many recursive helpers start that way. After one round per function every summary
of the program was discarded: a cohort lost its slab because of a recursion that it never calls. The
baseline does the same to some programs.

Now (`internal/region/summaries.go`):

- Functions are summarised once, after their callees. Only functions that call each other in a cycle are
  summarised together.
- What was seen of them only grows, from nothing. Summaries that a further pass adds nothing to hold for
  a recursion of any depth, as far as the analysis of a single function is right. It was not in every
  case: see "The region analysis by itself".
- What is assumed of them only shrinks, from everything: each parameter may leave, each result may be
  anything. It keeps declined what a recursion hands to itself for ever, as before.
- Every pass but the last of each phase adds a fact or drops an assumption, and the program text gives all of
  them: with P parameters and R results in the cycle there are at most 4R + 2RP + 2P² + 2P facts,
  P + R assumptions, and for each parameter one escape of each of 11 kinds, which can say once that there is
  more of its kind. The text of a report, which grows with every call on the way, is never compared.

The first version of this (`91471d0`) did compare that text, after cutting off everything up to the first
": " of each "callee f: ". The name of an instance has the type arguments in it, and a struct tag may
contain ": ", so the rest was longer after every pass and `golife regions` never ended. The claims "so it
ends" and "there is no round limit" were wrong. `TestEscapesAreNotToldApartByText` has such a tag.
`settle` now has a limit as well, the number of changes that the argument above allows (`mostChanges`). It
is reached only if the argument has another mistake, and then every function of that cycle may do
anything (`TestRecursionThatDoesNotSettleIsUnknown`).

`TestRecursionKeepsEveryFact` has one recursion for each field that `join` adds up, and fails if any is left out.

In 23 generated packages for which `9aa1aa8` settles, eligibility is the same region by region
(before the fixes under "Found on the way").

The other summaries do not have the weakness:

| Summary | Why it ends | What an early end means |
|---|---|---|
| `effects.ComputeAll`, `computeGroup` | 12 rounds | A recursion is never known, and a parameter passed to an unknown function counts as retained. What is said of any other parameter rests on callees that are final (`maxRounds`). Nothing else is given up |
| `flow.Trace.Loads` | numbers only grow and have a bound | nothing: it runs to the end |
| `iterlife` | a value is looked at 9 times at most | nothing |

### Time

`golife regions` on generated packages of 200 functions, wall time on a shared machine, one run each:

| Package | `8c13d337a` | `f9f4d29` | `9aa1aa8` | now |
|---|---|---|---|---|
| no recursion (seed 8001) | 1.2 s | 1.1 s | 1.4 s | 0.9 s |
| recursion that settled (8000) | 1.2 s | 1.2 s | 1.4 s | 0.9 s |
| settled at `f9f4d29` only (8224) | 1.4 s | 1.4 s | over 500 s, stopped | 1.2 s |
| settled nowhere (8032) | 68.6 s | 72.6 s | not measured | 1.2 s |

`compatible` compared every field of one type with every field of the other, which took 18 s for two structs of
7776 fields. It compares their different types now: 0.1 s. With more than 65536 pairs of those it says
that they match.

A second cause of long runs, at the baseline too: in one generated function (seed 60012) 262 nodes nearly all
lead to each other. `store` looked for the loop of its block once for every pair of a holder and a
value, and `confine` walked everything that every operand leads to. `golife reuse` was stopped after ten
minutes and now takes 27 s. The reports of 18 other packages are the same byte for byte.

### Types that lead back to themselves

`typedreset.For` stopped a recursion only at a struct, so `make([]L, n)` with `type L []L`, or a map of
itself, ran out of memory without any flag, at the baseline too. Every named type on the path is cut now.
A type with more than 65536 positions is declined (`too_many_positions`): ten structs with slices of each
other have millions.

Every other function in the module that walks a type was read:

| Walker | Verdict |
|---|---|
| `provenance.tree` | ended at 400 fields, but one such field used them all up. Cut like the above |
| `pkg/ownership.Measure` | endless for `type P *P`, in the type and in the value. Bounded |
| `flow`: `typeHasPointer`, `parameterised`, `typ`; `holderTrace`: `leadsTo`, `exposed`, `holds`; `hoistable`, `typeHolds`, `boxed`, `visitTypes`, `decoder`, `CustomDecoder`, `containsChan`, `holdsReference` | remember what they have seen |
| `CarriesStorage`, `PointerFree`, `hasSlots`, `hasSlice`, `zeroSize`, `pointerShaped`, `sizeKnown`, `region.tracked` | go only into fields and elements of arrays, which cannot lead back |
| `flow.hasPart` (in `MayHold`), `region.parts` (in `compatible`) | the same, and look at each type once |
| `plainData`, `carriesCode` | stop at depth 6 |
| `ownership.TypeKey` | stops at a named type |

`TestLoopReuseOfRecursiveTypes` has slices, maps, arrays, pointers, channels, functions, interfaces, generic
types and local types of generic functions, with every strategy.

### Guards

| Guard | |
|---|---|
| `iterlife.load`, storage without references | redundant as long as the numbers are upper bounds, and said so there. `TestLoadDoubtsANumberThatIsTooSmall` gives it a wrong number |
| `iterlife.call`, `append` and `copy` | needed: a callee may return a slice with the reference in it. `TestMovedElementsMayBeReferences` |
| `flow.MayHold` links | needed: a field that is written has another name when its address is returned. `copied1` in `TestResultLoads` |
| `region.unknownStores` | a net for what the sets may lose; `unsafe.Slice(&kept, 1)[0] = y` is found without it now. `TestEveryPathOutOfAnIteration` has a variable that nothing sets |
| `region.loadedAs` (was `reachAs`) | needed: a callee loads an address that the caller then loads through |
| `region.load`, unknown memory of a holder | needed: a store into what the callee put there |

The last two are cases of `TestCallsLeadToTheirArguments`. Each test fails without its guard.

### Found on the way

All in `region`, all at `9aa1aa8`. For none of them was a rewrite with other output found: the bytes proof
of the member declines, or the shared decision.

- A load through the address of a field or an element, through an array made from a slice, or through a
  type with other tags lost what it yields. So did a parameter in a struct that is copied (`compatible`).
- A callee that stores its argument in memory it got from another call did not say so in its summary.
- `defer f(x)`, where `f` stores in `x` what it allocates, crashed `golife regions`, at the baseline too.
- The order in which a report names two escapes at one place depended on a map.

### The region analysis by itself

`golife regions` reports what the analysis finds, joined with the shared decision. The shared decision declined
the members below, so no output changed, but the region analysis alone took them for confined. A review
named the first two. Going through the ways in and out of a callee by hand found the others
(`TestEveryPathOutOfAnIteration`; each guard was removed once, and a test failed). `golife reuse` at `8c13d337a`
and `91471d0`, run on all these cases, reuses the storage in none that is marked as unsafe.

| Missed | Now |
|---|---|
| A parameter stored into itself: `x := *p; *p = &x` | a store like any other |
| What a callee allocates and stores in a variable was dropped, so the variable led to nothing | `calleeMemory`: one node for all that a call allocates and that more than one way leads to |
| The same allocation behind two arguments, two results, or one of each | the same node; `shared` in the summary |
| A callee stores or returns a reference to storage of others, such as a package variable, itself or in something new | `otherStores`, `otherHeld` |
| A store behind an argument (`p.next.b = v`) | goes to all that the argument leads to and that has room for it |
| What a function stores in a parameter and loads again | a load through a parameter yields it |
| A load from storage that has left before: an unknown function, a closure or a goroutine may have changed it | yields unknown memory as well |
| An allocation that escapes holds a variable | the escape goes on to the variable. At `3dffbc3` it did so only from the allocation that leaves itself, not from one behind it: see "What escapes is one question" |
| An argument of `defer` in a loop | used after the loop |
| The result of a builtin such as `unsafe.Slice`, a pointer made from a number | unknown memory |
| A store by a callee, into a map or by `copy`, through an address that the sets lost | as for a plain store |

In 305 fixtures and bench programs the same 55 regions are eligible as at `91471d0`. In 14 generated packages
1288 stay eligible, 3 aggregates are no longer listed because their cohort is gone, and 8 regions are new, 1 a cohort.

### Own checks

The reviewer's generator, its own seeds not repeated, stack filter off, all three flags. "Wrong if reused" is measured with
the storage reused by hand.

| Seeds | Functions of bytes, typed, regions | Wrong if reused | Sites rewritten, of these from a slab | Output differs |
|---|---|---|---|---|
| 50000 to 50044, `CELL=1` | 3600 each | 1539, 1464, 1631 | 4519, 1185 | 0 |
| 60000 to 60044, `CELL=0` | 3600 each | 764, 130, 779 | 5365, 1296 | 0 |
| 70000 to 70044, `CELL=1` | 3600 each | not measured | 4609, 1264 | 0 |

The first row was run before the change to the cost, the others after it. Seed 60012 did not end before that change.

After "The region analysis by itself", recursive functions only (`RECUR=1`, `CELL=1`):

| Check | Seeds | Functions | Sites reused | Output differs |
|---|---|---|---|---|
| Reuse by hand exactly what the region analysis alone accepts | 20000 to 20025 | 5200 | 533 | 0 |
| `golife reuse -growth -typed -regions` | 21000 to 21025 | 5200 | 2278, 590 from a slab | 0 |

### Differences against `8c13d337a`

`TestEnforcement` with every program gives the same numbers as the table before this one, 0 newly
accepted, and the same list of rewritten sites as `9aa1aa8`. Against `f9f4d29` the list differs only by the fixtures added since.
The sites that come back are in programs whose summaries did not settle; no fixture is one. In the
reviewer's program, `x` and `y` of `cohort` (`main.go:312:12` and `313:12`) share a slab again, as at `f9f4d29`
and the baseline.
### Eligibility lost

- A field whose type is an alias of a type that is declined, such as `type M = sync.Mutex`: `typedreset` did
  not look through aliases.
- A type with too many positions.
- A cohort whose member is kept in one of the ways under "Found on the way". In 15 generated packages no
  cohort that was eligible was lost, and in six of them, rewritten, no site.

## What escapes is one question

A review of `3dffbc3` found no output change, but two faults in `region`, both from the way in which escapes were
passed on.

- A variable behind a second allocation was missed: `t := &T{next: &T{p: &v}}; gT = t; v = y`. An escape stopped at
  an allocation that another one owns, so it never got to `v`. The shared decision declined `y`, so no output
  changed, but the row "An allocation that escapes holds a variable" above claimed more than was true.
- A node kept one escape for every way out. In a function in which most nodes lead to each other every node had
  every way of every other. `golife regions ./internal/region` took 130 s and wrote 161 MB, with 121827 declines for one
  region.

Now everything that an escaped node leads to has escaped, whoever owns it and through whatever reference
(`spread`). For each kind of escape one pass goes once over the references, starting at the nodes that leave
directly, at most twice (see "One holder or several" below). This replaces the rounds of `propagateCells` and the
rules for parameters of their own. A node, and a parameter in a summary, keeps one escape of each kind. The decision
needs the kinds only.

A member that leaves only with its owner does not get an escape of its own, because the region leaves as a
whole with its root. That loses nothing. Take a way from a node that leaves to a member. The last node on it
that owns nothing, or the start, gives an escape to the owner after it. That owner is in the region of the member, or in
another one that then shares the member, and a shared member is declined.

Whether a child has the same holder as its root was decided by comparing texts. It is the identity of the holder
now, and a child that something else holds as well is not taken for the same alias. At `c4af6c9` that was not true
of a holder that is behind another one: see "One holder or several".

Three more changes were needed for the time, none of which changes what is found:

- What is stored in a parameter is collected, and followed once at the end instead of at every store.
- What an argument leads to grows with each new reference instead of being computed again. Two stores by callees
  that link the same nodes link them once.
- The analysis that gave the summary of a function also gives its regions. It ran twice.

A report lists at most 32 borrowed references, aliases, loop-carried uses and replaced slots of a region, and 8
references of a member. `omitted` and `holds_more` count the rest. There is one decline for each kind of escape, so
every kind is still named. The decision is made before the lists are cut.

`golife regions -format json`, wall time on a shared machine and size of the output. Both analyse the source as it is
now, except for the column `3dffbc3`, which has the review's numbers for its own source:

| | `91471d0` | `3dffbc3` | now |
|---|---|---|---|
| `./internal/region` | 1.0 s, 1.7 MB | 130 s, 161 MB | 1.8 s, 2.6 MB |
| `./internal/nativetransform` | 0.8 s, 2.7 MB | 13.5 s | 1.6 s, 4.0 MB |
| `./cmd/...` | 1.1 s, 0.6 MB | | 1.1 s, 0.6 MB |
| `./internal/...` | 3.0 s, 13.5 MB | over 100 s | 4.4 s, 12.8 MB |
| 12 functions that call each other, 8 pointers each | 2.9 s, 3.6 MB | 46 s | 5.0 s, 0.3 MB |

The rest of the difference to `91471d0` is that references behind arguments are followed since `3dffbc3`.

Tests: eight cases in `TestEveryPathOutOfAnIteration`, `TestReportOfADenseFunction`, `TestChildWithAnotherHolder`,
`TestSummaryOfWhatIsBehind`. Six of the eight cases fail at `3dffbc3`, and the second test does not end there.

The reviewer's generators, own seeds. In the first, a quarter of the statements at the top level now build a literal 2 to 4
deep that holds the address of a variable, which is set before or after the literal leaves. "By hand" reuses exactly
what the region analysis alone accepts.

| Generator | Functions | Reused by hand | Rewritten by `golife reuse -growth -typed -regions` | Output differs |
|---|---|---|---|---|
| references between callees and callers, nested literals | 9000 | 2843 | 23486 | 0, 0 |
| aliases of T, *T, **T | 5760 by hand, 5760 by `golife` | 337 | 5342 | 0, 0 |

On 1800 functions of the first generator the region analysis of `3dffbc3` gives one difference by hand.

Against `3dffbc3`: `TestEnforcement` with every program has 0 newly accepted sites, and the eligible cohort members of the 307
fixtures and bench programs are the same 33, or 42 without the shared decision (2 programs load with neither version). In 39 generated packages
no member of an eligible cohort is lost. 48 are gained: in each case a member that leaves is no longer in the cohort. Because of it the
whole cohort had been declined, for 28 of them by the shared decision (`store_escape`) and for 20 by the region analysis itself
(`pointer_members`). Of 3331 members that the region analysis alone accepted in 36
of the packages, one is lost, a case of the first fault.

## One holder or several

A review of `c4af6c9` found reports that were wrong. No output changed, and eligibility stayed declined.

- `spread` went past a node once for each kind of escape. A second holder that led to the same node was not passed
  on, so a child behind it was taken for an alias of its root. `ownership_closure` and `lifetime_safety` became
  `proven` and `child_global` was gone, where `8c13d337a` says `unknown`. Whether that happened depended on the order
  of the variables.
- Also at `8c13d337a`: all results of one callee counted as one holder, and so did all memory that others can reach. With
  `get(0).t = t; get(1).t = c` the child `c` was taken for an alias of `t`.

For each kind a node now has no holder, one, or several. It passes on the first two that get to it. Several stay
several for everything behind the node, through parameters, summaries and cycles. A node changes at most twice, so the
pass is still linear. Only a package variable, a parameter or a captured variable counts as one holder.

Of several holders the first by name stands for all, so the order of the stores does not matter. A summary names
none of several. That can be stricter than `8c13d337a`: with `g1 = t; h1 = t` a child in `h1` is reported as one that
escapes.

One more fault came up in the generated functions reused by hand, and is as old as `8c13d337a`. In
`c := *p; d := &c; return *d` the value of `c` was looked up by the type of `p`, which is another one, and so was lost.
The caller did not know that its argument came back, and put it into a cohort. The shared decision declined it, so no
output of `golife reuse` was wrong. Memory of others now matches every type that can be loaded through it.

`golife regions` at `8c13d337a` and now, over the 307 fixtures and bench programs (2 load with neither) and 20
generated packages, 6319 regions that both report: 87 have a property that is stronger now, none of them in a fixture.

| Regions | Why it is right |
|---|---|
| 66 | the result of a helper such as `ref(x) = &x` was unknown memory; now it is a new variable that holds the argument |
| 8 | seven cohorts and one region are eligible: a member with pointers is not, or no longer, part of them |
| 6 | `shared_member`: the two roots turn out to be in one region, or a member is not one |
| 5 | an argument of a recursion was unknown; now the recursion has a summary |
| 2 | returned and also kept in a package variable or by a parameter: the region lives as long as that holder, and is declined for it |

Against `c4af6c9`, over the same programs and 16 more packages: no member of an eligible cohort is lost, and 11 are gained,
because a member that leaves is no longer in their cohort. `golife regions` takes 1.7 s instead of 1.5 s for
`./internal/region` and 4.3 s instead of 4.0 s for `./internal/...`.

Reused by hand, exactly what the region analysis alone accepts: 3000 functions of the first generator (448 sites) and
2000 of the second (308 sites). Rewritten by `golife reuse -growth -typed -regions`: 3000 functions (1136 sites). No output differs.
`TestEnforcement` with every program: 0 newly accepted.

Tests: `TestChildWithAHiddenHolder` has each case with the stores in both orders,
`TestLoadedThroughAParameterAndAVariable`.

## Seen and assumed

A review of `1826f96` found another wrong `proven`. `put(a1, t); g = c`, where `t` leads to `c` and `put` does
`*q = p`, stored `t` in everything that `a1` leads to then, `c` included. That made a cycle of `c` and `t` that the code
does not have, both were roots, and `child_global` was gone. No output changed, and eligibility stayed declined.

It was the third fault of this sort, so the causes were looked for with a sweep. It makes functions with 2 to 5 allocations and
random stores: direct, through callees, variables, parameters, package variables, channels, closures, results, slices,
maps, loops, recursion. Each runs with six inputs. Afterwards everything outside is followed to the
allocations. A region is wrong if closure is `proven` and something outside gets at a member without the root, or if
its scope or safety says that nothing outside does and something does.

| 10,000 functions | `8c13d337a` | `1826f96` | Now |
|---|---|---|---|
| Functions with a wrong region | 723 | 696 | 0 |
| A child is reached without the root | 306 | 3 | 0 |
| So is a node of a cycle that does not lead to the others | 88 | 409 | 0 |
| Something else that is reachable holds a child | 62 | 1 | 0 |
| Outside, but the scope is the function or the iteration | 599 | 302 | 0 |
| Outside, but only the result should be | 63 | 15 | 0 |
| The holder held the root before (the exception in LIMITATIONS §12.2) | 79 | 47 | 4 |

20,000 other functions give no wrong region either.

| Cause | At `8c13d337a` |
|---|---|
| A store by a callee was one into all that the argument leads to, and of all that the value leads to. Invented cycles made roots of children | no |
| A callee that keeps `p.next` was taken to keep `p`, so the child was an alias of the root | yes |
| The caller did not learn that a callee keeps what it returns, or something behind it | yes |
| A result that the callee also stored in an argument was a second allocation, held by nobody | yes |
| An argument that a new result holds had no holder but the caller | yes |
| Any node of a cycle stood for all, also if a reference on the way is under a condition (not after a nested `if`/`else`, see LIMITATIONS §12.2) or overwritten | yes |
| While others can reach the root, another callee, an unknown function or a goroutine may load a child and keep it | yes |
| If one of several allocations is stored, the child was an alias of the root that is perhaps not stored | yes |

A summary now names two places for each parameter: what it refers to, and what can be loaded through that. A store or an
escape at the first is a fact about the argument. One at the second is assumed of each node that is there. Assumed references
take part in what leaves, is shared, or is carried out of a loop. They have no part in the choice of roots and owners, and
an assumed holder is never the same holder as another. LIMITATIONS §12.2 has what is left.

A struct from behind which a callee lets something leave used to be taken for one that leaves itself. Now it is known to
stay in the iteration. If it has pointers, it is kept out of the cohort as before, since the whole cohort would be declined for it.

Against `8c13d337a` no region of the 307 fixtures and bench programs has a stronger property now, and in 20
generated packages 92 of 6064 have. In 71 the result of a helper such as `ref(x) = &x` was unknown memory. In 17 a
child of a result, which the function never loads, or what an argument leads to, was taken for a member or for
the result. In 4 the summary of a recursion replaced an unknown call. Closure or safety is weaker in most other regions that
leave through a call, for the causes in the table.

Against `1826f96` the eligible cohorts of the fixtures have the same 45 members. In the 20 packages 4 of 658 are gained: each came
back from a callee only as far as the summary did not tell an argument from what is behind it, and reused by hand no
output differs. 4 are no longer listed, and none of them was in a cohort that is reused. By hand, 4000 functions
(633 sites) that the region analysis alone accepts, and by `golife reuse -growth -typed -regions` and `-regions` 4000
(1286 sites): no output differs. `TestEnforcement` with every program: 0 newly accepted. `golife regions ./internal/...` takes
8.0 s instead of 6.1 s.

Tests: `TestOnlyTheRootLetsOthersIn`. 29 of its 43 cases fail at `1826f96`, 23 at `8c13d337a`.

## What step 7 can delete

**Not to be done.** A review showed that the old checks are not redundant: removing them is not
safe. The table is kept as a record of which questions overlap.

Not done here: it comes after integration. The names are of 8c13d337a's checks that repeat
a question `Decide` now answers.

| Code | Can go | Must stay |
|---|---|---|
| `iterlife.go` `userCall`, `violated`, `contract` | the retention verdicts `callee_retains`, `no_summary`, `interface_method`, `dynamic_call`, `contract_violated_in_program` | following an alias that a callee returns |
| `iterlife.go` `use` | `alias_stored`, `returned`, `channel_send`, `panic_value`, `goroutine_argument`, `deferred_use`, `closure_capture`, for bytes only: not examined for typed | `back_edge_alias`, `latch_exit_alias`, `cycle_bypasses_header`, `alias_compared`, `alias_converted`, `recordCopy` |
| `reuse.go` `nonRetaining`, `retainingImplementer`, `isByteSliceIOMethod`, the callee part of `callArgOK` | all of it; only growth calls it | in `checkUses`, `useOK` and `paramSafe`: capacity, nil-ness and reslicing, in the loop and in callees |
| `appendgen/uses.go` `classify` | the reasons that make `result_escapes` | `previous_generation_*` with `before` and `after`, `capacity_observable`, `source_overlaps_destination`, `storage_not_exclusive` |
| `region/derive.go` | the declines that come from `rootEsc` and `childEsc` for cohorts | closure over one root, loop-carried members, `pointer_members`, scope |
| `ownership/decisions` `planned`, `growth`, `regions` | asking `Decide` again; read the decision the strategy obeyed, as slots do | the join with what the backend emits |
| `typed.go` | nothing before step 4 | `retainableFields`, `fieldUses`, `followCall`, `postReadsNothing` |

Two conditions for doing it. The remaining loop-order checks must follow every alias the
shared trace follows: today `iterlife` stops at the uses it rejects, and it does not know
the aliases behind them. And reports will show the shared names instead of the old ones,
so the tests that match `callee_retains` or `alias_stored` change with them.
