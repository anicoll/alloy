# REPRO-CC-009: close(f()) evaluates f twice under instrumentation
    (cd docs/audit/testdata/REPRO-CC-009 && go run .)                         # closes 1
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/REPRO-CC-009 .   # closes 2, "Analysis complete"
