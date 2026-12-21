# Issue #133 — scope decision: compiler-native observation experiment

## Decision

**Declined for now (deferred, not rejected permanently).** Building
an isolated instrumented Go toolchain is **not approved** at this
time. The approved scope was design plus existing public compiler
diagnostics, which is what
[`evaluation.md`](evaluation.md) executes. Per the issue's own gate —
"If declined, record the reason and stop there" — the fork
experiment stops here. The design in [`design.md`](design.md) is
recorded so a future approval can execute it without re-deriving it.

Recommendation to #129: **REFINE** — continue with public-diagnostics
fusion and external-SSA recovery (notably append-growth origins);
revisit a fork only when the revisit criteria below are met.

## Grounds, under #92

The audit decision (`docs/audit/decision.md`) is "Proceed with
restrictions": continued research is justified for the opt-in
plan-engine reuse subset, and explicitly does **not** justify
backend investment or movement toward general-purpose compiler
backend work. An observation-only fork is not itself an optimisation
backend, but it is a standing fork-maintenance commitment against
`cmd/compile` internals — the same cost centre the decision declines
to fund, incurred before the evidence exists that the facts would
change any decision. The kill/continue criteria in decision.md §6
also remain the governing thresholds; nothing in this issue may
relax them.

## Grounds, under #129

#129 is the exit gate for the current phase and lists "Forking the
Go compiler" among its non-goals; its Option C (hybrid memory
management) requires "a separate research decision authoris[ing] the
next experiment" *after* independently validated lifetime evidence.
#129's dependencies (#117 verification, #119 performance, #120
adversarial, #121 remediation, #128 feasibility) are not all complete
and its final evaluation revision is not yet pinned. Starting a
forked-toolchain workstream now would (a) pre-empt that gate,
(b) contaminate the pinned-baseline comparison #129 must make, and
(c) spend the scarcest resource — maintenance attention — before
#128 establishes byte-weighted unresolved cost on ordinary workloads.

## Evidence basis

From [`evaluation.md`](evaluation.md) (five development fixtures,
stock go1.27.5; no #119 holdout touched):

- 50 external-SSA sites, 39 unknown. Stock `-gcflags=-m` diagnostics
  report 9 sites stack-kept (6 former candidates, 3 former unknowns,
  the latter all fixture input literals). No unknown site became a
  candidate. The blocker families behind the remaining unknowns are
  mainly retention/alias semantics and unmodelled callees.
- 134/160 diagnostics do not join to a site. They mix inlining and
  parameter-flow notes with real heap diagnostics (escaping append
  growth, closures, interface boxing), so the join itself is a limit.
- Implicit allocations are a gap in the external inventory: the
  append fixture has 3 append loops but 2 sites, both in `main`. The
  stock compiler already reports the escaping growth (`-m`) and shows
  all three in SSA dumps (`GOSSAFUNC`), and `appendgen` models append
  chains for reuse. A future native-origins record should be measured
  against that baseline.
- The public route adds one cached `-gcflags=-m` build per
  escape-fused report (indicatively 0.2 s on one fixture); the fork
  route is a per-release maintenance obligation.

## Findings provided to #128

- Unresolved cost in these fixtures is dominated by semantic
  retention (store-to-global, returned-to-caller, capture escape,
  dynamic calls), which compiler-native *facts* do not discharge.
  #128's byte-weighted feasibility numbers should therefore not
  assume a native-facts recovery fraction without the implicit-
  allocation correction below.
- Implicit allocations (append growth first) are missing from the
  external site inventory: byte-weighted denominators built purely
  from SSA sites undercount growth-heavy workloads. Native origin
  records — or the existing `appendgen` recovery — must be joined
  before attributing that cost to "unresolved lifetime".
- Profile/escape joins are line-level and generics multiply
  instantiations; ambiguous cost must stay visible (#128 denominators
  already require this).

## Revisit criteria (all required)

1. #129's final evaluation is complete on a pinned revision and its
   consolidated decision explicitly recommends investigating
   compiler-native facts (beyond Option C's general authorisation).
2. #119's gate outcome is recorded without retrospective threshold
   changes.
3. Byte-weighted evidence from #128 (or a successor measurement)
   shows a material share of unresolved cost caused *specifically*
   by implicit-allocation invisibility or join instability, after
   crediting `appendgen` recovery and public `-m` fusion — i.e. the
   gap this evaluation could only count in sites, not bytes.
4. A named owner and per-Go-release maintenance budget exist for the
   out-of-tree `cmd/compile` patch, with the `design.md` protocol
   adopted unchanged (pinned revision, unmodified control,
   instrumented-off equivalence before any measurement is trusted).

If criteria 1–4 are met, the experiment in `design.md` is the
approved shape: observation-only, isolated, no code-generation
changes, no consuming of candidate releases, #119 holdouts untouched.
