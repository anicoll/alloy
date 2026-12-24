# B172-6: a put behind a dynamic call does not count as a write while an old value is held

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
D=docs/research/172/discrepancies/B172-6; go run ./cmd/golife reuse -slots -out /tmp/b172-6 -dir $D . && (cd $D && go run . && go run -overlay /tmp/b172-6/overlay.json .)
```

**Why it is wrong in Go.** `old` is loaded before the call, and `apply` runs the closure that puts `b`. `old` is read afterwards, so its array is still in use when `put` writes into it.

**What is seen from outside.** The same program is declined as soon as the call to `put` has one static target. The plan counts the reader and still finds no blocker.

| Variation | Case | Result |
|---|---|---|
| method value passed to a helper, `apply(b.Set, ...)` | `sx_methodvalue_retain` | output changes |
| one of two implementations of an interface method puts | `sx_ifacedispatch_retain` | output changes |
| the only implementation of an interface method puts | reduced here only | output changes |
| closure passed to a helper (this program) | reduced here only | output changes |
| `f := c.put; f(...)` in the same function | reduced here only | declined, `surviving_reader` |
| closure called in the same function | reduced here only | declined, `surviving_reader` |
| `c.put(...)` or a static helper | reduced here only | declined, `surviving_reader` |

**Event evidence.** Not collected. The output comparison catches this.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
