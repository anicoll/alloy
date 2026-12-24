# B172-2: copying the struct that holds the slots does not block reuse

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Also at `c401e17` and `5bbc851` |
| Site | `main.go:6:7`, `d := make([]byte, len(in))` |
| Plan | `golife slots`: `ELIGIBLE main.go:8:9 (cache).put replace`, no blocker |
| Emitted source | [`generated.diff`](generated.diff) |
| Expected (stock Go) | `a` |
| Actual (rewritten) | `b` |

Replay, from the repository root:

```sh
D=docs/research/172/discrepancies/B172-2; go run ./cmd/golife reuse -slots -out /tmp/b172-2 -dir $D . && (cd $D && go run . && go run -overlay /tmp/b172-2/overlay.json .)
```

**Why it is wrong in Go.** `old := *c` copies the array of slice headers. Both copies refer to the same backing arrays, and `old.slots[0]` is read after the second `put` wrote into that storage.

LIMITATIONS.md §14 says a container "copied by value (the copy holds the same headers)" blocks. That holds when the array itself is copied, and for one form of struct copy. It does not hold for these:

| Variation | Case | Result |
|---|---|---|
| `snap := *c` | `slots_snapshot_retain` | output changes |
| `history = append(history, *c)` | `slots_snapappend_retain` | output changes |
| copy into a field of a package variable | `slots_snapglobal_retain` | output changes |
| copy of a struct that contains the container | `slots_snapouter_retain` | output changes |
| `frames <- *f`, the struct sent on a channel | `sx_chanstruct_retain` | output changes |
| `for i, it := range items`, where the element embeds the container | `sx_embeddedrange_retain` | output changes |
| `func (c *store) Snap() store { return *c }` | `slots_snapreturn_retain` | declined, `container_copied` |
| `a := c.slots` | `slots_arraycopy_retain` | declined, `container_copied` |
| `for _, v := range c.slots` | `slots_rangevalue_retain` | declined, `container_copied` |
| method with a value receiver | `slots_valuerecv_retain` | declined, `reader_returns_alias` |
| copy boxed in an interface | `slots_snapiface_retain` | declined, `container_reaches_reflect_or_unsafe` |

**Event evidence.** As for B172-1: `unknown_access` and stored-reference gaps, no `use_after_free`. Only the output comparison catches this.

The builtins `append` and `copy` move the struct without such an expression: [B172-5](../B172-5/README.md).

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
