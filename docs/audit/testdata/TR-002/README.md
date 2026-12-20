# TR-002 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-002`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-002 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED a.go:6:14 in a (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
TRANSFORMED b.go:6:14 in b (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
# t
1_b.go:26:7: alloyReuseMaxRetain redeclared in this block
	0_a.go:26:7: other declaration of alloyReuseMaxRetain
REWRITTEN PROGRAM DOES NOT BUILD
```
