# B172-9: an instance of a generic method that keeps the storage is not taken into account when it is reached indirectly

**Severity:** P0, silent change of output, 10 of the 15 programs without any optional flag. **State:** reproduced, not a hypothesis. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default) and `-regions`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Site | the `make` in a loop of a generic method that converts the buffer with `T(b)`: a copy for `string`, the buffer itself for a byte slice |
| Expected (stock Go), `gx_bytes_iface_retain` | `aaaaaa bbbb ccccc aaaaaa bbbb ccccc`, one word a line |
| Actual (rewritten) | `aaaaaa bbbb ccccc ccccca cccc ccccc` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-9
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** All instances share one source loop. The byte slice instance keeps every buffer and prints them after the loop, so the loop may not reuse one buffer, whatever the string instance does.

**What the programs have in common.** The string instance is called directly. The keeping instance is reached in one of these ways:

| How it is reached | Cases (all `_retain`) |
|---|---|
| interface value | `gx_bytes_iface`, `gx_bytes_appendany`, `gx_bytes_alias`, `gx_bytes_list`, `gx_region_second`, `gx_region_first`, `gx_region_init` |
| promoted from an embedded field, then an interface | `gx_bytes_embedded` |
| method value | `gx_bytes_methodvalue`, `gx_region_alias` |
| method expression | `gx_bytes_methodexpr` |
| reflection | `gx_bytes_reflect`, `gx_region_reflect` |
| interface value in another package, named or not named on the command line | `gx_bytes_otherpkg`, `gx_bytes_unnamedpkg` |

Generic functions, as opposed to methods, are declined in the same positions. The growth and typed partners (`gx_growth_iface_retain`, `gx_typed_reader_retain` and others) are declined too, but nothing shows that this is for the right reason.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected. The output comparison catches all 15.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
