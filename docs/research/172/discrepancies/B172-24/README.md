# B172-24: storage that a callee returns behind a pointer to its own local is reused

**Severity:** P0, silent change of output. Five of the nine programs need no optional flag. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default), `-typed`, `-regions`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `cx_bytes_retload_retain` | `1552003880` |
| Actual (rewritten) | `1575304000` |
| Emitted source | [`generated.diff`](generated.diff) |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-24
```

**Why it is wrong in Go.** The callee puts its argument in a local and returns the address of that local, through a pointer that it chooses with an `if`. The caller loads the storage back from the pointer and keeps it beyond the round.

| Program | Flag | Where the caller keeps it | Stock | Rewritten |
|---|---|---|---|---|
| `cx_bytes_retload_retain` | | a variable outside the loop | `1552003880` | `1575304000` |
| `cx_bytes_pickglobal_retain` | | a package variable | `1507403880` | `1507404000` |
| `cx_bytes_picktwo_retain` | | the same as the first, through two callees | `1552003880` | `1575304000` |
| `cx_bytes_picktuple_retain` | | the pointer is one of two results | `1552003880` | `1575304000` |
| `cx_bytes_pickinner_retain` | | a variable outside the loop, by way of an inner loop | `711403880` | `711404000` |
| `cx_typed_retload_retain` | `-typed` | a variable outside the loop | `2006005015` | `530600000` |
| `cx_typed_pickgen_retain` | `-typed` | the same, generic callee | `2006005015` | `530600000` |
| `cx_region_retload_retain` | `-regions` | a variable outside the loop | `1059401540` | `1023101410` |
| `cx_region_pickgen_retain` | `-regions` | the same, generic callee | `1059401540` | `1023101410` |

A plain `return &tmp` is declined. So is a caller that keeps the pointer itself (`cx_bytes_retptr_retain`), or a load in another callee (`cx_bytes_pickstore_retain`). For growth nothing is shown: the baseline declines every callee that assigns the buffer, in the safe programs too.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
