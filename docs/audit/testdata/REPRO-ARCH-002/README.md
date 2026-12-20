# REPRO-ARCH-002: model bounds are reported, not enforced
    GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-ARCH-002
Part 1: MaxAlloc=1/MaxChannelDepth=1 vs defaults on a program with 8 allocations and a cap-6 channel: identical verdicts. Part 2: MaxSteps is
cumulative (a 15-step schedule is truncated at MaxSteps=40). Part 3 (new): MaxGoroutines is compared with a counter shared with object ids.
