# Research decision (issue #92 §17, §19)

**Current decision (2026-12-24): Reconsider.** The performance gate of section 6 failed: 0 of 4 holdout workloads pass. See [section 11](#11-performance-gate-result-2026-12-24). Sections 1 to 10 are the earlier decision, kept as written.

**Earlier decision (2026-12-21): Proceed with restrictions.** Continued research is justified for one clearly defined subset: the opt-in reuse-by-assignment transformations of `golife reuse`. Those are plan-engine byte-buffer reuse, `-typed`, `-growth`, `-slots` (one shape) and `-regions`. In every one of them the garbage collector stays and nothing is freed. Nothing in the audit justifies moving towards physical or "more general deterministic" reclamation, or any backend that consumes the analyser's `candidate` release points. Nothing justifies backend investment either, because the performance evidence is weak (section 3). The decision is conditional on the correctness restrictions in section 4 and carries explicit kill criteria (section 6). All six fix PRs (#106 to #111) have merged on VALID verdicts.

## 1. Evidence the decision rests on

Sources: [findings.md](findings.md), [remediation.md](remediation.md), and the per-area reports they cite.

**Correctness outcomes.**
- Seven P0s were confirmed at the pinned revision (`8025452`) with green CI ([findings.md §2](findings.md)). Each was reproduced a second time by an agent that did not write it, and none was refuted.
- Disposition today:
  - Fixed: OWN-001, OWN-002 (with TR-001 and ARCH-001(c)), ST-001, ST-005, CC-004, SLOT-FS-001.
  - Contained: ST-002.
- 15 P1 entries: 9 fixed, 6 contained (ST-004, VER-001, TR-003, TR-005, RT-002, and NATIVE-OPAQUE-001, contained in the closeout by #125), 0 open.
- All 15 P1 entries trace to local defects, not to the ownership idea. The root causes were:
  - a release point that ignored callee reads
  - plan-to-source joins keyed by position
  - a concurrency gate that only saw `go` statements
  - verifiers that shared the analyser's facts or modelled too little
- Every fix was local. The formal differential found 0 missed violations in both the baseline and the fixed model (~600k random programs in the bounded IR), and spurious verdicts went from 2.1% to 0 ([formal-model.md §4](formal-model.md), [#110](remediation.md)). That is bounded evidence on a tiny IR, not a proof.

**What the fix phase itself showed.**
- Four of six fix PRs needed more than one round (#107, #108, #106, #109).
- #108 round 1 was NOT VALID because of a false-clean residual (a synchronous callee that spawns a goroutine).
- The #107 verifier found a new P0 (SLOT-FS-001) that predated the audit. The #106 verifier found a new P1 (NATIVE-OPAQUE-001) and a false clean in the fix itself (N-1).
- Two fixes failed repeatedly while they enumerated routes: RT-002 (re-entry) across five rounds, and the reflect channel gap (N-1) across four. Each stopped failing only once enumeration was replaced by a proof or a blanket gap.
- The consequence is that the independent verification step found real defects in most PRs. A next independent pass will probably find more.

**Verification coverage.** This is the weakest part of the project.
- At baseline 8 of 1041 candidate sites (0.8%) in the generated corpus were `model_checked`; 1033 were `model_unsupported` (DIFF-002).
- `model_checked` never evaluated the analyser's release point (VER-001). It is now contained: the label requires a scope-end release, else `model_scope_end_only`. The model still does not check the analyser's plan, and model violations are discarded whenever any construct elsewhere is unsupported (CC-011, deferred; B3).
- `internal/check` re-derives from the analyser's own trace (ARCH-005, VER-007), so "analyser and checker agree" is not two opinions.
- Native excludes cross-function plans, which are the hard target: `cmd/demo` had `plan_validated 0`, `plan_ambiguous 10` (VER-005, B4).
- A channel handed to uninstrumented code gave a possible false clean (NATIVE-OPAQUE-001, B1). The closeout contained it (#125): such a run is now incomplete.
- Mutation testing: 9 of 32 mutants survived every layer. The generated-program oracle poisons only `[]byte` stores, so 386 of 1041 candidate sites were not checkable ([mutation-testing.md](mutation-testing.md), [differential-testing.md](differential-testing.md)).
- The model has no REPLACE, PUBLISH or REUSE operation (FM-006), so a `model_checked` label carries no evidence about reuse.
- Nothing is Formally proven. The whole-system soundness class is Unknown.

**Architecture.**
- Plan lookup by source position had seven implementations. Alias reasoning has at least six engines with no cross-check (ARCH-004, a hypothesis). There is no shared analysis context (ARCH-006, B6).
- The architecture review found no confirmed disagreement caused by the duplication, and it recommended against re-architecting without evidence ([architecture.md §11](architecture.md)). §18 of the issue forbids a rewrite without supporting evidence.
- The structural weakness that matters is that the verification layers are not independent of the analyser (B1, B3, B4). This is not a defect of the ownership model.

**Performance.** See section 3.

## 2. Why this outcome and not the other three

| Outcome | Why not |
|---|---|
| Proceed | Requires "all known critical correctness findings resolved or contained". Every P0 is fixed or contained, but one P1 was open when this was decided (B1; contained since by #125), and the verification evidence is too thin to claim the absence of further P0s. The fix phase found a P0 and a P1 after the audit ended. |
| Refactor | Requires structural weaknesses that "materially undermine confidence in correctness". The enabled transformations are correct on everything tried after the fixes. Every P0 was fixed locally without restructuring, and the formal differential found 0 misses. The architecture reviewer found duplication but no disagreement. Refactor becomes the outcome under the triggers in section 6 (verification independence not delivered, or a new P0 in the restricted subset). |
| Reconsider | Requires fundamental limitations in the ownership model. None of the 7 P0 or 15 P1 root causes is a limit of SSA-based ownership as such. The exception is that SSA def-use has no points-to, `reflect` or `unsafe` model (a trusted assumption, handled by declining). Reconsider is therefore triggered by the performance evidence, not the correctness evidence (section 6). |

## 3. Honest assessment of the performance evidence

This is the main reason the decision is "restrictions" and not "proceed".

- No public workload meets the 10% CPU criterion. `httpreq` is about 6.6% (reproduced 0.934 [0.930, 0.939]; the recorded 0.888 was not reproduced). `compress` is about 2%. `reusebuf` is about 11% CPU (0.886 [0.852, 0.922]), and its upper bound does not support "at least 10%" at 95% ([performance.md §5](performance.md)).
- Stock-against-overlay binaries carry about 10% build-layout noise (PERF-008). The untouched `mapcache` control measured 1.109 [1.097, 1.122]. Gains below about 10% cannot be attributed to the transformation: httpreq, compress, typed scalar and string records, slots read-heavy and jsonparse typed.
- The holdout was not held out (BASE-001, PERF-003). `jsonparse` was transformed only after a rule change made after its rejection was seen. `jsondecode` is labelled holdout but is not in `holdout-v1.json`. The `mutablecache` 2.9x bundles removal of a `map` with reuse (PERF-006); a map-preserving control gives 15%.
- After the fixes, compress and httpreq have no transformable site (`compress` 1 to 0, `httpreq` 1 to 0 under #109), and `slotcache` has none either. Transformable sites remain on `reusebuf` (1), `appendgrow` (3) and `typedreuse` (1, down from 6 under #109's whole-loop proof). All three are workloads built for the pattern. No workload selected independently of the transformations is transformable.
- Large effects reproduce only where the workload was designed for the pattern: typed slice reuse (about 33% wall), array-slot reuse and append growth reuse (20 to 40%). There is no peak RSS benefit beyond tiny-heap artefacts (PERF-009).
- The recorded decision "continue research; no backend investment" is consistent with this reproduction.

The restrictions made the evidence weaker in a specific way: the soundness fixes removed the sites that drove the realistic-workload numbers. Whether a sound analysis can find reuse in any workload the authors did not build for it is now the central open question, and the kill criterion in section 6 is aimed at it.

## 4. Scope: supported, restricted, and not to be used

### Supported for continued experimentation (opt-in, one flag set per run, GC retained)

| Strategy and flag | Contract | Conditions |
|---|---|---|
| `golife reuse` default plan engine (`-engine=plan`), byte-buffer reuse in a loop | A buffer is reused only if the analyser plan authorises every instantiation, the plan binds by exact position, and no call in the loop can re-enter the enclosing function (`retained_across_unproven_call` otherwise). Zeroing, length, capacity, nil-ness, evaluation order and negative-length panic are preserved. | OWN-002, ST-005, TR-002, TR-003, TR-005 and RT-002 restrictions from #109 apply. |
| `-typed` | A struct or `make([]T, n)` of a pointer-containing `T` is reset by assignment. `-typed-escape` (default true) skips records the compiler already stack-allocates. | RT-001: the previous iteration's object graph stays reachable while the loop idles (B8). Do not use on idle-heavy or server-style loops. |
| `-growth` | A `var buf []byte` in a loop body grown only by `append` becomes one retained buffer. | Declined when combined with make or slot reuse in one file (TR-005 containment). `growthPlanEligible` still matches by line (B10). |
| `-slots` (one shape) | `d := make([]byte, n); copy(d, plainVar); X[i] = d` into a fixed-size array slot. | Everything else declines (ST-002 containment, `container_reaches_reflect_or_unsafe`, `container_holds_foreign_storage`, function values seed concurrency). 11 testdata sites; none in bench. |
| `-regions` | A pointer-free iteration cohort shares one slab. | A zero-length carve falls back to `make` (ST-005). |
| Analysis commands: `analyse`, `reclaim`, `regions`, `appends`, `slots`, `provenance`, `attribute`, `depreport`, `summaries`, `coverage` | Evidence for decisions, not guarantees. | Output is not byte-stable (ARCH-003). |
| `run -shadow=native`, `verify -differential` | Observation of a violation that did occur in an instrumented run. | A clean run is evidence, never proof (LIMITATIONS §8.3). Same-function plans only. |

### Restricted (supported only with the named assumption, which no layer checks)

- `-trust-io-contract`: assumes `Read` and `Write` implementations do not retain the slice (VER-006, TR-007).
- `-trust-decoders`: assumes standard-library decoders (`encoding/json`, `xml`, `gob`) do not retain the destination (`decoder_no_retain`). Types with their own decoding methods stay declined.
- `-contracts`: user-supplied effect contracts (VER-006).
- `-typed-escape=false` and `-typed-seed`: testing and verification only.

### Not to be used, or not relied on

- `-engine=legacy`, `-engine=compare` and `golife coverage -transform` (which uses the legacy engine). FM-001 and FM-002 are fixed (#109), but the legacy engine shares none of the plan engine's verification and is marked for deletion (LIMITATIONS §11.1).
- Any consumer of the analyser's `candidate` release points. No backend consumes them today. OWN-001 showed those points were wrong for 8.7% of generated programs, and they have no independent validation for cross-function plans (VER-005). Do not build a deallocation or pooling backend on them.
- `model_checked` as evidence about release placement. It certifies a scope-end release only (VER-001 containment).
- Native `Analysis complete` on programs that import `reflect`, use `sync/atomic`, `sync.Once`, `sync.Cond`, `sync.Map`, `sync.Pool`, `TryLock`, `select`, or that hand a tracked channel to uninstrumented code. Reflect-importing programs are never complete, by the run-level gap. For opaque channels the label was unsafe (NATIVE-OPAQUE-001, B1). Since #125 those runs are incomplete, with the gap "channel crosses uninstrumented boundary".
- `-race` on an instrumented build (CC-007).
- cgo packages (TR-006), multi-package native runs, and packages that cannot be built by the instrumenter.
- Typed reuse where retention matters (RT-001), and byte reuse for small constant-size buffers (RT-003).

### Unresolved assumptions the subset relies on

1. SSA def-use is a sound alias over-approximation for the supported subset. There is no points-to, `unsafe` or `reflect` model; unsupported use declines.
2. Race-free input. The tracker's mutex hides races from `-race` (CC-007), and no race detection is claimed.
3. `go/ssa` analysis SSA differs from the compiler's lowered SSA. `lowered_pointer_liveness` and `panic_cleanup` stay pending on every candidate.
4. Standard-library no-retain behaviour (decoders, the io contract) and the standard-library leaf allowlist used by the re-entry proof.
5. The compiler's escape result as the oracle for the stack-allocation filter.
6. The Go garbage collector remains responsible for all physical memory. No unsafe memory behaviour was found in any rewrite ([runtime.md](runtime.md)).
7. The audit's generated-program oracle covers `[]byte` stores only, one generator family, and neither generics-in-structs, reflect, nor multi-package programs (DIFF-H1, DIFF-H2).

## 5. §17 acceptance criteria

"Met" means the criterion's stated guarantee holds on `main`, with committed evidence. "Met (contained)" means the guarantee holds because the affected capability is conservatively restricted. "Partially met" means some of the guarantee does not hold; the row names the follow-up issue and the remaining risk. Where residual findings remain, the evidence column says so.

### Soundness

| Criterion | Status | Evidence |
|---|---|---|
| Allocation identity and generation handling independently reviewed | Met | [ownership.md](ownership.md), [storage.md §5](storage.md); OWN-002, ARCH-001(b). Tracker site ids still `file:line` (B7). |
| Alias analysis challenged with direct and indirect references | Met | ownership.md (about 70 programs), differential generator; ARCH-004 and OWN-004 stay hypotheses. |
| Ownership transfer rules reviewed | Met | ownership.md, [concurrency.md §3](concurrency.md), CC-001/002/004. |
| Lifetime termination rules reviewed | Met | OWN-001, DIFF-001; [control-flow.md](control-flow.md). |
| Loop and branch semantics independently assessed | Met | control-flow.md; CF-003 open (#121). CF-004 not reproduced in the forms tried (three hazard shapes and two safe controls under `runtime.Goexit`; `TestGoexitDeferredReadersSafeCF004`). That is evidence, not a proof. CF-005 is a hypothesis (#120). |
| Exceptional control flow reviewed | Met (contained) | ST-002, MUT-001 (`deferred_use`). Closeout: CF-004 not reproduced in the forms tried (three hazard shapes and two safe controls under `runtime.Goexit`; `TestGoexitDeferredReadersSafeCF004`). That is evidence, not a proof. `panic_cleanup` is still an open obligation, pending on every candidate. It is visible per site and counted in `verification_summary` (#124), and no capability consumes a candidate. |
| Synchronization assumptions reviewed against Go semantics | Met | concurrency.md; CC-001 to CC-010 fixed or contained; NATIVE-OPAQUE-001 contained (#125). |
| Storage replacement and reuse invariants reviewed | Met | storage.md; ST-001 to ST-005, SLOT-FS-001. |
| Enabled transformations have explicit semantic contracts | Met (machine-checking deferred, #120) | [transformations.md §2](transformations.md) and LIMITATIONS §9 to §15 state the contracts in prose. Closeout regression coverage: `TestCloseoutComposedPasses` (36 cases: generics, multi-file, local types, composed passes), `TestCloseoutShadowedPredeclared`, `TestCgoPackageDeclines`, `TestTypedDeclinesLoopLocalType`, `TestReuseMultiPackagePattern`. Seeded faults for each transformation are deferred to #120. |
| Runtime and GC compatibility assumptions documented | Met | [runtime.md](runtime.md), LIMITATIONS §12.3; RT-003 contained (#122); RT-001 a known defect (#121). |

### Verification

| Criterion | Status | Evidence |
|---|---|---|
| Shared analyser/verifier assumptions identified | Met | [verification.md §3, §10](verification.md); ARCH-005, VER-007. |
| Model translation completeness assessed | Met | verification.md §4, DIFF-002 (8 of 1041 `model_checked`), FM-006. |
| Bounded verification limits explicitly reported | Met | #110 enforces bounds and names the truncating bound in `Verdict.Truncated`; #108 surfaces it in `ModelCheckReport`. |
| Native instrumentation independence assessed | Met | verification.md §6, concurrency.md §4. Result: partly independent, and only for same-function plans. |
| Seeded incorrect decisions tested against independent mechanisms | Partially met; deferred to #117 and #120 | `-plan-mutate=before` (9 shapes caught, same-function only), 7 typed seeded faults, the poison oracle. Cross-function plans are not validated (VER-005, B4). Native reports them as `plan_ambiguous` gaps, which fails closed. Restricted research can continue because no supported capability consumes a cross-function release point. |
| Differential testing infrastructure reproducible | Met | `docs/audit/scripts/difftest.sh`, deterministic seeds, `internal/audit/difftest`. |
| Counterexamples can be reduced and preserved | Met | `MinimiseSeed`; DIFF-001 corpus (8 minimised); fixtures. |
| Mutation testing results documented | Met | [mutation-testing.md](mutation-testing.md) (23 of 32 killed). Join analysis, native generation identity and frontend `Unsupported` handling not mutated. |
| Unsupported behaviours fail closed within the documented subset | Partially met; residuals deferred to #117 and #121 | NATIVE-OPAQUE-001 contained (#125). TR-006 contained (#122). `verify` build or tidy failures and every subprocess timeout are incomplete and exit non-zero (#123). Deferred: CC-011 (#117). It is "not checked" per site and the discards are counted, but there is no failing case. A `reuse` rewrite whose output fails to build still exits 0 (B10, #121). That is a loud build error, not a silent acceptance, but `golife` itself does not fail closed. Restricted research can continue because neither residual can produce a silently changed program. |

### Architecture

| Criterion | Status | Evidence |
|---|---|---|
| Package boundaries and responsibilities reviewed | Met | [architecture.md §1 to §3](architecture.md). |
| Ownership, lifetime and storage selection distinguishable | Met | architecture.md §3. |
| Duplicated correctness-critical reasoning identified | Met | architecture.md §4 (plan lookup, alias scans, concurrency gates). |
| Trusted computing base documented | Met | architecture.md §5, verification.md §10. |
| Resource limits and termination reviewed | Met | architecture.md §6; ARCH-002 fixed; ARCH-008 hypothesis open. |
| Architectural recommendations prioritised and evidence-based | Met | architecture.md §11 and section 7 below. |

### Evidence

| Criterion | Status | Evidence |
|---|---|---|
| Existing benchmark claims independently assessed | Met | [performance.md §5](performance.md) (24 claims). |
| Representative benchmark results reproduced | Met | performance.md §5. Not reproduced: httpreq 0.888, typed slice 46%. |
| Allocation coverage calculations reviewed | Met | PERF-001, PERF-004, PERF-005 (open or documented). |
| Trusted assumptions distinguishable from inferred facts | Met | #124 and #126: per-site `assurance.basis`, which separates inferred, model-established, conditional on trusted assumptions, bounded verified, native observed, incomplete, unsupported and unknown. Also a `verification_summary`, conditional counts in the `reuse` header and `coverage -transform`, and `authorises_reclamation:false`. The JSON field `proven_safe` keeps its name for compatibility; its meaning is in LIMITATIONS §17 and the rename is in #121. |
| Observed behaviour distinguishable from formal proof | Met | LIMITATIONS §8.3, baseline classification; nothing is Formally proven. |
| Known limitations accurately reflect implementation behaviour | Met | LIMITATIONS.md rewritten and spot-checked against `main`. |

### Remediation

| Criterion | Status | Evidence |
|---|---|---|
| All confirmed P0 fixed or the transformations disabled | Met | 6 fixed, 1 contained (ST-002, slot reuse restricted to one shape). |
| All confirmed P1 correctness findings resolved or contained | Met | 9 fixed, 6 contained. NATIVE-OPAQUE-001 was contained in the closeout (#125, verified in round 2). |
| Every confirmed correctness counterexample has permanent regression coverage | Partially met; RT-001 tracked in #121, CC-011 in #117 | Every fixed or contained finding has a named regression test that CI runs, including RT-003, TR-004, TR-006 and NATIVE-OPAQUE-001 (closeout README). RT-001 is still unresolved. It has a known-defect test asserting the correct behaviour, run with `ALLOY_KNOWN_DEFECTS=1` and tracked in #121. CC-011 has no failing fixture (#117). Both are explicitly tracked unresolved items, as the closeout request allows, and neither is a P0 or P1. |
| Outstanding P2 and P3 documented and prioritised | Met | findings.md section 3, [remediation.md §8](remediation.md) (B1 to B25). |
| Main CI passes reliably | Met | #123: `go test -timeout 20m` (about 2.4 times the slowest package on CI), job `timeout-minutes: 25`, smoke steps bounded. Every subprocess is bounded, and a timeout is incomplete, never clean. 100 CI runs before the closeout: 96 passed, and all 4 failures were the BASE-008 flake from before #106. The concurrency packages passed with `-count=20`. A scheduled stress job is deferred to #120. Final results are in section 10. |
| Consolidated audit report committed | Met | this record, [README.md](README.md). |
| Minimal formal ownership specification documented | Met | [formal-model.md §2 to §3](formal-model.md). Bounded and executable, not mechanised. |
| Decision recorded on whether further compiler development is justified | Met | this document: restricted continuation; no backend investment. |

## 6. Kill and continue criteria

All numbers below are proposals for the next phase, chosen so each is checkable. The performance bar is the project's own: ≥10% CPU/op or ≥20% peak RSS, with no tail regression (LIMITATIONS §5, "Compiler/backend lowering").

**Performance gate (decides Reconsider).** Within three months of the restrictions landing:
1. Freeze a holdout v2 before any further rule change: at least 4 workloads, chosen and recorded in a manifest before the transformer is run on them, none in `bench/` today.
2. Build each stock and generated binary, plus an A/A binary built through an empty overlay (B11).
3. Measure at least 20 paired, order-randomised runs in each of 2 sessions, and report a t interval on log ratios (B13).
4. Continue only if at least 2 of the 4 workloads show a generated-against-stock ratio, divided by the A/A ratio, with a 95% upper bound below 0.90 on CPU/op (or below 0.80 on peak RSS) and no p99 regression above 5%.
5. If fewer than 2 do, stop investing in transformations and treat Alloy as an analysis tool. That is the Reconsider outcome (section 7).

**Correctness gate (decides Refactor).**
- Continue only while a fresh independent pass over the restricted subset finds no P0 or P1. The pass runs with an extended generator (DIFF-H1, DIFF-H2: generics, method values, reflect, `-growth`, `-slots`, `-regions`, `-typed`) and at least 1500 fresh seeds per profile with 0 unsafe results, comparable to the 1500-program run that went from 117 to 0.
- One new P0 in the restricted subset, found by any pass or user, means a freeze of the affected flag until it is fixed and independently verified. Two P0s in three months, or one P0 whose root cause is not local, triggers Refactor.

**Verification gate (decides Refactor).** Within three months, B1 (opaque channels), B3 (model evaluates the analyser's release point) and B4 (cross-function native validation) are each either closed or explicitly dropped with the dependent capability disabled. If B3 or B4 cannot be built, the project has no independent evidence for release placement, and any capability that needs release points is out of scope for good.

## 7. Conditions to move between decisions

| Move | All of the following |
|---|---|
| To **Proceed** (unrestricted) | B1, B3, B4 closed; B7 (typed allocation key) and B6 (shared analysis context) done; the legacy engine deleted (after `-engine=compare` shows the plan engine dominates, ARCH-004); the correctness gate passes on a fresh independent pass; the performance gate passes; ARCH-008 and ARCH-004 hypotheses resolved. |
| To **Refactor** | Any correctness or verification gate in section 6 fails. Scope would be the verification architecture: a plan-evaluating model, one typed allocation key at every join, one shared analysis context (B3, B4, B6, B7), not a rewrite of the analyses. |
| To **Reconsider** | The performance gate fails (fewer than 2 of 4 fresh workloads clear the A/A-controlled bar). Or a P0 is found whose root cause is a fundamental limit of SSA def-use ownership inference, such as aliasing through `reflect` or `unsafe` that cannot be declined syntactically. Or the model cannot be made to evaluate release plans (B3). |

## 8. Next work, in order

Cross-references are to the backlog in [remediation.md §8](remediation.md).

1. B1: done in the closeout (contained, #125). The residual runtime channel wrapper is in #117.
2. B3 and B4 (#117): make the model evaluate the analyser's release point (also closes CC-011), and give cross-function plans native validation. These decide whether release placement ever gets independent evidence.
3. B7 and B6: one typed allocation key (package path, file, line, column) with fail-closed ambiguity at each join, then one shared analysis context. Do this before any new strategy.
4. Delete the legacy engine after an `-engine=compare` run over the corpus (ARCH-004, B22), and extend the difftest generator to growth, slots, regions, typed, generics and reflect (DIFF-H1, DIFF-H2). Confirm or retire the hypotheses ARCH-008, OWN-003, OWN-004, CF-004, CF-005.
5. Performance: B11 (A/A control), B12 (holdout v2 frozen first), B13 (statistics), then run the gate in section 6.
6. Correctness polish for the restricted subset: B8 (typed retention contract), B9 (stack-allocation filter on the byte path), B10 (TR-004, TR-006, build-failure exit, `growthPlanEligible`), B14 (assumption guards), B15 to B17 (documented residuals, RT-002 window precision).
7. P3 items B18 to B25 as opportunistic work, with B19 (CI `-timeout`) first, because it affects the reliability criterion.

## 9. What this decision does not claim

- It does not claim the restricted subset is sound. It claims no unsafe case is known after the fixes and that every known case has a regression test.
- It does not claim a bounded model checker or a differential run is a proof (issue §18). The formal differential's 0 misses is bounded evidence on a small IR.
- It does not claim the performance results generalise. The evidence says they have not been shown to.

## 10. Closeout (2026-12-21)

The owner reviewed this decision and agreed with **Proceed with restrictions**, then asked for a closeout pass against the audit's own acceptance criteria. That pass is recorded in [`closeout/README.md`](closeout/README.md). The decision, its scope, the kill and continue criteria in section 6, and the conditions in section 7 are unchanged.

The audit still does not authorise:
- physical memory reclamation;
- consumption of unverified candidate release points;
- removal of the Go garbage collector;
- general-purpose compiler backend investment;
- claims of universal ownership soundness.

The follow-up research measures three outcomes separately, because they are related but distinct:
1. practical automatic optimisation applicability (#119);
2. independent lifetime verification coverage (#117, #120);
3. potential deterministic reclamation coverage (#117, #118).

### Final audited revision and CI

The final audited revision is `main` at **`9d1bf2e`**, after closeout PR #123. Every implementation change in the audit and the closeout is in it. The documentation PR that records this closeout changes no code.

CI `test` on `main`. Job time is the `test` job wall time on GitHub runners:

| Commit | Change | CI | Job time |
|---|---|---|---|
| `8025452` | pinned audit revision | success | 414 s |
| `16a9c5b` | #106 native verifier fix | success | 369 s |
| `3110ac5` | #109 reuse-rewrite fix, the last fix PR | success | 522 s |
| `1f7260d` | #112 consolidation | success | 423 s |
| `ee5a88d`, `a1613da`, `5f082a8`, `f4162a6` | #113 to #116 closeout reviews | success | 515 s, 524 s, 422 s, 347 s |
| `d94e8c7` | #124 reporting labels | success | 457 s |
| `c6225d6` | #126 reporting residuals | success | 563 s |
| `7090a04` | #125 NATIVE-OPAQUE-001 containment | success | 458 s |
| `994adf7` | #122 counterexample containments and regressions | success | 452 s |
| `9d1bf2e` | #123 CI and subprocess bounds; first run under `-timeout 20m` and `timeout-minutes: 25` | success | 596 s |

All 27 CI runs on `main` from `8025452` to `9d1bf2e` passed. The four failures in the 100 runs before the closeout were the BASE-008 flake, before #106 fixed it (closeout [`ci.md`](closeout/ci.md)).

Local results on `9d1bf2e` (go1.27.5, `GOMAXPROCS=4`, `-p 2`, on a shared machine):
- `go vet ./...` is clean.
- `go test -timeout 20m ./...` passes in every package.
- `-count=10` passes for `pkg/nativeshadow`, `internal/nativetransform`, `internal/typedreset` and `internal/audit/difftest`.
- The known-defect test `TestKnownDefectRT001TypedSliceRetention` is skipped by default. It fails as intended with `ALLOY_KNOWN_DEFECTS=1`, showing rewritten idle heap `[32 32 32]` MiB against stock `[0 0 0]` (closeout verification `counterexamples-r1.md`).

## 11. Performance gate result (2026-12-24)

**Reconsider.** The gate in section 6 needed at least 2 of 4 holdout v2 workloads to pass. None did (#119). By the rule fixed there, investment in transformations stops and Alloy is treated as an analysis tool.

- `golife reuse -typed -growth -slots -regions` at `5bd658e` rewrote none of the 22 sites it considered. In both sessions the generated binaries are identical to stock.
- Hand-written reuse takes more than 10% off CPU/op in 2 of the 4 workloads, so the result does not come from workloads without an opportunity.
- The runner withheld its own verdict, because `MemTotal` differs by 8 kB between the two sessions, across a kernel update. The #119 document explains why the result is recorded with that objection standing.
- Slot reuse was off at the pinned commit. The three sites this affected are set-up code.

What it means:
- No new reuse strategy, and no work to widen an existing one.
- The existing `golife reuse` flags stay opt-in, with the restrictions of section 4. This result says nothing against their correctness.
- The correctness and verification gates of section 6 are separate and are not decided here.
- Holdout v2 has now been seen. A later change to Alloy cannot use it as independent evidence.

Data, calculations and limits: [`docs/research/119`](../research/119/README.md).
