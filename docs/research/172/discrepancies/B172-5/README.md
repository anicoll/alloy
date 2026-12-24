# B172-5: append and copy move the structs that hold the slots, and reuse is not blocked

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Site | `main.go:6:7`, `d := make([]byte, len(in))` |
| Plan | `golife slots`: `ELIGIBLE main.go:8:9 (cache).put replace`, 1 reader, no blocker |
| Emitted source | [`generated.diff`](generated.diff) |
| Expected (stock Go) | `a` |
| Actual (rewritten) | `b` |

Replay, from the repository root:

```sh
D=docs/research/172/discrepancies/B172-5; go run ./cmd/golife reuse -slots -out /tmp/b172-5 -dir $D . && (cd $D && go run . && go run -overlay /tmp/b172-5/overlay.json .)
```

**Why it is wrong in Go.** `append` past the capacity copies each `cache` into a new array. The old and the new element hold the same slice header. The second `put` on the new element writes into the array that `s[0].slots[0]` still shows.

**What is seen from outside.** The source has no expression that copies the struct; the builtin does it. A copy that is written out as an element, such as `old := s[0]`, is declined.

| Variation | Case | Result |
|---|---|---|
| `big := append(small, shard{})` past the capacity | `sx_appendgrow_retain` | output changes |
| builtin `copy(saved, lanes)` over a slice of the struct | `sx_copybuiltin_retain` | output changes |
| `old := s[0]` | reduced here only | declined, `container_copied` |
| `for _, old := range s` | `sx_rangecopy_retain` | declined, `container_copied` |

Related to [B172-2](../B172-2/README.md), where the copy is an expression in the source. A fix for one need not cover the other, so they are listed apart.

**Event evidence.** Not collected. The output comparison catches this.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
