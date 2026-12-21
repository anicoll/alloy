Independent review (round 1): PR #127, head 11045bb on main 9d1bf2e. Docs only. NOT VALID until the stale text below is fixed.

Verified OK
- All 38 test names cited in the changed text exist (grep of `func Name(`).
- Strings and JSON fields match the source: `local_type_declared_in_loop` (internal/reuse/typed.go:621), `cgo_package_overlay_unsupported` (reuse.go:589), `channel crosses uninstrumented boundary at file:line (ctx)` (cmd/golife/native_opaque.go:87), `assurance`, `authorises_reclamation` (internal/lifetime/assurance.go:47-50), `no_sites` (assurance.go:166), `violations_discarded`, `scope: single_observed_execution` (report_labels.go:50), `automatically_optimised_with_assumptions` (internal/coverage/pipeline.go:175), `proven_safe` (internal/depclass/depclass.go:72). `ALLOY_KNOWN_DEFECTS` is read in the test. CI uses `-timeout 20m` and `timeout-minutes: 25` (.github/workflows/ci.yml:16,25).
- Spot-runs with golife at the PR head, all matching the docs: native c1_iface and n2_range_into_any are incomplete with the named gap; the p1 positive control reports a violation; `-timeout=2s` on sleep_20s gives incomplete, a gap, and exit 1; TR-004 gives `local_type_declared_in_loop`; analyse JSON carries `assurance` and `authorises_reclamation:false`; `TestCloseoutComposedPasses` has 36 subcases and `TestCloseoutShadowedPredeclared` has 7; `ALLOY_KNOWN_DEFECTS=1` fails the RT-001 test as stated. `go vet ./...` is clean.
- "All 27 runs from 8025452 to 9d1bf2e passed" matches `gh run list`. No local home paths in committed .md files. The only Go files are under testdata. The verification reports agree with the verdict history.
- The checklist (new-body.md) agrees with decision.md §5: 38 checked, 1 unchecked, which is the seeded-decisions item.

Required corrections
1. Stale text contradicts the new status. decision.md:14 ("5 contained ... 1 open (NATIVE-OPAQUE-001)") must read 6 contained, 0 open, as in findings.md:24. decision.md:34 and :93 still present NATIVE-OPAQUE-001 as a live false-clean risk. decision.md:50 says "one P1 is open (B1)". decision.md:120 says "CF-004 ... hypotheses not run". remediation.md:16 ("still open"), remediation.md:143 ("(open)") and the B1 row at remediation.md:210 need a "Contained in #125" note.
2. Criteria marked Met where the guarantee is unmet (request §2: do not mark complete). decision.md:169 "Every counterexample has permanent regression coverage" is Met, yet RT-001 only has a skipped test that fails, and CC-011 has none. Use "Partially met; deferred to #121/#117". decision.md:139 "Unsupported behaviours fail closed" has CC-011 and the B10 residual (a `reuse` rewrite that does not build still exits 0), so use "Partially met; deferred". Make the same change in the two checklist items in new-body.md (uncheck them or label them partial). The definition at decision.md:110 ("Met means the review or fix was completed") weakens the word. Reword it to "Met = the stated guarantee holds", or drop it.
3. Overstatement. closeout/README.md:43, findings.md:354, decision.md:122 and the checklist say CF-004 is "Refuted for five forms". Only three fixtures are hazards (two are controls), and one native report is a false alarm. Say "not reproduced in the forms tried (three hazard shapes, two controls); not a proof".
4. LIMITATIONS §18 (about LIMITATIONS.md:1019-1024) names the audit and decision in code text only. Add direct links to docs/audit/README.md, findings.md, remediation.md, decision.md and closeout/README.md (request §6).
5. closeout/verification/report-labels-followup-r1.md has no "MERGE VERDICT" line, though closeout/README.md:26 records #126 as VALID. Add the verdict line or cite where it is recorded.

Optional
- decision.md:120 and closeout/README.md "Exceptional control flow: Met (contained)" could say that `panic_cleanup` remains an open obligation.
- LIMITATIONS basis list (about :990-1000) omits `statically_established_in_model`, `native_observed` and `unsupported`, which exist in assurance.go:20-36.

CI `test` on #127 was still pending when this review was written.
