# REPRO-CC-005: scheduler-independent driver for the per-channel clock
    GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-005     # exit 1 while the defect exists
Scripts tracker calls (Load, SyncRelease, SyncAcquire, Release) in a fixed order; the actors are sequenced by an out-of-band Go channel the
tracker never sees. Cases S1 (buffered) and S2 (unbuffered, sender blocked after its pre-stamped release) MISMATCH; S1c/S1d are controls.
