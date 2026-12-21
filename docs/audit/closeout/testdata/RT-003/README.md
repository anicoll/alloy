# RT-003: byte-buffer reuse turns a stack allocation into a heap allocation (UNRESOLVED, P2)

Same program as `docs/audit/testdata/RT-003`. Observed at 1f7260d:

    docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/closeout/testdata/RT-003

    TRANSFORMED main.go:22:14 in work (buf): buffer reused across iterations
    original:  mallocs per call: 0 bytes per call: 0
    rewritten: mallocs per call: 1.00002 bytes per call: 64        RESULT: DIFFERENT

Invariant: a transformation that reports a gain must not add heap allocations the stock compiler did not make. Expected: `make([]byte, 64)` is stack allocated, so the site is declined with the existing "the compiler already keeps this allocation off the heap" reason.

Status after the closeout fix: CONTAINED. Regression: `TestReuseDoesNotAddHeapAllocationRT003` (cmd/golife) and `TestStackAllocatedFilterAppliesToEveryPass` (internal/reuse).
