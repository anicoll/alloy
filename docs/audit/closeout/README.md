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

As in the audit, the first containment of NATIVE-OPAQUE-001 listed the allowed contexts but did not check where each value ended up, and it leaked. It held only when every allowed context checked the destination type (non-interface and channel-containing) and any `unsafe` or `go:linkname` use became a gap for the whole run.

## Dispositions

| ID | Disposition | Regression coverage |
|---|---|---|
| NATIVE-OPAQUE-001 (NO-001 to NO-005, NO-007) | Conservatively contained (#125). A channel-containing value may flow only into instrumented operations or into channel-typed, non-interface destinations in the analysed package. Every other use, and any `unsafe` import or `//go:linkname`, is the gap "channel crosses uninstrumented boundary", so the run is incomplete. A runtime channel wrapper is follow-up #117. | `TestNativeOpaqueChannelBoundaryFailsClosed` (16 boundary fixtures), `TestOpaqueChannelRuleTable`, `TestNativeOpaquePositiveControlStillCatchesViolation`, `TestNativeOpaqueIntraPackageStaysComplete`, `TestOpaqueChannelNoTypeInfoIsAGap` |
| NO-006 | Verified as already failing closed: a sub-package build failure exits non-zero with no report | `TestNativeOpaqueOtherModuleBuildFailureIsNotClean` |
| RT-003 (B9) | Conservatively contained (#122). The compiler's escape result now gates every pass, so a constant-size `make` the stock compiler keeps on the stack is declined. Residual: a stale build cache can replay paths that make a heap site look stack-kept. That declines the site (fails closed), and it is tracked in #121. | `TestReuseDoesNotAddHeapAllocationRT003`, `TestGrowthDoesNotAddHeapAllocationRT003`, `TestStackAllocatedFilterAppliesToEveryPass`, `TestReuseMultiPackagePattern` |
| TR-004 | Conservatively contained (#122): `local_type_declared_in_loop` | `TestTypedDeclinesLoopLocalType`, `TestTypedAllowsTypeInEnclosingScope` |
| TR-006 | Conservatively contained (#122): `cgo_package_overlay_unsupported` | `TestCgoPackageDeclines` |
| RT-001 (B8) | Known defect, P2, deferred to #121. The test asserts the correct behaviour (idle heap no greater than stock) and is skipped unless `ALLOY_KNOWN_DEFECTS=1`. | `TestKnownDefectRT001TypedSliceRetention` |
| CF-004 | Refuted for five `runtime.Goexit` forms. `deferred_use` declines every such site, and native reports a forced release. | `TestGoexitDeferredReadersSafeCF004` |
| CC-011 | Deferred to #117 (B3). No fixture was found where a discarded model violation changes a decision. Per site the result is "not checked", and reports now count `violations_discarded`. | none (no failing case exists) |
| RPT-001 to RPT-012, RPT-014 | Fixed and independently verified (#124, #126) | `TestAnalysePropertiesAreQualifiedByBasis`, `TestAnalyseJSONCarriesAssuranceAndSummary`, `TestAssuranceBasis`, `TestModelCheckUnsupportedNeverReadsAsVerified`, `TestShadowModelCompleteIsSingleSchedule`, `TestNativeCleanRunIsNotUniversal`, `TestAnalyseCandidateIsReportOnly`, `TestDifferentialModelGapsAreNotAgreement`, `TestReuseNamesConditionalSites`, `TestRejectedSiteCarriesNoAssumption`, `TestCoverageTransformDoesNotOverstate`, `TestRootPackageIsApplicationWithoutModuleData`, `TestRegionsAndStrategyAreQualified`, `TestVacuousVerdictsSayNothingWasChecked` |
| RPT-013 | Fixed in the documentation (the TR-006 status) | |
| `proven_safe` (JSON, `internal/depclass`) | Documented in LIMITATIONS §17: it means the analyser's own checker accepted the release point. Renaming the field would break JSON consumers, so the rename is tracked in #121. | |
| CIR-001 to CIR-008, BASE-002, B19 | Fixed and independently verified (#123) | `TestRunNativeTimeoutIsIncomplete`, `TestRunNativeTimeoutText`, `TestVerifyTimeoutIsIncomplete`, `TestExecTimeoutIsIncomplete`, `TestHarnessTimeoutIsAnError` |
| CIR-009, CIR-010 | Positive controls: a killed child reads "Analysis FAILED", and the concurrency fixtures were stable | |

## Contract regression coverage (closeout `counterexamples.md` §3)

`TestCloseoutComposedPasses` (36 cases) and `TestCloseoutShadowedPredeclared` (7 cases) pin these behaviours: loop-local types, generics, multi-file packages, shadowed `len`, `copy`, `nil`, `clear`, `new`, `make` and `cap`, and composed passes (typed with growth, slots and regions, and all flags together). Every rewritten program's output matches stock. Contracts are still prose, not machine-checked. Seeded faults for each transformation are follow-up #120.
