Independent verification: PR #107 (fix/slots-regions, head c2ce355), cluster "slots"

Method: golife built from origin/main (8025452) and from the PR head. Each program was rewritten with `golife reuse -slots -out`, built with -overlay, and original and rewritten output were diffed (harness: slots-attacks/../h.sh style, GOMAXPROCS=2). Attack programs are in `_audit-brief/verify/slots-attacks/<name>/`.

## Verdicts

| Finding | Verdict |
|---|---|
| ST-001 (cap) | VERIFIED |
| ST-002 (panic between make and store) | NOT FIXED for three shapes (P1, P2, P3) |
| ST-003 (nil container) | NOT FIXED for embedded-pointer promoted field (N1) |
| ST-004 (reflect/unsafe) | VERIFIED-WITH-RESIDUAL: interior pointer to unsafe.Pointer (U1); also over-restricts (see below) |
| CC-004 (callbacks) | NOT FIXED for method values (I3, I4, C) and for func values forwarded through an analysed helper (A2, A3) |

## Original reproducers against the PR head

ST-001, ST-002, ST-003, ST-004, CC-004 (afterfunc, wg_go), REPRO-CC-004, REPRO-ST-001/002/004 all give `RESULT: identical` on the PR head. At origin/main REPRO-CC-004, REPRO-ST-001, -002 and -004 are `DIFFERENT`, so the harness does detect the original bugs. Outcomes at the PR head:
- ST-001: still TRANSFORMED, output identical (`panic: ... slice bounds out of range [:4] with capacity 2`). Capacity is now n, so a reslice past len panics as with a fresh make. I did not find stale data reachable beyond cap by safe code or reflect (reflect Slice3/SetLen are bounded by cap).
- ST-002: REJECTED "a callee between the allocation and the store may panic".
- ST-003: TRANSFORMED, identical (`noted 5`).
- ST-004: REJECTED `container_reaches_reflect_or_unsafe` (two variants), the other two with `surviving_reader`.
- CC-004 afterfunc and wg_go: REJECTED `concurrent_access_possible`.

## Attacks that get past the fix (each: TRANSFORMED at PR head, output DIFFERENT)

### CC-004: concurrent reader still passes the gate
Reader program: `Put` alternates 64 KiB buffers of 1s and 2s, a concurrent reader counts non-uniform slices. Original prints `torn>0: false`; rewritten prints `torn>0: true`.
- I3: `var wg sync.WaitGroup; wg.Go(c.Loop)` (method value)
- I4: `time.AfterFunc(0, c.Loop)` (method value)
- C: `v := reflect.ValueOf(c.Loop); go v.Call(nil)` (method value, reflect.Value.Call)
- A2: `func spawn(wg *sync.WaitGroup, f func()) { wg.Go(f) }` called as `spawn(&wg, c.Loop)`
- A3: `func later(f func()) { time.AfterFunc(0, f) }` called as `later(func(){ c.Loop() })`
- I (channel of funcs, `ch <- c.Loop`) also passes with a method value; the same code with a func literal (I2) is declined.

Root cause, `internal/slotgen/analyse.go` `spawned()`:
1. A bound method value is a `MakeClosure` whose `Fn` is a synthetic `$bound` wrapper. The wrapper becomes a seed, but its body is never scanned (it is not in `a.g.Functions`), so `callees[wrapper]` is empty and the walk never reaches the method that reads the slots. Func literals work, method values do not.
2. The new rule skips every operand of a call to an analysed static callee. A forwarding helper therefore hides the closure, and inside the helper the argument is a `*ssa.Parameter`, which the rule does not seed. (`go f()` inside the helper is caught by the old `concurrentUnknown` path; `wg.Go(f)` and `time.AfterFunc(f)` are not.)
Fixed-for: direct `time.AfterFunc(0, func(){...})`, `wg.Go(func(){...})`, `go c.Loop()`, `spawn(c.Loop)` with `go f()`, interface method that does `go`, `time.AfterFunc(0, r.Run)` (declined only because of an unrelated reflect flag), struct field started with `go t.f()`, generic `Spawn[T]`.

The fixer's admitted residual (non-empty interface laundered to `any`) I could not turn into a bypass: `ChangeType`/`MakeInterface` operands are seeded (G declined). The bypasses above are other holes.

### ST-002: cannotPanic misses three panic sources
Template: `Put` recovers; `fill(e)` between copy and store writes `QQQQQQ` into e on the second call and then panics. Original after the rejected Put reads `ABCDEF`; rewritten reads `QQQQQQ`.
- P1: callee panics through range-key indexing on a global slice that another cannotPanic-clean function sets to nil: `for i := range g { shrink(); _ = g[i] }` with `func shrink(){ g = nil }`. The "assigned in body" check does not see assignments in called functions.
- P2: nil-pointer receiver, value-receiver method: `var p *T; p.Val()` (SelectorExpr is a MethodVal, only FieldVal is flagged).
- P3: comparing uncomparable dynamic types: `var a, b any = []int{1}, []int{2}; _ = a == b` (== / != on interfaces is not flagged).
Correctly declined: nil map write (P4), `for i:=0;i<len(q);i++ { q = q[:0]; _ = q[i] }` (P5), range with reslice (P7), append, channel ops, interface calls, function values, constant divisors.

### ST-003: embedded pointer
`type Outer struct{ *Inner }`, container `c.slots[i]` where `slots` belongs to the embedded `*Inner` (nil). `nilGuards` guards `c != nil` only; the implicit `c.Inner` dereference is unguarded, so the peek panics before `note(len(d))`. Original `noted 4`, rewritten `noted 3` (N1). Explicit `(*c).in.slots[i]` is handled (N2 identical).

### ST-004: interior pointer
`h := *(*[]byte)(unsafe.Pointer(&c.slots[0]))`, then another Put, then print h. Original `aaaa`, rewritten `bbbb` (U1). `reflectReach` only looks at conversions whose operand type contains the owner or the array type; `*[]byte` (pointer to one slot) contains neither. Declined correctly: reflect via generic `show[T]` (U4), pointer in a global `any` (U5), `reflect.ValueOf(c.slots[0])` (U3, reader_retains), `unsafe.SliceData` (U2).

## Over-restriction (important)
`golife reuse -slots` on bench/slotcache: origin/main 1 transformed, 6 rejected; PR head 0 transformed, 7 rejected. The one eligible site (`Cache.Put`, main.go:46) is now `container_reaches_reflect_or_unsafe`, caused by `runtime.KeepAlive(&c)` in the benchmark's `run`, i.e. any `*Container` converted to `any` for a no-op or non-reflecting sink. Every other root in the file is flagged for the same reason as well. The headline `-slots` benchmark workload (bench/eval-slots.sh) therefore no longer exercises the transformation. A narrower rule is needed (for example ignore `runtime.KeepAlive` and calls whose callee is known not to reflect, or flag only conversions that reach reflect/fmt).
bench/mutablecache: identical (0 transformed, 2 rejected in both).

## Regression tests
`TestSlotAuditRegressions` and `TestAuditCallbackReadersAndReflectBlockReuse` pass at the PR head. Run against origin/main (PR test files copied in): `TestSlotAuditRegressions` FAILS, slotgen does not build (new constants). They assert differential output and decline reasons, not internals. They cover only func-literal callbacks, none of the attack shapes above.

## Diff review
No new unsoundness beyond the gaps above. `cannotPanic` is a syntactic allow-list, which is the right shape, but the three misses show that range-key and receiver reasoning needs the callee-mutation and implicit-deref cases. The new `spawned()` rule assumes the analysed callee does not hand its parameter to a spawner.
