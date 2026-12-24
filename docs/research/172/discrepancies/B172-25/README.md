# B172-25: a test file that redeclares a predeclared name keeps the storage

**Severity:** P0, a test that passes with stock Go fails after the rewrite. Two of the three programs need no optional flag. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default), `-regions`; `alloy test -optimise`, and `go test -overlay` with the output of `golife reuse` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `cx_tf_string_retain` | the test passes |
| Actual (rewritten) | `got 1507400200, want 1507400194` |
| Emitted source | [`generated.diff`](generated.diff) |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-25
```

**Why it is wrong in Go.** A test file of the package declares `copy`, `append` or `string` at package level. In the test build the loop then uses that declaration, which keeps the buffer instead of copying it.

| Program | Flag | The test file declares | After the rewrite |
|---|---|---|---|
| `cx_tf_copy_retain` | | a function `copy` that keeps its source | `got 153004000, want 153003880` |
| `cx_tf_string_retain` | | `type string []byte`, so the conversion copies nothing | `got 1507400200, want 1507400194` |
| `cx_tf_append_retain` | `-regions` | a function `append` that returns its source | `got 1034501410, want 1034501540` |

B172-21 is the same omission for a promoted method. `cx_tf_false_retain` redeclares `false` and is declined, and so is its safe partner, so it shows nothing.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
