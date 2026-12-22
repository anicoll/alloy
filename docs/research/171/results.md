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
