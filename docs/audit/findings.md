# Consolidated findings register (issue #92 §14, §15)

Pinned revision `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`. Statuses were first recorded at `main` `3110ac5`, after all six fix PRs merged (#106, #107, #108, #109, #110, #111). They are updated for the closeout (#122 to #126), whose record is [`closeout/README.md`](closeout/README.md). The verification record for each round is in [`remediation.md`](remediation.md).

Sources: the per-area reports in this directory, the two independent reproduction reports ([`reproduction-correctness.md`](reproduction-correctness.md) and [`reproduction-concurrency.md`](reproduction-concurrency.md)), and [`remediation.md`](remediation.md). Evidence classes are the issue's: Implemented, Tested, Observed, Bounded verified, Conditionally established, Statically established, Formally proven, Unsupported, Unknown. Final severity is the severity after independent reproduction, not the author's first rating.

| Status | Meaning |
|---|---|
| Fixed | Root cause corrected, independently verified, regression test present |
| Contained | The transformation or label is conservatively restricted. The underlying gap remains and is named |
| Open | Confirmed, neither fixed nor contained |
| Deferred | Postponed with a stated reason |
| Refuted | Independent reproduction could not trigger it |
| Documented | Accepted as a limitation and recorded in `LIMITATIONS.md` or an audit report |
| Hypothesis | Plausible, never reproduced (section 4) |

## 1. Summary

Counts are of distinct root-cause entries after deduplication. "Confirmed" means reproduced at the pinned revision by its author and, for every P0 and P1, again by an agent that did not write it. No confirmed finding was refuted.

| Final severity | Confirmed entries | Fixed | Contained | Open |
|---|---|---|---|---|
| P0 | 7 | 6 (OWN-001, OWN-002, ST-001, ST-005, CC-004, SLOT-FS-001) | 1 (ST-002) | 0 |
| P1 | 15 | 9 (CC-001/002, CC-010, ST-003, CC-005, CC-006, REPRO-001, N-1, FM-001, FM-002) | 6 (ST-004, VER-001, TR-003, TR-005, RT-002, NATIVE-OPAQUE-001) | 0 |
| P2 | 33 table rows (section 3.1), plus N-2 | | | |
| P3 | 20 table rows (section 3.2) | | | |

Key facts:

- Seven distinct P0s (a valid program transformed into different behaviour, or a live allocation classed reclaimable) were confirmed at a pinned revision with passing CI. SLOT-FS-001 was found by the verifier of a fix, not by the audit.
- Four root-cause families cover most severe findings:
  - The release point ignored callee reads (OWN-001).
  - Plan-to-source joins were keyed by position (OWN-002, ARCH-001).
  - The slot backend delegated all safety to an analysis that inferred concurrency from `go` statements (ST-*, CC-004, SLOT-FS-001).
  - The "independent" verifiers shared the analyser's facts or modelled too little (VER-001, CC-005, CC-010, NATIVE-OPAQUE-001).
- Reviewers worked in separate worktrees without sight of each other's conclusions. Duplicates are aliases on one row. The primary ID is the one whose report holds the best reproducer.
- "Regression test" names a test that fails at the pinned revision and passes after the fix, unless the cell says otherwise. Reproducers not wired into CI are under `docs/audit/testdata/<ID>/` and `docs/audit/testdata/REPRO-<ID>/`.

## 2. Confirmed P0 and P1 findings (issue §15 template, condensed)

"Affected revision" is `8025452` for every entry unless noted.

### OWN-001 (aliases CF-002, DIFF-001, CC-003)

- Severity: P0. OWN-001 was rated P0 as an analyser claim, CF-002 and CC-003 P1, and DIFF-001 P0. Reproduction merged them and set P0.
- Review area: ownership (§2.4), control flow (§3), differential testing (§9), concurrency (§4.1).
- Affected files: `internal/flow/trace.go` (`stepCall`), `internal/check/check.go` (`releasePoints` 958-1010, `terminalFuncs`).
- Summary: a tracked value passed to a synchronous callee recorded no access at the call. The release point could therefore precede a call that still reads the storage.
- Violated invariant: I5, a release is ordered after every reachable access.
- Reproducers: `docs/audit/testdata/OWN-001/{sync_callee,goroutine_chain,slice_literal}`, `DIFF-001/`, `CC-003/sync_variant`, `REPRO-OWN-001/`.
- Expected / actual: release after the call. At the pinned revision the plan was `release after *t2 = 1:byte (write_through)`, before `use(b)`, with `lifetime_safety=proven`. Native shadow reports `use_after_free`. The poison oracle changes the output from `0 0` to `0 238`.
- Evidence (Observed): 91 of 1050 generated programs (8.7%) were confirmed unsafe, all reducing to this ([differential-testing.md §3.1](differential-testing.md)). The model checker awarded `model_checked` to one such site (VER-001).
- Strategies affected: `deterministic_reclamation_candidate` and the coverage and depclass headline numbers derived from it. No backend consumed these release points, so no transformed program was affected.
- Root cause: deep-mode `stepCall` enqueued the callee parameter and emitted no access at the call site.
- Remediation: a `call_use` access at every synchronous call that passes the value. A new blocker `spawn_in_sync_callee` covers a callee that spawns a goroutine reading the value.
- Status: **Fixed** (#108, verified round 2). Difftest oracle on 1500 programs: 117 unsafe at main, 0 at the fix.
- Regression tests: `TestReleaseNotBeforeSynchronousCalleeRead` (10 fixtures), `TestReleaseAfterLaterWriteStillCandidate`, `TestSynchronousCalleeSpawnIsNotACandidate`.
- Residual: a joined spawn inside a callee is declined (conservative). Same-line allocation misattribution in native is ARCH-001(b).

### OWN-002 (aliases TR-001, ARCH-001 case c)

- Severity: P0.
- Review area: allocation identity (§2.1), transformations (§6).
- Affected files: `internal/reuse/reuse.go` (`planWithin` 971-987, `cohortOf` 1006-1025), `internal/reuse/typed.go` (`typedEligible` 281-283).
- Summary: the rewriter bound an AST allocation to the first analyser plan whose position lay inside the call. A generic function has one plan per instantiation at one source position, and nested allocations share a range. An eligible plan was applied to source that a retaining instantiation also uses.
- Violated invariant: I8 (one plan per statement); a surviving alias is never invalidated.
- Reproducers: `docs/audit/testdata/OWN-002/{generic_bytes,generic_typed,nested_make}`, `TR-001/{byte_plan_first,typed,regions}`.
- Expected / actual: declined. Instead the output changed from `[[1 0 0 0] [2 0 0 0] [3 0 0 0]]` to `[[3 0 0 0] [3 0 0 0] [3 0 0 0]]`. Typed `1 2 3` became `0 0 0`. Regions `aa bb cc` became `cc cc cc`.
- Strategies affected: buffer, typed and region reuse. `-growth` and `-slots` failed closed.
- Root cause: source position is not an allocation identity. First match was used instead of requiring agreement.
- Remediation: plans bind by exact source position. A generic function is rewritten only if every instantiation's plan authorises it.
- Status: **Fixed** (#109). VERIFIED in rounds 1, 2, 4 and 5.
- Regression test: `TestAuditFixturesKeepBehaviour` in `internal/reuse/audit_test.go` (26 of 27 subtests fail at main; the 27th is a control).

### ST-001

- Severity: P0.
- Affected files: `internal/reuse/slots.go:141`, `internal/slotgen/analyse.go:481`.
- Summary: slot reuse emitted `old[:n]`, keeping the old capacity. A reader that reslices past `len` saw stale bytes, and a bounds panic disappeared.
- Reproducer: `docs/audit/testdata/ST-001/`. The original panics `slice bounds out of range [:4] with capacity 2`. The rewrite printed `xycd`.
- Root cause: only a `cap` call counted as capacity observation.
- Remediation: emit `old[:n:n]`, so a reused slot has the capacity of a fresh `make`.
- Status: **Fixed** (#107, verified round 2). Cost: a slot is reusable only by a value no longer than the previous one.
- Regression test: `TestSlotAuditRegressions/st001_reslice_cap`.

### ST-002

- Severity: P0.
- Affected files: `internal/reuse/slots.go:203-247` (`slotBetween`).
- Summary: the old storage was overwritten at the `make`, but the slot was replaced at the store. A recovered panic in between left the previous entry corrupted.
- Reproducer: `docs/audit/testdata/ST-002/`. The original slot reads `abcd` after the failed `Put`. The rewrite read `ZZZZ`.
- Root cause: reuse happened before the last statement that can fail.
- Remediation (containment): only a builtin `copy` between two plain variables may sit between the `make` and the store. A first allow-list of non-panicking callees leaked three shapes in round 1 (a callee ranging over a global slice that another function nils, a nil receiver on a value method, comparing uncomparable interfaces). Round 2 replaced it with the one-shape rule.
- Status: **Contained** (#107, verified round 2). Cost: `bench/slotcache` has no slot site left.
- Regression tests: `TestSlotAuditRegressions` (`st002_*`, `verify_*`).

### ST-005

- Severity: P0.
- Affected files: `internal/reuse/reuse.go:446` (region slab carve `slab[off:off+m:off+m]`).
- Summary: a zero-length buffer carved from an unallocated slab is `nil`, not empty. `== nil`, `json.Marshal` and `reflect.DeepEqual` change.
- Reproducer: `docs/audit/testdata/ST-005/` (`-regions`). The original prints `0 36`. The rewrite printed `303000 36`.
- Remediation: fall back to `make` for a zero-length carve.
- Status: **Fixed** (#109). VERIFIED in rounds 1, 2, 4 and 5.
- Regression test: `TestAuditFixturesKeepBehaviour` (`st005_regions_nil`, `st005_regions_nil_mine`).

### CC-004

- Severity: P0. The author rated it P1. Independent reproduction raised it, because `golife reuse -slots` consumes the eligibility.
- Affected files: `internal/slotgen/analyse.go:70-125, 749-812`.
- Summary: concurrency was inferred from `go` statements only. A reader started by `sync.WaitGroup.Go`, `time.AfterFunc`, `context.AfterFunc` or any callback API was classed single-threaded, and `Put` replaced the slot under it.
- Reproducers: `docs/audit/testdata/CC-004/{wg_go,afterfunc}` and `REPRO-CC-004/`. The latter is race-free under `-race`; stock prints `old!`, the rewrite prints `new!`.
- Root cause: the concurrent set was seeded by `ssa.Go` only.
- Remediation: any function value that is not just called synchronously, or passed to an analysed callee that only calls it, seeds the concurrent set. Round 1 failed because method values and a forwarding helper hid the closure. Round 2 follows `$bound` and `$thunk` bodies.
- Status: **Fixed** (#107, verified round 2). The rule is deliberately broad and fails closed.
- Regression tests: `TestAuditCallbackReadersAndReflectBlockReuse`, `TestSlotAuditRegressions`.

### SLOT-FS-001 (new, found by the #107 verifier)

- Severity: P0. Pre-existing at the pinned revision, not introduced by #107.
- Affected files: `internal/slotgen`, `internal/reuse/slots.go`.
- Summary: a foreign slice (spare capacity, held elsewhere) stored into a slot container by one site was rejected for that store. The container's other `Put` sites were still transformed and wrote into the foreign slice's backing array.
- Reproducer: [`remediation/verification/testdata/slots-r2-attacks/O9`](remediation/verification/testdata/slots-r2-attacks/O9). The original prints `"ZZZZZZZZ" "abcdefgh"`. The rewrite printed `"ZZZZZZZZ" "ZZZZZZZZ"`.
- Root cause: a decline at one store site did not taint the container.
- Remediation: every replacing store into a container must be a fresh allocation owned by the analysis. One foreign store, or a whole-container assignment from another value, blocks every site of the container (`container_holds_foreign_storage`).
- Status: **Fixed** (#111, verified round 1; 11 slot sites before and after).
- Regression tests: `TestSlotAuditRegressions/verify_O8`, `verify_O9`; `TestSlotReuseDeclinesWholeContainerAssignment`.

### CC-001 and CC-002 (one root cause)

- Severity: P1.
- Affected files: `internal/check/check.go:404-610`, `internal/lifetime/modelcheck.go:139-146`.
- Summary: `joinedBorrow` accepted any `Done` on the group. A parent `Done` before `Wait` (CC-001), or an early `Done` on a path of a second spawn that touches nothing (CC-002), discharged the join while the real reader still ran.
- Violated invariant: `Wait` returning implies every child access happened before it.
- Reproducers: `docs/audit/testdata/CC-001`, `CC-002`, `REPRO-CC-001`, `REPRO-CC-002`. At the pinned revision both gave `candidate, unique transfer, release after Wait (wait_join)`.
- Root cause: `Done` identity tied to the SSA value of the group, not to the goroutine that executes it.
- Remediation: the `Done` must run in the spawned child through its own parameter, exactly once on every path to every return, after its last access. One `go` per group, with spawn and `Add` outside loops. `Goexit` or recursion in the child declines.
- Status: **Fixed** (#110, verified round 1; 23 join attacks, no false clean).
- Regression tests: `TestWaitGroupParentDoneIsNotAJoin`, `TestWaitGroupEarlyDoneOnOtherGoroutineIsNotAJoin`, `TestWaitGroupDoneOnSomePathsIsNotAJoin`; control `TestWaitGroupChildDoneStillJoins`.

### CC-005

- Severity: P1.
- Affected files: `pkg/nativeshadow/hb.go:125-150`, `internal/nativetransform/transform.go:1581, 1597`.
- Summary: one merged clock per channel. A receive acquired every sender, and the release was stamped before the send. An unrelated receive ordered an unordered access, and native missed `unsynchronized_release`.
- Reproducers: `docs/audit/testdata/CC-005/{buffered,unbuffered}` and `REPRO-CC-005/` (a deterministic driver: MISMATCH on S1 and S2).
- Remediation: one clock per message. The k-th stamped send pairs with the k-th receive, receive k precedes send k+cap, and close precedes a receive that sees it.
- Status: **Fixed** (#106), verified round 4 (VERIFIED-WITH-RESIDUAL in every round). Residual R-1: two racing senders in the stamp-to-send window can be mispaired (scripted driver only; never seen in 70 perturbed runs).
- Regression tests: `TestChanBufferedReceivePairsWithOneSender`, `TestChanUnbufferedReceiveBeforeSendCompletion` and controls in `pkg/nativeshadow`.

### CC-006

- Severity: P1.
- Affected files: `internal/nativetransform/transform.go:1586-1594`.
- Summary: `RUnlock` released and `RLock` acquired on the same key, so a reader-to-reader pair was treated as ordered.
- Reproducers: `docs/audit/testdata/CC-006/` and `REPRO-CC-006/`.
- Remediation: new `SyncRAcquire` and `SyncRRelease` events. `RUnlock` releases only to a later `Lock`.
- Status: **Fixed** (#106), verified in all rounds.
- Regression tests: `TestRWMutexReaderToReaderUnordered`, `TestRWMutexWriterUnlockToRLock`, `TestRWMutexRUnlockToLock`, `TestRWMutexReadEvents`.

### CC-010

- Severity: P1.
- Affected files: `internal/model/machine.go:334-350`, `machine_ops.go:177-197`.
- Summary: an unbuffered channel (`Cap=0`) never enabled a send. Exploration ended at the first unbuffered send with `Sound=true Complete=true`, which is a vacuous "bounded verified".
- Reproducers: `docs/audit/testdata/CC-010/` and `REPRO-CC-010/`. The same program with cap 1 explores 13 steps and finds 2 violations.
- Remediation: rendezvous semantics. A state with live goroutines and no enabled step is a `deadlock` violation.
- Status: **Fixed** (#110, verified round 1). Residual: the formal harness generates cap-1 channels only, so rendezvous is covered by unit tests, not by the differential.
- Regression test: `TestUnbufferedHandshakeDoesNotHideLaterViolations`.

### ST-003

- Severity: P1 (reproduction: arguably P2).
- Affected files: `internal/reuse/slots.go:140`.
- Summary: the container was evaluated at the `make`. A nil receiver faulted before the intervening calls, so their side effects were lost.
- Reproducer: `docs/audit/testdata/ST-003/`. The counter `5` became `4`.
- Remediation: the peek is guarded by `c != nil` for every pointer link, including embedded pointers (added in round 2 after attack `N1`).
- Status: **Fixed** (#107, verified round 2).
- Regression test: `TestSlotAuditRegressions` (`st003_*`).

### ST-004

- Severity: P1.
- Affected files: `internal/slotgen`.
- Summary: reflect and unsafe readers of a slot were not modelled, and the old value was mutated under them.
- Reproducer: `docs/audit/testdata/ST-004/`. The original prints `aaaa 4`. The rewrite printed `bbbb 4`.
- Remediation (containment, deliberately broad): a container, its owner type, or a pointer to one of its slots converted to an interface or `unsafe.Pointer` blocks reuse (`container_reaches_reflect_or_unsafe`). `runtime.KeepAlive` is exempt.
- Status: **Contained** (#107, verified round 2).
- Regression test: `TestSlotAuditRegressions` (`st004_*`).

### TR-003 (silent form)

- Severity: P1 for the silent form (a package-level `func cap` changes behaviour). P2 for the build failure (a local `cap`).
- Summary: the rewrite emits `cap`, `len`, `clear`, `make` and `int` by name. A shadowing declaration changes or breaks it.
- Reproducers: `docs/audit/testdata/TR-003/{local_cap,pkg_cap}`.
- Remediation (containment): the rewrite is declined for the whole file when its package redeclares a predeclared identifier the rewrite uses. The check is package-wide, so one unrelated local `len` declines every rewrite in the package. Fail-closed and over-broad.
- Status: **Contained** (#109). VERIFIED in rounds 1 and 5.
- Regression test: `TestAuditFixturesKeepBehaviour` (`tr003_*`).

### TR-005 (silent form)

- Severity: P1 for the silent miscompile (`growth_with_slot_shadowed_global`). P2 for the other two forms.
- Summary: edits from independent passes were applied by byte offset with no overlap detection.
- Reproducers: `docs/audit/testdata/TR-005/{growth_with_make,growth_with_slot,growth_with_slot_shadowed_global}`.
- Remediation (containment): the whole file is declined when two passes edit overlapping source. Growth combined with make or slot reuse in one file therefore declines the file.
- Status: **Contained** (#109). VERIFIED in rounds 1 and 5.
- Regression test: `TestAuditFixturesKeepBehaviour` (`tr005_*`).

### RT-002

- Severity: P1.
- Affected files: `internal/reuse/reuse.go`.
- Summary: the retained buffer lives for the whole loop, including calls that re-enter the enclosing function. At depth 100 the rewrite retained 101 MiB against 0 for stock.
- Reproducer: `docs/audit/testdata/RT-002/`.
- Remediation, five rounds:
  - Round 1 declined static self-recursion only.
  - Verification then found false accepts through function values, callbacks, method values, interface self-calls, closures and explicit generic instantiation. Round 2 enumerated those routes, and verification found more: closure wrappers, embedded interfaces, dotless module paths, reflect `MethodByName` and channel-driven re-entry. Enumerating recursion routes was abandoned.
  - Round 3 replaced it with a proof: a site is accepted only if every call reachable from the loop cannot re-enter the enclosing function. Allowed calls are builtins and conversions, static calls into analysed code whose transitive callees contain no dynamic call, `go`, `defer`, `select` or channel operation and never reach the enclosing function, and a short allowlist of standard-library leaf packages (checked to live under GOROOT). Anything else declines as `retained_across_unproven_call`.
  - Round 4 tried narrowing the proof to a liveness-based window. It was unsound twice over. A call that is the buffer's last use can still add retention (51 MiB against 0, measured by the fixer). Scalars and aliases derived from the buffer (`n := len(buf)`, `p := buf[10:]`) pushed the computed last use late, which let unproven re-entering calls through (101 MiB against 0, found by the verifier).
  - Round 5 reverted to the round-3 whole-loop proof.
- Status: **Contained** (#109, verified round 5). Cost under all reuse flags: `bench/httpreq` 1 to 0, `bench/compress` 1 to 0, `bench/typedreuse` 6 to 1. A sound liveness-based window is on the backlog as a precision item.
- Regression tests: `TestAuditFixturesKeepBehaviour` (`rt002_*`, `rt002v_*`, `rt002w_*`, and the att6 variants).

### VER-001

- Severity: P1. Reproduction found a different root cause from OWN-001.
- Affected files: `internal/model/frontend/frontend.go:561-571`, `internal/lifetime/modelcheck.go:136-177`.
- Summary: `model_checked` ("sound and complete") was awarded to a site whose release point the model never evaluated. The model releases each local at its function's scope end, and the label was joined by `basename:line`.
- Reproducers: `docs/audit/testdata/VER-001/` and `VER-001/organic-quiet-ambiguous-9025/`.
- Remediation (containment): `model_checked` is awarded only when every release point is the allocating function's own scope end. Otherwise the site is `model_scope_end_only`. The model still does not check the analyser's plan.
- Status: **Contained** (#108, verified rounds 1 and 2). Follow-up: CC-011.
- Regression tests: `TestModelCheckedNotAwardedForOtherReleasePoint`; positive control `TestModelCheckSoundMarksSiteChecked` (`model_checked_scope_end`).

### FM-001 and FM-002

- Severity: P1 (opt-in `-engine=legacy`, also used by `golife coverage -transform`).
- Affected files: `internal/reuse/reuse.go:610-760`, `internal/coverage/coverage.go:374`.
- Summary: `go f(buf)` and `defer f(buf)` were ordinary call arguments to the legacy escape rules (FM-001). `&(buf[0])` evaded the element-address rule because a `ParenExpr` sat in between (FM-002).
- Reproducers: `docs/audit/testdata/FM-001/{goroutine,defer}` and `FM-002/`. `[1 2 3 4 5 6 7 8]` became `[8 8 8 8 8 8 8 8]`, `end 3 2 1` became `end 3 3 3`, and `1 2 3` became `3 3 3`.
- Remediation: the legacy engine rejects any use of the buffer under `go` or `defer` and unparenthesises before the address test.
- Status: **Fixed** (#109). VERIFIED in rounds 1 and 5.
- Regression tests: `TestAuditFixturesKeepBehaviour`; `internal/coverage/legacy_audit_test.go`.

### REPRO-001 (new, found during independent reproduction)

- Severity: P1.
- Summary: when the program exits through `os.Exit`, `golife run -shadow=native` printed "Analysis complete - no violations observed", because the report was never written.
- Reproducers: `docs/audit/testdata/REPRO-OWN-001/` (`osexit`, `osexit_control`).
- Remediation: the report is a once-only function deferred from `main`, and `os.Exit` is rewritten through it. A run that ends without the report sentinel is `Analysis FAILED`, exit 1, `report_missing: true`.
- Status: **Fixed** (#106). Verified in all rounds. No exit path produced a false clean.
- Regression tests: `TestNativeOSExitStillReports`, `TestNativeMissingReportIsNotClean`.

### N-1 (new, found by the #106 verifier)

- Severity: P1. Pre-existing on main; round 1 of #106 did not fix it fully.
- Summary: receive forms the transformer did not recognise (`if <-ch > 0`, `1 + <-ch`, `f(<-ch)`) were not instrumented and not reported. The per-channel counters desynchronised, so a receive acquired a clock it never received: clean and complete on a violating program.
- Reproducers: [`remediation/verification/testdata/native-attacks/`](remediation/verification/testdata/native-attacks/) (`desync_ifrecv`, `recv_expr3`, and others).
- Remediation: every syntactic receive form is instrumented. Reflect channel operations are contained by a run-level gap: if any file of the program imports `reflect`, in any form, the run is reported incomplete.
- Status: **Fixed** (#106) for syntactic forms. Reflect channel operations: **Contained** (#106) by the reflect-import gap. Over-restriction: any program that imports `reflect`, for any reason, is never reported complete.
- Regression tests: `TestEveryReceiveFormInstrumented`, `TestNativeReceiveFormsKeepChannelClocksInStep`, `TestNativeReflectChannelOpsAreGaps`.
- Verification history: round 2 found reflect channel operations still gave a false clean. Round 3 found the first reflect gap, matching method names, was bypassed by a dot-imported `Select` and by `MethodByName("Se"+"nd")`. Round 4 replaced name matching with the run-level gap on any reflect import.

### NATIVE-OPAQUE-001 (new, found by the #106 verifier)

- Severity: P1. Present on `main` and in #106 when found. **Contained** in the closeout (#125, verified in round 2).
- Summary: a channel handed to code the native transformer does not instrument (another package, the standard library, an interface method, a function value) is not tracked. Sends and receives there can shift the per-message pairing, so a receive acquires a clock it never received. The tracker can then report a clean, complete run on a violating program.
- Backstops today: a receive that finds no stamped send is a run-time coverage gap. Static gaps exist for `select`, `sync.*`, `sync/atomic`, `TryLock`, `context`, and reflect (via the reflect-import gap). None covers an opaque callee that sends on a tracked channel.
- Why it matters: native is the only layer that can contradict the analyser's cross-goroutine claims, and its "complete" label is then wrong.
- Required response (§15 P1): establish scope (any program where a tracked channel crosses an uninstrumented boundary), prevent the unsupported conclusion (a gap on a channel passed to uninstrumented code), add regression coverage, then correct the analysis. See backlog B1 in [remediation.md](remediation.md).
- Reproducers: the reflect cases in `remediation/verification/testdata/native-attacks-r2/` and `native-attacks-r3/`. The closeout review ([`closeout/native-opaque.md`](closeout/native-opaque.md), NO-001 to NO-007) built 11 false-clean fixtures, one per boundary: standard-library sender and receiver, another package, an interface method, a function value, a struct field, a channel of channels, a method value, a generic and a global registry.
- Remediation: a containment, not a precise model. A channel-containing value may flow only into an instrumented send, receive, close, range, `len` or `cap`, or into a destination in the analysed package whose type contains a channel and is not an interface. That covers locals, own globals, arguments to own functions with bodies, returns, and tuples element by element. Every other use is the gap "channel crosses uninstrumented boundary at file:line". So is any `import "unsafe"` or `//go:linkname` directive, and any missing type information. The run is then incomplete, never "no violations observed".
- Verification history: round 1 found five false cleans where an allowed context converted the channel implicitly to an interface: a range value into `any`, `return g()`, `f(g())`, `append` to `[]any`, and a bodyless `go:linkname` function. Round 2 checks the destination type in every context and found no hole in about 110 variants.
- Over-restriction: any program that hands a channel to a library is incomplete. Of 214 testdata and bench programs, only `slots_audit/verify_U1`, which imports `unsafe`, newly loses `complete`.
- Status: **Contained** (#125). A precise answer (a runtime channel wrapper) is follow-up #117.
- Regression tests: `TestNativeOpaqueChannelBoundaryFailsClosed`, `TestOpaqueChannelRuleTable`, `TestNativeOpaquePositiveControlStillCatchesViolation`, `TestNativeOpaqueIntraPackageStaysComplete`, `TestNativeOpaqueCorrectProgramWithBoundaryIsIncomplete`, `TestOpaqueChannelNoTypeInfoIsAGap`, `TestNativeOpaqueOtherModuleBuildFailureIsNotClean`.

## 3. Confirmed P2 and P3 findings

"Open" items have a response in the backlog of [remediation.md](remediation.md).

### 3.1 P2 (33 rows)

| ID (aliases) | Sev | Status | Fix and test | Summary and practical impact |
|---|---|---|---|---|
| CC-007 | P1 to P2 | Documented | `LIMITATIONS.md` section 8 | The tracker mutex adds real happens-before, so `-race` on an instrumented build hides races (plain run reports 3/3, instrumented 0/3). Alloy assumes race-free input and lifetime verdicts use their own clocks. Run `-race` on the uninstrumented program. |
| CC-008 | P2 | Contained (visibility only; #106) | `TestUnmodelledSyncIsReported` | 7 of 7 correctly synchronised programs got a false `unsynchronized_release` (unbuffered receive-before-send, `wg.Go`, atomics, context, deferred close, receive in an expression, WaitGroup through a pointer parameter). False positives only. `sync.Once/Cond/Map/Pool`, atomics, `TryLock`, `context` and `select` are now reported as gaps. |
| CC-009 | P2 | Fixed (#106) | `TestChannelOperandEvaluatedOnce`, `TestNativeChannelOperandEvaluatedOnce` | `<-pick()` and `close(f())` evaluated the operand twice in the instrumented build (`pick calls 2`) while the run claimed completeness. |
| CC-011 | P2 | Deferred (#117) | none; closeout found no fixture where a discarded violation changes a decision; reports count `violations_discarded` (#124) | Any unsupported construct in the model program suppresses every model violation, including CC-001/002/003's. Letting violations downgrade breaks `TestClosureSpawnCandidate`, because the violation is the model's own scope-end release, not the analyser's plan. Needs the model to evaluate the analyser's release point. |
| #121 native clause gap | P1 | Conservatively contained (#121) | `TestUnobservedStatementsAreNotClean`, `TestUnobservedStatementsReachEveryConsumer`, `TestUnobservedCodeIsAGap` | A send in a clause body, labeled loop or header was not stamped, so a later receive paired with the wrong sender and the run could be clean. Such code is now a `not observed` gap; the instrumentation is unchanged. Residual: clause bodies are not observed. Full instrumentation is deferred: the closed-over scoping, label and `goto` work on the PR #155 branch (`issue-121-1-native-clauses`) is prior work, and its validators' cases are the acceptance list (clause `go`/send/lock; shadowed names; `append` and escape in clause scopes; terminating clauses; `goto` over temporaries and wrapped ranges; `sel_field`, `sel_key`, `cl_type`, `wk_var`, `wk_nil` and the array panic). A function literal inside a compound statement is instrumented twice, which stamps its synchronisation twice and could give a false clean (`s_double`); such literals that synchronise are now gaps, as are non-identifier `= range` targets and range slice bounds. Aliases made in a header or by `var x = b` are not followed; they are now a gap instead of a false clean (#121, `TestDeclAndHeaderAliasesAreGapsOnly`). Multi-file packages, which failed to build (`__alloy_shadow redeclared`), are now instrumented together (`TestNativeMultiFilePackages`). Remaining: clause bodies using tracked storage can fail to build; other gap kinds do not downgrade `observed_clean`. |
| CF-003 | P2 | Explicitly unsupported (#121) | `TestGotoLoopIsRejectedByName` | Loops built with `goto` are not rewritten; each byte `make` in such a function is now rejected as `function contains goto`. |
| TR-002 | P1 to P2 | Fixed (#109) | `TestAuditFixturesKeepBehaviour` (`tr002_two_files`, `tr002_names`) | Every transformed file declared the same package-level constant, so two transformed files failed to build while golife exited 0. The constant is now named by file index. Residual: a hand-written same-named constant in a `_test.go` file fails loud. |
| TR-004 | P2 | Contained (#122): `local_type_declared_in_loop` | `TestTypedDeclinesLoopLocalType` | A type declared in the loop body is hoisted out of scope (`undefined: Loc`) yet reported TRANSFORMED. Needs `-typed-escape=false` to show. |
| TR-004 follow-up (#121) | P1 | Fixed (#121) | `TestReuseShadowedNames` | A slice named like its element type, or an array length that is a loop-local constant, made typed reuse emit code that does not compile (`shadowed_element_type`, `local_type_declared_in_loop`). Slot reuse of `d := make([]byte, len(d))` compiled and silently used length 0; the length is now evaluated before the new declaration. |
| TR-006 | P2 | Contained (#122): `cgo_package_overlay_unsupported` | `TestCgoPackageDeclines` | cgo packages report TRANSFORMED, but the overlay replaces a `*.cgo1.go` cache path the compiler ignores. False report, no unsafety. The original reproducer was declined by #109 for another reason, but a cgo package with a pure-Go loop still reproduced at `1f7260d` (closeout counterexamples.md). |
| RT-001 | P1 to P2 | Fixed (#121) | `TestTypedSliceRetentionRT001`, `TestTypedRetentionExitsRT001`, `TestRetainedFieldsDoNotPinReferentsWhileIdle` | Typed reuse kept the previous iteration's object graph reachable while the loop idled (32 MiB in `typed_slice_min`). The storage is now cleared when each iteration ends; see LIMITATIONS §9 for the within-iteration edge. |
| RT-001 follow-up (#121) | P1 | Fixed (#121) | `TestTypedReuseKeepsReadsThatOutlastAnIteration` | The post-loop `alloyRec = T{}` wiped a record still referenced after a `break` (wrong output). Removed. A post statement reading the object is declined (`post_statement_after_release`). |
| RT-001 `range n` exit (#121) | P1 | Fixed (#121) | `TestTypedReuseKeepsReadsThatOutlastAnIteration` | The lifetime proof accepted an alias read after a loop left from its back edge (`for range n`): records gave wrong output on main, typed slices once storage was cleared per iteration. Declined (`latch_exit_alias`). |
| RT-003 | P2 | Contained (#122) | `TestReuseDoesNotAddHeapAllocationRT003`, `TestStackAllocatedFilterAppliesToEveryPass` | Byte-buffer reuse turns a stack allocation into a heap allocation (0 to 1.00004 mallocs and 64 bytes per call). The compiler's escape filter now gates every pass. Residual: a build-cache path replay can decline a heap site (fails closed, #121). |
| VER-002 | P2 | Fixed | #110 (hash covers every frame and buffer) | The state hash dropped caller frames, so `violations=5` became `0` after a second call. Masked in the shipped path by `ShadowRun`. |
| VER-003 | P2 | Fixed (#106) | `TestVerifyDifferentialJSONExitStatus` | `verify -differential -format=json` exited 0 with `"ok": false`. A CI gate reading the exit status passed a failed verification. |
| VER-005 | P2 | Contained (#117, #162) | `TestNativeCrossFunctionPlanValidated`, `TestCrossFunctionGapKeepsScopeExitFallback` | Callee-side releases are now validated; other shapes are gaps (LIMITATIONS §8.1). At the audited revision, native excluded cross-function plans. On `cmd/demo`: `plan_validated 0`, `plan_ambiguous 10`, 11 violations, six of them mislabelled `release_precedes_access`, blaming the analyser for the scope-exit fallback. The poison oracle says the six proposed releases are safe. No cross-function plan has native validation. |
| VER-006 | P2 | Documented | `LIMITATIONS.md` | `-trust-io-contract` and `-contracts` assumptions are unchallengeable by any layer. A wrong contract yields a candidate no layer can see is unsafe. |
| VER-007 | P2 | Documented | MUT-001 test; `LIMITATIONS.md` | `internal/check` consumes the analyser's trace. It re-derives from the same facts and is not a second opinion. It has no tests of its own. |
| DIFF-002 | P2 | Open | none | 1033 of 1041 candidate sites (99.2%) in the corpus were `model_unsupported`. The model adds nothing on realistic programs, since any call outside the root package is unsupported. |
| MUT-001 | P2 | Fixed (test only) | #108, `TestDeferredUseBlocksCandidate` | Dropping the `deferred_use` blocker survived every test and layer yet produced an unsafe release. The two "independent" guards both read `tr.Blockers`. No defect at HEAD. The test also passes at main, since it kills the mutant. |
| FM-003 | P2 | Fixed | #110; formal differential spurious 2.1% to 0 | Model `snapshot` leaked objects between schedules, giving spurious `double_release`. |
| FM-004 | P2 | Fixed | #110; incomplete 8.65% to 0.1% | Goroutine and object ids shared one counter, and spawns were silently dropped after 3 allocations. |
| ARCH-001 (b) (BASE-H01, FM-007) | P2 | Contained (partial; #106) | `TestPlanBindsByColumn`, `TestPlanBindsTupleByColumn` | Native plans bound by `file:line`, so two allocations on one line had releases misattributed (spurious violations; no false clean built). Plans now bind by column, including tuple `a, b := make(), make()`. Tracker site id and model label were made column-exact later (#118 B7); generation and slot plans too (#121). Case (a) refuted. Case (c) is OWN-002. |
| ARCH-002 | P2 | Fixed | #110 model tests | `MaxAlloc` and `MaxChannelDepth` were unenforced, `MaxSteps` was cumulative, and `MaxGoroutines` was compared with a shared id counter. All are now enforced. `Verdict.Truncated` names the bound and is surfaced in `ModelCheckReport` (#108). |
| ARCH-005 | P2 | Documented | `LIMITATIONS.md` | The static checker re-derives from the proposer's trace. The package doc in `internal/check/check.go` still claims independence (a code comment, not changed by the audit). |
| ARCH-006 | P2 | Fixed (#118 B6, `861eded`) | `TestContextSharesOneGraphAndSummaries` | There was no shared analysis context: 9 `flow.Build` and 6 `effects.ComputeAll` call sites, and `lifetime.Analyse` ran twice in `golife reuse`. One `analysis.Build` per program now serves them; `golife summaries -cache` still builds its own graph. |
| PERF-001 | P2 | Partly fixed (#119) | coverage labels; `bench/holdout-v2/runner` | "Transformed bytes" is an upper bound on removed bytes (compress 99.5% transformed, 44.4% eliminated). The text report and pipeline now say so, and the holdout runner reports measured eliminated bytes separately. The pipeline does not report the hoisting scope of a rewrite. |
| PERF-002 | P2 | Fixed (#119) | `bench/internal/stats` | `bench/pair` and the holdout runner report t intervals on log ratios. Older recorded results keep their bootstrap intervals. |
| PERF-003 (BASE-001) | P2 | Documented | `bench/HOLDOUT.md` note | The `jsonparse` holdout transformed only after the "follow records into callees" change, made after its rejection was observed. `jsondecode` is labelled holdout but is not in `holdout-v1.json`. Neither is independent evidence. |
| PERF-004 | P2 | Fixed (#119) | `attribution.SamplingWarning` | `coverage`, `attribute` and `suggest` warn when the profile period is not 1. No sampling interval is computed. |
| PERF-006 | P2 | Documented | performance.md; bench notes | The `mutablecache` 2.9x bundles removal of a `map` with reuse. A map-preserving hand version gives 15%. |
| PERF-008 | P2 | Documented | performance.md; bench notes | Stock and overlay-built binaries carry about 10% layout effect (untouched `mapcache` control 1.109 [1.097, 1.122]). Gains under 10% cannot be attributed to the transformation. |
| R-1 (new) | P2 | Documented | `LIMITATIONS.md` | Native stamp window: two racing senders can be mispaired. Seen only with a scripted driver, never in 70 perturbed runs. A theoretical false clean. |
| growthPlanEligible (new) | P2 | Fixed (#118 B7, `5f9e595`) | `TestGrowthReuseTwoAppendsOnOneLine` | `growthPlanEligible` matched append sites by line, not column. It now joins by `allocid` identity and fails closed on several sites. |
| build-failure exit (new) | P2 | Fixed (#121, #159) | `TestReuseReportsBuildFailureB10` | `golife reuse` did not exit non-zero when the rewritten output failed to build. It now compile-checks the overlay and reports `compiled`. |
| RT-002 window precision (new) | P2 | Open | none | The whole-loop re-entry proof declines sites whose only unproven call happens while the buffer is still needed (`bench/typedreuse` 6 to 1). A sound liveness-based window would recover them; two attempts were unsound (section 2, RT-002). |

N-2 (new, P2): `TryLock` and `TryRLock` were not modelled and not flagged, so a valid program gave a false violation. No false clean was found. Fixed in #106 as a gap (`TestNativeTryLockIsGap`), **Fixed** (#106).

### 3.2 P3 (20 rows)

| ID (aliases) | Status | Fix and test | Summary |
|---|---|---|---|
| BASE-002 | Fixed (#123) | CI `go test -timeout 20m`, job `timeout-minutes: 25` | `go test ./...` times out on `cmd/golife` (10 minute default) under load average above 20. CI has no `-timeout`. A load symptom, not a logic failure. |
| BASE-003 | Fixed | consolidation PR | `LIMITATIONS.md` omitted typed reuse, `-trust-decoders`, provenance, attribute/depreport and the summary cache, and contradicted typed reuse in its "not covered" lines. |
| BASE-004, ARCH-010 | Fixed | consolidation PR | README claimed "analysis-only" and omitted commands and packages. |
| BASE-005 | Documented | `LIMITATIONS.md` | The headline demo has no `model_checked` site. `properties: proven` is relative to the modelled subset. |
| BASE-006 | Fixed (#121) | `TestReportsDoNotDependOnCheckoutDirectory` | JSON site IDs embedded absolute checkout paths. They are module-relative at JSON output; analysis is unchanged. |
| BASE-007 | Fixed (#121) | comment | Stale comment at `reclaim.go:41` ("Only BufferReuse is consumed by a backend"). |
| BASE-008 | Fixed (#106) | fixture edit | `channel_signal_class` did not force its violating schedule: 10 of 480 loaded runs, 11% under perturbation. A test-schedule bug, not a verifier defect. |
| ARCH-003 | Fixed (#121) | `TestRepeatedAnalysisIsDeterministic`, `TestLoadErrorsOmitTempDir` | `analyse -format=json` was not deterministic: witnesses, traces and use indexes followed map iteration order. |
| ARCH-011 | Deferred (#121) | none | Duplicated helpers. `reuse.nonRetaining` still lacks the `encoding/binary` entries of `summary.packageSummaries`, so the two tables can disagree; the missing entries only decline (precision). The legacy engine that also duplicated this logic is gone (#118 B22). |
| CF-001 | Fixed (#121) | `TestCompilerDirectivesStayAttached`, `TestFreeDirectivesAreReattached`, `TestInstrumentedDirectivesKeepBehaviour` | A `//go:noinline` directive was misplaced by the native instrumenter, giving a loud build failure. Directives now stay with their declaration; a `//go:embed` that cannot be kept fails the build. |
| TR-007 | Documented | `LIMITATIONS.md` | `-trust-io-contract` ignores a violating implementer visible in the program. By design, opt-in. |
| PERF-005 | Fixed (#119) | `internal/coverage/generic_test.go` | `F[...]` now joins `F[int]`; several instantiations of one function stay ambiguous. The same test covers pointer-receiver methods, whose SSA names did not normalise to the pprof form. |
| PERF-007 | Partly fixed (#119) | `bench/internal/hostinfo` | `bench/pair` and the holdout runner record CPU, kernel, governor, turbo, load, `go env` and a dirty-tree flag. The holdout protocol pins `GOMAXPROCS`. The recorded append, slots and regions timings from fixed-order loops are unchanged. |
| PERF-009 | Fixed (#119) | `bench/RESULTS-typed.md` | The typed-reuse claim that it "lowers peak RSS" is an artefact of 8-9 MB processes. |
| tracker site id (new) | Fixed (#118 B7, `5f9e595`) | `TestTupleAllocationsGetDistinctSiteIdentities` | Two allocations on one line shared an event id. Site identity is now `file:line:col`. |
| range stamping (new) | Open | none | A range over a released tracked slice repeats `access_after_release` lines (cosmetic). |
| struct-field send (new) | Open | none | `w.done <- 1` can give a false violation (fails closed). |
| R-2 (new) | Documented | `LIMITATIONS.md` | Range exit does not acquire the close: a false violation only. |
| frontend captured cells (new) | Open | none | Captured-variable cells give spurious `release_with_aliases` (fails closed). Found while landing #110. |
| spawn_in_sync_callee (new) | Documented | `LIMITATIONS.md` | Declines even a joined spawn inside a callee (over-conservative by design). |

The disposition of every #121 item, including residuals found while validating them, is in [remediation.md §10](remediation.md).

## 4. Hypotheses (not reproduced)

None of these is counted in section 1. "Confirm by" is the reviewer's own statement.

| ID | Sev | Claim | Confirm by | Notes |
|---|---|---|---|---|
| OWN-003 | P2 | Possible double release (block-level plus exit release on one path) | native shadow on a branch-exit fixture; look for `duplicate_release` | No backend consumes release points. |
| OWN-004 | P2 | `flow.step` does not block a tracked pointer used as a map key | reuse plan with a map-key escape plus address reuse | |
| CF-004 | P2 | `runtime.Goexit` in a goroutine terminal with deferred readers | run it | **Not reproduced** in the closeout, in the forms tried: three hazard shapes and two safe controls. `deferred_use` declines every hazard site. When release is forced, native reports `unsynchronized_release` or `access_after_release`; one report is a conservative `outstanding_release` false alarm. Evidence, not a proof (`TestGoexitDeferredReadersSafeCF004`). |
| CF-005 | P2 | `effects.ComputeAll` stops after 12 rounds without a convergence signal | deep non-recursive chain beyond the cap | Same family as ARCH-008. |
| H-1, H-2, H-3 (CC) | P2 | A reused WaitGroup's later `Done` joined into an earlier `Wait`; `TryLock` and `Cond` unmodelled; method-value `go` | stress with `ALLOY_PERTURB_SEED` | H-2 is partly addressed: #106 reports `TryLock` as a gap. |
| H-ST-1, H-ST-2 | P2, P3 | `MaxRetain` per slot over a large container; slot match by file and line | measure; a generic plus non-generic call on a store line | |
| H-TR-1, H-TR-2, H-TR-3 | P3, P2, P3 | `//line` directives; range-over-func with multi-goroutine yield; nested allocation in a `make` length | a generated file with `//line` | H-TR-3 is partly OWN-002. |
| H-RT-1, H-RT-2 | P2, P3 | RSS and span retention after a transformed loop; pool eviction | `GODEBUG=gctrace=1` on RT-002 | |
| VER-H1 | P2 | `applyModelCheck` joins by `basename:line`, so two allocations on one line share a verdict | two `make` on one line, one modelled | Same family as ARCH-001(b) and FM-007. |
| VER-H2 | P2 | `ShadowRun` prefers the lowest goroutine, hiding schedule-dependent violations that only the (formerly pruned) `Verify` finds | a schedule-dependent violation after a twice-called helper | Weaker now that VER-002 is fixed. |
| DIFF-H1, DIFF-H2 | P2 | The generator never produces generics in structs, method values or reflect, and does not exercise `-growth`, `-slots`, `-regions` | extend the generator | Absence of divergence says nothing about them. |
| MUT-H1 to MUT-H6 | P2 | Surviving mutants M07, M11, M12, M16, M13, M17, M21, M29: no negative tests for dynamic_call, repeated spawn, dominance, transitive retention, native Load events | targeted programs | M17 changed 22 of 240 decisions with no layer noticing. |
| FM-005 | P2 | `Borrows` asymmetry between send and receive | borrow, send/receive, release while the child is live | |
| FM-006 | P2 | `internal/model` has no REPLACE, PUBLISH or REUSE, and generation is never checked. I5 to I7 have no model evidence | a model program with an aliasing heap store | A `model_checked` label says nothing about reuse. |
| FM-008 | P3 | PANIC drops the stack, so no obligation is reported for unreleased objects | | |
| ARCH-001 (a) | n/a | Same-basename files in different packages mis-bind | | **Refuted.** `planWithin` compares full paths, and native and model are single-package. |
| ARCH-004 | P2 | Six alias engines with no cross-check | `-engine=compare` plus the differential generator | |
| ARCH-007, ARCH-009 | P3 | Pipeline logic in `cmd/golife`; coverage depends on backends | | |
| ARCH-008 | P2 | `appendgen` (cap 64) and `effects` (cap 8) fixpoints stop silently at their cap | 70-variable slice rotation; 9-call alias chain | P1 if confirmed. |
| BASE-H02 | P3 | Differential logic is tested only on hand-built reports | `verify -differential` over `testdata/adversarial*` | |
| PERF-H1 to PERF-H4 | P2, P3 | An A/A layout effect may explain the 3-5% typed gains; profile op count; `place()` choosing an arbitrary main module; `Declines[0]` collapsing blockers | an empty-overlay A/A run | PERF-H3 is the one that could change a conclusion. |

## 5. Reviewer disagreements and how evidence resolved them

| # | Disagreement | Resolution | Source |
|---|---|---|---|
| 1 | CC-004: concurrency reviewer P1 ("no code generator consumes it") against P0 | `golife reuse -slots` consumes the eligibility. A race-free program printed `old!` stock and `new!` transformed under `-race`. P0. | [reproduction-concurrency.md](reproduction-concurrency.md) |
| 2 | Concurrency reviewer: "No P0, no confirmed finding produces a transformed program" | False, because of CC-004. | same |
| 3 | OWN-001 P0 "mitigated, no backend consumes candidates" against CC-003 and CF-002 at P1 | One root cause. The consumers are the coverage and depclass headline numbers and native plan validation. One P0. | [reproduction-correctness.md §1](reproduction-correctness.md) |
| 4 | CC-003: "correlated failure of the two verifiers", root cause not established | The model failure is a different root cause (VER-001, a synthesised scope-end release). Co-triggered, not duplicated. | same |
| 5 | CC-007 P1 against P2 | LIMITATIONS states race-free input is assumed, and lifetime verdicts use their own clocks. A tooling caveat, P2. | [reproduction-concurrency.md](reproduction-concurrency.md) |
| 6 | RT-001 P1 against P2 | Retention is bounded to one iteration. P2. | [reproduction-correctness.md §5](reproduction-correctness.md) |
| 7 | TR-002 P1 against P2 | A loud build failure, though golife exits 0 and reports success. P2. | same |
| 8 | MUT-001: "two independent guards both survive" | Both read `tr.Blockers`, so one missing record defeats both. Not defence in depth. | [reproduction-correctness.md §6](reproduction-correctness.md) |
| 9 | ARCH-001 "P1 if confirmed" | (a) refuted. (b) reproduced only in native and the model label, P2. (c) is OWN-002. | [reproduction-correctness.md §3](reproduction-correctness.md) |
| 10 | ARCH-002: bounds unenforced | Wider: `MaxSteps` cumulative, `MaxGoroutines` compared with a shared id counter (same root as FM-004). | [reproduction-concurrency.md](reproduction-concurrency.md) |
| 11 | CC-004: "native catches it" | Only for `wg.Go`. On a `context.AfterFunc` variant native reports only `unknown_access`. Native is not a reliable backstop. | same |
| 12 | BASE-008: the baseline reviewer called it a flaky verifier test | A test-schedule bug: the instrumented release follows `close(finished)`. The verifier was right for each schedule. | same |
| 13 | VER-005: native reports 11 violations on `cmd/demo`; the poison oracle says all six proposed releases are safe | Native gave a false alarm and validated none of the real plan. | [verification.md §8.1](verification.md) |
| 14 | ST-003 P1 against "arguably P2" | Narrow (nil receiver plus recover). Kept P1 for the documented panic-order contract. | [reproduction-correctness.md §4](reproduction-correctness.md) |
| 15 | Recorded httpreq CPU 0.888 [0.849, 0.925] | Not reproduced in a quiet session (0.934 [0.930, 0.939]). The "about 7%" re-estimate reproduced. Typed slice reproduced as about 33%, not 46%. | [performance.md §5](performance.md) |
| 16 | RT-002: the orchestrator argued the retention window could exclude calls made while the buffer is still live, and a liveness-based window was implemented | The fixer measured that a last-use call still adds retention (51 MiB against 0), and the verifier showed derived scalars and aliases made the computed last use unsound (101 MiB against 0). The window was reverted; the whole-loop proof stays. | [remediation.md](remediation.md) |
| 17 | Round-2 reflect gap judged enough for N-1 | Round 3 found a dot-imported `Select` and `MethodByName("Send")` bypass. Resolved by a run-level gap on any reflect import. | [remediation/verification/native-verifier-r3.md](remediation/verification/native-verifier-r3.md) |

## 6. Outstanding research questions (§14 outcome)

These are the questions the evidence leaves unanswered. They drive [decision.md](decision.md).

1. Can the bounded model be made to evaluate the analyser's own release points (VER-001, CC-011)? Until then `model_checked` says nothing about release placement, and violations are discarded whenever any construct is unsupported.
2. Can native validation cover cross-function plans (VER-005)? Today none of the hard-target plans (allocation in one function, release in a goroutine's function) has independent validation.
3. How should a channel that crosses an uninstrumented boundary be handled (NATIVE-OPAQUE-001): a static gap, a wrapper type, or runtime interposition?
4. Do the six alias engines ever disagree in the unsafe direction (ARCH-004)? `-engine=compare` over a wider corpus would answer it.
5. Is `check` ever independent in practice? Mutations M02 and M13 suggest not. A truly independent re-derivation (a different IR) is unexplored.
6. Does any realistic workload clear the 10% CPU bar under an A/A-controlled, pre-registered design (PERF-008, BASE-001)? After the fixes, compress, httpreq and slotcache have no transformable site, and typedreuse keeps one.
7. What is the right retention contract for typed reuse (RT-001): reset at iteration end, or restrict to pointer-free referents?
8. How much of the generated-program oracle result survives for the 386 of 1041 candidate sites it cannot poison (non-`[]byte` stores), and for generics, reflect, multi-package programs, `-growth`, `-slots` and `-regions` (DIFF-H1, DIFF-H2)?
9. Which parts of the verification stack are untested by mutation: join analysis, generation identity in native, and frontend `Unsupported` handling ([mutation-testing.md §4.3](mutation-testing.md))?
10. Do the model's REPLACE and REUSE invariants (I5 to I7) have any machine-checked evidence (FM-006)? A reference model with heap stores and reuse is the first step recommended in [formal-model.md §6](formal-model.md).
11. Do the pending proof obligations `panic_cleanup` and `lowered_pointer_liveness` change any decision once discharged?
12. Can a sound liveness-based retention window be built for RT-002 (section 3.1), and does it recover the typed-reuse sites?

## 7. Closeout findings (2026-12-21)

The closeout reviewed `1f7260d` with the same findings-first process. Full reports are in [`closeout/`](closeout/README.md).

| IDs | Severity | Status | Summary |
|---|---|---|---|
| NO-001 to NO-004 | P1 | Contained (#125) | NATIVE-OPAQUE-001, one entry per boundary class: standard library; other package; interface, function value, method value and generic; struct, global and channel of channels. |
| NO-005, NO-007 | P3 | Contained (#125) | The named-`go` gap was incidental, and the run-time backstop pairs by ordinal. The static rule now covers both. |
| NO-006 | P3 | Fails closed (test only) | A sub-package build failure exits non-zero with no report. |
| RPT-001 to RPT-012, RPT-014 | P2 and P3 | Fixed (#124, #126) | Labels overstated their evidence: `proven`, `complete`, `model_checked`, a clean native run, candidates read as authorisation, "model and native agree" with model gaps, trusted contracts missing from totals, `coverage -transform` using the legacy engine. |
| RPT-013 | P3 | Fixed (this record) | TR-006's status was stale. |
| CIR-001 | P2 | Fixed (#123) | CI had no test timeout and no job timeout. |
| CIR-002, CIR-003 | P1 | Fixed (#123) | `run -shadow=native` and `verify` ignored `-timeout` and hung on a non-terminating program, orphaning the child. |
| CIR-004 to CIR-006 | P2 | Fixed (#123) | `-exec` timeout exited 0 with `complete:true`; `verify -differential` reported `ok:true` after a killed run; the difftest harness compared two killed runs as equal. |
| CIR-007, CIR-008 | P3 | Fixed (#123) | Unbounded test and tool subprocesses; `bench/reproduce.sh` treated a timeout as success. |
| CF-004 | P2 hypothesis | Not reproduced (forms tried) | See section 4. |

