# #117 Gate 2 — native cross-function plans

Baseline `6159701` (main after #151).

## Change

- `internal/nativetransform.prescanCrossPlans` binds a plan whose
  release lies in a different function to a callee parameter, placed
  by the existing `planReleases` machinery when the callee is
  transformed. The allocated variable's identity is taint-tracked as
  a least fixpoint anchored at the planned allocation: a variable is
  tainted only when every assignment denotes the planned allocation,
  and a function is returning-tainted only when every return does.
  Propagation covers returns, reassignments, subslices and identity
  pass-throughs. A parameter position binds only when every call
  site passing it passes tainted storage; anything else is a gap and
  keeps the allocating function's scope-exit fallback.
- Call results from plan-returning functions inherit plan ownership
  (scope-exit release suppressed). Method targets are keyed by
  receiver-uniqueness, not bare name.
- `syncAround` records `go` argument accesses before `GoSpawn`, so a
  callee release is happens-before ordered after the spawn argument
  evaluation (previously the only violation left on `target_transfer`).

## Evidence

- `testdata/target_transfer`: `plan_validated 1, plan_ambiguous 0,
  violations 0` (before: release at scope exit in `launch`,
  access-after-release in `consume`).
- Unit tests: direct call, `go`, two-caller gap, overwrite,
  conditional return, closure call site, gap fallback, seed
  re-allocation, assignment and return cycles, return chain.
- Independent verification (two rounds): first round found five
  defects (flow-insensitive taint, existential return/identity,
  invisible closure call sites, lost fallback on gaps, bare-name
  methods); second round found three fixpoint artefacts
  (re-allocation, assignment/return cycles). All fixed with
  regression tests; final verdict pending at time of writing.

## Remaining gaps (documented, fail closed)

- Release in the immediate caller after the allocating call
  (`waitgroup_joined`, `slice_send` channel receiver) — not a callee
  parameter placement.
- Call sites and allocations inside function literals beyond
  name-based taint; generic instantiations (`buildG[byte]`).
- Callees shared by unrelated allocations at the same parameter
  position (e.g. `cmd/demo`'s `consume`).
