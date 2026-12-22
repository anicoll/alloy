# Issue #171 A1: where each reuse strategy decides ownership today

Baseline `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64.
Nothing here changes a production decision. Line numbers are at the baseline.

> **New silent behaviour changes, all in `-slots`.** Six programs in
> `testdata/ownership171/` print `aaaa` with stock Go and `bbbb` after the
> rewrite. `golife reuse -slots` shows all six; `alloy build -optimise -slots`
> shows the first five. See section 3. They have four causes and none of them
> is covered by #170. The slot path is not fixed here.

## 1. Pipeline

Both commands run the same passes; neither shares the driver code.

| Step | `golife reuse` | `alloy analyse`, `diff`, `build/test -optimise` |
|---|---|---|
| Shared graph, summaries, site list | `cmd/golife/reuse.go:130` | `cmd/alloy/preview.go:108` (`buildPreview`) |
| Lifetime report | `:131` | `:109` |
| Plans (bytes, typed) | `:162` | `:110` |
| Regions, appends, slots | `:134`, `:164`, `:167` | `:125`, `:129`, `:132` |
| Rewrite | `:173` `reuse.Transform` | `:159` `reuse.Transform` |
| "Analyser says" column | `:183`, map keyed by position string | `:166`, the same map again |

`build` and `test` write the rewritten files to a private overlay
(`cmd/alloy/build.go`, `runBuildTest`). A decline leaves the stock source.

What is shared: `flow.Graph`, `effects.Summaries` and the allocation list
(`internal/analysis`). What is recomputed: every classification of a use.
Six pieces of code answer "what does this instruction do with a reference?":

| Classifier | Code | Follows callees by |
|---|---|---|
| flow trace | `internal/flow/trace.go:277` `step`, `:584` `stepCall`, `:425` `stepStore` | entering bodies (deep) or recording edges (local) |
| iteration confinement | `internal/iterlife/iterlife.go:295` `use`, `:464` `call`, `:386` `boxed` | effect summaries |
| append generations | `internal/appendgen/uses.go:34` `classify` | effect summaries |
| slots | `internal/slotgen/analyse.go:774` `classify`, `:480` `containerUse` | effect summaries |
| regions | `internal/region/pointsto.go:649` `step`, `:808` `call` | its own summaries (`freshInfo`, `:174`) |
| rewrite backend | `internal/reuse/reuse.go:783` `checkUses`, `:830` `useOK`, `:927` `callArgOK`, `:1079` `paramSafe`; `internal/reuse/typed.go:605` `fieldUses` | the callee's syntax |

`effects` itself runs the flow trace in local mode
(`internal/effects/effects.go:152` `computeOne`, `:352` `traceParam`), so it is
not a seventh classifier. The deep trace of every allocation is computed in
`internal/lifetime/lifetime.go:278` `analyseSite`, used for the release
candidate, and then dropped. No rewrite reads it.

## 2. One accepted and one rejected allocation per strategy

(a) finds aliases, (b) summarises calls, (c) records retention, (d) decides,
(e) emits. Every pair was run with `golife reuse` and `alloy analyse` (same
sites, same answers) and built with `alloy build -optimise`; output equalled
stock in each case.

### Bytes (default flags)

| | Accepted | Rejected |
|---|---|---|
| Site | `research120/cohort_key/main.go:15:12` (`b`) | same file `:14:12` (`a`) |
| Answer | rewritten | `unknown_call_effect/callee_retains`: `remember` may retain parameter 0 |

- (a) `iterlife.go:219` `add`, from `:295` `use`
- (b) `iterlife.go:497` `userCall` reads `effects.Summaries`; then audited names
  and the io contract
- (c) `iterlife.go:228` `reject`
- (d) `iterlife.go:164` `Analyse` → `lifetime.go:278` → `reclaim.go:307`
  `FromSiteWith` → `reuse.go:1139` `planEligible`, `:1160` `planEligibleOne`
- backend's own gates: shape in `transformFile`, `reuse.go:1290`
  `reentryReason`, `:63` `stackKept`
- (e) `reuse.go:566` and `:576`

`lifetime.go:278` tries the release candidate first and `iterlife` second. If
`iterlife` accepts, the deep trace's blockers are not consulted and not reported.

### Growth (`-growth`)

| | Accepted | Rejected |
|---|---|---|
| Site | `growth_loop/main.go:18:7` | `research120/growth_key/main.go:11:7` |
| Answer | rewritten | `callee remember may retain the buffer` |

- (a) `appendgen/uses.go:130` `collect`; and by name, `growth.go:132` `growthUses`
- (b) `appendgen/uses.go:34`; and again from syntax, `reuse.go:927`, `:1079`
- (c) `appendgen/uses.go:258` `decide` (`ResultEscapes`, `Previous*`); the
  backend returns a string
- (d) both must agree: `growth.go:84` calls the syntax check first, then
  `:192` `growthPlanEligible`
- (e) `growth.go:111`, `:115`, `:120`

The site is reported at the variable declaration, the analysis at the append.
Nothing carries an allocation ID between them.

### Slots (`-slots`)

| | Accepted | Rejected |
|---|---|---|
| Site | `slot_reuse/main.go:10:11` | `slot_reuse/main.go:27:11`, reported at `:29:2` |
| Answer | rewritten | `reader_returns_alias` |

- (a) `slotgen/analyse.go:326` `container` (name of struct type and field),
  `:878` `uses`
- (b) `:774` `classify`
- (c) `:909` `reader`, `:480` `containerUse`, `:593` `copies`, `:627` `reflectReach`
- (d) `:1026` `report`; then `reuse/slots.go:184` `slotPlanFor`, `:235` `slotBetween`
- (e) `reuse/slots.go:168`

### Typed (`-typed`)

| | Accepted | Rejected |
|---|---|---|
| Site | `typed_reuse/main.go:81:15` (record), `:55` (slice) | `research120/typed_key_callee/main.go:17:3` |
| Answer | rewritten | `callee_retains` |

- (a) to (c) as for bytes; type support in `reclaim.go:488` `applyTyped`
- (d) `typed.go:488` `typedEligible`, `:509`
- a second retention decision, for slice fields kept across iterations:
  `typed.go:551` `retainableFields`, `:605` `fieldUses`, `:663` `followCall`
- (e) `typed.go:260`, `:308`, `:336`, `:347`

### Regions (`-regions`)

| | Accepted | Rejected |
|---|---|---|
| Site | `region_cohort/main.go:23:12`, `:24:12` | `research120/cohort_key/main.go:14:12` |
| Answer | one slab | declined; its sibling `b` keeps its own buffer |

- (a) `region/pointsto.go:649`; (b) `:808`; (c) `:327` `escapeSet`
- (d) `region/regions.go:422` `assess`, `region/derive.go:35`; then
  `reuse.go:1242` `cohortOf`
- (e) `reuse.go:573`, `:576`

A member must also pass the bytes decision first. A region alone never
authorises, so region retention facts only choose between a slab and separate
buffers.

## 3. Replay of the #120 and #170 defects

"Before" is `fe4e68e` (the parent of #170), rebuilt and run. "Now" is the
baseline. Fixtures are in `testdata/research120`. Command:
`golife reuse FLAGS -out DIR -dir FIXTURE .`, then `go run -overlay`.
Empty diff means no rewrite was emitted.

| Finding | Fixture, flags | Stock → before | Now: strategy, open obligation, blocker | Diff now |
|---|---|---|---|---|
| F120-1 deep alias chain | `arch008_effects -slots` | `aaaa` → `bbbb` | slots; old value dead; `reader_retains` | none |
| | `default_chain` | `a` → `c` | bytes; no retention by callee; `callee_retains` (`keep`) | none |
| | `typed_chain -typed` | `1` → `0` | typed; same | none |
| | `cohort_chain -regions` | `a` → `c` | bytes; same, at `:24` | sibling `:25` only, output same |
| | `growth_chain -growth` | declined | growth; syntax check `callee keep may retain` | none |
| F120-2 pointer only as map key | `own004_slot -slots` | `a` → `b` | slots; `reader_retains` | none |
| | `default_key` | `abc 3` → panic | bytes; `callee_retains` (`remember`) | none |
| | `typed_key_callee`, `typed_key_field -typed` | `3` → `1` | typed; `callee_retains` | none |
| | `cohort_key -regions` | `3` → `1` | bytes; `callee_retains`, at `:14` | sibling `:15` only, output same |
| | `growth_key -growth` | declined | growth; syntax check | none |
| | `own004_typed -typed -typed-escape=false` | declined | typed; `unmodelled_use` (`MapUpdate`) | none |
| F120-4 two releases on one path | `own003`, `golife analyse` | open | **still open**: candidate with `load_scalar` at `:10:12` and `exit` at the shared return | none, no backend reads releases |
| F120-5 appendgen cap | `arch008_appendgen`, `golife appends` | `long`: `append_in_place` | `append_may_replace_storage`; no strategy eligible (`storage_not_exclusive`) | none |
| F120-7 engines disagree | `arch008_effects`, `own004_slot` | lifetime `store_escape`, slotgen eligible | slotgen declines; the cross-check is still missing (section 4) | none |
| #170 repeated argument | `dup_arg` | `a` → `c` | bytes; `callee_retains` (`outer`) | none |
| #170 slot array address | `slot_fieldaddr -slots` | `aaaa` → `bbbb` | slots; `container_escapes` | none |
| #170 region round caps | no fixture in the repository | not reproduced | the loops now run to a fixpoint or discard their results | n/a |

For the region caps I tried pass-through chains up to 12 calls deep. The old
binary reported fewer eligible regions than the new one (0 against 3) and I
found no unsafe rewrite; members also have to pass the bytes decision.

### Publication of a slot address: new defects

`testdata/ownership171`, `-slots`, stock `aaaa`, rewritten `bbbb`:

| Fixture | Old value stays reachable through | Cause |
|---|---|---|
| `slot_elemaddr_store` | `sink = &c.slots[0]` | `containerUse` skips `IndexAddr` (`slotgen/analyse.go:513`) and `scan` sees a reader only when the load is directly from an `IndexAddr` |
| `slot_elemaddr_arg` | `rd(&c.slots[0])` | the same |
| `slot_global_addr` | `rd(&slots)`, a package-level array | `containerUse` is called for `FieldAddr` only (`:448`), never for a global |
| `slot_global_copy` | `snap := slots` | the same |
| `slot_convert` | `(*view)(c).slots[0]`, where `type view cache` | the container is identified by type name (`fieldKey`) |
| `slot_open_world` | a method that nothing in the loaded package calls | functions not reached from the package's functions are not scanned; `golife reuse -slots ./lib` |

The last cause also makes a passing in-package test fail under
`alloy test -optimise -slots`: `_test.go` files are not loaded, so a method
used only there is not scanned.

In every case the backend's own checks accept the site and the analyser prints
`store_escape` beside `TRANSFORMED`.

## 4. Disagreements between engines

Produced by `internal/ownership/compare` (nothing in production imports it):

```
ALLOY_OWNERSHIP_ALL=1 ALLOY_OWNERSHIP_OUT=$PWD/docs/research/171/disagreements.txt \
  go test -count=1 ./internal/ownership/compare -run TestDisagreements -v
```

It asks each engine about each heap allocation and each growing append in 341
development programs (`testdata`, `internal/reuse/testdata`; not `bench`, not
`challenge172`). `reuse-ast` is the backend told that every analysis said yes,
so it shows what the backend alone would stop. Strategies run one at a time,
with no trust flags and without the compiler stack filter. The run takes about
four minutes on the shared 4-CPU machine. Without `ALLOY_OWNERSHIP_ALL=1` the
test covers only the retention fixtures (about 20 s).

1580 allocations, 559 with at least one engine accepting what another does not,
117 rewritten (bytes 55, typed 23, slots 23, regions 18, growth 16; a region
member also counts as bytes). All 559 rows are in
[disagreements.txt](disagreements.txt). A row can fall in several classes:

| Class | Rows | Meaning |
|---|---|---|
| flow accepts, effects sees `captured` (174), `passed_to_go` (24), `returned` (23), `callee_unknown` (3) | 224 | flow records captures, returns and spawns as facts, not as blockers. "No blocker" does not mean "nobody else holds it" |
| effects accepts, flow has a blocker | 0 | |
| slotgen accepts, flow has the slot store as `store_escape` | 32 | expected: only the slot analysis can answer for that store. **5 of the 23 rewritten ones are the defects above** (the sixth needs the library loaded alone) |
| region accepts, flow has a blocker | 54 | mostly `store_escape` into an address-taken local, which flow does not model; region answers for the closed group |
| iterlife accepts, flow has a blocker | 37 | the source of `append(dst, b...)` (30); a library call, io call or decoder (6), audited or conditional on a contract; a value stored into the record's own aggregate (1) |
| iterlife declines, flow has no blocker | 16 | loop-carried (7), closure (6), goroutine (3). Flow has no notion of an iteration |
| appendgen declines, flow has no blocker | 17 | capacity, overlap, borrowed operand, previous generation |
| appendgen accepts, flow has `append_may_replace` | 4 | the append is the operation itself |
| region declines, flow has no blocker | 5 | returned, goroutine, closure, loop-carried |
| iterlife and region differ | 7 | child stored in its parent (6); a child leaves, the record does not (1) |
| **backend alone accepts, the analysis declines** | 60 | the backend is not a second line of defence. Growth is the exception |
| backend declines, analysis accepts | 145 | re-entry (67), overlapping passes when forced (64), panic between make and store (7), shape (7) |

Of the 117 rewritten allocations, 24 are rewritten while flow or effects holds
a blocker: the 23 slot stores and one `append(dst, b...)`
(`testdata/iterlife/main.go:175`). For the other 93 all fact sources agree.

Three more differences are not visible in the table:

- **String copies.** Flow follows `string(b)` as an alias. The five other
  classifiers treat it as a copy.
- **Stored addresses.** Only flow follows an address into a callee's load. The
  slot analysis looks for loads by shape, which is why it misses them.
- **Unknown summaries.** `appendgen` and `slotgen` refuse a summary that relies
  on a contract; `iterlife` accepts it as an assumption.
- **Reports.** The "analyser says" column joins on a position string, so typed,
  growth and declined slot sites show nothing, and generic instantiations
  overwrite each other.

## 5. Limits hit during analysis

| Limit | Result | Named? |
|---|---|---|
| deep trace, 20000 values (`flow/trace.go:160`) | blocker `analysis_limit_exceeded` | yes |
| `effects.ComputeAll`, 12 rounds (`effects.go:109`) | summaries stay unknown | no, reads as `callee_unknown` (F120-6) |
| `region` producer results | all discarded | no |
| `reuse` parameter check, depth 6 | declined | yes |
| `reuse` field check, depth 3 | field not kept | no |
