Independent review (round 2): PR #127, head 86ff46b. CI `test` SUCCESS on this head. Docs only.

Round 1 corrections
1. Stale statuses: FIXED. decision.md:14, :34, :50, :93 and remediation.md:16, :143 and the B1 row now say NATIVE-OPAQUE-001 is contained by #125, and the P1 counts are 6 contained and 0 open (matches findings.md:24).
2. Over-marked criteria: FIXED. decision.md "Unsupported behaviours fail closed" and "Permanent regression coverage" are now Partially met with follow-up issues. "Met" is redefined at decision.md:110 as "the stated guarantee holds". new-body.md has 36 checked and 3 unchecked, which matches the three Partially met rows in decision.md §5 (seeded decisions, fail closed, regression coverage).
3. CF-004 wording: FIXED in decision.md, findings.md, closeout/README.md and new-body.md ("not reproduced in the forms tried; evidence, not a proof").
4. LIMITATIONS §18 now links the audit index, findings, remediation, decision and closeout. FIXED.
5. report-labels-followup-r1.md now ends with a MERGE VERDICT line. FIXED.
Optional: the LIMITATIONS note on the three never-assigned basis values matches internal/lifetime/assurance.go (assuranceOf never returns them).

Remaining (minor)
- docs/audit/closeout/counterexamples.md:9 ("Refuted (see §2)") and :69 ("Result: **Refuted** for the tested forms") still use the old word. Change both to "Not reproduced in the forms tried (three hazard shapes, two controls); evidence, not a proof". This is the closeout reviewer report, so it is not blocking, but it contradicts the corrected wording elsewhere.
- Optional: the new closeout/README.md table of eight criteria gives a disposition but no Met / Partially met status. For "Unsupported behaviours fail closed" it reads "Conservatively contained" while decision.md and the checklist say Partially met. Add a status column or the words "Partially met" to rows 3, 4 and 7.

Consistency check: the closeout table, decision.md §5 and new-body.md agree on all eight rows apart from the label difference above. No local absolute paths were added. Go files are only under testdata. No overstatement found in the new text.
