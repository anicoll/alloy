# B172-23: a record stored through a pointer to itself or to a longer-lived record is reused

**Severity:** P0, silent change of output. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | `-typed`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `cx_typed_selfphi_retain` | `2701005` |
| Actual (rewritten) | `2700000` |
| Emitted source | [`generated.diff`](generated.diff) |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-23
```

**Why it is wrong in Go.** The callee sets a pointer to the new record or, in one round, to a package-level record, and stores the new record through it. In that round the package-level record holds it after the loop has gone on, so it must stay as it was.

| Program | How the pointer is chosen | Stock | Rewritten |
|---|---|---|---|
| `cx_typed_selfphi_retain` | an `if` in the callee | `2701005` | `2700000` |
| `cx_typed_selfhelper_retain` | a helper that returns one or the other | `2701005` | `2700000` |
| `cx_typed_elemlink_retain` | the same with the first two elements of a new slice | `6802000` | `6800000` |

In B172-16 the record names its holder in one of its own fields. Here no field does. A pointer that is a local variable or the package-level record, and never the new record, is declined.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
