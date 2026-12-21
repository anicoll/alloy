Independent verification (round 1): PR #124 report-labels, head e4ad623 vs origin/main f4162a6

Verdicts
- RPT-001 VERIFIED-WITH-RESIDUAL. Every `properties` line now ends in a basis qualifier ("inferred; 2 pending; not independently checked", "bounded model check passed; 2 pending", "conditional on trusted assumptions", "unknown; nothing established"). Residual: see R1.
- RPT-002 VERIFIED. `model_check verdict=unsupported ... unsupported=N (not verified)` and "violations discarded: N" print. Demo: verdict=unsupported, 30 discarded. Residual wording R3.
- RPT-003 VERIFIED. `checked/` still says `proven` x4 but now "(bounded model check passed; 2 pending)".
- RPT-004 VERIFIED. `complete=true (single shadow schedule)`, JSON `schedule_exhaustive:false`.
- RPT-005 VERIFIED. Text "Analysis complete for this execution ... not a soundness result"; JSON `complete` kept, `scope:"single_observed_execution"` added. Zero-site and global-retained programs also scoped.
- RPT-006 VERIFIED-WITH-RESIDUAL. Every decision/release line says "(report only; nothing is freed)"; JSON `authorises_reclamation:false` per site and in summary. Residual R5.
- RPT-007 VERIFIED. `verification_summary` plus a text `verification ...` line (pending totals, trusted sites, model-unsupported, independently checked).
- RPT-008 VERIFIED-WITH-RESIDUAL. "Unsupported constructs 2 (native 0, model 2)"; conclusion reads "~ no violations observed ... 2 unsupported construct(s) unverified; not an agreement". JSON `model_gaps`/`native_gaps` added. `ok:true` and exit 0 unchanged. Residual R2.
- RPT-009 VERIFIED. reuse header "(N conditional on trusted assumptions)", JSON top-level and per-site `conditional`.
- RPT-010 VERIFIED. Iteration candidates print `iteration_candidate`, the assumption, and the pending list.
- RPT-011 VERIFIED. coverage -transform now uses reclaim plans. Without -trust-io-contract the trusted/ site is not transformed (0, as `reuse`). With the flag it lands in `automatically_optimised_with_assumptions`, and `transformed_conditional_sites` is shown. Residual R4.
- RPT-012 VERIFIED. `origin application` for root packages; stdlib still `stdlib` under -scope=all.
- RPT-014 VERIFIED. Rejected sites carry no `assumption` (new test fails at origin/main: "rejected site ... carries assumption ...").

Re-run of capture.sh (PR binary) vs checked-in baseline: only intended diffs (qualifiers, report-only notes, verification line, model_check verdict, conditional fields, coverage 1->0 transformed, verify wording, native/model text). Two diffs are not from the PR and appear equally with a binary built at origin/main: the `path` lines (subslice/elemptr tail) and reclaim-demo `&t2[0:int]` vs `make chan []byte 0:int` (toolchain drift of the checked-in examples).

JSON compatibility: key sets compared base vs PR for analyse (demo, trusted), verify, reuse, run native/model, coverage, summaries, reclaim. No key removed or renamed; only additions. One value change: summaries `class` stdlib -> application for root packages (intended, RPT-012).

Basis mapping (code and runs): assuranceOf order is unknown, conditional, model_checked -> bounded_verified, scope_end -> incomplete, else statically_inferred. A conditional site wins over model_checked, so a trusted-contract site cannot be shown as model-established or bounded. model_checked requires Sound and Complete with zero Unsupported, so bounded_verified cannot coexist with an unsupported translation; sites under an unsupported model are inferred or unknown, never bounded. statically_established_in_model and native_observed are never assigned by analyse. Nothing found that is stronger than the evidence.

Attacks run (ad hoc programs): zero sites; all unsupported (reflect, select, chan); global store; loop iteration candidate (model-unsupported, shows "inferred; 1 pending"); trust flags on reuse/coverage; -format=json vs text for analyse, verify, native, model, coverage, reuse. No label overstated.

Residuals (none is a false clean)
- R1: basis `unsupported` is never assigned. A site with `verification model_unsupported` and decision unknown gets basis `unknown` (summary basis.unsupported is always 0); candidate sites get `statically_inferred`. The truth is carried by `verification model_unsupported` and `model_unsupported` count, plus text "model-unsupported (not verified)". Owner distinction Unsupported vs Unknown is not in the `basis` field.
- R2: verify -differential keeps ok:true, violations_match:true, exit 0 with model gaps. I judge this acceptable. Model gaps are not violations, native-gap runs already exited 0, and the text no longer says agree. But a JSON consumer reading only `ok` sees success. No single verdict field; consumers must read model_gaps/native_gaps. Suggest a later `verdict` field. Zero-gap, zero-site runs still print "model and native agree" (vacuous).
- R3: zero-site analyse prints `verdict=bounded_verified` (vacuous), and the text reads "verdict=bounded_verified ... (not a verification verdict)", which is self-contradictory wording.
- R4: coverage `sites_by_category.transformed` and "Candidate coverage %" still include assumption-dependent sites (separately counted by `transformed_conditional_sites` and a note line).
- R5: `regions` text (closure=proven safety=...) and `strategy deterministic_reclamation_candidate` JSON value are unqualified; `regions` was not in the claim and I could not produce a region plan to exercise it. The analyse `summary` line omits iteration candidates (pre-existing).

Tests: new tests pass at head (cmd/golife targeted 51s; lifetime, load, reuse, coverage pass). TestRejectedSiteCarriesNoAssumption fails at origin/main. The load test could not be run at base (go binary exec error in that worktree), inconclusive; report_labels tests need new symbols so do not compile at base. CI `test` SUCCESS (8m16s), PR MERGEABLE.

MERGE VERDICT: VALID
