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
The pattern now accepts the clause, and a run whose output has no summary
line is a harness error instead of a silent zero.

## 2. One generated family per enabled transformation

`internal/audit/difftest/genflags.go`. Each family is a fixed shape that its
transformation accepts when the body is benign, plus one to four body
statements drawn from a benign pool and a retaining pool. The share drawn
from the retaining pool cycles with the seed: 0, 0.3, 0.7.

| Family | Flags | Shape |
|---|---|---|
| `bytes` | (default) | loop-local `make([]byte, L)` |
| `typed` | `-typed -typed-escape=false` | loop-local `&Node{}` with a slice and a string field |
| `growth` | `-growth` | loop-local `var g []byte` grown only by `append` |
| `slots` | `-slots` | `d := make; copy(d, in); c.slots[i] = d` in a method |
| `regions` | `-regions` | two sibling buffers per iteration (a cohort) |
| `combined` | all four | every shape above in one loop (interaction) |

`-typed-escape=false` is the verification setting: with the stack filter on,
the compiler keeps the generated `*Node` off the heap and nothing is
rewritten.

The retaining pool holds the shapes behind the #120 P0s as well as the older
ones: a nine-deep call-result alias chain (`keep9`, past the old eight-round
cap), a pointer map key stored by a callee (`remember`) or inline, a value
passed twice to one helper (`twice`), plus global, slice, map, channel,
closure, struct-field, interface, goroutine, deferred and loop-carried
retention. Every retained reference is read at the end of `main`, so a wrong
reuse changes the output.

`TestFlagProfiles` runs one seed per family on every pull request (the
bounded PR corpus). With `ALLOY_DIFFTEST_FLAG_N` it runs more. A divergence
is minimised by deleting body statements while the rewrite still differs,
and `ALLOY_DIFFTEST_FLAG_FIXTURES` writes the original, the minimised program,
stock and rewritten output and the reproduction command.

### Seed sets

| Range | Use |
|---|---|
| 1 to 999 | development (the generator was tuned on seeds 1 to 30) |
| 1,000,000 + run * 1,000 | the scheduled job, a fresh block per run |
| 2,000,000 to 2,001,499 | the #120 fresh-seed evaluation below; not used for any fix |
| 10,000,000 and up | reserved for the #129 independent validation; never used here |

## 3. Fresh-seed evaluation

Not run yet. The campaign is to be coordinated once with the ownership-unification orchestrator, on its integrated revision.

## 4. Seeded faults

Each seed is a wrong decision or a wrong rewrite, reachable only through a
verification flag. A seeded run must rewrite the site and change the
output; the unseeded run must not.

| Seed | Where | Fault | Caught by |
|---|---|---|---|
| `force_buffer` | `golife reuse -fault-seed` | byte-buffer reuse accepted although the plan declined it (alias kept in a map) | `TestSeededFaultsAreDetected` |
| `region_overlap` | `-regions -fault-seed` | each region member carved one byte short, so neighbours overlap (slab sizing) | same |
| `growth_no_reset` | `-growth -fault-seed` | the growth buffer keeps the previous iteration's contents | same |
| `force_slot` | `-slots -fault-seed` | a slot store reused although the slot analysis declined it | same |
| `force_lifetime` | `-typed -typed-seed` (existing) | a typed record reused although its lifetime verdict declined it | same; the other six typed seeds in `internal/reuse` |
| `trust_io_implementers` | `reuse.Options.FaultSeed` | `-trust-io-contract` assumed although a `Write` in the program keeps the buffer | `TestSeededTrustFaultsAreDetected` |
| `trust_custom_decoder` | `reuse.Options.FaultSeed` | `-trust-decoders` extended to a type whose `UnmarshalJSON` keeps the destination | same |

The two trust seeds run in-process because from the command line the
re-entry proof declines every interface `Write` and decoder call before the
assumption is consulted (the D1 finding of the #131 report). The in-process
run sets that proof aside the same way the existing io-contract tests do.

All eight faults are detected by comparing outputs. None relies on the
analyser, the model checker or the native shadow.

## 5. Mutation testing of the areas the #92 study left out

Catalogue `scripts/mutants120.py` (M35 to M49), driver
`scripts/run_mutants120.py`. Each mutant is one textual replacement in a
throwaway worktree. A mutant is killed at the first of: the packages named
in the catalogue; every other package except `cmd/golife` (which builds a
`golife` from the mutant and runs the flag profiles and seeded faults); the
flag profiles at 10 seeds per family, strict; `cmd/golife`.

Partial (handover): M35 killed at stage 1 by TestWaitGroupParentDoneIsNotAJoin. M36 survived stages 1, 2 and the flag-profile difftest; stage 3 (cmd/golife) was interrupted. M37 to M49 not run. Raw results in results/mutation/.

## 6. Scheduled CI

`.github/workflows/difftest-scheduled.yml`, daily and on demand:

- `difftest`: `TestFlagProfiles` (100 fresh seeds per family by default),
  `TestLoopReuseSmoke` (60) and `TestMetamorphic` (30), strict, seeds from
  the run number.
- `stress`: the native concurrency fixtures with `ALLOY_STRESS_REPS=20`, as
  the closeout `ci.md` recommended.
- `report`: on a scheduled failure, opens an issue titled
  `Scheduled difftest: correctness failure` or `... infrastructure failure`,
  or comments on the open one with that title, so repeated failures do not
  pile up. A divergence, an unsafe decision or a failing stress test is
  classed as correctness; anything else (a build or setup failure, a
  timeout without a divergence) as infrastructure. Logs, JSON rows and the
  minimised fixtures are uploaded with the run.

## 7. Not covered

- Generics, method values and reflection are not separate families: the
  transformations do not rewrite them, and the generator would only add
  declined programs. Cross-package ownership is not generated either.
- The families vary the body, not the frame. A shape no frame expresses is
  never produced.
- Differential execution observes one run. A wrong rewrite whose effect is
  never printed is not seen.
