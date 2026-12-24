# B172-12: a package array of slots that starts with storage owned elsewhere

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |

| Case | Where the first slot value comes from | Stock Go | Rewritten |
|---|---|---|---|
| `gx_slots_tableinit_retain` | a literal that holds another package variable | `first value second` | `secondvalue second` |
| `gx_slots_pkgvar_retain` | a call in the initialiser | `first value second` | `secondvalue second` |
| `gx_slots_tableload_retain` | assignment from a field of a method result | `first value 636` | `secondvalue 636` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-12
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** The first put replaces a slice that somebody else still holds. The rewritten put writes into that slice.

**What is seen from outside.** The same assignments to a slot array in a struct field are declined.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
