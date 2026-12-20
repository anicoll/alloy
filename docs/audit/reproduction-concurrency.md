# Independent reproduction: concurrency, verification and architecture findings (#92 §14 step 7)

Reproducer: independent. Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, unmodified source, go1.27.5 linux/amd64, `GOMAXPROCS=2`,
`go test` not run (only `golife` commands and small drivers). Own fixtures are under `docs/audit/testdata/REPRO-<ID>/`; each has a README with the command.
The authors' fixtures were also rerun; "own variant" means a differently shaped program written for this reproduction.

## Summary

| ID | Verdict | Final severity | Duplicate of | One line |
|---|---|---|---|---|
| CC-001 | REPRODUCED | P1 | same root cause as CC-002 | Parent `Done` accepted as the child's join (named `go` shape only; closure shape declines) |
| CC-002 | REPRODUCED | P1 | same root cause as CC-001 | Early `Done` by another goroutine discharges the join |
| CC-003 | REPRODUCED, DIFFERENT (duplicate) | P0 (follows OWN-001) | OWN-001 | Callee accesses after the last direct access are not counted; same defect, goroutine form |
| CC-004 | DIFFERENT | **P0** (author: P1) | none | `golife reuse -slots` rewrites the program; a race-free program prints a different result |
| CC-005 | REPRODUCED | P1 | none | One clock per channel; deterministic driver reproduces for buffered and unbuffered |
| CC-006 | REPRODUCED | P1 | none | RUnlock then RLock treated as ordered; deterministic driver |
| CC-007 | REPRODUCED | P2 (author: P1) | none | Tracker mutex hides races from `-race`; Alloy assumes data-race-free input |
| CC-008 | REPRODUCED | P2 | none | 7 of 7 false `unsynchronized_release` cases; pointer-parameter WaitGroup is the common one |
| CC-009 | REPRODUCED | P2 | none | Operand evaluated twice (`<-pick()`, `close(f())`) |
| CC-010 | REPRODUCED | P1 | none | cap 0 stops the model; the same program with cap 1 explores 13 steps and finds violations |
| CC-011 | REPRODUCED | P2 (amplifies CC-001/002/003) | related to VER-001, ARCH-005 | Any unsupported construct suppresses every model violation |
| VER-002 | REPRODUCED | P2 | none | State hash omits caller frames; own variant flips `violations=5` to `0` |
| VER-003 | REPRODUCED | P2 | none | `verify -differential -format=json` exits 0 with `"ok": false` |
| VER-005 | REPRODUCED | P2 | CC-003 and OWN-001 are unvalidatable because of it | `cmd/demo`: `plan_validated 0`, `plan_ambiguous 10`; failures are blamed on scope-exit fallback |
| ARCH-002 | REPRODUCED, DIFFERENT (wider) | P2 | none | Two bounds unenforced, `MaxSteps` cumulative, and `MaxGoroutines` is compared with a counter shared with object ids |
| BASE-008 | REPRODUCED; test-schedule bug, not a verifier defect | P3 | none | Instrumented release follows `close(finished)`; three outcomes under perturbation |

No finding was refuted. One severity was raised (CC-004 to P0), one lowered (CC-007), and CC-003 is merged into OWN-001.

## CC-001, CC-002 (static WaitGroup join)

Own variants: `REPRO-CC-001` (child `scan` loops 5M times and never calls `Done`; parent calls `wg.Done(); wg.Wait()`),
`REPRO-CC-002` (`work(p, wg, quick)`; one goroutine reads and never signals, a second signals at once).

    $ golife analyse -dir REPRO-CC-001 .
    properties  lifetime_safety=proven ownership_closure=proven ...
    decision  candidate, unique transfer
    release   after (*sync.WaitGroup).Wait(t2) (wait_join) in fx.main
    model_check sound=false complete=true violations=1 unsupported=1

    $ golife analyse -dir REPRO-CC-002 .     (same decision; model_check violations=2 unsupported=1)

Scope refinement: the closure shape `go func(){ for ... }()` with the parent's `Done` is declined (`terminal_release_point ... another iteration/path`).
Only named-function goroutines reach the bad proof. Root cause location confirmed (`check.go` `joinedBorrow`, `plainDones`/`doneAfterAllAccesses` run against the callee CFG);
CC-001 and CC-002 are two entry points to one defect (the Done is not bound to the goroutine that accesses the value) and one fix covers both.
Severity: P1 stands (§15 "A synchronization relationship is incorrectly established"). It is arguably P0 ("live allocation classified reclaimable") but no backend consumes `wait_join` candidates (`reclaim -all`: `no_backend`).

Regression fixture shape: `analyse` golden on a package with (a) a parent-issued Done and a named reader without Done, (b) two spawns of one function where one returns early; expect site `decision unknown`, no `release` line.

## CC-003 and OWN-001

Own variants: `REPRO-CC-003` (goroutine: `go func(){ sum(b) }()`, `sum` loops over `b`) and `REPRO-CC-003/sync_callee` (`b[0]=1; sum(b)`).

    REPRO-CC-003:             decision candidate; release after *b (load_ref) in fx.main$1
    REPRO-CC-003/sync_callee: decision candidate; release after *t2 = 1:byte (write_through) in fx.main
    native on sync_callee:    access_after_release #1 main.go:7   (repeated per loop iteration)

This is the OWN-001 defect (`internal/flow/trace.go` `stepCall` crosses into the callee by enqueueing the parameter and records no access at the call; `releasePoints` check.go:958 then counts only terminal-function instructions). CC-003's goroutine form is OWN-001's `goroutine_chain`. Treat as one finding: severity follows OWN-001 (P0 analyser claim). CC-003's own note that "the native verifier cannot validate it" is VER-005 (cross-function release excluded). The author's file:line for root cause was "not established"; this is it.

## CC-004 (slot reuse and library-started goroutines): DIFFERENT, P0

Static part reproduced for the author's `wg_go` and `afterfunc` and for an own variant using `context.AfterFunc`: `ELIGIBLE`; the `go func(){}` control is `BLOCKED`.
The author states the finding has no consumer ("report/validation only"). That is wrong: `golife reuse -slots` consumes the eligibility and rewrites the code.

`REPRO-CC-004` is a deterministic, race-free program (reader snapshots `c.slots[0]` inside `wg.Go`, hands off through two channels, `Put` replaces the slot in between):

    $ golife slots -dir REPRO-CC-004 .                    ELIGIBLE ... (*fx.Cell).Put replace
    $ golife reuse -slots -out /tmp/o4 -dir REPRO-CC-004 . 1 transformed, 0 rejected
    stock        (go run -race .):                         reader sees old!
    transformed  (go run -race -overlay ... .):            reader sees new!

Both runs are clean under `-race`; the stock result does not depend on the scheduler. The same program with `go func(){...}()` is `BLOCKED` and `reuse` rejects it. By §15 this is P0 (storage reused while an outstanding reader exists; valid program transformed into different observable behaviour). It needs `-slots` (opt-in) and only the `[N][]byte` slot shape, which limits reach but not severity.
Root cause location confirmed (`slotgen/analyse.go` concurrency set from `ssa.Go` only). Native `-plan slots` on the author's `wg_go` reports `unsynchronized_release`; on my `context.AfterFunc` variant it reports only `unknown_access`, so the native layer is not a reliable backstop.
Fixture shape: `reuse -slots` test on `REPRO-CC-004` asserting the program is rejected (or output unchanged), plus `control_go_stmt`. Fix: closures passed to any call that may run them on another goroutine (`wg.Go`, `AfterFunc`, `context.AfterFunc`, `time.AfterFunc`, `http` handlers, unknown callees) are concurrent roots.

## CC-005, CC-006 (sleep-forced reproducers): a deterministic variant was built

End to end, the author's programs reproduce (`unsynchronized_release` absent in 5/5 runs of `CC-005/buffered`, `CC-005/unbuffered`, `CC-006`; present in 5/5 of `control_separate_channels`), but they are sleep-ordered. A scheduler-independent end-to-end program is impossible by construction: the defect is that the tracker reports ordering Go does not provide, so any ordering that forces the observed schedule without sleeps adds a real edge that legitimately orders the accesses.

What I managed: driving the tracker's event API directly (`REPRO-CC-005`, `REPRO-CC-006`). Each actor is a real goroutine (clocks are keyed by goroutine id); a Go channel the tracker never sees sequences the script. The history under judgement is the list of tracker calls, judged against the Go memory model.

    $ GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-005
    MISMATCH S1 buffered, recv pairs with B (first send); A unordered     memory model: violation=true  tracker reported=false
    AGREES   S1c control: recv pairs with A (first send)                  violation=false tracker reported=false
    AGREES   S1d control: A sends on its own channel                      violation=true  tracker reported=true
    MISMATCH S2 unbuffered: A blocked in send (pre-stamped), recv pairs with B   violation=true  tracker reported=false
    $ GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-006
    MISMATCH W1 reader RUnlock then reader RLock (CC-006)                 violation=true  tracker reported=false
    AGREES   W2 control: writer Unlock then RLock                         violation=false tracker reported=false
    AGREES   W3 control: reader RUnlock then Lock                         violation=false tracker reported=false

Limit: the CC-006 driver replays the calls `transform.go:1586-1594` emits (RUnlock to SyncRelease, RLock to SyncAcquire on the same key); the tracker API has no reader/writer distinction, so the fix needs a new event, not only a transform change. Both fixtures are deterministic regression tests for a fixer (they exit 1 until fixed).
Severity: P1 stands for both (§15 "synchronization relationship incorrectly established"); effect is a missed `unsynchronized_release`, dynamic `use_after_free` still catches access after the logical release.

## CC-007 (tracker mutex): severity lowered to P2

Author's `CC-007`: plain `go run -race` gives 1 report per run (3/3), `golife run -shadow=native -race` gives 0 (3/3). Reproduced. LIMITATIONS.md:60 states Alloy "assumes data-race-free input" and makes no data-race claim, and lifetime verdicts use their own clocks, so this is a tooling caveat (`-race` over the instrumented build proves nothing) rather than a soundness defect. P2; the fix is documentation, or run `-race` on the uninstrumented program.

## CC-008 (under-ordering)

All seven reproducers print a false `unsynchronized_release` (`waitgroup_pointer_param` also `unknown_access`). I checked each program is correctly synchronized under the Go memory model (atomics, `context` cancel, `close` via defer, receive-before-send on unbuffered channels, receive in an `if`, `wg.Go`). Own check: a WaitGroup reached as `p.wg` (struct field) and as a local `wg` are fine; only the pointer-variable key is wrong. Practical impact is the pointer-parameter case (`worker(buf, &wg)`), the most common Go idiom. P2 stands: fails closed, no hidden violation.

## CC-009 (operand evaluated twice)

`CC-009`: plain `received 7 pick calls 1`, instrumented `received 7 pick calls 2` with `Analysis complete`. Own variant `REPRO-CC-009`: `close(f())` prints `closes 1` plain, `closes 2` instrumented. Reproduced; P2 stands (verification build only, and it still claims completeness).

## CC-010 (unbuffered channels vacuous model) and CC-011

Author's `CC-010`: `model_check sound=true complete=true violations=0 bounds={steps:2 schedules:3}`; alloc3 is a `candidate`. Controlled experiment `REPRO-CC-010`: the same program with only the capacity changed, `make(chan []byte, 1)`, gives `steps:13`, `violations=2`, `complete=false`, and one fewer candidate. So cap 0 is what truncates the exploration. My other shapes (sender or receiver goroutine, `chan int`) reported `complete=false` after 4 steps, so the "sound and complete" label appears for the author's shape only, but the exploration stops early for all of them and the static decision is unaffected by the model. P1 stands.
CC-011: confirmed in `modelcheck.go:134-139` (`case len(rep.Unsupported) > 0` is evaluated before the violation case). In my `REPRO-CC-002` and `REPRO-CC-003/sync_callee` the model reports `violations=2` and `violations=1` with `unsupported=1` and the site stays `candidate`. Nuance: the model's violation is for the scope-end release it synthesises, not the analyser's release point (VER-001), so the counterexample is evidence, not proof, for the analyser's plan. P2 on its own; it is why CC-001/002/003 are not caught.

## VER-002 (state hash drops caller frames)

Author's `once/twice/different`: `violations=5`, `0`, `5`. Own variant (`peek(buf)` called 1, 2, 3 times, then `go worker(buf, ch)`):

    peek x1  model_check sound=false complete=true violations=5 ... steps:8
    peek x2  model_check sound=true  complete=true violations=0 ... steps:4
    peek x3  model_check sound=true  complete=true violations=0 ... steps:4

A second call from a different site with an identical callee frame hits the visited set (`machine_ops.go:391-436` hashes only the top frame and channel lengths). Site status stayed correct (`model_violation` from the deterministic `ShadowRun`), so P2 as stated. I did not construct a violation that only the exhaustive explorer finds (VER-H2), so the P1 case is untested.

## VER-003 (JSON exit status)

Text: exit 1. JSON: exit 0, `ok = False` (author's `VER-003`). Reproduced; `verify.go:141-149` returns 0 after encoding, before the failure path. `run -shadow=native -format=json` returns 1 on violations, so only `verify` is affected. Also `-emit-fixture` is only reachable in text mode. P2 (it silently passes a CI gate), fixture shape: run `verify -differential -format=json` on the DIFF-001 program, assert exit 1 and `ok:false`.

## VER-005 (cross-function plans not validated)

    $ golife run -shadow=native -plan=analyser -format=json ./cmd/demo
    plan_validated 0, plan_ambiguous 10, complete false, violations 11, allocations_observed 11
    $ golife verify -differential ./cmd/demo     exit 1, "DIFFERENTIAL VERIFICATION FAILED", 7 discrepancies

The analyser proposes the release at `consume` (`main.go:41:8`, `:65`, `:114`, ...); the native layer drops each plan (`transform.go:1902`, `bindPlan`: "release lies in a different function") and falls back to scope exit, so "released at main.go:38" (end of `launch`) is blamed on the analyser. Reproduced. I did not rerun the poison oracle (`TestCheckFile`), so that sub-claim is the author's. P2 stands, but it means every cross-function plan, including the ones in CC-003/OWN-001, has no native validation at all.

## ARCH-002 (model bounds): DIFFERENT, wider

`REPRO-ARCH-002` (`go run ./docs/audit/testdata/REPRO-ARCH-002`):
1. `MaxAlloc=1, MaxChannelDepth=1` and defaults give identical `sound=true complete=true StepsTaken:24` for 8 allocations and a capacity-6 channel; only the printed bound differs.
2. A program whose single schedule is 15 steps is truncated at `MaxSteps=40` (`complete=false steps_taken=40`), so the budget is cumulative over the exploration, contrary to the "per schedule" comment (`model.go:189`).
3. New: `MaxGoroutines` is compared (`machine_ops.go:152`) with `world.nextID`, a counter that object identities also draw from (`machine_ops.go:65-72`). A program with one spawned goroutine and one extra allocation exceeds the default bound of 4: `1 goroutine + 1 earlier allocations: complete=false`. It fails closed (precision), but the reported bound is not what is enforced.
P2 stands.

## BASE-008 (channel_signal_class flake): test-schedule bug, not a verifier defect

`testdata/adversarial/channel_signal_class` claims the violating schedule is forced, but the instrumented worker is

    SyncRelease(finished); close(finished); ReleaseValue(buf, ":28")   // scope-exit release AFTER close

so main's `<-finished` returns before the release executes and main's access (`:44`) is unordered with it. I built the instrumented binary once (`REPRO-BASE-008/instrument`) and ran it with `ALLOY_PERTURB_SEED` (the repository's own yield perturbation, no extra CPU load):

    GOMAXPROCS=1, 400 runs: 400 use_after_free        GOMAXPROCS=2, 400 runs: 400 use_after_free
    perturb seeds 1-3, 450 runs: 400 use_after_free, 40 unsynchronized_release only,
                                 7 outstanding_release + unsynchronized_release, 3 outstanding_release only

(11% non-matching under perturbation; the author's 2% was under CPU load.) In each odd run the verifier reports a violation that is correct for that schedule (the release really is unordered with the access, or main exited first), so the verifier did not miss anything; the test (`native_adversarial_test.go:30`) pins the class to `use_after_free`. Fix: close(finished) after `worker()` returns (`REPRO-BASE-008/fixed`: 600/600 `use_after_free` under perturbation), or accept any of the three classes for this fixture. P3. Side note: the same placement means scope-exit releases are never ordered after a signal sent in the same function, which makes the native layer's `use_after_free` for such programs schedule-dependent by design.

## Hypotheses

Not assigned; none attempted.
