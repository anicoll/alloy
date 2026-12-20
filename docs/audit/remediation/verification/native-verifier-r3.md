Independent verification: PR #106 (fix/native-verifier @ e8a99ca), round 3. Branch base is 341a785; main is now e3bfaf0 (one commit ahead, unrelated slots change). GitHub reports MERGEABLE; CI `test` was still pending when this was written.

| Finding | Verdict |
|---|---|
| CC-005 per-message channel clocks | VERIFIED-WITH-RESIDUAL (stamp window, theoretical, as rounds 1-2) |
| CC-006 RWMutex read events | VERIFIED |
| CC-009 operand evaluated twice | VERIFIED |
| REPRO-001 os.Exit hides report | VERIFIED |
| N-1 receive forms desync (syntactic `<-ch` forms) | VERIFIED |
| N-1 reflect channel ops (round-2 blocker) | VERIFIED for the 4 round-2 reproducers; NOT FIXED for 2 variants below (dot-import `Select`, `MethodByName("Send")`) |
| N-2 TryLock/TryRLock/context | VERIFIED |
| N-3 tuple make plan binding | VERIFIED (tuple1: 0 violations, stdout identical; main reports violations) |
| N-4 directional views | VERIFIED |

## Round-2 blockers
t2_S_refl, t2_S_reflsel, t1_R_reflrecv, t1_R_reflsel (plan=scope): each now viol=0 coverage_gaps=1 complete=false. b1_reflsend_plainrecv: viol=1 gaps=2 complete=false. The fix adds, in noteUnmodelledSync, a static gap when the file imports reflect (by path, so aliases work) and the AST has any selector named Send/Recv/TrySend/TryRecv/Close/Select.

## Round-3 attacks on the reflect gap (verify/native-attacks-r3/, all are real violations: the unrelated reflect send is consumed by main's plain receive, so G1's read of `a` is unordered with `a = nil`)
| variant | result |
|---|---|
| v1_helperfile: reflect Send in helper file h.go, main.go has no reflect import | gap fires at h.go:3 (per-file, reported for the run). OK |
| v1b_helperselect: reflect.Select in helper file | gap fires. OK |
| v2_alias: `rf "reflect"` | gap fires. OK |
| v3_dot: `. "reflect"`, `ValueOf(done).Send(...)` | gap fires. OK |
| v6_iface / v7_methodvalue: Send via interface, `f := v.Send` | gap fires. OK |
| v4_pkg: reflect in another package of the module | build fails ("package fx/rh is not in std"); multi-package modules are unsupported on main too. Fails closed. |
| **v3b_dotselect**: `. "reflect"` and bare `Select([]SelectCase{...})` | **violations=0, coverage_gaps=0, complete=true** (false clean) |
| **v5_methodbyname**: `reflect.ValueOf(reflect.ValueOf(done)).MethodByName("Se"+"nd").Call(...)` | **violations=0, coverage_gaps=0, complete=true** (false clean) |

Cause: the check only looks at `*ast.SelectorExpr`. A dot-imported `Select` is a bare `*ast.Ident`, and MethodByName/Call name no channel method at all. Suggested fix: when the file imports reflect, (a) also match a bare identifier `Select` if the import is a dot import, and (b) gap on `MethodByName`/`Method`/`Call` of reflect.Value, or more simply gap on any dot-import of reflect (or any import of reflect at all with `reflect.Value` method use).

## Over-restriction (cosmetic, not blocking)
- c1_typeof (reflect.TypeOf, DeepEqual only): no gap, complete=true. Good.
- c2_closeother: file imports reflect for TypeOf and calls `(*os.File).Close()`: gap "reflect channel operation Close" fires, complete=false. The gap matches by method name, not receiver type, so any `.Send/.Recv/.Close/.Select` call in a reflect-importing file triggers it. Fails closed.

## Regression rerun
- Round-1 attacks (31, default plan): same pattern as round 2. N-1 desync_* and recv_expr* all report a violation; chan_dir has no violation; exitalias/logfatal incomplete; try_lock/rw_try keep violation plus gap; sel_send select gap; pkgsend build fails (as before); tuple1 0 violations. 
- Round-2 attacks (11): b10_range_call, b3_closed_viol, b9_range_viol viol=1 complete=true; sem1 (range semantics) viol=3 (same class as r2, duplicate lines), sem2 viol=0; t2_S_sel gap.
- testdata: native_osexit viol=1 (gap, incomplete); n1_try_lock gap; select_send gap.
- go test ./internal/nativetransform ./pkg/nativeshadow ./cmd/golife (native tests): pass. New TestNativeReflectChannelOpsAreGaps asserts complete=false and the gap on the four reproducers (behavioural; reproducers had clean+complete before).
Out of scope, pre-existing: NATIVE-OPAQUE-001 (channels handed to uninstrumented code); not counted against the PR.

Verdict: not mergeable yet. The reflect gap closes the four round-2 reproducers but is bypassed by dot-imported `Select` and by `MethodByName`, both clean plus complete on violating programs.
