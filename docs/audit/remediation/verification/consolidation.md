# Verification of PR #112 (audit/consolidation, head d969b4d)

Baseline: merge-base equals origin/main 3110ac5 (all of #106 to #111 merged). Worktree removed after review.

## Checks that passed
- findings.md section 1 counts: P0 7 (6 fixed + ST-002 contained), P1 15 (9 fixed, 5 contained, 1 open) match the section 2 headings and Status lines. P2 table has 33 rows and P3 has 20 rows, as stated.
- All 40 Test* names cited in findings, remediation, decision, LIMITATIONS and README exist as `func Test...` in the code (the two grep misses were the words "Tested" and "Tests").
- Every reproducer path cited under docs/audit/testdata and remediation/verification/testdata exists.
- Merged PR numbers and clusters (#106 to #111) match `gh pr list` and main's git log. CI on main: 10 of 10 latest runs success (decision says "last 8", fine).
- Bench site counts on main with `-growth -typed -regions -trust-io-contract -trust-decoders`: reusebuf 1, appendgrow 3, typedreuse 1, compress 0, httpreq 0, bytepipeline 0. All match remediation.md and decision.md.
- decision.md: records Proceed with restrictions, and explains why not Proceed, Refactor or Reconsider (the four section 19 outcomes). It documents disabled capabilities and unresolved assumptions as section 19 asks. The section 17 table has 39 rows, one per issue criterion (10 / 9 / 6 / 6 / 8), with matching names. Numbers (7 P0, 15 P1, 9/5/1, 6 to 1, 1 to 0) agree with findings.md and remediation.md.
- LIMITATIONS/README claims verified in code: model_scope_end_only (internal/lifetime/modelcheck.go), spawn_in_sync_callee and call_use (internal/flow/trace.go), container_holds_foreign_storage and container_reaches_reflect_or_unsafe (internal/slotgen/model.go), retained_across_unproven_call and the GOROOT stdlib check (internal/reuse/reuse.go), reflect-import run-level gap (internal/nativetransform), report_missing (cmd/golife/native_report.go), decoder_no_retain, `effects/3`, `-typed-escape` default true, `-engine` plan/legacy/compare, `-cache=default`. Legacy engine rejects GoStmt/DeferStmt in reuse.go. Every README command exists in cmd/golife and every package-table directory exists.
- Relative markdown links in docs/audit/{README,findings,remediation,decision}.md, README.md and LIMITATIONS.md all resolve. The one "broken" hit is a literal `](...)` inside a code span at remediation.md:157, not a link.
- No ELF binaries and no added file over 200 KB. Only docs, bench notes, and testdata Go/go.mod files changed outside docs. The 3 commits and the PR body contain no Co-Authored-By, Claude-Session or "Generated with" lines.
- Round verdicts in remediation.md match the verification reports: #107 r1 NOT VALID, r2 VALID; #108 r1 NOT VALID, r2 VALID; #106 r2 and r3 NOT VALID, r4 VALID (see note 2); #109 r2 and r4 NOT VALID, r5 VALID.

## Inaccuracies (none blocking)
1. docs/audit/decision.md section 7, row "To Proceed": lists "#106 and #109 merged on VALID verdicts" as a condition still to be met. Both are merged. Stale wording. Severity: minor (it does not weaken any safety claim; the other conditions still gate Proceed).
2. docs/audit/remediation.md section 5, "Round 4, VALID" for #106: the r4 report (native-verifier-r4.md) verified the unpushed commit f96cd57 as VALID and found the PR head 53e6536 NOT FIXED for dot-import and MethodByName. The table and text do not say the r4 VALID applies to a commit pushed later. Main's code does contain the run-level `program imports reflect` gap, so the final state is right. Severity: minor (provenance of the verdict; I did not re-run attacks on the merged head).
3. LIMITATIONS.md section 15, "Native shadow instrumentation covers pointer-free typed storage only; typed slices have a native gap (bench/RESULTS-typed.md)". RESULTS-typed.md line 124 says typed records are observed natively through the reclaim plan, and only typed slices are outside it. The LIMITATIONS wording is narrower than the source. Direction is conservative. Severity: minor.
4. findings.md section 1 table lists "CC-001/002" as one P1 entry. FM-001 and FM-002 are listed separately in the same cell but share one heading. The count of 9 is only reached by treating CC-001/002 as one and FM-001 and FM-002 as two, while section 2 has 15 headings, with FM-001 and FM-002 under one heading. It sums to 15 either way by headings, but the cell is ambiguous. Severity: minor.
5. findings.md N-1 is counted "Fixed" in the P1 table while its own entry says reflect channel operations are only "Contained" by a blanket gap, and over-restricts. The entry states this, so the table understates but does not mislead. Severity: minor.

Not independently re-verified: performance numbers (0.934, 0.886, 1.109, and so on) and the mutation, difftest and formal-differential figures, which were taken from the reports.

MERGE VERDICT: VALID
