Independent verification: PR #106 (fix/native-verifier @ 7d92ad7) vs pinned 8025452

| Finding | Verdict |
|---|---|
| CC-005 per-message channel clocks | VERIFIED-WITH-RESIDUAL |
| CC-006 RWMutex read events | VERIFIED |
| REPRO-001 os.Exit hides report | VERIFIED |
| VER-003 JSON exit status | VERIFIED |
| CC-009 operand evaluated twice | VERIFIED |
| BASE-008 flaky channel_signal_class | VERIFIED-WITH-RESIDUAL (fixture edit only; flake not reproducible on main either, 15/15 stable) |
| ARCH-001(b) column binding | VERIFIED-WITH-RESIDUAL (see N-3) |
| CC-007/CC-008 visibility | VERIFIED (sync.Once/Cond/Map/Pool/atomic gap emitted; context.* not listed, false-violation direction only) |

## Original reproducers
- CC-005 buffered/unbuffered fixtures now: `unsynchronized_release ... G2 at main.go:16`, exit 1 (was silent). Control still reports.
- REPRO-CC-005 driver ported to ChanSend/ChanRecv: S1, S1c, S1d AGREE; S2 MISMATCH (see residual R-1).
- CC-006 and REPRO-CC-006 (ported to SyncRAcquire/SyncRRelease): W1 AGREES (violation), W2/W3 controls AGREE.
- CC-009 / REPRO-CC-009: instrumented run prints `pick calls 1` / `closes 1` (was 2).
- REPRO-OWN-001 osexit and osexit_control: use_after_free reported, exit 1.
- VER-003: `verify -differential -format=json` exit 1 (main: 0), text exit 1.
- Regression tests (4 cmd/golife, new pkg tests) pass at head; the 4 cmd/golife tests FAIL at origin/main (pkg tests don't compile there: they use the new API, so they are coupled to ChanSend/ChanRecv names, though they assert violations, not internals).

## Attacks
Held (correct or declined with reason):
- Exit paths: log.Fatal -> "Analysis FAILED ... no report", exit 1, JSON report_missing=true; `exit := o.Exit` alias -> FAILED; runtime.Goexit in main, panic in main, os.Exit in goroutine, `defer os.Exit(3)`: report emitted, violation shown. No exit path produced a false clean.
- RWMutex via embedded struct, named field, defer RUnlock, TryRLock: the reader/reader violation is now found (main found 1 of 2). Writer-vs-reader controls stay clean.
- select with channel ops: gap "select: channel synchronization not tracked" emitted.
- No false clean from any of the exit-path or RWMutex variants.

## Residuals, with false-clean assessment
R-1 (stamp window, fixer-stated). Scripted S2 still gives tracker clean where the memory model says violation. Not physically reproduced: 70 perturbed runs of a two-sender race always paired correctly (Go queues FIFO in stamp order). Theoretical false clean, narrow.
R-2 (range exit does not acquire close). Gives false violation only (range_close: violation; same on main). Not a false clean.

## New defects
N-1 FALSE CLEAN, no gap emitted: receives the transformer does not recognise desynchronise the per-channel counters. `if <-ch > 0`, `x := 1 + <-ch`, `f(<-ch)` are not instrumented and not reported as gaps. The k-th instrumented receive then pairs with the wrong send stamp and acquires a clock the program never received.
Reproducer (/tmp/claude-1000/s/448568386658/scratchpad/atk/desync_ifrecv/main.go, recv_expr3): G1 reads a then sends msg1 on a cap-2 channel; a goroutine consumes msg1 via `use(<-done)`; G3 sends msg2; main does `<-done` (msg2) then `a = nil`. Real program: G1's read is unordered with the release. Tracker: "Analysis incomplete — no violations observed" with only the unrelated plan gap, exit 0. Same result at origin/main (merged clock), so not a regression, but the PR's per-message claim only holds if every channel op is instrumented, and that is not checked or flagged. Suggest: gap on any `<-ch` not in a recognised statement form, and on sends/receives in select, other files, or library code.
N-2 TryLock/TryRLock not modelled and not flagged: a successful TryLock gives no acquire. Valid program (try_lock) reports a false violation; no false clean found.
N-3 ARCH-001(b) incomplete: `a, b := make(...), make(...)` on one line still binds b's planned release to a (planVars names both; alphabetical first wins). Output unchanged from main: use_after_free on #1, double_release, "allocation #2 never released". The separate-statement forms (native_oneline, _rev) are fixed.
N-4 (pre-existing, false violations): directional channel params (`chan<- int` vs `chan int`) key differently in the `any` map, so valid handoffs report a violation (chan_dir). Struct-field channel `w.done <- 1` also false-violates because the access to w follows the stamp.

## Over-restriction
Compared main vs PR native output on 10 testdata dirs (channel_buffered, closure_spawn, model_checked_join, mutex_publication, interface_send, deferred_read, channel_signal_class, branch_two_exits, loop_alloc, native_loop): identical. Valid worker pipeline, close-broadcast, and range pipeline: same as main, no new violations. Only extra violation counts are the intended CC-006 ones.

## Diff review
No new unsoundness found beyond N-1. rewriteOSExit is syntactic, only in the file holding main and ignores local shadowing of `os`; multi-package modules still fail to build under native (pre-existing).
