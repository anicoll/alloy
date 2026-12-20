Needs `reuse`, which rewrites source. From the repo root:

    /tmp/golife reuse -typed -slots -growth -regions -dir docs/audit/testdata/OWN-002/generic_bytes -out /tmp/o .
    (cd docs/audit/testdata/OWN-002/generic_bytes && go run . ; go run -overlay=/tmp/o/overlay.json .)

generic_bytes  original: [[1 0 0 0] [2 0 0 0] [3 0 0 0]]   rewritten: [[3 0 0 0] [3 0 0 0] [3 0 0 0]]
  `golife reclaim -all` shows t.Run[t.Benign] = buffer_reuse and t.Run[t.Retain] = retain_gc (callee_retains) at the same
  position main.go:19:14; the rewriter applies the Benign plan to the shared source line.
generic_typed  original r0 r1 r2; rewritten: three empty lines (typed reset of retained records).
nested_make    no generics: `make([]byte, len(make([]byte, 4)))`; inner make's plan is eligible, outer escapes.
  original [[1 0 0 0] [2 0 0 0] [3 0 0 0]]  rewritten [[3 0 0 0] [3 0 0 0] [3 0 0 0]]
