# TR-001 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-001/byte_plan_first`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-001/byte_plan_first 
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:16:14 in run (buf): buffer reused across iterations; zeroing elided (fully overwritten by the next copy)
--- original stdout
aa
bb
cc
4
exit 0
--- rewritten stdout
cc
cc
cc
4
exit 0
RESULT: DIFFERENT
```

### `TR-001/typed`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-001/typed -typed -typed-escape=false
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:21:3 in run (r): buffer reused across iterations
--- original stdout
1
2
3
6
exit 0
--- rewritten stdout
0
0
0
6
exit 0
RESULT: DIFFERENT
```

### `TR-001/regions`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-001/regions -regions
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:16:12 in run (a): carved from the per-iteration slab of region t.run[*t.Drop]#cohort@<repo>/docs/audit/testdata/TR-001/regions/m
TRANSFORMED main.go:17:12 in run (b): carved from the per-iteration slab of region t.run[*t.Drop]#cohort@<repo>/docs/audit/testdata/TR-001/regions/m
--- original stdout
a
A
b
B
c
C
12
exit 0
--- rewritten stdout
a
c
c
C
c
C
12
exit 0
RESULT: DIFFERENT
```
