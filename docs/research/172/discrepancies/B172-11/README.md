# B172-11: an old slot value read through an interface is not seen when the slots are a package array

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |

| Case | Reader | Stock Go | Rewritten |
|---|---|---|---|
| `gx_slots_tableiface_retain` | an interface method | `first value 636` | `secondvalue 636` |
| `gx_slots_tablegeneric_retain` | a method called through a type parameter | `first value first value 636` | `first value secondvalue 636` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-11
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** The reader returns the slot value, the caller holds it over the next put and prints it afterwards.

**What is seen from outside.** The slots are a package variable, so the receiver of the reader does not lead to them. Where it does, the site is declined (`gx_slots_ifaceget_retain`, `gx_slots_desk_retain`). In B172-6 the put, not the read, is behind the dynamic call.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
