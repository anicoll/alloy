# B172-13: one buffer in several slots

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Case | `gx_slots_broadcast_retain`, `main.go:17:7` |
| Expected (stock Go) | `636 first value` |
| Actual (rewritten) | `636 secondvalue` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-13
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** `Fill` stores one buffer in every slot, in a loop. A later `Put` replaces slot 0 only, and slot 1 still holds the buffer that the rewritten `Put` writes into.

**What is seen from outside.** Two stores of one value written out in a row are declined (`sx_dupslot_retain`), and so is the generic form of this loop (`gx_slots_broadcastgen_retain`).

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
