# REPRO-CC-003: callee accesses after the last direct access (own variant; same root cause as OWN-001)
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-003 .              # goroutine form
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-003/sync_callee .  # single goroutine: `b[0]=1; sum(b)`
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/REPRO-CC-003/sync_callee .   # access_after_release at the callee's reads
Expected (fixed): `unknown`, or a release after the call. Observed: candidate; release after `*b (load_ref)` / `write_through`, before `sum` runs.
