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
| `slots` | `-slots` | `d := make; copy(d, in); c.slots[i] = d` in a method |
| `regions` | `-regions` | three sibling buffers per iteration (a cohort) |
| `generics` | `-typed` | a generic function with two instantiations sharing one rewrite |
| `methodvalues` | (default) | a buffer passed through a bound method or method expression |
| `reflection` | (default) | a buffer read, kept or called through package `reflect` |
| `combined` | all four | every shape above the generics row (interaction). In 3 of 4 seeds the typed values sit in an outer loop, since one pointer-containing member stops a cohort |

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

### Would a wrong reuse show?

A retained reference is read at the end of `main`. A variable that is
overwritten is read just before each overwrite. `TestRetainingStatementsAreObservable`
checks that this works. For each retaining statement it forces the declined
rewrite with a seeded fault and requires the output to change, and it requires
the same program without the seed to stay the same. It covers every
family and target, 412 programs, at 5 iterations, the fewest the generator
picks. The exceptions are listed in the test, which checks the reason of each:
55 that the re-entry guard declines even when seeded, 15 whose array is never
reused, and 2 closures that read the live slot, as stock Go does.
`TestObserveCasesCoverEveryStatement` prints these counts and fails if a family
draws from a pool that is not covered.
`TestHarmlessSlotStatementsKeepOutput` is the other direction: 13 harmless slot
statements must keep the output even when the rewrite is forced.

### Running it

`TestFlagProfiles` runs two seeds per family on every pull request, one benign
and one mostly retaining. It fails if a family has no program rewritten by its
own strategy, so a `regions` program rewritten only as plain buffers does not
count. With `ALLOY_DIFFTEST_FLAG_N` it runs more, and from 100 seeds up
`combined` must show each of its strategies. A divergence is minimised by
deleting body statements while the rewrite still differs.
`ALLOY_DIFFTEST_FLAG_FIXTURES` writes the original, the minimised program, both
outputs, the revision and the reproduction command.

A rewritten program that is still running at the time limit (10 s) is a
divergence too, because the stock program finished. It may be a hang, or a
machine too loaded to judge, so its row says `"timeout": true`, and the log and
the campaign summary count timeouts apart from differences in output. Both fail.
To tell them apart, run the reproduction command on an idle machine.

Go's test cache does not see the golife binary, so use `-count=1` locally.

### Seed sets

| Range | Use |
|---|---|
| 1 to 999,999 | development |
| 1,001,000 to 1,999,999 and 3,000,000 to 9,999,999 | the scheduled job, 1,000 apart, at most 250 seeds per family (`.github/scripts/scheduled-seeds.sh`) |
| 2,000,000 to 2,001,499 | the #120 fresh-seed evaluation below; not used for any fix |
| 10,000,000 and up | reserved for the #129 independent validation; never used here |

## 3. Defect found: slot reuse ignored other routes to the slot

On `main` at 8c13d33, `golife reuse -slots` overwrites a slot's old value while
the program can still reach it through the slot's address, a copied container, a
converted container type or an accessor that takes the address. The output
changes silently. It was reported by the ownership work (#171, #172). The first
version of this generator missed it, because no statement reached the slot by
another route. Fifteen of the 19 container statements now diverge on that
revision without a seeded fault, and so do 8 of the 120 `slots` and `combined`
programs of seeds 1 to 60.
The observability check and a campaign therefore fail until the fix lands. The
two-seed pull-request corpus does not reach the defect.

## 4. Fresh-seed evaluation

Not run yet. It runs once, with `scripts/campaign.sh DIR 2000000 1500`, on the
integrated revision that contains the fix above.

A pass means more than no divergence. Every chunk's exit status must be
explained by its rows. Revision, toolchain, range and families are fixed when
the run starts and checked on resume. A chunk with harness errors and no
divergence is retried by the next run of the same command. The summary lists
each attempt that was set aside and its errors. A chunk with a divergence is
never repeated. Every seed of every family must be
present, and every family must hold programs rewritten by its own strategy.

## 5. Seeded faults

Each seed is a wrong decision or a wrong rewrite, reachable only through a
verification flag. A seeded run must rewrite the site and change the
output; the unseeded run must not.

| Seed | Where | Fault | Caught by |
|---|---|---|---|
| `force_buffer` | `golife reuse -fault-seed` | byte-buffer reuse accepted although the plan declined it (alias kept in a map) | `TestSeededFaultsAreDetected` |
| `region_overlap` | `-regions -fault-seed` | each region member carved one byte short, so neighbours overlap (slab sizing) | same |
| `growth_no_reset` | `-growth -fault-seed` | the growth buffer keeps the previous iteration's contents | same |
| `force_slot` | `-slots -fault-seed` | a slot store reused although the slot analysis declined it | same |
| `force_growth` | `-growth -fault-seed` | a growth buffer reused although the growth analysis declined it | same |
| `force_region` | `-regions -fault-seed` | every byte buffer of a loop put in one cohort although the plan declined it | same |
| `force_fields` | `-typed -fault-seed` | a record's field array kept although the field rule declined it, shown together with `force_lifetime` | same, and `TestSeededFieldFaultIsDetected` with a real decoder |
| `force_lifetime` | `-typed -typed-seed` (existing) | a typed record reused although its lifetime verdict declined it | same; the other six typed seeds in `internal/reuse` |
| `trust_io_implementers` | `reuse.Options.FaultSeed` | `-trust-io-contract` assumed although a `Write` in the program keeps the buffer | `TestSeededTrustFaultsAreDetected` |
| `trust_custom_decoder` | `reuse.Options.FaultSeed` | `-trust-decoders` extended to a type whose `UnmarshalJSON` keeps the destination | same |

The two trust seeds run in-process because from the command line the
re-entry proof declines every interface `Write` and decoder call before the
assumption is consulted (the D1 finding of the #131 report). The in-process
run sets that proof aside the same way the existing io-contract tests do.

All of them are detected by comparing outputs. None relies on the
analyser, the model checker or the native shadow.

## 6. Mutation testing of the areas the #92 study left out

Catalogue `scripts/mutants120.py` (M35 to M50), driver
`scripts/run_mutants120.py`. Each mutant is one textual replacement in a
throwaway worktree. It is killed at the first stage that fails, in this order:

1. the packages named in the catalogue
2. `internal/audit/research120`, the guards for earlier survivors
3. the flag profiles at 8 seeds per family, strict, and the seeded faults
4. every other package except `cmd/golife`
5. `cmd/golife`

The driver first runs every stage on the unmutated tree and stops if one fails,
because a kill in a stage that already fails means nothing. It refuses a
scratch tree that is not clean, restores it when interrupted, and ignores
`GOLIFE_BIN` and `ALLOY_*` from the caller, so each mutant is tested with its
own golife. A rerun skips the mutants that already have a finished result for
the same revision, toolchain, driver and mutant definition, unless `--rerun` is
given.

A first pass ran on ebeb727, before that baseline existed. It is a development
result, and the final table comes from the integrated revision. It found:

- **M36** (a `Wait` on a different group accepted as a join) and three #92
  survivors (M07, M12, M21) had no test. `internal/audit/research120/mutants_test.go`
  now catches all four.
- **M43** (an SSA instruction the model frontend cannot translate is skipped
  silently) survived every stage. `TestTranslateUnknownInstructionIsRecorded`
  now catches it.
- **M44** is equivalent for the verdict. When any unsupported construct is
  recorded, `model.Verify` never reports the program sound, so the site reaches
  the default case and gets the same `model_unsupported` status. Only the
  explanatory text differs.

- **M46** (the slab's per-iteration bound doubled) is equivalent for the output.
  A member past the bound finds the slab too small, so a fresh slab is made and
  the member starts at offset 0. It costs an allocation and overlaps nothing.
  M50 mutates the check that does prevent an overrun.
- The other eleven were killed.

## 7. Scheduled CI

`.github/workflows/difftest-scheduled.yml`, daily and on demand:

- `difftest`: `TestFlagProfiles` (100 fresh seeds per family by default),
  `TestLoopReuseSmoke` (60) and `TestMetamorphic` (30), strict, with seeds from
  `scheduled-seeds.sh`, all with `-count=1`. A manual run takes at most 250 seeds
  per family, which is about an hour. Then both observability checks of
  section 2, about 17 minutes.
- `stress`: the native concurrency fixtures with `ALLOY_STRESS_REPS=20`, as
  the closeout `ci.md` recommended.
- `report`: on a scheduled failure, opens an issue titled
  `Scheduled difftest: correctness failure` or `... infrastructure failure`,
  or comments on the open one with that title. A divergence (a rewritten
  program that timed out included), an unsafe decision, a failing stress test,
  or a rewrite that does not compile is classed as correctness. Anything else is
  infrastructure, because the run showed nothing either way: a test that timed
  out without a divergence, harness errors, or no program rewritten.
  `TestMetamorphic` follows the same rule. It is correctness only when a program
  or a variant of it is unsafe. When it fails because of harness errors, or
  because no release point was poisoned, it is infrastructure. Logs, JSON rows
  and minimised fixtures are uploaded with the run.

## 8. Not covered

- Cross-package ownership is not generated: every program is one package.
- Reflection and method values are rewritten only beside the feature, not
  through it, because the re-entry guard declines the loop. The summary shows
  0 rewrites of the feature's own storage for both.
- Only a decoder can fill a kept field array, and the re-entry guard declines
  loops that call one. From the command line the kept array is therefore always
  empty, and the filled case is tested only with seeded faults and in-process.
  That test found a defect that the command line cannot reach today: the field
  rule in `internal/reuse/typed.go` accepts `&(r.Tags[0])`, though it declines
  the same address without the parentheses.
- Observability is shown for the default lengths, not for every length and
  offset the generator can pick.
- The families vary the body, not the frame. A shape that no frame or statement
  expresses is never produced. Section 3 is an example of what that costs.
- Differential execution observes one run of each program.
