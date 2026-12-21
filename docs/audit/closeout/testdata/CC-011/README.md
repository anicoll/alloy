# CC-011: a model violation is discarded whenever any construct in the model program is unsupported (DEFERRED, B3)

Reference fixture (copy of `docs/audit/testdata/REPRO-CC-003/sync_callee`). At 1f7260d:

    go run ./cmd/golife analyse -dir docs/audit/closeout/testdata/CC-011 .

    verification model_unsupported: independent model checker reported unsupported constructs; not checked
    decision  candidate, unique transfer
    release   after sum(t1) (call_use) ...
    model_check sound=false complete=true violations=1 unsupported=1

The violation is the model's own scope-end release racing the `sum(b)` read; the analyser's release (after the call) is correct, so no wrong decision results. No fixture in the repository now has a real model violation hiding behind `unsupported`: CC-001/002/003 are fixed upstream by #108 and #110, which is why this stays documentation plus B3. See ../../counterexamples.md.
