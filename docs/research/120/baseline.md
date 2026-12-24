# Issue #120 Stage 1: independent adversarial baseline

> **Status after this baseline.** The findings below describe `cca3159`. The P0
> retention defects, and the further miscompiles found while fixing them (the
> same value passed twice to a helper; `&c.slots` published under `-slots`), are
> fixed in the change that adds this note. An independent adversarial pass of
> about 150 programs found no stock/rewritten difference afterwards; that is not
> a proof. F120-4 (P2, two releases on one path) was closed later, by #171.
>
> **`decision.md` §6 consequence.** More than two P0s were confirmed within three
> months, which meets the pre-registered **Refactor** trigger. The trigger is
> recorded here for the #129 decision; fixing the defects does not clear it.

Discovery only. No implementation code changed.

> **Two P0 root causes are confirmed, and they are not confined to `-slots`.** An alias chain past the `effects.traceParam` round cap (F120-1) and a pointer used only as a map key (F120-2) silently change program output under `golife reuse` with no flags, `-typed`, `-regions` and `-slots`, and under `alloy build -optimise`. Under [decision.md §6](../../audit/decision.md), a new P0 in the restricted subset freezes the affected flag until it is fixed and independently verified.
>
> The first version of this report said both were confined to `-slots`. An independent verification pass disproved that.

> **Status on the fix branch.** Sections 1 to 8 describe the pinned baseline. F120-1, F120-2, F120-3, F120-5 and F120-7 are fixed afterwards and their tests are no longer skipped. F120-4 is closed by #171: such a plan is declined as `release_not_unique_on_path`. F120-6 is unchanged (conservative).
>
> Three further defects of the same kinds were found and fixed: a value passed in two argument positions was followed through the first only (`dup_arg`, a default-flag miscompile); the address of a slot array stored elsewhere was not an escape (`slot_fieldaddr`, a `-slots` miscompile); and two `region` round caps stopped silently.

## 1. Pinned baseline

| Item | Value |
|---|---|
| Commit | `cca3159` (`reuse: name goto-built loops as unsupported ... (#164)`) |
| Toolchain | go1.27.5 linux/amd64 (`go.mod` toolchain, stock) |
| Host | shared, loaded machine; `internal/lifetime` tests take about 165 s |

## 2. Transformation flags

`golife reuse` (contracts: [decision.md §4](../../audit/decision.md)):

| Flag | Status |
|---|---|
| default (plan engine, byte-buffer reuse) | supported; **unsafe, see F120-1 and F120-2** |
| `-typed` (`-typed-escape`, default true) | supported; RT-001 retention; **unsafe, see F120-1 and F120-2** |
| `-growth` | supported; `var buf []byte` grown only by `append` |
| `-slots` | supported, one shape; **unsafe, see F120-1 and F120-2** |
| `-regions` | supported; pointer-free cohorts; **unsafe, see F120-1 and F120-2** (the failing rewrite is byte-buffer reuse) |
| `-trust-io-contract`, `-trust-decoders` | restricted (unchecked assumption) |
| `-typed-escape=false`, `-typed-seed` | verification only |
| `-max-retain`, `-tags`, `-dir`, `-out`, `-format` | configuration |

The legacy engine and `-engine` no longer exist. `cmd/alloy` (`analyse`, `diff`, `build -optimise`, `test -optimise`) drives the same passes.

## 3. Mutation corpus (23 of 32 killed)

Catalogue: `docs/audit/scripts/mutants.py` (34 mutants; M14 and M28 did not compile, so are invalid). Results at `8025452`: [mutation-testing.md](../../audit/mutation-testing.md). The nine survivors were re-applied to a scratch worktree at `cca3159`. "Probe" means a hand-written program whose `golife` verdict was compared with and without the mutant.

| Mutant | Change | Classification | Evidence |
|---|---|---|---|
| M02 | drop `deferred_use` | **missing test coverage** (since closed) | Now killed by `TestDeferredUseBlocksCandidate`. |
| M07 | drop `dynamic_call` | **missing test coverage** (safety-critical) | Still survives. Probe: a buffer passed to an interface method that stores it becomes `candidate`. `stepCall` returns after this blocker, so nothing else guards invoke calls. |
| M11 | allow repeated spawn | **semantically equivalent** at decision level (not proven for all programs) | Still survives. Probe (child spawns twice): only the reason line disappears; `no_parent_alias_after_spawn` and `terminal_release_point` still decline. |
| M12 | allow spawn in loop | **missing test coverage** (safety-critical) | Still survives. Probe (child spawns `g(b)` in a loop): `unknown` becomes `candidate`, released in the first goroutine that reads it while the other may still read. This condition is the only guard. |
| M13 | `no_deferred_or_panic_use` never fails | **semantically equivalent** | `deferred_use` and `panic_escape` are blockers, and `effectiveBlockers` removes only `channel_reference_transfer`, so `no_blockers` always fails too. |
| M16 | `not_in_loop` always true | **semantically equivalent** at decision level (not proven for all programs) | Probe (loop allocation read after the loop): only the reason line disappears. |
| M17 | every block dominates every block | **missing test coverage** | Still survives. Probe: the `exit` release on the non-reading branch disappears. `isAfter` only becomes more conservative. No unsafe release found; a release obligation is silently lost. |
| M21 | callee retention not propagated | **missing test coverage** (safety-critical) | Still survives. Probe: `keep` calls `inner`, which stores globally; `golife slots` changes from BLOCKED to ELIGIBLE, the F120-1 miscompile. |
| M29 | native `Tracker.Load` records nothing | **missing test coverage** (since closed) | Now killed by `TestChanBufferedReceivePairsWithOneSender`. The mutated method is also **unreachable** from `golife`: the instrumenter emits only `LoadValue` and `StoreValue`. |

No survivor is itself a genuine defect or needs a missing verification capability. Not mutated (unchanged from the audit): join analysis, native generation identity, frontend `Unsupported` handling, allocation-plan identity, loop-carried aliases, region sizing, typed pointer clearing beyond M32, growth capacity beyond M33, external contracts, cross-function release placement.

The survival run used each mutant's stage-1 packages only, not `go test ./...`.

## 4. Differential generator coverage

`internal/audit/difftest`:

- `Generate` profiles `simple`, `ambiguous`, `concurrent` and `quiet-*`: `[]byte` reads, writes, aliases, subslices, reslices, `append`, `copy`, branches, loops, helpers, defer, recover, struct/map/closure/interface/global escapes, WaitGroup and channel hand-offs, select.
- `GenerateLoop` and `GenerateTyped`: per-iteration buffers or `*Node` records with retention statements.

Never generated: slot replacement, growth-buffer shapes, region cohorts, generics, method values, interfaces with methods, reflect, multi-package programs, map keys holding addresses, deep call chains. So neither P0 was reachable by the generator. The audit's 1500 fresh seeds per profile requirement is **not met**.

## 5. Known defects before this stage

| ID | State |
|---|---|
| RT-001 (P2) | open; `TestKnownDefectRT001TypedSliceRetention` |
| CC-011 | deferred (#117) |
| B10 | `reuse` build-failure and line-join residuals (#121) |
| VER-006, TR-007 | trusted-contract assumptions |
| [closeout dispositions](../../audit/closeout/README.md) | contained |

## 6. Supported and declined shapes

Source of truth: [LIMITATIONS.md](../../../LIMITATIONS.md) and [decision.md §4](../../audit/decision.md).

- Supported: loop-local `make([]byte, n)` that stays in the iteration; loop-local pointer-containing records and slices (`-typed`); `var buf []byte` grown by `append` (`-growth`); `d := make; copy(d, v); X[i] = d` into a fixed array of slots (`-slots`); pointer-free cohorts (`-regions`).
- Declined: `goto`, re-entry not disproved, escapes, closures, `go`/`defer` uses, unmodelled calls, cgo, named byte types, loop-local types, shadowed predeclared identifiers, overlapping passes, reflect or `unsafe` reaching a slot container.

## 7. Hypotheses

Fixtures: `testdata/research120/`. Tests: `internal/audit/research120/`. Tests of confirmed defects assert correct behaviour. They were skipped until the defect was fixed, and none is skipped now.

| Hypothesis | Verdict | Findings |
|---|---|---|
| OWN-003 | **confirmed** (plan level) | F120-4 |
| OWN-004 | **confirmed** | F120-2 (P0), F120-3 |
| CF-005 | **confirmed** as silent precision loss; unsafe under-approximation not found | F120-6 |
| ARCH-004 | **confirmed**: engines disagree in the unsafe direction | F120-7 |
| ARCH-008 | **confirmed**, both caps | F120-1 (P0), F120-5 |

### F120-1 (P0): retention through eight call-result aliases is missed, and reuse miscompiles

- Reproducer: `arch008_effects`. `keep` does `r1 := id(p)` ... `r8 := id(r7); sink = r8`, and receives a slot's old value.
- Expected: output `aaaa`; the store is not eligible.
- Actual: the summary of `keep` is `Known`, "not retained". `golife slots` says ELIGIBLE, and the rewritten program prints `bbbb`. `compiled: ok`, no warning.
- Cause: `effects.traceParam` stops after 8 rounds (`internal/effects/effects.go`). The alias added in the last round is never traced, and no blocker or flag records it.
- Test: `TestARCH008SlotReusePreservesRetainedValue`, `TestARCH008EffectsAliasChainRetention`.
- The same summaries feed `iterlife`, `appendgen`, `region` and `depclass`. 
- Outside `-slots` (output checked against stock):

| Fixture | Command | Stock | Rewritten |
|---|---|---|---|
| `default_chain` | `golife reuse`, `alloy build -optimise` | `a` | `c` |
| `typed_chain` | `golife reuse -typed` | `1` | `0` |
| `cohort_chain` | `golife reuse -regions` | `a` | `c` |

- `growth_chain` is declined: `-growth` has its own AST check for the callee.

### F120-2 (P0): a pointer map key is not a retention, and reuse miscompiles

- Reproducer: `own004_slot`. A callee does `seen[&b[0]] = true` with a slot's old value.
- Expected: output `a`.
- Actual: the callee summary is "not retained"; `golife reuse -slots` and `alloy build -optimise -slots` transform; the program prints `b`.
- Cause: the `ssa.MapUpdate` case of `flow.step` blocks only `ins.Value == v`, never `ins.Key == v`. No deep call chain is needed.
- Test: `TestOWN004SlotReusePreservesMapKeyTarget`.
- Outside `-slots`:

| Fixture | Command | Stock | Rewritten |
|---|---|---|---|
| `default_key` | `golife reuse`, `alloy build -optimise` | `abc 3` | wrong contents |
| `typed_key_callee` | `golife reuse -typed` | `3` | `1` |
| `typed_key_field` | `golife reuse -typed` | `3` | `1` |
| `cohort_key` | `golife reuse -regions` | `3` | `1` |

- A key stored **inline** in the loop is declined (`unmodelled_use`), as is the `own004_typed` shape with `-typed-escape=false` (`TestOWN004TypedReuseDeclinesMapKey`). The hole is a key stored by a **callee**, because only the callee summary is consulted. `growth_key` is declined by the `-growth` AST check.

### F120-3 (P2): the analyser proposes a release for an address held as a map key

`own004_release`: `consume` stores `&b[0]` as a key and the parent dereferences it later. `golife analyse` says `candidate` with a release inside `consume`. Native shadow reports no violation, because the later dereference is not instrumented. No backend consumes release points. Test: `TestOWN004NoReleaseCandidateForMapKey`.

### F120-4 (P2): two releases on one path

`own003`: a terminal reads on one branch and both branches join at one `return`. The plan has a `load_scalar` release in the branch **and** an `exit` release at the shared return. Expected: one release per path. Native shadow logs a single release and reports nothing, so it does not check this plan as written. No backend consumes release points. Test: `TestOWN003OneReleasePerPath`.

### F120-5 (P1): the `appendgen` 64-round cap

`arch008_appendgen`: 70 slice variables rotate in a loop. Expected: the append may replace storage (and may act on the borrowed parameter). Actual: `append_in_place`, although the run exceeds capacity 8. The 3-variable control is `append_may_replace_storage` and `storage_not_exclusive`. No marker reports non-convergence (`internal/appendgen/analyse.go`). No rewrite was reached: `-growth` separately forbids aliasing the buffer. Test: `TestARCH008AppendgenRotation`.

### F120-6 (P3): `ComputeAll` 12-round cap (CF-005)

`cf005`: a harmless 20-deep chain ends as `callee_unknown`, the same text as a real unknown, with no mention of the limit. A retaining 20-deep chain stays `retain`. Safety argument: summaries start unknown and a `Known` summary is built only from `Known` callees, so stopping early leaves conservative results. `TestCF005RoundLimitStaysConservative` passes and pins this. The argument does not cover `traceParam` (F120-1).

### F120-7 (ARCH-004): the alias engines disagree

On `arch008_effects` and `own004_slot` the lifetime analyser (deep `flow` trace) reports `store_escape` for the stored buffer while `slotgen` (effects summaries) reports it eligible; `golife reuse` even prints the analyser's `store_escape` beside `TRANSFORMED`. Test: `TestARCH004LifetimeAndSlotEnginesAgree`. Severity is carried by F120-1 and F120-2. Fixing those two root causes would not by itself add the missing cross-check.

The non-`-slots` cases are pinned by `TestReusePreservesRetainedStorage` and `TestAlloyBuildOptimisePreservesRetainedStorage`.

## 8. Not done in this stage

Generator extensions, fresh-seed evaluation, new mutation areas, interaction testing, scheduled CI, and the #118 identity-mapping challenge remain open under #120.
