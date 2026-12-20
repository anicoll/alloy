# ST-004 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `ST-004`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/ST-004 -slots
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 2 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:12:11 in Put (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten); zeroing elided (fully overwritten by the next copy)
TRANSFORMED main.go:21:11 in Put (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten); zeroing elided (fully overwritten by the next copy)
REJECTED    main.go:32:2 in Put (d): slot analysis declines per-slot reuse: surviving_reader, unbounded_slot_identity
REJECTED    main.go:41:2 in Put (d): slot analysis declines per-slot reuse: surviving_reader, unbounded_slot_identity
--- original stdout
aaaa 4
aaaa 4
aaaa 4
aaaa 4
exit 0
--- rewritten stdout
bbbb 4
bbbb 4
aaaa 4
aaaa 4
exit 0
RESULT: DIFFERENT
```
