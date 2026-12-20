Independent verification: PR #108 (fix/release-point, head 7cc72c2), cluster release-point

| Finding | Verdict |
|---|---|
| OWN-001 (+CF-002, DIFF-001, CC-003) | VERIFIED-WITH-RESIDUAL |
| VER-001 | VERIFIED |
| MUT-001 | VERIFIED (note: test is not a main-failing regression) |
| CC-011 | deferred, not assessed |

Reproducers. OWN-001/sync_callee, goroutine_chain, slice_literal and REPRO-CC-003 (both variants): at origin/main the release is before the call (`release after *t2 = 1:byte (write_through)`); at PR head it is `release after use(t1) (call_use)`, `after helper(b) (call_use)`, `after read(t13) (call_use)`, `after sum(t0) (call_use)`. VER-001: testdata/ver001_scope_end is model_checked at main and `model_scope_end_only` at the PR head; a genuine scope-end release (model_checked_scope_end) keeps model_checked.

Oracle campaign (difftest overlay from origin/audit/verification-testing, seeds 1000-1499 x simple/ambiguous/concurrent, 2 reps, 1500 programs each tree):
- origin/main: unsafe=117 (programs with candidates 810)
- PR head: unsafe=0 (programs with candidates 1062; more candidates because releases moved later instead of being declined)

Attack variants (about 60 shapes, two files, run on both trees). Fixed on PR (release moved after the call): static calls, nested f->g->h, generic and constraint-generic callees, variadic `rdV(b)` and `rdV(xs...)`, struct arg, [][]byte arg, pointer-to-slice (`rdP(&b)`), method on *S, method on named type, receiver S.get, cross-package and cross-module callees, `rd2(b,b)`, sub-slice arg. Declined with a blocker (not candidates): interface method calls (dynamic_call), io.Writer.Write, bytes.IndexByte (unmodelled_callee), non-constant function values, method values, closures called synchronously or via defer (closure_capture_escape / deferred_use), callee storing to global (store_escape), append, reflect/fmt/sync.Pool (interface_box), range-over-func, loops/branches around the call (terminal_release_point). `copy` is a contract access and stays correct.

Residual (NOT FIXED, pre-existing shape that the PR leaves unsolved): a synchronous callee that spawns a goroutine reading the value, with no join before return.
```go
func spawn(b []byte, ch chan int) { go func() { ch <- int(b[0]) }() }
func f() { b := make([]byte, 8); b[0] = 7; ch := make(chan int); spawn(b, ch); println(<-ch) }
```
PR head: candidate, `release after spawn(t1, t3) (call_use)`. `golife run -shadow=native -dir <dir> .` reports `use_after_free ... released at main.go:11; accessed at main.go:5`. Same at main. A call_use at the call is not enough when the callee leaves a goroutine behind; the spawn inside a callee needs to be a blocker or a transfer. (A spawn with a join, e.g. WaitGroup, is correctly safe.)

Other notes:
- MUT-001 test (TestDeferredUseBlocksCandidate, fixture mut001_defer_read) also passes at origin/main, since the deferred_use blocker already existed. It kills the mutation, but it is not a main-failing regression test. The OWN-001/VER-001 fixtures do change between trees. The new tests cannot be compiled at main (they reference the new symbol), so main behaviour was checked via golife binaries on the fixtures.
- `go test -p 1 ./internal/lifetime ./internal/flow` passes at the PR head.
- model_checked for region_candidate/iteration_candidate sites is unchanged by the PR (the new demotion applies only to Decision==candidate). I did not find such a site that has model_checked in the workloads tried.
- Over-restriction: `analyse -format=json` site and decision counts are identical at main and PR head for cmd/demo (21 sites, 6 candidate, 15 unknown), bench/jsonparse, bytepipeline, compress, httpreq, cliparse, pprofparse. No decision changed on any site. None of these have a model_checked candidate, so VER-001 demotion was exercised only on the fixtures.
- Diff review: no new unsoundness found beyond the residual above. call_use is recorded only for kind=="call" with an in-scope callee body; go/defer remain handled by the existing paths.
