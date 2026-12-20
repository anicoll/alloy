Independent verification: PR #106 (fix/native-verifier), round 4. IMPORTANT: the round-4 commit f96cd57 ("any reflect import makes the run incomplete") is NOT on the PR. The PR head on GitHub is 53e6536 (the round-3 reflect-by-name gap, rebased on main e3bfaf0). f96cd57 exists only in the local fix worktree and on no branch. I verified f96cd57 locally (cherry-level build in a detached worktree) and 53e6536 as the actual PR head.

| Finding | At f96cd57 (local, unpushed) | At PR head 53e6536 |
|---|---|---|
| CC-005 / CC-006 / CC-009 / REPRO-001 | VERIFIED (regression set unchanged) | VERIFIED |
| N-1 syntactic receive forms | VERIFIED | VERIFIED |
| N-1 reflect channel ops | VERIFIED | NOT FIXED: v3b_dotselect and v5_methodbyname still print "Analysis complete - no violations observed" on violating programs |
| N-2, N-3, N-4 | VERIFIED | VERIFIED |

## Reflect attacks at f96cd57 (plan=scope)
t2_S_refl, t2_S_reflsel, t1_R_reflrecv, t1_R_reflsel, b1_reflsend_plainrecv, v2_alias, v3_dot, v3b_dotselect, v5_methodbyname, v6_iface, v7_methodvalue, c1_typeof, c2_closeother, and a blank import (d2_blank): every one is "Analysis incomplete" with the gap "program imports reflect: reflect channel operations and dynamic calls are not modelled" (b1 also reports its violation). Helper-file variants v1/v1b: gap printed, then the build fails ("__alloy_shadow redeclared"); multi-file programs fail the same way on main and 53e6536 (pre-existing, fails closed). v4_pkg: build fails as before.

## Reaching reflect without importing it (attacks/native-attacks-r4/)
- d1_template (text/template ranges over a channel, reflect inside std): violation reported. d7_template_desync: f96 reports a trace/violation, main says complete. No false clean from f96.
- d3_gob (gob Encode of a struct with a chan): complete, correct (gob rejects chans, no channel op).
- d5_unsafe (chan through an unsafe cast): complete, correct, the receive is a plain instrumented `<-`.
- d6_generic_ext (iter.Seq over a channel, slices.Collect): complete, correct, the range is in the program's own file.
- d4_linkname (go:linkname reflect.chanrecv): could not construct a working call (no assembly stub); crashes or reports; not a reachable false clean.
Any std or dependency package that receives from a channel handed to it is NATIVE-OPAQUE-001, pre-existing and out of scope. No reflect use in an instrumented own file escapes the gap.

## Regression (43 round-1/round-2 attacks, default plan, main vs 53e6536 vs f96cd57)
f96cd57 differs from 53e6536 only on the 7 programs that import reflect (t1_R_reflrecv, t1_R_reflsel, t2_S_refl, t2_S_reflsel, t2_S_sel, b1_reflsend_plainrecv, b3_closed_viol), which gain the reflect gap; the other 36 (desync_*, recv_expr*, exit*, try_lock/rw_try, sel_send, tuple1, range, window, sem1, sem2, ...) are byte-for-byte the same classification. Versus main, the improvements stay (desync_* now violation, tuple1 clean, exitalias flagged, etc.).

## Over-restriction
Fixtures importing reflect: native_sync/n1r2_* (4), n1r3_* (2), provenance, slots_audit/{st004_reflect_unsafe, verify_A2, verify_A3, verify_C, verify_I3, verify_I4}. Under native shadow they are now incomplete (checked provenance, st004: gap printed). Tests at f96cd57: go test ./internal/nativetransform ./pkg/nativeshadow ok; ./cmd/golife -run 'Native|Differential' ok (202s). Programs without reflect: unchanged. Cost: any program that imports reflect for an unrelated purpose (TypeOf, DeepEqual) is never complete under native shadow. Fails closed, documented in the gap message.

## CI and mergeability
CI `test` SUCCESS on 53e6536 (not on f96cd57). PR MERGEABLE/CLEAN with current main e3bfaf0.

Blocker: push f96cd57 (or equivalent) to fix/native-verifier. Then CI must rerun on the new head.
