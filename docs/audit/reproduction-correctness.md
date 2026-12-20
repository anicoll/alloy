# Independent reproduction: correctness findings (#92 section 14, step 7)

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5 linux/amd64, unmodified source (MUT-001 used a throwaway worktree). Ran with
`GOMAXPROCS=2`, `go test -p 1`, only the packages named. Own reproducers: `docs/audit/testdata/REPRO-<ID>/`. Where the author's harness was
used it is `docs/audit/testdata/_storage-transform-runtime-harness.sh <dir> <flags>`; `golife` was built once from this tree.
Severities are challenged against section 15 of the issue.

## Summary

| ID | Verdict | Final severity | Duplicate of | Note |
|---|---|---|---|---|
| OWN-001 | REPRODUCED | P0 (classification); no backend consumes it | root cause shared with CF-002, DIFF-001, CC-003 | callee reads not ordered against release |
| CF-002 | REPRODUCED (same defect) | P0 | OWN-001 | not an independent finding |
| DIFF-001 | REPRODUCED (same defect) | P0 | OWN-001 | adds the 8.7% corpus frequency; no new root cause |
| CC-003 | REPRODUCED (same defect) | P0 (was P1) | OWN-001 | sync_variant is OWN-001 verbatim |
| VER-001 | REPRODUCED, DIFFERENT root cause | P1 | not a duplicate (co-triggered by OWN-001) | model releases at scope end, never evaluates the plan |
| OWN-002 | REPRODUCED | P0 | TR-001 (same code), ARCH-001 case (c) | `planWithin` first-match |
| TR-001 | REPRODUCED | P0 | OWN-002 | adds `cohortOf` (regions) and `typedEligible` |
| ST-001 | REPRODUCED | P0 | none | stale bytes leak and a bounds panic disappears |
| ST-002 | REPRODUCED | P0 | none | recovered panic corrupts the previous entry |
| ST-005 | REPRODUCED | P0 | none | zero-length buffer becomes nil |
| ST-003 | REPRODUCED | P1 (arguably P2) | none | nil-receiver panic order |
| ST-004 | REPRODUCED | P1 | none | reflect/unsafe readers of a slot |
| TR-002 | REPRODUCED | P2 (was P1) | none | loud build failure, but golife exits 0 |
| TR-003 | REPRODUCED | P1 for the silent form, P2 for the build failure | none | shadowed `cap` |
| TR-005 | REPRODUCED | P1 for the silent form, P2 for the other two | none | edit overlap |
| RT-001 | REPRODUCED, DIFFERENT severity | P2 (was P1) | none | retention bounded to one iteration |
| RT-002 | REPRODUCED | P1 | none | retention scales with recursion depth |
| MUT-001 | REPRODUCED, DIFFERENT explanation | P2 | none | the two "independent" guards are one |
| FM-001 | REPRODUCED | P1 | none | legacy engine accepts `go f(buf)` / `defer f(buf)` |
| FM-002 | REPRODUCED | P1 | none | `&(buf[0])` |
| ARCH-001 | PARTLY REPRODUCED | (b) P2, (c) P0 via OWN-002, (a) refuted | (c) = OWN-002 | see section 3 |
| BASE-H01 | REPRODUCED for the one-line case | P2 | same root cause as ARCH-001 (b) | native plan binding |
| FM-007 | DIFFERENT | P3 | same root cause as ARCH-001 (b) | the two-files half is unreachable |

New observation (not in any report): `golife run -shadow=native` prints "Analysis complete - no violations observed" when the program
ends through `os.Exit`. See the end of section 1.

## 1. OWN-001 / CF-002 / DIFF-001 / CC-003 / VER-001

**My variant** (`REPRO-OWN-001/mine`): a straight-line function writes `b[0..3]`, then `return sum(b)` where `sum` is a separate function
that ranges over `b`. `analyse` prints `decision candidate, unique transfer`, `lifetime_safety=proven`, and
`release after *t5 = 4:byte (write_through) in repro_own001.work @main.go:18:3`, which is before the `sum(b)` call on line 19.
`golife run -shadow=native` reports:

    ALLOY EVENT: 6 0 release 1 main.go:18
    ALLOY EVENT: 7 0 access_after_release 1 main.go:19
    ALLOY EVENT: 8 0 access_after_release 1 main.go:7
    ALLOY LIFETIME VIOLATION: use_after_free - access to freed object #1 (allocated at main.go:14; released at main.go:18; accessed at main.go:19 ...

The author's `OWN-001/sync_callee`, `goroutine_chain` and `slice_literal` also show `candidate` with the release before the callee read.
A control in the same fixture, `use(b); b[1] = 2` (function `g`), places the release after the later write, so the defect is exactly
"callee accesses are not ordered".

**Root cause**: confirmed in kind. The accesses made by a synchronous callee are in the trace but belong to another function, so
`releasePoints` (check.go:958) only orders the terminal function's own accesses. OWN-001 pins `stepCall` (trace.go ~520-570) as the cause;
DIFF-001 pins `check.go:870-905` and `1002-1010`. These are two descriptions of the same missing access at the call site. I did not need to
choose between them to reproduce.

**Duplicates**: OWN-001, CF-002, DIFF-001 and CC-003 (both its `sync_variant` and, by its own text, the goroutine form) are one defect.
CF-002 adds nothing but a loop framing and its reproducers are OWN-001's. CC-003's "root cause: not established" is answered by OWN-001.
Count them once.

**Severity**: section 15 P0 lists "a live allocation is incorrectly classified as reclaimable", which this is. No backend consumes the
`candidate` plans today (the author's note, which holds: `reuse` takes `reclaim` loop plans), so there is no output corruption now.
Keep P0 as a classification defect, but the fix is a gate on any future consumer and on `coverage`/`depclass` headline numbers, not an
emergency on the rewriting path.

**VER-001 is a different root cause.** My variant (`REPRO-VER-001/main.go`, callee does four loads, no loop, no `fmt`):

    verification model_checked: bounded model checker sound and complete within bounds for modelled allocation
    decision  candidate, unique transfer
    release   after *t5 = 4:byte (write_through) in gen.main @main.go:14:5
    model_check sound=true complete=true violations=0 unsupported=0
    ... golife verify -differential:  model: []   DIFFERENTIAL VERIFICATION FAILED
      [native_violation_unpredicted] native observed access_after_release; the model predicted none and declared no gap

Adding a loop in the callee makes the model report `model_unsupported`, so the label depends on the program staying inside the model's subset.
Code reading confirms the mechanism: `internal/model/frontend/frontend.go:561-571` emits an `OpRelease` for every local object at function end,
not at the analyser's release point, and `internal/lifetime/modelcheck.go:136-177` attaches the label by `basename:line`. So the model would
also say "checked" for any other wrong release point the analyser produced. OWN-001 is merely the trigger. Final P1 (a mandatory proof
obligation is presented as satisfied, section 15 P1 "trusted assumption presented as an inferred fact"). Fix is independent of OWN-001's fix.

**Regression fixture shape (OWN-001)**: `internal/lifetime` golden: allocate, write, pass to a reading callee, assert either `unknown` or a
release after the call; three variants (named callee, callee that spawns a goroutine, unbound composite literal passed directly). Also assert
that `use(b); b[1]=2` still releases after the write. **VER-001**: fixture where the analyser release precedes an access and the model
sees no unsupported construct; expect `verification` is not `model_checked`.

**Extra observation.** `REPRO-OWN-001/osexit` is the same defect with `os.Exit(f() - 1)` as the last statement (exit status 0).
`golife run -shadow=native` prints `Analysis complete - no violations observed in instrumented execution`; the control
`REPRO-OWN-001/osexit_control` (identical but `println(f())`) reports 4 violations. The verifier's events are lost when the program
exits through `os.Exit`, and the report says "clean". Candidate P1 (a verifier silently reports clean). Not investigated further;
root cause is probably the event flush not running. Needs its own ID.

## 2. OWN-002 / TR-001 (plan-to-AST binding by source position)

Same defect, same code: `planWithin` (`internal/reuse/reuse.go:971-987`, first plan whose position lies in the call range), also reached by
`typedEligible` (typed.go:281) and, with the same loop shape, `cohortOf` (reuse.go:1006-1025).

**My variant** (`REPRO-OWN-002/mine`): `Feed[S Sink]`, retaining instantiation (`*Store`) called first, benign (`*Count`) second:

    TRANSFORMED main.go:17:15 in Feed (line): buffer reused across iterations
    original  a  b  c  294        rewritten  c  c  c  294        RESULT: DIFFERENT

Author's `OWN-002/generic_bytes` (`[[1 0 0 0] ...]` becomes `[[3 0 0 0] ...]`), `OWN-002/generic_typed -typed` (`r0 r1 r2` becomes empty
lines), `TR-001/byte_plan_first`, `TR-001/typed -typed` (`1 2 3` becomes `0 0 0`) and `TR-001/regions -regions` all reproduce.
Nested allocation (`b := make([]byte, size(make([]byte, 4)))`, `REPRO-ARCH-001/nested`) reproduces too: `[[1 0 0 0] [2 0 0 0] [3 0 0 0]]`
becomes `[[3 0 0 0] [3 0 0 0] [3 0 0 0]]`. Swapping call order does not change the result, so it is not an ordering accident.

Severity P0 confirmed (silent output change). Plan engine is strictly less safe than `-engine=legacy` here, as TR-001 says.
Fixture shape: for every backend (`buffer`, `-typed`, `-regions`) a generic function with one retaining and one benign instantiation, in both
call orders, plus the nested-`make` program; assert `REJECTED` and identical output. Fix: reduce over all plans in range and require all to be
eligible, and require exactly one plan per non-generic allocation.

## 3. ARCH-001 and BASE-H01 (plan-to-allocation binding)

Hypothesis: binding is keyed by `basename:line`. Four sub-cases, tested separately:

| Case | Stage | Result |
|---|---|---|
| (a) two same-named files in different packages | reuse | NOT REPRODUCED. `planWithin` compares the full path. `REPRO-ARCH-001/samename_reuse` (`util.go:8` in both packages, one retains): the retaining site is `REJECTED`, the other `TRANSFORMED`, outputs identical |
| (a) same | native / model | NOT REACHABLE. `golife run -shadow=native ./...` fails with `single package support only`; `analyse ./...` marks the model `requires exactly one root package`. Within one package basenames are unique |
| (b) two allocations on one line | reuse (buffer) | NOT REPRODUCED. positions carry the column; `a := make(..); b := make(..)` with only `b` escaping rejects `b`, rewrites `a`, output identical (`REPRO-ARCH-001/oneline`). The tuple form `a, b := make(..), make(..)` is declined outright |
| (b) same | native plan | REPRODUCED, see below |
| (b) same | model label | both sites receive `model_checked` from one line key; a model violation on the line would also hit both (conservative) |
| (c) nested allocation in a `make` argument | reuse | REPRODUCED, this is OWN-002 (section 2) |

**Native binding, two allocations on one line** (`REPRO-ARCH-001/native_oneline`):
`a := make([]byte, 4); b := make([]byte, 4)`, `a` is read by a callee after its release point (OWN-001), `b` is clean. `golife run -shadow=native -plan=analyser`:

    ALLOY EVENT: 4 0 release 1 main.go:9
    ALLOY EVENT: 9 0 duplicate_release 1 main.go:12
    ALLOY LIFETIME VIOLATION: double_release - duplicate release of object #1 ... first released at main.go:9; released again at main.go:12
    ALLOY LIFETIME VIOLATION: outstanding_release - allocation #2 from main.go:8 was never released

The analyser planned the release at line 12 for allocation #2 (`b`), but native applied both plans to object #1. `b` is reported as never released,
and `a` is charged with a double release. With the roles reversed (`native_oneline_rev`), `verify -differential` prints `Matched allocation
sites: 1` for two sites. Root cause: `nativetransform.indexPlan` keys plans by `AllocLine` only (`transform.go:1885-1893`) and `bindPlan`
(`transform.go:1896+`) attaches every plan on that line to the variable the statement defines. The `Ambiguous` counter it has did not fire.

Direction of the error: spurious and misattributed violations, not a false clean. I did not find a construction where the wrong binding hides a
real violation (it would need the wrongly bound release to be safe and the true one unsafe). So the verifier does not silently
pass here, and I rate case (b) P2, to be raised to P1 if a false-clean is built. ARCH-001's own "P1 if confirmed" holds only for case (c), which
is OWN-002.

**BASE-H01**: REPRODUCED for "two statements on one line" (the LIMITATIONS.md:214 statement is accurate and understated: the failure is a
wrong object, not just a wrong statement). The "plan point inside a compound statement header" half was not tested.

**FM-007**: same root cause as ARCH-001 (b) on the model side (`modelcheck.go:44-54` `posKey`). The "two same-named files" half is unreachable (model needs one
root package). The "two sites on a line" half exists but fails closed for violations and over-labels for `model_checked` (both sites were
already modelled in my `model_oneline` test). Final P3, duplicate of ARCH-001 (b).

Fixture shape: native test with two allocations on one line and one unsafe release; assert `plan_ambiguous` is incremented and neither is
validated. Recommended fix as in ARCH-001: a typed allocation key (file path, line, column) and fail closed on ambiguity.

## 4. Storage (ST-001..ST-005)

All five reproduce with the author's fixture and with my own variant. Own variants: `REPRO-ST-00N/mine`.

- **ST-001** (P0 confirmed). `Ring.Store(1,"SECRET-TOKEN")` then `Store(1,"ok")`, reader does `e[:len(e)+3]` under `recover`.
  Original `"bounds-panic"`, rewritten `"okCRE"`. Leaks bytes of the previous value and removes a panic. LIMITATIONS.md:699 documents the
  explicit-upper-bound reslice as observable for the buffer path, so the slot path is missing a rule the project already accepts as necessary.
  Likelihood low but severity by section 15 definition is P0. Root cause `slots.go:141` (capacity kept) confirmed by the output.
- **ST-002** (P0). `Put` copies into `e`, calls `validate(e)` which lower-cases in place then panics for entries starting with `!`; the caller recovers.
  Original second `Get` prints `abcdef`, rewritten `!xydef`. P0 confirmed (a failed update corrupts a live entry).
- **ST-003** (P1). Author's fixture: effect count `5` versus `4`. Narrow (nil receiver plus recover); a valid program differing, so P1 at the
  lowest, arguably P2. No own variant.
- **ST-004** (P1). Own variant reads the old entry through `reflect...Bytes()` and through an `unsafe` header copy; original `aaaa aaaa`, rewritten
  `bbbb bbbb`. Confirmed. The unsafe copy is a header read that the analysis already treats as a surviving reader when written as plain Go
  (`keep := s.ents[0]` declines); only the reflect/unsafe route escapes it.
- **ST-005** (P0). Own variant: two `make([]byte, n)` with `n == 0` and `x == nil`/`y == nil` tests. Original `0`, rewritten `22` (`-regions`).
  LIMITATIONS.md:699 lists nil comparison as an observed change, so the region path ignores a documented rule. P0 confirmed.

Fixture shape: one differential fixture per bullet with a recovered panic or `== nil` observer; the harness already compares stdout and exit.

## 5. Transformations (TR-002, TR-003, TR-005) and runtime (RT-001, RT-002)

- **TR-002**: reproduced (`alloyReuseMaxRetain redeclared in this block`, golife exit 0, both sites `TRANSFORMED`). Challenge: the failure
  is at build time with a precise message and no behaviour change, so section 15 P2 (limitation), not P1. It does make the feature unusable
  on any package with two transformed files.
- **TR-003**: my own variant (`REPRO-TR-003/mine`: package-level `func cap([]byte) int { return 1<<20 }`, loop with varying size) gives original
  `12`, rewritten exit 2 (panic). Author's `local_cap` fails to build. Silent form is P1 (very contrived shadowing; by the letter of section 15 a
  valid program changes behaviour), build-failure form P2. I tried `len` shadowing as well: no change, the rewrite does not depend on it there.
- **TR-005**: all three reproduce. `growth_with_make` aborts the whole run (`formatting rewritten source: 33:2: expected ';', found row`),
  `growth_with_slot` reports two transformed and does not build (`undefined: lineBytes`), `growth_with_slot_shadowed_global` builds and prints
  `462 308 8 371` against `458 303 0 366`. Silent form P1; others P2 (loud).
- **RT-001**: reproduced (`96, 120, 56` MiB against `96, 96, 32`; typed slice `32, 32` against `0, 0`). Challenge: the extra retention is exactly one
  previous iteration's graph, i.e. what a hand-written hoisted variable would retain. It is a bounded delay of reclamation, not
  growth. Section 15 P1 says "unbounded retention"; this is not unbounded. P2, with the caveat that `MaxRetain` is described as the bound and does not
  cover referents. Both fixtures need the non-default `-typed` flag.
- **RT-002**: reproduced, own variant `REPRO-RT-002/mine` (61 recursive frames, a 512 KiB scratch buffer per frame, dead before the recursive call).
  Original peak `0` MiB at the leaf, rewritten `30` MiB. Retention is depth times the per-site buffer, and depth is input-controlled. P1 stands.
  Fixture shape: a recursion depth test asserting retained heap at the leaf stays under a constant.

## 6. MUT-001 (`deferred_use` blocker)

Reproduced in a throwaway worktree: `addBlocker` returns early for `deferred_use` (M02). With `MUT-corpus/defer_fn` the baseline gives
`decision unknown, deferred_use`; the mutant gives `decision candidate, unique transfer` and `golife run -shadow=native -plan=analyser` reports
`use_after_free ... released at main.go:32; accessed at main.go:19`. `go test -p 1` on `internal/flow`, `internal/effects`, `internal/lifetime`,
`internal/reclaim` and `internal/iterlife` all pass with the mutant (I did not run `cmd/golife` tests; the report's claim of a clean full suite is
therefore confirmed only for these packages). The only unit test naming `deferred_use` is the `iterlife` rule, which is a separate check.

**DIFFERENT explanation.** The report says the survival is because "two independent mechanisms guard the same hazard" (the blocker and
`no_deferred_or_panic_use`). They are not independent: `check.go:114` reads `tr.Blockers` for `deferred_use`, the same list the mutant empties. Baseline
output shows both reasons together (`no_blockers` and `no_deferred_or_panic_use`) because both derive from one blocker record. One missing record
therefore defeats both, and M13 survives only because it duplicates M02. Remediation is the same (a negative test per blocker kind) but the
framing "defence in depth is untested" overstates the defence. P2 stands; there is no defect at HEAD.

## 7. FM-001 / FM-002 (legacy reuse engine)

My variants (`REPRO-FM-001/{go,defer,paren}`), engine `plan` against `legacy`:

| Variant | stock | `-engine=plan` | `-engine=legacy` |
|---|---|---|---|
| `go show(buf, ...)` with a gate channel | `aaa bbb ccc` (order varies) | REJECTED `goroutine_argument` | TRANSFORMED, `ccc ccc ccc` |
| `defer note(buf)` in a loop | `x2 x1 x0` | REJECTED `deferred_use` | TRANSFORMED, `x2 x2 x2` |
| `ptrs = append(ptrs, &(row[1]))` | `ABC` | REJECTED `alias_stored` | TRANSFORMED, `CCC` |

`golife coverage -transform -dir REPRO-FM-001/defer .` prints `transformed sites=1`, so coverage counts the corrupting rewrite as transformed
(`coverage.go:372-374` calls `reuse.Transform` with the legacy defaults). Both findings reproduce; root causes (ancestor check only covers `FuncLit`;
no unparenthesise before the `&` test at reuse.go:664-671) are consistent with the output but I did not step through `useOK`.
Severity: P1 (non-default engine and the coverage path, a rewrite that changes output in an opt-in engine marked for deletion). If `coverage -transform` were
ever used to produce code, P0. Fixture: add both programs plus the paren variant to the `-engine=legacy` differential test; assert REJECTED or
equal output. Simplest remediation is the one the report offers: delete the legacy engine and make `coverage` use the plan engine.

## 8. Not done

- ST-003 only with the author's fixture; ST-001..ST-005 flag lists as in the README.
- Slots/growth with two allocations on one line, typed reuse with two on one line: not run (the reports say these fail closed; reading
  `slotPlanFor` confirms the "several slot stores on one line" decline, which uses a file and line match).
- OWN-003, OWN-004 and other hypotheses were out of scope.
