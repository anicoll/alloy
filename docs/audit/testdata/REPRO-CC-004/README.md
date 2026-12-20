# REPRO-CC-004: slot reuse miscompiles a program whose reader runs in wg.Go (deterministic, race-free, no sleeps)
    go run ./cmd/golife slots -dir docs/audit/testdata/REPRO-CC-004 .                         # ELIGIBLE
    go run ./cmd/golife reuse -slots -out /tmp/o4 -dir docs/audit/testdata/REPRO-CC-004 .      # 1 transformed
    (cd docs/audit/testdata/REPRO-CC-004 && go run -race . ; go run -race -overlay /tmp/o4/overlay.json .)
Stock prints `reader sees old!`; the transformed program prints `reader sees new!`. Both are clean under -race: the reader's snapshot is
ordered by channels (have/again), so the stock program is correct and only the reuse rewrite changes the observable output.
`control_go_stmt/` is the same program with `go func(){...}()`; it is BLOCKED / rejected. Expected (fixed): wg.Go (and every callback API) blocks slot reuse.
