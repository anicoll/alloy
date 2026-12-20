Independent verification: PR #108 round 2 (fix/release-point, head c2cdd9e, based on 3af6480; origin/main is now 574a891 after #107, merge-tree is clean, GitHub reports MERGEABLE/CLEAN)

| Finding | Verdict |
|---|---|
| OWN-001 (+CF-002, DIFF-001, CC-003), including the round-1 spawn residual | VERIFIED |
| VER-001 (+ Truncated surfaced in ModelCheckReport) | VERIFIED |
| MUT-001 | VERIFIED (description now accurate) |
| CC-011 | deferred, not assessed |

1. Round-1 reruns. The round-1 attack sources (the ~60 shapes and "w06") are no longer on disk; only the audit reproducers survive in the scratchpad. I reran those and regenerated about 60 shapes (static, nested, generic, variadic, struct, ptr-to-slice, method, receiver, sub-slice, dup args, defer, closure, func value, interface, global store, joined spawn, tuple, plus the new-blocker set). Audit reproducers: REPRO-CC-003/sync_callee and CC-003/sync_variant release at `sum(t1)`/`use(t1)` (call_use) at PR head, with no violation under `run -shadow=native`. At origin/main the release is `*t2 = 1:byte (write_through)`, before the call, and use_after_free is reported. CC-003 and REPRO-CC-003 (goroutine closure) are the same at main and PR head (release moves to the call_use point; the shadow's unsynchronized_release on the closure-cell sites is identical on both trees, so it is not a change).
   Difftest, seeds 1000-1499 x simple/ambiguous/concurrent, 2 reps, at c2cdd9e: programs=1500 compiled=1500 with-candidates=1047 unsafe=0 errors=0. (Round 1 at main: unsafe=117; round 1 PR: 0 unsafe, 1062 with candidates. The 15 fewer candidates are the new blocker.)

2. New blocker `spawn_in_sync_callee` attacked. On the tracked value `b`, with a main-vs-PR comparison:
   - Callee with `go func(){...}()` and no join, directly (spawn), nested two levels (n8: outer->inner), generic callee, method callee, derived sub-slice and element pointer (`q := p[1:]`, `q := &p[1]`), and a value computed before the spawn: main has a false-clean candidate (release after `*t2 = 7` write_through) in every case. The PR head declines the site as unknown with `spawn_in_sync_callee` (the transitive case names the inner callee).
   - local errgroup-style `Group.Go(func() error{...})` called from the callee: blocked, with the callee `(*Group).Go` named.
   - `wg.Go(closure)` and `time.AfterFunc(closure)` with no join, and spawn via a function parameter (literal `go f()` and named `gof`): blocked (closure_capture_escape plus spawn_in_sync_callee).
   - Declined by existing blockers (the new blocker is not what protects them, and main declines them too): send on a channel to an already-running worker (channel_reference_transfer), store in a struct a pre-existing worker reads (store_escape, "through a parameter"), store in a global map (store_to_map), interface method whose implementation spawns (dynamic_call), `wg.Go(x.run)` and `time.AfterFunc(d, x.fire)` with a method value or NAMED function (store_escape on the holder struct), spawn via method value (store_escape), spawn from a slice of funcs.
   - Over-conservative as stated: a spawned goroutine that is joined by a channel receive inside the callee (p10) is declined. Joined WaitGroup spawn in a callee (r_join_spawn): the tracked-site's own candidate count drops 2 to 1, fail-closed.
   No false clean found. Not covered: `x/sync/errgroup` itself (not vendored; a local clone with the same shape was used).

3. tuple1 (`a, b := make(...), make(...); ...; read(b)`). origin/main: `release after *t4 = 1:byte (write_through)` at main.go:9, before `read(b)` at :10, so a false clean. PR head: `release after read(t3) (call_use)` at main.go:10:6, after the read. FIXED on the analyser side (the same program with the allocations on separate lines, t1split, reports no violation at PR head and a use_after_free at main). One residual remains, and it is not caused by this PR: with both allocations on the same source line, `run -shadow=native` still reports use_after_free/double_release/outstanding_release, because the shadow binds the release to the FIRST allocation of that line (events show `alloc 1 main.go:8`, `alloc 2 main.go:8`, `release 1 main.go:10`). The analysis is right (b, #2, after read) and the shadow misattributes. This happens at main as well. It fails closed in the shadow, but it is an allocation-identity bug in the native shadow/instrumentation (same-line alloc keying) that belongs to the native-verifier cluster. If a physical native reclamation keys allocations by line, it could free the wrong object; this should be checked there. It is not an OWN-001-class analyser false clean, so it does not block this PR.

4. CI and tests. `test` is SUCCESS on c2cdd9e (run 50613190195, headSha confirmed); mergeable=MERGEABLE, mergeStateStatus=CLEAN. I ran TestSeededRetirementIsDetectedAtTheSurvivingReader, TestNamedGoroutineSpawnIsTracked and TestNativeSyncCleanFixtures 3 times each at the PR head (alone, GOMAXPROCS=2): 9 of 9 PASS (about 40-70 s, 21-48 s and 53-92 s). They only fail if the binary is run from the wrong directory (0.01 s failures). No regression: the earlier failures were load timeouts. `go test -p 1 ./internal/lifetime ./internal/flow` passes.

5. Over-restriction. `golife analyse -format=json` at main vs PR head on cmd/demo and bench/{jsonparse,bytepipeline,compress,httpreq,cliparse,pprofparse}: site counts are identical (21/19/18/10/7/4/21), candidate counts are identical (demo 6, all the benches 0), and no decision changed. One release point changed on demo (worker.run -> demo.consume, load_scalar, the correct extension to call_use). The bench workloads have no candidates, so the new blocker is exercised only by the fixtures and my attacks.

6. Diff review. enteredByCall is recorded only for kind=="call", and Spawns and Captures are checked against it afterwards. go and defer remain on their existing paths. The VER-001 demotion applies only to Decision==candidate and the releaseAtScopeEnd condition. Truncated is copied into the report. No new unsoundness found.

Residual, outside this PR: same-line multi-allocation attribution in the native shadow (see item 3).

MERGE VERDICT: VALID
