# REPRO-CC-002: second goroutine's early Done discharges the join (own variant)
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-002 .
Expected (fixed): alloc1 `unknown`. Observed: `candidate, unique transfer`, release after Wait; `model_check violations=2 unsupported=1` ignored (CC-011).
