Independent verification (round 1): PR #123 (fix/ci-timeouts, head 550455c), baseline origin/main f4162a6. CI `test` SUCCESS (7m06s), PR mergeable.

Verdicts
- CIR-001 VERIFIED. ci.yml has `go test -timeout 20m` and `timeout-minutes` 25 (job) / 5 (smoke steps). Per-package times on the PR's CI run: cmd/golife 404.6 s (observed range 273-493 s), internal/reuse 208.6 s (+~90 s from #122 gives ~300 s), lifetime 115 s. Worst package is 2.4x under the limit; the job ran 7 min against 25. A real deadlock still fails (see CIR-007).
- CIR-002 VERIFIED. testdata/timeouts/{sleep_forever,spin_after_use,sleep_20s,deadlock}, `run -shadow=native -timeout=3s`: head exits 1 in 3-6 s with "Analysis FAILED ... timed out after 3s and was killed"; base exited 124 after 60 s on three of them and reported "no violations" (rc 0, 21 s) on sleep_20s.
- CIR-003 VERIFIED. `verify -differential -timeout=3s` on sleep_forever: rc 1, JSON ok:false, native.incomplete:true, reason names the timeout. `verify` without -differential declines (rc 2) and launches nothing.
- CIR-004 VERIFIED. `run -exec -timeout=3s` on sleep_forever: rc 1, complete:false, target_execution.completed:false, timed_out:true; it returned in 3 s (base: 21 s on sleep_20s, never on a true hang).
- CIR-005 VERIFIED. ok requires !Incomplete; a missing report, a non-clean exit or any setup/build failure gives incomplete (all 8 early-return paths of runInstrumented now use fail()).
- CIR-006 VERIFIED. difftest TestHarnessTimeoutIsAnError fails at base (Err empty with AllowExit=true, StockOut "7\nEXIT:signal: killed") and passes at head.
- CIR-007 VERIFIED. testexec.Command bounds test subprocesses (go 5 min, other 2 min, group kill). A hung "clean" fixture still fails: a killed golife run prints no "ALLOY EVENT", which the clean-fixture tests require. difftest.sh now defaults `-test.timeout 2h`.
- CIR-008 VERIFIED-WITH-RESIDUAL (see N1).

Attacks run (all fail closed, rc 1, `verify -differential -timeout=3s`)
- program hangs after the report (defer { for{} }): timed out, incomplete.
- no report (deadlock via select{}, SIGTERM/SIGINT/SIGHUP ignored): incomplete (SIGKILL is used, so ignoring TERM is irrelevant).
- child forks a same-group grandchild (sleep 779): killed with the group, none left.
- os.Exit(0) before report: the transform emits the report on os.Exit, run is complete (legitimate).
- setsid grandchild holding stdout: golife returns after WaitDelay (4 s) as incomplete; the setsid'd `sleep` survives (cannot be reached by a group kill). Residual, inherent: orphan outlives golife; reported as incomplete, never as clean. A setsid daemon that outlives a program that exited cleanly also reads incomplete ("WaitDelay expired"), which is over-strict but fail-closed.
- Every exec in non-test code is bounded now: golife subproc, coverage/escape.go, reuse.go go env, difftest harness, overhead builds. pkg/nativeshadow has none. bench/pair/main.go:135,152 stay unbounded (they run the bench program itself; fail visibly; not in the PR's scope).
- After the test runs and my attacks, no orphan of mine remained (I killed the two setsid sleeps myself).

New defect N1 (residual, P3, fail-closed but not adjusted as the brief asked)
bench/reproduce.sh native step passes no -timeout, so golife's new 30 s default bounds the instrumented run; NATIVE_TIMEOUT (900 s) never takes effect. Measured with the script's exact arguments (`run -shadow=native -plan=reclaim -format=json -program-args=-ops=20`):
- bench/httpreq: base rc 0, complete:true, 76 s. Head: rc 1 at 35 s, complete:false, report_missing:true, gap "timed out after 30s".
- bench/reusebuf: head with -timeout=600s completes (rc 0, 314 s); with the default it times out at 30 s (base did not finish in 300 s under load).
- bench/compress (18 s) is unaffected.
The failure is loud in the JSON and plan sites are all not_executed, so nothing reads as verified. But the script treats rc 1 as "violations or failed", continues, and exits 0, so the timeout is not named, and coverage-native.txt is produced from an incomplete run. Suggested one-line fix: pass `-timeout="${NATIVE_TIMEOUT:-900}s"` to golife and treat complete:false as a step failure.

Other notes: the 30 s default for `-exec` also counts `go run` compile time (fail-closed, may need a larger value on slow machines). `golife run -shadow=native` JSON on timeout exits 1.

MERGE VERDICT: VALID (CIR-001..CIR-007 verified; CIR-008 residual N1 fails closed; recommend the one-line bench/reproduce.sh follow-up)
