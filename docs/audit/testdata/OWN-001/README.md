Run from the repo root (pinned revision 8025452), with golife built as `go build -o /tmp/golife ./cmd/golife`:

    /tmp/golife analyse -dir docs/audit/testdata/OWN-001/sync_callee .
    /tmp/golife run -shadow=native -dir docs/audit/testdata/OWN-001/sync_callee .

sync_callee: `f` allocates b, writes b[0], then calls use(b) which reads b[0]. Observed: decision
"candidate, unique transfer", `release after *t2 = 1:byte (write_through) in t.f @main.go:9:3`, i.e. BEFORE the
call use(b). Native shadow reports `use_after_free ... released at main.go:9; accessed at main.go:10` and `...accessed at main.go:5`.
`golife coverage` counts both sites as `candidate`.

goroutine_chain: same defect inside the goroutine terminal. `consume` writes b[1] then calls helper(b).
Observed: `release after *t0 = 3:byte (write_through) in t.consume @main.go:8:3`; native shadow reports
use_after_free accessed at main.go:8, :9, :5 (the helper read).

slice_literal: `read([][]byte{{1},{2},{3}})`. Observed candidate with release after the last literal element store,
before `slice t0[:]` is passed to read(). Native shadow reports "Analysis complete - no violations observed" (the
instrumentation does not track an unbound composite literal), so the verifier is blind here.
