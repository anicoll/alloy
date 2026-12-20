# Issue #92 audit: section 8, verification architecture

Reviewer: verification specialist (area prefix `VER-`). Companion reports:
[`differential-testing.md`](differential-testing.md) (section 9, `DIFF-`) and
[`mutation-testing.md`](mutation-testing.md) (section 10, `MUT-`).

## 1. Scope and method

- Pinned revision: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc` (origin/main, 2026-12-20). Toolchain go1.27.5 linux/amd64.
- Question asked: do the verification layers provide independent evidence, and can an incorrect reclamation decision pass all of them?
- Method: read the analyser, checker, model frontend, model checker, native instrumentation and the differential command; then try to
  break each layer with a hand-written program, a generated corpus (section 9) and mutation (section 10). No production source was
  modified. Reproducers live under `docs/audit/testdata/<ID>/`; every "Confirmed" result below was produced at the pinned revision.
- Evidence classes follow the issue: Implemented, Tested, Observed, Bounded verified, Conditionally established, Statically
  established, Formally proven, Unsupported, Unknown. No claim in this report is "Formally proven": nothing in the repository is.

## 2. Component map and what each layer actually checks

```text
 source ──go/packages──▶ internal/load (SSA, types, build fingerprint)
                          │
        ┌─────────────────┼───────────────────────────────────────────────┐
        ▼                 ▼                                               │
  internal/flow     internal/effects ◀── internal/contract / summary      │
  (Trace: values,   (per-function param                (trusted tables,   │
   accesses,         summaries, fixpoint)               user contracts)   │
   blockers,spawns)        │                                              │
        └────────┬─────────┘                                              │
                 ▼                                                        │
          internal/check.Check(g, site, tr, sums)   "independent proof"   │
                 ▼                                                        │
          internal/lifetime.Analyse ──▶ SiteReport{decision, releases}    │
                 │       │                                                │
                 │       └──▶ applyModelCheck ──▶ internal/model/frontend ◀┘ (own packages.Load of the
                 │                │                 (SSA → model IR)        root package source)
                 │                ▼
                 │          internal/model  Verify (bounded DFS) + ShadowRun (one schedule)
                 ▼
        internal/reclaim / region / appendgen / slotgen ──▶ internal/reuse (the only code that rewrites programs)
                                                              │
   cmd/golife verify -differential:  model.ShadowRun  vs  nativetransform (AST rewrite) + pkg/nativeshadow (runtime)
```

| Layer | Package | Input it trusts | What it independently re-derives | Cite |
|---|---|---|---|---|
| Allocation discovery, SSA, call graph | `internal/load`, `go/ssa` | the Go toolchain | nothing; shared by every static layer | `internal/load` |
| Alias / provenance | `internal/flow` | SSA def-use only (no points-to) | n/a, this is the primary inference | `internal/flow/trace.go` |
| Function effects | `internal/effects` | `flow` LocalMode traces, `contract`/`summary` tables | n/a | `internal/effects/effects.go:255-330` |
| Proof check | `internal/check` | **the same `flow.Trace`** (`tr.Accesses`, `tr.Blockers`, `tr.Spawns`, `tr.Returns`, `tr.Captures`) | parent-alias rescan of SSA uses (`parentAliasOK`), join analysis | `internal/check/check.go:58-165, 675-735, 958-1090` |
| Model checker | `internal/model` + `frontend` | the **source text** of the single root package, re-loaded | whole model; but the release plan it checks is its own (section 3, VER-001) | `internal/lifetime/modelcheck.go:94-96`, `frontend.go:561-571` |
| Native shadow | `nativetransform` + `pkg/nativeshadow` | the analyser's release plan (same-function only) and the AST | access events are recorded syntactically, not from predicted access lists | `internal/nativetransform/transform.go:1895-1905` |
| Differential | `cmd/golife/verify.go` | model ShadowRun events vs native events | comparison only | `cmd/golife/verify.go:473-620` |
| Real rewriter | `internal/reuse` (+ `reclaim`, `region`, ...) | `reclaim` plans, which come from `lifetime` + `iterlife` | compiler escape output (`-gcflags=-m`, typed reuse only) is the one external oracle | `cmd/golife/reuse.go:160-185` |

## 3. Correlated failure modes (issue 8.1)

Shared evidence, strongest correlation first.

1. **Trace to check (not independent).** `check.Check` is documented as re-deriving evidence "from the SSA graph rather than trusting the
   trace" (`check.go:6-8`), but `no_blockers`, `unique_spawn_transfer`, `single_result_transfer`, `no_deferred_or_panic_use`, the
   channel proof and every release point are computed from `tr.Blockers`, `tr.Spawns`, `tr.Returns`, `tr.Accesses`
   (`check.go:66-73, 80-99, 112-120, 1002`). An access, escape or alias that `flow` misses is missed by `check` too. Only
   `parentAliasOK` and `doneAfterAllAccesses` re-scan SSA, and `parentAliasOK` still ranges over `tr.Values` (`check.go:710`).
   There are no tests in `internal/check` (`[no test files]`); the package is exercised only through `internal/lifetime` tests.
   Mutation evidence: see MUT results in `mutation-testing.md`.
2. **Analyser plan to model check (not the same plan).** The model checker never receives the analyser's release points. The
   frontend invents its own "release at end of enclosing function scope" proposal (`frontend.go:561-571`); `applyModelCheck`
   matches the result back to analyser sites by `basename:line` (`modelcheck.go:136`). `model_checked` therefore means "a scope-end
   release of an allocation that happens to sit on this line is safe", not "the analyser's release is safe". See VER-001.
3. **Model to differential (shared weakness).** `verify -differential` compares `model.ShadowRun` (scope-end plan, deterministic
   lowest-id schedule) with native (analyser plan). A native violation is downgraded to "explained" whenever the model declared any
   gap (`verify.go:547-549, 557-560, 597-604`), which for realistic programs is always (any call to `fmt` is "unmodelled").
   Measured on 1050 generated programs: 8 of 1041 candidate sites (0.8%) were `model_checked`, 1033 `model_unsupported`
   (every program that calls `fmt` is unsupported); see DIFF-002 in `differential-testing.md`.
4. **Native to analyser (partly independent, narrow).** Native records accesses by rewriting the AST and never consults the plan for
   access instrumentation (`transform.go` header: "Access instrumentation never consults it"). That is independent evidence. But the
   plan is validated only when the release is in the allocating function (`transform.go:1902`); the hard target (allocation in one
   function, release in a goroutine's function) is excluded (VER-005).
5. **Compiler as oracle.** Only typed reuse consults the Go compiler's own escape result (`golife reuse -typed-escape`,
   `reuse.go:160-185`). Nothing else uses an external oracle. The audit's poison oracle (section 9) is such an oracle.

## 4. Model translation audit (issue 8.2)

| Property | Result | Evidence |
|---|---|---|
| Unsupported operations are explicit | Positive control: any unlisted SSA instruction, builtin, dynamic call, unmodelled callee, loop or `defer` goes to `Program.Unsupported` and every site becomes `model_unsupported` | `frontend.go:882-884, 1045-1112, 546, 559` |
| Control-flow alternatives | Acyclic branches are translated (`OpBranch`); loops decline; `ShadowRun` follows only the true successor and says so (`shadow.go:49-58`) | `frontend.go:540-546`, `shadow.go` |
| Allocation identity | by SSA `Alloc`/`MakeSlice` within one function; matched to analyser sites by file:line only | `modelcheck.go:104-130` |
| Ownership transitions / release | **replaced**, not preserved: scope-end releases are synthesised | VER-001 |
| Synchronization | WaitGroup and channels by identity propagation; unresolved identities fail closed | `frontend.go:395-430` |
| Silently ignored instructions | `Jump, BinOp, IndexAddr, FieldAddr, DebugRef, If` are no-ops; the access is modelled at the following `UnOp`/`Store`. No silent drop was found | `frontend.go:879` |
| Exceptional exits | `defer`red calls are "not executed" and mark the program unsupported | `frontend.go:559, 691` |
| Incomplete translation reported | Yes, `Unsupported` is propagated to `ModelCheckReport.Unsupported` | `modelcheck.go:104-110` |

## 5. Bounded verification audit (issue 8.3)

| Property | Result |
|---|---|
| Bounds reported | `model_check.bounds` carries goroutines, channel depth, steps, allocs, steps taken, schedules (`model.go:211-219`) |
| Exhaustion distinguishable from success | Yes for steps and goroutines: `Complete=false` => site `model_unsupported` ("did not establish soundness within bounds"), `modelcheck.go:171-173`. Positive control: 6 spawns of one buffer give `complete=false` |
| `MaxSteps` semantics | documented as "execution steps per schedule" (`model.go:189`) but `m.steps` is incremented per transition and never restored on backtracking (`machine.go:366`, snapshot/restore covers `world` only), so it bounds total explored transitions; conservative (more truncation), not unsound |
| State equivalence / hashing | **defect**: the state hash includes only each goroutine's top frame (`machine_ops.go:414-431`); caller frames, return targets and channel buffer contents (only `len`) are omitted. Reachable states are pruned. VER-002 |
| Deadlock / outstanding obligations | `checkTermination` runs after exploration and at every all-terminated state (`machine.go:240, 279, 491`) |
| Counterexample construction | replayable `Trace` per `Violation` (`model.go:221-228`) |

## 6. Native instrumentation audit (issue 8.4)

| Property | Result |
|---|---|
| Records accesses independently of predicted lists | Yes (syntactic AST rewrite). Coverage is "approximate, syntactic" and reported (`verify.go` text output) |
| Instruments the exact proposed plans | Only same-function plans. Cross-function releases are excluded and replaced by scope-exit releases. VER-005 |
| Source-level allocation identities | by `file:line` and dynamic id; same-line allocations share a position key |
| Dynamic generations | Tracked (`generation` in events); exercised by append/slot plans (out of scope here) |
| Unsupported constructs reported | Yes: "native shadow gap: ..." lines (positive control: `go f(x)` on named function, computed arguments) |
| Execution failure vs lifetime violation | Distinct codes (`use_after_free`, `unknown_access`, `outstanding_release`, ...); target crash is separate (`targetExecution`) |
| Detects deliberately incorrect plans | Yes for same-function plans: `-plan-mutate=before` produced `use_after_free` for each of the 9 sequential shapes where the analyser proposed a same-function plan (direct, alias, callee, pointer-to-element, copy builtin, copy source, subslice, struct method; 2 more were declined by the analyser); mutants M27/M29 in `mutation-testing.md` |

## 7. Trust boundaries (issue 8.5)

Fact status for a representative decision (goroutine transfer candidate, strategy `deterministic_reclamation_candidate`).

| Fact | Status | Where |
|---|---|---|
| allocation site and identity | Inferred (SSA), shared by all static layers | `load`, `flow` |
| aliases of the storage | Inferred (def-use walk, no points-to); re-used by `check`; cross-checked only by `parentAliasOK` rescan and native observation | `flow/trace.go`, `check.go:675` |
| callee does not retain | Inferred from analysed bodies; **Assumed** from `-contracts` / `builtin` tables (`[trusted_contract]` tag in the path); never checked | `trace.go:675-690`, `contract.go` |
| no goroutine outlives the release | Inferred (join analysis); model explores schedules only for programs with zero unsupported constructs | `check.go:420-615` |
| release point is after every access | Inferred from `tr.Accesses` of the **terminal function only** (DIFF-001) | `check.go:958-1090` |
| panic-path cleanup | Unknown: listed in `pending_checks`, never checked anywhere | `lifetime.go:51` |
| lowered pointer liveness | Unknown: `pending_checks`, never checked | `lifetime.go:51` |
| `-trust-io-contract`, `-trust-decoders` | Assumed, per-site `assumption` field; no layer can challenge it (VER-006) | `reuse.go` |
| observed accesses in one execution | Observed (native), only for executed paths | `pkg/nativeshadow` |

```text
 Go toolchain (SSA, types) ──trusts──▶ flow ──trusts──▶ effects ──trusts──▶ check ──▶ lifetime decision
        ▲                                  ▲                 ▲
        │                                  └── contracts ────┘   (assumed)
        └─ model frontend (own load, scope-end plan) ── ModelChecked label on the decision
        └─ native AST rewrite (observes; validates same-function plans only) ── differential (explains away on any model gap)
```

## 8. Findings

### 8.1 Confirmed

#### VER-001: `model_checked` is awarded to a decision the model never evaluated (and which is unsafe)

- Severity: P1. Review area: verification architecture. Status: Confirmed. Evidence class: Implemented.
- Claim: `verification: model_checked` ("bounded model checker sound and complete within bounds for modelled allocation") does not
  validate the analyser's release point. The model checks a scope-end release it synthesises (`frontend.go:561-571`) and the label is
  attached by line match (`modelcheck.go:136-177`).
- Reproducer: `docs/audit/testdata/VER-001/` (program without `fmt` so the model has no unsupported construct). The same shape arose
  organically in the generated corpus: `docs/audit/testdata/VER-001/organic-quiet-ambiguous-9025/` (seed, original and minimised program;
  1 of the 8 `model_checked` candidate sites in the corpus is unsafe).
  `golife analyse -dir <dir> .` prints `verification model_checked: bounded model checker sound and complete within bounds`,
  `decision candidate`, `release after *t2 = 3:byte (write_through) ... main.go:9:3`, `model_check sound=true complete=true violations=0`.
  The very next statement (`read(b)`) reads the buffer after that release point: DIFF-001. `golife verify -differential` then reports
  two native `use_after_free` events and "DIFFERENTIAL VERIFICATION FAILED"; model violation classes are `[]`.
- Impact: the strongest label in the report is attached to an unsafe plan; only the opt-in native layer, run separately, contradicts it.
- Recommendation: make the model consume the analyser's release points (translate `SiteReport.Releases` into `OpRelease` at the
  corresponding instruction) or rename the label ("scope-end release model-checked").

#### VER-002: model checker state hash drops caller frames; `Complete=true` after pruning reachable states

- Severity: P2 (masked in this instance by `ShadowRun`). Status: Confirmed. Evidence class: Bounded verified (incorrectly).
- `hash()` hashes each goroutine's top frame only (`machine_ops.go:414-431`); channel buffers by length only (`:433-435`).
- Reproducer: `docs/audit/testdata/VER-002/{once,twice,different}`. The three programs differ only in the second call:
  `touch(b)` once, `touch(b)` twice, `touch(b); touch2(b)`. Observed `model_check` lines:
  once `sound=false complete=true violations=5`, **twice `sound=true complete=true violations=0`**,
  different callee `sound=false complete=true violations=5`. The goroutine that outlives `main` is identical in all three.
- Why the site status is still right here: `applyModelCheck` consults the deterministic `ShadowRun` first (`modelcheck.go:139-141`) and
  that run reports `release_with_aliases`. The summary field `model_check.sound/complete` is nevertheless wrong, and any violation
  that only the exhaustive explorer can find (schedule dependent) is lost behind the same pruning.
- Recommendation: hash the whole stack (function, PC, environment, result target) and channel buffer identities; add a regression test
  where the same callee is invoked from two sites.

#### VER-003: `verify -differential -format=json` exits 0 when verification fails

- Severity: P2. Status: Confirmed.
- `verify.go:141-149` returns 0 after encoding JSON, before the failure branch returns 1 (`verify.go:255`). On the DIFF-001 program:
  text mode exit 1; JSON mode `exit=0` with `"ok": false`. Any CI gate that reads the exit status while consuming JSON passes a failed
  verification. Reproduce: `docs/audit/testdata/VER-003/README.md`.

#### VER-005: native plan validation excludes the cross-function plans that define the hard target, and the differential mislabels the fallback as the analyser's plan

- Severity: P2. Status: Confirmed.
- `transform.go:1902` excludes any plan whose release function differs from the allocating function; those allocations fall back to
  scope-exit releases. On the flagship `cmd/demo`, `golife run -shadow=native -plan=analyser -format=json cmd/demo` gives
  `plan_validated: 0`, `plan_ambiguous: 10`, `complete: false`, 11 violations; `golife verify -differential cmd/demo` exits 1 with
  "DIFFERENTIAL VERIFICATION FAILED" and seven discrepancies, six of them labelled
  `[release_precedes_access] ... a proposed release precedes a native access` (for example `released at main.go:38`, the end of
  `launch`, while `consume` reads at `main.go:41`). Line 38 is the scope-exit fallback, not a release the analyser proposed.
- The audit poison oracle disagrees with that verdict: poisoning the backing store at all six same-function and cross-function
  release points the analyser proposes for `cmd/demo` leaves the output unchanged (`TestCheckFile`, `cmd/demo/main.go`: `poisoned=6`,
  `MISMATCH=false`). So on the headline example the native layer produces a false alarm and zero validation of the real plan.
- Recommendation: place the release in the callee for cross-function plans (the instrumentation already knows the function), and do
  not attribute scope-exit fallback violations to the analyser's plan (`verify.go:577-594` classifies by allocation site alone).

#### VER-006: opt-in assumptions (`-trust-io-contract`, `-contracts`) are unchallengeable by any layer

- Severity: P2 (labelled as assumptions; the label is accurate). Status: Confirmed.
- `-trust-io-contract` rewrites a loop whose `io.Reader` implementation retains the buffer; rewritten output differs from stock
  (`docs/audit/testdata/VER-006/io/`: stock prints `bbbb cccc dddd`, rewritten prints three empty lines). Without the flag the site is
  rejected ("conditional on assumption io_no_retain, which is not accepted"), which is the correct fail-closed behaviour.
- A wrong user contract (`bytes.NewBuffer` claimed non-retaining, `docs/audit/testdata/VER-006/contract/`) yields a `candidate`
  whose release precedes a read through the retained buffer. The path is tagged `[trusted_contract]`, `verify -differential` exits 0
  with "~ no violations observed within instrumented coverage; 1 unsupported construct(s) unverified". Poisoning the release point
  makes the program panic (`sum != 7`), so the decision is unsafe and no layer can see it.
- Positive controls: custom `UnmarshalJSON` retaining its receiver is rejected even with `-trust-decoders`
  (`custom_decoder`), and a concrete `Read` method that retains is rejected even with `-trust-io-contract` (`callee_retains`).
- Recommendation: when an assumption is in force, require a runtime guard in native mode (poison/zero the released store) so the
  assumption is tested on every instrumented run.

#### VER-007: the static checker is not an independent layer, and guards for the same hazard are untested individually

- Severity: P2. Review area: verification architecture. Status: Confirmed. Evidence class: Observed (mutation) plus code reading.
- `internal/check.Check` consumes the same `flow.Trace` the analyser built (`check.go` reads `tr.Accesses`, `tr.Blockers`), so an error in
  trace construction is invisible to it, and `internal/check` has no tests of its own. Mutation M02 (drop the `deferred_use` blocker) leaves
  every test green and yields an unsafe release on `docs/audit/testdata/MUT-corpus/defer_fn/` (poison: `3` vs `238`); the second guard
  (`no_deferred_or_panic_use`, M13) also survives removal. Details: MUT-001 in `mutation-testing.md`. The model checker, the other candidate
  independent layer, did not change on any survivor (VER-001).
- Recommendation: negative regression tests per blocker kind; treat `check` as a re-derivation from the same facts, not as a second opinion.

### 8.2 Related findings reported elsewhere

- **DIFF-001 (P0)**, a synchronous callee's reads are not counted as accesses when placing the release: this is the unsafe decision
  that passes the checker, the model checker (VER-001) and is caught only by native. Details and 150+ generated instances in
  `differential-testing.md`.
- **MUT-xxx**, survivors of mutation testing, in `mutation-testing.md`.

### 8.3 Hypotheses

| ID | Hypothesis | What would confirm it |
|---|---|---|
| VER-H1 | `applyModelCheck` matches by `basename:line` only, so two allocations on one line, or a site in a function the model skipped, can be labelled `model_checked` through another allocation on that line (`modelcheck.go:136`) | a program with two `make` on one line, one modelled and one escaping into an unmodelled path |
| VER-H2 | `ShadowRun` always prefers the lowest-numbered goroutine, so violations that need the spawned goroutine to run first are found only by `Verify`, which VER-002 can prune | a schedule-dependent violation in a program that calls one helper twice |

## 9. Positive controls (correctly fails closed)

| Behaviour | Where |
|---|---|
| Unsupported SSA/builtin/dynamic call makes every site `model_unsupported` | `frontend.go:1045-1112` |
| >4 goroutines: `complete=false`, site `model_unsupported` | observed with 6 spawns |
| Native excludes cross-function plans and says so | `transform.go:1902` |
| Native reports untracked/ambiguous constructs as "coverage gap", run result `complete=false` | `wgjoin` program: "Analysis incomplete" |
| `-trust-decoders` refuses types with their own decoding methods | `reuse` on `testdata`-style program |
| `-trust-io-contract` off by default; rejects with named assumption | `reuse` output |

## 10. Trusted computing base for the supported optimisation pipeline

For an analyser decision to be correct, all of the following must hold (and nothing validates the starred items independently):

1. `go/packages`, `go/types`, `go/ssa` (`*`), and the claim that SSA def-use is a sound alias over-approximation for the supported subset (`*`: no points-to, no unsafe/reflect model).
2. `internal/flow` access, blocker and spawn extraction (`*`: reused by `check`, by effects, and by `reclaim`).
3. Callee summaries and trusted tables (`*` for contracts).
4. `check.releasePoints`/`terminalFuncs` ordering logic (`*`: DIFF-001 shows the place it is wrong).
5. For `reuse`: the plan to rewrite mapping and its zeroing/capacity logic (checked only by the differential tests in `cmd/golife`).
6. Native layer: the AST rewrite (approximate, syntactic) and one executed path.
7. The model checker only to the extent it is given the analyser's plan (it is not, VER-001).

Highest priority independent validation, by correctness impact: (a) feed analyser release points into the model (VER-001),
(b) run a destructive poison oracle in native mode for every planned release including cross-function ones (VER-005),
(c) a corpus-level differential gate in CI built on `internal/audit/difftest` (section 9).
