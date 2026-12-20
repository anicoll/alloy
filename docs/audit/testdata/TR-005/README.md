# TR-005 reproducers

Run from the repository root. Each command builds golife, rewrites the program with `golife reuse`, builds the original and the rewritten program (`go build -overlay`) and diffs their output.

### `TR-005/growth_with_make`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-005/growth_with_make -growth
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 1
golife reuse: main.go: formatting rewritten source: 33:2: expected ';', found row (and 2 more errors)
--- original stdout
1734
exit 0
--- rewritten stdout
1734
exit 0
RESULT: identical
```

### `TR-005/growth_with_slot`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-005/growth_with_slot -growth -slots
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 1 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:12:12 in Fill (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten); zeroing elided (fully overwritten by the next copy)
TRANSFORMED main.go:10:7 in Fill (lineBytes): growth buffer retained across iterations (reset each iteration, dropped above the retention bound)
REJECTED    main.go:12:12 in Fill (d): plan declines: unresolved_backing_storage/alias_stored (an alias is stored into memory that may outlive the iteration)
# t
0_main.go:18:18: undefined: lineBytes
REWRITTEN PROGRAM DOES NOT BUILD
```

### `TR-005/growth_with_slot_shadowed_global`

```
docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/testdata/TR-005/growth_with_slot_shadowed_global -growth -slots
```

Observed at 8025452 (go1.27.5 linux/amd64):

```
golife exit: 0
golife reuse: 2 transformed, 1 rejected (stock garbage collector retained; no memory is freed)
TRANSFORMED main.go:14:12 in Fill (d): slot value reuses the previous entry's storage (bounded, zeroed unless overwritten); zeroing elided (fully overwritten by the next copy)
TRANSFORMED main.go:12:7 in Fill (lineBytes): growth buffer retained across iterations (reset each iteration, dropped above the retention bound)
REJECTED    main.go:14:12 in Fill (d): plan declines: unresolved_backing_storage/alias_stored (an alias is stored into memory that may outlive the iteration)
--- original stdout
458 303 0 366
exit 0
--- rewritten stdout
462 308 8 371
exit 0
RESULT: DIFFERENT
```
