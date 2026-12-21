# Issue #118 — baseline measurement and accepted interfaces

Status: accepted for implementation. This replaces the draft in
`research/phase-two/interface-proposal.md` (PR #130, unmerged) where
they differ; the draft's open questions are answered in §3.
Baseline pin: `f607c42` (closeout #127), go1.27.5 linux/amd64,
Intel Core i5-8600. Measurements are reproducible with
`go test -count=1 -run TestAnalysisBaselineCosts -v ./internal/flow/`
and the `Benchmark*Demo` benchmarks in
`internal/flow/analysis_baseline_test.go`.

## 1. Baseline measurement (before any change)

`flow.Build` + `effects.ComputeAll` is cheap at demo scale; the cost
of duplicated analysis is the model checker inside `lifetime.Analyse`
and the re-derivation of per-site traces. The reuse plan-mode
sequence therefore costs about twice one `lifetime.Analyse`, not
twice the structural build.

Load itself takes 390–497 ms (3 runs, timed around `load.Load`);
the table below times only the analysis passes, starting the timer
after loading. "Fresh load" means a newly loaded `*load.Program`;
"warm" reuses one load. Fresh and warm are indistinguishable,
which confirms the passes hold no cross-load state.

| Measurement | Fresh load (3 runs) | Warm, same load (3 runs) |
|---|---|---|
| `flow.Build` | 0 ms (0.17 ms/op benchmark) | 0 ms |
| `flow.Build` + `effects.ComputeAll` | 1–2 ms (0.87 ms/op benchmark) | 1 ms |
| `lifetime.Analyse` | 398–425 ms (444 ms/op benchmark) | 312–414 ms |
| `reclaim.Build` | 364–366 ms | 369–402 ms |
| Reuse sequence, all strategies forced on (`reclaim.Build` + `lifetime.Analyse` + `region` + `appendgen` + `slotgen`) | 706–839 ms | 707–789 ms |

The reuse sequence is an upper bound: the CLI runs the strategy
analyses only when their flags are set, so a default `reuse`
invocation does the two `lifetime.Analyse` passes but not the
strategy passes. CLI wall time on this machine is dominated by
loading and `go run` compilation: `golife analyse ./cmd/demo`
≈ 1.6 s and `golife reuse ./cmd/demo` ≈ 1.7 s (separate `time`
observation, not the harness). The in-process duplication that
matters is one extra `lifetime.Analyse` (≈ 400 ms) per reuse
invocation, plus one extra `flow.Build` per strategy analysis.

Memory was not measured as a peak: `go test` does not report a
stable per-call peak for these passes, and no memory budget exists
in the audited design (`docs/audit/architecture.md` §6). The shared
context (PR 2) caches the allocation-site inventory, which is the
one structure rebuilt on every `AllocSites()` call; it does not
change peak memory materially. Fresh-load/warm analysis cost after
the change is re-measured with the same harness and recorded in the
context PR.

Production call sites at the pin (verified by grep):

| Call | Sites |
|---|---|
| `flow.Build` | 8 — `cmd/golife/{depreport,summaries}.go`, `internal/{lifetime,coverage,reclaim,region,appendgen,slotgen}` |
| `effects.ComputeAll` | 6 — `cmd/golife/{depreport,summaries}.go`, `internal/{lifetime,region,appendgen,slotgen}` |

`golife reuse` additionally ran `lifetime.Analyse` twice (once inside
`reclaim.Build`, once for the verdict map) and `golife run -shadow
-plan=regions` ran `reclaim.Build` twice. Both are fixed by sharing
one context and one lifetime report.

## 2. Identity inventory at the pin

| Layer | Identity in use | Defect |
|---|---|---|
| `flow.AllocSite` | `fn#allocN@file:line:col` string, `Position` string | String only; no typed form to join on |
| `lifetime.modelcheck` | basename:line (`posKey`) | Drops column and package; two allocations on one line collide |
| `model/frontend` | `basename:line` (`posOf`) | Same, at the source of the model join |
| `nativetransform` | `file:line` (`positionString`); plan binding by line + column check | Tracker site id is `file:line`; column check is local to `bindPlan` |
| `cmd/golife/plan.go` | basename:line, plus `splitPosFull` path:line | Three parsers for one string shape |
| `internal/reuse` | full `file:line:col` (`posKey`, `splitPosition`) | Correct precision, but re-parses strings |
| `internal/reuse/growth.go` | `file` and `line` only (`growthPlanEligible` discards the column) | Two growth append sites on one line are indistinguishable |
| `internal/reuse/slots.go` | `file` and `line` only for slot stores | Same line-only join |
| `internal/coverage` | function\|basename\|line; `file:line:col` for escape diagnostics | Mixed precision |

## 3. Canonical identity (accepted)

`internal/allocid` (stdlib-only, so no layer gains an import cycle):

```go
type ID struct {
    Package  string // import path
    File     string // FileSet file, slash-normalised
    Line     int
    Column   int    // 0 = unknown (legacy file:line strings)
    Kind     string // SSA kind, or source spelling; "" = unknown
    Function string // SSA function String(), when known
    Ordinal  int    // 1-based allocation index within Function
}
```

Decisions answering the draft proposal:

- **Same-position duplicates** are distinguished by `Function` +
  `Ordinal` when the SSA layer knows them. `flow.AllocSite.Key`
  carries them. AST consumers, which cannot know them, join by
  `PositionKey` (package, file, line, column, kind) and fail closed
  when more than one candidate matches.
- **Generic instantiations** share a source position but have
  different `Function` strings (`p.F[int]` vs `p.F[string]`), so a
  disambiguated join separates them and an undisambiguated join is
  Ambiguous. Existing `planEligible` semantics (every plan at a
  position must authorise) are preserved and re-expressed through
  the typed join.
- **Synthetic SSA instructions** have `Line == 0` and no file;
  `Synthetic()` IDs never join (`Lookup` returns `Unsupported`).
- **Inlining, wrappers, multiple results**: no inlining is modelled
  by `go/ssa` here, and compiler wrappers are not allocation sites.
  The ordinal is per SSA function, so a wrapper that is itself a
  function gets its own ordinals. If a future layer inlines, it
  must carry the originating function's identity in `Function`;
  until then an inlined allocation is the same static site.
- **Generated files**: the file is the FileSet path as loaded;
  `RelativeTo` normalises absolute paths against a worktree root
  for publication. Package path, not file name alone, separates
  same-named files in different packages.
- **Implicit allocations**: SSA `alloc` instructions generated for
  interface boxing / variadic arguments are sites with the
  generating instruction's position (often the enclosing call).
  They join by position like any site; ambiguity fails closed.

Distinct concepts, kept as distinct types in `allocid`:
`ID` (static site), `DynamicInstance` (one runtime allocation of a
site), `Generation` (storage generation replaced by append/growth).
No consumer may substitute one for another.

`allocid.Lookup` returns exactly one of `exact`, `ambiguous`,
`missing`, `unsupported`. Only `exact` may authorise a
correctness-sensitive transformation or verification claim. There
is no line-only fallback: a want with unknown column matches every
allocation on the line, so two allocations on one line are
Ambiguous for a line-only want.

## 4. Shared analysis context (accepted)

`internal/analysis` (PR 2): one immutable-after-construction
`Context` per loaded program holding the `flow.Graph`, the
`effects.Summaries`, the cached allocation-site inventory, and the
program fingerprint. Consumers that need more than the structural
facts (lifetime reports, plans) take the context plus their own
derived report; the verifier's conclusions are never stored in the
context.

- Cache lifetime is the process: a context is built from one
  `*load.Program` and is valid only for that load. Invalidation is
  by construction — a new load (new source revision, build tags,
  architecture or toolchain) produces a new fingerprint and a new
  context. No on-disk structural cache is introduced; the existing
  `effects` summary disk cache keeps its own source-digest keys.
- Sharing is structural only: loaded packages, SSA, CFG, call
  graph, allocation inventory, function effects. Ownership and
  lifetime verdicts, trusted assumptions and verification evidence
  stay with their producers. `lifetime.AnalyseWith` still runs the
  independent model checker; sharing the graph does not make the
  model checker's verdict the analyser's.

## 5. Responsibility boundaries

| Layer | Question | Owner |
|---|---|---|
| Ownership | Who can access or retain an allocation? | `check`, `flow` trace |
| Lifetime | Which executions and accesses determine its lifetime? | `iterlife`, `lifetime` |
| Reclamation planning | Which strategies have sufficient evidence? | `reclaim` |
| Storage selection | Which eligible strategy is appropriate? | `reclaim.Strategy`, `reuse` eligibility |
| Transformation | Can it be implemented preserving Go semantics? | `reuse`, `nativetransform` |
| Verification | Can an independent mechanism challenge it? | `model`, `nativeshadow` |
| Reporting | What is established, assumed, observed, unresolved? | `cmd/golife`, `coverage` |

The context crosses only the structural rows. A plan remains the
only object that joins ownership, lifetime and storage selection,
and its `Verification` field stays separate from its static
verdict.

## 6. Migration order

1. This PR: identity package + `flow.AllocSite.Key` + this record.
   No consumer behaviour changes.
2. Shared context: `internal/analysis`, `*With` entry points, CLI
   reuse/run paths share one context and one lifetime report.
3. Identity joins: model, native, reuse (growth, slots, plan
   binding), `cmd/golife/plan.go` onto `allocid`; `positionString`
   emits `file:line:col`; regression tests for two allocations on
   one line at each join.
4. Legacy engine comparison on the corpus, then removal or a
   recorded reason to keep it, including `coverage -transform`.

Each PR is independently reviewable and merged only on green CI
with a different-agent verification note in its PR description.

## 7. Post-context measurement

After the shared context landed (`internal/analysis`, `*With`
entry points, `reclaim.BuildFrom`), the same harness on the same
machine measured the reuse work both ways:

| Sequence (all strategies on) | Fresh load | Warm |
|---|---|---|
| Unshared: `reclaim.Build` + `lifetime.Analyse` + `region` + `appendgen` + `slotgen` | 706–839 ms | 707–789 ms (re-measured 732–751 ms) |
| Shared: one `analysis.Build`, one `lifetime.AnalyseWith`, `reclaim.BuildFrom` + `*With` strategies | 368–410 ms | 360–389 ms |

The shared form runs the model checker once instead of twice and
the structural passes once instead of five times. Decisions are
unchanged: `internal/analysis` tests compare `AnalyseWith` and
`BuildFrom` against the plain entry points site by site and plan
by plan on `cmd/demo`.

## 8. Legacy engine comparison and removal (Gate 4)

Before Gate 4, `golife reuse -engine=compare` ran the plan and legacy
transformers over one shared load and reported gained/lost sites.
Measured with `-engine=compare -growth -typed-escape=false`
(built `golife`, 99 fixtures: `internal/reuse/testdata/{audit,closeout}`
plus top-level `testdata/{growth_loop,reuse_loop_buffer,slot_reuse,
typed_reuse,appendgen,slotgen,region_cohort,iterlife,loop_alloc,
append_escape,cached_singleton,long_lived_cache}`):

| Outcome | Count |
|---|---|
| Sites where both engines agree | 135 |
| Gained (plan transforms, legacy declines) | 3 |
| Lost (legacy transforms, plan declines) | 0 |

The three gained sites are all in `testdata/iterlife`: two reslices
the legacy rules reject as "reslice is stored or escapes" and one
assignment legacy rejects as "assigned to another variable", all of
which the plan tracks as aliases of one allocation. No site is lost
to the plan engine. `coverage -transform` already used the plan
engine (RPT-011 fix), so no coverage change was needed.

Decision: the legacy engine is removed. `reuse.Transform` now
requires `Plans` (and `Appends` for growth); without them sites
decline as "no reclamation plans supplied" / "no append analysis
supplied". `escapes()` is deleted; `checkUses` remains as the
growth backend's structural use check. The `-engine` flag and
`compareEngines` are gone from `cmd/golife`. The audit regression
suite (`TestAuditFixturesKeepBehaviour`) runs its former `legacy`
cases in plan mode; four rejection-reason expectations changed
wording (`goroutine_argument`, `deferred_use`, `alias_stored`) while
the sites stay declined, and the output-equality comparison still
guards every fixture.
