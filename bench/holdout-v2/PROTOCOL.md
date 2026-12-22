# Holdout v2 protocol (pre-registered)

The criteria are those of [`docs/audit/decision.md`](../../docs/audit/decision.md)
section 6, which is authoritative. This file fixes the details it leaves open.
Nothing here may change after the first Phase B measurement or the first Alloy
analysis of a workload, whichever comes first.

## Revisions

- **Corpus:** the commit that adds this directory.
- **Tool:** Phase B records one Alloy commit on `main` before `golife` or
  `alloy` touches any workload. All results use that commit.
- **Toolchain:** `go1.27.5 linux/amd64`, build settings as in `manifest.json`.

## Configurations

All configurations build from the same source tree. Each target module is
copied from the module cache into a build directory, checked against its
`go.sum` hash, made writable and selected with a `replace` directive. This is
done for every configuration, because overlays cannot rewrite the module cache.

| Id | Build and run |
|---|---|
| A | stock `go build`, `-mode=stock` |
| A' | the same source with `-overlay` naming `{"Replace":{}}`, `-mode=stock` |
| B | the A binary, `-mode=stock`, `GOGC=200` |
| C | the A binary, `-mode=hand` |
| D | analysis and eligibility only: recorded, not timed |
| E | built with the overlay that `golife reuse` generates, `-mode=stock` |

**E flag set.** One set for all four workloads:
`golife reuse -typed -growth -slots -regions -out <dir>` over the manifest's
`transformation_targets`, every other flag at its default. No `-trust-*` and no
`-contracts`: these are restricted assumptions (`decision.md` section 4). If
one invocation over all targets fails, run one per package, merge the overlays
of those that succeed and record the failures. Runs with other flags are
exploratory, are labelled so and never count toward the gate.

**Target rule.** The rewrite targets are the packages listed in the manifest's
`transformation_targets`, fixed with the corpus. They are drawn from the
upstream module and the workload. The list is not every non-stdlib dependency:
dns leaves out `golang.org/x/net` and `golang.org/x/sys`, and logging leaves
out `go.uber.org/multierr`.

The harness is never a target. Record every rewritten file, every declined
site and each binary's SHA-256. Where an unexpected A'/A or E/A' difference
appears, compare symbols and machine code (`go tool nm`, `go tool objdump`).

`B` uses a fixed `GOGC=200` so that no tuning happens after results are seen.
B, C and D are reported and do not decide the gate.

## Sessions and pairing

- Two sessions, on the same machine, separated by a reboot.
- A **block** runs A, A', B, C and E once each for one workload, in an order
  drawn at random. The seed is recorded.
- A session has exactly **20 valid blocks** per workload. Blocks cycle through
  the four workloads, so drift spreads across them.
- One unrecorded block per workload precedes each session.
- Binaries are built once per session, before the first block.
- No optional stopping and no extra blocks to narrow an interval.

## Valid session and machine limits

Before the session, record CPU model, kernel, governor, turbo state, memory,
load and the output of `go env`. Require:

- governor `performance` and turbo disabled;
- runs pinned with `taskset` to four physical cores, `GOMAXPROCS=4`;
- AC power, no other build, test or agent process running;
- 1-minute load average below 1.0 at session start.

Before each block, wait until overall CPU utilisation, sampled from
`/proc/stat` over 5 s, is below 5%. Record load, governor, frequency and the
thermal-throttle counters before and after each block. If the required
settings cannot be applied, the session is not valid and no gate verdict is
taken from it.

## Invalid runs, outliers, replacement

A **block is invalid** only for one of these environmental causes: a thermal
throttle count increased; the governor or turbo state changed; swap activity
occurred; a process was killed by a signal from outside; the machine suspended;
or a logged intrusion by another process (utilisation check above 5% at the end
of the block). The whole block is discarded and a new one is appended. Causes
are decided without looking at timings.

- At most 10 replacement blocks per workload per session. Beyond that the
  session is void and is run again in full. Void sessions are published.
- A checksum mismatch, crash, panic or non-zero exit that is not one of the
  causes above is a **correctness failure**, never an invalid run.
- **No outlier is removed** from a valid block.
- Every attempted block goes into `raw.json` with its status and cause.

## Statistics

For block *i*, with metric value *X*:

    d_i = ln(E_i / A_i) - ln(A'_i / A_i)

This is the generated-against-stock ratio divided by the A/A ratio.
Algebraically it equals `ln(E_i / A'_i)`: stock A cancels within a block, so A
affects only the A/A report, not the verdict. Over the
*n* = 20 blocks of a session, the estimate is `exp(mean(d))` and the interval
is `exp(mean(d) ± t(0.975, 19) * sd(d) / sqrt(20))`. The "95% upper bound" is
the upper end of this two-sided interval.

Metrics: CPU/op is `cpu_ns_per_op` (user plus system, all threads); peak RSS is
`peak_rss_bytes`; p99 is `p99_ns`. Peak RSS is the process high-water mark,
so it includes dataset loading and warmup in every configuration.

Always report E/A, A'/A, B/A, C/A and E/C with the same kind of interval, and
every other runner metric. If the A'/A interval lies outside 0.95 to 1.05,
flag the workload as layout-sensitive and show the adjusted and unadjusted
ratios together. The flag does not change the rule. The A/A correction is not
assumed to remove all layout effects.

## Pass rule

A workload **passes** if all of these hold:

1. **In both sessions separately**, the upper bound of adjusted CPU/op is below
   0.90; **or** in both sessions separately, the upper bound of adjusted peak
   RSS is below 0.80. The same metric must pass in both.
2. In both sessions, the adjusted p99 ratio `exp(mean(d))` is at most 1.05. Its
   interval is reported.
3. It meets the correctness criteria below.

**Continue only if at least 2 of the 4 workloads pass.** Otherwise stop
investing in transformations and treat Alloy as an analysis tool (the
Reconsider outcome).

Choices made here where section 6 is silent: each session must pass on its own;
pooled figures are information only; the p99 limit applies to the point
estimate; no multiplicity correction is applied across the two metrics or the
four workloads. A peak-RSS pass is reported with the absolute bytes saved,
because heaps this small can show artefacts (PERF-009); that note does not
change the verdict.

## Correctness criteria

- Every run's checksum equals `expected_checksum`, and its byte count matches
  the verification pass (the harness checks this). The checksum covers the
  verification pass after the timed loop; the timed loop itself is checked by
  byte count only, so same-length corruption confined to it would be missed.
- `go test` of each workload passes under stock and with the E overlay.
- Upstream tests of each rewritten package that pass under A also pass with the
  E overlay.

A failure under E means the workload does not pass, and is also reported under
the correctness gate of section 6.

## Workload exclusion and replacement

- The denominator is four. **No workload is replaced, removed or reconfigured
  because of poor results**, including zero eligible sites. With no rewrite, E
  is measured anyway and the workload does not pass unless the rule is met.
- A tool error, a build failure under E, or a package the tool cannot load
  counts against that workload; it is not excluded.
- If stock A cannot be built or run at the pinned toolchain, the workload is
  reported as not evaluable and does not pass. It is not replaced.
- A harness bug that affects all configurations equally may be fixed if the fix
  is committed with its reason, both sessions are rerun for every workload and
  the old data stays published. `work.go`, datasets, targets and flags do not
  change. After such a rerun the gate passes only if the rerun passes; the
  original verdict is reported beside it.
- If a holdout result leads to a change in Alloy, that workload is no longer
  independent. The pinned-revision result stands; later results are labelled
  development results.

## Outcomes and publication

The three outcomes of the issue (practical applicability, independent
verification coverage, potential deterministic reclamation) are reported
separately. Also record compile time per configuration, and candidate,
transformed and eliminated bytes without treating one as another. Publish raw
data, commands, environment, revisions and the interval calculations. An agent
other than the one that runs the measurements validates the harness, the
statistics and the conclusion.

## Independence statement

The request was to freeze before further optimisation rule work. **That did not
happen.** These changes under `cmd/`, `internal/` and `pkg/` merged to `main`
after issue #119 was opened (2026-12-21T02:16Z) and before this freeze, listed
from `git log` up to `cca3159`:

- #92 closeout: #122 (reuse containments), #123, #124, #125, #126
- #131 and #132: #134, #136, #139
- #117: #151, #162
- #118: #137, #138, the column-exact identity joins and their fixes
  (`5f9e595`, `a0a6751`, `c0a3ce1`, `6173fb8`), and the removal of the legacy
  reuse engine (`6f55bc9`, `48f790c`)
- #121: #153, #154, #156, #157, #158 (trusted-assumption containment), #159
  (`golife reuse` overlay compile check and shadowed-name rewrites), #160,
  #164 (goto-built loops reported as unsupported)
- #147: #148, #149, #150
- #152 (tests only)

Pull requests open at the freeze: #163 (reuse: typed storage retention,
RT-001), #155 and #166 (native instrumentation), #161 (report paths) and #130
(research notes).

Why selection is still independent of those changes: the workloads did not
exist in the repository and no result for them had been recorded, so no
earlier rule could have been tuned on them (protobuf encoding is mentioned as
not built in `bench/WORKLOADS-DEPS.md`, and `goldmark` appears in the module
graph in `docs/audit/baseline.md`); they were chosen for how common the
library and the task are; and the selecting agent did not read `internal/`, did
not run `golife` or `alloy` on any candidate, and did not read
`bench/RESULTS*`.

The limits of that claim: the selector is an AI agent working in this
repository. It had read the issue, `decision.md` (which describes earlier
workloads and which shapes the transformations handle), commit and PR titles
and, for the flag set above, the `golife reuse -h` text. It also wrote
`work.go` and the hand modes. Independence is procedural, not blind. Open PRs
may merge before the Phase B tool revision is pinned; they were written without
sight of results on this corpus, and from this commit on nobody may tune
against it.
