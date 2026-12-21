Independent verification (round 1): PR #125 (fix/native-opaque, head d8f81dc), NATIVE-OPAQUE-001..007

Verdict: NOT VALID. The whitelist has holes that give a false clean (complete=true, violations=0) on a violating program. Repro dir: `docs/audit/closeout/verification/testdata/native-opaque-r1-repro` (copy into testdata/native_opaque/ of the head; helper2 is the opaque package; run.sh runs `golife run -shadow=native -format=json .`).

Fixtures: all 12 audit fixtures (docs/audit/closeout/testdata/NATIVE-OPAQUE-001/run.sh) fail closed at head (complete=false, 2-5 gaps each, 0 violations; baseline was complete=true for every `violating` fixture except b2 and the controls). p1_own_sends_violating still complete=true violations=1. p2 gaps 1 -> 3, violation still reported. b0_other_module is a hard build failure at both revisions (no completeness claim). CI `test` SUCCESS on d8f81dc.

False cleans at head (each is the b1_pkg_send violating shape; opaque helper2 sends on `done`; control n13 with own range send reports violations=1):
- n2_range_into_any: `var a any; for _, a = range chs {}` then `o.SendAny(a)`. complete=true violations=0 gaps=0. Cause: RangeStmt key/value only checks localRoot, never the target's type (native_opaque.go badContext RangeStmt case).
- n4_tuple_return_any: `func ret(c chan int) (any, int) { return two(c) }`. complete=true violations=0. Cause: ReturnStmt `len(Results)==1 && sig.Results().Len()>1` returns "" without checking result types.
- n3b_tuple_call_any: `take2(two(done))` with `take2(a any, n int)`. complete=true gaps=0 (the run reports a different violation, outstanding_release, so the outcome is not clean, but no channel gap is raised). Cause: callContext `f(g())` tuple early return "".
- n1b_append_in_fn: `xs = append(xs, c)` with xs []any. complete=true gaps=0 (again reports an unrelated violation). Cause: `append` allowed as a callee for any argument, element conversion to any is not checked.
- n9b_linkname_reflect: `//go:linkname chansend0 reflect.chansend0` on a bodyless own func taking `chan int`. complete=true violations=0. Own bodyless funcs count as "own top-level function". The findings report lists unsafe/go:linkname as "documented limits", but the user-facing LIMITATIONS.md has no entry and the PR edits no docs. runtime.chansend1 is rejected by the linker (not usable).

Held up (all incomplete): foreign-struct exemption (s1..s8: field store, unkeyed literal, pointer, embedding, deref assign, map copy, chan of foreign struct, embedded pointer; f3/f4 reflect). Foreign-born receive via a type-switch binding (n5) is not an origin gap, but the existing runtime "receive matches no instrumented send" gap fires, so it is incomplete. Own-function onward passing (g1..g7: closure, defer, go, method expression, generic with ~chan and any), `...any` variadic (h1, h2), embedding, map key, array, select case, ptr-to-any, struct copy to any (h3..h16), unsafe.Pointer/uintptr (u1,u2,u5), globals handed out via a closure/method value/func returning any (k1..k9). All gap.
Unsafe adjacent-field read (u3) was only gapped by my helper call, so unsafe stays an undocumented-in-user-docs residual.

Over-restriction notes: `ch, err := own()` and `v, ok := <-cc` gap (tuple assignment requires every target to hold a channel); composite literals of chans gap; any global chan gaps. All fail closed.

3 fixtures that lose `complete` (channel_signal_class, channel_signal_class_unsync, chan_operand_once): they store into package-level chans. Detection is kept: use_after_free still reported (violations=1) in both channel_signal_class variants, TestNativeAdversarialDetection asserts only the class and does not require complete; chan_operand_once still prints calls=3 v=1 (its test checks only output). They are over-restriction by design, incomplete rather than wrong.

Relaxing stores into own-package globals: sound in principle. Every read of a global is a chan-typed expression that goes through the same whitelist, so a global handed to opaque code is still gapped at the read/arg; a closure that reads the global is instrumented own code, and a closure with no chan in its signature is allowed and stamped. Conditions: only when the destination type still contains a chan (no any), and the same linkname/unsafe residual (a foreign package can linkname-pull main.X). It would recover those 3 fixtures. Fix the five holes first.

Fix list: check types at range key/value targets; check result/param types for tuple-forwarding (return g(), f(g())); check append/copy element conversion; gap on bodyless/linkname own functions (positive rule: own function must have a body); add documentation for unsafe/linkname to LIMITATIONS.md.

IDs: NO-001..NO-005, NO-007: NOT FIXED as a complete containment (holes n2, n4, n9b above give false clean; named boundary classes in the brief all gap). NO-006: VERIFIED (test-only, hard failure, no complete claim).
