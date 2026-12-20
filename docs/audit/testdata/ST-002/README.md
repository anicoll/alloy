# ST-002 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `ST-002`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/ST-002 -slots
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 1 transformed, 1 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:14:11 in Put (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten)
REJECTED    main.go:34:2 in Put (d): slot analysis declines per-slot reuse: stored_value_aliased
--- original stdout
recovered: true
abcd
logging 1
recovered: true
logging 1
recovered: true
exit 0
--- rewritten stdout
recovered: true
ZZZZ
logging 1
recovered: true
logging 1
recovered: true
exit 0
RESULT: DIFFERENT
```
