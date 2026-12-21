# RT-003 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `RT-003`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/RT-003 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:22:14 in work (buf): buffer reused across iterations
--- original stdout
mallocs per call: 0 bytes per call: 0
exit 0
--- rewritten stdout
mallocs per call: 1.00005 bytes per call: 64
exit 0
RESULT: DIFFERENT
```

## Status after the #92 closeout

Contained (#122). Every reuse pass now runs the compiler's escape filter and declines this site. Regression tests: `TestReuseDoesNotAddHeapAllocationRT003` and `TestGrowthDoesNotAddHeapAllocationRT003`.
