Independent verification: PR #109 (fix/reuse-rewrite, head 7e3cf5c), cluster reuse-rewrite

Method: original audit reproducers (ownership-cfg, storage-transform-runtime, repro-correctness, formal-model) run with golife built from main (8025452) and from the PR head, using every transformation flag (plan engine), plus `-engine legacy` for FM-001/FM-002. About 30 new attack variants. Regression tests run at main. Scratch merge with fix/slots-regions. Bench comparison. GOMAXPROCS=2.

| Finding | Verdict |
|---|---|
| OWN-002 / TR-001 / ARCH-001(c) exact-position and generics | VERIFIED |
| ST-005 zero-length regions slab | VERIFIED |
| FM-001 legacy go/defer | VERIFIED |
| FM-002 &(buf[i]) | VERIFIED |
| TR-003 predeclared redeclared | VERIFIED (over-broad, fail-closed) |
| TR-005 overlapping edits | VERIFIED (over-broad, fail-closed) |
| TR-002 per-file constant | VERIFIED-WITH-RESIDUAL (fails loud) |
| RT-002 static self-recursion | NOT FIXED beyond the static case: residual is an unbounded-retention false accept (P1) |

Reproducers: every original fixture that differed at main is identical on the PR (OWN-002 x3, TR-001 x3, ST-005, FM-001 x2, FM-002 (legacy), TR-003 x3, TR-005 growth_with_make / growth_with_slot / shadowed_global, TR-002, RT-002). Example: RT-002 main "heap MiB 101" vs PR "0", rejected "function is recursive". ST-001/2/4 reproducers still differ; they belong to PR #107, not this PR.

Regression tests: TestAuditFixturesKeepBehaviour fails 26 of 27 subtests at main (the 27th is the benign control) and passes on the PR. The tests run the program and compare output, with a reason substring as a secondary check. They have no case for the residuals below.

## New defects

1. RT-002 residual (P1, enabled transformation, unbounded retention). isRecursive only follows direct static calls within the package, so these are still rewritten and retain a 1 MiB buffer per active frame (depth 100 gives 101 MiB retained vs 0 stock). Reproducers in /tmp/claude-1000/s/448568386658/scratchpad/v/att/: 
   - rt_funcvalue (call through a package-level func var), rt_callback (walk passed as a func argument), rt_methodvalue (method value stored in a field), rt_iface (self-call through an interface), rt_closure (recursive closure, the loop is in a FuncLit inside main), 
   - rt_generic (explicit instantiation `walk[T](...)`: the callee is an IndexExpr and calleeFunc returns nil; implicit `walk(...)` is declined correctly).
   Declined correctly: static, method, mutual, iife, implicit generic. Cross-package mutual recursion can only go through function values or interfaces, so it is the same class.
2. TR-002 residual (fails loud, build error): file names that sanitise to the same fragment collide, e.g. a-b.go, a_b.go, a.b.go (also non-ASCII). The package-scope check does not see sibling files' new constants. Reproducer: att/tr002_names. Result: "alloyReuseMaxRetain_a_b redeclared", rewritten program does not build.

## Attacks that held
- Generics: methods of generic types, closures in generic funcs, instantiation from another package (lib analysed alone gives "no plan covers"), type-parameter lengths, inlined make helper: all declined or identical.
- TR-003: local-only `len`, type param named nil, import alias `byte`: declined. Dot-import can't shadow lowercase predeclared names: accepted correctly.
- ST-005: n=0 mixed with n>0, nil/cap/append/string checks, negative n panics: identical.

## Over-restriction
- bench workloads bytepipeline, reusebuf, compress, httpreq, typedreuse, appendgrow with -growth -typed -regions -trust-io-contract -trust-decoders: site counts and reasons are identical to main. 0 sites lost.
- Synthetic: the TR-003 check is package-wide (a local `len` in an unrelated function declines every rewrite in the package) and TR-005 declines the whole file when growth and slots edits overlap. Both are fail-closed.

## Integration with PR #107
`git merge --no-commit origin/fix/slots-regions` merges cleanly (no conflicts; slots.go auto-merged). `go build ./...` ok; `go test -p 1 ./internal/reuse/... ./internal/slotgen/...` passes (reuse 133s, slotgen 9s), which includes the slot audit fixtures.

## Merge
CI `test` passes on the head; mergeable state was UNKNOWN when queried. Not merged: the RT-002 residual is a silent false accept with unbounded retention, so the merge rule's first condition fails; also, I received merge authorisation only via an agent message, not from the user. Send RT-002 back to the fixer (declines functions whose body calls any func value, interface method or itself via instantiation, or any loop inside a FuncLit that is reachable recursively; or bounds total retention).
