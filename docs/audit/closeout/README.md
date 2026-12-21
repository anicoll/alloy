# #92 audit closeout

This pass finishes the #92 audit without starting a new research phase. It works through the owner's closeout request ([issue comment](https://github.com/anicoll/alloy/issues/92), 2026-12-21). It used the same process as the audit:

1. Independent reviewers recorded findings at `1f7260d` without changing any implementation (#113 to #116).
2. One fixer per workstream made the fixes, test-driven.
3. A different agent verified each fix PR. A PR merged only on a VALID verdict, green CI and a clean merge.

The decision stays **Proceed with restrictions** ([`../decision.md`](../decision.md)).

## Reports

| Report | Area | IDs |
|---|---|---|
| [native-opaque.md](native-opaque.md) | Channels that cross uninstrumented code (NATIVE-OPAQUE-001, B1) | NO-001 to NO-007 |
| [reporting.md](reporting.md) | Verification labels in CLI and JSON output | RPT-001 to RPT-014 |
| [ci.md](ci.md) | CI and subprocess timeouts (BASE-002, B19) | CIR-001 to CIR-010 |
| [counterexamples.md](counterexamples.md) | Open counterexamples and partially met criteria | RT-001, RT-003, TR-004, TR-006, CC-011, CF-004 |
| [verification/](verification/) | Independent verification of each fix PR, round by round | |

## Fix PRs

| PR | Workstream | Rounds | Verdict history |
|---|---|---|---|
| #124 | Reporting labels (RPT-001 to RPT-012, RPT-014) | 1 | VALID. Residuals R2, R3 and R5 went to #126. |
| #126 | Reporting residuals: region labels, the vacuous `no_sites` verdict, "nothing was compared" | 1 | VALID |
| #125 | NATIVE-OPAQUE-001 containment | 2 | Round 1 NOT VALID: five false cleans through implicit conversion to an interface, and `go:linkname`. Round 2 VALID. |
| #122 | RT-003, TR-004, TR-006 containment; RT-001 known-defect test; CF-004 pin; coverage gaps | 3 | Round 1 NOT VALID: the multi-package `./...` escape run broke. Round 2 NOT VALID: library-only patterns broke. Round 3 VALID. |
| #123 | CI and subprocess timeouts (CIR-001 to CIR-008) | 2 | Round 1 VALID. Residual N1 (`bench/reproduce.sh` ignored `NATIVE_TIMEOUT`) was fixed and rebased, and its delta was checked in round 2. |
| #127 | This record and the documentation | 2 | Round 1 NOT VALID: stale statuses, two criteria marked Met that were only partly met, CF-004 overstated as refuted, missing LIMITATIONS links. Round 2 VALID. |

As in the audit, the first containment of NATIVE-OPAQUE-001 listed the allowed contexts but did not check where each value ended up, and it leaked. It held only when every allowed context checked the destination type (non-interface and channel-containing) and any `unsafe` or `go:linkname` use became a gap for the whole run.

## The eight partially met criteria

These use the dispositions the closeout request defines. The full rows are in [`../decision.md` §5](../decision.md).

| Criterion | Status (decision.md §5) | Final disposition | Remaining risk, if deferred |
|---|---|---|---|
| Exceptional control flow reviewed | Met (contained) | **Conservatively contained.** CF-004 was not reproduced in the forms tried. `deferred_use` declines the sites. `panic_cleanup` is still an open obligation, visible per site, on a candidate that nothing consumes. | `panic_cleanup` is never discharged. It matters only if a release-point consumer is built, which the decision forbids. |
| Enabled transformations have explicit semantic contracts | Met (machine-checking deferred) | **Fixed and independently verified** for regression coverage (#122). **Deferred to #120** for machine-checked contracts and seeded faults per transformation. | The contracts are prose. A contract violation that no regression fixture covers would show only in the difftest or holdout runs. |
| Seeded incorrect decisions tested against independent mechanisms | Partially met | **Deferred to #117** (cross-function plans, B4) **and #120** (seeded faults per transformation) | Cross-function release plans have no independent check. Native reports them as `plan_ambiguous` gaps, and no supported capability consumes them. |
| Unsupported behaviours fail closed | Partially met | **Conservatively contained**: NATIVE-OPAQUE-001 (#125), TR-006 (#122), subprocess and `verify` failures (#123). **Deferred:** CC-011 (#117) and the `reuse` overlay build check (B10, #121). | CC-011: no failing case was found, and it is "not checked" per site. B10: a rewrite that does not compile fails at the user's build, never silently. |
| Trusted assumptions distinguishable from inferred facts | Met | **Fixed and independently verified** (#124, #126) | The `proven_safe` JSON name is documented; its rename is in #121. |
| All confirmed P1 resolved or contained | Met | **Conservatively contained**: NATIVE-OPAQUE-001 (#125, verified in round 2) | A precise channel wrapper is in #117. |
| Permanent regression coverage | Partially met | **Fixed and independently verified** for RT-003, TR-004, TR-006, NATIVE-OPAQUE-001 and CF-004. **Deferred to #121**: RT-001, as an explicitly tracked known-defect test. **Deferred to #117**: CC-011, with no failing fixture. | RT-001 is bounded retention of one iteration's referents (P2). It is not a correctness or safety defect. |
| Main CI passes reliably | Met | **Fixed and independently verified** (#123). 27 of 27 `main` runs passed from `8025452` to `9d1bf2e`. | A scheduled stress job is in #120. |

No capability needed the "unsupported, with the capability disabled" disposition in the closeout. The capabilities the audit already disabled still are: physical reclamation, consumers of release points, the legacy engine, and backend work.

## Dispositions

| ID | Disposition | Regression coverage |
|---|---|---|
| NATIVE-OPAQUE-001 (NO-001 to NO-005, NO-007) | Conservatively contained (#125). A channel-containing value may flow only into instrumented operations or into channel-typed, non-interface destinations in the analysed package. Every other use, and any `unsafe` import or `//go:linkname`, is the gap "channel crosses uninstrumented boundary", so the run is incomplete. A runtime channel wrapper is follow-up #117. | `TestNativeOpaqueChannelBoundaryFailsClosed` (16 boundary fixtures), `TestOpaqueChannelRuleTable`, `TestNativeOpaquePositiveControlStillCatchesViolation`, `TestNativeOpaqueIntraPackageStaysComplete`, `TestOpaqueChannelNoTypeInfoIsAGap` |
| NO-006 | Verified as already failing closed: a sub-package build failure exits non-zero with no report | `TestNativeOpaqueOtherModuleBuildFailureIsNotClean` |
| RT-003 (B9) | Conservatively contained (#122). The compiler's escape result now gates every pass, so a constant-size `make` the stock compiler keeps on the stack is declined. Residual: a stale build cache can replay paths that make a heap site look stack-kept. That declines the site (fails closed), and it is tracked in #121. | `TestReuseDoesNotAddHeapAllocationRT003`, `TestGrowthDoesNotAddHeapAllocationRT003`, `TestStackAllocatedFilterAppliesToEveryPass`, `TestReuseMultiPackagePattern` |
| TR-004 | Conservatively contained (#122): `local_type_declared_in_loop` | `TestTypedDeclinesLoopLocalType`, `TestTypedAllowsTypeInEnclosingScope` |
| TR-006 | Conservatively contained (#122): `cgo_package_overlay_unsupported` | `TestCgoPackageDeclines` |
| RT-001 (B8) | Known defect, P2, deferred to #121. The test asserts the correct behaviour (idle heap no greater than stock) and is skipped unless `ALLOY_KNOWN_DEFECTS=1`. | `TestKnownDefectRT001TypedSliceRetention` |
| CF-004 | Not reproduced in the forms tried: three `runtime.Goexit` hazard shapes and two safe controls. `deferred_use` declines every hazard site. When release is forced, native reports it; one report is a conservative false alarm. Evidence, not a proof. | `TestGoexitDeferredReadersSafeCF004` |
| CC-011 | Deferred to #117 (B3). No fixture was found where a discarded model violation changes a decision. Per site the result is "not checked", and reports now count `violations_discarded`. | none (no failing case exists) |
| RPT-001 to RPT-012, RPT-014 | Fixed and independently verified (#124, #126) | `TestAnalysePropertiesAreQualifiedByBasis`, `TestAnalyseJSONCarriesAssuranceAndSummary`, `TestAssuranceBasis`, `TestModelCheckUnsupportedNeverReadsAsVerified`, `TestShadowModelCompleteIsSingleSchedule`, `TestNativeCleanRunIsNotUniversal`, `TestAnalyseCandidateIsReportOnly`, `TestDifferentialModelGapsAreNotAgreement`, `TestReuseNamesConditionalSites`, `TestRejectedSiteCarriesNoAssumption`, `TestCoverageTransformDoesNotOverstate`, `TestRootPackageIsApplicationWithoutModuleData`, `TestRegionsAndStrategyAreQualified`, `TestVacuousVerdictsSayNothingWasChecked` |
| RPT-013 | Fixed in the documentation (the TR-006 status) | |
| `proven_safe` (JSON, `internal/depclass`) | Documented in LIMITATIONS §17: it means the analyser's own checker accepted the release point. Renaming the field would break JSON consumers, so the rename is tracked in #121. | |
| CIR-001 to CIR-008, BASE-002, B19 | Fixed and independently verified (#123) | `TestRunNativeTimeoutIsIncomplete`, `TestRunNativeTimeoutText`, `TestVerifyTimeoutIsIncomplete`, `TestExecTimeoutIsIncomplete`, `TestHarnessTimeoutIsAnError` |
| CIR-009, CIR-010 | Positive controls: a killed child reads "Analysis FAILED", and the concurrency fixtures were stable | |

## Contract regression coverage (closeout `counterexamples.md` §3)

`TestCloseoutComposedPasses` (36 cases) and `TestCloseoutShadowedPredeclared` (7 cases) pin these behaviours: loop-local types, generics, multi-file packages, shadowed `len`, `copy`, `nil`, `clear`, `new`, `make` and `cap`, and composed passes (typed with growth, slots and regions, and all flags together). Every rewritten program's output matches stock. Contracts are still prose, not machine-checked. Seeded faults for each transformation are follow-up #120.
