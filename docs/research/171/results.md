# Issue #171 A3: results per step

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
