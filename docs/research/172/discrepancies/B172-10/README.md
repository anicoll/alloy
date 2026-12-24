# B172-10: code outside the analysed packages keeps the storage of an exported generic type

**Severity:** P0, silent change of output without any optional flag. **State:** reproduced, not a hypothesis. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default) |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |

| Case | Who keeps the buffers | Shown by |
|---|---|---|
| `gx_bytes_libonly_retain` | the program that imports the library; only the library is named to the tool | `golife reuse ./gx_bytes_libonly_retain/lib`, then `go build -overlay` of the importer. For alloy, the source that `alloy analyse` shows is built the same way |
| `gx_bytes_testonly_retain` | an external `_test.go` file, the only user of the `[]byte` instance | `alloy test -optimise`, and `go test -overlay` with the overlay of `golife reuse` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-10
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

Stock Go prints `aaaaaa bbbb ccccc` for the kept buffers, the rewritten program `ccccca cccc ccccc`.

**Why it is wrong in Go.** The type is exported, so any importer may instantiate it with a byte slice. In the test case the test file is part of the program that `go test` builds, and the test still passes: only what it prints is wrong. B172-7 is the same omission for slots.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
