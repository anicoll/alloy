# Issue #120: flag profiles, seeded faults, mutation and scheduled CI

This continues [`baseline.md`](baseline.md) (Stage 1, hypotheses). It covers
the remaining acceptance criteria of #120. The evidence is differential: a
program's output under stock Go is compared with its output after the
rewrite. That comparison does not read the analyser's reasoning, so it is
independent of the analyser, though not of the generator's choice of shapes.

## 1. Harness defect found first

`CheckReuse` (`internal/audit/difftest/reuse.go`) read the number of
transformed sites from `golife reuse`'s summary line with the pattern
`(\d+) transformed, (\d+) rejected`. Since #124 (Dec 21) the line reads
`N transformed (M conditional on trusted assumptions), K rejected`, so the
pattern never matched, every run counted zero transformed sites, and the
function returned before building or running the rewritten program. From
#124 until this change, `TestLoopReuseSmoke` therefore compared nothing.
`CheckReuse` now reads `golife reuse -format json`. An unreadable report is a
harness error, and harness errors fail the test. The loop smoke also has a
positive control: it fails if no program was rewritten.

## 2. One generated family per enabled transformation

`internal/audit/difftest/genflags.go`. Each family is a frame that its
transformation accepts when the body is benign, plus one to four body
statements.

| Family | Flags | Shape |
|---|---|---|
| `bytes` | (default) | loop-local `make([]byte, L)` |
| `typed` | `-typed` | loop-local `&Node{}` with a slice and a string field, and a second record declared by value whose field array the rewrite may keep |
| `typedslices` | `-typed` | loop-local `make([]Rec, n)` |
| `growth` | `-growth` | loop-local `var g []byte` grown only by `append` |
| `regions` | `-regions` | three sibling buffers per iteration (a cohort) |
| `generics` | `-typed` | a generic function with two instantiations sharing one rewrite |
| `methodvalues` | (default) | a buffer passed through a bound method or method expression |
| `reflection` | (default) | a buffer read, kept or called through package `reflect` |
| `combined` | `-typed -growth -regions` | the shapes of `bytes`, `typed`, `typedslices`, `growth` and `regions` together: how the enabled strategies interact. In 3 of 4 seeds the typed values sit in an outer loop, since one pointer-containing member stops a cohort |

Two more families test slot reuse. Slot reuse is switched off (#171), and these
families are **for verification only**:

| Family | Flags | Shape |
|---|---|---|
| `slots` | `-slots` | `d := make; copy(d, in); c.slots[i] = d` in a method |
| `combinedslots` | `-slots` and those of `combined` | the frame of `combined` with a container of slots beside it. Its statements act on the container and on one plain buffer, because the other combinations are `combined`'s subject |

golife declines every slot site as `strategy_disabled` unless
`ALLOY_UNSAFE_SLOTS=1` is in its environment, with a fault seed too
(`TestFaultSeedsLeaveSlotsSwitchedOff`). `CheckReuse` sets that variable for
golife when, and only when, the flags contain `-slots`
(`TestOnlySlotFamiliesPermitSlots`), so it need not and must not be set for the
whole run. A golife from before the switch ignores it.
The test log, the campaign's `summary.md` and the scheduled run's summary and
issue report these two families apart, with a table and a total of their own. A
row that shows a slot rewrite in any other family is an error. A divergence in
them still fails a run.

`-typed` runs with `-typed-escape=false`. With the stack filter on, the
compiler keeps the generated `*Node` off the heap and nothing is rewritten.

A loop that calls through a method value or package `reflect` is declined by
the re-entry guard. Those two families therefore also place the feature after
the loop, on a buffer of its own, so that the loop beside it is rewritten.

Statements come from three pools: benign, near-miss (harmless, but close to a
retaining shape) and retaining. The shares of the last two rotate with the
seed: none, 70% retaining, 40% near-miss, then 20% and 30%. Length, offset,
growth count and iteration count vary too. The retaining pool holds the shapes
behind the #120 P0s (a nine-deep result alias chain, a pointer map key, a value
passed twice), global, slice, map, channel, closure, interface, goroutine,
deferred and loop-carried retention, and for slots every way found to read an
old slot value without naming the slot: the slot's address, a copy of the
array, a copy of the container, a converted container type and an accessor.

Some statements are about storage they allocate themselves, in a loop of their
own (`storageOf` in `genflags.go`). They hold the shapes behind the second set
of silent miscompiles that #171 and #172 confirmed on `main` at 8c13d33
(section 3):

| Shape | Families | Statements |
|---|---|---|
| Shadowed names: `d := make([]byte, len(d)); copy(d, d)`, where every byte must be zero | `bytes`; `regions` with a sibling buffer; `combined`; `typedslices` without the copy; `slots` with a parameter | the shadowed name in the length and the source, in the length only, in the source only; a package-level variable; a package-level `copy` that fills half of the buffer; the names the rewrite gives its own variables |
| A generic loop whose keeping instance no static call reaches, beside one that copies | `bytes`, `generics`, `growth`, `regions`: through an interface; `bytes`, `generics`: a func value; `methodvalues`: a method value; `reflection`, `generics`: named only as a type argument | byte buffers, growth, cohorts and, in `generics`, records. A method of the type argument that keeps the buffer is in `methodvalues` |
| Values that point back to the record: stored in the record or in its child, loaded and read an iteration later | `typed`, `combined`; `typedslices` for one element that refers to another | by a callee or in the loop; the record, one of its fields, an array in it, and the kept array of a slice field |
| Values moved through a memory cell that may be one of two: a store through a pointer to either, a load through a returned pointer | `bytes`, `growth`, `regions`, `combined`; `typed` for records | kept in a global, or carried across iterations in a local |

### Fixed shapes

golife declines a whole file for two reasons that these programs can meet: the
file holds a `//line` directive (`line_directive`), or it redeclares `make`,
`cap`, `clear` or `len`, which the rewrite uses. A generated program with such a
statement compares nothing, whatever else is in it. So no seed draws one
(`TestNoSeedDrawsAFixedShape`). The 13 statements are fixed cases, `fixedShapes`
in `genflags.go`:

| Shape | Families |
|---|---|
| Two loops with one `//line` position, of which one keeps, and that one reached through an interface or by a call | `bytes`, `growth`, `regions`, `typed` (2 each), `combined` (a buffer and a record) |
| Two slot stores with one `//line` position | `slots`, `combinedslots` |
| `make, cap, clear, len := ...` in a block of its own | `bytes` |

`TestFixedShapesKeepOutput` runs them on every test of the package, without a
seed. The output must stay the same whatever golife decides, so the cases still
guard if golife ever accepts such a file. Seven of the 13 fail with golife from
8c13d33. A scan of every other statement, alone in its frame, found none that is
declined for its whole file.

### Would a wrong reuse show?

A retained reference is read at the end of `main`. A variable that is
overwritten is read just before each overwrite. `TestRetainingStatementsAreObservable`
checks that this works. For each retaining statement it forces the declined
rewrite with a seeded fault and requires the output to change, and it requires
the same program without the seed to stay the same. For a statement that
only reads zeroed storage, the fault is the missing zeroing (`no_zero`, or
`no_buffer_clear` for a typed slice). It covers every
family and target, 499 programs, at 5 iterations, the fewest the generator
picks. 408 of them diverge when forced. The other 91 are listed in the test, which
checks the reason of each: 60 that the re-entry guard declines even when
seeded, 17 whose array is never reused, 12 in a file that golife declines for its
`//line` directive (the fixed shapes; no seed bypasses that check), and 2
closures that read the live slot, as stock Go does.
`TestObserveCasesCoverEveryStatement` prints these counts and fails if a family
draws from a pool that is not covered.
`TestHarmlessSlotStatementsKeepOutput` is the other direction: 13 harmless slot
statements must keep the output even when the rewrite is forced.

### Running it

`TestFlagProfiles` runs two seeds per family on every pull request, one benign
and one mostly retaining. It fails if a family has no program rewritten by its
own strategy, so a `regions` program rewritten only as plain buffers does not
count. The log lists the families of the enabled strategies first and those of
slot reuse under a heading of their own. With `ALLOY_DIFFTEST_FLAG_N` it runs more, and from 100 seeds up
`combined` and `combinedslots` must show each of their strategies. A divergence is minimised by
deleting body statements while the rewrite still differs.
`ALLOY_DIFFTEST_FLAG_FIXTURES` writes the original, the minimised program, both
outputs, the revision and the reproduction command.

A rewritten program that is still running at the time limit (10 s) is a
divergence too, because the stock program finished. It may be a hang, or a
machine too loaded to judge, so its row says `"timeout": true`, and the log and
the campaign summary count timeouts apart from differences in output. Both fail.
To tell them apart, run the reproduction command on an idle machine.

A comparison takes 2.3 to 3.0 CPU-seconds on the 4-CPU development machine,
depending on what else runs there. About 1.7 of them are golife, which loads the
standard library from source, and 0.25 each of the two builds. The program itself
runs for milliseconds, so the second repetition is free. The harness runs golife
and `go build` with `GOGC=off` (and a memory limit), which took a quarter
to a third off. The
generated programs run with Go's default settings, before and after the rewrite.

Go's test cache does not see the golife binary, so use `-count=1` locally.

### Seed sets

| Range | Use |
|---|---|
| 1 to 999,999 | development |
| 1,001,000 to 1,999,999 and 3,000,000 to 9,999,999 | the scheduled job, 1,000 apart, at most 250 seeds per family (`.github/scripts/scheduled-seeds.sh`) |
| 2,000,000 to 2,001,499 | the #120 fresh-seed evaluation below, run once; not used for any fix. No longer fresh |
| 10,000,000 and up | reserved for the #129 independent validation; never used here |

## 3. Defects found on `main` at 8c13d33

Everything in this section was found at 8c13d33 and is fixed by #171, which this
tree contains. The seeds below name programs of the generator at 5738be3. It
still drew the fixed shapes of section 2, so here the same seeds name other
programs.

### Slot reuse ignored other routes to the slot

`golife reuse -slots` overwrote a slot's old value while the program could still
reach it through the slot's address, a copied container, a converted container
type or an accessor that takes the address. The output changed silently. It was
reported by the ownership work (#171, #172). The first version of this generator
missed it, because no statement reached the slot by another route. Fifteen of the
19 container statements that were then added diverged on that revision without a
seeded fault, and so did 8 of 120 `slots` and `combined` programs.

Slot reuse is switched off (section 2). With `ALLOY_UNSAFE_SLOTS=1` the slot
analysis of this tree declines these statements.

### Shadowed names, unreached generic instances, values that point back, shared positions

These also changed the output silently, and most needed no flag or only `-typed`.
The ownership work confirmed them. This generator did not find them, because no
statement had the shape. Statements with the shapes were added, and the rewrite
at 8c13d33 got these wrong without a seeded fault:

| Shape | Family | First seed that found it |
|---|---|---|
| shadowed name in length and source | `bytes`, `regions`, `combined`, `slots`, `combinedslots` | 53, 7, 83, 143, 143 |
| shadowed package-level variable | `bytes` | 7 |
| generic loop reached through an interface | `bytes`, `generics`, `regions` | 85, 1, 91 |
| the same with a record | `generics` | 137 |
| generic loop reached through a method value | `methodvalues` | 19 |
| generic instance named only as a type argument | `reflection`, `generics` (record) | 17, 9 |
| a callee stores the record in itself | `typed`, `combined` | 79, 65 |
| a callee stores the record in its child | `typed`, `combined` | 103, 9 |
| a callee stores the address of a field in the record | `typed` | 85 |
| a callee stores a slice of an array in the record | `typed` | 51 |
| a callee stores one element's address in another | `typedslices`, `combined` | 5, 189 |
| two loops with one position, the keeping one behind an interface | `bytes`, `regions`, `typed`, `combined` (buffer, record) | 5, 9, 71, 13, 21 |
| two slot stores with one position | `slots`, `combinedslots` | 11, 11 |

A seed counted only if the program without the statement kept its output. The
other new statements kept it at 8c13d33 too.

What #171 changed ([`results.md`](../171/results.md) has the rules): zeroing is
left out only if the copy is of the very value that was measured; a loop in
generic code needs a plan for every instance that can run; storage is declined if
a reference to it is stored in memory that is reached through it; and a file with
a `//line` directive is declined.

On this tree none of the programs that the table names changes its output. The
observability check runs each of its 499 statements without a seed too, and seeds 1 to 100 of all 11
families, 1,100 programs of which 679 were rewritten, gave no divergence and no
harness error. That is a development result, not the evaluation of section 4.

## 4. Fresh-seed evaluation

It ran once, with `scripts/campaign.sh DIR 2000000 1500`, on
`5bd658e52d23eb384b3ebfbd7f631ab41df1ba18`, the merge of #176. That is 1,500 seeds
(2,000,000 to 2,001,499), used for nothing before, for each of the 11 families, in
two campaigns that are judged apart. **No program changed its output, and there
was no harness error and no timeout.**

| Campaign | Says something about | Programs | Rewritten | Declined | Output differences | Harness errors |
|---|---|---|---|---|---|---|
| nine families of the enabled strategies | what golife does | 13,500 | 8,358 (62%) | 5,142 | 0 | 0 |
| `slots`, `combinedslots` | slot reuse, which is switched off | 3,000 | 1,824 (61%) | 1,176 | 0 | 0 |

Per family, for the enabled strategies:

| Family | Rewritten, of 1,500 | By the family's own strategy | Rewrote storage that a retaining statement is about |
|---|---|---|---|
| `bytes` | 757 | 757 | 167 |
| `typed` | 1,311 | 1,311 | 157 |
| `typedslices` | 797 | 797 | 124 |
| `growth` | 1,102 | 1,102 | 0 |
| `regions` | 1,216 | 842 | 14 |
| `generics` | 978 | 978 | 0 |
| `methodvalues` | 433 | 433 | 0 |
| `reflection` | 433 | 433 | 0 |
| `combined` | 1,331 | 1,331 | 101 |

Full tables and configurations: [`results/seeds/`](results/seeds).

How to read it:

- A declined program ran only as stock Go. It says that golife was careful, not
  that a rewrite is right. The evidence about rewriting is the 8,358 programs.
- The last column is where a wrong rewrite would show most directly. Its 563
  programs are not missed retention. In 310 a statement is about storage that may be
  reused if it is zeroed. In the other 253, all with `-typed`, a record is reused.
  Where they have only one retaining statement, it keeps the array of one of the
  record's fields and not the record, and that array is not reused.
- The column is 0 for four families. golife declined every such storage there, so the
  evidence for them is about declining it and about the rewrites beside it.
- 0 of 8,358 is bounded evidence about the shapes of section 2, not a proof. Section
  8 lists shapes that are never generated.
- The slot figures say nothing about the default, and do not make slot reuse safe to
  switch on.

The machine stopped once during the first campaign and the run stood still for
2 hours 23 minutes. The same command then went on. The interrupted chunk had 303
finished programs without a difference and was run again whole. No other chunk ran
twice, and no attempt was set aside for harness errors. Without the pause the run
took about 2 hours 15 minutes on 4 CPUs with nothing else heavy running.

A pass means more than no divergence. Every chunk's exit status must be
explained by its rows. Revision, toolchain, range and families are fixed when
the run starts and checked on resume. A chunk with harness errors and no
divergence is retried by the next run of the same command. The summary lists
each attempt that was set aside and its errors, also the errors of an attempt
that crashed, and the last line of the run gives their number. A chunk with a
divergence is never repeated. Every seed of every family must be present, and
every family must hold programs rewritten by its own strategy.

## 5. Seeded faults

Each seed is a wrong decision or a wrong rewrite, reachable only through a
verification flag. A seeded run must rewrite the site and change the
output; the unseeded run must not. The two `drop_` faults are an exception, see
below the table.

| Seed | Where | Fault | Caught by |
|---|---|---|---|
| `force_buffer` | `golife reuse -fault-seed` | byte-buffer reuse accepted although the plan declined it (alias kept in a map) | `TestSeededFaultsAreDetected` |
| `region_overlap` | `-regions -fault-seed` | each region member carved one byte short, so neighbours overlap (slab sizing) | same |
| `growth_no_reset` | `-growth -fault-seed` | the growth buffer keeps the previous iteration's contents | same |
| `no_zero` | `-fault-seed` | a reused buffer, cohort member or slot is not zeroed | same |
| `force_slot` | `-slots -fault-seed` | a slot store reused although the slot analysis declined it; only with `ALLOY_UNSAFE_SLOTS=1`, as every slot rewrite | same |
| `force_growth` | `-growth -fault-seed` | a growth buffer reused although the growth analysis declined it | same |
| `force_region` | `-regions -fault-seed` | every byte buffer of a loop put in one cohort although the plan declined it | same |
| `force_fields` | `-typed -fault-seed` | a record's field array kept although the field rule or the shared ownership decision declined it, shown together with `force_lifetime` | same, and `TestSeededFieldFaultIsDetected` with a real decoder |
| `drop_alias=FILE.go:LINE` | `-fault-seed` | the analysis misses the values that one line derives from tracked storage | `TestAnalysisSeeds` in `internal/audit/challenge172` |
| `drop_summary=FUNCTION` | `-fault-seed` | the analysis takes a function, or every function of that short name, for one that keeps and returns none of its arguments | same |
| `force_lifetime` | `-typed -typed-seed` (existing) | a typed record reused although its lifetime verdict declined it | same; the other six typed seeds in `internal/reuse` |
| `trust_io_implementers` | `reuse.Options.FaultSeed` | `-trust-io-contract` assumed although a `Write` in the program keeps the buffer | `TestSeededTrustFaultsAreDetected` |
| `trust_custom_decoder` | `reuse.Options.FaultSeed` | `-trust-decoders` extended to a type whose `UnmarshalJSON` keeps the destination | same |

The two trust seeds run in-process because from the command line the
re-entry proof declines every interface `Write` and decoder call before the
assumption is consulted (the D1 finding of the #131 report). The in-process
run sets that proof aside the same way the existing io-contract tests do.

No seed bypasses the checks for a whole file (section 2, fixed shapes).

All of them but the two `drop_` faults are detected by comparing outputs. None
relies on the analyser, the model checker or the native shadow. Of the 18
`drop_` seeds of `TestAnalysisSeeds`, 12 change the output. The other six sites
stay declined: two for a new reason, and four with the report of the run without
the seed ([details](../172/baseline-results.md#does-the-harness-catch-faults)).

## 6. Mutation testing of the areas the #92 study left out

Catalogue `scripts/mutants120.py` (M35 to M50), driver
`scripts/run_mutants120.py`. Each mutant is one textual replacement in a
throwaway worktree. It is killed at the first stage that fails, in this order:

1. the packages named in the catalogue
2. `internal/audit/research120`, the guards for earlier survivors
3. the flag profiles at 8 seeds per family, strict, the fixed shapes and the
   seeded faults
4. every other package except `cmd/golife`
5. `cmd/golife`

The driver first runs every stage on the unmutated tree and stops if one fails,
because a kill in a stage that already fails means nothing. It refuses a
scratch tree that is not clean, restores it when interrupted, and ignores
`GOLIFE_BIN` and `ALLOY_*` from the caller, so each mutant is tested with its
own golife. A rerun skips the mutants that already have a finished result for
the same revision, toolchain, driver and mutant definition, unless `--rerun` is
given.

### Result on 5bd658e

One run on `5bd658e52d23eb384b3ebfbd7f631ab41df1ba18`, the commit that section 4
uses too. BASE was clean at every stage, and **14 of the 16 mutants were killed**.
Raw results: [`results/mutation/`](results/mutation).

| Mutant | Area | Wrong behaviour | Verdict | First failing test |
|---|---|---|---|---|
| M35 | join analysis | a WaitGroup Done executed outside the spawned child is accepted as the child's completion signal | killed at 1 | `TestWaitGroupParentDoneIsNotAJoin` |
| M36 | join analysis | a Wait on a different group is accepted as joining the spawned group | killed at 2 | `TestSurvivingMutantGuards` |
| M37 | join analysis (native) | native happens-before: every event is taken as ordered before every other, so an unjoined access is never reported | killed at 1 | `TestChanBufferedReceivePairsWithOneSender` |
| M38 | native generation identity | a region reset does not advance the region generation | killed at 1 | `TestRegionLifecycleIsClean` |
| M39 | native generation identity | a slot replacement does not advance the slot generation | killed at 1 | `TestSlotReplaceTracksGenerationsAndOwnership` |
| M40 | native generation identity | every tracked allocation gets generation 0, so generations cannot be told apart | killed at 4 | `TestNativeObservation` |
| M41 | native generation identity | retiring an append generation records nothing, so a later access through an old header is not an access after release | killed at 1 | `TestRetiredGenerationAccessIsDetected` |
| M42 | frontend Unsupported | the model frontend drops every unsupported construct silently | killed at 1 | `TestTranslateDistinctStructInstancesDoNotMerge` |
| M43 | frontend Unsupported | an SSA instruction the frontend cannot translate is skipped without a record | killed at 1 | `TestTranslateUnknownInstructionIsRecorded/map_store` |
| M44 | frontend Unsupported | a site whose allocating or release function has an unsupported construct can still be reported as model-checked | **survived** | none |
| M45 | frontend Unsupported (native) | statements the native walker leaves uninstrumented are not reported as coverage gaps | killed at 1 | `TestUnobservedCodeIsAGap/select_clause` |
| M46 | region storage sizing | region slab: the per-iteration bound that keeps a cohort within -max-retain is doubled | **survived** | none |
| M47 | growth capacity and zeroing | growth: the append analysis verdict is ignored | killed at 1 | `TestGrowthReuseTwoAppendsOnOneLine` |
| M48 | external contract assumptions | -trust-io-contract: an implementation in the program that keeps the buffer no longer stops the assumption | killed at 1 | `TestGrowthDeclinesViolatingImplementer` |
| M49 | cross-function release placement | a callee whose summary is not known (for example one cut off by a limit) is treated as known not to retain | killed at 1 | `TestRecursiveGroupIsConservative` |
| M50 | region storage sizing | region slab: the growth check ignores what earlier members already carved, so a member can run past the slab's capacity | killed at 1 | `TestCloseoutShadowedPredeclared/copy` |

The tests of `bench/holdout-v2/runner` were left out of stage 4, because nothing
in that directory may run before the #119 sessions. So M44 and M46 survived every
package except that one.

- **M44** is equivalent for the verdict. When any unsupported construct is
  recorded, `model.Verify` never reports the program sound, so the site reaches
  the default case and gets the same `model_unsupported` status. Only the
  explanatory text differs.
- **M46** is equivalent for the output. A member past the bound finds the slab too
  small, so a fresh slab is made and the member starts at offset 0. It costs an
  allocation and overlaps nothing. M50 mutates the check that does prevent an
  overrun.
- **M40** was killed because the #172 harness compares a report word for word. The
  native run reports a violation on the correct program `calls_carried_retain` with
  and without the mutant. That is the open false alarm B172-3. With the mutant every
  generation in it is 0, so it no longer matches the entry on record. In an earlier
  rehearsal, where that harness did not kill it, tests of `cmd/golife` did.

A first pass on ebeb727, during development, had found missing tests. **M36** (a
`Wait` on a different group accepted as a join) and three #92 survivors (M07, M12,
M21) had none, and `internal/audit/research120/mutants_test.go` now catches all
four. **M43** (an SSA instruction the model frontend cannot translate is skipped
silently) survived every stage, and `TestTranslateUnknownInstructionIsRecorded` now
catches it.

## 7. Scheduled CI

`.github/workflows/difftest-scheduled.yml`, daily and on demand:

- `difftest`: `TestFlagProfiles` (100 fresh seeds per family by default),
  `TestLoopReuseSmoke` (60) and `TestMetamorphic` (30), strict, with seeds from
  `scheduled-seeds.sh`, all with `-count=1`. A manual run takes at most 250 seeds
  per family, which is about 43 minutes. Then both observability checks of
  section 2, about 13 minutes, also when the first part failed. The job summary holds the tables of
  `summarise_flags.py`, with slot reuse apart from the enabled strategies, and
  the issue names the families that diverged and says which of them test it.
- `stress`: the native concurrency fixtures with `ALLOY_STRESS_REPS=20`, as
  the closeout `ci.md` recommended.
- `challenge`: every program of the #172 corpus once with both tools (its wide
  mode), with a limit of 110 minutes. Ordinary CI runs a sample of them.
- `report`: on a scheduled failure, opens an issue titled
  `Scheduled difftest: correctness failure`, `... slot reuse (switched off by
  default) failure` if nothing but `slots` and `combinedslots` was wrong, or
  `... infrastructure failure`, or comments on the open one with that title. A divergence (a rewritten
  program that timed out included), an unsafe decision, a failing stress or challenge
  test, or a rewrite that does not compile is classed as correctness. Anything else is
  infrastructure, because the run showed nothing either way: a test that timed
  out without a divergence, harness errors, or no program rewritten.
  `TestMetamorphic` follows the same rule. It is correctness only when a program
  or a variant of it is unsafe. When it fails because of harness errors, or
  because no release point was poisoned, it is infrastructure. Logs, JSON rows
  and minimised fixtures are uploaded with the run.

## 8. Not covered

- Cross-package ownership is not generated: every program is one package. So a
  generic instance that is named only in a dependency, or a second main package
  that uses a rewritten library, never comes up here. Fixed programs of #172
  cover those shapes, and this generator does not.
- Reflection and method values are rewritten only beside the feature, not
  through it, because the re-entry guard declines the loop. The summary shows
  0 rewrites of the feature's own storage for both.
- Only a decoder can fill a kept field array, and the re-entry guard declines
  loops that call one. From the command line the kept array is therefore always
  empty, and the filled case is tested only with seeded faults and in-process.
  That test found that the field rule in `internal/reuse/typed.go` accepts
  `&(r.Tags[0])`, though it declines the same address without the parentheses.
  At 8c13d33 the rewrite then changed the output, by a route that the command
  line did not reach. The rule still accepts it, but the shared ownership decision
  of #171 declines the array, so it is not kept
  (`TestParenthesisedElementAddressIsNotKept`).
- A file with a `//line` directive is never rewritten, so nothing is known about
  the rewrite of one. The fixed shapes show only that the output stays the same.
- Observability is shown for the default lengths, not for every length and
  offset the generator can pick.
- The families vary the body, not the frame. A shape that no frame or statement
  expresses is never produced. Section 3 is an example of what that costs.
- Differential execution observes one run of each program.
