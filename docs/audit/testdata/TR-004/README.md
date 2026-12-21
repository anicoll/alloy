# TR-004 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-004`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-004 -typed -typed-escape=false
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:10:3 in localType (l): buffer reused across iterations
# t
0_main.go:8:15: undefined: Loc
0_main.go:16:13: undefined: Loc
REWRITTEN PROGRAM DOES NOT BUILD
```

## Status after the #92 closeout

Contained (#122): `local_type_declared_in_loop`. Regression test: `TestTypedDeclinesLoopLocalType`.
