# alloy — inferred lifetimes for Go

Can ordinary Go code keep goroutines, channels and pointer semantics while a
compiler finds safe places to reclaim memory — with no ownership types, no
explicit frees and no mandatory annotations?

`alloy` is a feasibility proof first, not a compiler fork. The deliverable is
`golife`, a standalone analyser (`go/packages` + `go/ssa`, pinned toolchain)
that explains each decision: for every allocation site it reports the evidence
path, the proposed release point (or the first reason a proof failed), and the
pending checks. Unresolved sites always stay with stock Go's GC.

## Hard target

An allocation returned by a function, transferred to a goroutine, and
reclaimed there after its last (scalar) use — see `cmd/demo`:

```go
func build(n int) []byte   { b := make([]byte, n); b[0] = 7; return b }
func launch(n int, out chan<- byte) { b := build(n); go consume(b, out) }
func consume(p []byte, out chan<- byte) { v := p[0]; out <- v }
```

One-line mutants must defeat the proof: a parent read after the `go`
statement, sending `p[:1]` instead of the scalar byte, storing the pointer in
a global, and similar escapes (paired fixtures under `testdata/`).

## Usage

```sh
go run ./cmd/golife analyse ./cmd/demo            # human-readable diagnostics
go run ./cmd/golife analyse -format=json ./cmd/demo
go run ./cmd/golife coverage ./cmd/demo           # static ownership coverage
go run ./cmd/golife coverage -profile=mem.prof ./cmd/demo # allocation-weighted coverage
go run ./cmd/golife coverage -escape=auto ./cmd/demo      # fuse compiler escape diagnostics
go run ./cmd/golife attribute -profile=mem.prof ./cmd/demo # where allocation cost lives: module/package/function, app vs stdlib vs dependencies vs runtime
go run ./cmd/golife analyse -scope=dependencies ./cmd/demo # also analyse third-party modules (all = + stdlib; -include=pkg,pkg/...)
go run ./cmd/golife summaries -scope=dependencies ./cmd/demo # per-function effect summaries (reads, retention, publication, fresh/alias results) with evidence
go run ./cmd/golife summaries -scope=all -cache=default ./cmd/demo # reuse per-package summaries across runs; reports hits/misses, time, memory
go run ./cmd/golife depreport -profile=mem.prof ./cmd/demo # where each allocation would be reclaimed (caller / dependency / cross-boundary / contract) and how far each gets
go run ./cmd/golife analyse -contracts=contracts.json ./cmd/demo # accept explicit external effect contracts (or -contracts=builtin); decisions that use one say so
go run ./cmd/golife coverage -profile=mem.prof -top-allocation-packages=5 ./cmd/demo # widen scope to the 5 heaviest allocating packages
go run ./cmd/golife run -shadow ./cmd/demo        # logical shadow reclamation simulation
go run ./cmd/golife run -shadow=native ./cmd/demo # native instrumented run with vector-clock checks (-plan=analyser|reclaim|scope|slots|generations)
go run ./cmd/golife verify -differential ./cmd/demo # compare model and native executions
go run ./cmd/golife reclaim ./cmd/demo            # one reclamation plan per allocation
go run ./cmd/golife regions ./cmd/demo            # aggregate ownership and region candidates
go run ./cmd/golife appends ./cmd/demo            # append and growth-storage analysis
go run ./cmd/golife slots ./cmd/demo              # persistent slot ownership analysis
go run ./cmd/golife provenance ./cmd/demo         # decode and reflection creation sites with destination field trees
go run ./cmd/golife reuse -out /tmp/o ./bench/reusebuf  # source-to-source reuse transformation, writes rewritten files and a go build -overlay file
go run ./cmd/golife reuse -growth -typed -regions -out /tmp/o ./pkg  # opt-in strategies (see LIMITATIONS.md)
go run ./cmd/demo                                 # stock Go, unchanged
```

For an existing module, `cmd/alloy` (#131) wraps the same plan-engine
rewrites with the stock toolchain — preview first, then an explicit
opt-in optimised build/test through a temporary `-overlay`:

```sh
go run ./cmd/alloy analyse ./bench/reusebuf       # proposed diffs, site IDs, reasons; never edits the tree
go run ./cmd/alloy diff ./bench/reusebuf          # proposed unified diffs only
go run ./cmd/alloy build -optimise -o /tmp/app ./bench/reusebuf  # fingerprint-matched, no stock fallback on failure
go run ./cmd/alloy test -optimise ./bench/reusebuf
go run ./cmd/alloy suggest ./bench/reusebuf                      # #132: cost-ranked suggestions (static without a profile)
go run ./cmd/alloy suggest -profile=/tmp/mem.prof ./bench/reusebuf  # rank by observed alloc_space/objects
go run ./cmd/alloy explain -site='<site_id from suggest>' ./bench/reusebuf  # one site in detail
go run ./cmd/alloy reuse-check ./...                             # memory used after it went back to a sync.Pool
```

`suggest`/`explain` are read-only (`docs/alloy-suggest.md`): a pprof
allocation profile contributes cost ranking and attribution evidence
only — it never grants eligibility, and measured savings stay with
#119's A/B protocol.

`reuse-check` is read-only too and needs no profile. An empty result does not
show that a program is correct; `docs/alloy-reuse-check.md` has the measured
rates and the limits.

See [`docs/alloy-cli.md`](docs/alloy-cli.md) for supported flags, the
fingerprint rules, exit status and a CI example. `golife` remains the
research analyser.

The build fingerprint in every report pins Go version, GOOS/GOARCH, patterns,
build tags and module versions so results are reproducible.

## Layout

| Path | Role |
|---|---|
| `cmd/golife` | CLI, diagnostics, stable JSON |
| `cmd/alloy` | opt-in preview/build/test wrapper over the plan-engine rewrites (#131; `docs/alloy-cli.md`) |
| `cmd/demo` | the worked example above |
| `internal/load` | build context, package and SSA loading, fingerprint |
| `internal/flow` | control flow, call graph, alias/provenance sets |
| `internal/effects` | parameter, result and capture summaries |
| `internal/lifetime` | obligations and release candidates |
| `internal/check` | independent proof checks for the subset |
| `internal/coverage` | static and allocation-profile-weighted coverage |
| `internal/attribution` | allocation profile grouped by class, module, package, function and location (issue #45) |
| `internal/model` | independent bounded ownership model checker |
| `internal/model/frontend` | SSA-to-model translation used by shadow mode |
| `internal/contract` | trusted external effect contracts |
| `internal/summary` | audited standard-library effect summaries |
| `internal/depclass` | dependency-aware reclamation classification |
| `internal/provenance` | decode and reflection creation sites, destination field trees |
| `internal/reclaim` | reclamation plans per allocation |
| `internal/iterlife` | per-iteration lifetimes in loops |
| `internal/region` | aggregate ownership and region inference |
| `internal/appendgen` | append and storage-generation analysis |
| `internal/slotgen` | persistent slot ownership analysis |
| `internal/ownership` | the ownership decision that every reuse strategy obeys, and its records (#171) |
| `internal/loopown` | asks that decision for the loop strategies; checks that every generic instance was analysed |
| `internal/typedreset` | reset obligations for typed reuse |
| `internal/reuse` | source-to-source reuse backend (buffers, typed, growth, slots, regions) |
| `internal/nativetransform` | native shadow instrumenter |
| `internal/audit` | audit-only difftest harness (see `docs/audit/`) |
| `pkg/nativeshadow` | runtime tracker with vector clocks |
| `pkg/ownership` | shared ownership types |
| `testdata` | small paired programs and expected facts |
| `bench` | standalone synthetic workloads and measurement scripts |
| `docs/audit` | the independent audit (issue #92): reports, findings, decision |

## Research status

An independent audit (issue #92) decided **Proceed with restrictions**. Its
performance gate then failed on 2026-12-24 (#119), which moves the decision to
**Reconsider**: no further investment in transformations, and Alloy is treated
as an analysis tool. Start with the [consolidated audit](docs/audit/README.md), the
[findings register](docs/audit/findings.md), the
[remediation record](docs/audit/remediation.md), the
[decision](docs/audit/decision.md) and the [closeout](docs/audit/closeout/README.md).

- **Supported.** Only the opt-in reuse-by-assignment rewrites of `golife
  reuse`:
  - plan-engine byte buffers;
  - `-typed`;
  - `-growth`;
  - `-regions`.

  Each declines with a named reason whenever its proof does not hold.
- **Switched off.** `-slots` is accepted but rewrites nothing; every store
  declines as `strategy_disabled` (#171).
- **Reuse is not reclamation.** A rewrite reuses storage the program already
  owns. The Go garbage collector stays responsible for all memory, nothing is
  freed, and there is no physical reclamation backend.
- **Release points are reports.** `analyse` candidates and their release
  points are not independently validated across functions. They must not be
  consumed to free memory (`authorises_reclamation:false` in JSON). Do not
  build a reclamation consumer on them.
- **Trusted assumptions.** `-trust-io-contract`, `-trust-decoders` and
  `-contracts` assume behaviour no layer checks. They are restricted, and
  every site that depends on one is reported as conditional.
- **Concurrency and dependencies.**
  - Input is assumed race-free.
  - Native verification covers one package. A channel that crosses into other
    code makes the run incomplete.
  - Calls into code the analysis does not see decline.
  - The standard-library no-retain behaviour is an allowlist, not an
    analysis.
- **Verification limits.**
  - The bounded model checks only its own scope-end release, not the
    analyser's release point.
  - A clean native run is one observed execution, not a proof.
  - Nothing is formally proven.

  Every report labels its evidence basis (LIMITATIONS §17).
- **Performance.**
  - Measured gains are on synthetic workloads built for the pattern
    (`reusebuf`, `appendgrow`, `typedreuse`).
  - No public workload met the 10% CPU bar.
  - Builds carry about a 10% layout effect.
  - The holdout was contaminated.

  Earlier results in `bench/RESULTS-*.md` carry audit notes that mark what was
  superseded or did not reproduce. Real-world applicability has not been shown.
  The continuation test, a frozen holdout v2 against an A/A control (#119), is
  done: 0 of 4 workloads pass, because `golife reuse` rewrote nothing in any of
  them ([result](docs/research/119/README.md)).
- **No backend investment.** Compiler backend work and garbage-collector
  removal are deferred. Follow-up research is tracked in #117 to #121.

## Current model

The analyser (`golife analyse`) transforms nothing and frees nothing. See
[`LIMITATIONS.md`](LIMITATIONS.md) for the full modelled and declined
inventory, with reasoning:

- **Candidate** (release after last use, pending panic-cleanup and
  lowered-liveness checks; strategy
  `deterministic_reclamation_candidate`): direct goroutine transfer,
  spawned-closure capture, generics at instantiations, tuple returns,
  methods, multi-load terminals, branch exits, WaitGroup joined
  borrowing, single-sender/single-receiver unbuffered channel
  transfer, recursive pass-throughs, sequential locals.
- **Region candidates** (recorded separately, no release point):
  closed local cohorts such as linked lists built in a loop. Reports
  also separate the §3 properties (`lifetime_safety`,
  `ownership_closure`, `bounded_retention`, `reclamation_progress`)
  and identify package-level process-lifetime retention roots.
- **Unknown** (fail-closed, with witness): buffered channels, `select`,
  mutex/atomic publication, worker pools, `append`, interface boxing,
  map stores, deferred/panic escapes, parent aliases after transfer,
  ownership forks, library callers, dynamic sharing.

Every `analyse` report also carries an independent bounded
model-check summary (`model_check`) and per-site `verification`
(`model_checked` only when the model checker is sound and complete
for the modelled allocation; otherwise `model_unsupported`,
`model_violation`, or `not_modelled`).

Staged plan: sequential summaries → direct spawn transfer → channel
fixtures → holdout measurement → go/no-go on backend work. The first
three stages are implemented and fixture-tested; measurement follows
the protocol in [`bench/README.md`](bench/README.md).

## Audit

Alloy was independently audited against issue #92: [`docs/audit/README.md`](docs/audit/README.md)
indexes the reports, the consolidated findings register, the remediation record
and the research decision.
The [closeout](docs/audit/closeout/README.md) contained the last open P1
(NATIVE-OPAQUE-001), qualified every verification label by its evidence basis,
bounded CI and subprocess timeouts, and moved open work to issues #117 to #121.

## Licence

Everything in this repository, the analyser and the language in `lang/`, is
under the [Apache License 2.0 with the LLVM exception](LICENSE)
(`Apache-2.0 WITH LLVM-exception`), except the copied parts listed in
[THIRD_PARTY.md](THIRD_PARTY.md), which keep their own licences.
