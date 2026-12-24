# B172-19: an address computed by a callee outlives the round, and the storage is reused

**Severity:** P0, silent change of output. Four of the eight programs need no optional flag. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default), `-typed`, `-regions`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `ux_bytes_twostep_retain` | `16643291` |
| Actual (rewritten) | `16643300` |
| Emitted source | [`generated.diff`](generated.diff) |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-19
```

**Why it is wrong in Go.** A helper computes `unsafe.Pointer(uintptr(p) + off)`, or the same with a minus, in one expression. That is a documented pattern of package unsafe: the result points into the same allocation and keeps it alive. The result is stored where it outlives the round, so the storage is still in use when the next round clears it.

| Program | Flag | Stock | Rewritten |
|---|---|---|---|
| `ux_bytes_generic_map_retain` | | `16643293` | `16643300` |
| `ux_bytes_genericstring_retain` | | `aaaaa` | `ddddd` |
| `ux_bytes_genericstore_retain` | | `16643097` | `16643100` |
| `ux_bytes_twostep_retain` | | `16643291` | `16643300` |
| `ux_typed_containerof_retain` | `-typed` | `27565615` | `27565000` |
| `ux_typed_calleefield_retain` | `-typed` | `27565006` | `27565000` |
| `ux_typed_calleecarried_retain` | `-typed` | `64501` | `100465` |
| `ux_region_genericview_retain` | `-regions` | `-20613890` | `-20613900` |

The helper is generic in four programs and ordinary in four, so that is not the cause. The same arithmetic in the loop body is declined, and so is a helper that uses `unsafe.Add` or `unsafe.SliceData`. Every growth program of this kind is declined.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
