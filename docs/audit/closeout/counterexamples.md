# Closeout findings: open counterexamples and partially met criteria (#92)

Baseline: origin/main 1f7260d, go1.27.5 linux/amd64, GOMAXPROCS=4. Reviewer changed no implementation. Fixtures: `docs/audit/closeout/testdata/<ID>/`. Harness: `docs/audit/testdata/_storage-transform-runtime-harness.sh <dir> [golife reuse flags]`. NATIVE-OPAQUE-001 is out of scope.

## 1. Open counterexamples re-run at 1f7260d

| ID | Status at baseline | Recommendation | Where |
|---|---|---|---|
| CF-004 | Not reproduced in the forms tried (three hazard shapes, two controls); evidence, not a proof (see §2) | (iii) plus a positive-control regression (existing behaviour) | fixtures `CF-004/` |
| RT-001 | Reproduces only in a reduced fixture; audit fixtures are now declined | (ii) known-defect test | `RT-001/typed_slice_min` |
| RT-003 | Reproduces unchanged | (i) apply the stack filter to the byte path | `cmd/golife/reuse.go:~140`, `internal/reuse` byte site decision |
| TR-004 | Reproduces, and now under default `-typed` | (i) decline loop-local types | `internal/reuse/typed.go` (`typedEligible`) |
| TR-006 | Reproduces for any cgo package whose loop has no cgo call | (i) decline cgo packages | `internal/reuse/reuse.go` per-package gate near `shadowedInEdits` (l.555) |
| CC-011 | Structural defect remains, no live wrong decision | (iii), closed by B3 | `internal/lifetime/modelcheck.go:~134` |

### RT-001 (typed reuse retains the previous object graph)
Audit fixtures at 1f7260d (both now harmless, but only because the fixture itself changed):

    typed_record -typed -trust-decoders: REJECTED main.go:27:3 in serve (r): retained_across_unproven_call: a call to runtime.GC ...  RESULT: identical
    typed_slice  -typed:                 REJECTED main.go:42:3 in serve (items): retained_across_unproven_call: a call to runtime.GC ... RESULT: identical

The decode loop is also declined by the RT-002 fix (`TestReuseTypedEndToEnd`: `json.Unmarshal` loops are declined even with `-trust-decoders`). So the audit reproducers silently stopped being reproducers. Reduced fixture (`typed_slice_min`: no GC, channel, or unproven call in the loop; GC from `main` while `serve` sleeps-blocked):

    TRANSFORMED main.go:37:3 in serve (items)
    original   heap MiB while idle: 0 0 0
    rewritten  heap MiB while idle: 32 32 32     RESULT: DIFFERENT

Invariant: reuse must not extend the lifetime of objects reachable from the previous iteration beyond the iteration (retention bound `MaxRetain` limits the array, not its referents). Expected: idle heap equals stock. A record variant with a stack-resident `&Rec{}` does not retain (the compiler's liveness drops the hoisted stack variable), so the exposure is typed slices (heap backing array) and, if reachable, records the compiler places on the heap.
Impact is memory only, bounded to one iteration: P2.
Recommendation (ii). Cheap containment (decline pointer-containing element types) removes the purpose of `-typed`, so it is not cheap. Test sketch (in `cmd/golife`, built from the fixture, asserts the CORRECT behaviour):

    func TestKnownDefectRT001TypedSliceRetention(t *testing.T) {
        if os.Getenv("ALLOY_KNOWN_DEFECTS") == "" {
            t.Skip("KNOWN DEFECT RT-001 (#92 closeout): typed reuse keeps the previous iteration's referents reachable; follow-up: B-backlog typed retention contract. Set ALLOY_KNOWN_DEFECTS=1 to reproduce.")
        }
        // golife reuse -typed -out, build orig and overlay, run both;
        // require every "heap MiB while idle" value of the rewrite <= original + 1.
    }

### RT-003 (byte reuse turns a stack allocation into a heap one)
    TRANSFORMED main.go:22:14 in work (buf): buffer reused across iterations
    original mallocs per call: 0   bytes per call: 0
    rewritten mallocs per call: 1.00002   bytes per call: 64     RESULT: DIFFERENT
Invariant: a transformation must not add heap work the stock compiler did not do. Recommendation (i). The typed path already has the filter (`StackAllocated`, `internal/reuse/typed.go:174`, built in `cmd/golife/reuse.go:140-157` from `coverage.CompilerHeapPositions`), but it is built only under `-typed`. Build it for every reuse run and apply it to constant-length `make` in the byte, growth and slot paths; reason `the compiler already keeps this allocation off the heap` (existing string). Over-restriction: constant-size non-escaping buffers lose reuse, which gained nothing. Cost: one extra `go build -gcflags=-m` per run for non-`-typed` runs; the filter must run with the same `-tags`. Non-constant `make` is judged heap (as the typed comment already notes), so small variable-size makes the compiler stack-allocates (Go 1.25+) remain a residual false-gain case.

### TR-004 (loop-local type hoisted out of scope)
    docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/closeout/testdata/TR-004 -typed
    TRANSFORMED main.go:14:3 in localType (l): buffer reused across iterations
    0_main.go:8:15: undefined: Loc
    REWRITTEN PROGRAM DOES NOT BUILD
With a small `Loc` the default `-typed` declines (stack filter), so the audit's `-typed-escape=false` hid that any heap-sized loop-local type is exposed. Invariant: TRANSFORMED implies the output compiles and behaves identically. Failure is loud, not a miscompile. Recommendation (i): in `typedEligible`, decline when the allocated type, or an element, field or type argument of it, is a named type whose declaration lies inside the loop body (not in scope at the hoist point). Reason `local_type_declared_in_loop`. Over-restriction: loops declaring types in their body; types declared before the loop are untouched (`HiddenReferences` in `typed_test.go:306` keeps working). Also visible: `golife reuse` exits 0 after printing TRANSFORMED for a program that does not build (B10).

### TR-006 (cgo)
Audit fixture at 1f7260d is now declined (`retained_across_unproven_call: ... t._cgo_runtime_cgocall`), because the loop calls C. A cgo package with a pure-Go loop is still falsely TRANSFORMED; the control without cgo shows the rewrite taking effect:

    TR-006/cgo            TRANSFORMED ...:18:14   rewritten "mallocs: 0"  (== original; rewrite ignored)
    TR-006/control_no_cgo TRANSFORMED ...:14:14   rewritten "mallocs: 1"  (original 0)
The overlay replaces a go-build cache path (`.../<hash>-d`), which the compiler ignores. Invariant: TRANSFORMED means the rewrite is in the built program. Recommendation (i): decline every site in a package that imports "C" (cgo) with reason `cgo_package_overlay_unsupported`; detect with `pkg.CompiledGoFiles` not matching `GoFiles` / any file importing "C". Over-restriction: all reuse in cgo packages (none currently possible in practice). A fix that overlays the cgo-processed source is separate work.

### CC-011 (model violation discarded when anything is unsupported)
Still true in code (`modelcheck.go:134-146`, `case len(rep.Unsupported) > 0` precedes the violation case). At 1f7260d:

    REPRO-CC-003/sync_callee: decision candidate, unique transfer; verification model_unsupported; model_check violations=1 unsupported=1
    CC-001, REPRO-CC-002: decision unknown (fixed by #108/#110)
The remaining violation is the model's own scope-end release; the analyser's release (after `sum(b)`) is correct. I found no fixture where a real violation is hidden. Candidates still print `model_unsupported` rather than `model_checked`, so the label is not overstated. Recommendation (iii): keep deferred to B3 (model evaluates `SiteReport.Releases`); a known-defect test cannot assert a correct behaviour until that exists. Downgrading on violation now breaks `TestClosureSpawnCandidate` (decision.md l.31), so a cheap containment is not available.

## 2. CF-004: runtime.Goexit with deferred readers

Result: **Not reproduced** in the forms tried (three hazard shapes and two controls). This is evidence, not a proof. All five fixtures run through analyse, reuse (`-typed -typed-escape=false -growth -slots -regions`), reclaim, native and `verify -differential`.

| Fixture | analyse / reclaim | reuse | native shadow | verify -differential |
|---|---|---|---|---|
| unsafe_order (Done runs before deferred reader) | all sites `unknown`: `closure_capture_escape`, `deferred_use` | 0 sites | `unsynchronized_release` (G1 access main.go:20 not ordered before release main.go:27) | native `unordered_release`; model `access_after_release` |
| safe_order (control) | `unknown` | 0 sites | clean | model and native agree |
| goexit_helper (control) | `unknown` | 0 sites | clean | n/a |
| defer_arg_loop (deferred call argument, loop) | `unknown: deferred_use` | `REJECTED ... plan declines: unsupported_control_flow/deferred_use (alias passed to a deferred call)` | 3 x `access_after_release` | native `use_after_free` x3 |
| released_reader (single goroutine) | `unknown` | 0 sites | `outstanding_release` (a release skipped by Goexit; conservative false alarm) | n/a |

Nothing in the source handles `Goexit` (`grep Goexit` in non-test Go: none). Safety is by the blanket `deferred_use` blocker (`internal/flow/trace.go:294`, `internal/iterlife/iterlife.go:305`), which covers Goexit, panic and normal return alike. Residual: the native shadow does not defer its release, so a Goexit leaves it unreleased and reports `outstanding_release` (fail-closed, noisy). Positive controls `safe_order` and `goexit_helper` are worth a permanent test to pin the blocker; they pass today.

`panic_cleanup` reporting: it is a constant string in `PendingChecks` (`internal/lifetime/lifetime.go:48,51`), attached to every deterministic candidate and region candidate and printed as `pending   panic_cleanup, lowered_pointer_liveness` (text), `pending_checks` (JSON) and `[... static pending]` (reclaim). No code discharges it. The same sites print `properties lifetime_safety=proven ...` above it. Iteration candidates carry only `transformation_backend_checks` (`lifetime.go:45`), and `golife reuse` output shows `analyser: iteration_candidate` with no pending list, so a transformed reuse site does not display the panic obligation. Recommendation (iii): state in docs that the obligation is never discharged and that `deferred_use`/`panic_escape` blockers are the actual protection; add `panic_cleanup` to the `reuse` per-site assumptions line (reporting task, not a safety fix).

## 3. Contract regression coverage

Existing tests: `internal/reuse/audit_test.go` `TestAuditFixturesKeepBehaviour` (fixture dirs under `internal/reuse/testdata/audit`, configs plan, legacy, typed, regions, legacy+regions, growth, growth+slots), `typed_test.go`, `growth_test.go`, `slots_test.go` (`TestSlotAuditRegressions`, fixtures `testdata/slots_audit`), `region_test.go`, `cmd/golife/reuse_*_test.go`.

| Transformation | Generics | Multi-file | Shadowed predeclared | Local types | cgo | Composed passes |
|---|---|---|---|---|---|---|
| byte reuse (plan) | `own002_generic_bytes`, `own002_generic_benign`, `rt002_generic`, `tr001_byte_plan_first` | `tr002_two_files` (plan, legacy) | `tr003_pkg_cap`, `tr003_pkg_cap_varying`, `tr003_local_cap` (cap only) | none | none | none |
| -typed | `own002_generic_typed`, `tr001_typed` | none | none (probe below) | `HiddenReferences` declares `holder` before the loop only; loop-local type: none | none | none |
| -growth | none | none | none | none | none | `tr005_growth_with_make`, `tr005_growth_with_slot(_global)` (growth+slots overlap only) |
| -slots | none | none | none | none | none | as above |
| -regions | none | none | none | none | none | `tr001_regions`, `st005_regions_nil(_mine)` (regions alone) |

Gaps: (a) no cgo test at all (TR-006); (b) no loop-local type test (TR-004); (c) generics, multi-file and shadowing exist only for byte reuse and, for generics, typed; growth, slots and regions have none; (d) shadowing covers `cap` only although the guard is shared (`shadowedInEdits`, `reuse.go:555`); (e) no test composes typed with growth, slots or regions, or runs the combined flag set end to end. Ad hoc probes at 1f7260d with `-typed -typed-escape=false -growth -slots` and a package-level redeclaration of `len`, `cap`, `copy`, `nil`, `clear`, `new` (and `make`): `cap` and `nil` decline with the shadow reason, the others transform, and all outputs stay identical. So behaviour is correct today but unpinned. Recommended new tests (fixtures to add in the fix phase): generic+multifile+shadow variants per pass in `audit_test.go` with configs `typed`, `growth`, `growth+slots`, `regions`; a `composed` config enabling every Option; TR-004 and TR-006 as declined-site assertions once contained.

## 4. Seeded incorrect decisions (VER-005)

Caught today:
- Analyser release plans, same-function: `TestNativeValidatesAnalyserReleasePlan` (`-plan-mutate=before`, access after logical release with locations), `TestDifferentialFlagsInvalidatedPlan` (verify fails), `TestNativeAdversarialDetection`, `TestVerifyEmitsReplayableFixture`.
- Reclaim, region, typed plans: `TestNativeVerifiesReclamationPlans` (`early`, `force`), `TestNativeVerifiesRegionPlans`, `TestNativeVerifiesTypedPlans`.
- Typed rewrites: `TestSeededTypedFaultsAreDetected` (seven faults: force_lifetime, no_field_clear, no_reset, no_buffer_clear, uncapped, keep_nil_checked, reuse_empty), each detected by differential output.
- Slots and appends: `TestSeededRetirementIsDetectedAtTheSurvivingReader`, `TestSeededIncorrectGenerationRetirementIsDetected`, `TestSeededWrongInPlaceAssumptionIsDetected`.
- Analyser mutants: `TestMutantsUnknown`, `TestReleaseNotBeforeSynchronousCalleeRead`, `TestModelCheckedNotAwardedForOtherReleasePoint` (`internal/lifetime`); `TestMetamorphic` and the generated corpus in `internal/audit/difftest` (opt-in via env, not default CI).

Not covered: cross-function plans, the hard target (`TestNativeAmbiguousPlanIsAGap` pins that they are reported as a gap and excluded, `transform.go:1902`; no seeded wrong cross-function release is detected, B4); the model never evaluates the analyser's release (B3); seeded faults for byte reuse (`-plan-mutate` shapes only for reclaim `early/force`), growth preallocation, region slab sizing and the `-trust-*` assumptions; seeded mis-modelling inside the model checker itself; difftest mutation and metamorphic runs need env vars so CI does not run them.
