# golife v1 — what is modelled, what is declined, and why

`golife` is a fail-closed feasibility analyser. Every allocation site in
scope gets exactly one of three decisions:

- **`candidate`** — a release point is proposed and every checker
  condition passes on the modelled subset. A candidate is *not* a
  checked proof: `pending_checks` (`panic_cleanup`,
  `lowered_pointer_liveness`) always remain in v1 (see §4).
- **`region_candidate`** — a loop allocation site whose cohort has a
  bounded, closed lifetime through a single root, but whose
  per-iteration/region release is not proved. No release point is
  emitted.
- **`unknown`** — at least one condition or blocker failed; the report
  names the first reason and a witness (escape) path.

Every site also reports the four §3 properties independently
(`lifetime_safety`, `ownership_closure`, `bounded_retention`,
`reclamation_progress`, each `proven` or `unknown` relative to the
modelled subset). A region candidate proves safe retention and
ownership closure while bounded retention and reclamation progress
remain unknown; it never emits a release point. Sites retained by a
package-level variable or collection identify that
`retention_root` and set `process_lifetime_root`.

"Declined" below means the shape is deliberately reported `unknown`
(or `region_candidate`) with a concrete reason. Anything not listed as
modelled should be assumed unknown. Fixture names refer to `testdata/`
(or `cmd/demo` patterns) where the behaviour is pinned by a test.

## 1. Concurrency patterns (design §04)

| Pattern | Status | Evidence / reason |
|---|---|---|
| `go f(args)` direct transfer, scalar output | Modelled | `target_transfer`, demo canonical |
| `go` with closure capturing the value | Modelled (sole-use closure) | `closure_spawn`, demo |
| Parent read after `go` | Unknown | `parent_read` (`no_parent_alias_after_spawn`) |
| Parent read of base slice after spawning subslice closure | Unknown | `subslice_closure` (generalised alias scan over every tracked value in the parent) |
| Spawn + return of same instance | Unknown (ownership fork) | `spawn_return_fork` |
| Fan-out (same value spawned twice) | Unknown | `unique_spawn_transfer` |
| Grandchild chain (child spawns grandchild, no join) | Modelled as chain | terminal follows each unique spawn; see `waitgroup_grandchild` for the joined contrast |
| `WaitGroup` joined borrowing (Add → spawn → Done-after-accesses → Wait → parent read) | Modelled | `waitgroup_joined`, demo |
| Early `Done` (before the read) | Unknown | `waitgroup_early_done` |
| `Done` without `Add` | Unknown | `waitgroup_no_add` (join evidence requires the Add) |
| Grandchild under a join (child spawns, then Done) | Unknown | `waitgroup_grandchild` (Wait does not join the grandchild) |
| Deferred `Done` | Modelled | deferred calls run at return, after body accesses; treated as after-access |
| Reused `WaitGroup` across generations | Declined (unknown) | Two `Add` calls on one group value cannot be matched to a single generation; the v1 checker does not track per-generation evidence, so a false join would be unsound and it declines (`waitgroup_reuse`). |
| Mutually exclusive `Done` instructions | Declined (unknown) | Two `Done` calls on different branches, each with its own reachable aftermath; the join proof must check every `Done`, not just the first clean-looking one (`waitgroup_mutex_dones`). |
| Variable or zero `Add` delta | Declined (unknown) | The `Add` delta is a variable (or `0`), not a constant `1`; the checker cannot reason about the counter's value across the join (`waitgroup_variable_delta`). |
| `WaitGroup` accessed through an alias | Declined (unknown) | A `Done` is signalled on a `WaitGroup` value other than the one joined at the spawn (a helper's parameter aliasing the group); the checker cannot prove the alias denotes the same group (`waitgroup_alias`). |
| Deferred access after deferred `Done` | Declined (unknown) | The child defers the read itself, so the access runs on the deferred path after the completion signal; the defer-stack order is not modelled (`waitgroup_deferred_access`). |
| Unrelated goroutine signals `Done` on the group | Declined (unknown) | A `Done` from a third function (an unrelated signalling goroutine) is on a value the checker cannot prove denotes the joined group; the world-wide identity scan fails closed (`waitgroup_unrelated_done`). |
| Conditional `Wait` (read without waiting on some path) | Declined (unknown) | A multi-block joining parent is not modelled in v1; the checker fails closed rather than guess which access the `Wait` dominates (`waitgroup_conditional_wait`). |
| Multi-block joined parent | Declined (unknown) | Join terminals must be single-block in v1 (`releasePoints` wait mode); branchy parents need release points per exit after Wait. |
| Unbuffered channel, single sender/receiver, closed set | Modelled | `slice_send` (release in receiver), demo channel pattern |
| Reference send on buffered channel | Declined (unknown) | `channel_buffered`. Needs per-item obligations, proof the queue is drained/destroyed, and abandonment handling — a different proof, deferred by design (§04 staging). |
| `select` send/recv participation | Declined (unknown) | `select_send`. Send operands evaluate for losing arms; transfer only on the chosen arm plus cancellation/panic paths are not modelled. |
| Mutex/atomic-pointer publication | Declined (unknown) | `mutex_publication`. Dynamic shared publication is excluded initially by design: mutual exclusion does not stop a reader retaining the pointer after unlocking, and load-then-retain races final release. Needs a retain-after-unlock proof. |
| Reusable worker pool | Declined (unknown) | `worker_pool` (buffered channel + send loop + loop sites). Subsumes the buffered-channel and per-iteration proofs above. |
| Data-race freedom | Assumed input | Per design §01: v1 assumes data-race-free input and does not claim Rust-like race prevention. Keeping a pointer alive does not serialise writes. |

## 2. Storage, aliasing and control-flow shapes (design §02–§03)

| Shape | Status | Evidence / reason |
|---|---|---|
| Fresh `make([]T, n)` returned, then transferred | Modelled | `target_transfer` |
| Constant-size makes lowered to `Alloc`+`Slice` | Modelled | demo `localSum` (SSA site kinds differ from source) |
| Multiple scalar loads before release | Modelled | demo multi-load (`sumConsume`) |
| Release on both branch exits | Modelled | `branch_two_exits` (≥2 release points, `releases[]`) |
| Generic functions | Modelled at instantiations | demo `buildG[byte]`; generic origins are excluded from the graph (no dynamic instances of their own) |
| Tuple results (`Extract`) | Modelled | demo `pair` |
| Methods (receiver + args) | Modelled | demo `worker.run` |
| Recursive pass-through | Modelled | `recursive_passthrough`; effects fixed point (`recP` in `summaries`) |
| Subslice / interior pointer accesses inside the terminal | Modelled | derivative values tracked; release after last access |
| Local (non-returned) allocation | Modelled | demo `localSum` |
| `append` on tracked storage | Declined (unknown) | `append_escape` — append may reuse or replace the backing store, so site identity is unstable across it. |
| Storage into maps | Declined (unknown) | `map_store` — lifetime governed by map retention/eviction. |
| Storage through untracked heap/fields (e.g. into a box, then loaded out) | Declined (unknown) | `return_field` — the intermediate address is not a modelled variable slot, so freshness is lost. Field *accesses* on tracked objects are modelled; fields as hiding places are not. |
| Interface boxing / conversion, printing a reference | Declined (unknown) in the flow checker; modelled as an alias in the bounded model | `interface_send` — the flow checker treats a boxed reference as an escape (pointer observability is excluded from the v1 checker, design §05). The independent model (`internal/model`) binds the interface value to the same object as an alias, so a release while the interface is live is a surviving-alias violation. |
| Deferred closure reading the storage | Declined (unknown) | `deferred_read` — deferred accesses run on return/panic paths after any in-body release point. |
| Storage used as panic value | Declined (unknown) | `panic_value` — escapes on the exceptional path (also boxed). |
| Loop allocation sites (general) | **Region candidate** or unknown | `linked_list_region` vs `loop_alloc` (see §3). A loop site denotes many dynamic objects; v1 never emits a unique-owner release for it. |
| Independent loop iterations (fresh per iteration, spawned each time) | Declined (unknown) | `loop_alloc`. A per-iteration proof needs slot-per-iteration lifetime plus cross-iteration happens-before for the reused variable slot; the design explicitly permits declining ("use a fresh per-iteration proof or decline"). Recorded here as declined, not modelled. |
| Library producers with no modelled caller | Unknown | `library_unknown_caller` — callers are unknown in library mode; only conditional summaries could be exported, and results are not guessed. |
| Unknown/dynamic callees, missing bodies, reflection-like calls | Unknown | `unmodelled_callee`/`dynamic_call` blockers retain reachable arguments (design §03.5). No reviewed-contract exceptions exist in v1. |
| Cross-package callees outside the analysed module | Unknown | Graph scope is the root packages plus same-module static callees and referenced function values. Out-of-module bodies are unmodelled by design (whole-program world must be fixed first, §03.1). |
| Channels returned from calls, channels in globals | Declined (unknown) | Channel identity resolution (`ChannelRoots`) follows params/changetype/phi/extract/freevars; a call-result or global channel is an opaque root and fails the closed-set proof. |

## 3. Cycles and shared graphs

| Shape | Status | Evidence / reason |
|---|---|---|
| Local doubly/singly linked list built in a loop, consumed only through its head | **Region candidate** | `linked_list_region`. Static site self-reference is only a warning; runtime acyclicity/boundedness is *not* proved — hence a separate decision with `traversal_termination` and `bounded_lifetime` pending, safe retention/closure proved but bounded retention/reclamation unknown, never a release point. |
| Local cyclic graph built in a loop, consumed only through a local head | **Region candidate** | `cyclic_graph_local`. Same property split as the linked list; the cycle does not create a release candidate without traversal/boundedness evidence. |
| Same list/cyclic graph also stored in a global (cross-request graph) | Unknown | `linked_list_global`, `cyclic_graph_global` (`store_escape`). An external survivor can pin the cohort indefinitely; the report identifies the package-level process-lifetime root. |
| Long-lived package-level cache or collection | Unknown | `long_lived_cache`, `long_lived_collection`. Retention is governed by the package-level map/collection, is reported as a process-lifetime root, and proves neither bounded retention nor reclamation progress. |
| Dynamic sharing (two live readers, refcount-shaped code) | Unknown | `parent_read`. Static ownership coverage ends here by design; a reference-counting experiment is a separate deliverable (below), and strong pointers are never auto-weakened to break cycles. |

## 4. Proof obligations that remain pending on every candidate

These are listed in every candidate report and are the reasons a
candidate is not yet a checked proof:

- **`panic_cleanup`** — a panic after allocation (e.g. `b[0]=7` with
  `n==0`) needs a release on the exceptional path if allocation
  succeeded; allocation *failure* acquires no obligation. v1 does not
  insert or verify panic-path cleanups. (Analysis-only note: the
  benchmark for the target uses positive sizes; the zero case is a
  runtime panic in stock Go today.)
- **`lowered_pointer_liveness`** — analysis SSA (`go/ssa`) differs
  from the production compiler's lowered SSA. Every proposed release
  must be revalidated after lowering (inlining, stack allocation,
  register spills, stack maps). Until then, candidates are evidence,
  not transformations.

## 5. Not attempted in v1 (deferred, with entry criteria)

| Item | Status / valid reasoning |
|---|---|
| Bounded model checking / small-step semantics (§05) | Implemented in `internal/model` (bounded interleavings, generations, seeded counterexamples, bounds/unsupported reporting) and wired into `golife analyse` reports as `model_check` with per-site `verification`: `model_checked` only when the checker is sound+complete and the site matched a modelled allocation; partial frontend models fail closed as `model_unsupported`; a complete-model violation downgrades a candidate to unknown only when the model has no unsupported construct anywhere in the program (with an unsupported construct, model violations are not applied: CC-011, deferred). `model_checked` is awarded only when every release point is the allocating function's own scope end; otherwise the site reports `model_scope_end_only`, because the model releases each object at its function's scope end and does not evaluate the analyser's release point (VER-001). Bounds are per schedule (`MaxSteps`, `MaxAlloc`), `MaxGoroutines` counts goroutines created in a schedule including main (default 4) and `MaxChannelDepth` is the deepest channel capacity covered (default 1). Crossing a bound gives `Complete=false`, `Sound=false` and names the bound in `Verdict.Truncated` (shown in `model_check`). Bounded exploration is not a proof. Unbuffered channels are modelled as a rendezvous. The SSA frontend currently models straight-line and acyclic branched functions (conditional Done/Wait shapes included; loops remain unsupported) and supports one root package, so many candidates remain unchecked by the model (still candidates, never checked proofs) until panic-cleanup/lowered-liveness are also discharged. |
| Allocation-weighted coverage (§04 methodology) | Implemented in `internal/coverage` via `golife coverage`: machine-readable static site coverage plus optional pprof allocation attribution by objects/bytes, ambiguous/unmatched preservation, candidate-vs-checked separation, and unsupported-pattern ranking by attributed bytes. Attribution uses the innermost profile location (function/file/line); same-line sites are ambiguous. Checked byte coverage stays zero while candidates carry pending checks. Compiler escape diagnostics are fused via `-escape=<file>` or `-escape=auto` (runs `go build -gcflags=-m`): exact file:line:col matches attach to site attributions in JSON/text, classified totals (escapes/leaking/no-escape/inline) are reported, and inlined-context copies that do not exact-match a site are preserved as unmatched. Runtime live-memory metrics are not yet fused. |
| Shadow/instrumented releases under stock Go | Implemented as modelled shadow simulation (`golife run -shadow`, optional `-exec`): dynamic allocation identities/generations and logical release points are recorded, accesses after logical release and duplicate logical releases are diagnosed with allocation/release/access positions, and coverage gaps/unsupported shapes fail closed. Physical deallocation stays disabled (stock GC retained). The simulation currently covers the SSA frontend's straight-line/acyclic-branched subset (loops unsupported); unsupported functions/instructions are reported as gaps rather than instrumented. A clean shadow run observes only modelled paths and is not a general soundness proof. |
| Compiler/backend lowering (reusable buffer pool) | Not attempted. Entry criteria (design §07): checked sites must materially affect a workload *and* a hand-reused control must beat tuned stock Go by ≥10% CPU/op or ≥20% peak RSS with no tail regression. No measurement has met (or been expected to meet) that bar yet. Pointer-free data first; ordinary Go heap objects are never freed with a foreign allocator. |
| Pointer-containing allocations in a backend | Deferred behind the pointer-free pool. Needs stack-map/write-barrier/relocation revalidation: a logically dead pointer may sit in a scanned slot. |
| Strict (GC-free / lifetime-only) executable | Deferred to last by design. Requires a link-time manifest with zero unexplained allocation paths across runtime, dependencies and generated code (goroutine records, channels, maps, reflection, interfaces, timers, panic handling), with finalizers/weak refs/`unsafe`/assembly/foreign calls blocked until modelled. Disabling GC proves neither safety nor boundedness. |
| Reference counting for dynamic acyclic sharing | Separate experiment, not in golife. Counts synchronisation, cascade and metadata costs; must not be conflated with the static-ownership results. |
| Regions as a release mechanism | Only *recorded* (`region_candidate`). Actually freeing a cohort at root last-use needs the traversal/boundedness proof listed as pending. |
| Holdout performance measurement (§06) | Workloads `bench/jsonparse` and `bench/mutablecache` are frozen as holdout v1 (`bench/HOLDOUT.md`, `bench/holdout-v1.json`) with stock/hand-reuse controls and output-equivalence tests. An initial local seven-pair trial found the hand-reuse proxy clears the CPU threshold only for the finite cache pattern (≈9.6% CPU/op reduction for JSON vs ≈66% for cache; peak RSS unmeasured), so the backend investment criteria are not established across two workloads and no Alloy speedup is claimed. The holdout is no longer independent evidence: `bench/jsonparse` was transformed only after a typed-reuse rule change made after its rejection was observed, and `bench/jsondecode` is labelled holdout but is not in `holdout-v1.json` (audit findings BASE-001, PERF-003; see `docs/audit/performance.md`). The `mutablecache` hand-reuse 2.9x also removes a `map`, so it is not evidence of allocation reuse alone (PERF-006). Differently built binaries carry about a 10% layout effect, so gains below that cannot be attributed to a transformation (PERF-008). |
| "No tracing" vs "no lifetime bookkeeping" binaries (§01) | Distinct deliverables, neither attempted. A tracing-free binary still needs lifetime bookkeeping (this analysis, lowered); a bookkeeping-free binary is the strict-mode end state. Conflating them would hide the checker/bookkeeping costs measured in §06. |
| Analysis limits | Provenance walks cap at 20,000 values (`analysis_limit_exceeded` → unknown). Field depth and calling contexts are not separately limited in v1; the cap is the backstop, and exceeding it fails closed. |

## 6. Ownership strategies are preserved distinctly

Every site report carries a `strategy` alongside its decision and
§3 properties, following the §7 selection order as far as v1 evidence
allows:

| Strategy | Meaning in golife reports |
|---|---|
| `stack_or_eliminated` | SSA allocation is not heap-allocated (`Alloc.Heap == false`); no heap reclamation question arises. |
| `deterministic_reclamation_candidate` | Unique-owner release point proposed after the last modelled access. Still a candidate: `panic_cleanup` and `lowered_pointer_liveness` pending, never an executed free in v1. |
| `region_candidate` | Closed loop cohort retained safely with closure proved; bounded retention/reclamation unknown and no release point. |
| `tracing_gc_fallback` | Unknown: stock Go tracing GC retains the allocation. This is an explicit safe fallback, not a failed candidate relabelled as reclamation. |

Runtime reference counting remains a separate, unimplemented
experiment for suitable acyclic sharing; it is never inferred from a
region candidate. Zero-runtime-bookkeeping execution is a future
strict-mode outcome only—no v1 site is labelled with it.

## 7. How to extend the model soundly

Add one rule at a time (design §07): a new pattern lands only with
(a) a candidate fixture, (b) at least one mutant fixture that defeats
the same proof for the right reason, and (c) a row above moving from
"declined" to "modelled". Any false proof stops release generation
for that rule immediately — no coverage percentage compensates for
one unsound free.

## 8. Native shadow instrumentation (`run -shadow=native`, `verify -differential`)

What it observes: dynamic allocation instances, accesses through tracked
variables and their aliases (`x := y`, `y[a:b]`, parameters, closure
captures), logical releases (scope exit, `x = nil`), duplicate releases,
outstanding releases at normal exit, and goroutine / `WaitGroup` / channel /
mutex ordering through vector clocks. Physical deallocation stays disabled.

Known limits, all reported rather than hidden:

- **Perturbation.** Every tracker call takes one mutex, which adds real
  synchronization the original program did not have and can change the
  schedule. Verdicts do *not* depend on it: ordering is judged only from the
  clocks built from the program's own `go`, `WaitGroup`, channel and mutex
  operations, never from the tracker's lock. Repeated runs at several
  `GOMAXPROCS` values (see `native_adversarial_test.go`) are the mitigation.
- **Clock joins can over-order.** Mutex, `WaitGroup` and other non-channel
  synchronization keep one clock per object: an acquire merges everything
  released on that object so far, so a violation can be hidden. Channels keep
  one clock per message: the k-th stamped send pairs
  with the k-th stamped receive, receive k precedes send k+cap completes, and
  a close precedes a receive that observes it. `RUnlock` releases only to a
  later `Lock`; there is no reader-to-reader edge. The stamp is taken before
  the real send, so two racing senders can in theory be mispaired (not seen in
  70 perturbed runs).
- **Channels handed to uninstrumented code are not tracked.** A channel passed
  to another package, the standard library, an interface method or a function
  value is not instrumented there. Sends and receives in that code can shift
  the per-message pairing. Such a use is a coverage gap, so the run is never
  complete (audit NATIVE-OPAQUE-001, contained; the rule is below §8.2). The
  channel traffic itself is still not observed.
- **The tracker mutex hides races.** Every tracker call takes one global
  mutex, which creates real happens-before between instrumented goroutines.
  `-race` on an instrumented build says nothing about the original program;
  run `-race` on the uninstrumented program. `run -shadow=native -race`
  therefore reports a coverage gap and is never complete (#121). Alloy
  assumes race-free input.
- **Unobserved paths.** Only executed paths are checked. A violating access
  that never runs in the observed schedule is not seen.
- **Unsupported constructs** are listed under GAPS: `select` (including select
  sends), `go` on anything other than a function literal or a supported named
  call (§8.2), `TryLock` and `TryRLock`, `sync.Once`, `sync.Cond`, `sync.Map`,
  `sync.Pool`, `sync/atomic`, and `reflect` channel
  operations: any file that imports `reflect` gives a run-level gap, so a
  program that imports `reflect` is never reported complete. `context` and
  runtime-sent channels (`time.After`) are not modelled; a receive with no
  stamped send is a run-time gap. Struct-field channels and WaitGroups
  (`w.done <- 1`, `w.wg.Add(1)`, including nested fields) resolve to a
  field identity keyed by root and field path in the model frontend,
  propagated across bindings. A field whose base cannot be bound to a
  caller, or a parameter receiving fields of two distinct instances,
  fails closed. Sends and receives in select
  cases, in other packages, or by the runtime are not stamped.
  A run with a gap ends with `Analysis incomplete`, never `Analysis complete`,
  and `-format=json` reports `complete: false`. A run whose program exits
  without the report sentinel (`syscall.Exit`, a crash, `log.Fatal`) is
  reported as failed (`report_missing`), never clean; `os.Exit` is rewritten so
  the report is still written. A `range` over a channel
  is handled only when the channel is syntactically known (§8.6). Range exit
  does not acquire the close, so it can report a false violation. Range
  stamping can repeat `access_after_release` lines (cosmetic).
- **Coverage percentages are syntactic** (no type information), so they are
  approximate.
- **Identity** follows storage ranges, so subslices share an identity; storage
  is pinned so addresses cannot be reused, which rules out stale identities.
  Interior pointers and struct fields are covered only where the base is a
  tracked variable.

### 8.1 Validating the analyser's own release plan

`golife run -shadow=native` (and `verify -differential`) default to
`-plan=analyser`: for each candidate site the analyser proposes a release
point, and the transformer places the logical release immediately after the
statement containing that point, instead of at scope exit. A wrong earlier
release in the plan then shows up as an access after logical release, with
allocation, release and access locations in the diagnostic.

- `-plan-mutate=before` seeds an incorrect plan by moving only the proposed
  releases to immediately before their statement. The acceptance test
  (`native_plan_test.go`) asserts the inferred plan is clean and the mutated
  plan is reported.
- Further seeds for verification, all off by default, act in the modes
  `analyser`, `reclaim` and `regions`: `duplicate`, `wrong-instance`,
  `stale-generation`, and `after-call-N`, which releases right after the Nth of
  several calls that pass the variable to one function. `drop-alias=FILE.go:LINE`
  and `drop-summary=FUNCTION` put a wrong fact into the analysis behind the plan;
  `golife reuse -fault-seed` takes the same two with underscores. A seed that
  changes no release is a gap. What catches each, and what does not, is in
  `docs/research/172/baseline-results.md`.
- `-plan=scope` keeps the older scope-exit / nil-assignment policy, which does
  not validate the plan.
- Access instrumentation is syntactic and never reads the plan or the
  analyser's predicted accesses (asserted by a test).
- **Ambiguous mappings are gaps, not coverage.** A proposed release in a
  different function (callee, closure, goroutine body), or on a point that is
  not a releasable simple statement, is reported as
  `release plan …: excluded from validated coverage` and the allocation falls
  back to the scope-exit policy. `verify` counts these separately from
  validated releases.
- Sites the analyser does not propose a release for are not validated at all.
- Release, generation and slot plans bind to a statement by line and column,
  and tracker allocation sites are keyed `file:line:col`. A plan without a
  column binds no generation or slot statement. A slot-read statement is still
  matched by line. A plan point inside a compound statement header can still
  map to the wrong statement.
- A cross-function plan is validated only when its release is in a callee (or
  `go` target) and every call site passes the planned allocation at that
  parameter (#117). A release in the caller after the allocating call, closure
  and generic call sites, and a callee shared by unrelated allocations are
  gaps: the allocation falls back to the scope-exit policy, and a violation
  reported under that fallback is not evidence against the analyser's plan
  (audit VER-005, partly closed).

### 8.2 Supported subset (native instrumentation)

Single root package, `package main`, instrumented source-to-source:

- Allocations: `make` of slices/maps, `new`, and composite literals bound to a
  local or package variable by `:=`, `=` or `var x = …`, and functions in the
  package that return storage they allocate. Storage allocated straight into a
  field, element or pointer target has rules of its own (below).
- Identity: storage ranges, so `x := y`, `y[a:b]`, `&y[i]`, `&y.f`, function
  parameters and closure captures of a tracked variable share the allocation.
- Accesses: indexing, slicing, field selection and dereference of a tracked
  variable, arguments passed to calls, values sent on channels and passed to
  `go` statements.
- Releases: the analyser's proposed point (default), scope exit, `x = nil`, and
  `s.d = nil` for storage allocated into a field or element (below).
- Synchronization: `go func(){…}()`, `WaitGroup` `Done`/`Wait`, channel send,
  receive and `close`, `Mutex`/`RWMutex` lock and unlock.
- Named goroutine calls: `go f(a, b)` where `f` is a top-level function of the
  package and each argument is a literal, a tracked variable or a channel
  variable. It is lowered to a function literal whose arguments are copied in
  the parent at the `go` statement (Go's own evaluation order), so the spawn,
  the child's start and the transfer of tracked arguments are tracked like
  any other goroutine (`testdata/native_sync/*/named_goroutine_*`). Declined,
  with the reason in the gap: method calls (`go w.run(c)`), function values,
  computed arguments and variadic spreads (`testdata/adversarial_gaps/go_*`).
  Channel-typed parameters are synchronization objects, not tracked payloads.

Everything else is outside the subset. The known cases are reported as gaps
(`select`, `go` on a method, function value or computed argument, identity
through a call result, an ambiguous release plan); other constructs are simply unobserved, so a missing
event is not evidence that an access did not happen. `-format=json` exposes
`coverage_gaps` and `complete` for this reason.

**Clause bodies and labeled statements (#121).** The bodies of switch, type
switch and select clauses, and labeled loops, switches and selects, are
instrumented like any other statement list. In a function that contains one,
the instrumented copy gives every local variable a unique name, so a name that
is reused or shadowed is not confused with another. Limits, each a named gap:

- The function uses `goto`, labels anything other than a loop, switch or
  select, or has a composite literal key that syntax alone cannot tell apart
  from one of several variables. Its clauses and labeled statements are then
  `not observed (<reason>)`.
- A variable allocated in a nested statement list of such a function is
  released at the end of that list only if that is safe. Otherwise the run
  reports `release of x not checked: <reason>`: a call may end the program or the
  goroutine, or panic, before the end of the list, the storage may still be in
  use afterwards (stored, deferred, captured, used by a goroutine, returned
  through another variable, or passed to a callee that may keep it), the
  variable may hold storage it did not allocate, or a planned release lies
  outside its scope. A goroutine counts
  even when the list waits for it. Accesses are still observed, and a release
  elsewhere is still checked.
- `select` itself is still a gap: its channel operations are not modelled.

An array literal assigned to a variable is a value, not an allocation. In any
function, one whose elements allocate is the gap `release of x not checked: an array element holds
an allocation`.

In those nested lists an access to storage the tracker never registered is
ignored; elsewhere it is a gap.

**Statements not observed (#121, conservatively contained).** The statement
walker does not instrument `if`/`for`/`switch` headers, case expressions,
function literals in package-level initializers, or the clauses named above.
Where such code could touch memory (a header, case expression, `var` value,
select send value or receive target, range slice bound, or range operand other
than a plain or resliced variable that indexes, dereferences, selects, calls,
sends or builds a literal; a `for … = range` assigning to anything but a plain
variable; an unobserved clause that names a variable or calls anything) the
run reports a `not observed` gap, so it is incomplete and never clean.

With any gap in this section, a `-plan=reclaim` or `regions` site that would
read `observed_clean` reads `unvalidated`.

Remaining, without a gap or a fix:

- A `//go:embed` program does not build instrumented.
- With `-plan=scope`, or wherever a plan falls back to scope exit, a correct
  program can still report a violation when it
  - ends through `os.Exit` or by a panic raised in a called function, or leaves
    a scope from inside a clause of a function that uses `goto`
    (`outstanding_release`);
  - assigns new storage over a variable that still owns some
    (`outstanding_release`);
  - declares a second variable with the name of a tracked one in a nested scope
    of a function without clauses or labels;
  - keeps storage in a package variable that some function of the package
    allocates at its top level: the policy releases it at the end of that
    function (`use_after_free`);
  - defers a use of a variable that a nested block declares, as in a loop: the
    policy releases it at the end of the block (`use_after_free`);
  - keeps storage through a callee that stores its argument in a variable, as a
    closure can, or through a pointer (`use_after_free`);
  - discards the storage a function returns, or passes it straight on, as in
    `_ = f()` or `g(f())`: nothing releases it (`outstanding_release`).
- Only unobserved statements, unchecked releases and misplaced `//line` code
  turn an `observed_clean` plan site into `unvalidated`; other coverage gaps
  mark the run incomplete but leave the site status.

**Packages with several files (#121).** The files of the package are
instrumented together and share one tracker, so an allocation, its release and
a later use may each lie in a different file, as may the two ends of a channel
and a call to `os.Exit`. The files are those the build selects: a file excluded
by a build constraint or a name such as `x_windows.go`, and every `_test.go`
file, is not part of the program and is not checked. `-tags` selects files for
the analysis and the instrumented build alike. Two things are gaps:

- Tracking is by name. Where a local in one file has the name of a tracked
  package variable of another file, that file does not track the variable
  (`package variable x is not tracked in this file`).
- A `//line` directive that places code in another file of the package makes
  positions ambiguous. The run is incomplete, and a `reclaim` or `regions` site
  that would read `observed_clean` reads `unvalidated`.

**Language version (#121).** A module older than Go 1.22 is instrumented with
its own loop-variable rule: all iterations share one variable. Its other
version defaults, the `GODEBUG` settings, are not applied: the instrumented
program runs with those of the installed toolchain.

**Release points under the scope-exit policy.** A scope's owned variables are
released at its closing brace and before each `return`, `break`, `continue`,
`goto` or `panic` that leaves it. Before a `return` or `panic` the release is
deferred, so the statement's own operands are read first. `x = nil` releases
nothing while the variable `x` was copied from still holds the storage, or when
`x` is a parameter. A variable that is assigned a call result somewhere, or a
copy of such a variable, releases only storage it owns, because the call may have
returned one of its arguments. It owns what it was itself assigned and what it
got by a copy or swap from the owner. It also owns a call result once the variable
that owned that storage holds something else. A variable that is only ever
assigned call results (`b := id(a)`) is not tracked and releases nothing. Where
the end of the scope is not a release point and no other is known, the run
reports a gap instead of guessing:

- `storage allocated at … outlives its variable's scope`: a variable
  outside the scope holds it, a deferred call can reach the variable, a package
  variable was allocated in a nested block, or the storage leaves as a named
  result of a bare return, as a reslice, or from a method or function literal.
  A variable outside the scope also holds it when a call returned it, as in
  `best = join(b, best)`. Accesses are still recorded; no release at that point
  is checked against them.
- `storage … was replaced at … by the result of a call that received it`:
  `x = f(x)` returned other storage, and what the callee did with the old one is
  not known.
- `storage … was last held by a variable that got it from a call`: the variable was
  dropped, and the owner of the storage never released it, or the owner at that
  moment is not known. A later release by another variable does not remove it.
  There is no such gap while a variable that `x` was copied from, or that was
  passed to the call, still holds the storage: `x = nil` releases nothing then.
  The exception is a variable that was only passed to the call, as in `x = f(y)`:
  if `x` owns the storage, `x = nil` may release it although `y` still holds it.
  These variables are matched by name in the order of the text, so after
  `b = f(a, c)` that includes a `c` that only later got the storage from `b`.
- `storage … is held by a package variable` or `… may have other holders when a
  package variable drops it`: setting a package variable to nil releases the
  storage it was itself assigned, from any function. It is no release point if
  the storage was assigned to another variable first, or if the package copies
  the variable into another package variable, a field, an element, a literal or a
  channel. When a package variable turns out to hold storage after its assumed
  release, that release is withdrawn. A release the plan proposed is not.
- `storage used at … was not seen allocated`: a parameter from untracked code,
  a conversion such as `[]byte(s)`, the initial value of a package variable, a
  call result. This used to be reported as an `unknown_access` or
  `unknown_release` violation. The run is incomplete, never clean. Strings, scalars, and structs and arrays of them
  have no lifetime and are not reported.
- `the variable used at … holds references in its fields or elements`: a tracked
  struct or array variable refers to other storage. That storage is checked only
  as described next.

**Storage allocated into a field or element (#121).** Storage that is allocated
straight into a field, element or pointer target (`s.d = make(…)`,
`T{d: make(…)}`, `append(a, &T{})`) belongs to that place. Setting the place to
nil (`s.d = nil`) releases it, and a later access through any variable is a
`use_after_free`, as for `x = nil`. This is a rule about ownership, not about
Go's memory safety: `old := s.d; s.d = nil; use(old)` is a common and correct
way to take a value out, and it is reported as a violation when `old` is used in
the same function or passed to a function of the package. Nothing else releases it: the end of a
scope, a variable set to nil, the release of the struct around it, `delete`,
`clear`, `*s = T{}` and assigning new storage to the place (`s.d = make(…)`
again) are not release points. A use after one of those is not reported and is
not a gap. No release is expected either, so such storage is never an
`outstanding_release`.

The release is no longer checked, and the run has a gap, when

- the reference was also stored elsewhere, returned or handed to code that is
  not instrumented (the gaps below). Taking a value out with
  `x := s.d; s.d = nil; return x` is therefore not a violation;
- the elements of a slice were copied by `copy` or `append(x, y...)`
  (`elements copied at …`);
- an element is set to nil after its slice or map was returned, stored
  elsewhere or passed to code that is not instrumented, which may have copied
  the elements (`the container … was handed on`). The same goes for a container
  that such code returned, as `slices.Clone` does, and for a field of an element
  that is a struct;
- the storage was in a slice that `append` moved to a new array, because an older
  slice may still hold it (`… an append moved to a new array`);
- the place is set to a conversion of nil to a type of another package
  (`s.d = net.IP(nil)`), or to a call `f(nil)` of one;
- the storage was not seen allocated for the place: a call result, or an element
  whose type is left out (`[]*T{{}}`) (`storage dropped from a field or element
  at …`);
- the place, or an access through a local struct or array, has a computed
  operand (`a[f()].d = nil`) (`… through a computed operand`).

Accesses through a call result (`f().d[0]`), or through a path with a computed
index behind a pointer, are not recorded. They cannot reach released storage,
but a release that no synchronization orders after them is missed.

**References that leave tracked variables (#121, conservatively contained).**
The tracker follows a reference only through a variable (`x := y`, `y[a:b]`,
`&y[i]`, parameters, closure captures), and only in an assignment statement:
`var x = y` and aliases made in an `if`, `for` or `switch` header are not
followed. A type-aware pass reports the gap
`reference leaves tracked variables at file:line (<context>)` where a
reference (pointer, slice, map, `unsafe.Pointer`, or a struct or array holding
one) goes anywhere else: into a field, element, map key or value, composite
literal, appended element, pointer target or package variable; over a channel;
into an interface or `panic`; to a callee outside the package, a function value
or an interface method; as a method receiver or method value; out of a function
unless it is a local that only held new storage; or into an alias form the
transformer does not follow (`(b)`, a conversion, `b[1:][1:]`, `&b`, a `for`
post statement). The run is incomplete, and a `reclaim` or `regions` site that
would read `observed_clean` reads `unvalidated`. Accesses to a variable's storage
through such a reference are still not observed. Copying plain values is not a gap, nor is a method
call on a `var w T` that is never assigned as a whole (nothing to release).
Trusted to keep no reference: the audited read-only functions, `fmt.Print*`,
`Sprint*` and `Fprint*` (including any `String` or `Format` method they call,
which is not examined), standard decoder destinations and package `sync`. As a
result most programs that use methods on pointers, send slices or pointers over
channels, or hand slices to a library are never reported complete.

**Uninstrumented boundaries (NATIVE-OPAQUE-001, contained in the #92
closeout, #125).** Only the analysed package is instrumented. A channel that
reaches code outside it can carry sends and receives the tracker never sees,
which shifts the per-message clock pairing and could report a violating
program as clean. A channel-containing value may therefore be used only:

- in an instrumented send, receive, close, range, `len` or `cap`;
- in a nil comparison or a field, index, address or dereference step;
- in a flow into a destination in the analysed package whose type contains a
  channel and is not an interface: a local, an own package-level variable, a
  parameter of an own function or method that has a body, a return value, or
  each element of a tuple.

Any other use is the gap `channel crosses uninstrumented boundary at
file:line (<context>)`, and the run is incomplete. Examples are a call into
another package or the standard library, an interface, function-value or
method-value callee, a conversion to an interface (including `...any` and
`append` to `[]any`), a composite literal, a send of a channel over a channel,
and a channel obtained from opaque code. A package that imports `unsafe` or has
a `//go:linkname` directive, or that has no type information, is a run-level
gap. As a result, any program that hands a channel to a library is never
reported complete. Other packages' struct types (such as `*time.Timer`) are not
treated as channel-containing. A tracked channel can reach them only through a
use the rule already reports as a gap.

**B1 decision (#117, 2026-12-22): no runtime channel wrapper; conservative
rejection retained.** A wrapper would require runtime interposition on
channel operations (a runtime channel type or `//go:linkname`), which risks
changing synchronization semantics (buffering, `select`, `close` races) and
introducing new observer effects into the independent verifier. Measured
frequency does not justify that risk: on `cmd/demo` the native run reports
exactly one distinct opaque-boundary site (two gap lines for one call),
already contained by declining; the bench corpus shows the same pattern
(declines, never false cleans). The containment in #125 stays: a channel
crossing an uninstrumented boundary is an explicit gap, not a clean result.
Revisiting requires a wrapper design that preserves `select`/`close`
semantics and is shown not to perturb the observed schedule space.

**Subprocesses and timeouts (#123).** `go mod tidy` and the build of the
instrumented program are each limited to 5 minutes. The instrumented run,
`verify -differential` and `run -exec` honour `-timeout` (default 30s). Raise it
for slow workloads: `bench/reproduce.sh` passes `NATIVE_TIMEOUT`. On expiry the
whole process group is killed. The result is then incomplete, with a named
gap, `report_missing:true` and a non-zero exit. It never reads as "no
violations observed". A grandchild that calls `setsid` escapes the group kill.
The run is still reported incomplete.

### 8.3 What a native observation establishes

| Mechanism | Establishes | Does not establish |
|---|---|---|
| Static analysis (`analyse`) | the analyser's own conditions hold on the SSA it saw | that the SSA frontend modelled every access, alias or synchronization |
| Bounded model checking (`model_check`) | no violation in the explored schedules of the modelled program, within the stated bounds | anything about constructs reported unsupported, or the unmodelled program |
| Native shadow (`run -shadow=native`) | a violation **did occur** in an observed schedule of the real program, within instrumented coverage | that no violation exists: unexecuted paths, other schedules and uninstrumented constructs are unseen |
| Differential (`verify -differential`) | the model and the real execution disagree (or agree within coverage) | universal correctness; agreement is not a proof |

A clean native run is evidence, never a proof. A native violation is a
concrete counterexample to the analyser's plan or to the model.

### 8.4 Overhead

Overhead is measured separately from verification. `run -shadow=native
-overhead` times the uninstrumented and instrumented programs (median of 5
runs, including process start and the event report at exit) and reports the
ratio, also under `overhead` in `-format=json`. Per-call tracker cost is
measured by `go test ./pkg/nativeshadow -bench .`; on a development machine
it is on the order of ten microseconds per tracked access or release (the
goroutine id is parsed from the stack and a mutex is taken), so
instrumented runs of access-heavy programs are slower by orders of magnitude
and the observed schedule differs from the original. Recorded accesses are
kept for the whole run (memory grows with the number of accesses).

### 8.5 Differential discrepancy kinds

`verify -differential` reports (exit 1) these as discrepancies, and treats
them as *unverified* instead when the model declared a relevant gap:

| Category | Meaning |
|---|---|
| `untracked_access` | native saw more accesses at an allocation site than the model (access omitted by the frontend) |
| `native_violation_unpredicted` | native observed a violation class the model did not predict (includes `outstanding_release`) |
| `native_path_absent_from_model` | native allocated at a site the model never reached |
| `release_precedes_access` | a release the analyser proposed precedes a native access (names the candidate rule in the violation) |
| `model_assumed_synchronization_absent` | the plan's release is not ordered after an access by any synchronization the run established |

The model's shadow run does not emit synchronization events, so the last
category is judged against the analyser's plan, not against a model trace.
Model-predicted violations that native did not observe are listed as gaps
(the path may be unexercised), not failures. `verify` supports one root
package and declines others explicitly.

### 8.6 Loops and range over channels

- Each dynamic instance of a static allocation site gets its own identity
  and generation. A variable declared inside a nested block (including a loop
  body) is released at the end of that block, so every iteration's instance
  is released on its own (`native_loop_test.go`).
- `for … range ch` is treated as a receive on every iteration, when `ch` is
  syntactically known to be a channel (assigned from `make(chan …)` or
  declared / passed with a channel type). A channel that arrives through any
  other expression is not recognised, and its range is not reported.

## 9. Restricted automatic transformation (`golife reuse`, issue #20 §6)

`golife reuse` is a source-to-source experiment, not a compiler backend. It
rewrites one pattern:

```go
for ... { buf := make([]byte, n); ... }
```

into reuse of one buffer retained by the enclosing function, with
`-out DIR` writing the rewritten files and a `go build -overlay` file. The
stock garbage collector is retained and nothing is freed.

The transformer proves its **own** conditions from syntax and types; it does
not rely on the lifetime analyser, whose verdict for the same site is printed
beside it (today usually `unknown`: `copy` is unmodelled and loop sites need a
per-iteration proof). A buffer is eligible only when every use in the
iteration is an index, a `range`, `len`/`cap`/`clear`, a `copy` operand, a
comparison with `nil`, a `string(...)` conversion, `append(dst, buf...)`, or an
argument (or direct reslice argument) of a non-retaining callee. Callees are
the whitelisted library functions or functions with bodies whose parameter is
itself proven non-escaping, to a bounded depth; cycles and interface or
function-value calls are rejected. Everything else is rejected with its
reason: reassignment, address-of, closure/goroutine/defer capture, storing,
returning, sending, variadic or reflective passing, `make` with a capacity, a
non-`int` length, or a function containing `goto` (loops built with `goto`
are not supported; their byte `make`s are reported as rejected, #121).

`-trust-io-contract` additionally accepts a buffer passed to a `Read` or
`Write` method of signature `func([]byte) (int, error)` on the documented
`io.Reader`/`io.Writer` rule that implementations must not retain the slice.
That is an assumption, not a proof: such sites are listed with the assumption
in the report. Length expressions may be `int`, `int32`, `int64`, `uint`,
`uint32` or `uint64`.

Preserved: zero-initialisation (cleared on reuse, elided only when the next
statement is `copy(buf, src)` with length `len(src)`), length, capacity
(full slice expression), non-nil-ness, single evaluation of the length
expression, and panic behaviour for negative lengths. The length also keeps the type it has as an argument of `make`,
where an untyped constant is an `int`. Lengths above the
retention bound (default 1 MiB) take the original `make` and are never
retained.

Not covered by this byte-buffer transformation: element types other than
`byte` (pointer-containing records and `make([]T, n)` are the separate typed
reuse of §15); allocations outside a loop
body; buffers reused across iterations by design (already reuse); loops whose
body runs concurrently on a shared enclosing variable (the storage variable
is per enclosing function call, but a loop body that is itself a goroutine
entry is rejected only through the capture rules); a callee reached through a
method value or generic dispatch. The soundness argument is the escape rules
above and the differential tests in `internal/reuse`, not a mechanised proof.

### 9.1 Restrictions found by the #92 audit

- Reuse binds a plan to an allocation by exact source position. A generic
  function is rewritten only if every instantiation's plan authorises it;
  nested allocations in a `make` argument no longer take the inner site's plan.
- A site is rewritten only if it is proved that no call in the retention
  window can re-enter the enclosing function. Because the retained buffer
  lives for the whole loop, the proof covers every call reachable from the
  loop: only builtins and conversions, static calls into analysed code whose
  transitive callees contain no dynamic call, `go`, `defer`, `select` or
  channel operation and never reach the enclosing function, and calls to an
  allowlisted standard-library leaf package (checked to live under GOROOT)
  with no code-carrying arguments, or `fmt` printing of plain data. Dynamic
  calls, goroutines, defer, channel operations, reflection, interface
  methods, callbacks and any other standard-library call decline the site
  (`retained_across_unproven_call`). Without this a recursive walker retained
  one buffer per live frame (101 MiB at depth 100 against 0). The proof
  declines sites a liveness-based window might accept; a narrower window was
  tried and reverted as unsound.
- The rewrite is declined for the whole file when its package redeclares a
  predeclared identifier the rewrite uses (`cap`, `len`, `clear`, `make`,
  `int`), checked package-wide, or when two passes edit overlapping source.
  Growth combined with make or slot reuse in one file therefore declines the
  file.
- The retention constant is named per file by its index in the package, so
  files that sanitise to the same name cannot collide. A `_test.go` file that
  declares the same name still fails the build loudly.
- The legacy engine was removed (#118, Gate 4): `-engine=legacy` and
  `-engine=compare` are gone, and `coverage -transform` uses the plan
  engine. The plan engine dominated the legacy one on the corpus:
  99 fixtures, 135 agreeing sites, 3 gained (reslices/aliases the plan
  tracks and legacy declined), 0 lost.
- `golife reuse` compiles the rewritten packages and their tests (with or
  without `-out`, running nothing) and exits 1 when that fails (B10, #121).
  `transformed` counts rewritten sites; `compiled` reports the check:
  `failed`, or `incomplete` (also exit 1) when the same step fails without the
  rewrite. Compiling shows nothing about behaviour. The overlay lists files
  by resolved path and by the `-dir` (or working-directory) spelling; Go
  silently ignores it when built through some other symlink. The `cmd/alloy` wrapper (#131,
  `docs/alloy-cli.md`) propagates the go tool's failure status from its
  optimised build/test and never retries a failed rewrite as a stock success.
  Alloy exposes no legacy engine and no new defaults; its `-typed`,
  `-growth` and `-regions` flags enable only the supported shapes above,
  `-slots` is switched off (§14.2), and `-trust-*` assumptions stay off unless named.
  `alloy suggest`/`explain` (#132, `docs/alloy-suggest.md`) are
  read-only: profile attribution uses the coverage line-level join
  (same-line sites stay ambiguous), provenance is only `verified`
  while the profiled binary exists at its recorded mapping path with
  a matching Go version, stale detection is mtime-based, and measured
  savings are always reported as zero (a baseline profile is not an
  A/B measurement; #119 owns that).
- `alloy reuse-check` (#193) can miss faults, and most of its possible findings
  are false, so it hides them by default. Rates and limits:
  `docs/alloy-reuse-check.md`.
- Packages that use cgo are not rewritten
  (`cgo_package_overlay_unsupported`, TR-006, #122). The overlay cannot
  replace the cgo-processed source.
- Typed reuse declines a type declared inside the loop body
  (`local_type_declared_in_loop`, TR-004, #122), including an array length
  that is a constant declared there. Types at package level or in an enclosing
  scope are still allowed. A slice variable named like something its element
  type mentions is declined (`shadowed_element_type`, #121). Byte-buffer,
  growth and slot reuse decline a slice of a named byte type
  (`named_byte_element`).
- Every pass runs the compiler's escape analysis (`go build -gcflags=-m`) and
  declines a constant-size allocation the stock compiler already keeps off the
  heap (RT-003, #122). It covers any package pattern, including library-only
  and multi-package patterns. A small variable-size `make` the compiler
  stack-allocates is still judged heap. The escape run uses `-trimpath`, so a
  build cache filled from another working directory no longer changes which
  file a diagnostic names (#121). A heap diagnostic that cannot be mapped to a
  package directory fails the run. A `//line` directive leaving the package
  directory makes the compiler print a path relative to the working directory;
  the escape run is then repeated with `-a`, which is much slower. If the
  package is also named as `.go` files from another directory, the run fails.
  A `//line` directive without a column leaves positions with column 0, which
  never match a compiler diagnostic: the site is declined as stack-kept even
  when it is not. `-stack-filter=false` (alias `-typed-escape`) disables the
  filter in every pass.
- **Typed retention (RT-001, fixed in #121).** Between iterations the
  retained storage holds nothing of the previous one: it is cleared at the end
  of the loop body and before every `continue` of the loop. `break`, `return`,
  panic and jumps to an outer loop rely on the hoisted variables being dead.
  Nothing writes to the storage after the loop, so a reference taken on a
  `break` path stays valid. The post statement runs after the clear, so typed
  reuse declines any but none, `ident++` and `ident--`
  (`post_statement_after_release`). A record larger than 64 KiB is declined
  when the loop body declares a name its type mentions
  (`shadowed_record_type`).
  Within an iteration the referents may be kept after their last use until it
  ends (stock Go could collect them earlier), which matters only if that
  iteration stalls, for example printing to a blocked pipe; loop bodies with
  channel operations or `select` are declined. A panic whose deferred function
  blocks can also keep the current iteration's referents. The backing array
  itself stays allocated, up to `MaxRetain` per array.
- The io contract is not assumed when a `Read` or `Write` method in the
  program may keep the slice (`contract_violated_in_program`; #121). See
  "Trusted assumptions" in §15.

### 9.2 The shared ownership decision (#171)

A site is rewritten only if two things agree: the strategy's own checks, and one
ownership decision that all strategies share (`internal/ownership`). The decision
collects what may still reach the storage, from the deep flow trace and the callee
summaries. Each such fact blocks unless a proof listed for that strategy discharges it
at that instruction. A fact that no one listed blocks. An obligation that a strategy
does not settle is open, not assumed. `golife reuse -decisions=FILE` writes the records.

What a strategy has to show is in `docs/research/171/decision-table.md`.

The decision is as good as the trace. It does not see code that is not loaded, except
where a rule names that case, and it does not replace the checks on capacity, nil-ness,
overlap and order, which each strategy still answers for.

A loop in a generic function is rewritten only if every instantiation that can run was
analysed. It declines when one is reached only through an interface, reflection or a
method value (`instantiation_not_analysed`), when the function is in a library and no
program that uses it is loaded (`callers_not_analysed`), and when a test file uses
another one (`test_files_not_analysed`). So `alloy test ./lib` rewrites less than
`alloy test ./...`.

A loop is not rewritten if an in-package test file changes what it, or a function it
leads to, calls in the test build (`test_files_change_callee`): with a method that hides
a promoted one, on a type of any package involved, or with a package-level name such as
`copy` that hides a predeclared one. Build constraints of the test file do not count, and
one that cannot be parsed declines as well.

A file with a `//line` or `/*line*/` directive, or named by one, is never
rewritten (`line_directive`), because plans are joined to source by position.

A reference converted to an integer, or from or to `unsafe.Pointer`, declines at
the conversion (`reference_to_integer`, `unsafe_conversion`), in the loop and in
every callee. This includes conversions that would be harmless, such as reading
four bytes as a `uint32`.

### 9.3 What a rewrite changes that a program can see

- **Line numbers.** A rewrite adds lines. The numbers after it in the file shift
  in `runtime.Caller`, `log.Lshortfile` and `log.Llongfile`, stack traces, profiles
  and coverage.
- **Embedded source.** `//go:embed` of a file that the rewrite changes embeds the
  new text.

A test that compares either can fail under `alloy test -optimise` and pass under
`go test`.

### 9.4 Builds that differ from the analysis

The rewrite is right for the build that was analysed. Using the overlay is
unsupported for a build with other build tags, another `GOOS` or `GOARCH`, files
that the analysis left out (a `//go:build ignore` program run by name, for example)
or packages added since. Such a build can hold a caller or a generic instance that
no plan is about. `alloy build` and `alloy test` analyse and build in one step with
the same tags and target; an overlay from `golife reuse -out` does not check.

## 10. Allocation-weighted coverage classes (`golife coverage`, issue #20 §2)

The report commands (`golife analyse`, `coverage` and `depreport`, `alloy
suggest` and `explain`) cover every function and method that the root packages
can run, also a method that is only called through an interface (#187). Those
methods call other functions. If no function in the smaller graph calls such a
function, the report still assumes that it has unknown callers, and what it
returns stays `returned_to_unknown_caller`, except for a function literal that
is only ever called and never used as a value. The commands that rewrite, and the ones that plan or run a
check, keep to the functions that a static call reaches: the wider graph does
not widen what is rewritten. In a dependency added with `-scope` or `-include`,
methods without a static caller are still missing. Name the package as a
pattern to include them.

Heap sites are classified as `stack` (compiler escape diagnostics say the
allocation does not escape and never say it escapes), `candidate`, `checked`,
`region_candidate`, `transformed` (`-transform`: rewritten by `golife reuse`,
by that transformer's own proof) or `unknown`. A stack site leaves the
static-coverage denominator and its bytes are never ranked as an unsupported
pattern. Transformed bytes also count in the candidate byte coverage.

Profile samples that match no heap site stay in the denominator and are split
into `compiler_generated` (autogenerated wrappers, `-fm`, go/defer wrappers),
`runtime` and `other`. Inline context is preserved: a sample whose innermost
frame is the site but carries caller frames records those callers
(`inline_callers`, `inlined_bytes`). Each byte coverage is reported with
bounds `[matched, matched + ambiguous + unmatched]`, and `-runtime-metrics`
relates the sampled profile to `runtime/metrics` totals
(`profile_byte_ratio` far from 1 means the sampled estimate is unreliable).

The compiler charges the slice behind variadic arguments to the line of the
call's opening parenthesis, while its site is at the closing one. If the two
lines differ, the site has a `profile_line`, and its samples are looked up
there (#188). Two kinds of calls have no `profile_line`. The slice of a
deferred variadic call is charged to the line where the function returns or
panics: those bytes are unmatched, or they go to a site on that line. So no
call in a function with such a deferred call has a `profile_line`. The slice of a `go`
statement is allocated in the new goroutine, and its samples name no function.

Not distinguishable from the available evidence: a `compiler_eliminated`
allocation (removed entirely by the stock compiler) leaves no profile sample
and, unlike a stack allocation, no escape diagnostic that names it, so it is
counted neither as heap work nor separately; the report cannot assert it.
Escape-diagnostic matching is by exact file:line:column and the escape pass is
whole-build, so diagnostics for generic instantiations or inlined copies may
be ambiguous or unmatched (reported, not guessed).

## 11. Reclamation plans and per-iteration lifetimes (issue #44)

`golife reclaim` prints one **reclamation plan** per allocation
(`internal/reclaim`): allocation identity (the analyser's site ID), ownership,
lifetime scope, strategy, aliases, release points, proof obligations,
assumptions with their evidence, verification status, backend requirements and
decline reasons. Lifetime inference, verification and transformation all refer
to the same allocation ID.

**Per-iteration lifetime (`internal/iterlife`).** A slice allocated in a loop
is `iteration_candidate` when every derived reference is confined to one
iteration of the innermost enclosing natural loop. Tracked: the backing
allocation separately from its slice headers (`header`, `reslice`,
`full_slice`, `element_address`, `merge`, `call_result` aliases), `copy`
(destination and source, with a full-overwrite hint when `make(len(src))` is
filled by `copy(dst, src)`), `len`, `cap`, `clear`, indexing, ranging,
`string(b)` conversion, `append(x, b...)`, nil comparison, calls to functions
whose parameter is inferred non-retaining, audited library summaries, and
`Read`/`Write` method calls under a trusted contract. Rejected, with a category
(`loop_carried_alias`, `unknown_call_effect`, `unresolved_backing_storage`,
`concurrent_surviving_alias`, `unsupported_control_flow`,
`unresolved_panic_path`, `observable_identity`): a reference reaching the loop
header through a merge, a use after the loop is left from a back-edge block
(`latch_exit_alias`: `for range n` exits there once an iteration has ended;
some loops with a conditional back edge are declined the same way), storing,
boxing, returning, sending, closure or
goroutine capture, `defer`, `append(b, ...)` of the buffer itself, taking its
address into other memory, conversions that may share storage, printing, and
callees with no summary. Control flow handled: `continue`, `break`, labelled
and nested loops, early return, conditional merges. A loop whose allocation
lies on a cycle that bypasses the header (irreducible flow) fails closed.
Panics and defers cannot make a *reuse* unsafe because nothing is freed; a
deferred use of the buffer is rejected.

**Proof boundary.** `static` eligibility rests on Alloy's own analysis and Go
language rules. `conditional` eligibility additionally rests on listed trusted
assumptions (today only `io_no_retain`: `Read`/`Write` implementations do not
retain their slice argument) and is never reported as an unconditional proof.
Native or bounded verification observes executed paths and **cannot** promote a
conditional or unresolved obligation into a proof. The transformation backend
keeps its own checks (zero-initialisation, length and capacity, nil-ness,
evaluation order, panics, integer conversion, bounded retention, fallback).

**Not covered:** results returned from callees beyond a followed
`call_result` alias, interface-method calls other than the io shape,
goroutine-shared buffers, and loops that are not reducible natural loops.
`copy` modelling in the general tracer is limited to pointer-free elements.
Pointer-containing records and slices are covered by typed reuse (§15), not by
the byte-buffer plans above.

### 11.1 Plan-driven reuse backend

`golife reuse` is plan-only: lifetime eligibility comes from the analyser's
reclamation plans (`BufferReuse`, static or conditional), never from the
transformer's own escape rules. The legacy self-contained engine and the
`-engine`/`-engine=compare` flags were removed (#118 Gate 4) after a
corpus comparison showed the plan engine dominating it: 99 fixtures, 135
agreeing sites, 3 gained, 0 lost. A conditional plan is declined unless
every assumption it lists is accepted (`-trust-io-contract` accepts
`io_no_retain`).

A plan is made eligible only with the shared ownership decision (§9.2). Its
declines name the open facts, for example `callee_retains` or `store_escape`.

The backend never trusts a plan for transformation semantics. It still checks,
on its own: the allocation shape (`v := make([]byte, n)` directly in the loop
body), integer length type, no `goto`, zero-initialisation (zeroing elided only
when the next statement is `copy(v, src)` of length `len(src)`), length and
capacity (full slice expression), nil-ness, single evaluation of `n`, the
negative-length panic, bounded retention and the fallback to ordinary `make`.
Plans tracking aliases let the plan engine accept shapes the legacy rules
declined (local alias, element pointer, re-slicing into the same variable);
differential tests show identical behaviour.

### 11.2 Pipeline reporting and native plan verification

`golife coverage -pipeline [-native-plans file]` reports allocation weight
through understood, inferred, statically satisfied, conditional, native-observed,
eligible and transformed stages, with per-category rejections. Native
observation (`golife run -shadow=native -plan=reclaim`) covers only executed
paths, never promotes a static or conditional obligation, and is unavailable
for packages the instrumenter cannot build (for example `bench/compress`).
Proof boundary: statically satisfied means the analyser's obligations hold
under the documented loop subset; conditional means they additionally rest on
the listed assumptions; the backend's semantic checks are enforced separately.
Results: `bench/RESULTS-v3.md`.

## 12. Aggregate ownership and regions (issue #46)

`golife regions` infers groups of allocations that share one bounded lifetime
(`internal/region`). It reports plans only; the stock garbage collector stays
in charge and nothing is freed.

### 12.1 What is modelled

A flow-insensitive, field-insensitive points-to pass per function builds an
ownership graph over allocation sites (heap objects, slice and map backing
stores, the backing array an `append` may grow, the fresh result of an in-scope
producer call). Loads are filtered by Go static types, so a `[]*Comment` field
is not confused with a `[]byte` field of the same struct. Strongly connected
components of the graph are used to find ownership roots and cycles; roots are
components with no owning component. Each region reports roots, members (with
whether a site can create many objects), borrowed storage, external aliases
(returned, stored in globals or through parameters, captured, sent, handed to
goroutines, retained by or unknown to callees), cycles, lifetime scope, release
points, obligations, assumptions and declines.

Producers and consumers: a function returning a fresh aggregate is a producer
(`returned_aggregate`; lifetime decided by callers). A caller holding the result
is a consumer region that inherits the producer's members. Producer and
parameter-effect summaries are computed by this analysis to a fixed point (the
general effect summaries are `unknown` for any function that stores into its own
allocations).

Five properties are reported independently: ownership closure, lifetime safety,
bounded retention, reclamation progress and transformation eligibility. A region
held by a global is memory safe (`lifetime_safety=proven`) with
`bounded_retention=unknown`: safety alone never makes a region eligible.

`-format json` shortens long lists. A region lists at most 32 entries of
`Borrowed` and of `external_aliases`, and at most 32 declines each for
`loop_carried` and `slot_replacement`; `omitted` has the number left out of each
(`borrowed`, `external_aliases`, `loop_carried`, `slot_replacement`). A member lists
at most 8 references in `holds`; `holds_more` has the number of the others. Both
fields are absent when nothing is left out. The decision is made on the full lists,
and every kind of escape has one decline with one example, so shortening hides no
reason. The text output shows the same declines, and its counts of borrowed
references and aliases are those of the full lists.

### 12.2 Conservative decisions

- A static cycle is only a discovery signal. Closure comes from the same escape
  and alias checks as any region; cycles whose edges are created under loops or
  conditions are marked `runtime_topology` (a may-cycle).
- A member reachable from two ownership roots (including a child shared with a
  returned map) declines both regions (`spans_regions`).
- An escaping child (returned, global, map, closure, goroutine, unknown or
  interface callee, interior pointer, subslice) leaves ownership closure
  `unknown`. Children are never copied or moved. There is one exception, made for
  `list = append(list, root)`, which may store in two arrays: a child is not
  escaping if the only thing that holds it is a package variable, parameter or
  captured variable that holds the root as well. The order of the stores does not
  count, so after `g = root; g = child` closure is `proven` although `g` holds
  only the child at the end. Such a region counts as held by that holder and is
  never reclaimed. Where several hold the root, only the first by name is
  compared, so such a child may be reported as escaping. A holder that is only
  assumed, and a store of one of several allocations, do not count for the
  exception.
- What a callee does with an argument is told apart from what it does with
  something loaded through it. The second may be any allocation that the argument
  leads to, so it is only assumed of each: it adds escapes and doubt, and never
  decides which allocation is a root or who owns which.
- In a cycle of several allocations, closure is proven for an escape only if the
  one that escapes leads to all others by plain stores that are not in a loop or
  in a callee, and that nothing may overwrite. A store in a block that a condition
  branches to directly does not count either. One after a nested `if`/`else`
  inside a branch, or after an `else if` chain with an early return, is still
  taken for unconditional, so closure may be `proven` though the store did not run.
- Whoever gets at a root can load a child through it and keep it. So closure and
  safety are `unknown` if an unknown callee, a goroutine, a channel or a closure
  gets the root, or if any call may run after the root became reachable through a
  package variable. What others do with it after the function has returned, or
  through a parameter's memory, is not covered: closure is about the references
  that this function and its callees made.
- A result that the callee also keeps, or that leads to something new that it keeps,
  has `lifetime_safety=unknown` (`callee_retains`).
- Any region touched by a goroutine, channel or closure is `concurrent_alias`:
  joined fork-join regions are not proven in this iteration.
- Strings are not tracked: string storage is immutable and is not an allocation
  site here, so a string aliasing region memory is not modelled.
- Field-insensitivity may merge unrelated fields of one type; this can only add
  members and escapes, never remove them.
- Per-iteration scope requires every member to be allocated in the loop and no
  member to be held by a variable declared outside it, used after it, or carried
  by a header phi.
- Static retention gaps are source-line distances between a member's last use
  and the region release; dynamic values come from native verification.

### 12.3 Runtime pointer visibility and GC compatibility

The restricted experiment reuses **pointer-free** storage only (byte buffers,
scalar records). Such storage is never scanned by the collector, so reusing it
cannot hide or resurrect a pointer, and the collector's view of live pointers
is unchanged. Reuse is a reset at the next region creation; nothing is freed,
so a panic, early return or defer leaves storage to the collector.

Pointer-containing regions are declined (`pointer_containing_region`). Reusing
them would require a typed slab whose element type has the same pointer layout
(so the collector scans it exactly) and a zeroing pass before reuse so stale
pointers do not retain garbage or violate zero-initialisation. No pointer is
ever placed in unscanned byte storage, and no manual allocator is introduced.
That strategy is a separate research item (see the decision record).

### 12.4 Native region events

`pkg/nativeshadow` carries logical region identities and generations
(`RegionCreate`, `RegionAllocate`, `RegionBorrow`, `RegionEscape`,
`RegionDropAlias`, `RegionAccess`, `RegionReset`, `RegionRelease`; events
`region_create|allocate|borrow|escape|reset|release`). Each dynamic region has an
identity and a generation; members record the generation they were allocated in.
Release and reset are logical: members become released, so any later access
through a surviving child is reported.

Detected failure classes (each exercised by a seeded invalid sequence in
`pkg/nativeshadow/region_test.go`): `region_access_after_release` (including
access after reuse by a later generation), `region_reuse_outstanding_reference`
(reset or release while a recorded escape alias is outstanding),
`region_incorrect_membership` (access through another region, joining a released
region, or a member also borrowed), `region_duplicate_release`,
`region_accumulation` (more live regions of one plan than the limit) and
`region_outstanding` (never released at exit). As with every native result, an
observed-clean run covers only the paths executed and never discharges a static
obligation. Source instrumentation emits them for region plans:
`golife run -shadow=native -plan=regions` plans every member of an eligible
iteration cohort with one region identity (the instrumented program declares
membership with `MapRegion`; the tracker derives create, allocate, release and
reset events and generations from the plan's own allocations and releases).
Seeded incorrect region plans are `-plan-mutate=early` (members released before
their last use) and `-plan-mutate=force` (a region forced over a loop whose
alias survives the back edge); both are reported as
`region_access_after_release` (`TestNativeVerifiesRegionPlans`). Region
verification covers byte-buffer cohorts in the supported instrumentation subset.
### 12.5 Restricted region reuse (`golife reuse -regions`)

The first region transformation reuses pointer-free storage for an **iteration
cohort**: two or more `make([]byte, n)` allocations in one loop body that the
region analysis found eligible (confined to the iteration, no escape, every
member pointer-free). Instead of one retained buffer per allocation, the loop
gets one slab; each allocation is carved from it (`slab[off:off+m:off+m]`), the
offset is reset at the start of every iteration, and carved storage is zeroed
unless the next statement fully overwrites it. The slab grows by replacement
(earlier carvings of the same iteration stay valid on the old slab), is bounded
by the same `MaxRetain` as individual reuse, and any length outside the bound
falls back to a plain `make`. Everything else keeps ordinary allocation, and the
collector is untouched: nothing is freed and no pointer is ever stored in the slab.

While adding this, the individual transformation was found to share one retained
buffer between *all* rewritten allocations of a loop, which makes two buffers in
one loop alias. Every non-cohort site now gets its own storage variable (a
regression test covers both paths).

Every member of a cohort needs the shared ownership decision (§9.2). One open member
declines the cohort; the others may still get a buffer each, if their own plans allow
it. A single region is reported and never rewritten.

### 12.6 Retention hazards and evaluation

A loop that overwrites map entries or slots of a holder allocated outside the
loop with fresh in-loop allocations is reported as `slot_replacement`: closure
and lifetime safety can be proven while bounded retention and reclamation
progress stay `unknown`, because a region-wide release would keep every
historical value. Evaluation and the investment decision are in
`bench/RESULTS-regions.md`.

### 12.7 Dependency scope

`golife regions` accepts the same scope flags as `golife analyse` (`-scope`, `-include`, `-max-functions`), so regions can be inferred through dependency bodies. Allocations the runtime makes on behalf of `reflect` (`growslice`, map writes) have no SSA allocation site and are not modelled as region members; `bench/RESULTS-regions.md` section 2 quantifies what that hides on the JSON holdout.

## 13. Ownership-aware append analysis (issue #75)

`golife appends` reports how the backing storage behind a growing slice
evolves. It analyses and reports only: it rewrites nothing and nothing is
deallocated. Fixtures: `testdata/appendgen`; behaviour tests:
`internal/appendgen/appendgen_test.go`.

### 13.1 What is modelled

- **Generations are separate from headers.** A generation is one backing
  allocation (`make`, a literal, or the allocation made by a replacing
  append); slice headers are the values that refer to generations.
- **In place, replacing, or unknown.** Length and capacity are tracked when
  constant (`make([]T, 0, 8)`, literals, nil). `append` within a known
  capacity keeps the generation (`append_in_place`); a known overflow, or
  growth from nil/empty capacity, creates a new one
  (`append_replaces_storage`); everything else keeps **both** possibilities
  (`append_may_replace_storage`: the new generation and every operand
  generation). Growth is never assumed to always or never reallocate.
- **Loop-carried ownership.** An append in a loop is one abstract generation
  standing for an unbounded number of dynamic ones; a `Previous` edge to
  itself marks it `loop_carried` (the widening that keeps the state finite).
  Supported subset: a slice variable carried through a loop-header phi.
  A header redefined by the back edge is a new value, so it is not a surviving
  alias of the generation grown in the previous iteration.
- **Previous generation fate.** For a replacing or may-replace append:
  `previous_generation_dead` (no header uses the old storage afterwards),
  `previous_generation_retained` (a header, reslice or merge of it, including
  the header an operand was resliced from, touches the storage after the
  append) or `previous_generation_escaped` (published before or after it).
  Surviving aliases are listed. A use in a call counts as non-retaining only
  when the callee's effect summary says the parameter is not retained,
  spawned, sent, captured, returned or stored.
- **Observable capacity.** `cap()` of the operand, its aliases or the result
  chain is `capacity_observable`; a result that leaves the function is
  `result_escapes` (the caller can append to it and observe aliasing).
- **Overlap.** `append(x, x...)` and `append(x[:0], x[2:]...)` are reported
  `source_overlaps_destination`; no reuse or preallocation strategy is
  eligible for them.
- **Strategies (reported, never applied).** `capacity_preallocation` (A),
  `growth_reuse` (B) and `generation_retirement` (C, record only). Each has
  explicit blockers. `bounded_rotation` (D) is a research extension and is
  never eligible. Preallocation additionally needs a growth bound, which no
  loop currently establishes, so it is blocked by `growth_bound_unknown`.

### 13.2 What is declined

- Slices shared through a closure or an address-taken variable (the value is
  reached through a load, so its generation is unknown): never eligible,
  `generation_overlap_unknown`.
- Parameters and call results: `borrowed` or `unknown` ownership, never
  exclusive, so no reuse or retirement.
- Lengths and capacities that are not constants stay unknown; there is no
  symbolic reasoning, so an append after `make([]T, n)` is always
  `may_replace`.
- Reflection, `slices.Grow`, `slices.Clip`, `clear` and other helpers are not
  modelled; their results are unknown generations.
- Aliases held by untracked code (other packages without summaries, other
  goroutines) are only seen through a call's summary: a call without a
  known summary is treated as an escape.

### 13.3 Native observation of storage generations

`golife run -shadow=native` follows `x = append(x, ...)` on a variable and
reports what the append did, independently of the static class: `append_in_place`,
`append_grow` and `generation_replace` (naming the generation it replaced).
A replaced generation is `superseded`: surviving headers may keep using it
without a violation, and it is not an outstanding release. Allocations now
register the whole backing array (capacity), so an empty slice made with
capacity and an append within capacity resolve to the same identity.

`-plan=generations` validates the analysis' claims. A site's class is checked
against what happened (`append_class_mismatch`), and where the analysis finds
the previous generation dead the replaced generation is retired
(`generation_retire`) only if the append moved storage. The first access
through a surviving header after a retirement is a `use_after_free`.
Seeded incorrect plans: `-plan-mutate=retire` (every replacing append's
previous generation claimed dead, ignoring surviving aliases) and
`retire-always` (also retires after in-place appends: a wrong in-place
assumption). Fixtures: `testdata/native_append`.

Limits: only `x = append(x, ...)` with the same plain variable on both sides
is observed; every other append is reported as a gap
(`append: storage generation not tracked`, `testdata/adversarial_gaps/append_shape`).
Appends on a variable captured by another goroutine are observed but replacement
of storage another goroutine can still reach is not separately diagnosed.
Plans are matched by source line, so a line with two appends is observed but
not planned. A returned slice is not released by the callee, so a generation
ownership move through `return` is not validated natively.

### 13.4 Growth-storage reuse (`golife reuse -growth`)

The first automatic growth optimisation is Strategy B at loop scope: a
`var buf []byte` declared in a loop body and grown only by
`buf = append(buf, ...)` becomes one variable retained across iterations,
declared before the loop (so it belongs to one call of the enclosing
function), reset with `buf = buf[:0]` at the point of the original
declaration, and dropped when its capacity exceeds the retention bound
(`-max-retain`, default 1 MiB). All references are renamed, so an early
`continue`, `break` or `return` needs no write-back. Nothing is freed; the
collector is retained.

Lifetime eligibility comes from `golife appends` (the previous generation
is dead, the grown slice does not escape, capacity is not observed, the
storage is exclusive); the backend then adds its own checks. A buffer is
rejected when it is: read by
an `append` argument (`append(buf, buf...)`); captured by a function
literal; stored, returned, sent, converted other than `string(buf)`, or
passed to a callee that may retain it; **or when any use can observe what
reuse changes**: `cap(buf)`, comparison with `nil`, or a reslice with an
explicit upper bound (`buf[:n]` may expose stale bytes beyond the length).
The same strict rules apply inside callees the buffer is passed to
(`calleeObservesCap` in `internal/reuse/growth_test.go` shows a program whose
output changes if they are dropped).

What is preserved: contents, length, `string(buf)`, `range`, indexing and
the single evaluation of every expression, because only the declaration and
the name change. What is deliberately not preserved, because it is rejected
when observable: capacity, nil-ness of the empty buffer after the first
iteration.

Not covered: element types other than `byte`; buffers not declared in a loop
body (function-scope accumulators, buffers returned to callers); `make`
with a capacity; methods and function values as callees; cross-call reuse
(it would need shared state and a concurrency argument). Strategy A
(capacity preallocation) is never applied: no loop establishes a growth
bound, and preallocation changes capacity and aliasing a caller can observe.
Strategy C is record only; Strategy D is never eligible.

Growth reuse replaces the appends `x = append(x, ...)` of one variable. Another append
to the same buffer that the rewrite does not replace declines the site
(`append_outside_rewrite`), and so does an open fact of the shared decision (§9.2).

## 14. Persistent slot ownership (issue #76)

`golife slots` analyses stores into container slots: `c.slots[i] = v`, map updates and deletes, where the element is a slice. The analysis itself rewrites and deallocates nothing; the rewrite (§14.2) is switched off. A store or reader is classed concurrent if it is reachable from a `go` statement, **or if any function value that may reach it is not just called synchronously or passed to an analysed callee that only calls it** (`sync.WaitGroup.Go`, `time.AfterFunc`, `context.AfterFunc`, errgroup, stored or sent function values, method values). A container, its owner type, or a pointer to one of its slots converted to an interface or `unsafe.Pointer` blocks reuse (`container_reaches_reflect_or_unsafe`); `runtime.KeepAlive` is exempt. Every replacing store into a container must be a fresh allocation owned by the analysis; one foreign store, or a whole-container assignment from another value, blocks every site of the container (`container_holds_foreign_storage`).

A container is a struct field or a package-level variable, identified by type and field name. **Fixed-size arrays are the supported subset**; slices (unknown slot count) and maps (unbounded identity) are recorded and blocked as `unbounded_slot_identity`. A store is eligible for per-slot reuse only if the stored value is a fresh allocation (`make`, `append(nil, ...)`) with no surviving reference, and every reader of the container, in the whole analysed program, is read-only and non-retaining. Readers are classified as read-only, returned alias, retained, published or unknown; one returned, retained, published or unknown reader blocks every store to that container, because the old value may survive through it. A reader in the same function whose value is used after the store (a surviving reader or interior alias) blocks the store. Capacity observation, a stored value that is not owned (`stored_value_borrowed`), pointer-containing elements, a container that escapes (its address or slice leaves) or is copied by value (the copy holds the same headers) also block.

Concurrency: a store or reader reachable from a `go` statement (or any `go` with an unresolved target) blocks (`concurrent_access_possible`). Locks are recorded (`lock_protected`) but do not make a reader's lifetime bounded: a mutex protects retrieval of the header, not later use of the backing array, so a returning reader blocks the store even when both sides lock, and a reader that copies out under the lock does not. Channel ownership transfer, single-owner workers and immutable snapshots are not modelled; arbitrary lock-free readers and atomic publication stay unsupported.

Not modelled: reflection and `unsafe` access to the container, struct copies through interfaces, containers reached only through dependency code (use `-scope`), values stored through a callee (`put(c, x)` where `put` does the store is analysed at the store, with the stored value borrowed from its parameter), and element types other than slices. An eviction (store of nil or map delete) is reported as an event with no reusable storage.

### 14.1 Native slot events (`golife run -shadow=native -plan=slots`)

The instrumenter observes the stores the analysis found (`container[i] = v`, one per line) and the statements that read a slot into a variable (`old := c.slots[i]`, or `x := c.Get(i)` for a function whose result is slot content). A store records `entry_create`, `entry_replace`, `entry_evict` and, when the plan claims the previous value dead, `entry_retire`; `entry_reuse` is recorded when the new value occupies the previous storage. Dynamic slot identity is the root plus the index, with an entry generation per slot. The value a slot owns is not the storing function's release obligation and is not outstanding at exit. A variable filled from a slot read is a tracked alias, so any later access through it after a retirement is reported as `use_after_free`.

`-plan-mutate=retire` seeds an incorrect plan that retires every replaced value whatever the analysis found; the fixtures in `testdata/native_slots` show it caught for a value read before the store, a returned alias, a lock-protected getter, a goroutine reader and a borrowed input the caller still owns.

Not covered: reads that do not assign to a variable (an argument `use(c.slots[i])` is a read of the slot, not a held alias), stores of several slots on one line, stores through a callee that is not the container's own method, keys of a map, and slot writes by uninstrumented code. A reader that reads the old value into a field or global is not followed. The instrumented build is not behaviour preserving in panic ordering: the index is evaluated once into a temporary and the old value loaded before the store.

### 14.2 Per-slot reuse (`-slots`): switched off

**`-slots` rewrites nothing.** Five review rounds each found valid programs whose output
it changed, with a new cause every time, and `docs/audit/decision.md` §6 stops a flag in
that case. `golife reuse` and `alloy` accept the flag, decline every slot store as
`strategy_disabled`, and say so on stderr, in the JSON report and in the decision record.
The exit status and the other strategies do not change. `golife slots` still reports what
the analysis finds; "eligible" there is not a statement that a rewrite is safe.

`ALLOY_UNSAFE_SLOTS=1` turns the rewrite on for verification. Do not use its output.
The rest of this section describes that code.

A `d := make([]byte, n)` stored as `X[i] = d` into a fixed-size array slot, where `golife slots` finds the store eligible, reuses the slot's previous storage when it is large enough (`cap(old) >= n`) and no larger than the retention bound (`-max-retain`, default 1 MiB, per slot), and otherwise allocates as before. The slot analysis is the only authority (there is no legacy engine). The value is zeroed unless the only statement between the allocation and the store is a `copy(d, src)` of `len(src)` bytes. Between the allocation and the store only a builtin `copy` between two plain variables is allowed; any other call or statement declines the site, because a recovered panic there would leave the previous entry corrupted. A reused slot keeps the capacity of a fresh `make` (`cap == len`), so a slot is reusable only by a value no longer than the previous one. The peek of the container is guarded by a nil check on every pointer link, including embedded pointers.

Preserved: contents, length, nil-ness (a zero-length value is never a nil slice), the panic for a negative length and the panic for an out-of-range index, with the original order (the previous value is peeked only when the index is in range). Not preserved, and so rejected when observable: capacity of slot values and of the new value, identity of the previous storage.

Retained capacity per slot is at most the bound, so a full cache holds at most slots times the bound, independent of the number of replacements; a larger value is allocated normally and its storage is dropped at the next replacement. Elements other than `byte`, slice and map containers, a length that is not a simple expression, an index that is not a local variable or constant, and values built by statements other than the copy and calls are not rewritten.

Between the allocation and the store only a `copy` into the new value is allowed
(`slot_may_move`). Files with a `//line` directive decline (`line_directive`). Any use of
package `unsafe` in the analysed packages, functions included, declines
(`holder_reaches_reflect_or_unsafe`). Test files count, and so do functions that nothing
calls. A container in a library declines unless a program that uses it is loaded.

## 15. Typed reuse for pointer-containing aggregates (issue #78, `golife reuse -typed`)

`golife reuse -typed` resets a typed allocation by assignment instead of
reallocating it: a struct (`&T{}`, `new(T)`, `var x T`) or `make([]T, n)` of a
pointer-containing `T` in a loop body. Lifetime eligibility comes from
`golife reclaim`'s typed plans (plan engine only); the reset obligation comes
from `internal/typedreset`.

- **Reset.** Every field is zeroed by assigning the original literal. Slice
  fields the loop only reads by length, range or index keep their backing array
  (cleared over full capacity when the iteration ends). Typed slices are cleared over the used prefix,
  resliced with a 3-index expression so capacity equals a fresh `make`, bounded
  by the retention limit, and released after the loop. Maps, channels, locks,
  `sync/atomic`, `unsafe.Pointer`, finalized types and type parameters are
  declined.
- **GC visibility.** The output is ordinary typed Go. No pointer is hidden in
  unscanned memory and write barriers and type metadata are unchanged.
- **Stack filter.** With `-stack-filter` (default true; `-typed-escape` is its old name) a record the compiler
  already keeps off the heap is skipped, so only benefit beyond stock Go is
  claimed. `-stack-filter=false` transforms it too and exists for testing.
- **Retention.** The retained storage is cleared when each iteration ends
  (RT-001, §9 gives the contract and its edges). `MaxRetain` limits each
  retained array.
- **`-trust-decoders`.** A record passed as the destination of a
  standard-library decoder (`encoding/json`, `xml`, `gob`) is accepted only on
  the assumption `decoder_no_retain`: the decoder does not retain the
  destination or its parts beyond the call. This rests on observed behaviour of
  undocumented standard-library internals, not on a documented contract, and no
  layer checks it. Types with their own `UnmarshalJSON`-style methods are
  declined even with the flag. Without the flag a decode destination is
  declined.
- **Callees.** A record passed by pointer to a function in scope is classified
  by that function's field uses; a callee that keeps a slice field or observes
  its nil-ness stops the field being kept.
- **Evidence.** Generated rewrites are compared with the original on the same
  inputs (`TestTypedReusePreservesBehaviour`) and seven injected faults are
  detected by differential execution (`TestSeededTypedFaultsAreDetected`).
  Native shadow observes typed records through the reclaim plan
  (`TestNativeVerifiesTypedPlans`); typed slices are outside that plan and
  are checked only by differential execution (`bench/RESULTS-typed.md`).
- **Not covered.** Records declared in the loop body's scope with
  `-stack-filter=false`, records with finalizers, `weak` or `AddCleanup`,
  pointer comparison of the reused record, method values and goroutine or
  deferred-closure capture are declined.
- **Shared decision.** A record is reused only with the shared ownership decision
  (§9.2). A reference to the record that is stored in memory reached from the record,
  as in `r.next = r` or `r.child.parent = r`, also in a callee, declines it
  (`stored_in_followed_memory`), even if nothing outlives the iteration. Keeping a child
  of the record is allowed. The array of a slice field is kept only if a decision of its
  own authorises that.

## 16. Provenance, attribution, dependency reports and the summary cache

- **`golife provenance`** (issue #77) lists decode and reflection creation
  sites with their destination field trees. It reports and never rewrites.
  Evidence labels (`profile`, `profile+heap_walk`) are kept on every row so a
  language-defined fact is distinguishable from a toolchain observation.
  `-profile` joins an exact allocation profile; allocations the runtime makes
  for reflection (`growslice`, map writes) have no SSA site and are not modelled.
- **Implicit allocations** (issue #147). `golife coverage` and `alloy
  suggest` attribute closures, boxing, append growth and other implicit
  operations. They are never analysed or eligible. A line-level join cannot
  separate one from an analysed site on the same line, and escape status is
  `unverified` wherever the compiler says nothing
  (`docs/research/implicit-allocations-147/`).
- **`golife attribute`** groups an allocation profile by class, module,
  package, function and source location. It accepts any pprof profile; a
  profile whose sampling period is not 1 is not exact (three default-rate
  profiles of one program gave 4,370, 41,432 and 70,482 objects, audit
  PERF-004) and is reported with a warning, but no interval. In site joins
  (`coverage`, `suggest`) pprof's `F[...]` matches SSA's `F[int]`; a function
  instantiated with several types has one profile name, so its samples are
  ambiguous and counted for no site.
- **`golife depreport`** reports where each allocation would be reclaimed
  (caller, dependency, cross-boundary, contract) and how far each gets. It is
  built on the same analysis as `analyse`, so it carries the same limits.
- **Summary cache** (`golife summaries -cache=default`): per-package effect
  summaries are computed bottom-up and reused across runs, keyed by tool
  version, `effects.RuleVersion` (currently `effects/3`), the contract
  configuration and package inputs. A change to `internal/effects` that can
  alter any summary must bump `RuleVersion`. Cache invalidation correctness
  was not exercised by the audit.
- **Paths in reports.** JSON ids, positions and messages name files relative
  to the module of the first analysed package (BASE-006). Files outside it
  (dependencies, the standard library, other workspace modules) stay
  absolute, as do text output, `golife reuse`'s `overlay` and the
  `files[].path` of `alloy analyse` and `alloy diff`, which are meant to be
  opened. Source text is never rewritten: diffs, and the output of programs
  `golife` runs, can still contain absolute paths, so `alloy diff` output
  differs between checkouts when run from outside them. A path is recognised
  as the module root at the start of a token followed by a `.go` file name
  without spaces. `alloy explain -site` accepts either form. `coverage
  -native-plans` credits an absolute allocation ID as before, and a relative
  one only when the report's `source_sha256` matches the source of that
  package and its imports. The hash covers compiled Go files and each `go`
  directive; assembly, C sources and headers are not hashed, so a change to
  only those still matches.

## 17. What the verification labels mean

- **`model_checked`**: the independent bounded model found no violation for its
  own release of the object at the allocating function's scope end, with the
  checker sound and complete within its bounds. It does not check the
  analyser's release point. A candidate whose release is elsewhere reports
  `model_scope_end_only`. The model has no replace, publish or reuse operation
  and never validates a storage generation, so it says nothing about reuse.
  Of 1041 candidate sites in the generated audit corpus, 8 (0.8%) were
  `model_checked`; any call outside the root package is unsupported.
- **`internal/check`** re-derives release placement and shapes from the
  analyser's own SSA graph, trace and effect summaries. An access, escape or
  alias that `internal/flow` misses is missed by the check too, so "analyser
  and checker agree" is one opinion, not two.
- **`properties: proven`** (`lifetime_safety`, `ownership_closure`,
  `bounded_retention`, `reclamation_progress`) is relative to the modelled
  subset. It is not a proof. The headline `cmd/demo` has no `model_checked`
  site and no native-validated plan.
- **Release points count synchronous callee reads** as accesses at the call
  (`call_use`). Accesses by a callee reached through a deferred call are
  covered only by the `deferred_use` blocker. A synchronous callee that spawns
  a goroutine, or captures the value in a spawned closure, is declined with
  `spawn_in_sync_callee`, even when the spawn is joined.
- **`WaitGroup` join.** The `Done` must be executed by the spawned child
  through its own parameter, exactly once on every return path, after its last
  access. The group must cover exactly one goroutine, with the spawn and `Add`
  outside loops. A parent-issued `Done`, a `Done` in a helper, or a shared group
  fails closed.
- **Frontend cells.** Captured-variable cells in the model frontend produce
  spurious `release_with_aliases` (fails closed).
- **Opt-in assumptions** (`-trust-io-contract`, `-trust-decoders`,
  `-contracts`) are reported per site and cannot be challenged by any layer.
  `reuse` names the conditional count in its header and marks each site
  `conditional:true`. `coverage -transform` follows the plan engine and
  counts assumption-dependent sites separately
  (`automatically_optimised_with_assumptions`).
- **Trusted assumptions (#121).** Each has a named source:
  `io_no_retain` (`io.Reader`/`io.Writer` documentation),
  `decoder_no_retain` (observed standard-library behaviour) and
  `external_contract` (the `source` in the `-contracts` file or the audited
  table), including a contract reached through a callee. No transforming
  command accepts `external_contract`.
  - The io contract is declined when a `Read` or `Write` method outside the
    standard library may keep its slice. Either name declines calls to both,
    because one can hand its slice to the other (`io.TeeReader`). Methods are
    matched by name and signature, so an unrelated retaining method also
    declines. Methods with no built body are not seen: dependencies that were
    not loaded, and **packages of your own module that the pattern does not
    match**, even when an analysed package imports them (use `./...`).
    Standard-library implementations and code loaded at run time are not seen
    either.
  - The growth transform's check is stricter than the analyser's: it also
    counts a method that only forwards through an interface as retaining, so
    such a program loses the assumption there (precision only).
  - `bufio.ScanBytes` has no contract: its token aliases the argument.
  - Decoder sites are declined for types with `UnmarshalJSONFrom` or
    `UnmarshalXMLAttr` methods as well, and for `json/v2` calls with options.
  - **No runtime guard (deferred).** A guard at the call would see only that
    the call returned. A kept slice shows only through a later access, which
    the native tracker observes only in code it instruments and only on an
    executed path, so a clean guard is not independent evidence. The residual
    risk is a violating implementation outside what is listed above.
- **Evidence basis (#124, #126).** Each `analyse` site carries JSON
  `assurance {basis, independently_checked, pending, authorises_reclamation}`,
  and the report carries a `verification_summary`. `basis` is the first of
  these that applies:
  - `unknown`;
  - `conditional_on_trusted_assumptions`;
  - `bounded_verified`: the model checked the scope-end release, sound and
    complete with nothing unsupported;
  - `incomplete`: scope-end only;
  - `statically_inferred`: the analyser alone.

  The vocabulary also has three values that `analyse` never assigns:
  - `statically_established_in_model`, because every candidate still has
    pending checks;
  - `native_observed`, which only native reports use;
  - `unsupported`, because the unsupported state is carried by
    `verification` and the summary counts. This basis is explicitly
    unsupported (#121): read `verification` and `model_unsupported`.

  `authorises_reclamation` is always `false`. Text output qualifies
  `properties` with the basis and the number of pending obligations, marks
  every candidate, `*_candidate` strategy and `regions` line "(report only;
  nothing is freed)", and prints `unsupported=N (not verified)` and
  `violations discarded: N` for the model. A run with no sites prints
  `verdict=no_sites`, not a verification verdict.
- **Native and differential scope.** A clean native run prints "Analysis
  complete for this execution ... not a soundness result", and JSON carries
  `scope: "single_observed_execution"`. `run -shadow=model` qualifies
  `complete` as one shadow schedule. `verify -differential` counts model gaps
  and does not call a run with gaps, or with nothing compared, an agreement.
  `ok` stays true when there are model gaps but no violation, so a JSON
  consumer must read `verdict`: `agree`, `violations`, `incomplete_gaps` or
  `nothing_compared`. `violations` also covers discrepancies and takes
  precedence; an incomplete native run is `incomplete_gaps`.
- **`checker_accepted`** (JSON, `internal/depclass`) means the analyser's own
  checker accepted the release point. It has no independent check, so
  `independently_checked` is always `false`. **`proven_safe`** is a deprecated
  key with the same value. It is removed in the first tagged release.
- **`coverage` candidate ratio.** `candidate_site_coverage` includes the
  `candidate_assumption_dependent_sites`;
  `candidate_site_coverage_unconditional` leaves them out. The object and byte
  ratios do not make this split.

## 18. Audit decision

The #92 audit, including its closeout (2026-12-21), decided **Proceed with
restrictions**. Alloy's reuse transformations are an experiment with a
restricted supported subset, not a compiler backend. The analyser's
`candidate` release points have no consumer and are not independently
validated for cross-function plans. They must not be used to free memory.

The performance gate failed on 2026-12-24: 0 of 4 holdout workloads pass
([result](docs/research/119/README.md)). The decision is now **Reconsider**: no
further investment in transformations, and Alloy is treated as an analysis
tool.

- [Audit index](docs/audit/README.md)
- [Findings register](docs/audit/findings.md)
- [Remediation record](docs/audit/remediation.md)
- [Decision](docs/audit/decision.md): scope, kill criteria and disabled
  capabilities
- [Closeout](docs/audit/closeout/README.md)
- Follow-up work: issues #117 to #121
