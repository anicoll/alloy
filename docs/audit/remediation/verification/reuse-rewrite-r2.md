Independent verification: PR #109 round 2 (fix/reuse-rewrite, head c92069b), cluster reuse-rewrite-r2

| Finding | Verdict |
|---|---|
| RT-002 dynamic recursion | NOT FIXED (several false accepts that retain 1 MiB per active frame, depth 100 gives 101 MiB vs 0 stock) |
| TR-002 per-file constant | VERIFIED (residual: a hand-written same-named constant in a _test.go file; fails loud) |
| Round-1 verified items (OWN-002, TR-001, ST-005, FM-001/2, TR-003, TR-005) | unchanged; TestAuditFixturesKeepBehaviour passes at head |

## Round 1 attacks rerun (att/, golife built from c92069b)
All 23 round-1 variants: RESULT identical (rt_closure, rt_funcvalue, rt_callback, rt_iface, rt_methodvalue, rt_generic, rt_generic_implicit, rt_iife, rt_method, rt_mutual, rt_static all declined; gen_*, tr003_*, st005_* identical). tr002_names (a-b.go, a_b.go, a.b.go, e/e-acute): 5 transformed, builds, output identical (was a build error). Original audit fixtures: TestAuditFixturesKeepBehaviour passes.

## RT-002 heuristic attacks (all in /tmp/claude-1000/s/448568386658/scratchpad/v/att2, att3, att5; heap MiB at the deepest point, stock = 0)
Declined correctly: callback map filled at init, fmt.Sprint(T) with String() (Stringer via fmt and via any), http.ServeMux/Handler registry, reflect.ValueOf(fn).Call, sort.Slice with recursing closure, sync.Once.Do, goroutine+func literal, method expression T.M and (*T).M, method expression in a var, mutual recursion (static, and through a func value), embedded interface called as r.W.Walk, promoted method through an outer struct, generic type method, cross-package interface call when both packages are loaded, recursion after the loop (liveness frees it, identical).

False accepts (all retain 101 MiB at depth 100; identical to unfixed main):
1. Closure wrapper (att5/closure_wrapper, closure_method, att2/slices_sortfunc): `f = func(d int){ walk(d) }` in main, loop in walk calls f. dynReach only follows static callees of FuncDecls reached as values. The callees of a FuncLit that is itself a value (here walk) are never added, so walk is not a possible target. This is the most natural shape of RT-002.
2. Interface method promoted through an embedded interface in a struct (att2/embed_iface, att5/embed_iface2): `r.Base.Walk(d-1)` where Base embeds interface W. calleeFunc checks types.IsInterface(sel.Recv()), which is the struct Base, so the call is treated as a static call to the abstract method. isDynamicCall is false and the method name is never recorded in ifaceNames. (r.W.Walk is caught.)
3. Channel-driven re-entry (att2/chan_driven): walk sends on a channel and waits, a worker goroutine calls run(d) -> walk(d). No call-graph cycle and no dynamic call.
4. reflect Method/MethodByName (att2/reflect_method): `reflect.ValueOf(T{}).MethodByName("Walk").Call(...)`. The loop is seen as dynamic, but T.Walk is not a possible target (not used as a value, name not an interface method called anywhere), so the gate passes. (reflect.ValueOf(walk).Call is caught because walk is used as a value.)
5. Module paths without a dot (att2/helper_dyn with go.mod "module scratch", also "myapp", "app"): isStdlib is "first path element has no dot", so the user's own packages are treated as stdlib and callee bodies are not analysed. A loop that calls a same-package helper which calls a func var is accepted (101 MiB). With module example.com/x the same program is declined. This is a fail-open bug that affects many real modules.
Also noted: defer after the loop gives 1 MiB at depth 100 (not depth-growing).
Library analysed alone: the cross-package case is declined only because both packages were loaded; with ./lib alone it is declined as "no plan covers", which is unrelated.

## TR-002 checks
Name is alloyReuseMaxRetain_<index in CompiledGoFiles>. Indices are unique per package; sibling transformed/untransformed files, //go:build ignore files and a tagged file (-tags tagged) all build (att4/tr002_mix). golife reuse never loads tests, so _test.go files are never rewritten. Residual: a _test.go file that itself declares alloyReuseMaxRetain_0 collides ("redeclared", go test build error). Fails loud, contrived.

## Over-restriction
Bench with -growth -typed -regions -trust-io-contract -trust-decoders: httpreq 1 transformed -> 0 (known cost); bytepipeline, reusebuf, compress, typedreuse, appendgrow identical to main.

## CI and mergeability
`gh pr checks 109`: test pass on c92069b. Head is behind main (main now has #107 and #110) but a trial merge is clean, and GitHub reports mergeable=MERGEABLE, mergeStateStatus=CLEAN.

## Suggested fixes
- Treat a FuncLit that is a value as a root: add its static callees to the reach set (and treat any function it calls statically as a possible target).
- In calleeFunc/isDynamicCall use the method's declared receiver (sel.Obj().Type().(*types.Signature).Recv().Type() interface) so promoted interface methods are dynamic; record their names.
- Use pkg.Standard / GOROOT instead of the dot heuristic for isStdlib.
- For channel and reflect cases either decline any loop with a channel send/receive or reflect use in functions that are goroutine/ reflect-reachable, or bound total retention.

MERGE VERDICT: NOT VALID (RT-002 still has silent false accepts with unbounded retention: closure wrapper, promoted embedded-interface call, dotless module path, reflect MethodByName, channel-driven re-entry)
