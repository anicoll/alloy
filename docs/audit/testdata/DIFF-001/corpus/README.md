# DIFF-001 corpus

Minimised instances (`cand-*`: `original/` = generated program, `minimised/` = reduced program, `README.md` = seed, poison plan, stock vs poisoned output, analysis) and the full list of generated programs that exhibit DIFF-001.

Each generated program is `difftest.Generate(seed, profile).Render()`; regenerate with `ALLOY_DIFFTEST_DUMP=profile:seed ALLOY_DIFFTEST_DUMP_DIR=dir go test ./internal/audit/difftest -run TestDump`.

Every minimised program has the shape `b := make(...); <direct access>; read(b)` or `pass(b)`, matching `docs/audit/testdata/DIFF-001/main.go`.

## All 91 confirmed seeds (analyser decision proven unsafe by the poison oracle, re-confirmed poisoning only same-function releases)

- ambiguous (8): 10, 23, 100, 112, 152, 160, 180, 217
- concurrent (10): 28, 31, 79, 101, 125, 135, 136, 172, 181, 246
- quiet-ambiguous (3): 10, 23, 100
- quiet-concurrent (3): 28, 31, 79
- quiet-simple (16): 9, 14, 19, 31, 44, 55, 69, 76, 77, 79, 80, 85, 86, 89, 93, 96
- simple (51): 4, 9, 14, 15, 19, 31, 36, 44, 53, 54, 55, 69, 76, 77, 79, 80, 85, 86, 89, 93, 96, 108, 110, 112, 116, 118, 122, 124, 130, 131, 134, 136, 138, 139, 142, 153, 160, 161, 170, 186, 199, 200, 204, 205, 217, 228, 231, 232, 233, 241, 249

## Excluded from the 93 raw mismatches

- concurrent 223: oracle false positive (release in a callee shared with a declined site; mismatch disappears when only same-function releases are poisoned).
- concurrent 96: did not reproduce on re-run (race in the generated program).
