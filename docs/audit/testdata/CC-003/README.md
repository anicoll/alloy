# CC-003: release point placed before a callee's accesses

    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-003 .
    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-003/sync_variant .
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-003/sync_variant .

Observed (goroutine form, ./): candidate, release after *b (load_ref) in fx.main$1, before use(b) runs in the child. The native verifier cannot validate it (release lies in a different function).
sync_variant/ is the single-goroutine form: analyse says candidate AND verification=model_checked; the native run reports use_after_free at main.go:11, :4 and :5. Deterministic.
