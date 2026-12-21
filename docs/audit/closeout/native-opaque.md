# NATIVE-OPAQUE-001 (backlog B1): independent boundary review

Baseline: origin/main 1f7260d, go1.27.5 linux/amd64, GOMAXPROCS=4. No implementation changed. Prefix `NO-`.
Fixtures: `docs/audit/closeout/testdata/NATIVE-OPAQUE-001/<case>/{violating,control}/main.go`, helper package `helper/` (stands in for any uninstrumented code), runner `run.sh`.

## 1. Scope (Statically established, file:line at 1f7260d)

- Native handles exactly one root package: `cmd/golife/shadow.go:128-129` ("single package support only"); only that package's `GoFiles` are read and transformed (`shadow.go:137`, `177`). Everything else (other packages, std, dependencies) is never instrumented.
- The transformer is purely syntactic (`Transform(src []byte, ...)`, `internal/nativetransform/transform.go:172`; no type information). Channel effects are stamped by name in own files only: `ChanSend` before a send statement and `ChanClose` before `close(x)` (`transform.go:1547-1551`), `nativeshadow.Recv/Recv2` for every receive expression (`rewriteReceives`, `transform.go:1639`; `pkg/nativeshadow/hb.go:246-259`).
- Static gaps (`noteUnsupported`, `transform.go:1849`): `select` (1470, 1664), `sync.Once/Cond/Map/Pool`, `TryLock`, `sync/atomic`, `context`, any `reflect` import (`noteUnmodelledSync`, 1586-1625), and `go` on a named function or function value (1476). There is NO rule for a channel handed to a call outside the package.
- The only backstop is run time: a receive that finds no stamped send (`pkg/nativeshadow/hb.go:318-321`, "ALLOY GAP"). The pairing is by ordinal: the k-th receive takes the k-th send's stamp (`hb.go:296-316`), so an unstamped send or receive shifts every later pairing by one and the receive acquires a clock it never received. No gap is raised if a stamp still exists for the shifted ordinal.
- Label: `Complete = reported && runErr == nil && len(nativeGaps) == 0` (`shadow.go:301`); `nativeGaps` is the union of plan gaps, `Unsupported` (static gaps, `shadow.go:184-191`) and run-time gaps (`shadow.go:276`). "Analysis complete - no violations observed" is the text form (`shadow.go:319` onward).
- Which channels are "tracked": every channel; the tracker keys by runtime pointer (`hb.go:263-270`). So the exposure is any channel operation executed by code outside the analysed package's files.

## 2. Mechanism used by every violating fixture

b is allocated in main and accessed by goroutine G2, which then does an instrumented send on `done` (cap 2). An earlier decoy send on `done` is made by uninstrumented code (stamp-less, real message 1). Main waits, then does one instrumented `<-done`, which really receives the decoy but is paired with G2's stamp (stamp 1), so main appears ordered after G2's access. Main then reads and releases b. Really main never synchronised with G2: a true unsynchronized release. Confirmed by printing the received value in a scratch copy of `b1_pkg_send/violating`: `main received 1` (decoy), not 2 (G2). `p1_own_sends_violating` is the same program with every send instrumented: violation observed (positive control). Receive direction (`r1`, `a2`) uses an uninstrumented receiver that drains message 1 so the instrumented receive pairs with the wrong stamp.

Controls: `control` receives twice, so the extra receive has no stamp and the existing backstop fires (gap). `control_fin`/`r1 control`/`a2 control` are correct programs whose ownership is ordered through a second, fully instrumented channel `fin`, while `done` still crosses the boundary.

## 3. Results at 1f7260d

Command per fixture, in the fixture directory: `golife run -shadow=native -format=json .` (default `-plan=analyser`); all 28 lines below are from `./run.sh <golife>` and were identical in three consecutive runs. `PLAN=scope` and `PLAN=reclaim` give the same result for `b1_pkg_send/violating` and `r1_pkg_recv/violating` (`complete=true violations=0 gaps=0`).

Text form of the representative false clean, `b1_pkg_send/violating`: `Analysis complete — no violations observed in instrumented execution` (exit 0). Its control prints `ALLOY GAP: channel receive at main.go:26 matches no instrumented send ...` and `Analysis incomplete`.

| Case | Boundary | violating | control | Baseline |
|---|---|---|---|---|
| a1_std_signal | (a) std sends: `signal.Notify` runtime send | complete, 0 violations | incomplete (1 gap) | FALSE CLEAN |
| a2_std_template_recv | (a) std receives: `text/template` ranges the channel | complete, 0 | complete, 0 | FALSE CLEAN |
| b1_pkg_send | (b) function in another package | complete, 0 | incomplete; `control_fin` complete, 0 | FALSE CLEAN |
| r1_pkg_recv | (b) other-package receive | complete, 0 | complete, 0 | FALSE CLEAN |
| b2_pkg_go_named | (b) `go opq.Send(done)` | incomplete (1 gap) | incomplete (2) | gap (incidental: named-go gap, `transform.go:1476`) |
| b0_other_module | (b) own module/subpackage (`fx/util`) | build fails: `package fx/util is not in std` | n/a | fails closed by accident (build error, no report) |
| c1_iface | (c) interface method, dynamic type from other package | complete, 0 | incomplete | FALSE CLEAN |
| d1_funcvalue | (d) closure built by opaque code and called | complete, 0 | incomplete | FALSE CLEAN |
| e1_struct | (e) channel stored in struct passed to opaque code | complete, 0 | incomplete | FALSE CLEAN |
| e2_chan_of_chan | (e) channel sent over another channel to opaque server | complete, 0 | incomplete | FALSE CLEAN |
| e3_method_value | (e) method value `f := n.Notify` | complete, 0 | incomplete | FALSE CLEAN |
| e4_generic | (e) generic instantiation `opq.SendG[int]` | complete, 0 | incomplete | FALSE CLEAN |
| e5_global_registry | (e) channel stored in opaque global, fired later | complete, 0 | incomplete | FALSE CLEAN |
| p1_own_sends_violating | positive control: all sends instrumented | violation `unsynchronized_release` observed, incomplete | n/a | caught |
| p2_opaque_send_backstop | correct program, only edge is an opaque send | incomplete, 1 gap plus a false violation | n/a | gap (existing run-time backstop; CC-008 style false positive) |

Notes.
- Own-package equivalents are not opaque: an own-file function, method, closure or generic that sends is instrumented (p1 and the whole `native_sync` matrix). The boundary is "code not in the analysed files", so (c), (d) and the generic and method-value cases only escape when the implementation or the closure comes from outside; `c1`/`d1`/`e3`/`e4` use the helper for that.
- The run-time backstop only catches the shape where the shifted ordinal has no stamp (the control programs, p2). The violating programs keep counters aligned by sending exactly one more stamped message than the opaque code consumed, so no gap fires. A realistic opaque send then instrumented receive of a later message is enough.
- With the default plan the fixtures end with a real read of b in main (`_ = b[0]`) so the analyser plans the release in main; otherwise the analyser plan reports an unrelated "release lies in a different function" gap and the run is incomplete for that reason, which would mask the finding.
- A fixture with its own `go.mod` (b0) cannot use a sub-package at all: the instrumented program is built in a temp module with only the alloy `replace` (`shadow.go:219-243`). Third-party dependencies of the analysed package have the same limit. Packages inside the alloy module (this review's `helper`) resolve, which is why bench-style programs can import repo-internal packages.

## 4. Recommended minimum containment (not implemented)

Rule: a run is incomplete with a named gap ("channel escapes to uninstrumented code at file:line: <callee>") whenever a value whose type contains a channel can reach code outside the analysed files. Needs type information, so implement in `cmd/golife` where `load.Load` already provides `packages.Package.TypesInfo` and `Syntax`, before the transform loop at `shadow.go:176`; append to `nativeGaps` (same path as `result.Unsupported`, so `Complete` at 301 and the `gaps` JSON/text pick it up). If type info is missing, add one gap (fail closed).

Flag, per file of the analysed package, when type `T` "contains a chan" (chan, pointer/slice/array/map/struct field, recursively; tuples for results):
1. A call whose callee is not a top-level function or concrete-receiver method declared in the analysed package (so: other package, std, interface method, func-typed variable or parameter, method value, unresolved generic callee) and any argument, the receiver, or a closure-free argument expression has type containing chan. Covers a1, b1, c1, d1, e1, e3, e4, e5, and `Serve(reqs)` in e2. Callee declared in a different file of the same package is fine.
2. A call to such a callee whose result type contains chan (a channel born in opaque code), and a channel stored into an external package variable or an external composite literal (`opq.Config{Out: ch}`, `pkg.Var = ch`).
3. A send of a value whose type contains chan (`reqs <- done`, e2) and any conversion of a chan-containing value to an interface type (assignment, argument to `any`), since later uses cannot be typed.
4. Any `go`/`defer` whose callee falls under rule 1 (already partly a gap).
Allow-list (exempt): builtins `len cap close make`, and `fmt` print functions (pointer printing only). Everything else stays flagged. A syntactic fallback in `internal/nativetransform` would have to flag every non-local call that takes any identifier that was ever bound to `make(chan ...)` or a chan-typed declaration, which over-flags more and misses chan-typed fields; the type-based check is preferred.

Not covered by this rule, so remain documented limits: opaque code that obtains a channel without it passing through the analysed package (cannot happen for package main), `unsafe` or `go:linkname` tricks, `select` in opaque code (the channel still crossed, so rule 1 fires).

### Expected over-restriction (measured)
I ran a throwaway type-based scan of rule 1 only (callee non-local or non-concrete, any argument or receiver containing chan) over the 102 `testdata/` and `bench/` program directories containing `chan` or `go`. Result: 7 directories would gain the gap, 95 would not.
- Gained: `testdata/adversarial_gaps/go_func_value` (already incomplete: named-go gap), and the six reflect fixtures `testdata/native_sync/n1r2_t1_R_reflrecv, n1r2_t1_R_reflsel, n1r2_t2_S_refl, n1r2_t2_S_reflsel, n1r3_v3b_dotselect, n1r3_v5_methodbyname` (already incomplete: reflect-import gap). So no currently complete fixture loses "complete" under rule 1.
- `bench/*` (only `bytepipeline` and `slotcache` contain `chan`): 0 hits; no bench program loses "complete".
- Rules 2 and 3 were not measured; rule 3 (interface conversion) is the likely source of over-restriction, for example `fmt.Println(ch)` is exempted but `any(ch)` into a logger or `errgroup`-style helper is not.
- Expected cost beyond the repo: any program that passes a channel to a library (worker pools, `signal.Notify`, `time.AfterFunc` callbacks that capture own closures are fine) is never complete. That is the intended fail-closed outcome and the control fixtures show the programs affected can be correct.

### Regression fixtures to keep (for the fix phase)
`*/violating` for b1, r1, a1, a2, c1, d1, e1, e2, e3, e4, e5 must report `complete=false` with the new gap; `*/control` and `control_fin` also become incomplete (cannot tell); `p1_own_sends_violating` must still report the violation; `p2` stays incomplete. `b0_other_module` is a build failure and should stay out of the regression set.

## 5. Findings

| ID | Sev | Class | Summary |
|---|---|---|---|
| NO-001 | P1 | Observed | Std helper: `signal.Notify` and `text/template` stamp-less channel ops give complete+clean on a real unsynchronized release (a1, a2). |
| NO-002 | P1 | Observed | Function in another package, send or receive, same result (b1, r1). |
| NO-003 | P1 | Observed | Interface method, function value (closure created by opaque code), method value, generic instantiation (c1, d1, e3, e4). |
| NO-004 | P1 | Observed | Channel stored in struct, global registry, or sent over another channel to opaque code (e1, e5, e2). |
| NO-005 | P3 | Observed | Named `go` of an opaque function is an incidental gap, but `go func(){ opq.F(ch) }()` is not (b2 vs b1). |
| NO-006 | P3 | Observed | Multi-package/own-module programs fail to build under native with `package ... is not in std` and no report (b0). Fails closed by accident. |
| NO-007 | P3 | Observed | Existing backstop (hb.go:318) is ordinal-based and misses any case with a still-stamped ordinal (all the violating fixtures). It is a defence, not a guarantee. |
