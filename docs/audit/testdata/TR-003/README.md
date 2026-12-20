# TR-003 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-003/local_cap`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-003/local_cap 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:9:14 in f (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
# t
0_main.go:13:35: invalid operation: cannot call cap (variable of type int): int is not a function
REWRITTEN PROGRAM DOES NOT BUILD
```

### `TR-003/pkg_cap`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-003/pkg_cap 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:11:14 in f (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
--- original stdout
597
exit 0
--- rewritten stdout
exit 2
RESULT: DIFFERENT
```
