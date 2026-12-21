# Shared interface proposal — DRAFT for Agent B (#118) to accept or reject

**Status: proposal only. Not implemented, not agreed.** This draft
exists so Stage 1 coordination can name what B must decide before
Stages 2–3 consumer migrations. B owns it; C (#117), D (#120) and
E (#121) must not migrate against it until B accepts or replaces it
on #118. If B rejects a point, the rejection and reason go on #118,
not in a fork of this document.

## 1. Canonical allocation identity (B7)

One typed identity, used in `load`, native, reuse and the model,
replacing `file:line` and ad-hoc `file:line:col` strings:

```go
type AllocationID struct {
    Package string // import path
    File    string // module-relative, normalised; no absolute paths (B20)
    Line    int
    Column  int
    Kind    string // e.g. make, new, composite literal — decided by B
}
```

Decisions B must record before implementation:

- How same-position duplicates are distinguished (generic
  instantiations, synthetic SSA instructions, multiple results,
  compiler-generated wrappers, inlining contexts). The identity
  above has no disambiguator; B either adds one or proves one is
  unnecessary for every consumer.
- Static site identity stays separate from dynamic instance identity
  and storage-generation identity. No consumer may conflate them.

## 2. Fail-closed joins

Every identity join returns exactly one of:

```text
Exact | Ambiguous | Missing | Unsupported
```

No silent first-match selection, no silent fallback to line-only
matching. Ambiguous/Missing/Unsupported blocks any
correctness-sensitive transformation or verification claim depending
on that join. Required regression cases (from #118): two allocations
on one line; multiple expressions in one statement; same filename in
different packages; generic instantiations sharing a position;
multiple transformed sites in one loop; synthetic sites; paths
differing between worktrees.

This resolves, at the shared layer: `growthPlanEligible` line-only
matching (#121 B10) and absolute paths in site IDs (#121 B20).

## 3. Shared analysis context (B6)

One analysis value per build configuration, built once and shared
by `analyse`, `reuse`, `reclaim` and `run`, replacing the 8
`flow.Build` / 6 `effects.ComputeAll` production rebuilds recorded
in `stage-1-baseline.md`. B must record before changing it: current
construction frequency, wall time and memory, cold and warm.

Cache lifetime/invalidation must key on source revision, build
tags, architecture and toolchain — stale facts must never cross
incompatible configurations.

## 4. Verification independence boundary

Sharing identity and structural facts (loaded packages, SSA, CFG,
call graph, allocation inventory) is in scope. Sharing
*conclusions* is not: the verifier retains independent derivation of
whether an ownership claim is valid. The context must distinguish:

- shared structural facts;
- inferred ownership claims;
- trusted assumptions;
- independently derived verification evidence;
- observed runtime evidence.

A central analysis object whose conclusions every verifier
automatically trusts would recreate ARCH-005/VER-007.

## 5. Responsibility boundaries

Documented, not yet enforced by package structure:

| Layer | Question |
|---|---|
| Ownership | Who can access or retain an allocation? |
| Lifetime | Which executions and accesses determine its lifetime? |
| Reclamation planning | Which strategies have sufficient evidence? |
| Storage selection | Which eligible strategy is appropriate? |
| Transformation | Can it be implemented preserving Go semantics? |
| Verification | Can an independent mechanism challenge the decision? |
| Reporting | What is established, assumed, observed, unresolved? |

#128 (F) builds its classification on the identity above; #117 (C)
consumes `SiteReport.Releases` keyed by it. Both are blocked on
B's decision, not on this draft.
