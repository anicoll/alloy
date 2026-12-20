# VER-002: model checker prunes reachable states (caller frames not hashed)

The three programs differ only in the statements after `b[0] = 3`: `once` calls `touch(b)`, `twice` calls `touch(b)` twice,
`different` calls `touch(b)` then `touch2(b)` (an identical second helper). All three spawn `reader(b, done)` and return from `main`
without joining, so the model must report a surviving alias.

```sh
for v in once twice different; do go run ./cmd/golife analyse -dir docs/audit/testdata/VER-002/$v . | grep '^model_check'; done
```
Observed:
```
model_check sound=false complete=true violations=5 unsupported=0 bounds={steps:9 schedules:10 max_goroutines:4 max_steps:2000}
model_check sound=true complete=true violations=0 unsupported=0 bounds={steps:5 schedules:5 max_goroutines:4 max_steps:2000}
model_check sound=false complete=true violations=5 unsupported=0 bounds={steps:11 schedules:12 max_goroutines:4 max_steps:2000}
```
The second call of the same callee reaches a state whose hash equals the first (`internal/model/machine_ops.go:414-431` hashes
only the top frame), so everything after it is never explored. The per-site status stays `model_violation` only because
`ShadowRun` (a single deterministic schedule) independently reports `release_with_aliases`.
