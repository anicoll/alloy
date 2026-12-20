# ST-001 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `ST-001`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/ST-001 -slots
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 0 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:8:11 in Put (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten); zeroing elided (fully overwritten by the next copy)
--- original stdout
xy
panic: runtime error: slice bounds out of range [:4] with capacity 2
panic: runtime error: slice bounds out of range [:4] with capacity 2
exit 0
--- rewritten stdout
xy
xycd
xycd
exit 0
RESULT: DIFFERENT
```
