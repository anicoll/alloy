# RT-001 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `RT-001/typed_record`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/RT-001/typed_record -typed -trust-decoders
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:27:3 in serve (r): buffer reused across iterations; ASSUMES a standard-library decoder writes through its destination during the call and keeps no reference to it (observed behavio
--- original stdout
heap MiB at top of iteration (previous request is finished): 96
handled 1 25165824
heap MiB at top of iteration (previous request is finished): 96
handled 2 25165824
heap MiB at top of iteration (previous request is finished): 32
handled 3 25165824
final heap MiB: 0
exit 0
--- rewritten stdout
heap MiB at top of iteration (previous request is finished): 96
handled 1 25165824
heap MiB at top of iteration (previous request is finished): 120
handled 2 25165824
heap MiB at top of iteration (previous request is finished): 56
handled 3 25165824
final heap MiB: 0
exit 0
RESULT: DIFFERENT
```

### `RT-001/typed_slice`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/RT-001/typed_slice -typed
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:42:3 in serve (items): buffer reused across iterations
--- original stdout
heap MiB at top of iteration (previous batch is finished): 0
batch 33554438
heap MiB at top of iteration (previous batch is finished): 0
batch 33554438
heap MiB at top of iteration (previous batch is finished): 0
batch 33554438
final heap MiB: 0
exit 0
--- rewritten stdout
heap MiB at top of iteration (previous batch is finished): 0
batch 33554438
heap MiB at top of iteration (previous batch is finished): 32
batch 33554438
heap MiB at top of iteration (previous batch is finished): 32
batch 33554438
final heap MiB: 0
exit 0
RESULT: DIFFERENT
```

## Status after the #92 closeout

Open known defect (P2, follow-up #121). The fixture above is now declined (an in-loop `runtime.GC`, and RT-002 for decode loops). The reduced reproducer is `docs/audit/closeout/testdata/RT-001/typed_slice_min`, pinned by `TestKnownDefectRT001TypedSliceRetention` (run it with `ALLOY_KNOWN_DEFECTS=1`; the test asserts the correct behaviour).
