# Audit #92 section 2: ownership and lifetime soundness

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5 linux/amd64. Findings phase only; no source changed.

## Scope and method

Read: `internal/flow` (trace.go, flow.go), `internal/check`, `internal/effects`, `internal/lifetime`, `internal/iterlife`,
`internal/reclaim`, `internal/reuse` (reuse.go, slots.go, growth.go, typed.go), `internal/typedreset`. Not read in depth: region,
slotgen, appendgen, model, nativetransform (other reviewers own their semantics).
Method: each bullet and example of issue sections 2.1-2.4 was turned into a Go program (about 70 programs) and run through
`golife analyse`, `reclaim -all`, `reuse -typed -slots -growth -regions -out`, and `run -shadow=native`. For rewrites the original and
the `-overlay` build were run and compared. Scratch programs that were only fail-closed controls are summarised in the table below.
Decision paths: `analyse` emits a *candidate with release point* (no backend consumes it; `reclaim` records `no_backend`); the
transformations that actually rewrite source are `reuse` (buffer, typed, slots, growth, regions), whose eligibility comes from
`reclaim.Build` plans.

## Ownership invariants, responsible code, conservative assumptions

| # | Invariant | Established by | Depends on |
|---|-----------|----------------|-----------|
| I1 | Every derived reference of the allocation is in the traced set (slices, element/field addresses, phis, converts, call results) | `flow.step` (internal/flow/trace.go:~230-380); iterlife `use` (iterlife.go:~215) | Any instruction not listed falls to `default` and adds blocker `unmodelled_use` / iterlife reject (fails closed). Statically established. |
| I2 | No alias stored where it can outlive the scope | `stepStore` (trace.go:~400-460) store_escape; iterlife `Store` case | Local var slots admitted via `isVarSlot`; everything else blocks. |
| I3 | Callees do not retain parameters | `effects.computeOne`, iterated to a bounded 12-round fixpoint from an all-unknown start (effects.go:~100) | Start state is the conservative top, so non-convergence is safe. Recursive cycles stay unknown. Contracts (io, decoders) are trusted assumptions, reported as `conditional`. |
| I4 | One static site = one live object per proof | `check` cond `not_in_loop` (check.go:67); iterlife for loops | CFG-only loop test (`blockInLoop`); allocation identity across calls is per-call-site, not per site (see I8). |
| I5 | Release is after the last access on every path | `releasePoints` (check.go:958): last access per block, rejects when another access is reachable, exit release on uncovered returns | **Only accesses made by instructions in the terminal function itself are counted (see OWN-001).** |
| I6 | No surviving parent alias after transfer | `parentAliasOK` (check.go:675) using `isAfter` (conservative: loops and unknown order count as after) | Syntactic SSA uses only. |
| I7 | Unique transfer path | `terminalFuncs` (check.go:750): fan-out, fork, cycle all fail | Static call sites only (`g.CallSites`); dynamic callers are not modelled but only receive fresh objects. |
| I8 | A plan applies to exactly one rewritten statement | `reuse.planWithin` (reuse.go:971) | **Violated: first plan whose position lies inside the call range wins (OWN-002).** slots/growth match by line and fail closed on duplicates. |
| I9 | Per-iteration confinement | `iterlife.Analyse`: referrer closure, header-phi back-edge rejection, bypass-cycle rejection | Natural loops only; hoist point is the innermost loop, so alias leaving only through an outer loop edge (`continue outer`) is correct (tested, cf2, output identical). |

## Positive controls (Alloy correctly declines)

All verified at the pinned revision; none is a defect.

| Program | Result |
|---|---|
| Issue 2.2 example (data, a, b, p, consume(data), *p) | candidate released after `*p` load (correct: last access) |
| Issue 2.3 `go consume(data)` + `inspect(alias)` | unknown, `no_parent_alias_after_spawn` |
| Issue 3 conditional publish (global store) | unknown, `store_escape` |
| Issue 3 deferred closure reading data | unknown, `closure_capture_escape` |
| Issue 3 loop-carried `previous` | region_candidate, no release point; reuse declines `back_edge_alias` |
| ownership fork (go on one branch, sync use on other) | unknown, `no_parent_alias_after_spawn` |
| interior pointer to global, struct alias, map/interface/chan/array stores | unknown (store_escape, store_to_map, interface_box, channel) |
| 19 callee shapes retaining a loop buffer (global, field, via param, goroutine, closure, defer, recursion, variadic, map, chan, iface, returned alias) | all declined by reuse |
| loop buffer: closure capture, defer capture, goroutine arg, chan send, append, loop-carried phi, nested-loop carry, switch/fallthrough, labelled continue, range-over-func, `&&` short-circuit, recover | declined or output identical |
| zero-elision (read before copy, conditional copy, partial copy, callee reads) | zeroing kept; outputs identical |

## Confirmed findings

### OWN-001
Severity: P0 (analyser claim; mitigated because no backend consumes candidates)
Review area: ownership/lifetime, section 2.4 (static last use vs final dynamic use)
Affected revision: 8025452
Affected files: internal/flow/trace.go (`stepCall`, ~line 520-570), internal/check/check.go (`releasePoints` 958, `terminalFuncs` 750)
Summary: When a tracked value is passed to a synchronous in-scope callee, the callee's parameter is traced but no `Access` is recorded at the call instruction in the caller (or terminal). `releasePoints` therefore places the release after the last *direct* access in the terminal function, which can precede a call that still reads the storage. Any program that fills a buffer and then hands it to a reading function is affected.
Violated invariant: I5 (release after every reachable access).
Minimal reproducer: docs/audit/testdata/OWN-001/sync_callee (also goroutine_chain, slice_literal).
```go
b := make([]byte, 8); b[0] = 1; use(b) // use reads b[0]
```
Expected: no release before use(b), or release after the call.
Actual: `decision candidate, unique transfer`, `release after *t2 = 1:byte (write_through) in t.f @main.go:9:3`, `lifetime_safety=proven`.
Evidence: `run -shadow=native` on the same program: `use_after_free - access to freed object #1 (allocated at main.go:8; released at main.go:9; accessed at main.go:10 ...)`. Goroutine variant: release in `consume` after `b[1]=3`, helper(b) read afterwards, three use_after_free reports. Composite-literal variant: candidate, native shadow reports no violation (instrumentation does not track unbound literals), so the independent verifier is blind to it. `golife coverage` counts these as `candidate` sites.
Affected transformation strategies: `deterministic_reclamation_candidate`; coverage and depclass headline numbers (`depclass.go:97`). Not `reuse` (it uses effect summaries and iterlife).
Root cause: stepCall deep-mode crosses into the callee by enqueuing the parameter and never emits an access (or a callee-closure access summary) at the call site. A terminal with zero direct accesses fails closed ("no tracked access"), which hides the problem in simple tests.
Recommended remediation: treat every synchronous call receiving a tracked value as an access at the call instruction (or extend the terminal to the callee closure); add these fixtures as regressions.
Regression test: the three fixtures above; assert the release is not before the call.
Verification status: Confirmed.

### OWN-002
Severity: P0
Review area: ownership/lifetime, 2.1 allocation identity (generic instantiations, compiler-duplicated sites)
Affected revision: 8025452
Affected files: internal/reuse/reuse.go (`planWithin` 971, `planFor` 966), internal/reuse/typed.go (`typedEligible` 282)
Summary: The source rewriter maps an AST `make`/composite allocation to an analyser plan by source position, taking the first plan whose position lies within the call's range. Several SSA sites can share one source position (one per generic instantiation) and nested allocations share a range. If one instance is eligible and another is not, the eligible plan is applied to the shared source, rewriting the instance that retains the buffer.
Violated invariant: I8 (one plan, one statement), and "a surviving alias is never invalidated".
Minimal reproducer: docs/audit/testdata/OWN-002/generic_bytes: `Run[T Keeper]` allocating `buf` per iteration and calling `k.Keep(buf)`; `Benign.Keep` ignores it, `Retain.Keep` appends to a global.
Expected: declined (the Retain instance retains the buffer).
Actual: `TRANSFORMED ... buffer reused across iterations`; output changes from `[[1 0 0 0] [2 0 0 0] [3 0 0 0]]` to `[[3 0 0 0] [3 0 0 0] [3 0 0 0]]`. Swapping the call order gave the same result (g2, same outcome).
Evidence: `golife reclaim -all` lists `buffer_reuse ... t.Run[t.Benign]` and `retain_gc ... t.Run[t.Retain] declined callee_retains` at the same position 19:14. Typed variant (generic_typed): output `r0 r1 r2` becomes three empty lines. Non-generic variant (nested_make): `make([]byte, len(make([]byte, 4)))` takes the inner site's eligible plan for the outer escaping buffer, same corrupted output.
Affected transformation strategies: `reuse` buffer reuse, typed reuse (both via planWithin). `-slots` (line match, "several slot stores on one line" decline) and `-growth` (every site on the line must be eligible) fail closed.
Root cause: position is not an allocation identity; first-match instead of requiring all matching plans to agree.
Recommended remediation: require every plan at a position to be eligible, and exactly one plan per allocation for a non-generic function; decline when counts differ.
Regression test: the three fixtures; differential run must be identical.
Verification status: Confirmed.

## Hypotheses (not reproduced)

### OWN-003
Severity: P2. Release-point computation may emit both a block-level release and an exit release on a path (`releasePoints` adds an exit release for any return block not dominated by a release block, which a release-bearing branch can reach), i.e. a possible double release. Not run, because no backend consumes the points. Confirm by running native shadow on a branch-exit fixture and looking for `duplicate_release`.
Verification status: Hypothesis.

### OWN-004
Severity: P2. Pointer map keys: `flow.step` `MapUpdate` blocks only `ins.Value == v`, not `ins.Key == v`, so a tracked pointer used as a map key is not a blocker. Identity-only use is harmless unless storage is reused at the same address. Confirm with a candidate whose key escapes followed by physical-address reuse in a reuse plan.
Verification status: Hypothesis.
