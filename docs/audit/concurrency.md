# Audit #92 §4: concurrency and synchronization soundness (findings phase)

Pinned revision: 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc (origin/main). Toolchain go1.27.5 linux/amd64.
Finding prefix `CC-`. Reproducers: `docs/audit/testdata/CC-xxx/` (each has a README with the command). No implementation file was changed.
All commands are run from the repository root, e.g. `go run ./cmd/golife analyse -dir docs/audit/testdata/CC-001 .`

## 1. Scope and method

Reviewed, by reading and by attacking with programs:

| Component | Files |
|---|---|
| Static join / channel / spawn proofs, world-wide WaitGroup scan | `internal/check/check.go` (`joinedBorrow` 404-610, `channelProof` 214-282, `parentAliasOK`) |
| Independent bounded model checker | `internal/model/{machine,machine_ops,model}.go`, `internal/lifetime/modelcheck.go` (integration) |
| Native shadow vector clocks | `pkg/nativeshadow/hb.go`, `nativeshadow.go` |
| Native transform (sync event insertion) | `internal/nativetransform/transform.go` (`syncAround` 1507-1620, `lowerNamedGo`, range/select) |
| Concurrency gate for slot reuse | `internal/slotgen/analyse.go` (`spawned`, 70-125, 749-812) |

I turned each §4.1-4.5 item into a Go program (about 45 programs, scratch copies; the ones that matter are reproducers) and ran them through `golife analyse`, `golife slots`, `golife reclaim -all`, and `golife run -shadow=native` (also with `-race` and `-plan slots`). I read `hb.go` line by line for merge, increment and comparison errors.

Evidence labels follow issue §1 (Implemented, Tested, Observed, Bounded verified, Statically established, Unsupported). "Confirmed" means a reproducer was run at the pinned revision and its output is quoted.

## 2. Synchronization guarantees Alloy actually establishes

Lifetime safety (no reclaim while a reader may still access the storage) is distinct from data-race freedom (no unordered conflicting accesses). Nothing in Alloy proves data-race freedom. The static checker proves, at most, "every access by the child is ordered before the parent's release point"; it says nothing about races between other accesses to the same storage, and nothing about the *content* of reclaimed storage. The native verifier's only race-like check is `unsynchronized_release` (a release not ordered after an earlier access by another goroutine); it is not a race detector (CC-007 shows it also weakens the real one).

| Construct | Static checker (`internal/check`) | Model checker | Native verifier |
|---|---|---|---|
| `go f(x)` / closure, unjoined | Spawn transfer only if parent keeps no alias, one destination (positive controls g1/g5/g6). **Release point can precede the callee's own accesses (CC-003).** | Interleaving SC model; borrow counter per spawn | Spawn edge parent to child via token; named `go` only for simple args, else a gap |
| WaitGroup join | One Add(1) before spawn, one Wait after, every Done after all child accesses, world-wide identity scan. **Does not require the Done to be the child's (CC-001, CC-002).** | Counter model, exact for Add/Done/Wait | Done = release on `&wg`, Wait = acquire; only through the variable named at the call (CC-008) |
| Unbuffered channel | Single send site, single receive site, unique `make`, no select, no sender alias: ownership transfers (candidate shapes are rare; most variants decline) | **Cap 0 means the send never fires: model stalls but reports sound+complete (CC-010)** | send release / receive acquire on one per-channel clock; no receive-to-send edge (CC-008) |
| Buffered channel | Declined ("not modelled in v1") | Bounded queue, cap from source | Same per-channel clock: one receive acquires **all** sends so far (CC-005) |
| select | Declined (`select_participation`) | Unsupported | Gap reported, no clocks |
| Mutex | Not modelled (`unmodelled_callee`) -> unknown | Not modelled | Unlock = release, Lock = acquire on `&mu`: correct for Mutex, wrong for RWMutex readers (CC-006) |
| Atomics, Once, Cond, context, `WaitGroup.Go`, `AfterFunc` | Not modelled; lifetime checker declines (closure capture / unmodelled callee) | Not modelled | No events (CC-008); slot analysis does not see them as concurrency (CC-004) |

Over-ordering (clock says ordered, Go does not) can hide a real violation (verification outcome: a missed `unsynchronized_release`). Under-ordering (Go orders, clock does not) produces false `unsynchronized_release` reports (outcome: spurious violation, precision loss, no unsoundness). The header of `hb.go` states "can over-order (hide a violation) but never invents one"; the second half is false (CC-008 invents violations) and the first half is the CC-005/CC-006 hole.

## 3. Confirmed findings

### CC-001
Severity: P1
Review area: §4.3 WaitGroup semantics (third-party completion signals)
Affected revision: 8025452
Affected files: `internal/check/check.go:486-512, 588-602`; `internal/lifetime/modelcheck.go:139-146`
Summary: `joinedBorrow` collects every `Done` on the spawned group (including one in the parent) into `plainDones`, then runs `doneAfterAllAccesses` for each against the *child's* CFG. A Done that lives in the parent is never found "followed by a child access", so it passes. A child that never signals, plus a parent `wg.Done()` before `wg.Wait()`, is accepted as a join.
Violated invariant: Wait returning implies every child access happened before (the Done must be the child's, on every path, after its last access).
Minimal reproducer: `docs/audit/testdata/CC-001/main.go` (parent calls `wg.Done()`; reader loops over `p`).
Expected behaviour: decision unknown (join proof failed).
Actual behaviour: `decision candidate, unique transfer`, `lifetime_safety=proven ownership_closure=proven`, `release after (*sync.WaitGroup).Wait(t2) (wait_join)`. `verification model_unsupported` and `model_check ... violations=1 unsupported=1`, but the model verdict is discarded (CC-011). In `CC-001/modelled` (straight-line reader) the independent checker does catch it: `model_violation: release_with_aliases`.
Evidence: Observed (command above). Go semantics are plain: after `Add(1); Done(); Wait()` Wait returns immediately.
Affected transformation strategies: `deterministic_reclamation_candidate` with `wait_join` release. No backend consumes it yet (`golife reclaim -all`: `no_backend`), so impact today is the analysis claim and the native plan validation, not a transformed binary.
Root cause: Done identity is tied only to the SSA value of the group, not to the goroutine or function that executes it; the "after all accesses" test is run with the callee as `fn` for Dones located elsewhere.
Recommended remediation: require every counted Done to be located in the spawned callee (or its synchronous call closure) and to dominate callee exit; fail closed otherwise. Do not let an unsupported-model run suppress model violations.
Regression test: `CC-001` as an analyse golden (expect unknown).
Verification status: Confirmed.

### CC-002
Severity: P1
Review area: §4.3 (conditional Done, aliased/shared groups, multiple goroutines on one group)
Affected revision: 8025452
Affected files: `internal/check/check.go:404-610`
Summary: The proof checks each spawn independently and each Done only for accesses reachable *from that Done in the callee*. A Done on a path that returns before any access (`if early { wg.Done(); return }`) passes. With a second spawn of the same function that takes the early path, one Add(1) is discharged by a goroutine that never touches `b`, while the first goroutine (which reads `b` and never signals) is still running. The checker never counts spawns against the Add delta, nor demands that the Done be reachable on the path that carries the tracked value.
Violated invariant: Done must be ordered after the final access of every goroutine the join is claimed to cover.
Minimal reproducer: `docs/audit/testdata/CC-002/main.go`.
Expected: unknown. Actual: `decision candidate, unique transfer`, `lifetime_safety=proven`, release after `*t5 (load_scalar)` following `Wait`. `model_check ... violations=2 unsupported=1` ignored (CC-011).
Evidence: Observed. The program is valid Go with no negative counter.
Affected transformation strategies: as CC-001.
Root cause: per-spawn proof with no accounting of which spawn performs which Done; no "Done on all paths of the owning goroutine" check.
Recommended remediation: require that every path through the callee that can access the value reaches exactly one Done, and that spawn count equals Add delta for the group.
Regression test: `CC-002` golden.
Verification status: Confirmed.

### CC-003
Severity: P1 (shares a root cause with a single-goroutine ownership defect; see note)
Review area: §4.1 goroutine publication (closure capture, argument evaluation, termination)
Affected revision: 8025452
Affected files: `internal/check/check.go` terminal release selection; `internal/model` (borrow discharge)
Summary: For `go func(){ use(b) }()` the release is proposed "after `*b` (load_ref) in `main$1`", i.e. before `use` runs the child's actual reads of the backing array. The access performed by the callee is not accounted for after the reference load.
Violated invariant: a release point must follow the last access made through the reference, including by callees.
Minimal reproducer: `docs/audit/testdata/CC-003/main.go` (goroutine form); `CC-003/sync_variant/main.go` (single goroutine: `_ = b[0]; use(b)`).
Actual behaviour: both `decision candidate`, `lifetime_safety=proven`. For `sync_variant` the independent model checker also reports `verification model_checked ... sound and complete` (correlated failure of the two verifiers), and `golife run -shadow=native` reports `use_after_free ... accessed at main.go:11 / :4 / :5`. For the goroutine form the native verifier cannot validate: `release lies in a different function (fx.main$1) than the allocation; excluded from validated coverage`.
Evidence: Observed. Native verification is the only check that catches it, and only when the release is in the allocating function.
Affected transformation strategies: `deterministic_reclamation_candidate` (no backend today).
Root cause: not established; the load of the reference is treated as the final "tracked access" and the callee's accesses after it are not part of the tracked-access set when the callee takes the reference as an argument. The ownership-reviewer should confirm the root cause; the goroutine variant is recorded here because its release lands in a closure the native validator excludes.
Recommended remediation: treat passing a tracked reference to a callee as an access that extends to the callee's last access, or fail closed.
Regression test: `CC-003` and `CC-003/sync_variant` goldens (expect unknown).
Verification status: Confirmed (static claim and native counter-evidence).

### CC-004
Severity: P1
Review area: §4.1 / §4.4 (goroutines started by library calls, concurrent readers)
Affected revision: 8025452
Affected files: `internal/slotgen/analyse.go:70-125, 749-812`
Summary: slot-reuse "concurrent" classification is the set of functions reachable from an `ssa.Go` instruction. `sync.WaitGroup.Go` (Go 1.25), `time.AfterFunc`, and any library API that runs a callback on another goroutine produce no `ssa.Go` in user code, so a reader running there is classified single-threaded. Replacing a slot's value while that reader runs is reported `ELIGIBLE`.
Violated invariant: a reader on another goroutine must block slot reuse (`concurrent_access_possible`).
Minimal reproducer: `docs/audit/testdata/CC-004/wg_go`, `.../afterfunc`; control `.../control_go_stmt` (plain `go`) is correctly `BLOCKED concurrent_access_possible`.
Actual behaviour: `golife slots`: `ELIGIBLE ... (*fx.Fresh).Put replace`. Native `-plan slots` independently flags `unsynchronized_release` (so the native verifier catches it; the static eligibility is wrong).
Affected transformation strategies: slot reuse (`SlotReuse`).
Root cause: concurrency is inferred from `go` statements only; callbacks to unknown or library callees are not treated as potentially concurrent.
Recommended remediation: treat closures passed to unmodelled callees as concurrent roots, or set `concurrentUnknown`.
Regression test: the three CC-004 dirs.
Verification status: Confirmed.

### CC-005
Severity: P1
Review area: §4.2 matching send and receive events; §4.5 clock merging
Affected revision: 8025452
Affected files: `pkg/nativeshadow/hb.go:125-150` (`SyncRelease`, `SyncAcquire`); `internal/nativetransform/transform.go:1581, 1597`
Summary: all releases on a channel are joined into a single clock `syncs[ch]`, and every receive joins the whole clock. There is no send/receive matching. (a) Buffered channel with two senders: a single receive is treated as acquiring both senders (the §4.2 example). (b) Unbuffered: the release is stamped *before* the send statement (`pre`), so a sender still blocked in the send has already contributed its clock, and an unrelated receive acquires it.
Violated invariant: a receive synchronizes with the send it receives (and, for a closed channel, with the close), not with all sends.
Minimal reproducer: `docs/audit/testdata/CC-005/buffered`, `.../unbuffered`; control `.../control_separate_channels`.
Expected: `unsynchronized_release` for object #1 (A's read is not ordered before main's release; main received only B's value). Actual: no violation (`Analysis incomplete` due only to unrelated plan gaps). Control reports `unsynchronized_release for #1`.
Evidence: Observed, order forced with sleeps (not scheduler independent, see README).
Effect on verification outcome: over-ordering; hides an unordered release (false negative of the HB check). Dynamic use_after_free still catches the access if it happens after the logical release.
Affected transformation strategies: all native plans that rely on `unsynchronized_release` (analyser, reclaim, slots, regions).
Root cause: clock-per-object model with join-on-acquire; no queue of send clocks for FIFO matching.
Recommended remediation: model a channel as a queue of (sender clock, value) pairs (cap-sized), match receive i to send i, and add the receive-to-send edge for unbuffered channels and the k-th-receive/k+C-th-send edge for buffered ones; stamp the release when the send *completes*, not before.
Regression test: `CC-005` dirs under the native sync matrix.
Verification status: Confirmed.

### CC-006
Severity: P1
Review area: §4.4 RWMutex readers and writers
Affected revision: 8025452
Affected files: `internal/nativetransform/transform.go:1586-1594`
Summary: `RUnlock` is a release and `RLock` an acquire on the same key `&mu`. In Go there is no happens-before from one reader's RUnlock to another reader's RLock (only RUnlock to a later Lock). A read under RLock and a later release under another RLock are reported ordered.
Violated invariant: reader/reader is not synchronized.
Minimal reproducer: `docs/audit/testdata/CC-006/main.go`. Actual: no violation. Over-ordering; hides a real unordered release.
Root cause: reader and writer sides share one clock.
Recommended remediation: separate reader-release clock that only `Lock` joins.
Regression test: `CC-006`.
Verification status: Confirmed (sleep-ordered, 100 ms).

### CC-007
Severity: P1
Review area: §4.5 instrumentation-induced synchronization
Affected revision: 8025452
Affected files: `pkg/nativeshadow/hb.go` and `nativeshadow.go` (every tracker call takes `tr.mu`); `internal/nativetransform/transform.go:1502-1504` (comment: "never blocks or orders the program")
Summary: Every instrumented access, spawn and sync event locks and unlocks one global mutex. In the Go memory model this creates real happens-before edges between every pair of instrumented goroutines, so instrumentation makes the program better synchronized than the original. A data race in the original disappears from `-race` runs of the instrumented build, and the observed schedule is perturbed.
Minimal reproducer: `docs/audit/testdata/CC-007/main.go`. Plain `go run -race`: `WARNING: DATA RACE` (3/3). `golife run -shadow=native -race`: no race report (3/3).
Impact: the repository runs seeded fixtures under `-race` (native sync tests); a clean `-race` result on the instrumented build is not evidence of data-race freedom of the original. Lifetime verdicts are unaffected (the HB check uses its own clocks), but any claim that combines them is.
Recommended remediation: document that `-race` over instrumented builds is unreliable; run `-race` on the uninstrumented program; or shard tracker state.
Regression test: `CC-007` as a script comparing `-race` outputs.
Verification status: Confirmed.

### CC-008
Severity: P2
Review area: §4.5 missing synchronization events / unsupported behaviour
Affected revision: 8025452
Affected files: `internal/nativetransform/transform.go:1567-1612` (`syncAround`), `syncMethod` 1686; `pkg/nativeshadow/hb.go`
Summary: Under-ordering. Correctly synchronized programs report `unsynchronized_release` because the instrumentation emits no event for: the receive-to-send edge of an unbuffered channel; `WaitGroup.Go` (neither GoSpawn/GoStart nor a Done is emitted); `sync/atomic`; `context` cancellation; `defer close(ch)`; a receive used inside an expression (`if <-done`); a WaitGroup/Mutex reached through a pointer variable (the key is `&p`, the address of the pointer variable, not the object). Only `select` is announced as a gap. The others are silent.
Reproducers: `docs/audit/testdata/CC-008/{unbuffered_recv_before_send,waitgroup_go,atomic,context,defer_close,expr_receive,waitgroup_pointer_param}`; all produce a false `unsynchronized_release` (and spurious `unknown_access` for the pointer case).
Effect on outcomes: false positives only. The verifier fails closed here, but silently, and the output cannot be told from a real violation. No hidden violation was found from under-ordering.
Recommended remediation: emit "unsupported synchronization" gaps for these constructs (as for select) and key on the pointee, not the pointer variable.
Regression test: the seven dirs.
Verification status: Confirmed.

### CC-009
Severity: P2
Review area: §4.5 instrumentation changes behaviour
Affected files: `internal/nativetransform/transform.go:1581-1597` (the channel/close operand expression is duplicated into the tracker call)
Summary: `<-pick()` becomes `v := <-pick(); SyncAcquire(pick(), ...)`; the call runs twice. `close(f())` and `f() <- v` have the same problem. Side effects (counters, allocation, channel selection) change.
Reproducer: `docs/audit/testdata/CC-009/main.go`. Plain run prints `pick calls 1`; instrumented run prints `pick calls 2` and `Analysis complete`.
Effect: the instrumented program is not equivalent to the original, and the verifier claims completeness; can also pair the acquire with a different channel than the one received from.
Recommended remediation: evaluate the operand once into a temporary, or decline non-trivial operands as a gap.
Regression test: `CC-009`.
Verification status: Confirmed.

### CC-010
Severity: P1
Review area: §4.2 unbuffered channels; §8.3 bounded verification
Affected revision: 8025452
Affected files: `internal/model/machine.go:334-350` (`blocked`), `machine_ops.go:177-197` (`doSend`), `machine.go:218-300` (`run`/`explore`)
Summary: An unbuffered channel has `Cap=0`; `doSend` and `blocked()` use `len(Buf) >= Cap`, so a send never becomes enabled and no rendezvous exists. Any program with an unbuffered handoff deadlocks in the model at that point. The exploration ends with no terminal states and no deadlock verdict, and `Verdict.Sound/Complete` are both true.
Minimal reproducer: `docs/audit/testdata/CC-010/main.go` (an unbuffered handshake, then the CC-001 pattern).
Actual: `model_check sound=true complete=true violations=0 bounds={steps:2 ...}`; the handshake object is `model_checked`, and the later pattern, which the model alone flags as `model_violation` (`CC-010/without_handshake`), is kept as a candidate.
Evidence: Bounded verified claim reported for an almost unexplored state space.
Effect: "sound and complete" is vacuous whenever an unbuffered channel is on the path; the check that is supposed to be independent of `internal/check` silently stops at the first unbuffered send.
Recommended remediation: model rendezvous, and report any state with live goroutines and no enabled step as a deadlock (not complete).
Regression test: `CC-010` pair.
Verification status: Confirmed.

### CC-011
Severity: P2
Review area: §8 trust boundary between inference and model checking
Affected files: `internal/lifetime/modelcheck.go:139-146`
Summary: If the model program has any unsupported construct, every site gets `model_unsupported` and model *violations are ignored*, including violations that really concern the site (the comment states it deliberately does not downgrade). A real model counterexample (CC-001: `violations=1`, CC-002: `violations=2`, CC-003: `violations=3`) therefore does not affect the decision. Because most programs contain something unsupported (loops in children, non-constant caps), the independent check rarely gates anything.
Recommended remediation: at minimum surface violations in the site report; or downgrade when the violation is localised to the site's allocation.
Verification status: Confirmed (same reproducers as CC-001/002/003).

## 4. Native vector-clock review (§4.5)

Implementation reading of `pkg/nativeshadow/hb.go`:

* `join` takes the pointwise max: correct. `clone` copies: correct. `covers(g, at)` is `c[g] >= at`: correct for an event stamped `(g, at)`.
* Every operation ticks the actor first, then reads/joins. `SyncRelease` ticks before joining into the object clock, so prior accesses are covered; `SyncAcquire` ticks then joins. `GoSpawn` ticks the parent and clones; `GoStart` joins the token. No merge or increment error found. Goroutine IDs come from `runtime.Stack` and are never reused, so no identity reuse; a goroutine with no GoStart starts with `{g:1}` and no parent edge (under-ordering only).
* `checkReleaseOrdering` only considers accesses recorded earlier in the observed schedule, reports the first one and breaks. Accesses that occur later than the release are handled by `use_after_free`, not by the clocks.
* Identity confusion: the sync key is `&x` where `x` is the operand variable. Through a pointer variable the key is the pointer variable's address (CC-008). In race-free programs I could not construct a case where two different WaitGroups collide on one key without a racy reassignment of the pointer; I record that as under-ordering only.
* All real defects are in the *model*, not the arithmetic: per-object clock (CC-005, CC-006), release stamped before the operation (CC-005), no receive-to-send edge (CC-008).

Hypotheses (not confirmed; each would need a targeted schedule):

* H-1: `SyncAcquire` for `Wait` runs after `Wait` returns (`post`), under the tracker mutex. A Done of a *later* generation of a reused WaitGroup that lands in that window is joined into the earlier Wait, over-ordering. Confirm by a stress run of a reused WaitGroup with a tight Add/Done loop and perturbation (`ALLOY_PERTURB_SEED`).
* H-2: `TryLock` success and `sync.Cond` Wait/Signal are not instrumented; I expect under-ordering only. Confirm with two programs like CC-008.
* H-3: `GoSpawn` token for a `go` of a named function with a computed argument is declined with a gap (observed), but the child's body is still instrumented and its accesses are attributed to a goroutine with no parent edge. This is under-ordering; confirm that nothing is *missed* (no access is dropped) for method values.

## 5. Positive controls (Alloy correctly declines; not defects)

| Case | Program (scratch, not committed; names are scratch directories) | Result |
|---|---|---|
| Conditional Wait | `a2` | `terminal_release_point: multi-block` unknown |
| Child escapes via helper channel send | `a3` | unknown (`channel_reference_transfer`) |
| Grandchild spawned in a helper, outlives Done | `a3b` | unknown (call after Done reaches an access) |
| Dynamic call after Done | `a4` | unknown |
| Unbuffered send in loop, receive in loop | `a5` | unknown |
| `WaitGroup.Go`, `time.AfterFunc` capture of tracked storage (lifetime checker) | `a10` | unknown (`closure_capture_escape`, `unmodelled_callee`) |
| `select` send/receive | `a11`, native `n13` | unknown; native reports the select as a gap |
| `Cache.Get` returning a map entry under RLock, with the producer | `a8` | producer `store_to_map` unknown; Mutex/RWMutex ops are `unmodelled_callee` |
| Two spawns of the same value / fan-out | `g5`, `g6` | unknown (`unique_spawn_transfer`) |
| Parent keeps alias; sender keeps sub-slice after send | `c2` | `channel_transfer_proof: sender keeps a usable alias` |
| Slot reader on a plain `go` | `CC-004/control_go_stmt` | `BLOCKED concurrent_access_possible` |
| Native: separate completion channel for A | `CC-005/control_separate_channels` | `unsynchronized_release` reported |

## 6. Over- and under-ordering summary (effect on verification outcomes)

| Direction | Source | Effect |
|---|---|---|
| Over-ordering (hides violation) | one clock per channel (CC-005), RWMutex reader to reader (CC-006), tracker mutex (CC-007, race detector only), H-1 | False negative of `unsynchronized_release`; still caught if the access lands after the logical release (`use_after_free`) |
| Under-ordering (false violation) | CC-008 constructs | False `unsynchronized_release`; no unsoundness |
| Stronger-than-Go in the static join | CC-001, CC-002 | A Done by someone else is accepted as the join: unsound `lifetime_safety=proven` |
| Vacuous verification | CC-010 | `sound=true complete=true` with the state space cut at the first unbuffered send |

Findings by severity: P1 x8 (CC-001..CC-006, CC-007, CC-010), P2 x3 (CC-008, CC-009, CC-011), all Confirmed; three Hypotheses (H-1..H-3). No P0: no confirmed finding produces a transformed program, because `golife reclaim -all` reports `no_backend` for deterministic-release candidates; by my reading CC-004 (slots) is likewise report/validation only, not consumed by a code generator in this tree.
