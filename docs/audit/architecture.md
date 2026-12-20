# Architecture and maintainability review (issue #92 §11)

Reviewer role: software architect. Finding prefix `ARCH-`.
Pinned revision: 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc (go1.27.5 linux/amd64).
Scope: all of `internal/`, `pkg/`, `cmd/`. Method: `go list` import graph, reading the code, grep for duplicated reasoning, and a few runs of `golife` (determinism). No implementation was changed. Existing docs and tests were not trusted. Evidence labels follow the issue's classes (Implemented, Observed, Statically established, Unknown).

## 1. Package map and dependency graph (actual implementation)

Produced with `go list -f '{{.ImportPath}}|{{join .Imports " "}}' ./internal/... ./pkg/... ./cmd/...`, filtered to in-module edges. Non-test source lines in brackets.

```mermaid
graph TD
  golife["cmd/golife [3442]"]
  subgraph frontend
    load["load [386]"] --> contract["contract [155]"]
    contract --> summary["summary [218]"]
  end
  subgraph analysis
    flow["flow [1226]"] --> load
    flow --> summary
    effects["effects [889]"] --> flow
    effects --> summary
    iterlife["iterlife [701]"] --> effects
    iterlife --> flow
    iterlife --> typedreset["typedreset [265]"]
    check["check [1137]"] --> flow
    check --> effects
    lifetime["lifetime [634]"] --> check
    lifetime --> effects
    lifetime --> iterlife
    lifetime --> flow
    lifetime --> load
    region["region [2249]"] --> effects
    region --> flow
    region --> iterlife
    slotgen["slotgen [1069]"] --> effects
    slotgen --> flow
    appendgen["appendgen [1296]"] --> effects
    appendgen --> flow
    reclaim["reclaim [529]"] --> lifetime
    reclaim --> iterlife
    reclaim --> flow
    reclaim --> typedreset
  end
  subgraph verifier
    model["model [1418]"]
    mfront["model/frontend [~1370]"] --> model
  end
  lifetime --> model
  lifetime --> mfront
  subgraph backend
    reuse["reuse [2119]"] --> reclaim
    reuse --> region
    reuse --> slotgen
    reuse --> appendgen
    nt["nativetransform [2150]"]
    ns["pkg/nativeshadow [1695]"]
  end
  subgraph evidence
    coverage["coverage [1124]"] --> lifetime
    coverage --> reclaim
    coverage --> reuse
    depclass["depclass [363]"] --> check
    depclass --> coverage
    attribution["attribution [628]"]
    provenance["provenance [971]"] --> own["pkg/ownership [302]"]
  end
  golife --> reuse
  golife --> nt
  golife --> ns
  golife --> coverage
  golife --> depclass
  golife --> lifetime
  golife --> reclaim
  golife --> region
  golife --> slotgen
  golife --> appendgen
```

Facts read off the graph:

- There are no import cycles (Go forbids them) and the DAG is shallow. Dependency direction is mostly sound: `load -> flow -> effects -> {iterlife, region, slotgen, appendgen, lifetime} -> reclaim -> reuse`.
- Three packages have **no in-module imports**: `nativetransform`, `model` and `pkg/nativeshadow`. The native verifier and the bounded verifier are therefore decoupled from analysis types (good for independence). The cost is that they are joined to the analyser only through strings (see ARCH-001).
- `coverage` (a reporting package) imports `reuse`, a transformation backend (`coverage.go` imports above). `depclass` imports `check`. Reporting depends on backends; the reverse direction would be cleaner (ARCH-009).
- `lifetime` imports both the checker (`check`) and the model checker (`model`, `model/frontend`) (`lifetime/modelcheck.go:65-96`). The analyser package therefore orchestrates its own verifiers and mutates its own report with their verdict.
- `cmd/golife` imports 17 internal packages and holds 3442 non-test lines (5299 with tests), including pipeline logic (`plan.go`, `verify.go`, `shadow.go`, `reuse.go`). It is the composition root and also contains logic (ARCH-007).

## 2. Mapping to the target architecture (§11)

| Target stage | Implementation | Observation |
|---|---|---|
| Frontend | `load` (go/packages + go/ssa) | SSA only. `reuse` and `nativetransform` re-parse source as AST (`reuse.Transform(prog.Packages, ...)` `cmd/golife/reuse.go:130-165`; `nativetransform.Transform(src []byte)`), so two program representations coexist. |
| Allocation identity | `flow.AllocSite.ID`; `reclaim.Plan.AllocationID`; position string | Identity is a string derived from position. Joins across stages use position (ARCH-001). |
| Alias and effect model | `flow` (Trace), `effects`, `region/pointsto.go`, `iterlife`, `appendgen/uses.go aliasOf`, `slotgen`, `reuse.checkUses` (AST) | At least six separate alias/escape reasoners (ARCH-004). |
| Ownership / lifetime | `lifetime`, `check`, `iterlife`, `region` | Ownership kind and lifetime result are fields of one `Plan` (`reclaim.go` Ownership, Strategy consts). Not separated as types. |
| Storage selection | `reclaim.Strategy`, `typedreset`, `reuse` | See §3. |
| Verification | `check`, `model`, `nativeshadow`+`nativetransform` | `check` shares the analyser's trace (ARCH-005). |
| Transformation | `reuse` | Reads plans (plan engine) or applies its own rules (legacy engine). |
| Execution evidence | `cmd/golife verify/shadow`, `coverage` | Present. |

## 3. Can ownership, lifetime and storage selection be told apart?

Statically established: partially.

- Positive: `reclaim` documents that a plan separates inferred, owed, believed, verified and declined (`reclaim.go:1-19`). `typedreset` isolates the type-driven reset policy and imports nothing. `reclaim.Strategy` is an explicit enum (`reclaim.go:36-48`) and `Plan.Declines` records why not.
- Gap: the Plan's lifetime verdict and its storage strategy are one value. `TypedReuse` is described as "the lifetime result is the same as for a buffer, the storage strategy is a typed variable reset" (`reclaim.go:44-47`), i.e. two decisions encoded as one enum member. A new storage strategy therefore adds an enum value and a branch in `reclaim.Build`, and the backend `reuse.planEligible` (`reuse.go:915-940`) hard-codes `plan.Strategy != reclaim.BufferReuse`.
- The lifetime proof is computed per strategy family, not once: `iterlife` (loop confinement), `region`, `slotgen`, `appendgen` each re-derive escape facts for their strategy. So "lifetime" is not one model that storage strategies consume (ARCH-004, ARCH-006).

## 4. Duplicated correctness-critical reasoning

### 4.1 Plan lookup by source position (the same join, 7 implementations)

| Where | What | Key |
|---|---|---|
| `internal/lifetime/modelcheck.go:48-57` `posKey` | model-checker verdict -> site | basename:line |
| `internal/coverage/coverage.go:564-574` `siteKey` + `keyOf` (588) | profile sample -> site | normalised function\|basename\|line |
| `internal/coverage/escape.go:149-155` `fullPosKey` | compiler diagnostic -> site | basename:line:col |
| `internal/reuse/reuse.go:965-998` `planFor`/`planWithin`/`splitPosition` | plan -> AST `make` call | full path, range containment, first match |
| `cmd/golife/plan.go:174-184` `splitPos` | plan -> native release | basename:line |
| `cmd/golife/plan.go:321-331` `splitPosFull` | same, other variant | path, line |
| `internal/nativetransform/transform.go:1886-1900` `indexPlan`/`bindPlan` | planned release -> statement | `File == opts.Filename` and `Line` |
| `pkg/nativeshadow/nativeshadow.go:165-171` `siteKey` | runtime site id | raw string |

Five different regexes/parsers; `Reclaim.ByPosition()` (`reclaim.go:229`) exists but has no non-test caller (grep). Consequences are in ARCH-001.

### 4.2 Alias / reachability scans

- `reachableFrom(start, cut)` is byte-identical in `appendgen/uses.go:169-183` and `slotgen/analyse.go:893-907`; `check.blocksReachableFrom` (`check.go:334`) and `frontend.reachableBlocks` (`frontend.go:606`) are variants. `instrIndex` is also duplicated (`appendgen/uses.go:185`, `slotgen/analyse.go:909`, `check.go:353`).
- Retention/escape of a slice argument is decided separately by: `flow.Trace` (`flow/trace.go`), `effects` (`effects.go`), `region/pointsto.go` (own points-to, 966 lines), `iterlife` (`iterlife.go`), `appendgen.aliasOf` (`uses.go:250`), `slotgen`, and the AST rules `reuse.checkUses`/`useOK` (`reuse.go:610-760`).
- Stdlib knowledge tables are duplicated: `reuse.nonRetaining` (`reuse.go:598-606`, 16 entries) vs `summary.packageSummaries` (`summary.go:91-107`, same 16 plus 6 `encoding/binary` entries); `typedreset.go:207` and `provenance/helpers.go:61` carry further name tables, and `summary.contractFuncs`/`decoderTargets` (`summary.go:121,146`) a third family.

### 4.3 Concurrency gates

"May run on another goroutine" is decided in separate places with different rules:

- `check.go:90-106` (spawn count/loop), `check.go:420-612` (`joinedBorrow`, WaitGroup shapes, matched by string `"(*sync.WaitGroup)."`, line 287 and `strings.Contains(... "sync.WaitGroup")`, lines 314,435).
- `slotgen/analyse.go:72-110`: `concurrent` = reachable from any `go`, `locked` = function calls `(*sync.Mutex).Lock`/`RWMutex` (string match, line 88).
- `region/regions.go:536-541`, `region/derive.go:47,109` (concurrent regions classified conservatively).
- `iterlife/iterlife.go:302,449`, `appendgen/uses.go:68,115` (flags `Spawned`/`SentReference` from effects).
- `typedreset/typedreset.go:207` (declines `sync`, `sync/atomic` types).
- The model frontend (`frontend.go:196,389,784`) and nativetransform (`syncAround`, `transform.go:1507`) each re-recognise `go`/chan/WaitGroup syntax.

There is no single "concurrency fact" object that every consumer queries. A fix to one gate (for example how an unknown `go` callee is treated: `slotgen` sets `concurrentUnknown`, line 94) does not propagate.

### 4.4 Recomputation instead of sharing

`flow.Build` is called from 9 places and `effects.ComputeAll` from 6 (grep: appendgen/analyse.go:19-20, coverage.go:203-204, lifetime.go:212-213, reclaim.go:253-254, region/regions.go:19-20, slotgen/analyse.go:18-19, cmd depreport/summaries). There is no shared analysis context. `golife reuse -engine=plan` runs `lifetime.Analyse` (and thus the model checker) twice: through `reclaim.Build` (`reuse.go:130` -> `reclaim.go:253`) and directly (`cmd/golife/reuse.go:169`). Each pass builds its own graph, so passes can in principle disagree about the same program (ARCH-006).

## 5. Trusted computing base

```mermaid
graph LR
  subgraph untrusted_input["Input (untrusted)"]
    SRC["Go source / deps"]
  end
  subgraph trusted_platform["Trusted platform"]
    TC["Go toolchain, go/packages, go/types, go/ssa (x/tools v0.54.0)"]
    GCrt["Go runtime + GC"]
  end
  subgraph trusted_tables["Trusted tables (assertions, not inferred)"]
    SUM["summary: packageSummaries, contractFuncs, decoderTargets"]
    CON["contract: builtin set, -contracts file"]
    HLP["provenance.Helpers (version-ranged)"]
    NR["reuse.nonRetaining"]
  end
  subgraph decision["Decision path (must be correct)"]
    LOAD["load/flow/effects"]
    ENG["lifetime+check, iterlife, region, slotgen, appendgen, typedreset"]
    PLAN["reclaim.Plan"]
    BE["reuse (rewrite)"]
  end
  subgraph evidence["Evidence (can only veto or observe)"]
    MC["model + frontend (bounded)"]
    NAT["nativetransform + nativeshadow (observed)"]
  end
  SRC --> TC --> LOAD --> ENG --> PLAN --> BE
  SUM --> ENG
  CON --> ENG
  NR --> BE
  PLAN -. position strings .-> NAT
  ENG -. file basename:line .-> MC
  MC -. downgrade only on violation .-> ENG
  NAT -. report only .-> PLAN
  BE --> GCrt
```

What must be trusted for a transformed program to be correct (Statically established from code):

1. go/ssa and go/types correctness; `load` fingerprint pinning (`load` package).
2. Every analyser in the decision path (ENG) and its shared substrate `flow`/`effects`. `check` is not independent of that substrate (ARCH-005).
3. The tables in SUM/CON/HLP/NR. `summary` labels evidence classes (`summary.go:6-15`: `trusted_contract` is conditional, never unconditional), which is a strength; but `packageSummaries` is not tied to a Go version, whereas `provenance.Helpers` is (`From`/`To`).
4. The AST backend: `reuse` re-parses source and re-derives structural facts (shape, length type, zero-init); plan-to-AST binding is by position (ARCH-001).
5. The Go runtime/GC behaving as the backend assumes; nothing here checks it.
6. Verifiers are evidence only. The model checker can downgrade a candidate on a violation but an `unsupported` or incomplete result leaves the candidate in place (`modelcheck.go:157-175`), and it requires exactly one root package (`modelcheck.go:73`). Native results "never discharge a static obligation" (`reclaim.go:17-19`).

## 6. Resource limits and termination

| Limit | Location | On exhaustion | Class |
|---|---|---|---|
| Provenance walk, 20000 values | `flow/trace.go:155,175-178` | adds blocker `analysis_limit_exceeded`; listed as retained/unknown in `effects.go:146`, `reclaim.go:394`, `coverage.go:449` | fails closed |
| `effects.traceParam`, 8 rounds | `effects/effects.go:353` | loop ends, last trace used; no blocker, no flag | silent (ARCH-008) |
| `appendgen` value fixpoint, 64 rounds | `appendgen/analyse.go:297-321` | loop ends, `f.finish(rep)` runs on unconverged state | silent (ARCH-008) |
| type depth > 6 | `region/pointsto.go:256` (tracked -> true), `:474` (compat -> true), `reuse.go:806` (reject) | conservative result | fails closed |
| Model: steps 2000, goroutines 4 | `model/model.go:194-204`, `machine.go:272`, `machine_ops.go:152` | `trunc` -> `Complete=false` -> site annotated `model_unsupported` (`modelcheck.go:171-175`) | fails closed for annotation; verifier is advisory anyway |
| Model: MaxChannelDepth 1, MaxAlloc 64 | `model/model.go:197-204` | never checked | reported, not enforced (ARCH-002) |
| Shadow run steps | `model/shadow.go:100` | recorded as Gap, `Sound=false` (`shadow.go:183`) | fails closed |
| Fixpoints without cap | `frontend.go:412`, `nativetransform/transform.go:1432,1798` | monotone loops over finite sets | terminate by monotonicity (Statically established, not proven) |
| Cross-package state | summaries cached per package (`effects/cache.go`, `contract` id digest) | cache key includes tool version and table digest (`contract.go:106`) | cache invalidation looks deliberate; not exercised here (Unknown) |

Whole-program growth: `flow.Build` and `effects.ComputeAll` are rebuilt per pass and no pass has a memory budget; `m.trace` in the model appends a string per step and is never truncated on backtrack (`machine.go:366-370`). Unknown at scale; no measurement made.

## 7. Coupling

- Analyser -> verifier: `lifetime` calls `check` (shared trace) and `model` and rewrites its own report (`modelcheck.go:157-175`).
- Analyser -> backend: `reuse` consumes `reclaim.Set` and also `region.Report`, `appendgen`/`slotgen` reports. `reuse.Options` carries one field per strategy (`Plans`, `Regions`, `Appends`, `Slots`, `Typed`, `Growth`, `TypedSeed`, `StackAllocated`; `reuse.go:56-110`); strategies are coupled through shared `analyzer` state (`a.trusted`, `a.memo`, `a.skip`) and `ga := *a` struct copy (`growth.go:73`).
- Backend -> native verifier: `cmd/golife/plan.go` flattens plans into `PlannedRelease{File, Line, Function}` for `nativetransform`; the only shared identity is basename+line.
- Test-only seams for fault injection live in production types: `TypedSeed` and `PlanMutate`, `Unconditional` (`reuse.go:108-112`, `transform.go:41-46,89`). They are clearly labelled "VERIFICATION ONLY" but ship in the same binary.

## 8. Extensibility (answers to §11 questions)

| Question | Answer | Evidence |
|---|---|---|
| New storage strategy without touching ownership semantics? | Partly. Add an enum value and a lifetime pass; but `reclaim.Build` and `reuse.Options`/`planEligible` must be edited, and each strategy brings its own alias scan. | `reclaim.go:36-48`, `reuse.go:915-940` |
| New verifier challenging plans independently? | Yes for position-joinable verifiers: a verifier needs only `Plan` JSON (`Set` is serialisable, `reclaim.go:218-227`). Both existing ones already work from strings. Join precision is the limit (ARCH-001). | `nativetransform` has no in-module imports |
| Replace the frontend? | No cheaply. `flow`, `effects`, `check`, `region` use `go/ssa` types directly; `check` signatures take `*ssa.*`. Backends use go/ast and go/packages. | `check.go:58`, `reuse.go:25` |
| Cross-package analysis without unbounded state? | Summaries are per-function and cacheable (`effects/cache.go`); the model checker requires one package (`modelcheck.go:73`); no limits on graph size. | ARCH-008 |
| Every transformation can explain why it is safe? | Mostly: `Plan.Assumptions`, `Declines`, `Evidence` kinds, `Site.Engine`/`Reason`. The legacy engine explains with a single string. Witness text is not deterministic (ARCH-003). | `reclaim.go`, `summary.go:6-15` |
| Unsupported states explicit? | Partly. Positive: `StaticSatisfied/Conditional/...`, `EvidenceUnknown`, `VerificationModelUnsupported`, `unknown_properties`. Negative: lifetime eligibility inside `reuse` is `string` where `""` means eligible (`escapes`, `planEligible`, `callArgOK` return reason strings); a missed return path is "safe". | `reuse.go:610-620,915` |
| Legacy and experimental separated? | Partly. `Site.Engine` tags plan vs legacy and `-engine=compare` diffs them (`cmd/golife/reuse.go:55`), but legacy remains compiled, defaults to the plan engine, and still duplicates alias logic. `bench/results/v3/*/gen-legacy` are compiled packages inside `./...`. | `go list ./...` |
| Benchmark assumptions leaking into rules? | Not observed in this review: `bench/` is imported by nothing in `internal/` (graph). Heuristic knobs such as `DefaultMaxRetain` (`reuse.go:35`) and `-trust-decoders` target decode loops; their justification was not assessed here. | graph |

Other review areas from §11 quickly:

- Global mutable state: none found. Package-level vars are read-only tables (`grep` of package-level `var ... = map|[]`, all are constants-in-practice). Positive.
- Circular dependencies: none (Go). Conceptual cycle: `lifetime` -> `model` while `model/frontend` re-derives allocation sites from source that `lifetime` also derives.
- Unstable allocation identifiers: IDs are position-derived; SSA temp names inside witnesses vary run to run (ARCH-003).
- Error handling: analysis entry points return reports, not errors; many failure modes are encoded as strings in `Gaps`/`Reasons`. Not exhaustively reviewed.
- CLI discoverability: 14 subcommands (`cmd/golife/main.go:41-70`); `reuse` has 17+ flags with cross-flag constraints enforced by hand (`reuse.go:85-103`).
- Large units: `nativetransform/transform.go` 2150 lines (one `transformer` type, ~100 methods); `check.go` 1137; `frontend.go` 1370; `reuse.go` 1027; `region/pointsto.go` 966.
- Test maintainability: tests are a large share of some packages (`wc -l`: `reuse` 4161 lines total vs 2119 non-test). Not further assessed.

## 9. Findings

Severity per §15. No P0/P1 confirmed in this section.

### Confirmed

#### ARCH-002 Model-checker bounds are reported but not enforced
Severity: P2. Review area: resource limits. Status: Confirmed (static, command below).
Affected: `internal/model/model.go:187-204`, `machine.go:251-260,366`.
Reproduce: see `docs/audit/testdata/ARCH-002/README.md`. Observed: `MaxChannelDepth` and `MaxAlloc` appear only as defaults and in `bounds()`; nothing enforces them. `MaxSteps` is documented "per schedule" but `m.steps` is cumulative over the whole exploration.
Impact: the `Bounds` block in reports (and `bounded model checker sound and complete within bounds`, `modelcheck.go:167`) overstates what was bounded; the 2000-step global budget makes completeness unlikely for non-trivial programs (precision, not unsoundness: truncation fails closed).
Recommendation: enforce or delete the two fields; fix the comment; report steps as cumulative. Also state in README that the checker is advisory.

#### ARCH-003 Analysis output is not deterministic
Severity: P3. Review area: reproducibility. Status: Confirmed.
Reproduce: `docs/audit/testdata/ARCH-003/README.md`. Observed at the pinned revision: three runs of `golife analyse -format=json ./cmd/golife` gave three different sha256; 886 differing lines between two runs, all `path`/`detail`/`escape_path` witness strings (the non-witness diff filter printed only witness path elements). `golife reclaim -format=json ./internal/...` likewise differs. `regions`, `appends`, `slots` on one package were stable over 3 runs.
Cause: `TraceFrom` seeds its queue by ranging a Go map (`flow/trace.go:164-169`; the code comment says "first path found wins"). Decisions were identical in the diffs observed; only explanations vary.
Impact: JSON is advertised as stable and fingerprinted ("reproducible", README usage); diffs of reports are noisy; flaky golden tests are possible.
Recommendation: sort start values by `Value.Name()`/position before enqueueing.

#### ARCH-005 The "independent" checker consumes the proposer's trace and graph
Severity: P2. Review area: verification architecture / TCB. Status: Confirmed (signature and code).
Evidence: package doc says the checker "deliberately re-derives its evidence ... rather than trusting the trace" (`check.go` header), but `Check(g *flow.Graph, site, tr *flow.Trace, sums effects.Summaries)` (`check.go:58`) takes the analyser's graph, trace and effect summaries, and conditions read `tr.Blockers`, `tr.Spawns`, `tr.Returns`, `tr.Values` (`check.go:73-106`, `127-135`). A bug in `flow.step` or `effects` that omits a use is invisible to `check`. Only `model` and `nativeshadow` are structurally independent (no in-module imports).
Impact: "static checker + analyser agree" is weaker evidence than the docs imply; the TCB includes `flow` and `effects` for both.
Recommendation (P2): reword the package doc to "re-validates release placement and shapes over the same SSA and trace"; track true independence through mutation testing (§10) rather than refactoring.

#### ARCH-006 No shared analysis context; passes recompute and may disagree
Severity: P2. Status: Confirmed (call sites, section 4.4).
Evidence: 9 `flow.Build` and 6 `effects.ComputeAll` call sites; `lifetime.Analyse`, which includes the model checker, runs twice in `golife reuse` (`cmd/golife/reuse.go:130` via `reclaim.go:253`, and `:169`).
Impact: cost grows with every strategy; each strategy's escape facts can diverge for the same allocation, and nothing compares them (no cross-pass assertion). Not measured.
Recommendation (P2): introduce a `Program analysis` value (graph + summaries + concurrency facts) built once and passed in; keep strategy passes as consumers.

#### ARCH-010 README drift
Severity: P3. Status: Confirmed.
README "Layout" table (`README.md` Layout section) lists 11 packages; the module has 22 internal/pkg packages (`go list ./internal/... ./pkg/...`), missing `reclaim`, `region`, `reuse`, `slotgen`, `appendgen`, `iterlife`, `typedreset`, `nativetransform`, `nativeshadow`, `provenance`, `depclass`, `contract`, `summary`. `README.md:70` says "analysis-only: nothing here transforms or frees memory", yet `golife reuse` emits rewritten Go source. (Whether performance results exist is outside this review.)
Recommendation: regenerate the layout table; state that `reuse` is a source-to-source backend.

#### ARCH-011 Duplicated helper code and tables
Severity: P3. Status: Confirmed (section 4.2). `reachableFrom` and `instrIndex` duplicated; `reuse.nonRetaining` duplicates `summary.packageSummaries` and lacks its 6 `binary` entries, so legacy and plan engines can accept different callees. Recommendation: one `cfgutil` and one table, with the legacy engine reading `summary.Package`.

### Hypothesis (not reproduced)

#### ARCH-001 Position-keyed joins can bind to the wrong allocation
Severity: P1 if the backend or native verifier can mis-bind a plan; otherwise P2. Status: Hypothesis.
Evidence of the design risk: section 4.1 table. `nativetransform` binds on `File == opts.Filename` and `Line` only (`transform.go:1886-1900`) with `Filename` set to `filepath.Base(name)` (`cmd/golife/shadow.go:170`, `verify.go:296`); `plan.go:174-183` returns `filepath.Base`. `posKey` in `modelcheck.go:48` uses basename:line. `planWithin` returns the first plan in the call range (`reuse.go:975-985`) with no uniqueness check.
Failure scenarios: (a) two packages each with `main.go`/`util.go`: same basename and line; (b) two allocations on one line, e.g. `a, b := make([]byte, n), make([]byte, m)`, share a line key (`bindPlan` attaches every planned release for that line to the defined variable); (c) nested allocations inside a `make` argument in one range.
Effect if it occurs: a verifier's verdict (or a native release) attaches to a different allocation than the plan's; the `model_checked`/`observed_clean` status of the wrong site is reported. For `reuse`, a wrong plan could authorise a rewrite of another allocation, but `planWithin` compares full path and range, so (a) is excluded there; (b)/(c) remain.
To confirm: a two-package fixture with equal basenames and a one-line double `make`, run `golife verify`/`golife run -shadow` and check which site receives the verdict; for `reuse`, a nested `make` in the argument of `make`.
Recommendation (P1 if confirmed): one `AllocKey{Pkg path, file path, line, col}` type in `load`, one parser, and uniqueness assertions at each join (fail closed on ambiguity; `nativetransform` already counts `Ambiguous`, `planGap`).

#### ARCH-008 Two fixpoints stop silently at their cap
Severity: P2 (P1 if a reachable program yields an under-approximation that reaches a plan). Status: Hypothesis.
Evidence: `appendgen/analyse.go:297` `for iter := 0; iter < 64` then `f.finish(rep)` with no marker; `effects/effects.go:353` `for iter := 0; iter < 8` keeps the last trace silently. Contrast `flow/trace.go:175` which adds a blocker. Chains whose information must flow backwards through more than 64 loop-carried slice values (for example a rotation of 70 slice variables in a loop) could leave `state` unconverged. For `effects`, a call-result alias chain deeper than 8 calls (`f1(f2(...f9(x)))` each returning its parameter) would leave later results out of the traced set, so a retained alias might be missed.
To confirm: generate those programs, run `golife appends`/`summaries`, compare the decision against a depth-3 variant. Recommendation: on cap, mark the function's results unknown (as `trace.go` does) and add a limits section to the report.

#### ARCH-004 Alias reasoning is implemented by at least six engines with no cross-check
Severity: P2. Status: Hypothesis (design). Evidence: section 4.2. Not shown to disagree. To confirm: differential run of `-engine=compare` over the corpus and over generated programs (§9) listing cases where legacy accepts and plan declines (that direction is the soundness-relevant one). Recommendation: do not unify now (§18); first measure disagreement and delete the legacy engine if the plan engine strictly dominates.

#### ARCH-007 Pipeline logic lives in `cmd/golife`
Severity: P3. Status: Hypothesis (maintainability). `cmd/golife` is 3442 non-test lines and builds plans (`plan.go`: `buildReleasePlan`, `buildReclaimReleasePlan`, `iterationReleaseLine` re-parses source at line 340), wires stack-allocation filtering with a closure (`reuse.go:139-154`), and merges verdicts. These are not reachable from library users and are only covered via CLI tests. Recommendation: move plan-to-native lowering next to `nativetransform` behind a typed API.

#### ARCH-009 Reporting depends on backends
Severity: P3. `coverage` imports `reuse` and `reclaim`; `depclass` imports `check`. Hypothesis: harder to reuse `coverage` with a different backend. Low priority.

## 10. Positive controls (declined correctly or well structured)

| Item | Evidence |
|---|---|
| Provenance walk limit fails closed | `flow/trace.go:175-178`, `reclaim.go:394` |
| Model truncation/unsupported never yields `model_checked` | `modelcheck.go:157-175`, `machine.go:246` |
| Depth caps in `region` and `reuse` resolve conservatively | `pointsto.go:256,474`, `reuse.go:806` |
| Trusted contracts carry their own evidence class and are conditional | `summary.go:6-15`, `reclaim.go:208-216`, `reuse.go:58-70` |
| Unsupported goroutine callee marks concurrency unknown | `slotgen/analyse.go:92-95` |
| No mutable package-level state | grep of package-level vars |
| Native verifier/model have no analyser imports | import graph |

## 11. Prioritised recommendations

1. (P1 if confirmed, small) Resolve ARCH-001 first: build the two reproducers; then introduce a single typed allocation key and ambiguity-fail-closed joins. Small, local change, high value because every verifier and backend joins on it.
2. (P2, small) ARCH-008: make both caps explicit unknowns; confirm with the two generated programs.
3. (P2, small) ARCH-002 and ARCH-005: correct the reported bounds and the checker's independence claim; both are documentation or two-line code changes and stop overstating assurance.
4. (P2, medium) ARCH-006: single analysis context; also reduces the repeated model-checker run. Prerequisite for any new strategy.
5. (P2, measure first) ARCH-004: run `-engine=compare` and the differential generator to quantify disagreement before deciding whether to delete the legacy engine. Per §18, no rewrite of the analysis engines is recommended without that evidence.
6. (P3) ARCH-003 sort seeds; ARCH-010 and ARCH-011 documentation and de-duplication; ARCH-007/009 as opportunistic cleanups.

Not recommended: re-architecting around a new IR, replacing the frontend, or merging the alias engines. The evidence collected shows duplication but no confirmed disagreement or unsoundness caused by it.

## 12. Limits of this review

Unknown: behaviour at scale (no large-corpus run), cache invalidation correctness (`effects/cache.go` not exercised), whether any duplicated reasoner disagrees, error handling beyond samples. Findings marked Hypothesis state what would confirm them.
