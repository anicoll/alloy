# Verifier attack programs for the #92 closeout

These are the programs the independent verifiers of PR #125 (NATIVE-OPAQUE-001) wrote to try to defeat the containment. Round 1 ([`../native-opaque-r1.md`](../native-opaque-r1.md)) found five false cleans: n2, n4, n3b, n1b and n9b. Round 2 ([`../native-opaque-r2.md`](../native-opaque-r2.md)) found none. The five round-1 holes are now permanent fixtures under `testdata/native_opaque/`.

The `gen*.py` and `run.sh` scripts are kept exactly as they were run. They point at the verifier's local worktree and scratch paths, so to re-run a case, copy its directory into `testdata/native_opaque/` of a checkout and run `golife run -shadow=native -format=json .` inside it. The directories are under `testdata/` so that `go build ./...` and `go vet ./...` ignore them.
