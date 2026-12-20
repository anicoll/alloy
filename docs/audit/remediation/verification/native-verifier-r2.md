Independent verification: PR #106 (fix/native-verifier @ 65c77f3), round 2. CI `test`: SUCCESS. Mergeable: MERGEABLE against main 3af6480.

| Finding | Verdict |
|---|---|
| CC-005 per-message channel clocks | VERIFIED-WITH-RESIDUAL (stamp window, theoretical, as round 1) |
| CC-006 RWMutex read events | VERIFIED |
| CC-009 operand evaluated twice | VERIFIED |
| REPRO-001 os.Exit hides report | VERIFIED |
| N-1 unrecognised receive forms desynchronise counters | NOT FIXED for reflect channel ops (false clean AND complete); all syntactic `<-ch` forms VERIFIED |
| N-2 TryLock/TryRLock/context gaps | VERIFIED |
| N-3 tuple make plan binding | VERIFIED |
| N-4 directional channel views | VERIFIED (chan_dir: false violation gone) |
| struct-field send | residual false violation only (fails closed), unchanged |

## NEW DEFECT (blocks merge): reflect channel ops are silent, backstop does not fire
Receives/sends through `reflect.Value.Recv/Send/TryRecv/TrySend` or `reflect.Select` are not instrumented, not reported as a static gap, and the run-time backstop only fires when a receive finds NO stamped send. When a stamped send exists, the unstamped message shifts the k-th pairing and a receive acquires a clock it never received. Result: "no violations observed" plus complete=true on a program with a real violation.

Reproducers (verify/native-attacks-r2/, run with `golife run -shadow=native -plan=scope -dir <d> .`, plan=scope avoids unrelated plan gaps so that complete can be true):
- t2_S_refl: an unrelated goroutine sends msg via `reflect.ValueOf(done).Send(...)`, then G1 reads `a` and sends plainly; main does one plain `<-done` (gets the unrelated message) then `a = nil`. Real: G1's read is unordered with the release. PR: viol=0 complete=True rc=0.
- t2_S_reflsel: same with `reflect.Select` send. PR: viol=0 complete=True.
- t1_R_reflrecv / t1_R_reflsel: G1 sends msg1; a goroutine consumes msg1 via `reflect.ValueOf(done).Recv()` / `reflect.Select`; G2 sends msg2; main plain `<-done` then `a = nil`. PR: viol=0 complete=True.
Same result on origin/main, so not a regression, but it is exactly the "desync" class N-1 claims to close fail-closed. Suggested fix: emit a static gap for any use of `reflect.Value.{Send,Recv,TrySend,TryRecv,Close}` / `reflect.Select` / `reflect.MakeChan` when the file imports reflect (same mechanism as sync.* / context gaps).

## Round-1 attacks rerun (PR vs main, default plan)
All 31 rerun. N-1 reproducers desync_ifrecv, desync_rangeparam, desync_return, desync_selrecv, recv_expr, recv_expr2, recv_expr3: now violation (main: clean) - fixed. chan_dir: violation gone (N-4). tuple1: 6 -> 2, the 2 are true use_after_free of b (the analyser itself plans b's release after `b[0]=1`, before `read(b)`; native correctly flags it; separate pre-existing analyser issue, not from this PR). try_lock/rw_try: violation kept plus TryLock gap (incomplete). sel_send: select-send static gap. exitalias, logfatal: report_missing flagged (main: clean+complete for exitalias = false clean, now fixed). exit paths, rw_embed/rw_field (2 vs 1), goexit, panicmain, exitgo: violations found where main was clean. chan_field still false-violates (fail closed). pkgsend/xpkg multi-package: build fails on both.
Originals: CC-005 buffered/unbuffered viol=1 (main 0); CC-006 viol=1 (main 0); REPRO-CC-009 closes 1 (main 2); REPRO-OWN-001 osexit viol=2 (main 0). REPRO-CC-005 driver ported to ChanSend/ChanRecv with real channels: S1, S1c, S1d AGREE; S2 MISMATCH (stamp-window residual R-1, not physically reproduced). REPRO-CC-006 ported (SyncRAcquire/SyncRRelease): W1, W2, W3 AGREE. go test pkg/nativeshadow, internal/nativetransform pass.

## N-1 / backstop attack matrix (PR, plan=scope, 80 programs, gen.py)
Setup T1: G1 reads a, sends msg1; R consumes msg1 via form F; G2 sends msg2; main consumes msg2 via form F; a=nil (real violation). T2: unrelated sender via form S first, G1 second, main one receive.
Violation found with complete=true for every one of: plain, `v, ok :=`, `var v, ok =`, if-cond, call arg, arithmetic, switch tag, for-init, `go f(<-ch)`, `defer use(<-ch)`, receive in deferred closure, deferred direct call, closure, helper func, method, map-held channel, interface-held channel (`i.(chan int)`), struct-field channel, `<-chan` view, range-with-break, goroutine started inline receiving, and sends via map, interface, helper func, deferred closure, `chan<-` view.
Incomplete (gap, acceptable): every `select` (static "select: channel synchronization not tracked", also select with default, multiple ready cases, nil channel, time.After case: "select receive on a computed channel"), select send ("select send: ... not tracked"; t2_S_sel viol=0 but complete=false), receive on channel with no stamped send (time.After, reflect send + plain recv, global init: runtime "matches no instrumented send"). `v, ok := <-ch` after close: acquires close clock; b3_closed_viol found, b3_closed_ok clean (correct). Range with call operand (b10) found, evaluated once; range modified channel var (b12) found.
CLEAN+COMPLETE on violating program: only the reflect cases above.

## Range stamping semantics
sem1 (slice modified in loop with append, map delete in loop, map sum, range-int, string runes, range over call evaluated once) and sem2 (range-over-func with continue/break/return, iterator constructor called once, buffered channel range, call-operand channel range, nil map, goroutine producer): program stdout identical between `go run` and the instrumented run; call counts identical. (Arrays: `[3]int` tracked variable panics in registry (reflect Pointer on array) on BOTH main and PR, pre-existing, loud crash.)
Minor: for a range over a tracked slice that has already been released, each iteration now adds an `access_after_release ... ?` event (duplicate use_after_free), e.g. native_reclaim_goroutine 3 -> 6 violation lines. Same defects reported twice; no new class. Not blocking.

## Over-restriction (95 testdata dirs, main vs PR, default plan)
Identical viol/complete/gap output for all except:
- native_osexit/osexit: 0 -> 2 (intended, REPRO-001). syscall_exit: complete -> report_missing (syscall.Exit not rewritten; fail closed, justified).
- native_sync/n1_* : intended new detections; n1_try_lock: new TryLock gap (justified: no HB edge modelled).
- testdata/select_send: new "select send" gap and runtime "receive matches no instrumented send" (justified).
- spawn_return_fork: main 1 false violation -> 0 (the `fmt.Println(<-out, b[0])` receive was unrecognised on main; PR is correct: the read is ordered).
- panic_value: main printed an empty report (clean); PR reports outstanding_release (events now survive a recovered panic; justified).
- native_reclaim_goroutine 3 -> 6 (duplicate lines, see above).
- library_unknown_caller, xpkg/{kinds,processor_ok,processor_retain,storage}: non-main packages, report_missing now flagged instead of silently "complete" (justified).
- waitgroup_alias/unrelated_done/no_add: fixtures whose stock program panics with "negative WaitGroup counter" non-deterministically; differences are scheduling, report_missing is correct when it crashes.
No clean fixture that was complete+clean on main became incomplete except by a justified gap.

MERGE VERDICT: NOT VALID (N-1 not fixed for reflect channel operations: clean+complete on violating programs t2_S_refl, t2_S_reflsel, t1_R_reflrecv, t1_R_reflsel; needs a static gap for reflect channel ops. CI success, mergeable.)
