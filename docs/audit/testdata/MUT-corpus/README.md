# Hand-written probe programs for mutation survivors

22 small programs (one construct each) used to probe survivors of `docs/audit/scripts/mutate.py`.
Run one against a mutated `golife` with:

    ALLOY_DIFFTEST_FILE=$PWD/docs/audit/testdata/MUT-corpus/defer_fn/main.go GOLIFE_BIN=<mutant golife> \
      go test ./internal/audit/difftest -run TestCheckFile -v

Observed (poison oracle): baseline mismatches only on `callee_read_after` (DIFF-001). Mutant M02 additionally mismatches on `defer_fn`
(output `3` stock vs `238` poisoned): MUT-001. Mutants M07, M11, M12, M13, M16, M17, M21, M22 showed no additional mismatch on the
programs they were tried against (see mutation-testing.md section 4.2).
