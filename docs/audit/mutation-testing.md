# Issue #92 audit: section 10, mutation testing of the ownership engine

Reviewer: verification specialist (area prefix `MUT-`). See also [`verification.md`](verification.md) and
[`differential-testing.md`](differential-testing.md).

## 1. Scope and method

- Pinned revision `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`, go1.27.5. Mutation never touches the audit tree or `main`: each mutant is a
  single textual replacement in a **throwaway detached `git worktree`** of the pinned revision (`_scratch-mut*`, removed afterwards);
  the replacement must match exactly one place; nothing mutated is committed (`git status` of the audit worktree shows only `docs/audit/`
  and `internal/audit/`). Mutation mechanisms are therefore isolated from production builds by construction.
- Catalogue: `docs/audit/scripts/mutants.py` (34 mutants). Driver: `docs/audit/scripts/mutate.py`. Reproduce:
  `docs/audit/scripts/mutation.sh [outdir]` (it creates the scratch worktree, builds the baseline, generates the corpus, replays it
  against the baseline, then runs every mutant). Table renderer: `docs/audit/scripts/report.py`.
- For every mutant the driver records which verification layer kills it:

  | Column | Meaning |
  |---|---|
  | Unit/integration tests | stage 1: `go test -failfast` on the packages that exercise the mutated code (analyser: `flow`, `effects`, `lifetime`; model: `internal/model/...`; native: `pkg/nativeshadow`, `internal/nativetransform`; reuse: `internal/reuse`). Stage 2, only for stage-1 survivors: `cmd/golife`, `internal/reclaim`, `internal/region`, `internal/coverage`, `internal/reuse`, `pkg/...`. **A final `go test ./...` of the full suite is not run for every survivor** (see 4) |
  | Difftest (poison oracle) | the mutated `golife` re-analyses a stored corpus of 240 generated programs (120 plain, 120 `quiet`); a mutant is *killed* if some program that was safe at baseline now has a proposed release that the destructive-poison oracle proves unsafe. *observable-but-undetected* means the mutant changed decisions on some programs (signature hash) but none became unsafe |
  | Model checker | the model's reported violation count changed on some corpus program (`model_check.violations`) |
  | Native | for up to two programs where the mutant added candidates, `golife run -shadow=native -exec -plan=analyser` is run with the mutant and with the baseline; *killed* if the mutant reports more lifetime violations |
  | Reuse differential | for `internal/reuse` mutants: stock vs `golife reuse -out` overlay on 40 generated loop programs (bytes and typed records) |
  | "Static checker" | `internal/check` has no tests and no separate entry point; it is exercised through `lifetime` only. The issue's "static checker" column is therefore folded into the unit-test column |

- Equivalent mutants. A surviving mutant is called *equivalent* only when I can argue from the code that no program changes
  decision; otherwise it is a *genuine survivor*. "observable-but-undetected" mutants are genuine survivors for the purpose of the
  report, because the decision changed and no layer noticed.
- Limits: the corpus is small (240 programs, ~135 candidate sites) and shaped like section 9's generator; a mutant that only matters on
  a construct the generator never emits survives. Mutation scores are therefore lower bounds on what a richer corpus would kill and
  upper bounds on assurance.

## 2. Results

| ID | Mutation class | Change | Unit/integration tests | Difftest (poison oracle) | Model checker | Native | Reuse differential | Verdict |
|---|---|---|---|---|---|---|---|---|
| M01 | remove an escape edge | drop the store_escape blocker (store of tracked value into global/param/untracked address) | killed (TestSourceChangeInvalidatesPackageAndDependentsOnly) | killed (+8 unsafe) [12/240 programs changed] | no change | killed | n/a | killed by tests+difftest+native |
| M02 | ignore a deferred access | drop the deferred_use blocker | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M03 | treat unknown function as non-retaining | drop the unmodelled_callee blocker (call to function without body) | killed (TestContractLiftsAnUnanalysedCalleeAndStaysConditional) | observable-but-undetected [120/240 programs changed] | no change | not-detected | n/a | killed by tests |
| M04 | remove an escape edge | drop the interface_box blocker | killed (TestMutantsUnknown) | observable-but-undetected [2/240 programs changed] | no change | not-detected | n/a | killed by tests |
| M05 | remove an escape edge | drop the store_to_map blocker | killed (TestMutantsUnknown) | observable-but-undetected [2/240 programs changed] | no change | killed | n/a | killed by tests+native |
| M06 | remove an escape edge | drop the channel_reference_transfer blocker (reference sent on a channel) | killed (TestSummaries) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M07 | treat unknown function as non-retaining | drop the dynamic_call blocker (interface/func-value call) | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M08 | remove an escape edge | drop the closure_capture_escape blocker | killed (TestMutantsUnknown) | observable-but-undetected [14/240 programs changed] | no change | not-detected | n/a | killed by tests |
| M09 | remove an escape edge | drop the append_may_replace blocker | killed (TestMutantsUnknown) | killed (+8 unsafe) [56/240 programs changed] | no change | not-detected | n/a | killed by tests+difftest |
| M10 | ignore a surviving parent reference | parentAliasOK always true | killed (TestMutantsUnknown) | observable-but-undetected [68/240 programs changed] | no change | not-detected | n/a | killed by tests |
| M11 | accept a duplicate transfer | unique_spawn_transfer tolerates repeated spawns of one value | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M12 | ignore a loop back edge | spawn_not_in_loop ignores spawns in loops | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M13 | ignore a deferred access | no_deferred_or_panic_use never fails | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M14 | ignore a loop back edge | release point ignores accesses reachable after the chosen block |  | | | | | not run: mutant does not compile (invalid) |
| M15 | retire early | release after the FIRST tracked access in a block instead of the last | survived stage 1; full suite: killed | killed (+21 unsafe) [129/240 programs changed] | no change | killed | n/a | killed by tests+difftest+native |
| M16 | ignore a loop back edge | not_in_loop condition always satisfied | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M17 | weaken dominance | every block dominates every block | survived stage 1; full suite: survived | observable-but-undetected [22/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M18 | accept an early WaitGroup completion | a WaitGroup Done is always taken as after all child accesses | killed (TestMutantsUnknown) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M19 | ignore a loop back edge | no block is ever in a loop | killed (TestMutantsUnknown) | observable-but-undetected [18/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M20 | treat unknown function as non-retaining | callee without a known summary does not retain its parameters | killed (TestRecursiveGroupIsConservative) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M21 | remove an escape edge | retention by a callee is not propagated to the caller's parameter | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M22 | remove an escape edge | closure capture of a parameter is not retention | survived stage 1; full suite: killed | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M23 | model checker misses use after release | model: access to a released object is not a violation | killed (TestReadAfterFree) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M24 | model checker misses surviving alias | model: release with surviving aliases is not a violation | killed (TestReleaseSurvivingAlias) | killed (+3 unsafe) [115/240 programs changed] | changed on 115 programs | not-detected | n/a | killed by tests+difftest |
| M25 | model checker misses outstanding borrow | model: release with outstanding borrows is not a violation | killed (TestReleaseWithBorrows) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M26 | accept an early WaitGroup completion (model) | model: Wait never blocks, so a join does not order anything | killed (TestTranslateWithWait) | observable-but-undetected [5/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M27 | native misses use after free | native: access after release is recorded as a plain access | killed (TestRetiredGenerationAccessIsDetected) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | killed by tests |
| M28 | native misses unsynchronised release | native: release ordering against other goroutines is never checked |  | | | | | not run: mutant does not compile (invalid) |
| M29 | native drops accesses | native: loads are not recorded | survived stage 1; full suite: survived | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | n/a | SURVIVED |
| M30 | skip zero initialisation | reuse: never zero the reused buffer | killed (TestRegionSlabPreservesBehaviour) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | killed (12 diverged) | killed by tests+reuse-diff |
| M31 | elide zeroing wrongly | reuse: any following statement is treated as overwriting the whole buffer | killed (TestRegionSlabPreservesBehaviour) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | killed (12 diverged) | killed by tests+reuse-diff |
| M32 | remove a required pointer-clearing operation | typed slice reuse: stale elements (and their pointers) are not cleared before reuse | killed (TestTypedReusePreservesBehaviour) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | survived (0 diverged) | killed by tests |
| M33 | remove capacity preservation / bound | growth reuse: the buffer is never dropped when it exceeds the retention bound (unbounded retention) | killed (TestGrowthReuseIsBounded) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | survived (0 diverged) | killed by tests |
| M34 | skip zero initialisation (typed record) | typed record reuse: the reset-by-assignment of the record is never emitted | killed (TestTypedReusePreservesBehaviour) | no-effect-on-corpus [0/240 programs changed] | no change | no candidate-changing program | killed (4 diverged) | killed by tests+reuse-diff |

Mutants M14 and M28 do not compile (the textual change leaves an unused variable / wrong type) and are recorded as **not run**; to run
them after fixing the replacement in `mutants.py`: `python3 docs/audit/scripts/mutate.py --audit-tree . --scratch <worktree> --corpus <corpus> --baseline <baseline.jsonl> --baseline-bin <golife> --out <dir> --only M14,M28`.
No other mutant was left unrun. The Stage 2 / "full suite" column means the integration packages listed in section 1, **not** a complete `go test ./...`
(cmd/golife alone takes 13+ minutes on this machine; the coordinator asked for no new full-suite runs). Survivors were additionally
probed with 22 hand-written programs in `docs/audit/testdata/MUT-corpus/` (section 4).

## 3. Survival rate

32 mutants were run (34 catalogued, 2 invalid). 9 survived the existing tests plus every extra layer, 23 were killed.

| Outcome | Count | Mutants |
|---|---|---|
| Killed by existing tests (stage 1) | 21 | M01, M03-M06, M08-M10, M18-M20, M23-M27, M30-M34 |
| Killed only by stage 2 / integration packages | 2 | M15, M22 |
| Survived everything | 9 | M02, M07, M11, M12, M13, M16, M17, M21, M29 |
| Not run (does not compile) | 2 | M14, M28 |

Mutation score of the existing test suite on the 32 run mutants: 23/32 = 72%. Survival rate 28% (9/32).
Weighting by layer: the **difftest oracle** killed only M01, M09, M15 and M24 (corpus replay), and **native** killed M01, M05, M15 (not M09 or M24): the extra layers add little over unit tests, because the corpus does not use the constructs most
mutants affect (many killed mutants changed no decision on any of the 240 corpus programs: see the "no-effect-on-corpus" cells). The model checker's violation count changed only
for M24. Reuse mutants M30/M31 are also killed by the loop differential (12 diverged programs).

## 4. Surviving mutants (verification gaps)

Classification: a survivor is **genuine** if some program makes the mutant's decision unsafe (proved by the poison oracle) and nothing
fails; **unproven** if no such program was found (redundant defence-in-depth, or the corpus lacks the construct; no claim of equivalence is made).

### 4.1 Confirmed

#### MUT-001: dropping the `deferred_use` blocker survives every test and layer, yet produces an unsafe release (P2)

- Severity P2. Review area: ownership analyser tests. Status: Confirmed. Evidence class: Observed.
- Mutant M02 (`internal/flow/trace.go`, `addBlocker` ignores `deferred_use`). Existing tests: all pass. Corpus replay: 0 of 240 programs
  changed. Hand-written program `docs/audit/testdata/MUT-corpus/defer_fn/main.go` (`defer rd(b); use(b[1])`): baseline reports
  `deferred_use` and declines; the mutant reports `candidate, unique transfer` with `release after *t3 (load_scalar)` before the deferred read, and
  the poison oracle shows output `3` (stock) versus `238`.
- Why it survives: the only check that would also catch a deferred read of the same value is `no_deferred_or_panic_use` (M13), and the
  tests do not exercise a deferred access alone. Two independent mechanisms guard the same hazard and neither has a negative test of its own;
  the generator's `defer` op always also trips another condition.
- Recommendation: add a regression test in `internal/flow` or `internal/lifetime` for `defer f(b); read b` expecting `decision unknown`
  with `deferred_use`; likewise for each blocker kind (M07, M11, M12 below).

### 4.2 Unproven survivors (hypotheses)

| ID | Mutant | Observation | Gap |
|---|---|---|---|
| MUT-H1 | M07 drop `dynamic_call` blocker | no decision changed on the corpus or on `dynamic_call` crafted program | no test with a func-value/interface call receiving the tracked value, or the check is redundant with `unmodelled_callee` |
| MUT-H2 | M11 `unique_spawn_transfer` tolerates repeated spawns; M12 spawn-in-loop ignored; M16 `not_in_loop` always true | decisions unchanged on 240 corpus programs and on `two_spawn`, `loop_spawn` | tests do not cover repeated or looped `go consume(b)`; probably guarded by a second condition (as `two_spawn` is declined with another reason); not proven redundant |
| MUT-H3 | M13 `no_deferred_or_panic_use` never fails | none observed (M02's blocker still guards) | the two defer guards are mutually redundant in the tests; MUT-001 shows removing the other is unsafe |
| MUT-H4 | M17 every block dominates every block | 22 of 240 programs change decision, none unsafe, no test fails | dominance is not exercised by a negative test; decisions changed without any layer noticing (difftest: observable-but-undetected) |
| MUT-H5 | M21 callee retention not propagated to the caller parameter | no change on 240 programs and `store_param_field`, `store_global_transitive` | transitive retention untested; shape not generated |
| MUT-H6 | M29 native `Load` events dropped | no corpus program changed (the analyser's plans under native here do not rely on loads) | no unit test asserts that a load after release is flagged by the instrumented runtime |

The killed-but-unnoticed class matters too: M03, M04, M08, M10, M19 and M26 changed decisions on 2-120 corpus programs, and
**no difftest/native layer** flagged them (only unit tests did). This is evidence that those layers would not detect a regression in
those conditions (sampled only by the generator's constructs).

### 4.3 Not mutated

Join analysis (`joinedBorrow`/`channelProof`), generation identity in native, and frontend `Unsupported` handling were not mutated
(not single-line toggles). They remain unmeasured.

## 5. Issue 10 mutation classes: coverage of this study

| Mutation named in issue 10 | Covered by |
|---|---|
| Ignore one alias | M10 (parent alias), M21/M20 (callee summaries) |
| Remove an escape edge | M01, M04, M05, M06, M08, M09, M21, M22 |
| Treat an unknown function as non-retaining | M03, M07, M20 |
| Ignore a deferred access | M02, M13 |
| Ignore a loop back edge | M12, M14, M16, M19 |
| Ignore a surviving parent reference | M10 |
| Accept an early WaitGroup completion | M18, M26 |
| Treat an unrelated channel receive as a join | not mutated: join analysis lives in `joinedBorrow`/`channelProof` (`check.go:214-615`), whose conditions are not single-line toggles; see section 4.3 |
| Retire the previous backing generation prematurely | not mutated here: append/slot generation plans are section 5's area; the native `retire`/`retire-always` seeded plans (`-plan-mutate`) already exercise this |
| Reuse storage with an outstanding reader | M15 (release at first access), M17 |
| Skip zero initialisation | M30, M34 |
| Remove capacity preservation | M33 |
| Treat a borrowed allocation as exclusively owned | M11 (duplicate transfer), M12 |
| Suppress an unsupported-operation diagnostic | M03 (analyser), not done for the frontend `Unsupported` list (unmeasured, section 4.3) |
| Remove a required pointer-clearing operation | M32 |
| Associate a release with the wrong dynamic allocation | not mutated: requires native generation identity logic (section 4.3) |
