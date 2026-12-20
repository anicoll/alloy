# CC-001: parent-issued Done accepted as the child's completion signal

From the repository root at the pinned revision:

    go run ./cmd/golife analyse -dir docs/audit/testdata/CC-001 .

Observed: alloc1 (the []byte) is decision=candidate, lifetime_safety=proven, release after Wait. The child (reader) never calls Done; the parent does, so Wait returns at once while reader still reads.
model_check shows violations=1 unsupported=1 (the loop in reader is not straight-line), and that violation is discarded (see CC-011).

modelled/ is the same program with a straight-line reader: the independent checker reports model_violation and the site is downgraded to unknown.
Deterministic (static analysis).
