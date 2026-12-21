Independent verification (round 2): PR #123 (fix/ci-timeouts, head 317819e, rebased on origin/main 994adf7). CI `test` SUCCESS (about 10 min), PR mergeable.

Verdicts
- CIR-001..CIR-007 VERIFIED (unchanged; round-1 fixtures re-run, see item 3).
- CIR-008 VERIFIED. N1 from round 1 is fixed; no residual that reads as verified.

1. bench/reproduce.sh (N1). The native step now passes `-timeout="${NATIVE_TIMEOUT:-900}s"` with an outer `timeout -k 10 NATIVE_TIMEOUT+660`. I ran the script's lines up to the native step (copy, removed afterwards):
- compress: rc 0, native complete:true, coverage-native.txt has no INCOMPLETE marker.
- httpreq: rc 0, complete:true. This failed at 30 s in round 1 and now completes (about 50 s).
- NATIVE_TIMEOUT=2 on httpreq: golife reports report_missing, the script prints "no usable report (missing; timed out, killed or crashed); aborting" and exits 1, with no coverage-native.txt written.
- pprofparse (a report that exists but with complete:false, 5 coverage gaps): rc 0, first line "INCOMPLETE: 5 gaps - not a verified result" in coverage-native.txt and on stderr.
- Reading of the logic: report_missing, unparseable JSON and exit 124/137 abort; an empty JSON (golife failed before running) writes no coverage-native.txt. Only a complete:true report gives an unmarked file. A timeout after the report was printed gives complete:false with report_missing false, so it takes the INCOMPLETE branch; its gap count can read "0 gaps" but the marker is still present. Minor wording point only.

2. internal/coverage/escape.go. `patternsHaveMain` (go list) and `runCompilerEscape` both use a 5 min deadline, own process group with group kill, WaitDelay, and return a named "timed out after 5m0s and was killed" error. Any go list or build failure returns an error, and loadEscapeDiagnostics/BuildWithOptions propagate it, so `coverage -escape=auto` fails instead of proceeding without diagnostics. Partial diagnostics after a non-timeout build error are still surfaced, as in #122 (existing behaviour, not a timeout path). I could not inject a real 5-minute hang; this is established by reading the code plus the build-failure path (load error exits non-zero).

3. Rebase merge (shadow.go, verify.go). `Complete = reported && run.Completed() && runErr == nil && len(nativeGaps) == 0` is intact with `opaqueChannelGaps` feeding nativeGaps; verify `ok` still requires !Incomplete. Fixtures sleep_forever, spin_after_use, sleep_20s and deadlock with `-timeout=3s` under `run -shadow=native`, `verify -differential` and `run -shadow=model -exec`: all rc 1, naming the timeout/incomplete. The hang-after-report, SIGTERM-ignoring, same-group grandchild and setsid variants are all incomplete, rc 1. The setsid'd grandchild still survives the group kill (inherent, reported incomplete; I killed it).

No new defects.

MERGE VERDICT: VALID
