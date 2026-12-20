# CC-010: an unbuffered channel stalls the model checker, which still reports sound and complete

    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-010 .
    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-010/without_handshake .

Observed: model_check sound=true complete=true violations=0 bounds steps:2. The CC-001 pattern later in main is never explored, so the unsafe b is not downgraded. Without the handshake (without_handshake/) the same pattern is model_violation. Deterministic.
