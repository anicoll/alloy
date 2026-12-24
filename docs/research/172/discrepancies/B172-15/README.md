# B172-15: a new buffer that hides its own copy source keeps old bytes

**Severity:** P0, silent change of output. Three of the four programs need no optional flag. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default) and `-regions`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Site | `buf := make([]byte, len(buf))` followed by `copy(buf, buf)` |
| Expected (stock Go), `nx_copy_param_shadow` | `7` |
| Actual (rewritten) | `40` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-15
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** The scope of a variable declared by `:=` begins after the statement. The length is that of the outer slice; the copy reads and writes the new one, so it copies nothing from outside and the buffer must read as zero. The tool says "zeroing elided (fully overwritten by the next copy)".

**Cases.** `nx_copy_self_shadow`, `nx_copy_param_shadow`, `nx_dot_import_shadow` (bytes) and `nx_r_copy_self_shadow` (regions). In each the length and the copy source have one spelling and are two variables. The storage may be reused; only the contents are wrong.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The new buffer reads as 1 and not as 0 from round 1 on, in the storage of the round before.
