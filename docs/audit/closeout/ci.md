# Closeout review: CI and subprocess reliability (#92 section 5)

Baseline: origin/main 1f7260d (go1.27.5 linux/amd64). Findings only; no implementation, workflow or test code changed.
Reproducers: `docs/audit/closeout/testdata/CIR-002/` (CIR-002 to CIR-005) and `CIR-006/`. Measurements were taken with
`GOMAXPROCS=4 go test -p 2` on a shared 6-core machine (load average 0.5 at start, about 7 during the run).

## 1. Findings

| ID | Sev | Class | Summary |
|---|---|---|---|
| CIR-001 | P2 | Observed | `ci.yml` has no `go test -timeout` and no `timeout-minutes`. The Go default (10 min per package) is the only bound on tests; the smoke steps and the job are bounded only by the 360-minute GitHub default. `cmd/golife` takes 273-493 s on CI, up to 82% of the default. |
| CIR-002 | P1 | Observed | `golife run -shadow=native` has no timeout on `go mod tidy`, `go build` or the instrumented run (shadow.go:249, 262, 271). `-timeout` is parsed and passed to `runShadowNative` but never used there. A sleeping, spinning or deadlocked target hangs golife for ever; an external kill of golife orphans the instrumented child. |
| CIR-003 | P1 | Observed | `golife verify -timeout` ("timeout for each execution", default 30s, verify.go:78) is passed to `runInstrumented` (verify.go:124, 266) and never used. Same hang, same orphaning. |
| CIR-004 | P2 | Observed | `run -exec -timeout` (shadow.go:401-406) uses `CommandContext` on `go run`. The kill hits `go run`, not the compiled target, which holds the output pipe, so `CombinedOutput` waits for it: `-timeout=3s` against a 20 s program took 21 s. For a true hang it never returns. A timed-out target is reported inside `target_execution` (`exit_code -1`, `signal: killed`) while golife exits 0 and `complete` stays true. |
| CIR-005 | P2 | Observed | `verify -differential` discards the instrumented run's exit error (`runOut, _ :=`, verify.go:414). A killed or crashed instrumented child is added to `gaps` but the verdict is `ok: true`, exit 0, and the text headline is "~ no violations observed within instrumented coverage". `run -shadow=native` on the same kill exits 1 with "Analysis FAILED". |
| CIR-006 | P2 | Observed | difftest `Harness` with `AllowExit=true` (used by the main corpus tests): a timeout kill becomes the text `EXIT:signal: killed`. If stock and poisoned runs both hang the strings are equal, so `Check` returns `Err=""`, `Mismatch=false`. A hang is read as "no violation". |
| CIR-007 | P3 | Observed | About 60 `exec.Command` calls in tests (cmd/golife, internal/reuse, difftest) have no context or deadline. The only bound is the package timeout, which kills the whole package with a goroutine dump, not the one hung fixture. `docs/audit/scripts/difftest.sh:14` runs with `-test.timeout 0`. |
| CIR-008 | P3 | Observed | Other launches are unbounded but fail visibly: `coverage/escape.go:130` (`go build -gcflags=-m`, error returned), `reuse.go:1238` (`go env GOROOT`, falls back to `runtime.GOROOT`), `native_report.go:158,167` (overhead builds/runs, error printed, result omitted), `bench/pair/main.go:135,152` (error returned). `bench/reproduce.sh:41` bounds the native plan run at 900 s but treats exit 124 like "violations or failed", continues and exits 0; the timed-out golife leaves its child running. |
| CIR-009 | Positive | Observed | Fail-closed paths hold: an instrumented child killed externally gives "Analysis FAILED" exit 1 (text) and `complete:false, report_missing:true` exit 1 (JSON); a runtime `fatal error: all goroutines are asleep` gives the same. |
| CIR-010 | Info | Observed | Concurrency fixtures are stable at the baseline (section 4). All 4 historical CI failures (of 100 runs) are the BASE-008 class and predate #106. |

## 2. CI configuration (CIR-001)

`.github/workflows/ci.yml:12-27`: one job `test`, steps `go vet ./...`, `go test ./...` (line 21-22), then two `go run` smoke steps. No `timeout-minutes`, no `-timeout`, no `-p`.

Per-package durations at the baseline, `GOMAXPROCS=4 go test -p 2 -json ./...`, 51 packages, all pass, wall 7 min 7 s:

| Package | Seconds |
|---|---:|
| cmd/golife | 423.0 |
| internal/reuse | 212.4 |
| internal/lifetime | 74.5 |
| internal/audit/difftest | 22.0 |
| internal/coverage | 19.0 |
| internal/reclaim, internal/appendgen | 10.3 each |
| all other packages | under 8 each |

Slowest tests (seconds): reuse `TestAuditFixturesKeepBehaviour` 122.9, golife `TestNativeSyncSeededFixtures` 90.4, `TestRegionsRejectsBadScope` 57.1 (a parent that also builds golife and runs sub-tests), `TestNativeAdversarialDetection` 56.9, reuse `TestSlotAuditRegressions` 48.7, `TestNativeSyncCleanFixtures` 35.3, `TestSeededRetirementIsDetectedAtTheSurvivingReader` 23.1, lifetime `TestMutantsUnknown` 19.3. The slowest single native fixture subprocess run was 2.84 s (median adversarial run 0.49 s, max 1.79 s).

On CI (from `gh run view --log`), `cmd/golife` took 401.7 s (1f7260d), 492.8 s (3110ac5), 343.8 s (16a9c5b), 273.0 s (e3bfaf0), 416.9 s (3af6480), 381.6 s (8025452). The worst is 82% of the Go 10-minute default, which is the BASE-002 risk: under a load spike the default panics the package. The 10-minute default does bound a hung test, so the unbounded parts are the smoke steps and the job itself.

## 3. Subprocess inventory

Timeout column: none = no deadline; ctx = `CommandContext` deadline. "On timeout" says what the caller reports.

### Non-test code

| file:line | Launch | Timeout | On timeout, kill or failure |
|---|---|---|---|
| cmd/golife/shadow.go:249 | `go mod tidy` (native run) | none | error: "go mod tidy failed", exit 1. A hang is a hang. |
| cmd/golife/shadow.go:262 | `go build` instrumented (native run) | none | error exit 1; hang is a hang |
| cmd/golife/shadow.go:271 | run instrumented binary | none (`-timeout` ignored, CIR-002) | hang. If killed from outside: `report_missing`, exit 1 (fail closed). |
| cmd/golife/shadow.go:404 | `go run` for `-exec` | ctx, kills `go run` only (CIR-004) | `target_execution.error="signal: killed"`, golife exit 0, `complete:true` |
| cmd/golife/verify.go:387 | `go mod tidy` | none | prints error, returns an empty report with no gap list (see below) |
| cmd/golife/verify.go:400 | `go build` | none | same empty-report path |
| cmd/golife/verify.go:413 | run instrumented binary | none (`-timeout` ignored, CIR-003) | hang; if killed, error dropped, gap added, `ok:true` (CIR-005) |
| cmd/golife/native_report.go:158, 167 | overhead baseline build and 5 runs | none | error printed to stderr; overhead omitted |
| internal/coverage/escape.go:130 | `go build -gcflags=-m` | none | build error returned as error |
| internal/reuse/reuse.go:1238 | `go env GOROOT` | none | falls back to `runtime.GOROOT()` |
| internal/audit/difftest/harness.go:90 | `go build`, stock/poisoned run, golife | ctx from caller (tests pass `context.Background()`); runs get `h.Timeout` (10 s in tests) | `EXIT:signal: killed` text (CIR-006) |
| bench/pair/main.go:135, 152 | `git rev-parse`, workload runs | none | error returned |
| bench/reproduce.sh:41 | `timeout 900 golife run -shadow=native -plan=reclaim` | 900 s (shell) | exit 124 treated as "violations or failed", script continues, exit 0 |

verify.go:387-409: a failed `go mod tidy` or `go build` returns `&NativeReport{Events: [], Violations: []}, nil` with no unsupported entry. Only a stderr line records the failure; whether the differential then says "no violations" was not exercised here (it is a build failure, not a timeout) and is listed as Unknown.

### Test code

Every `exec.Command` in `cmd/golife/*_test.go` (about 50 sites: native_adversarial_test.go:23,60,65,79,93,97; native_run_helpers_test.go:46; native_sync_test.go:16,26,100; native_verifier_fix_test.go:35,42,74,124; native_plan_test.go:175,180; reuse_*_test.go; appends/regions/slots tests; provenance_test.go:61 `go run`), `internal/reuse/reuse_test.go:27,32` and `internal/audit/difftest/difftest_test.go:29` has no deadline. Several discard the error (`out, _ := ...`), which is safe only because the assertions require positive evidence (an `ALLOY EVENT` line, an expected class) in the output.

### Experiments (golife built from the baseline; fixtures in testdata/CIR-002)

```
$ golife run -shadow=native -timeout=3s -dir .../sleep_forever .      # outer `timeout 25`
exit=124 elapsed=25s         (no output; golife never returned)
$ ... spin_after_use .         exit=124 elapsed=25s
$ ... deadlock .               exit=124 elapsed=15s   (a timer goroutine defeats "all goroutines are asleep")
$ golife run -shadow=native -timeout=3s ... &  (12 s later)  golife still running: yes
  ps: 3431992 3431866 00:11 instrumented
  kill -KILL golife ->  3431992 ppid 1057 (reparented) instrumented   still running
$ golife verify -differential -timeout=3s -dir .../sleep_forever .  &  (12 s later) alive: yes
```

Contrast, a deadlock the Go runtime detects (select{} goroutine, no timer):

```
fatal error: all goroutines are asleep - deadlock!
...
Analysis FAILED — the instrumented program ended without producing its report; no claim is made about violations (exit status: exit status 2)
exit=1
```

External `kill -KILL` of the instrumented child while golife waits:

```
run text:   Analysis FAILED — ... (exit status: signal: killed)         exit=1
run json:   "complete": false, "report_missing": true, "coverage_gaps": 1  exit=1
verify:     ~ no violations observed within instrumented coverage; 1 unsupported construct(s) unverified
            GAPS: the instrumented program ended without producing its report; absence of violations proves nothing
            exit=0
verify json: "gaps": [ "the instrumented program ended without producing its report; ...", ... ]  "ok": true   exit=0
```

Note the verify gap list also contains `time.Sleep` as unmodelled, so a program with only the kill would also read as a gap; the point is that the kill is demoted to the same severity as an unsupported construct and exit 0.

`-exec` (CIR-004), `sleep_20s` fixture:

```
$ golife run -exec -timeout=3s -format=json -dir .../sleep_20s .
exit=0 elapsed=21s
  "target_execution": { "exit_code": -1, "output": "1", "error": "signal: killed" }
```

difftest (CIR-006), `go run ./docs/audit/closeout/testdata/CIR-006 <golife>`; a program that prints 7 then spins:

```
AllowExit=false: Err="stock program nondeterministic or failing: 7\nEXIT:signal: killed " Candidates=0
AllowExit=true:  Err="" Candidates=1 Poisoned=1 Mismatch=false StockOut="7\nEXIT:signal: killed " PoisonedOut="7\nEXIT:signal: killed "
```

Both runs were killed, the strings are equal and the verdict is "no mismatch".

## 4. Concurrency-sensitive fixtures

Concurrency-sensitive code: adversarial fixtures (`channel_signal_class`, `early_waitgroup_done`, `release_before_goroutine_observed`, `closure_alias_observed`), `native_sync` and the wait-group matrix, `pkg/nativeshadow` happens-before tests, `internal/nativetransform`, `internal/typedreset`, model frontend.

| Run | Result |
|---|---|
| `-count=20` pkg/nativeshadow, internal/nativetransform, internal/typedreset, internal/model/... | all ok (frontend 63.8 s, typedreset 12.9 s) |
| `-race -count=20` pkg/nativeshadow, nativetransform, typedreset | all ok (typedreset 57.2 s) |
| `ALLOY_STRESS_REPS=20` cmd/golife `TestNativeAdversarialDetection`, `TestNamedGoroutineSpawnIsTracked`, `TestUnsynchronisedFixturesAreNotAcceptedAsSafe`, `TestNativeRunResultSeparatesDiagnostics` (20 repetitions per fixture and GOMAXPROCS 1/2/4/8, over 880 adversarial runs) | ok, 458.7 s, no flake |
| `-count=5` cmd/golife native sync, os.Exit, missing-report, channel-operand, receive-form, TryLock and reflect tests | ok, 487.8 s, no flake |

A plain `-count=20` of cmd/golife was not run: one pass is about 7 minutes. `ALLOY_STRESS_REPS` is the repository's own repetition knob (native_run_helpers_test.go:18) and CI does not set it, so CI runs each cell twice.

Historical failures: of the last 100 CI runs 96 succeeded and 4 failed, all in `TestNativeAdversarialDetection`: 50548046025 (a7c48e8, main) `channel_signal_class/P4/0`; 50536901811 (5a9ad64, main) `channel_signal_class/P4/1`; 50535503363 (bdb0346, PR) the same test; 50543221088 (346f259, PR) `early_waitgroup_done/P4/1` ("observed violation classes: []"). All are on 2026-12-19/20 before #106; `early_waitgroup_done` was already forced by an atomic spin at the baseline fixture. No CI failure appears after the #106 merge (19:51 on 12-20).

## 5. CI history

Last 15 runs on main (workflow CI), all success; duration is start to finish of the single job:

| Run | Commit | Seconds |
|---|---|---:|
| 50675887725 | 1f7260d (#112) | 431 |
| 50673692313 | 3110ac5 (#109) | 532 |
| 50672085959 | 16a9c5b (#106) | 377 |
| 50617222002 | e3bfaf0 (#111) | 300 |
| 50616802711 | 341a785 (#108) | 333 |
| 50613266559 | 574a891 (#107) | 316 |
| 50611684578 | 3af6480 (#110) | 451 |
| 50611221029 | 491d2bd (#103) | 295 |
| 50611213809 | 3476fda (#104) | 454 |
| 50611206902 | ecf9eef (#105) | 358 |
| 50611201024 | cc70e2f (#102) | 300 |
| 50611195099 | ef0a810 (#101) | 312 |
| 50611188479 | ca47810 (#100) | 403 |
| 50611180986 | 3012d78 (audit storage, transformation, runtime) | 410 |
| 50611174104 | 34a63f5 (#96) | 422 |

Over the last 100 runs the successful ones range 164-534 s, median 318 s. The "Test" step of 1f7260d took 404 s of 431.

Audited revision 8025452: run 50563558931, push to main, success, 414 s (golife package 381.6 s).

Fix merges, merge commit on main and the PR head run:

| PR | Merge commit run (main) | PR head run |
|---|---|---|
| #106 | 16a9c5b success 377 s | f96cd57 success 480 s |
| #107 | 574a891 success 316 s | 127ef24 success 317 s |
| #108 | 341a785 success 333 s | c2cdd9e success 450 s |
| #109 | 3110ac5 success 532 s | f0486b2 success 500 s |
| #110 | 3af6480 success 451 s | da4893d success 313 s |
| #111 | e3bfaf0 success 300 s | c20045a success 461 s |
| #112 | 1f7260d success 431 s | 74c48e4 success 531 s |

## 6. Recommendations (not implemented)

Values are derived from the measurements above: cmd/golife is 273-493 s on CI, the slowest single fixture is 2.84 s.

1. `go test -timeout 20m ./...` in `ci.yml`. About 2.4 times the worst CI package time (493 s), 2x the loaded local time (423 s). It removes the BASE-002 margin problem (default fails at 600 s under load) without hiding a hang. Do not use 0 or an hour. Local and PR instructions should use the same flag.
2. Job `timeout-minutes: 25` on `test`; the worst full job observed is 534 s, so this is about 2.8x. Per-step `timeout-minutes: 5` on the two smoke steps (they take 0-2 s).
3. Subprocess timeouts in golife, separate for build and run so a slow build cannot be mistaken for a hang: `go mod tidy` and `go build` 5 min each (`context.WithTimeout`), the instrumented run uses the existing `-timeout` flag (default 30 s, it is currently ignored by `run -shadow=native` and `verify`) and must also bound `go run` for `-exec`. Run the child in its own process group (or set `cmd.WaitDelay` and kill the group) so the grandchild dies and no orphan survives. `escape.go:130` and `native_report.go:158`: 5 min.
4. Test fixtures: wrap every `exec.Command` in tests in a helper with `exec.CommandContext` and a 60 s run deadline (about 20x the 2.84 s maximum) and 5 min for `go build golife`. `difftest.Harness` should receive a deadline-bearing context from every test, not `context.Background()`; remove `-test.timeout 0` from docs/audit/scripts/difftest.sh or give it an explicit large value.
5. Reporting a timeout: it is incomplete, never clean. In `run -shadow=native` and `verify`, a deadline kill must set `report_missing`, `complete:false`, add a gap naming the timeout and the limit, print "Analysis FAILED ... timed out after Ns", and exit non-zero. `verify -differential` must also turn `report missing` into `ok:false` and exit 1, as `run -shadow=native` already does (CIR-005). `-exec` timeouts must set a top-level failure and a non-zero exit, not only `target_execution.error`. In difftest, a timeout must produce `Err` ("timeout") rather than an `EXIT:` string, and never be compared equal across runs. In `bench/reproduce.sh` treat exit 124 as a hard failure of that step, not "violations or failed".
6. Regression tests to add with the fix (they must fail at the baseline): a sleeping and a spinning fixture with `-timeout=2s` for both commands expecting non-zero exit and the timeout gap within a bound; `-exec` with a 20 s sleep returning in under 5 s; a harness test with two hanging runs expecting `Err != ""`; an orphan check (no `instrumented` process after the timeout).
7. Also run CI with `ALLOY_STRESS_REPS` set on a scheduled job rather than every push, to keep the concurrency fixtures under repetition without lengthening the PR check.

## 7. Section 5 checklist status

- Explicit Go test timeout: not present (CIR-001); value recommended above.
- Subprocess timeout handling: broken for native run, verify and -exec (CIR-002 to CIR-004), weak in difftest (CIR-006).
- Incomplete execution cannot be read as successful: holds for `run -shadow=native` for kills and crashes (CIR-009); does not hold for `verify -differential` (CIR-005), difftest with AllowExit (CIR-006), and a timeout in `-exec` (CIR-004).
- Concurrency fixtures stable: yes at the baseline under the runs in section 4.
- CI results recorded: section 5.
