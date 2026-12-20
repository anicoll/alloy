# CC-009: instrumentation evaluates the channel operand twice

    (cd docs/audit/testdata/CC-009 && go run .)     # received 7 pick calls 1
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-009 .    # received 7 pick calls 2, Analysis complete

Deterministic.
