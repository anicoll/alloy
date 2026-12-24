# B172-14: the tools panic under -typed on a slice of a generic record

**Severity:** loud failure, not a P0: no program is built. Any package loaded together with such a loop fails too. **State:** open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | typed; `golife reuse -typed`, `alloy analyse -typed`, `alloy build -optimise -typed` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Case | `gx_typed_genericrec_safe`, `make([]entry[K], n)` in a loop where `K` is a type parameter |
| Expected | the site is rewritten or declined |
| Actual | `panic: go/types/gcsizes.go:54: assertion failed`, in `internal/reuse.(*analyzer).typedSites`, exit status 2 |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-14
```

The tool panics before it writes any source, so there is no diff.

`gx_typed_genericrec_retain` has a like loop and is declined without a panic.

The harness records the crash as an infrastructure failure without evidence. It keeps the message and the innermost function of the tool from the trace, without addresses, so that the entry on record matches in every run. The program runs alone, because otherwise it ends its whole batch.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. The panic comes before a rewrite, so no program runs and there are no events.
