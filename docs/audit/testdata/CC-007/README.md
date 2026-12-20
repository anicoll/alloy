# CC-007: instrumentation adds real synchronization (tracker mutex)

    (cd docs/audit/testdata/CC-007 && go run -race .)                  # WARNING: DATA RACE
    go run ./cmd/golife run -shadow=native -race -dir docs/audit/testdata/CC-007 .   # no DATA RACE report

Observed on 3 of 3 runs each.
