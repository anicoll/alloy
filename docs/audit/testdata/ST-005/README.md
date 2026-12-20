# ST-005 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `ST-005`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/ST-005 -regions
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:25:12 in cohort (a): carved from the per-iteration slab of region t.cohort#cohort@<repo>/docs/audit/testdata/ST-005/main.go:25:1
TRANSFORMED main.go:26:12 in cohort (b): carved from the per-iteration slab of region t.cohort#cohort@<repo>/docs/audit/testdata/ST-005/main.go:25:1
--- original stdout
0 36
exit 0
--- rewritten stdout
303000 36
exit 0
RESULT: DIFFERENT
```
