# REPRO-CC-006: scheduler-independent driver for RWMutex RUnlock -> RLock
    GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-006     # exit 1 while the defect exists
Replays the tracker calls internal/nativetransform emits for RLock/RUnlock/Lock/Unlock (transform.go:1586-1594). W1 MISMATCH; W2/W3 controls.
