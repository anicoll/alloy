# CC-005: one receive acquires every send so far on the channel

    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-005/buffered .
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-005/unbuffered .
    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-005/control_separate_channels .

Observed: buffered and unbuffered print no violation (only the unrelated plan gaps). The control, where main receives from a channel A never sends on, reports unsynchronized_release for #1.
Timing: the schedule is forced with sleeps (B signals first; both signals precede main's receive). The sleeps create no happens-before in Go. Not scheduler-independent in theory; stable in practice (100 ms / 300 ms margins).
