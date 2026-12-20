# REPRO-CC-010: unbuffered handshake truncates the model; capacity 1 does not
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-010/cap0 .   # model_check sound=true complete=true violations=0 steps:2; 2 candidates
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-010 .        # same program, make(chan []byte, 1): violations=2 steps:13; 1 candidate
Only the channel capacity differs.
