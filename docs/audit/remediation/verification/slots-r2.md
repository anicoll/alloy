Independent verification: PR #107 (fix/slots-regions, head 127ef24), cluster "slots-r2" (round 2)

Method: golife built from the PR head; each program rewritten with `golife reuse -slots -out`, built with -overlay, output diffed against the original (GOMAXPROCS=2). New attack programs: `verify/slots-r2-attacks/<name>/`. Round-1 attacks: `verify/slots-attacks/`.

## Verdicts

| Finding | Verdict |
|---|---|
| ST-001 (cap) | VERIFIED |
| ST-002 (panic between make and store) | VERIFIED (strict rule; fails closed) |
| ST-003 (nil container) | VERIFIED |
| ST-004 (reflect/unsafe, interior pointer) | VERIFIED |
| CC-004 (callbacks, method values, forwarded funcs) | VERIFIED |

Residual, fails closed: bench/slotcache and the typical "validate/transform between make and store" shape no longer transform (see Over-restriction).

## 1. Reruns
Original reproducers ST-001..004, CC-004 afterfunc/wg_go, REPRO-CC-004, REPRO-ST-001/002/004:
- ST-001, REPRO-ST-001: TRANSFORMED, output identical.
- ST-002, ST-003, REPRO-ST-002: REJECTED "a statement between the allocation and the store may panic (only copy between variables is accepted)".
- ST-004, REPRO-ST-004: REJECTED container_reaches_reflect_or_unsafe (and surviving_reader).
- CC-004 afterfunc, wg_go, REPRO-CC-004: REJECTED concurrent_access_possible.
Round-1 attacks A2, A3, C, I3, I4: REJECTED concurrent_access_possible. P1, P2, P3, N1: REJECTED by the strict ST-002 rule. U1: REJECTED container_reaches_reflect_or_unsafe. No round-1 attack passes.

## 2. New bypass attempts (none succeeded)
copy cases (O1-O9, E1):
- Self-copy / overlap with the slot via `c.Put(i, c.slots[i])`, `[2:]`, `[:0]` (O1, O2): REJECTED reader_unknown_lifetime (the slot is passed to a call).
- copy(d,d), copy(d[1:],d), copy(e,...) with e a subslice of d (O5, O6): REJECTED (non-plain args, or stored_value_aliased).
- Panicking index expression: if inside the copy args, the statement declines (O4 first form: "not a call"). If hoisted before the make (`s := in[k:]`), the panic occurs before the allocation, and the site is TRANSFORMED with identical output, including the recovered panic path (O4).
- nil / short source with a longer destination (O3: nil, "xy" into 8, n=3 with nil source): TRANSFORMED, identical (the clear runs because the copy is not a full overwrite).
- Embedded-pointer promoted field with Outer{*Mid{*Inner}} and nil at each level (E1): TRANSFORMED, identical. Generated guard is `c != nil && c.Mid != nil && c.Mid.Inner != nil && uint(i) < uint(len(c.slots))`.
- ST-004 variants: `&c.slots[0]` to any, to %p, via reflect, via helper into unsafe.Pointer, reflect.ValueOf(*c) (W1-W4, W6): all REJECTED. `runtime.KeepAlive(&c.slots[0])` (W5): TRANSFORMED, identical (exemption is harmless).

Function-value cases (reader loop vs. alternating 64 KiB Puts; each unsafe variant prints `torn>0: true` if transformed). All REJECTED concurrent_access_possible, except where noted:
- M1 func in a map, M2 func through a channel, M4 struct containing a func passed by value to an analysed callee which calls it inside `go func(){ j.f() }()`, M5 `func run(f){ go func(){ f() }() }` with a method value and a func literal (M5b), M6 func stored in a global then `go hook()`, M7 generic `Go[F ~func()]`, M8 sync.OnceFunc(c.Loop), M9 method expression, M10 interface method that does `go f()`, M11 slice-of-funcs in a struct launched from a method, M12 context.AfterFunc, M13 func stored in a field by a closure, M17 array of funcs.
- M3, M16 (interface method set, `var r R = L{c}; wg.Go(r.Run)`): REJECTED container_reaches_reflect_or_unsafe (the interface conversion), and M16 also concurrent_access_possible.
- Data-flow variants with no func values: container pointer over a channel (M14), container in a global read by a goroutine (M15): REJECTED.
- Controls (no goroutine): M0 direct `c.Loop()`, M0b `call(f func()){ f() }` with `call(c.Loop)` (synchronous): TRANSFORMED, identical. So the new rule does not over-decline synchronous callbacks.

## 3. Transformable sites under the strict ST-002 rule
Slot-reuse sites ("slot value reuses ...") with -slots:
- bench/: NONE. bench/slotcache 0 transformed, 7 rejected (Put at main.go:46 rejected by the new rule: a call between make and store). Other benches' TRANSFORMED lines (regioncohort, reusebuf) are loop-buffer reuse, not slot reuse. bench/eval-slots.sh therefore no longer exercises the slot transformation: its "generated" variant is stock code.
- testdata: testdata/slotgen (7 sites), testdata/slots_audit/st001_reslice_cap (1), testdata/slot_reuse (1), testdata/native_slots/evict (1), testdata/native_slots/clean_replace (1).
- Test coverage: `TestReuseSlotsEndToEnd` (cmd/golife) asserts Put in testdata/slot_reuse is transformed and that the rewritten program prints the original's output. `TestSlotAuditRegressions` covers st001_reslice_cap as transformed. Both pass (go test ./internal/reuse ./internal/slotgen ./cmd/golife -run Slot).
So the transformation is still exercised and still transforms, but only the "make; copy(d, plainVar); store" shape. The headline benchmark workload no longer benefits; this is the accepted cost.

## 4. Merge state
`gh pr view 107`: mergeable MERGEABLE, mergeStateStatus CLEAN, head 127ef24; main includes #110 (3af6480); `git merge-tree` against origin/main reports no conflicts. CI `test`: pass on 127ef24.

## New / pre-existing defects found
- PRE-EXISTING, outside the claimed findings, false clean (changed output): foreign store. `a.slots[0] = b` in main (an externally retained, spare-capacity slice) is rejected for that store site (stored_value_unknown), but the Put site is still transformed and then writes into b's backing array. testdata `verify/slots-r2-attacks/O9`: original `"ZZZZZZZZ" "abcdefgh"`, rewritten `"ZZZZZZZZ" "ZZZZZZZZ"`. The same output change occurs at origin/main 3af6480 (golife-main TRANSFORMED, DIFFERENT), so the PR does not introduce it. Variant O8 (partial copy, `make(n)`, n > len(in)) is newly accepted by the PR (main declined it) but hits the same hole. Needs a new finding: a decline at one store site should taint the container's other sites (or the analysis should require every store into the slot to be a known fresh make).
- No new defects introduced by the round-2 change.

## Diff review
The ST-002 rule is now an allow-list of one shape (builtin copy, two plain identifiers), which cannot panic. The CC-004 rule seeds function values by default and follows $bound/$thunk bodies; no escape found through maps, channels, structs, interfaces, generics, globals. nilGuards covers every pointer link including embedded paths (E1).
