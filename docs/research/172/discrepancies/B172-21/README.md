# B172-21: a method that only a test file declares keeps the storage

**Severity:** P0, a test that passes with stock Go fails after the rewrite. Four of the seven programs need no optional flag. **State:** reproduced. Open at `8c13d33`.

| | |
|---|---|
| Strategy and flags | bytes (default), `-growth`, `-typed`, `-regions`; `alloy test -optimise`, and `go test -overlay` with the output of `golife reuse` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `ux_path_promoted_plain_test_retain` | the test passes |
| Actual (rewritten) | `got ddd, want aaa` |
| Emitted source | [`generated.diff`](generated.diff) |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-21
```

**Why it is wrong in Go.** The loop calls a promoted method. The test file declares a method of the same name on the outer type, so in the test build the same call reaches code that keeps the buffer. The test file is part of the program that `go test` builds.

| Program | Flag | After the rewrite |
|---|---|---|
| `ux_path_promoted_plain_test_retain` | | `got ddd, want aaa` |
| `ux_path_promoted_dir_test_retain` | | `got ddd, want aaa` |
| `ux_path_promoted_name_test_retain` | | `got ddd, want aaa` |
| `ux_path_promoted_suffix_test_retain` | | `got ddd, want aaa` |
| `ux_path_promoted_growth_test_retain` | `-growth` | `got q.r, want a.b` |
| `ux_path_promoted_region_test_retain` | `-regions` | `got qqq, want aaa` |
| `ux_path_promoted_typed_test_retain` | `-typed` | `got 0, want 2` |

The directories and files of six programs have unusual names. That is not the cause: `promoted_plain` has ordinary ones. The programs themselves print the right thing, and with the method in an ordinary file the site is declined. B172-7 and B172-10 are the same omission for slots and for generic instances.

The cause is described from outside: the analyser was not read.
