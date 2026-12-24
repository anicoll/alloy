# Remediation record (issue #92 §15)

Six fix PRs, one per root-cause cluster. Each fixer worked in its own worktree with TDD: fixtures that fail at the base revision, then a root-cause fix. A different agent verified each PR. The verifier reran the original reproducers, wrote bypass attacks, checked for over-restriction, and read the diff. A PR merged only on a VALID verdict, green CI and no conflicts. Defects went back to the fixer.

Verification reports are in [`remediation/verification/`](remediation/verification/). Attack programs are in [`remediation/verification/testdata/`](remediation/verification/testdata/). Finding IDs and final severities are in [findings.md](findings.md).

| PR | Cluster | Rounds | Final verdict | State |
|---|---|---|---|---|
| #110 | sync-model | 1 | VALID | Merged |
| #107 | slots | 2 | VALID | Merged |
| #111 | slots-foreign-store | 1 | VALID | Merged |
| #108 | release-point | 2 | VALID | Merged |
| #106 | native-verifier | 4 | VALID | Merged |
| #109 | reuse-rewrite | 5 | VALID | Merged |

Across the six PRs, four needed more than one round (#107, #108, #106, #109). The verifier of #107 found a new P0 (SLOT-FS-001, fixed in #111). The verifier of #106 found a new P1 (NATIVE-OPAQUE-001, open at consolidation, contained in the closeout by #125) and a false clean in the fix itself (N-1). The two most-iterated fixes, RT-002 and N-1, failed repeatedly while they enumerated routes. They stopped failing only when they were replaced by a proof (RT-002) or a blanket gap (N-1 reflect).

## 1. #110 sync-model (check, model)

Findings: CC-001, CC-002, CC-010, ARCH-002, FM-003, FM-004, VER-002. Report: [sync-model.md](remediation/verification/sync-model.md).

Fix:
- The `WaitGroup` join binds the `Done` to the spawned child: through the child's own parameter, exactly once on every return path, after the child's last access. The group covers exactly one goroutine, with spawn and `Add` outside loops. A parent `Done`, a `Done` in a helper, or a shared group fails closed.
- The model gets unbuffered rendezvous and a `deadlock` violation. `MaxSteps` and `MaxAlloc` are per schedule. `MaxGoroutines` counts goroutines created in a schedule, including main (default 4). `MaxChannelDepth` is the deepest capacity covered (default 1). Crossing a bound cuts that schedule and names it in `Verdict.Truncated`.
- Snapshots deep-copy objects, and the state hash covers every frame and channel buffer.

Round 1, VALID (all findings VERIFIED):
- The original reproducers CC-001, CC-002, REPRO-CC-001 and REPRO-CC-002 went from candidate on main to no candidate. CC-010 went from candidate to unknown or `model_violation`. REPRO-ARCH-002 now reports `sound=false complete=false` where main reported `sound=true complete=true`.
- Formal differential, 100k programs per run (main to PR): incomplete 8676 to 108, spurious 2077 to 0, missed 0 to 0. Residual: the harness generates cap-1 channels only. The remaining ~0.1% incomplete is reported honestly through `Verdict.Truncated`.
- 23 join attacks: no false clean. Two shapes (Goexit after a deferred `Done`, a recursive child) were candidates on main and are declined now.
- Known gap: only direct recursion in the child is caught, not mutual recursion through a helper. The helper's `Done` count is still checked, so the risk is low.

Cost: no previously valid site declined across 18 `waitgroup_*` and `channel_*` fixtures. Decisions that changed are true catches (`waitgroup_parent_done`, `waitgroup_partial_done*`, `channel_unbuffered_handshake`). Bench: none affected. Behaviour note from the PR: `TestTranslateClosureJoined` had passed vacuously (the spawn was dropped by FM-004). With the fix, captured-variable cells give a spurious `release_with_aliases`, which fails closed (finding "frontend captured cells").

## 2. #107 slots

Findings: ST-001, ST-002, ST-003, ST-004, CC-004. Reports: [slots.md](remediation/verification/slots.md) (round 1) and [slots-r2.md](remediation/verification/slots-r2.md) (round 2).

Round 1, NOT VALID. The original reproducers all passed, but the verifier attacked past the fix:

| Finding | Round 1 verdict | Bypass found |
|---|---|---|
| ST-001 | VERIFIED | none |
| ST-002 | NOT FIXED | `cannotPanic` missed three panic sources: range over a global slice that a callee nils (P1), nil-receiver value method (P2), `==` on uncomparable interface values (P3) |
| ST-003 | NOT FIXED | an embedded nil pointer (`type Outer struct{ *Inner }`): `nilGuards` guarded only `c != nil` (N1) |
| ST-004 | VERIFIED-WITH-RESIDUAL | an interior pointer to `unsafe.Pointer` (U1). The rule also over-restricted |
| CC-004 | NOT FIXED | method values (`wg.Go(c.Loop)`, `time.AfterFunc(0, c.Loop)`, reflect call) and a function value forwarded through an analysed helper (A2, A3): the `$bound` wrapper body was never scanned |

The verifier also measured over-restriction. `runtime.KeepAlive(&c)` in `bench/slotcache` tripped the reflect/unsafe rule, so the only eligible site was declined (main: 1 transformed, 6 rejected; PR: 0 and 7).

Round 2, VALID (all findings VERIFIED):
- ST-002 became a strict allow-list of one shape (builtin `copy` between two plain variables), which cannot panic. This is a containment, not a precise analysis.
- `nilGuards` covers every pointer link, including embedded paths.
- CC-004 seeds function values by default and follows `$bound` and `$thunk` bodies.
- `runtime.KeepAlive` is exempt from the reflect/unsafe rule. The verifier confirmed the exemption is harmless (W5).
- 36 new bypass attempts across `copy` overlap, function values in maps, channels, structs, generics, globals and `OnceFunc` all declined, or transformed with identical output where the code is synchronous (controls M0, M0b).
- Pre-existing defect found, outside the claimed scope: SLOT-FS-001. Fixed in #111.

Cost:
- `bench/slotcache`: 1 transformed site on main, 0 now (`Cache.Put` is declined because a call sits between `make` and store). `bench/eval-slots.sh` therefore no longer exercises the slot transformation; its "generated" variant is stock code.
- 11 slot sites remain in testdata (slotgen 7, `slot_reuse` 1, `slots_audit/st001_reslice_cap` 1, `native_slots/evict` 1, `native_slots/clean_replace` 1). Only the shape "make; `copy(d, plainVar)`; store" transforms.
- ST-001: a slot is reusable only by a value no longer than the previous one (cap equals len). The `slotProgram` allocation test went from 716 to 607 allocs instead of halving, and its threshold was relaxed to 10%.

## 3. #111 slots-foreign-store (SLOT-FS-001)

Report: [slots-foreign-store.md](remediation/verification/slots-foreign-store.md). A new P0 found by the #107 round-2 verifier and pre-existing at the pinned revision. Variant O8 (partial copy, longer `make`) was newly accepted by #107 and reached the same hole.

Fix: every replacing store into a container must be a fresh allocation owned by the analysis. One foreign store, or a whole-container assignment from a non-zero value, blocks every site of the container (`container_holds_foreign_storage`).

Round 1, VALID (VERIFIED, no new defects):
- O9 (output `"ZZZZZZZZ" "ZZZZZZZZ"` at base) and O8 are now declined.
- All 10 round-1 and 36 round-2 slot attacks rerun with no changed output. New foreign-store attacks (F1 to F11: pointer to the field, a second type sharing the container, method values, cross-package, `init`, `append`, map containers, `reflect`, `unsafe`) are all declined. `copy` into a slot element transforms with the same output, which is correct.
- Residual: a container with exported fields in a library package used from outside the analysed scope is not analysed (0 sites). It fails closed.

Cost: none. Slot sites are 11 before and after, with identical per-directory counts, and `bench/slotcache` stays at 0.

## 4. #108 release-point (flow, lifetime)

Findings: OWN-001 (with CF-002, DIFF-001, CC-003), VER-001, MUT-001. CC-011 deferred. Reports: [release-point.md](remediation/verification/release-point.md) and [release-point-r2.md](remediation/verification/release-point-r2.md).

Fix:
- `stepCall` records a `call_use` access at every synchronous call that passes the tracked value to a modelled callee.
- `model_checked` is awarded only when every release point is the allocating function's own scope end. Otherwise `model_scope_end_only`.
- `Verdict.Truncated` is surfaced in `ModelCheckReport`.

Round 1, NOT VALID. OWN-001 VERIFIED-WITH-RESIDUAL, VER-001 VERIFIED, MUT-001 VERIFIED (the test also passes at main, since it kills the mutant), CC-011 not assessed.
- Difftest oracle on 1500 programs (seeds 1000-1499, simple/ambiguous/concurrent): main unsafe=117, PR unsafe=0. More programs had candidates (1062 against 810), because releases moved later instead of being declined.
- About 60 attack shapes: static, nested, generic, variadic, struct, pointer-to-slice, method, cross-package callees were fixed. Interface calls, function values, closures, `append`, `reflect`, `fmt` and loops around the call were declined.
- Residual (a false clean, which blocked the merge): a synchronous callee that spawns a goroutine reading the value, with no join before return. It gave `release after spawn(...) (call_use)` and `use_after_free` under native.

Round 2, VALID:
- A new blocker `spawn_in_sync_callee` closed the round-1 residual. It was attacked directly, nested, generic, via methods, derived sub-slices, errgroup-style `Group.Go`, `wg.Go`, `time.AfterFunc`, and function parameters. No false clean was found. A joined spawn inside a callee is declined too (over-conservative).
- The tuple case (`a, b := make(...), make(...)`) is fixed on the analyser side. A same-line misattribution remains in the native shadow, belonging to the native cluster (ARCH-001(b)).

Cost:
- Site and decision counts on `cmd/demo`, `jsonparse`, `bytepipeline`, `compress`, `httpreq`, `cliparse` and `pprofparse` are identical to main (demo: 21 sites, 6 candidates). One release point moved (`worker.run` to `demo.consume`), which is correct.
- Difftest: 15 fewer candidates (1047 against 1062) because of the new blocker.
- `testdata/model_checked_join` and any candidate whose release is not at its allocator's scope end read `model_scope_end_only`, not `model_checked`.
- CI note: `TestNativeAdversarialDetection/channel_signal_class` failed under heavy load in the fixer's run. It is the BASE-008 flake, fixed in #106. Three `cmd/golife` tests that failed under load passed 9 of 9 runs in isolation.

## 5. #106 native-verifier

Findings: CC-005, CC-006, REPRO-001, VER-003, CC-009, BASE-008, N-1, N-2, N-3, N-4, ARCH-001(b) partial, CC-007/CC-008 visibility. Reports: [native-verifier.md](remediation/verification/native-verifier.md) (round 1), [native-verifier-r2.md](remediation/verification/native-verifier-r2.md), [native-verifier-r3.md](remediation/verification/native-verifier-r3.md), [native-verifier-r4.md](remediation/verification/native-verifier-r4.md).

Fix summary:
- Per-message channel clocks: the k-th stamped send pairs with the k-th receive, receive k precedes send k+cap, and close precedes a receive that sees it.
- `SyncRAcquire` and `SyncRRelease` for `RWMutex` readers.
- The report is a once-only function deferred from `main`, and `os.Exit` is rewritten through it. A run that ends without the sentinel is `Analysis FAILED`, never clean.
- `verify -differential -format=json` exits 1 when `ok=false`.
- A channel operand containing a call is evaluated once into a temporary.
- `channel_signal_class` now closes after `worker()` returns.
- `PlannedRelease.AllocCol`: plans bind by column.
- `sync.Once/Cond/Map/Pool`, `sync/atomic`, `TryLock` and `TryRLock`, `context` and `select` produce gaps. Any reflect import produces a run-level gap.

Round 1, NOT VALID:

| Finding | Verdict |
|---|---|
| CC-005 | VERIFIED-WITH-RESIDUAL (R-1, stamp window) |
| CC-006, REPRO-001, VER-003, CC-009 | VERIFIED |
| BASE-008 | VERIFIED-WITH-RESIDUAL (fixture edit only; the flake did not reproduce on main either, 15/15 stable) |
| ARCH-001(b) | VERIFIED-WITH-RESIDUAL (N-3) |
| CC-007/008 visibility | VERIFIED (`context.*` not listed; false-violation direction only) |

New defects:
- N-1, a false clean with no gap: receives the transformer does not recognise (`if <-ch > 0`, `1 + <-ch`, `f(<-ch)`) desynchronise the per-channel counters, so the k-th instrumented receive pairs with the wrong send.
- N-2: `TryLock` and `TryRLock` unmodelled and unflagged (false violation only).
- N-3: `a, b := make(...), make(...)` still bound b's release to a.
- N-4: directional channel parameters (`chan<- int`) keyed differently, giving a false violation.
- Exit-path attacks all held: `log.Fatal`, an `os.Exit` alias, `Goexit`, `panic` in main, `os.Exit` in a goroutine, `defer os.Exit(3)`. No false clean.

Round 2, NOT VALID. N-1 VERIFIED for every syntactic `<-ch` form (80 generated programs), N-2 through N-4 VERIFIED. One blocker: channel operations through `reflect.Value.{Send,Recv,TrySend,TryRecv}` and `reflect.Select` are not instrumented, not a static gap, and not caught by the run-time backstop (which fires only when a receive finds no stamped send). Four reproducers (`t2_S_refl`, `t2_S_reflsel`, `t1_R_reflrecv`, `t1_R_reflsel`) gave `viol=0 complete=true` on a violating program. The same result occurs at main, so it is not a regression, but it is the class N-1 claims to close fail-closed.

Round 3, NOT VALID. The fix added a static gap when a file imports reflect and a selector named `Send/Recv/TrySend/TryRecv/Close/Select` appears. It closed the four round-2 reproducers (now `complete=false`), and the new test is `TestNativeReflectChannelOpsAreGaps`. Two variants bypassed it with a false clean (`viol=0 gaps=0 complete=true`): a dot-imported `Select` (`. "reflect"`, bare `Select(...)`), and `MethodByName("Se"+"nd")` through `Call`. Name matching also over-restricted (`(*os.File).Close()` in a reflect-importing file triggered the gap).

Round 4, VALID. Per-method matching is deleted. Any file of the program that imports `reflect`, in any form (plain, aliased, dot, blank), produces one run-level gap, so the run is never complete. Fixtures `n1r3_v3b_dotselect` and `n1r3_v5_methodbyname`. The verifier confirmed every reflect attack from rounds 2 and 3 now reports the gap, and found no false clean when reaching reflect without importing it (`text/template` over a channel, `encoding/gob`, an `unsafe` channel cast, an iterator over a channel; a `go:linkname` call into reflect could not be built). Of 43 earlier attacks only the 7 that import reflect changed, each gaining the gap. Newly incomplete under native: `testdata/provenance` and several `testdata/slots_audit` and `native_sync` fixtures. The verifier's first verdict was NOT VALID only because the round-4 commit had not been pushed; it was pushed, CI passed on it, and the PR merged. Multi-file programs fail to build under the instrumenter (`__alloy_shadow redeclared`), as on main; this fails closed.

Cost:
- Over-restriction run over 95 testdata directories, main against PR (default plan): identical violation, complete and gap output, except for intended changes. `native_osexit/osexit` 0 to 2 violations (REPRO-001). `syscall_exit` complete to `report_missing` (`syscall.Exit` is not rewritten; fails closed). `native_sync/n1_*` new detections. `select_send` new gaps. `spawn_return_fork` one false violation removed. `panic_value` an empty report became `outstanding_release`. `native_reclaim_goroutine` 3 to 6 violation lines (duplicate `access_after_release` lines from range stamping, cosmetic).
- Programs that use `sync/atomic`, `sync.Once` and similar now read "Analysis incomplete" instead of "Analysis complete". Programs that import reflect are always incomplete under native.
- No positive-control fixture changed from complete and clean to incomplete except by a justified gap.

Residuals carried into LIMITATIONS and the backlog: R-1 (stamp window, theoretical), R-2 (range exit does not acquire close, false violation), a struct-field send false violation, NATIVE-OPAQUE-001 (contained in the closeout, #125), same-line tracker site ids, range-stamping duplicate lines, and no instrumentation of multi-package modules (a build failure on main too).

## 6. #109 reuse-rewrite

Findings: OWN-002 (with TR-001, ARCH-001(c)), ST-005, FM-001, FM-002, TR-002, TR-003, TR-005, RT-002. Reports: [reuse-rewrite.md](remediation/verification/reuse-rewrite.md) (round 1), [reuse-rewrite-r2.md](remediation/verification/reuse-rewrite-r2.md) (round 2), [reuse-rewrite-r4.md](remediation/verification/reuse-rewrite-r4.md) (round 4), [reuse-rewrite-r5.md](remediation/verification/reuse-rewrite-r5.md) (round 5). Round 3 was superseded by round 4 before it was verified on its own; the round-4 verifier reran every earlier attack. Attack programs: `reuse-rewrite-attacks`, `reuse-rewrite-r2-attacks`, `reuse-rewrite-r4-attacks` (rounds 3 and 4) and `reuse-rewrite-r5-attacks` under [`remediation/verification/testdata/`](remediation/verification/testdata/).

Fix summary:
- Plans bind by exact source position. A generic function is rewritten only if every instantiation's plan authorises it.
- Zero-length carve falls back to `make` (ST-005).
- The legacy engine rejects any use under `go` or `defer` and unparenthesises before the address test (FM-001, FM-002).
- The retention constant is named by file index (TR-002).
- A rewrite is declined for a whole file when its package redeclares a predeclared identifier it uses (TR-003), or when two passes edit overlapping source (TR-005).
- RT-002 is gated by a whole-loop re-entry proof (below).

Round 1, NOT VALID. Verified: OWN-002/TR-001/ARCH-001(c), ST-005, FM-001, FM-002, TR-003 (over-broad, fail-closed), TR-005 (over-broad, fail-closed), TR-002 (with residual). `TestAuditFixturesKeepBehaviour` fails 26 of 27 subtests at main and passes on the PR. NOT FIXED: RT-002 beyond static self-recursion. Six shapes still retained 1 MiB per active frame (101 MiB at depth 100 against 0): a package-level function variable, a callback argument, a method value, a self-call through an interface, a recursive closure, and explicit generic instantiation `walk[T](...)`. TR-002 residual: file names that sanitise alike collided. Integration with #107: a trial merge was clean and the reuse and slotgen tests passed.

Round 2, NOT VALID. TR-002 VERIFIED. RT-002, still an enumeration of recursion routes, had five false accepts, each retaining 101 MiB at depth 100:
1. A closure wrapper: `f = func(d int){ walk(d) }` in main, with the loop in `walk` calling `f`.
2. A method promoted through an embedded interface, treated as a static call.
3. Channel-driven re-entry: a worker goroutine calls `walk`. No call-graph cycle exists.
4. `reflect.ValueOf(T{}).MethodByName("Walk").Call(...)`.
5. A module path without a dot: `isStdlib` treated the user's own packages as the standard library.

Round 3 (fixer). Enumeration was abandoned. A proof replaced it: a site is accepted only if every call reachable from the loop cannot re-enter the enclosing function. Accepted calls are builtins and conversions, static calls into analysed code whose transitive callees contain no dynamic call, `go`, `defer`, `select` or channel operation and never reach the enclosing function, and calls to an allowlisted standard-library leaf package located under GOROOT. Anything else declines as `retained_across_unproven_call`. The round-2 reproducers became fixtures (`rt002v_*`), ten of which fail at the previous head. Cost: `typedreuse` 6 to 1, `compress` 1 to 0, `httpreq` 1 to 0.

Round 4, NOT VALID. To recover sites, the proof was narrowed to a window that excepted statements between the allocation and the buffer's last use. The fixer measured that the last-use statement itself cannot be excepted (a callee given the buffer can drop it and recurse: 51 MiB against 0, fixture `rt002w_passdown`), so it was kept in the window. The verifier then showed the last-use computation was unsound: scalars and aliases derived from the buffer (`n := len(buf)`, `b := int(buf[i])`, `x := buf`, `p := buf[10:]`) pushed the computed last use later than Go's real liveness, so an unproven re-entering call in the excepted region was admitted (101 MiB against 0, six variants). All 77 earlier attacks still behaved like stock.

Round 5, VALID. The window exception is reverted to the round-3 whole-loop proof, which covers the loop body, condition and post statement. The round-4 variants are fixtures (`rt002x_*`), and `rt002w_live_call` declines (safe in principle, not provable without a precise liveness analysis). The verifier reran all 127 earlier programs with output identical to stock Go and no retention above it, and wrote 21 new attacks (re-entry in the loop condition and post statement, deferred closures, `init`-time function variables, goroutine plus `WaitGroup`, method values on allowlisted standard-library types, `sort.Slice`, `fmt` operands with `String` methods, a user type behind `binary.ByteOrder`, type-parameter methods, a body-less `go:linkname`, and escapes after the loop). All declined or behaved like stock. It found no allowlisted standard-library package that can call back into user code. Code after the loop is outside the proof by design: the retaining variable is dead there, and re-entry after the loop retained nothing. Because #106 merged after the PR's last CI run, the merge of `main` and the PR head was built and tested locally before merging (`go test ./...` passes).

Cost:
- Bench with every flag (`-growth -typed -regions -trust-io-contract -trust-decoders`), transformed sites, main to PR: `reusebuf` 1 (unchanged), `appendgrow` 3 (unchanged), `bytepipeline` 0 (unchanged), `typedreuse` 6 to 1, `compress` 1 to 0, `httpreq` 1 to 0.
- After the fixes `compress` and `httpreq` have no transformable site, so their benchmark gains (about 2% and 6.6% CPU) no longer apply to generated code. `-trust-decoders` and `-trust-io-contract` no longer enable sites whose loop calls a decoder or interface writer.
- Fail-closed over-restriction accepted: TR-003 checks the whole package (one unrelated local `len` declines every rewrite in it). TR-005 declines a whole file when growth is combined with make or slot reuse.

## 7. Cost summary

| PR | Sites declined or lost | Benchmarks affected | Tests relaxed |
|---|---|---|---|
| #110 | none (18 fixtures compared) | none | `TestTranslateClosureJoined` input changed (it had passed vacuously) |
| #107 | `bench/slotcache` 1 to 0 | `eval-slots.sh` no longer exercises slot reuse | `slotProgram` allocation threshold relaxed to 10% |
| #111 | none (11 to 11) | none | none |
| #108 | none on demo and benches; `model_checked` becomes `model_scope_end_only` where the release is not at scope end | none | none |
| #106 | programs using `sync/atomic`, `sync.Once`, `TryLock`, `select`, `context` or reflect now read "incomplete" | none (verification only) | `channel_signal_class` fixture edited |
| #109 | `compress` 1 to 0, `httpreq` 1 to 0, `typedreuse` 6 to 1 | compress and httpreq lose their only transformable site | `cmd/golife/reuse_typed_test.go` expects `-trust-decoders` sites to decline |

After all fixes, no public workload meets the 10% CPU criterion ([performance.md](performance.md)): compress and httpreq have no transformable site, and neither has `slotcache`. Transformable sites remain only on workloads built for the pattern (`reusebuf` 1, `appendgrow` 3, `typedreuse` 1).

## 8. Prioritised backlog of open items

The backlog below is the consolidation-time record. Current dispositions of the #121 items are in §10.

**Follow-up issues (closeout, 2026-12-21).** Every open item is tracked in one of five GitHub issues:

| Issue | Workstream | Backlog items |
|---|---|---|
| #117 | A. Independent release-point verification | B3 (with CC-011), B4, B5, and the B1 residual: a runtime channel wrapper |
| #118 | B. Allocation identity and analysis architecture | B6, B7, B22, B25 |
| #119 | C. Independent performance and applicability evidence | B11, B12, B13, B24 |
| #120 | D. Adversarial differential verification | the generator for every flag, mutation gaps, seeded faults per transformation, hypotheses, scheduled stress runs |
| #121 | E. Remaining correctness and reporting remediation | B8 (RT-001 known defect), the B10 residuals, B14 to B18, B20, B21, B23, the `proven_safe` field name and the RT-003 build-cache residual |

Closed in the closeout: B1 (contained, #125), B9 (RT-003 contained, #122), the TR-004 and TR-006 parts of B10 (contained, #122), the `verify` build-failure exit status in B10 (#123), and B19 (#123). The `reuse` build-failure exit status in B10 is fixed in #121 (`TestReuseReportsBuildFailureB10`), as are two shadowing rewrite defects (`TestReuseShadowedNames`). The B2 slot was removed during consolidation.

Ordering is by risk to the guiding question (can Alloy wrongly conclude an allocation is safe to reclaim, replace, reset, transfer or reuse?), then by the cost of the fix. The "§15 response" column is the response the issue requires for that severity.

### P1

| # | Item | Impact | §15 response required (P1: establish scope, prevent unsupported conclusions, add regression coverage, correct analysis or documentation) |
|---|---|---|---|
| B1 | **Contained (#125).** NATIVE-OPAQUE-001: a channel handed to uninstrumented code (another package, stdlib, interface method, function value) is not tracked, so a false clean is possible. Present on main. | The native verifier is the only layer that contradicts cross-goroutine claims, and its "complete" label is then wrong. | **Scope:** any tracked channel crossing an uninstrumented boundary. **Prevent:** emit a gap (run incomplete) for a tracked channel argument to an uninstrumented callee, and for a channel stored in an interface or function value; the reflect-import gap already contains the reflect subclass. **Regression:** add a fixture for each route (stdlib helper, other package, interface method, function value) asserting `complete=false`, and a violating program asserting a violation. **Correct:** decide between static gaps (cheap) and a runtime channel wrapper (precise) and record it in LIMITATIONS. |

### P2

| # | Item | Quantified impact | §15 response (P2: document, quantify, create a prioritised task where justified) |
|---|---|---|---|
| B3 | CC-011 and VER-001 follow-up: the model does not evaluate the analyser's release point, and its violations are ignored whenever any construct is unsupported. | 99.2% of candidate sites were `model_unsupported` at baseline (8 of 1041 `model_checked`). `model_checked` now certifies scope-end release only. | Task: make the model consume `SiteReport.Releases`, then let a violation localised to the site's allocation downgrade the candidate. Needs `internal/model/frontend`. |
| B4 | VER-005: native excludes cross-function plans. | On `cmd/demo`: `plan_validated 0`, `plan_ambiguous 10`, 11 violations, six mislabelled. | Task: place the release in the callee for cross-function plans, and stop attributing scope-exit fallback violations to the analyser's plan. |
| B5 | DIFF-002: the model adds no verification on realistic programs. | 1033 of 1041 sites unsupported. | Task: model calls into the standard library as summaries (or accept it as a documented limit). |
| B6 | ARCH-006: no shared analysis context. | 9 `flow.Build`, 6 `effects.ComputeAll` call sites; the model checker runs twice in `golife reuse`. Not measured. | Measure cost, then introduce one analysis value built once. Prerequisite for any new strategy. |
| B7 | ARCH-001(b) residual: the tracker site id is still `file:line`. | Misattribution gives spurious violations only. No false clean was built. | One typed allocation key (package path, file, line, column) in `load` and fail-closed ambiguity checks at each join. |
| B8 | RT-001: typed reuse pins the previous iteration's object graph while idle. | +24 MiB and +32 MiB in the two fixtures. Bounded to one iteration. | **Fixed (#121):** reset at iteration end and before `continue`. |
| B9 | RT-003: byte-buffer reuse turns a stack allocation into a heap allocation. | 0 to 1.00004 mallocs and 64 bytes per call. | Apply the `StackAllocated` filter used by typed reuse to the byte, growth and slot paths. |
| B10 | TR-004, TR-006, build-failure exit, `growthPlanEligible` by line. | A false TRANSFORMED report, or a build failure with exit 0. | Decline when the declaring scope is the loop body (TR-004). Decline cgo files (TR-006). Exit non-zero when the rewritten output does not build. Match append sites by column. |
| B11 | PERF-008 and PERF-H3: ~10% build-layout artefact. | Gains under 10% between stock and overlay builds cannot be attributed. | Add an A/A control (empty overlay) beside every generated-against-stock ratio. |
| B12 | PERF-003, PERF-006, BASE-001: holdout contamination, map-removal confound. | The holdout no longer supports a generalisation claim. | Freeze holdout v2 before any further typed or reuse rule change. Use map-preserving hand controls. |
| B13 | PERF-002, PERF-001, PERF-004: CIs, "transformed bytes", profile sampling. | CI 3.6x narrower than a t interval. | Report t or BCa intervals on log ratios, at least 20 pairs and two sessions per threshold claim. Report eliminated bytes. Warn on a non-unit profile rate. |
| B14 | VER-006 and TR-007: opt-in assumptions that no layer can check. | A wrong contract produces an unsafe decision with no visible evidence. | Under an assumption, still decline when an implementer visible in the analysed packages retains the argument. Add a runtime guard (poison on release) in native mode. |
| B15 | R-1 stamp window, CC-007 `-race`. | Theoretical or tooling caveats. | Documented in LIMITATIONS. Stamp after the send completes if a racing false clean is ever seen. |
| B16 | CF-003: a silent skip of `goto` loops. | No transformation, no reason. | Record a rejection reason. |
| B17 | RT-002 window precision. The whole-loop proof declines sites a sound liveness window could accept. | `typedreuse` 6 to 1, `compress` 1 to 0, `httpreq` 1 to 0. | Quantify per-site cost. Revisit only with a proof that handles derived scalars and aliases of the buffer, verified against the `rt002w_*` and att6 fixtures. |

### P3

| # | Item | §15 response (P3: correct directly where practical, or track) |
|---|---|---|
| B18 | ARCH-003 non-deterministic JSON | Sort start values by name or position in `TraceFrom`. |
| B19 | BASE-002 CI timeout | Add `-timeout` and an explicit package split in `ci.yml`. The default 10 minutes fails on `cmd/golife` under load. |
| B20 | BASE-006 absolute paths in site IDs | Normalise paths in `analyse` as `provenance` does. |
| B21 | BASE-007 stale comment `reclaim.go:41` | One-line comment fix. |
| B22 | ARCH-011 duplicate tables and helpers | One `cfgutil` and one non-retaining table. |
| B23 | CF-001 `//go:noinline` directive misplaced | Preserve doc comments on rewritten declarations. |
| B24 | PERF-005, PERF-007, PERF-009 | Map `F[...]` to `F[int]`. Capture CPU, governor and load in `raw.json`. Drop the typed RSS claim. |
| B25 | Native cosmetics: duplicate `access_after_release` lines, struct-field send false violation, frontend captured-cell `release_with_aliases`, tracker site id | Fix as part of B7 and the next native touch. |

### Deferred and not scheduled

- Hypotheses in [findings.md §4](findings.md) (OWN-003, OWN-004, CF-004, CF-005, ARCH-004, ARCH-008 and others) are not fixed work items. Each states what would confirm it. ARCH-008 (silent fixpoint caps) and ARCH-004 (alias engine disagreement) would become P1 if confirmed, so a confirming experiment should precede any new strategy.
- The recommendation of [formal-model.md §6](formal-model.md), a reference model with heap stores, REPLACE and REUSE (FM-006), is the next verification investment after B3.

## 9. Closeout remediation (2026-12-21)

The owner's closeout request listed outstanding items against the audit's own acceptance criteria. They went through the same findings-first process. Four independent reviews at `1f7260d` (#113 counterexamples, #114 reporting, #115 native-opaque, #116 CI) recorded findings without changing implementation. Then one fixer per workstream, then a different verifier per PR. The full record, with every verification round, is [`closeout/README.md`](closeout/README.md).

| PR | Merged as | Rounds | Result |
|---|---|---|---|
| #124 | `d94e8c7` | 1 | VALID |
| #126 | `c6225d6` | 1 | VALID |
| #125 | `7090a04` | 2 | Round 1 NOT VALID (5 false cleans), round 2 VALID |
| #122 | `994adf7` | 3 | Round 1 NOT VALID (multi-package regression), round 2 NOT VALID (library-only regression), round 3 VALID |
| #123 | `9d1bf2e` | 2 | Round 1 VALID with residual N1; round 2 checked the N1 fix and the rebase |

Verification found real defects in two of the five PRs (#122 and #125). In #122 both defects were loud failures, not false cleans. In #125 they were false cleans. As in the main audit, they were closed only once the rule checked each destination's type positively, not when more cases were listed.

## 10. Issue #121 dispositions

Checked against the code and tests on `main` after #161, plus the closing #121 change. "Contained" means conservatively contained: the tool declines or names a gap.

### Listed items

| Item | Disposition | Evidence | Residual risk or rationale |
|---|---|---|---|
| RT-001 typed retention (B8) | Fixed (#163) | `TestTypedSliceRetentionRT001`, `TestTypedRetentionExitsRT001`, `TestRetainedFieldsDoNotPinReferentsWhileIdle` | Retention within one iteration (LIMITATIONS §9). |
| Build-failure exit status (B10) | Fixed (#123 `verify`, #159 `reuse`) | `TestReuseReportsBuildFailureB10` | `compiled: ok` says nothing about behaviour. |
| `growthPlanEligible` line matching | Fixed (#118 B7, `5f9e595`) | `TestGrowthReuseTwoAppendsOnOneLine` | None known. |
| Trusted assumptions (B14, TR-007, VER-006) | Contained (#158) | `TestViolatingImplementerDeclinesIOContract`, `TestContractThroughCalleeStaysConditional`, `TestDecoderCustomMethodsDecline` | Implementations outside the loaded packages are not seen (LIMITATIONS §17). |
| Native runtime guard for assumptions | Deferred | LIMITATIONS §17 | A guard sees only that the call returned, so a clean one is not independent evidence. |
| Stamp-window limitation (R-1, B15) | Deferred | LIMITATIONS §8 | Two racing senders can be mispaired: a theoretical false clean, never seen in 70 perturbed runs. |
| `-race` with instrumentation (B15) | Contained (#153, #160) | `TestNativeRaceIsNeverClean` | Run `-race` on the uninstrumented program. |
| `goto` loops (CF-003, B16) | Explicitly unsupported (#164) | `TestGotoLoopIsRejectedByName` | Not rewritten; named in the report. |
| Named goroutine coverage (`go w.run()`, function values, computed or variadic arguments) | Explicitly unsupported | `TestNamedGoDeclineReasons` | Each is a named gap. Plain functions of the package with simple arguments are supported (LIMITATIONS §8.2). |
| Native generation and slot plan matching | Fixed (#121) | `TestSlotAndAppendPlansBindByColumn` | Slot-read statements are still matched by line. |
| False-clean reporting: unobserved statements | Fixed for clause bodies and labels, otherwise contained (#166) | `TestClauseSynchronizationIsObserved`, `TestUnobservedStatementsAreNotClean` | See "clause bodies" below. |
| False-clean reporting: opaque channel boundary | Contained (#125) | `TestNativeOpaqueChannelBoundaryFailsClosed` | Any program handing a channel to a library is incomplete. |
| Cross-function native plans (VER-005) | Contained (#117, #162) | `TestNativeCrossFunctionPlanValidated` | Unsupported shapes fall back to scope exit (LIMITATIONS §8.1). |
| B17 RT-002 window precision | Deferred | `TestAuditFixturesKeepBehaviour` (`rt002*`) keeps the whole-loop proof | Precision only. Two liveness windows were unsound; a new one needs the obligations in #121 Phase 3 and must not be tuned on the frozen holdouts. |
| Deterministic JSON (B18, ARCH-003) | Fixed (#154) | `TestRepeatedAnalysisIsDeterministic`; 8 identical runs on `testdata/compiler_native133/goroutines` | None known. |
| Stable source identifiers | Deferred (edit-stable ids) | paths are stable across checkouts (#161) | IDs carry line and column, so an edit above a site changes them. A plan does not record the source version it was made from, so a stale one can bind a moved allocation. |
| Absolute paths (B20, BASE-006) | Fixed (#161) | `cmd/golife/relative_paths_test.go` | Text output, overlay paths and files outside the module stay absolute on purpose. |
| Stale comments and docs (B21, BASE-007, ARCH-005) | Fixed (#121) | comments in `reclaim.go`, `check.go`; LIMITATIONS §8 and §8.1; the `trace.go` determinism comment was already removed by #154 | None known. |
| Compiler directives (B23, CF-001) | Fixed (#121) | `TestCompilerDirectivesStayAttached`, `TestFreeDirectivesAreReattached`, `TestInstrumentedDirectivesKeepBehaviour` | Instrumented output drops non-directive free comments. A `//go:embed` program still does not build instrumented (data files are not copied), and fails loudly. |
| Duplicated tables (B22, ARCH-011) | Deferred | legacy engine removed (#118 B22) | `reuse.nonRetaining` and `summary.packageSummaries` can disagree; the gap only declines. |
| `proven_safe` field name | Fixed (#156) | `TestProvenSafeIsQualified` | The deprecated key is removed in the first tagged release. |
| R5 `unsupported` basis never assigned | Explicitly unsupported (#156) | LIMITATIONS §17 | Read `verification` and `model_unsupported`. |
| `verify -differential` JSON, coverage ratio, provenance and verify wording, `bench/reproduce.sh` timeout | Fixed (#156) | `TestDifferentialJSONVerdict`, `TestDifferentialVerdictCountsModelShortfalls` | `ok` stays true with model gaps; consumers read `verdict`. |
| RT-003 escape filter and build cache | Fixed (#157) | `TestCompilerHeapPositionsWarmCache`, `TestResolveDiagnosticPathsFailsClosed` | See the `//line` residual below. |
| RT-003 small variable-size makes | Deferred | LIMITATIONS §9 | A claimed gain may be false. No unsafety. |
| `-typed-escape` flag name | Fixed (#121) | `TestReuseStackFilterAlias` | `-stack-filter` is the name; the old one is an alias. |
| `golife reuse` build check of its overlay (B10) | Fixed (#159) | `TestReuseReportsBuildFailureB10` | Tests are built, not run. |

### Residuals found while validating

| Residual | Disposition | Effect |
|---|---|---|
| Clause bodies, labeled statements and headers are not instrumented | Clause bodies and labeled statements fixed; headers contained (#166) | A header that could touch memory makes the run incomplete, as do the clauses of a function that uses `goto` and a clause allocation whose release has no safe place (LIMITATIONS §8.2). |
| Function literals in nested blocks are instrumented twice | Fixed | None known. |
| Alias by `var x = b` or in a statement header | Contained (#121), `TestDeclAndHeaderAliasesAreGapsOnly` | Was a clean run over a use after release. Now a gap; not instrumented, because following these by name alone broke builds and reported false violations. |
| Reference stored where the tracker does not follow it (`s.p = b`, elements, maps, literals, sends, interfaces, receivers, opaque callees) | Contained (#121), `TestStoredReferencesAreNotClean` | Was a clean run over a use after release. Now a `reference leaves tracked variables` gap; instrumentation unchanged, so the access is still not observed. Trusted to keep nothing: audited read-only functions, `fmt` printing (their `String` methods are not examined), decoder destinations, `sync`. Full field and element identity is deferred. |
| `p = new([]byte)` on a `var p *[]byte` of a nested block fails to build instrumented; field writes on a `var s T` can report `unknown_access` | Fixed, `TestCorrectProgramsHaveNoViolation` | The build failure needs the nested declaration; `p := new([]byte); *p = b` alone builds. Storage of unknown origin is now a gap, not a violation. |
| `x := b; x = nil` reports a false release | Fixed, `TestCorrectProgramsHaveNoViolation` | Releasing the owner is still caught (`TestViolationsNextToCorrectShapesAreCaught`). |
| Early `return` or `break` under scope release | Fixed, `TestCorrectProgramsHaveNoViolation` | Exits from clauses and labeled statements are placed too. `os.Exit` and panics from callees still report a false `outstanding_release` (LIMITATIONS §8.2). |
| An alias that outlives the block of its owner | Contained, `TestCorrectProgramsHaveNoViolation` | Was a false `use_after_free`; now the gap `outlives its variable's scope`. |
| A call that returns one of its arguments (`best = join(b, best)`) | Contained, `TestCallReturnsExistingStorage` | Was a false `use_after_free`, `double_release` or `outstanding_release`. Now the gap `outlives its variable's scope` or `was replaced at`, or no report where the owner releases the storage. A callee that stores its argument is still open (LIMITATIONS §8.2). |
| A package variable allocated in a nested block, a literal or its declaration was not observed by other functions | Fixed, `TestViolationsNextToCorrectShapesAreCaught` (`global_*`) | Was a clean run over a use after `g = nil`. Every package variable that holds a slice, map or pointer is now observed. The end of the function that allocated it there is the gap `outlives its variable's scope`; one allocated at a function's top level is still released there. Storage from its initial value is a gap. |
| Storage allocated straight into a field or element (`s.d = make(…)`, `T{d: make(…)}`) | Fixed, `TestPlacedStorage` | Was a clean run over a use after `s.d = nil`. The storage is now tracked and released when its place is set to nil; a gap where the reference has a second owner or the allocation was not seen. Overwriting the place is not a release point (LIMITATIONS §8.2). |
| `T{d: …}` counted the field name `d` as a map key holding a reference | Fixed, `TestPlacedStorage` (`literal`, `constructor`) | Every struct literal that set a reference field by name made the run incomplete. |
| A field with the name of a tracked variable (`x := s.d` near a variable `d`) | Fixed, `TestPlacedStorage` (`same_name`) | Failed to build instrumented, or reported an access that did not happen. |
| `switch` on a tracked value can fail to build instrumented | Fixed | None known. |
| Multi-file packages: `__alloy_shadow redeclared` | Fixed (#121), `TestNativeMultiFilePackages`, `TestDifferentialMultiFilePackages` | The files share one tracker. A package variable hidden by a local of the same name in another file, and a `//line` directive into another file of the package, are gaps. |
| `verify -differential`: model positions have columns, native event positions do not | Deferred | Cosmetic in reports; two events on one line cannot be told apart. |
| `//line` directive without a column | Deferred | The stack filter declines a heap site with a misleading reason. Fails closed. |
| Source hashes cover Go files only (summary cache); the plan fingerprint covers no source | Deferred | A change to assembly, embedded or C header files does not invalidate the cache. Analysis does not read those bodies. |
| Coverage gaps other than unobserved statements and unchecked releases leave a plan site `observed_clean` | Deferred | The run is still incomplete. |
