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

**Still open: `-slots` must stay frozen.** Four programs still change their
output, at `8c13d337a` and here. They are not about who can reach the container
but about order: the old value is read after the store that replaced it, and
`slotgen.survives` does not see it. They were reported and, by the rule for new
defects, not fixed in this step.

| Program | What reads the old value late |
|---|---|
| `stored_value_read_later` | the variable that was stored: `c.slots[0] = d; c.put(0, w); use(d)` |
| `interior_pointer` | `p := &c.slots[0][1]; c.put(0, w); use(*p)` |
| `callback_between` | `old := c.slots[0]; f(); use(old)` where `f` puts |
| `iface_callback` | the same through a method that library code calls (`fmt.Println(t{})`) |

For these programs a record says `old_value_dead: discharged` and is wrong.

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
