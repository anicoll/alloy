# Stage 1 baseline — measured at `f607c427a630d11f4e428c153ce13b1da89bdce5`

Recorded 2026-12-21T08:27:17Z, go1.27.5 linux/amd64, in the
`research/phase-two` worktree at the baseline commit. This is the
pre-refactor reference for #118 (B) and the pre-change reference for
#120 (D). It records what was measured here; it does not reproduce
the full audit (see `docs/audit/`) or the closeout
(`docs/audit/closeout/`).

## Verification of the baseline

```text
go vet ./internal/flow/... ./internal/effects/... ./internal/lifetime/... \
  ./internal/reclaim/... ./internal/coverage/... ./internal/model/...   # clean

go test -count=1 -timeout 5m \
  ./internal/flow/... ./internal/effects/... ./internal/lifetime/... \
  ./internal/model/... ./internal/audit/difftest/...
# ok flow (11.2s), effects (8.2s), lifetime (68.3s),
#   model (0.02s), model/frontend (10.4s), audit/difftest (30.3s)
```

The full `go test -timeout 20m ./...` result at the audited revision
`9d1bf2e` is recorded in `docs/audit/decision.md` §10 (all packages
pass; 27 of 27 CI runs on `main` from `8025452` to `9d1bf2e` passed).
That full run was not re-executed for this record; the packages above
are the ones Stage 1–2 touches first.

## Analysis duplication (Agent B / #118)

Production (non-test) call sites, counted with `grep -rn` at the pin:

| Call | Production sites |
|---|---|
| `flow.Build` | 8 — `cmd/golife/{depreport,summaries}.go`, `internal/{lifetime,coverage,reclaim,region,appendgen,slotgen}` |
| `effects.ComputeAll` | 6 — `cmd/golife/{depreport,summaries}.go`, `internal/{lifetime,region,appendgen,slotgen}` |

This matches the #118 inventory (9 and 6 counting the `load` comment
reference / tests differently) in substance: analysis is rebuilt per
consumer, and the model checker runs twice in `golife reuse`
(#118). No timing measurement is recorded here — #118 requires
cold/warm cost measurement *before* changing the construction, and
that is B's Stage 1 deliverable, not this record.

## Allocation identity (Agent B / #118)

- Tracker/model joins are keyed by string position, not a typed key:
  `internal/lifetime/modelcheck.go:119` ("Sites matched to a modelled
  allocation (by file:line)"), `internal/nativetransform/transform.go:1293`
  (`positionString` returns `"file:line"`).
- Some layers already use `file:line:col` (`internal/coverage`,
  `internal/reuse`), so identity is not merely coarse — it is
  *inconsistent* across layers.
- Confirmed line-only matching: `internal/reuse/growth.go`
  `growthPlanEligible` compares `file` and `line` and discards the
  column (`file, line, _, ok := splitPosition(...)`). Two growth
  append sites on one line are indistinguishable there. This is the
  B10 finding in #121, to be fixed at the shared representation
  layer in #118, not patched locally.

## Verification coverage (Agent C / #117)

From `docs/audit/decision.md` §1 and §5 (not re-measured here):

- 8 of 1,041 candidate sites (0.8%) were `model_checked` at baseline;
  1,033 were `model_unsupported` (DIFF-002 / CC-011).
- `model_checked` certifies a scope-end release only, not the
  analyser's proposed release point (VER-001, contained).
- Native validates no cross-function plans: `cmd/demo`
  `plan_validated 0`, `plan_ambiguous 10` (VER-005 / B4).
- Mutation testing killed 23 of 32 mutants; join analysis, native
  generation identity and frontend `Unsupported` handling were not
  mutated (see `docs/audit/mutation-testing.md`).

## Performance evidence (Agent A / #119)

- No public workload meets the 10% CPU criterion; the holdout v1 is
  contaminated (BASE-001, PERF-003) and stock-vs-overlay carries
  ~10% build-layout noise (PERF-008). See
  `docs/audit/decision.md` §3 and `bench/HOLDOUT.md`.
- Holdout v2 does **not** exist at this pin. Freezing it is Agent
  A's Stage 1 deliverable and must precede any further reuse/typed
  rule change. Nothing in this record ran Alloy eligibility or the
  transformer against prospective holdout workloads.

## Open Stage 1 deliverables

| Agent | Deliverable | Status |
|---|---|---|
| A (#119) | Frozen holdout v2 manifest + pre-registered statistics | Open |
| B (#118) | Architectural baseline measurement + accepted shared interfaces | Open — draft proposal in `interface-proposal.md` |
| D (#120) | Independent adversarial baseline (flags, mutation corpus, known defects) | Open |
| E (#121) | Defect reproductions without optimisation changes | Open |
| F (#128) | Reclamation classification / measurement specification | Open |
| G (#129) | Independent validation protocol | Open |

Until A's manifest and B's interfaces are committed, Stages 2–4
consumer migrations are gated. Stage 1 items that are independent
of both (D's baseline, E's reproductions, F's specification, G's
protocol) may proceed in parallel in their own worktrees.
