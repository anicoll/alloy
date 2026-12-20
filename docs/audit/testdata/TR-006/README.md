# TR-006 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-006`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-006 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:13:14 in f (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
--- original stdout
586
exit 0
--- rewritten stdout
586
exit 0
RESULT: identical
```
