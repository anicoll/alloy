# CC-004: slot reuse eligibility ignores goroutines started by library calls

    go run ./cmd/golife slots -dir docs/audit/testdata/CC-004/wg_go .       # ELIGIBLE (reader runs in wg.Go)
    go run ./cmd/golife slots -dir docs/audit/testdata/CC-004/afterfunc .   # ELIGIBLE (reader runs in time.AfterFunc)
    go run ./cmd/golife slots -dir docs/audit/testdata/CC-004/control_go_stmt . # BLOCKED concurrent_access_possible
    go run ./cmd/golife run -shadow=native -plan slots -dir docs/audit/testdata/CC-004/wg_go .

Static results are deterministic. The native run reports unsynchronized_release (and unknown_access); scheduling-independent because the detector is vector-clock based.
