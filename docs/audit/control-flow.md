# Audit #92 section 3: control flow and SSA correctness

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5. Findings phase only.

## Scope and method
Reviewed how `go/ssa` shapes are consumed: `flow.step` (internal/flow/trace.go), `check.releasePoints/isAfter/dominates`
(check.go), `iterlife` (natural loops, header phis, bypass cycles), `reuse` (AST-level loop handling, `hasGoto`). The examples of
issue section 3 and about 30 further programs were run through analyse, reuse (with output comparison) and native shadow.
Evidence classes: Tested = ran at pinned revision; Statically established = read in code.

## Key mechanisms
- Unsupported SSA instructions: `flow.step` default case adds blocker `unmodelled_use` (fails closed). iterlife default rejects. Explicit blockers for Defer, Select, Panic, MakeInterface, MapUpdate value, append, Send.
- Loops: `blockInLoop` is CFG reachability (any cycle, incl. goto); `check` rejects loop sites and any access set that can reach itself.
- Dominance: `isAfter` returns "after" whenever order is unknown or either block is in a loop (conservative).
- iterlife requires a natural loop (header dominates latch); irreducible -> `irreducible_loop`; non-header cycles -> `cycle_bypasses_header`.
- reuse rewrites source only for `for`/`range` statement bodies whose direct statement is `x := make([]byte, n)`; functions with `goto` are declined.

## Support matrix
Y = modelled, N = declined/fails closed, S = silently not considered (no diagnostic), P = partial. Evidence: Tested unless noted.

| Construct | analyse (check) | iterlife / reclaim | reuse rewrite | native shadow |
|---|---|---|---|---|
| if/else, early return | Y (per-return exit release) | Y | Y | Y |
| switch, fallthrough | Y | Y (loop-carried via phi rejected) | declined if alias escapes | Y |
| short-circuit `&&`/`||` | Y (phi/blocks) | Y | Y (transformed, output identical) | Y |
| for / range loop | alloc in loop: N (unknown or region_candidate) | Y if confined | Y | Y |
| nested loop, `continue outer`, labelled break | N for loop sites | Y, hoist at innermost loop; outer carry correct | Y | Y |
| goto (backward loop) | N (loop site), unknown | `irreducible_loop` or P | S: function with goto gets no TRANSFORMED/REJECTED for make outside a for body (0/0 output) | P |
| defer capturing value | N (`deferred_use` / `closure_capture_escape`) | N `closure_capture` | N | Y |
| defer not capturing value | Y | Y | Y | Y |
| panic + recover | Y when value not involved; `panic_escape` blocker if value is the panic value | Y; capture in recover closure rejected | Y | P |
| `runtime.Goexit` | Unknown: no special handling; only the defer rules apply (not tested) | same | same | not tested |
| go statement | Y (unique, not in loop, no parent alias) | N `goroutine_argument` | N | Y |
| select | N (`select_participation`) | N | N | gap |
| range-over-func (iter.Seq) | body is a synthesized closure; stores to captured vars -> store_escape (N); simple bodies analysed as non-loop sites (Y) | N (no loop in SSA body) | N (no plan) | not tested |
| recursion | P (summaries stay unknown in cycles; transfer cycles fail) | P | P | Y |
| generics | Y per instantiation in analyse | per instantiation | **wrong: plans merged by source position (OWN-002)** | not tested |
| closures/func values | N dynamic_call/unmodelled_callee | N | N | Y |
| multi-value returns | Y (`Extract`, `ReturnsFromParam`) | Y | Y | Y |
| unreachable blocks | not special-cased; graph built from `fn.Blocks` | same | n/a | n/a |
| compiler-generated wrappers (method value/bound) | reached via MakeClosure; Unknown for dynamic | N | N | not tested |

Answer to "can unsupported constructs silently disappear?": in the SSA walkers, no (default blockers). The silent paths are at the
AST/plan boundary: position-based matching (OWN-002) and unreported skip of goto functions and non-statement-level makes.

## Confirmed findings

### CF-001
Severity: P3
Review area: control flow / native verification coverage
Affected revision: 8025452
Affected files: internal/nativetransform (source instrumentation), cmd/golife/shadow.go
Summary: The native shadow instrumenter relocates statements so a `//go:noinline` (or any pragma) comment is left misplaced, breaking the build. The tool aborts with a build failure rather than a gap report.
Minimal reproducer: docs/audit/testdata/CF-001/noinline.
Expected: either a preserved directive or a reported coverage gap. Actual: `golife run -shadow=native: build failed ... ./instrumented_0.go:6:3: misplaced compiler directive`.
Root cause: comments/pragmas not carried when rewriting declarations. Remediation: preserve doc comments on declarations. Verification status: Confirmed (loud, not unsound).

### CF-002
Severity: P1 (shared with OWN-001; control-flow view)
Review area: loops and last use
Summary: `releasePoints` accepts a single-block "terminal" where a loop-free path contains a call that reads the value after the last direct access (OWN-001), so the last static access in the function is taken as the last dynamic access. Reproducers: docs/audit/testdata/OWN-001/*. See OWN-001 for output and remediation.
Verification status: Confirmed (via OWN-001).

### CF-003
Severity: P2
Review area: diagnostics for unsupported shapes
Summary: A loop built from `goto` containing `buf := make(...)` and a loop-carried `prev` yields `golife reuse: 0 transformed, 0 rejected` and no per-site line; the reason is not recorded. Behaviour is safe (no rewrite) but the rejection is silent. Program: scratch l9 (loop via `goto loop`; reproduce by writing it and running `reuse`). Verification status: Confirmed (observed output only; no reproducer file kept).

## Hypotheses
- CF-004 (P2): `runtime.Goexit` in a goroutine terminal with deferred readers: the defer rules (`deferred_use`) should cover it but it was not run.
- CF-005 (P2): `effects.ComputeAll` returns after 12 rounds without a convergence signal. The start state is conservative so this is safe, but deep non-recursive call chains beyond the round limit lose precision silently.
