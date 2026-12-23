# Issue #128: research decision

**Prioritise analysis tooling.** Static ownership information explains where
heap cost comes from and why its lifetime is unknown. It does not bound the
lifetime of a material share of allocation in the ordinary workloads measured.

This interprets one analysis-only measurement. It does not close the research
phase. #129 takes that decision independently.

**What it rests on is thin.** Nine small programs, seven of them not written for
reuse, one input each. That is too few to rule the other options out, and it is
just as few for the option chosen here. The 0.0% figure also meets the issue's
"Reconsider the original approach" option, which applies when useful lifetime
coverage stays negligible across representative applications. These programs are
not a representative sample, so that option is left open, not rejected.

Five further programs point the same way and do not change the choice. The two
retrospective holdouts have no unconditional lifetime that carries bytes, and
they are not independent evidence. `golife` itself has none either: 0.0% of
536 MB. Nor have the two public programs that
others wrote, gofmt and callgraph. These are more observations for the
"Reconsider" option, not a sample.

**Shares are an estimate by source line.** A heap profile has no more than the
line, so a credited byte is not proven to have died, and lines in doubt get no
lifetime. What that withheld has to be read beside every 0.0%. It was 0 bytes for
each of the fourteen programs in the scope of the program's own packages. With
dependencies analysed it was 768 bytes in callgraph and 7.4% of pprofparse
(70,368,000 bytes), all of the latter on one line of `io.ReadAll`. The compiler
says that the bytes there are the result of an `append`, which has no lifetime
analysis, and not the `make` beside it, which has one. So this is not 7.4% of
recoverable lifetime, and even if all of it counted, pprofparse would have at most
7.4%. The other twelve have 0 bytes. See sections 1 and 3 of the README.

**No collector saving is claimed.** A byte share is not a GC saving. The
collector's work follows the live pointer-bearing heap and how often it runs, not
the bytes allocated. Nothing here measured the cost of collection with and
without a lifetime. See section 5 of the README.

| Item | Value |
|---|---|
| Revision | `main` at `5bd658e52d23eb384b3ebfbd7f631ab41df1ba18`, which contains #171, #172, #120 and the reporting code. The reporting code changes no decision |
| Toolchain | go1.27.5 linux/amd64 |
| Workloads | the nine development workloads in `bench/`, seed 1. Apart from them: holdout v1 (`jsonparse`, `mutablecache`), retrospective and not independent evidence, `golife` itself, and two public programs, `gofmt` and `callgraph`. Holdout v2 is not used (README section 6) |
| Commands | README section 7 |
| Evidence | [`README.md`](README.md), [`results/`](results) |

No threshold was set before the measurement, so none is applied. The choice
rests on the options the issue lists.

## Options

| Option | For | Against | Verdict |
|---|---|---|---|
| Continue ownership inference research | confined, returned and handed-off buffers are recognised, and one form of joined borrow; some blockers are plain missing implementation | 0.0% of bytes have an unconditional lifetime in all seven workloads not written for reuse; the model checker evaluated none of the bytes | not now |
| Continue hybrid memory management | runtime bookkeeping could apply to 29.6% of httpreq and 5.3% of pprofparse | 0.0% in the other five ordinary workloads; no bookkeeping cost is known; needs runtime changes, which are out of scope | not supported by this evidence |
| **Prioritise analysis tooling** | every byte is accounted for and gets one named cause; the causes differ by workload and are actionable (reflection in JSON decoding, boxing in logging, retention in parsers) | this measurement does not show that the diagnostics helped anyone fix a program, so their value is argued, not shown; the same nine small programs carry this choice too | **chosen**, provisionally |
| Reconsider the approach | the 0.0% figure in all seven ordinary workloads meets this option's own wording; the 100% result comes only from a program written for it | nine small programs are too few to show that useful coverage is absent everywhere | not excluded; left to #129 |

## Strategies

Shares of allocated bytes, `all` scope. None is implemented or proven.

| Strategy | Ordinary workloads (7) | Workloads built for reuse (2) | Extra assumptions |
|---|---|---|---|
| A static inference only | 0.0% each | reusebuf 100%, typedreuse 0.0% | none beyond the analysis |
| B plus inferred regions | 0.0% each | as A | a region's retention is bounded |
| C plus runtime bookkeeping | 29.6% httpreq, 5.3% pprofparse, 0.0% the rest | as A | a write barrier; no cycles among covered objects |
| C+ plus accepted contracts | as C | reusebuf 100%, typedreuse 0.0%. It was 99.7% before #171, and still is in application scope | the `io` and decoder contracts and the hand-written library summaries hold |
| D hybrid with the collector | as C; the collector keeps the rest | as A | none for the rest |
| E strict GC-free | no workload qualifies | no workload qualifies | every allocation has an unconditional lifetime and owes nothing. No candidate meets that today: each still owes at least one obligation |

## What would change this

- Unconditional lifetimes that carry bytes in programs not written for Alloy,
  checked by something other than the analyser that inferred them.
- Dependency summaries precise enough that compress and httpreq keep their
  lifetime when the dependency is analysed, instead of only when it is
  assumed harmless.
- A measured cost for bookkeeping on the httpreq and pprofparse shapes, if a
  separate decision ever authorises that experiment.

## Next, in order

1. Lifetime analysis for implicit operations (closures, boxing, append growth).
   Most of the cost that looked like an identity problem in logging is boxing
   once the compiler's own messages are used to drop the third candidate on the
   line. With that, implicit operations have the largest upper bound of
   anything Alloy could address.
2. Better call effects for dependencies, reported with their evidence.
3. Column or ordinal identity for allocations that share a line. It was first.
   It still matters where the candidates differ in class, as in pprofparse and
   cliparse. It says which site the bytes belong to and bounds no lifetime.

The order follows the "Upper bound" table of
[`results/all/summary.md`](results/all/summary.md), as means over the nine:
implicit operations 18.6%, call effects 11.1%, identity 5.0%. Two causes with
larger bounds than identity are left out: reflection (14.6%) is dynamic, and
shared state (8.4%) is what the program does. The first place is not robust. 11.0
of the 18.6 points come from slogbench alone, which allocates only 1.8 MB, and
11.1 points of call effects come from compress alone.

Not next: physical reclamation, reference counting, runtime changes, or a wider
set of trusted contracts.

## Open points

- The shared ownership decision (#171) is part of this revision. It takes the
  contract-dependent lifetime of typedreuse away in `all` scope, because it
  declines a decoder body that it can follow. That is conservative.
- The frozen corpus is unmeasured. #119 owns that run.
