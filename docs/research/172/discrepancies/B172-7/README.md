# B172-7: alloy test rewrites a package without looking at the readers in its test files

**Severity:** P0, a test that passes with stock Go fails under `alloy test -optimise -slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`. Contained by `da876fd` (#174), which switches `-slots` off. With `ALLOY_UNSAFE_SLOTS=1` the programs on record are declined there.

| | |
|---|---|
| Strategy and flags | slots; `alloy test -optimise -slots`, and `go test -overlay` with the overlay of `golife reuse -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Site | `main.go:6:7`, `d := make([]byte, len(in))` |
| Plan | `golife slots`: `ELIGIBLE main.go:8:9 (cache).put replace`, 1 reader, no blocker |
| Emitted source | [`generated.diff`](generated.diff) |
| Expected (stock Go) | `ok` |
| Actual (rewritten) | `the old value became "b"`, exit status 1 |

Replay, from the repository root:

```sh
D=docs/research/172/discrepancies/B172-7; (cd $D && go test -count=1 .); go run ./cmd/alloy test -optimise -slots -dir $D -- -count=1 .
```

**Why it is wrong in Go.** The test keeps `old` over the second `put`. Test files are part of the program that `go test` builds, so the storage may not be reused in that program.

**What is seen from outside.** The report lists the same plan with and without the test file. The program itself prints the same before and after, so `alloy build` is right here and is not judged by this case. The failure is loud: a test fails. A test that compares less would pass on wrong data.

| Variation | Case | Result |
|---|---|---|
| test in the package keeps the old value | `sx_testfile_retain` | the test fails |
| test in the package reads the old value through an interface and prints it | `gx_slots_testonly_retain` | the test passes and prints `secondvalue` for `first value` |

The harness runs this case with `go test`, first stock and then rewritten.

B172-10 has the same omission for byte reuse in a generic type.

**Event evidence.** Not collected.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site: eligible, and no reader that stops it. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
