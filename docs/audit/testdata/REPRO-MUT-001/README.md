Mutant M02 reproduced by hand in a throwaway worktree of 8025452 (not committed):
in `internal/flow/trace.go` add at the top of `func (tr *Trace) addBlocker(b Blocker)`:

    if b.Code == "deferred_use" { return }

Then `go build -o /tmp/golife_m02 ./cmd/golife` and run
`/tmp/golife_m02 analyse -dir docs/audit/testdata/MUT-corpus/defer_fn .` (decision becomes `candidate`, release before the
deferred read) and `/tmp/golife_m02 run -shadow=native -plan=analyser -dir docs/audit/testdata/MUT-corpus/defer_fn .`
(use_after_free). `go test -p 1 ./internal/flow ./internal/effects ./internal/lifetime ./internal/reclaim ./internal/iterlife` all pass with the mutant.
