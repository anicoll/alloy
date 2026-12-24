# B172-1: the address of a slot reaches a load the slot analysis does not connect

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Also at `c401e17` and `5bbc851`, so #170 did not introduce it and did not fix it |
| Site | `main.go:8:7`, `d := make([]byte, len(in))` |
| Plan | `golife slots`: `ELIGIBLE main.go:10:9 (cache).put replace`, no blocker |
| Emitted source | [`generated.diff`](generated.diff) |
| Expected (stock Go) | `a` |
| Actual (rewritten) | `b` |

Replay, from the repository root:

```sh
D=docs/research/172/discrepancies/B172-1; go run ./cmd/golife reuse -slots -out /tmp/b172-1 -dir $D . && (cd $D && go run . && go run -overlay /tmp/b172-1/overlay.json .)
```

**Why it is wrong in Go.** `publish` stores `&c.slots[0]` in a package variable. `old := *slot` loads the slice header through that address before the second `put`, and `old` is read after it. The old backing array is still in use when `put` writes into it.

**What is seen from outside.** The analysis counts "0 reader(s)" here: the load through the pointer is not recognised as a read of the slot, and taking the address did not block. Written as `p := &c.slots[0]; old := *p` in one function, the same program is declined (`surviving_reader`).

| Variation | Case | Result |
|---|---|---|
| address in a package variable | `slots_address_retain` | output changes |
| address passed to a callee that returns `*p` | `slots_addrparam_retain` | output changes |
| address in a field of a local struct | `slots_addrfield_retain` | output changes |
| address passed to a generic `swap` that exchanges the slot with a caller variable; the next put writes into the caller's array | `gx_slots_swap_retain` | output changes |
| address in a local variable | `slots_addrlocal_retain` | declined, `surviving_reader` |
| pointer to the whole array | `slots_arrayptr_retain` | declined, `surviving_reader` |
| slice of the array | `slots_arrayslice_retain` | declined, `container_escapes` |

**Event evidence.** `golife run -shadow=native -plan=slots` does not name the use. It reports two `unknown_access` events, which it also reports for a correct program (B172-4), and stored-reference gaps. Only the output comparison catches this.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
