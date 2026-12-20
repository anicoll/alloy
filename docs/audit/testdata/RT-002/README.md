# RT-002 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `RT-002`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/RT-002 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:21:14 in walk (buf): buffer reused across iterations
--- original stdout
heap MiB at deepest point: 0 0
exit 0
--- rewritten stdout
heap MiB at deepest point: 101 0
exit 0
RESULT: DIFFERENT
```
