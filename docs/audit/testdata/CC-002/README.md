# CC-002: a Done on a path that never reads the buffer, from a second goroutine, satisfies the join proof

    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-002 .

Observed: alloc1 is candidate / lifetime_safety=proven with release after Wait. The second spawn (early=true) signals Done at once; the first spawn (reads b) never signals. Wait returns while goroutine 1 still reads b.
Deterministic (static analysis).
