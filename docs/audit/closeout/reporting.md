# Closeout review: verification reporting labels (#92 section 4)

Reviewer: independent findings pass, no implementation changed. Baseline: origin/main 1f7260d, go1.27.5 linux/amd64.
Example outputs: `docs/audit/closeout/testdata/reporting/` (regenerate with `capture.sh`; programs `clean/`, `checked/`, `trusted/`).
Classifications follow the audit: Statically inferred (SI), Statically established within the supported model (SE), Conditionally established under trusted assumptions (CE), Bounded verification completed (BV), Native execution observed (NO), Incomplete (INC), Unsupported (UNS), Unknown (UNK).

There is no `check` subcommand. Subcommands at `cmd/golife/main.go:41-70`: version, analyse, depreport, summaries, coverage, attribute, run, verify, reuse, regions, reclaim, slots, appends, provenance.

## 1. Label inventory

| Label | file:line | Example (command, actual output) | What it truly means |
|---|---|---|---|
| `properties lifetime_safety=proven ownership_closure=proven bounded_retention=proven reclamation_progress=proven` / JSON `properties.*` | cmd/golife/main.go:133; internal/lifetime/lifetime.go:81-88 | `golife analyse ./cmd/demo` (analyse-demo.txt): all 6 candidates print four `proven`, next to `verification model_unsupported ... not checked` and `pending panic_cleanup, lowered_pointer_liveness` | SI. Alloy's own flow analysis, relative to the modelled subset (the Go comment says so; the output does not). Not SE: two obligations are pending and nothing independent ran |
| `properties ... =conditional` | lifetime.go:87; main.go:133 | `analyse -contracts=builtin` on `trusted/` (analyse-trusted.txt): `lifetime_safety=conditional ownership_closure=conditional bounded_retention=unknown` | CE. Correct label |
| `properties ... =unknown` | lifetime.go:85 | any unknown site | UNK. Correct |
| `strategy deterministic_reclamation_candidate` | main.go:131; lifetime.go StrategyDeterministic | demo `build` site | SI plan label. "reclamation" reads as an action; no backend exists (`reclaim -all`: `declined unsupported_transformation/no_backend`) |
| `decision candidate, unique transfer` / `decision` JSON `candidate` | main.go:148; lifetime.go:30-40 | demo, `checked/` | SI. A proposal of a release point. Not authorisation (RPT-006) |
| `decision region_candidate`, `iteration_candidate` | main.go:168; lifetime.go | `trusted/` JSON `iteration_candidate`; the text prints `decision  unknown` (RPT-010) | SI / CE |
| `release after ... (load_scalar)` | main.go:149 | demo | SI position of a proposed release |
| `conditional on explicit contract(s): ...` | main.go:154-156 | printed only for `candidate` with `s.Release`; none for conditional iteration candidates | CE marker, partial (RPT-010) |
| `pending panic_cleanup, lowered_pointer_liveness` / JSON `pending_checks` | main.go:161; lifetime.go:45-51 | all demo candidates | INC. Outstanding proof obligations. Visible, but not summarised (RPT-007) |
| `verification model_checked` | modelcheck.go:23,181 | `analyse ./.../checked` (analyse-checked.txt): `model_checked: bounded model checker sound and complete within bounds` | BV for the model's scope-end release of one allocation. Requires `releaseAtScopeEnd` (modelcheck.go:174). Still beside four `proven` and pending checks |
| `verification model_unsupported` | modelcheck.go:156,187 | demo: 21 of 21 sites | UNS. Correctly says "not checked" |
| `verification model_violation` | modelcheck.go:159 | `CC-001/modelled` (`release_with_aliases`) | BV, a counterexample. Correct |
| `verification model_scope_end_only` | modelcheck.go:30,178 | candidate whose release is not scope end | INC. Correct and well worded |
| `verification not_modelled` | modelcheck.go:26,185 | site absent from the model | UNK. Correct |
| `model_check sound=%v complete=%v violations unsupported bounds` / JSON `model_check` | main.go:193; modelcheck.go:35-45; model/machine.go:328-332 | demo: `sound=false complete=true violations=30 unsupported=5` | `Sound` = no violation, no unsupported, no truncation in the explored bounded schedules (BV or UNS). `Complete` = schedule space exhausted, independent of unsupported (RPT-002) |
| `run -shadow=model`: `sound=%v complete=%v steps` | shadow.go:431; model/shadow.go:97 | `run -shadow=model ./clean` (run-model-clean.txt): `sound=false complete=true steps=9` | `complete` = the single shadow schedule terminated (shadow.go:97). Not exhaustive (RPT-004) |
| `ALLOY LIFETIME VIOLATION ... code:` | shadow.go:442 | demo native | NO or BV counterexample. Correct |
| `unsupported: ...`, `coverage gap: ...` | shadow.go:452-455 | demo | UNS / INC. Correct |
| `Analysis complete - no violations observed in instrumented execution` | shadow.go:361 | `run -shadow=native ./clean` (run-native-clean.txt) | NO, one execution, one schedule. "Analysis complete" overstates (RPT-005) |
| `Analysis incomplete - no violations observed, but N coverage gap(s)` | shadow.go:358 | demo-like programs | INC. Correct |
| `Analysis FAILED - ... no claim is made` | shadow.go:~350 | instrumented program never reported | UNK. Correct |
| JSON `complete`, `violations`, `plan_validated` | native_report.go:14,33 | `run -shadow=native -format=json ./clean`: `"violations": 0, "plan_validated": 1, "complete": true` | NO. The Go comment says "not a soundness claim"; the JSON name does not (RPT-005) |
| `Analyser releases validated`, `Sites without a validated release`, `Ambiguous release plans (excluded)` | verify.go:196-204 | `verify -differential ./clean` | NO and INC. Correct |
| `Unsupported constructs N` | verify.go:205 | `verify -differential ./clean`: `0`, next to `GAPS: main: call to unmodelled function fmt.Println; sum: non-straight-line control flow` | counts only native gaps, not model gaps (RPT-008) |
| `Instrumented allocation coverage 100.0% (approximate, syntactic)` | verify.go:195 | same | NO coverage, qualified. Correct |
| `OK model and native agree` | verify.go:223 | same | NO + BV on a partial model. Overstates (RPT-008) |
| `~ no violations observed within instrumented coverage; N unsupported construct(s) unverified`, `~ UNVERIFIED: ...` | verify.go:217,221 | demo-like | INC. Correct |
| `TRANSFORMED` / `REJECTED` | reuse.go:229-259 | `reuse -trust-io-contract ./trusted` (reuse-trusted.txt) | Source rewrite emitted. Not a proof. TR-006 is no longer reproducible (RPT-013) |
| `; ASSUMES <assumption>` / JSON `assumption` | reuse.go:250; reuse.go (internal) 145 | reuse-trusted.txt/.json | CE. Correct per site |
| `golife reuse: N transformed, M rejected (stock garbage collector retained; no memory is freed)` | reuse.go:229 | header | NO claim of freeing, correctly. No count of assumption-dependent sites (RPT-009) |
| `reclaim: ... buffer-reuse plans (N conditional)`, `[iteration_local, iteration lifetime, static conditional]`, `assumes io_no_retain: ... (trusted_contract)` | reclaim.go:54,61-63 | reclaim-trusted.txt | CE. Best-in-class; summary count present |
| JSON `status: "assumed"`, `assumptions[]` | internal/reclaim | `reclaim -format=json` | CE. Correct |
| `static pending` / `static conditional` / `static none` | reclaim.go:61 | reclaim-demo.txt | INC / CE / UNK. Correct |
| `declined unsupported_transformation/no_backend: no transformation backend consumes deterministic-release candidates` | internal/reclaim/reclaim.go:334 | reclaim-demo.txt (6 sites) | Correct non-authorisation, but only in `reclaim`, not `analyse` |
| coverage classes `candidate`, `checked`, `region_candidate`, `iteration_candidate`, `transformed`, `unknown`, `stack` | internal/coverage/coverage.go:28-48,415-427 | `coverage -transform -pipeline ./trusted` (coverage-trusted.txt) | `checked` = candidate with no pending checks, not model_checked. `transformed` ignores assumptions (RPT-011) |
| `Candidate coverage N% (static sites)` | main.go:303 | coverage | counts candidate + checked + transformed + iteration (coverage.go:308). Not a safety figure |
| pipeline stages `static_obligations_satisfied`, `conditional_obligations`, `native_observed_static/conditional`, `transformation_eligible[_with_assumptions]`, `automatically_optimised` | internal/coverage | coverage-trusted.txt | These separate SE / CE / NO well. `automatically_optimised` folds in assumption-dependent sites (RPT-011) |
| `summaries`: `evidence inferred_static`, `trusted_contract`, `(incomplete: callee_unknown:...)`, `origin stdlib` | summary/summary.go:12-35; summaries.go | summaries-clean.txt | evidence correct. `origin stdlib` is wrong for application packages (RPT-012) |
| regions `closure=proven safety=unknown ...`, `eligibility=declined` | regions.go:63 | `regions ./cmd/demo` | SI per property. Correct and well separated |
| slots, appends, provenance, attribute, depreport counts | slots.go, appends.go, provenance.go:64,137 | demo (all zero) | Descriptive counts, no correctness claim. `provenance` states "attributed to a verified helper" (not exercised here) |

## 2. Findings

| ID | Sev | Status | Summary |
|---|---|---|---|
| RPT-001 | P2 | Confirmed | `properties ... =proven` (x4) is printed unqualified beside two pending obligations and, on the headline demo, 21 of 21 `model_unsupported` sites (BASE-005). `lifetime_safety=proven` is SI relative to the modelled subset, and the text never says so |
| RPT-002 | P2 | Confirmed | `model_check ... complete=true` is printed with `unsupported=5`; JSON `complete: true` plus `sound: false`. A consumer that reads `complete` reads success. CC-011: `violations=30` are printed but not applied to the sites, and nothing says they were discarded |
| RPT-003 | P2 | Confirmed | `model_checked` plus `sound=true complete=true` plus four `proven` on `checked/`: the reader sees BV on top of SI, but the model checked only the scope-end release of this allocation and 2 obligations remain (FM-004 `Sound` naming) |
| RPT-004 | P2 | Confirmed | `run -shadow=model` prints `complete=true` for a single shadow schedule (model/shadow.go:97), and `sound=false` on a program with no violation |
| RPT-005 | P2 | Confirmed | Native clean run: `Analysis complete - no violations observed...` and JSON `"complete": true, "violations": 0`. One execution, one schedule, instrumented subset. Reads as universal soundness |
| RPT-006 | P2 | Confirmed | `decision candidate`, `strategy deterministic_reclamation_candidate`, `release after ...` carry no "report only" marker in `analyse` text or JSON. Non-authorisation exists only in `reclaim -all` (`no_backend`) |
| RPT-007 | P3 | Confirmed | Outstanding obligations are visible per site (`pending`, `pending_checks`) but there is no summary or JSON total. The `summary` line counts `6 candidate(s)` and nothing about pending or unchecked |
| RPT-008 | P2 | Confirmed | `verify -differential` on a clean program prints `OK model and native agree` and exit 0 with `Unsupported constructs 0` and a `GAPS:` list of 2 model gaps. Model gaps are not counted as unsupported |
| RPT-009 | P3 | Confirmed | Trusted contracts are visible per site (text `ASSUMES`, JSON `assumption`, `reclaim` `trusted_contract`). No header count and no top-level JSON field in `reuse`. A JSON consumer must scan every site |
| RPT-010 | P3 | Confirmed | `analyse` text prints `decision  unknown` for an `iteration_candidate` (JSON says `iteration_candidate`) and the `conditional on explicit contract(s)` line is printed only for release candidates, so `-contracts=builtin` conditionality is shown only by `=conditional`. Understates; inconsistent |
| RPT-011 | P2 | Confirmed | `coverage -transform` calls a site `transformed` using the legacy engine (internal/coverage/coverage.go:373, `reuse.Options` has no `Plans`), without `-trust-io-contract`, while default `golife reuse` (plan engine) rejects the same site `plan is conditional on assumption io_no_retain, which is not accepted`. `automatically_optimised` also includes assumption-dependent sites |
| RPT-012 | P3 | Confirmed | `summaries` prints `origin stdlib` / JSON `class: stdlib` for application packages (`cmd/demo`, `fx`), even with `-scope=application` |
| RPT-013 | P3 | Confirmed (doc) | findings.md lists TR-006 (false `TRANSFORMED` for cgo) as Open. At the baseline `golife reuse docs/audit/testdata/TR-006` prints `0 transformed, 1 rejected ... retained_across_unproven_call ... _cgo_runtime_cgocall`. The report no longer reproduces; the docs row is stale. The reproducer's README still shows `TRANSFORMED` |
| RPT-014 | P3 | Confirmed | `reuse -format=json` sets `assumption` on a site with `"transformed": false` (rejected for another reason). Reads as an assumption that was relied on. Seen on `TR-007` |

### Explicit checks

(a) Can an unsupported model translation (CC-011) read as success? Per site, no: `verification model_unsupported: ... not checked` is printed on every site and the rest of the line fails closed. At report level it can: `model_check complete=true`, and the sites remain `decision candidate` with four `proven` (RPT-001, RPT-002). Violations ignored under CC-011 are shown only as a count. The `CC-001` reproducer is no longer a CC-011 witness: the join proof declines it for another reason, so I could not produce a candidate that carries a discarded model violation at this baseline.

(b) Does a clean native run read as universal soundness? Yes, partly (RPT-005). The text says "observed in instrumented execution", which is accurate, but headed "Analysis complete". JSON `complete: true` has no qualifier.

(c) Do trusted contracts stay visible? Yes per site, in `reuse` text and JSON, `reclaim`, `summaries` and `properties=conditional`. Gaps: no total (RPT-009), `coverage -transform` (RPT-011), `analyse` text for iteration candidates (RPT-010). `-trust-decoders` is carried as `decoder_no_retain` the same way; its end-to-end path declines at the re-entry proof in this baseline, so I did not get a transformed example.

(d) Do outstanding obligations stay visible? Per site, yes. In aggregate, no (RPT-007). `coverage` has `checked` (no pending) separate from `candidate`, which is correct.

(e) Can `candidate` read as authorisation to free? Yes (RPT-006). The `reuse` header says "no memory is freed" but `analyse` does not.

BASE-005: confirmed. `analyse ./cmd/demo`: 6 candidates, 15 unknown, `model_check sound=false complete=true violations=30 unsupported=5`, 0 `model_checked`. The native run on the same package exits 1 with 11 violations (VER-005 false alarm, no cross-function plan validated). The four `proven` labels are the only claim on screen.

FM-004: the specific `Sound` defect is fixed (machine.go:328 requires `!m.trunc`), but the label `sound` still means "no violation observed in the bounded explored schedules" (RPT-003).

## 3. Proposed minimum changes and blast radius

Principle: additive fields and wording, never renaming a value. Values `candidate`, `proven`, `complete`, `sound`, `transformed`, `iteration_candidate` are consumed widely and stay.

| Finding | Change | Breaks |
|---|---|---|
| RPT-001, 003, 007 | Add to each site JSON an `assurance` object `{basis, independently_checked, pending, authorises_reclamation:false}` where `basis` is one of the eight classes. Add `Report.verification_summary` `{sites, model_checked, model_unsupported, model_scope_end_only, not_modelled, pending_obligation_sites, conditional_sites}`. Text: append `(inferred; N pending; not independently checked)` to the `properties` line when `verification` is not `model_checked`, and add a `verification` summary line | JSON additive: no consumer. Text: no test or golden matches `properties  lifetime_safety` (only main.go). README.md:115 and LIMITATIONS.md:17-18 describe the field, no change needed |
| RPT-002 | Add `model_check.verdict` (`bounded_verified`, `unsupported`, `incomplete`, `violations`). Text: print `unsupported=N (not verified)` when `N>0`, and `violations discarded: N (unsupported model)` for CC-011. Keep `sound`, `complete` | additive. Tests read `ModelCheck.Sound/Complete` (internal/lifetime/lifetime_test.go:582): unchanged |
| RPT-004 | Text: print `complete=true (single shadow schedule)` | no tests match; `pkg/nativeshadow/nativeshadow.go:92` and `internal/audit/difftest/harness.go:50` read JSON `complete`; add `schedule_exhaustive:false`, do not rename |
| RPT-005 | Text: `Analysis complete for this execution - no violations observed in instrumented execution; not a soundness result`. JSON: add `scope:"single_observed_execution"` | Tests match the substring `Analysis complete` (cmd/golife/native_run_helpers_test.go:63, native_append_test.go:32, native_slots_test.go:31) and `no violations observed in` (native_verifier_fix_test.go:39). Keep both substrings. JSON `complete` is read by pkg/nativeshadow, internal/audit/difftest and checked-in bench/results/v3/*/native-plans.json; additive only |
| RPT-006 | Text: `decision  candidate, unique transfer (report only; nothing is freed)`. JSON: `authorises_reclamation:false` per site and in the summary. Optionally add `no transformation backend` to the `summary` line | text matched only in main.go. JSON additive. The `strategy` value `deterministic_reclamation_candidate` is a rename; avoid, qualify through the new field |
| RPT-008 | `Unsupported constructs` = native gaps + model gaps; print `~ no discrepancies; N model gap(s)` in place of `OK model and native agree` when gaps > 0. JSON: add `model_gaps` | text only in verify.go. `diff.ok` and exit codes unchanged (tests: cmd/golife/differential_test.go reads JSON) |
| RPT-009, 014 | `reuse` header: `... (K conditional on trusted assumptions)`. JSON: `conditional:true` per site, top-level `assumptions:{io_no_retain:N,...}`; emit `assumption` only when `transformed` | The header string is in bench/results/*/reuse-report*.txt and docs/audit/testdata/_storage-transform-runtime-harness.sh:14 (greps `golife reuse:` prefix; unaffected). The checked-in bench results become stale text, not failing tests. Suppressing `assumption` on rejected sites changes JSON content: bench/results/typed/reuse-report.json should be checked |
| RPT-010 | Print `decision  iteration_candidate` and the `conditional_on` line for every decision | no test depends on `decision  unknown` for iteration sites. Rename of an existing printed value (text only) |
| RPT-011 | Make `coverage -transform` use the same engine as `reuse` (plan by default), and add `transformed_conditional` as a separate class or per-site field. Split `automatically_optimised` into `_unconditional` and `_with_assumptions` | Class counts change for plan-vs-legacy differences. Checked-in bench/results/v3/*/coverage.json record the legacy engine; regenerate. This is a behaviour change, not only a label |
| RPT-012 | Fix `OriginOf` for application packages in `summaries` | bench/results summaries output, if any, shifts class |
| RPT-013 | Docs only: update findings.md TR-006 status and the reproducer README | orchestrator-owned files |

Rename is unavoidable only for RPT-010 (printed text value) and, if the owner prefers, `Analysis complete` (qualifier keeps the matched substring). No JSON value needs a rename.

## 4. Positive controls

`model_unsupported ... not checked`, `model_scope_end_only`, `Analysis incomplete`, `Analysis FAILED - no claim is made`, `~ UNVERIFIED`, `(incomplete: callee_unknown:...)`, `reclaim` assumptions with `trusted_contract` and `static conditional`, and the pipeline stages all report their gap correctly. No unsupported behaviour printed a positive label in these runs.
