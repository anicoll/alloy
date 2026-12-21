Independent verification (round 2): PR #125 (fix/native-opaque, head bd4c3fc), NATIVE-OPAQUE-001..007

Verdict per ID: NO-001..NO-005, NO-007 VERIFIED-WITH-RESIDUAL; NO-006 VERIFIED. No regression found. MERGE VERDICT: VALID.

Round-1 holes, re-run at bd4c3fc (all closed, all complete=false with a named gap):
- n2_range_into_any, n4_tuple_return_any, n3b_tuple_call_any, n1b_append_in_fn: now gap.
- n9b_linkname_reflect: gap; unsafe aliased import (a10) also gaps; bodyless own func with asm (z1) is a hard build failure, never clean.
All ~85 round-1 variants (f/g/h/u/k/n/s series): none is complete=true except controls (clean_intrapackage, p1, n13 range control, k9 where every send is instrumented own code and the violation is reported, vacuous n6/h9). Audit fixtures (run.sh): 26 complete=false, p1 complete=true violations=1, b0 hard build failure.

Round-2 attacks (a1..a16, repro dir testdata/native-opaque-r2-repro): all complete=false.
- func-typed own global called/handed out (a1, a1b), named func type (a8), foreign generic atomic.Pointer[chan int] (a2), named interface and alias of any as destination (a3, a3b), type-parameter destination (a4, instance gap), method value passed out (a5, a5b, a16), registered pointer &gs read by a foreign function (a6), foreign struct with exported chan field via conversion, embedding, global, via interface (a7..a7d), own iface holding struct (a9), range-over-func into any (a11), closure result as any (a12), select recv into any (a13), var tuple decl (a14), generic type instance (a15).
- Foreign-struct exemption: every route that puts a tracked channel in a foreign struct needs a foreign-field selection, a composite literal, a conversion to the foreign type, or an argument: all gap.

Recovered fixtures: channel_signal_class (use_after_free, complete=true), channel_signal_class_unsync (use_after_free, complete=true), chan_operand_once (calls=3 v=1, complete=true). Newly incomplete: slots_audit/verify_U1 (imports unsafe, gap named; violations still 2).

Tests: go test ./cmd/golife -run 'TestNativeOpaque|TestOpaqueChannel|TestNativeAdversarial|TestUnsynchronised|TestNativeChannelOperand' ok. CI test SUCCESS, PR MERGEABLE.

Residuals (fail closed or documented): a global-state read by foreign init needs linkname/unsafe, now a run-level gap on any unsafe import or linkname; cgo not tested; multi-file packages fail to build under native (pre-existing, hard error, not clean); over-restriction on method values passed out and tuple assignments with non-channel targets.
