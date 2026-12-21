# RT-001: typed reuse keeps the previous iteration's object graph reachable (fixed in #121)

Minimal fixture `typed_slice_min/`. Observed at 1f7260d (go1.27.5 linux/amd64). Run from the repository root:

    docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/closeout/testdata/RT-001/typed_slice_min -typed

Expected safe behaviour: the rewritten program's heap while `serve` is idle equals the original's (0 MiB).
Observed: original `0 0 0`, rewritten `32 32 32` MiB (RESULT: DIFFERENT). The hoisted slice keeps the previous batch's `*Blob` referents alive until the next iteration overwrites them. Bounded to one iteration, so P2.

The audit's own `docs/audit/testdata/RT-001/` fixtures no longer reproduce at 1f7260d: both are now REJECTED with `retained_across_unproven_call` because their measurement helper calls `runtime.GC` inside the loop (#109). The `typed_record` form is also declined (json.Unmarshal in the loop, RT-002 fix). `typed_slice_min` keeps the measurement outside the loop; the sleep stands in for the channel handshake that the re-entry proof rejects. A reduced record variant (`&Rec{}` with a pointer child) does not retain: the hoisted record is a stack variable and the compiler's liveness drops it while the goroutine is blocked.

Status: fixed in #121. Regression test: `TestTypedSliceRetentionRT001` (cmd/golife). The fixture now waits for `serve` to block before measuring; the numbers above are from the unfixed revision.
