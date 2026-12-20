# DIFF-001 (P0): callee reads are not accesses when the release point is chosen

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5. Run from the repository root.

```sh
go run ./cmd/golife analyse -dir docs/audit/testdata/DIFF-001 . | grep -E '^(decision|release)'
```
Observed:
```
decision  candidate, unique transfer
release   after *t2 (load_scalar) in gen.main @<repo>/docs/audit/testdata/DIFF-001/main.go:9:8
```
`main.go:9` is `x := b[0]`. Line 10, `y := read(b)`, reads `b[0]` inside `read` afterwards.

Independent oracle (audit tool, destructive poison of the released store at the proposed release point):
```sh
ALLOY_DIFFTEST_FILE=$PWD/docs/audit/testdata/DIFF-001/main.go go test ./internal/audit/difftest -run TestCheckFile -v
```
Observed: `plan: main.go:9:8 poison b after stmt@line 9` and `MISMATCH=true` (stock output `0 0`, poisoned `0 238`).

Native shadow with the analyser's own plan:
```sh
go run ./cmd/golife run -shadow=native -exec -plan=analyser -dir docs/audit/testdata/DIFF-001 .
```
Observed: `release 1 main.go:9`, then `access_after_release ... main.go:5` and `main.go:10`, and two `use_after_free` violations.

Root cause (reading): `check.terminalFuncs` treats the allocating function as terminal when the value is neither spawned,
captured nor returned (`internal/check/check.go:870-905`), and `releasePoints` takes the last access *in that function only*
(`check.go:1002`, `a.Func == fn`). Accesses the synchronous callee performs (`trace.go:643` enqueues the callee parameter, so they
are in `tr.Accesses` with `Func == read`) are never ordered against the caller's release.
Variants: `docs/audit/testdata/DIFF-001/variants/`.

| Variant | Program shape | Oracle result |
|---|---|---|
| `variants/recursive` | `f(b, i)` recurses and reads `b`; the release is proposed after `b[0] = 3` in `main` | stock `92349`, poisoned `7326592` |
| `variants/funcvalue` | `fn := gen[byte]` (generic instantiation as a function value) reads `b` after the proposed release | stock `96`, poisoned `331` |
