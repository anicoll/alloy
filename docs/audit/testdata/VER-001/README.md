# VER-001: `model_checked` on an unsafe decision

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5. Run from the repository root.
The program has no `fmt` call, so the model has no unsupported construct and can award `model_checked`.

```sh
go run ./cmd/golife analyse -dir docs/audit/testdata/VER-001 . | grep -E '^(decision|release|verification|model_check)'
```
Observed:
```
verification model_checked: bounded model checker sound and complete within bounds for modelled allocation
decision  candidate, unique transfer
release   after *t2 = 3:byte (write_through) in gen.main @<repo>/docs/audit/testdata/VER-001/main.go:9:3
model_check sound=true complete=true violations=0 unsupported=0 bounds={steps:6 schedules:7 max_goroutines:4 max_steps:2000}
```
The release is proposed after `b[0] = 3` (line 9) but `read(b)` on line 10 reads the buffer.

```sh
go run ./cmd/golife verify -differential -dir docs/audit/testdata/VER-001 .
```
Observed (abridged): `model: []`, `native: [access_after_release]`, two `native use_after_free` lines
(`released at main.go:9; accessed at main.go:10` and `accessed at main.go:5`) and `DIFFERENTIAL VERIFICATION FAILED`.
Only the native layer, run explicitly, contradicts the `model_checked` label. Root cause of the unsafe plan: DIFF-001.
