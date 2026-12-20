# CC-006: RWMutex RUnlock treated as a release that a later RLock acquires

    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-006 .

Observed: no violation. Go gives no happens-before from one reader RUnlock to another reader RLock. Timing: 100 ms sleep orders the schedule only.
