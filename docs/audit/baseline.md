# Audit baseline and capability inventory (issue #92 §1)

Reviewer: independent baseline reviewer. Finding prefix: `BASE-`.
Pinned revision: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc` (origin/main, 2026-12-20; HEAD subject
"bench: state what native instrumentation covers for typed reuse (#78) (#95)").
This file is the pinned reference for the other audit reviewers. All `file:line` citations are at that revision.

Findings-only phase: no non-test Go source was modified. Evidence is reproducible from the commands quoted below.

## Summary

- Environment pinned (section 1); tests: `go vet` clean; `go test ./...` 27 of 28 test packages pass in two runs; `cmd/golife` fails at the default timeout under load (BASE-002) and, run alone, on one flaky adversarial fixture (BASE-008).
- Benchmarks: recorded claims only, not reproduced (section 3).
- Capability inventory: 22 rows (section 5). Nothing is **Formally proven**; whole-system soundness is **Unknown**; bounded verification is demonstrated on fixtures, not on the demo.
- Findings (all documentation, evidence or process; no soundness defect found at this stage): Confirmed P2 x1 (BASE-001), P3 x7 (BASE-002..008); Hypotheses P2 x1 (BASE-H01), P3 x1 (BASE-H02).

## 1. Environment record

| Item | Value | Source |
|---|---|---|
| Git commit | `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`, clean tree, 144 commits on the branch | `git rev-parse HEAD`, `git status` |
| Go toolchain | `go1.27.5 linux/amd64`, `GOTOOLCHAIN=auto`, go.mod `go 1.27.5` | `go version`, `go.mod:3` |
| OS | `Linux omarchy 7.3.6-11-omarchy #1 SMP PREEMPT_DYNAMIC Wed, 02 Dec 2026 19:36:26 +0000 x86_64 GNU/Linux` | `uname -a` |
| Arch / CPUs | amd64, `GOAMD64=v1`, 6 logical CPUs (`nproc`) shared with the other reviewers | `go env`, `nproc` |
| Build config | `CGO_ENABLED=1` (default, unset), `GOFLAGS` empty, no build tags, no `-race` in CI, no `GOEXPERIMENT` use anywhere in the source (grep) | `go env`, `.github/workflows/ci.yml` |
| Module | `github.com/anicoll/alloy`; tool version string `golife 0.1.0-dev` | `go.mod:1`, `cmd/golife/main.go:29` |
| CI | one job: `go vet ./...`, `go test ./...` (no `-race`, no `-timeout`), smoke `go run ./cmd/demo` and `go run ./cmd/golife analyse -format=json ./cmd/demo` | `.github/workflows/ci.yml` |
| Formal artefacts | none (no `.tla`, `.v`, `.lean`, `.thy` anywhere in the tree); no fuzz targets (`testing.F` absent) | `find`, `grep` |

### Dependencies

Direct (`go.mod`): `github.com/google/pprof v0.0.0-20261016150608-1facf8f91b50`, `golang.org/x/tools v0.54.0`.
Indirect: `golang.org/x/mod v0.44.0`, `golang.org/x/sync v0.25.0`.
`go list -m all` additionally resolves: `chzyer/readline v1.5.1`, `google/go-cmp v0.6.0`,
`ianlancetaylor/demangle v0.0.0-20250417193237-f615e6bd150b`, `yuin/goldmark v1.4.13`, `golang.org/x/net v0.65.0`,
`golang.org/x/sys v0.51.0`, `golang.org/x/telemetry v0.0.0-20261209163622-71384a4e5764` (module-graph only).
The analyser's soundness depends on `golang.org/x/tools v0.54.0` `go/ssa` and `go/packages` (the SSA is the analysed
semantics; LIMITATIONS §4 `lowered_pointer_liveness` records that production-compiler lowering differs).
`golife` uses `go/packages`, which shells out to the `go` command, and `golife reuse -typed`, `coverage -escape=auto`
and the native modes also run `go build` / `go run` of generated code, so the host toolchain is part of the trust base.

### Experimental features, subcommands and flags

There are no compile-time or environment feature flags. Everything is selected by `golife` subcommand and flag
(`cmd/golife/main.go:41-70`; flag definitions cited per file):

| Subcommand | Purpose | Notable flags | Analysis-only? |
|---|---|---|---|
| `analyse` (`main.go:82`) | per-site decision, evidence path, release point, `model_check`, `verification` | `-format -tags -dir -profile`, scope flags (`scope.go:27-31`): `-scope=application\|dependencies\|all`, `-include`, `-max-functions`, `-contracts=<file>\|builtin`, `-top-allocation-packages` | yes |
| `coverage` (`main.go:206`) | static and allocation-weighted coverage | `-profile -escape(=auto) -runtime-metrics -transform -pipeline -native-plans -trust-io-contract` + scope flags | yes |
| `attribute` (`attribute.go`) | profile attribution by class/module/package/function/location | `-profile -by -top -no-resolve` | yes |
| `summaries` (`summaries.go`) | per-function effect summaries, per-package cache | `-package -cache` + scope | yes |
| `depreport` (`depreport.go`) | where an allocation could be reclaimed (caller, dependency, contract) | `-profile -escape -top` | yes |
| `reclaim` (`reclaim.go`) | reclamation plans (`internal/reclaim`) | `-all` | yes |
| `regions` (`regions.go`) | aggregate ownership / region plans | scope flags | yes |
| `appends` (`appends.go`) | append backing-storage generations | `-profile` | yes |
| `slots` (`slots.go`) | persistent container-slot ownership | | yes |
| `provenance` (`provenance.go`) | reflection/dependency allocation provenance | `-profile -retained -go-version -app-packages -ops` | yes |
| `run` (`shadow.go:34-44`) | `-shadow=model` (SSA simulation) or `-shadow=native` (instrumented execution; logical release only) | `-exec -timeout -program-args -plan=analyser\|reclaim\|regions\|generations\|slots\|scope -plan-mutate=before\|early\|force\|retire\|retire-always -overhead -race` | executes target; never frees |
| `verify` (`verify.go:77-84`) | differential model-vs-native | `-differential -timeout -plan -plan-mutate -emit-fixture` | executes target |
| `reuse` (`reuse.go:50-63`) | **source transformation** emitting rewritten files plus `go build -overlay` | `-out -max-retain(default 1 MiB) -engine=plan\|legacy\|compare -regions -growth -slots -typed -typed-seed(fault injection) -typed-escape(default true) -trust-decoders -trust-io-contract` | **no: rewrites source** |

Experimental/assumption-bearing flags: `-trust-io-contract` (accepts documented io no-retain rule, an assumption),
`-trust-decoders` (accepts a *observed, undocumented* no-retain behaviour of `encoding/json|xml|gob`; `reuse.go:62`),
`-typed-seed` (verification only: injects a deliberate fault), `-plan-mutate` (seeds an incorrect plan),
`-typed-escape=false` (transforms allocations the compiler keeps on the stack), `-contracts` (user-supplied external behaviour).

### Supported transformation strategies

`golife reuse` is the only component that changes program text. Nothing is ever freed; the stock collector is retained
and "reclamation" means *reuse of storage by assignment/reset* (LIMITATIONS §9, §11.1, §12.5, §13.4, §14.2).

| Strategy (flag) | Rewrites | Eligibility authority | Package |
|---|---|---|---|
| per-iteration `[]byte` buffer reuse (default; `-engine=plan\|legacy\|compare`) | `v := make([]byte, n)` directly in a loop body becomes a retained buffer | plan engine = `internal/reclaim` + `internal/iterlife`; legacy = transformer's own escape rules | `internal/reuse/reuse.go` |
| region slab (`-regions`) | >=2 pointer-free `make([]byte,n)` in one iteration share one slab | `internal/region` | `internal/reuse` (`region_test.go`) |
| growth buffer reuse (`-growth`) | `var buf []byte` grown by `append` in a loop body, retained, reset `buf = buf[:0]` | `internal/appendgen` plans | `internal/reuse/growth.go` |
| slot reuse (`-slots`) | `d := make([]byte,n); X[i] = d` reuses the slot's previous storage when `cap(old) >= n` | `internal/slotgen` only | `internal/reuse/slots.go` |
| typed reuse (`-typed`) | struct (`&T{}`, `new(T)`, `var x T`) or `make([]T,n)` of a pointer-containing T in a loop body reset by assignment / `clear` | `internal/reclaim` typed plans + `internal/typedreset` | `internal/reuse/typed.go` |

Reported but never transformed: `deterministic_release`, `region_reuse` (plan strategies, `internal/reclaim/reclaim.go:44-52`),
`deterministic_reclamation_candidate` (analyser candidates), `region_candidate`, `generation_retirement`, `bounded_rotation`.

## 2. Existing test results

Commands (run in this worktree, at the pinned revision, no source changes):

```
go vet ./...
go test -count=1 ./...        # run A
go test -count=1 ./...        # run B (flakiness check)
```

**Noise warning.** Other reviewers ran compile- and test-heavy jobs on the same 6-core machine throughout
(load average 20 at the time of the first run, against 6 cores). All timings below are inflated and
non-comparable, and `cmd/golife` hit the default 10 minute `go test` package timeout under that load (see below).
Timings must not be read as performance data.

`go vet ./...`: exit 0, no diagnostics.

`go test -count=1 ./...`: 50 packages; 22 have no test files (`bench/appendgrow bytepipeline cliparse jsondecode pprofparse provdecode regioncohort regionretention slogbench slotcache tmplrender typedreuse`, `bench/internal/measure`, six `bench/results/v3/*/gen*` programs, `cmd/demo`); 28 have tests.
Both full runs: 27 packages `ok`, **`cmd/golife` FAIL** (default 10 minute package timeout, see BASE-002). Wall time per package, run A then run B (seconds; inflated by contention, load average 20-37 on 6 cores):

| Package | Run A | Run B |
|---|---|---|
| `bench/compress` | ok 0.015s | ok 0.017s |
| `bench/httpreq` | ok 0.013s | ok 0.012s |
| `bench/jsonparse` | ok 0.009s | ok 0.025s |
| `bench/mutablecache` | ok 0.005s | ok 0.035s |
| `bench/pair` | ok 0.010s | ok 0.033s |
| `bench/reusebuf` | ok 0.045s | ok 0.077s |
| `cmd/golife` | FAIL 600.050s | FAIL 600.020s |
| `internal/appendgen` | ok 20.388s | ok 58.727s |
| `internal/attribution` | ok 0.014s | ok 0.012s |
| `internal/contract` | ok 0.008s | ok 0.033s |
| `internal/coverage` | ok 46.295s | ok 138.167s |
| `internal/depclass` | ok 4.423s | ok 12.914s |
| `internal/effects` | ok 7.894s | ok 21.096s |
| `internal/flow` | ok 12.311s | ok 34.367s |
| `internal/iterlife` | ok 9.108s | ok 27.152s |
| `internal/lifetime` | ok 159.410s | ok 338.356s |
| `internal/load` | ok 2.967s | ok 8.494s |
| `internal/model` | ok 0.011s | ok 0.024s |
| `internal/model/frontend` | ok 11.512s | ok 27.365s |
| `internal/nativetransform` | ok 0.014s | ok 0.030s |
| `internal/provenance` | ok 7.590s | ok 18.952s |
| `internal/reclaim` | ok 24.751s | ok 66.308s |
| `internal/region` | ok 18.202s | ok 52.174s |
| `internal/reuse` | ok 104.234s | ok 196.480s |
| `internal/slotgen` | ok 5.419s | ok 18.850s |
| `internal/typedreset` | ok 1.704s | ok 6.350s |
| `pkg/nativeshadow` | ok 0.015s | ok 0.026s |
| `pkg/ownership` | ok 0.007s | ok 0.047s |

Flakiness: apart from `cmd/golife`, no package changed result between runs A and B (timings differ by up to 2.7x, from load only).
Because `cmd/golife` timed out in both runs, I ran it alone with an explicit timeout:
`go test -count=1 -timeout 90m -v ./cmd/golife` (load average 22-26). Result: **FAIL after 860.6 s**; 41 of 42 top-level tests passed and
`TestNativeAdversarialDetection/channel_signal_class/P8/0` failed ("intended violation not detected"; observed `[outstanding_release unsynchronized_release]`, expected `use_after_free`).
The next repetition `P8/1` passed. I traced this to a racy fixture, not to the checker (BASE-008, with a reproducer and a measured miss rate of about 2%).
Slowest `cmd/golife` tests in that run: `TestNativeAdversarialDetection` 201 s, `TestNativeSyncSeededFixtures` 120 s, `TestRegionsRejectsBadScope` 117 s,
`TestSeededRetirementIsDetectedAtTheSurvivingReader` 66 s (most spawn `go build` of instrumented code).

Additional run (not part of CI): `go test -race -count=1 ./pkg/... ./internal/model/... ./internal/nativetransform` passes (`pkg/nativeshadow` 1.07 s, `internal/model/frontend` 45 s). CI never runs `-race`.

Total test functions by package (top-level `func Test`): cmd/golife 42; pkg/nativeshadow 25; internal/lifetime 35; internal/model 26; internal/effects 17; internal/reuse 17; internal/attribution 17; internal/model/frontend 16; appendgen 14; coverage 13; nativetransform 13; region 12; provenance 9; reclaim 8; flow 7; depclass 6; slotgen 5; typedreset 5; contract 4; iterlife 4; pkg/ownership 4; load 2; check 0; summary 0.


## 3. Existing benchmark results (recorded claims, not reproduced)

No benchmark was re-run: the machine is shared, so timings would be invalid. A later performance reviewer reproduces them.
Every row is a claim made by the repository, with its source. None is evidence of correctness; they are
investment/performance evidence only. Recorded environment for all of them: go1.27.5, linux/amd64, 6 CPUs, `GOMAXPROCS=2`,
one shared desktop machine, no cpuset isolation (`bench/RESULTS-v2.md` "Limits").

| Claim | Value as recorded | Source |
|---|---|---|
| Hand-reuse proxy, holdout `jsonparse` (7 pairs) | median 1.11x ops/s (about 9.6% lower CPU/op, below the 10% threshold); bytes/op 6883 to 497 | `bench/HOLDOUT.md:30-35` |
| Hand-reuse proxy, holdout `mutablecache` (7 pairs) | median 2.9x (about 66% lower CPU/op); bytes/op 64.4 to 0.3 | `bench/HOLDOUT.md:36-38` |
| Holdout v1 status | "§07 backend investment criteria **not established**"; frozen 2026-12-19, "not to be used for tuning" | `bench/HOLDOUT.md:3-6,44-49`, `bench/holdout-v1.json` |
| `reusebuf` generated reuse (issue #20, 12 pairs) | CPU/op 0.874 [0.844, 0.901]; p99 0.816; peak RSS 0.983; bytes/op 0.116; reproduced on rerun at 0.892 | `bench/RESULTS-v2.md` paired table and "Reproduction check" |
| `httpreq` generated reuse | recorded CPU/op 0.888 **did not reproduce**: reruns 0.929 and 0.941; document says treat about 7% as the better figure | `bench/RESULTS-v2.md` "Reproduction check" |
| `compress` generated reuse | CPU/op 0.984 (1.6% gain); bytes allocated -44% | `bench/RESULTS-v2.md` |
| Earlier -50% peak RSS for `reusebuf` | **withdrawn** (artefact of corpus size); `REUSE.md` marked superseded | `bench/RESULTS-v2.md` top, `bench/REUSE.md:1` |
| Tuned GC (GOGC=400) | CPU 0.89-0.99 of stock, peak RSS +73% to +127% | `bench/RESULTS-v2.md` |
| Analyser verified byte coverage (issue #20) | 0% on all four workloads; transformed bytes rested on the transformer's own escape rules | `bench/RESULTS-v2.md` coverage section |
| Plan engine vs legacy (issue #44, 10 pairs) | reusebuf plan 0.893 vs legacy 0.891; httpreq 0.907 vs 0.953 (called "least stable, unproven"); compress 0.990 vs 0.983; peak RSS about 1.0 everywhere | `bench/RESULTS-v3.md` paired table |
| Pipeline (issue #44) | reusebuf static-satisfied 100%, transformed 99.97%; httpreq/compress conditional on `io_no_retain` (60.8% / 99.4%); pprofparse 0% | `bench/RESULTS-v3.md` pipeline table |
| Native plan verification (issue #44) | `observed_clean` for reusebuf (1280 generations), httpreq (320), compress (80), at `-ops=20` | `bench/RESULTS-v3.md` "Native plan verification" |
| §8 decision (issue #20) | "Continue research. Do not invest in a compiler backend yet." | `bench/RESULTS-v2.md` "§8 backend investment decision" |
| Regions (issue #46) | slab about 20% *slower* than individual reuse; not worth investing as a pointer-free slab; jsonparse cost is document-owned storage (85.8% `reflect.growslice`) | `bench/RESULTS-regions.md` §4-5 |
| Append (issue #75) | growth in application code about 0% of bytes in 8 workloads; 3 synthetic workloads concat/encoder/logline remove about 99% of allocations, 0-10% faster than manual | `bench/RESULTS-append.md` §1-3, `bench/results/append/` (3 alternating runs, "not a statistical protocol") |
| Slots (issue #76) | array-slot reuse gain about 40% on synthetic `slotcache`; map slots not extended (14% hand gain); a 10% unexplained slowdown on an untouched `mapcache` workload is the stated noise floor | `bench/RESULTS-slots.md` |
| Dependency scope (issue #45) | application-only coverage `pprofparse` 0%, with dependencies 49%, with stdlib 64%; `httpreq` 60.8% to 95.6% | `bench/RESULTS-DEPS.md` |
| Provenance (issue #77) | 97.9% of `jsondecode` bytes attributed to verified helpers; caller-provided destination reuse 92.6% of holdout bytes (measured via `populated` case) | `bench/RESULTS-provenance.md` |
| Typed reuse (issue #78, 10 pairs, 2000 batches x 100) | recslices wall 0.72, typedslice 0.54 (p99 0.19), recscalar 0.97, recstrings 0.92, recptrs 1.01 (indistinguishable), nested 0.91; peak RSS 0.48-0.52 for the first three; build 0.25 s vs 0.25 s | `bench/RESULTS-typed.md`, `bench/results/typed/` |
| Typed holdout `jsonparse` | stock 35188 ops/s, 70 allocs, 6884 B; manual 37972, 57, 497; `-typed` 37658, 59, 849 | `bench/RESULTS-typed.md` "Holdout: bench/jsonparse" |
| Typed holdout `jsondecode` | no site found, "no number is reported" | `bench/RESULTS-typed.md` |
| Native overhead | about ten microseconds per tracked access; orders-of-magnitude slowdown on access-heavy programs | `LIMITATIONS.md:261-272`, `pkg/nativeshadow/bench_test.go` |

Observations for the performance reviewer: (a) peak RSS is a whole-process `ru_maxrss` including setup (`RESULTS-v2.md` "Limits");
(b) several figures are single machine, 3-12 pairs, shared desktop; (c) the typed evaluation's own text concedes wall-time gains for
scalar/string/pointer records "sit near the noise floor on a shared machine" (`RESULTS-typed.md` "Limits"); (d) `bench/reproduce.sh`,
`eval-typed.sh`, `eval-slots.sh`, `eval-deps.sh`, `eval-provenance.sh` are the reproduction entry points.

## 4. Known limitations (summary of `LIMITATIONS.md`, 743 lines)

| Section | What it records |
|---|---|
| Preamble (1-30) | three decisions: `candidate` (not a checked proof), `region_candidate` (no release point), `unknown`; four independent properties `lifetime_safety`, `ownership_closure`, `bounded_retention`, `reclamation_progress`, each "relative to the modelled subset" |
| §1 Concurrency (31-61) | modelled: direct `go f(x)`, sole-use closure, joined `WaitGroup` borrowing (single-block parent, constant `Add(1)`), unbuffered single-sender/receiver channel, grandchild chain. Declined: buffered channels, `select`, mutex/atomic publication, worker pools, early/aliased/reused/variable-delta/conditional `WaitGroup`, deferred access after `Done`. Data-race freedom is an **assumed input** |
| §2 Storage/aliasing (62-88) | modelled: fresh `make`, returns, tuples, methods, generics at instantiation, recursion. Declined: `append` on tracked storage, map stores, fields as hiding places, interface boxing (flow checker; the model treats it as alias), deferred closures, panic values, general loops, unknown/dynamic callees, out-of-module bodies (superseded by `-scope`), channels from calls/globals |
| §3 Cycles (89-98) | cyclic/linked local cohorts are only `region_candidate`; global-retained cohorts unknown; runtime acyclicity is **not** proved |
| §4 Pending (99-115) | `panic_cleanup` and `lowered_pointer_liveness` pend on every candidate: go/ssa differs from the compiler's lowered SSA |
| §5 Not attempted (116-131) | compiler backend, pointer-containing backend, strict GC-free executable, reference counting, regions as release mechanism; provenance walks cap at 20,000 values (fail closed); no field-depth or call-context limits |
| §6 Strategies (132-149) | `stack_or_eliminated`, `deterministic_reclamation_candidate`, `region_candidate`, `tracing_gc_fallback` |
| §7 Extension rule (150-158) | a rule lands only with a candidate fixture, a mutant fixture and a moved table row |
| §8 Native shadow (159-303) | perturbation (tracker mutex, ~10 us/access), clock joins over-order (can hide, never invent), only executed paths, subset limited to single root `package main`, syntactic access instrumentation, line-matched plans, unsupported `select`/method `go`; a clean run "is evidence, never a proof" (§8.3 table) |
| §9 `reuse` (304-352) | `[]byte` only; own escape rules; `-trust-io-contract` is an assumption; soundness argument is "escape rules plus differential tests, not a mechanised proof" |
| §10 Coverage (353-378) | stack, candidate, checked, region_candidate, transformed, unknown; bounds `[matched, matched+ambiguous+unmatched]`; `compiler_eliminated` allocations invisible |
| §11 Plans/iterlife (379-459) | static vs conditional eligibility; native/bounded verification **cannot promote** conditional obligations; "Not covered: pointer-containing elements (the plan declines reuse)" (stale, see BASE-003) |
| §12 Regions (460-589) | pointer-containing regions declined; native region events; slab reuse; reflect-made allocations have no SSA site |
| §13 Appends (590-718) | generations vs headers; strategies A-D, only B applied; native observation limited to `x = append(x, ...)` |
| §14 Slots (719-743) | fixed-size arrays only; concurrency blocks; native slot events; per-slot reuse bounded by `-max-retain` |

Not present in `LIMITATIONS.md` at the pinned revision: any section for typed reuse (#78), provenance (#77), dependency
scope/summary cache/contracts (#45) or `golife attribute` / `depreport` limits (see BASE-003).

## 5. Capability inventory

Classification used (issue #92 §1, applied strictly):

- **Implemented**: code exists and is reachable from a CLI or package API.
- **Tested**: a reproducible test in the repository exercises the behaviour (I read the test to confirm it exercises the stated claim, not only that it passes).
- **Observed**: behaviour witnessed during an execution of a real program (profile, native run, benchmark).
- **Bounded verified**: checked by the explicit-state model checker within stated bounds. Default bounds: 4 goroutines, channel depth 1, 2000 steps/schedule, 64 allocations (`internal/model/model.go:194-204`). Reported per site only as `model_checked`.
- **Conditionally established**: holds only under recorded assumptions (race-free input, `io_no_retain`, `decoder_no_retain`, user contracts, go/ssa fidelity).
- **Statically established**: follows from the analyser's own static rules. This says the *rule* fired, **not** that the rule is sound.
- **Formally proven**: none. No mathematical proof, proof assistant or mechanised model exists in the repository.
- **Unsupported**: deliberately declined (fails closed as `unknown`).
- **Unknown**: insufficient evidence at this baseline.

A passing test is "Tested". "Statically established" is applied only where the analyser itself concludes something by its static rules, and is always
qualified by LIMITATIONS §4: `panic_cleanup` and `lowered_pointer_liveness` remain pending on every candidate, so no candidate is a checked proof.

| # | Capability (issue Background) | Package / entry points | Classes | Evidence and reservations |
|---|---|---|---|---|
| 1 | SSA-based ownership inference (single-owner release candidates) | `internal/load`, `internal/flow`, `internal/check`, `internal/lifetime`; `golife analyse` | Implemented; Tested; Statically established (rule-relative); Conditionally established (race-free input, go/ssa fidelity) | `internal/lifetime/lifetime_test.go`: `TestTargetTransferCandidate`, `TestClosureSpawnCandidate`, `TestMutantsUnknown`, `TestBranchTwoExitsCandidate`, `TestDemoPatterns`, `TestDemoCandidate`, `TestRecursivePassthroughCandidate`; paired fixtures `testdata/{target_transfer,parent_read,spawn_return_fork,subslice_closure,global_store,...}`. `internal/check` has **no tests of its own** (0 test files) and is only exercised through `lifetime`. Soundness of the rules: Unknown (no proof, no independent oracle except capability 6) |
| 2 | Interprocedural lifetime analysis (effect summaries, bottom-up, cached) | `internal/effects`, `internal/summary`; `golife summaries` | Implemented; Tested; Statically established (rule-relative) | `internal/effects` 17 tests incl. `TestBottomUpSummariesEqualWholeProgramFixpoint`, `TestWarmRunHitsEverythingAndMatchesCold`, `TestSourceChangeInvalidatesPackageAndDependentsOnly`, `TestConfigurationChangesNeverShareEntries`; `testdata/summaries`. `internal/summary` has no tests (audited library tables are exercised via `internal/contract` tests such as `TestBuiltinContractsKeepTheirOwnEvidenceClass`) |
| 3 | Alias and backing-storage tracking (slice headers vs backing, subslices, interior pointers, closures) | `internal/flow` provenance walker, `internal/iterlife`, `internal/appendgen` | Implemented; Tested; Statically established (rule-relative) | `testdata/subslice_closure`, `append_escape`, `return_field`, `interface_send`; `internal/iterlife` 4 tests + `testdata/iterlife`; field-insensitive; `append`/map/interface-boxing declined by the flow checker (LIMITATIONS §2) |
| 4 | Goroutine ownership transfer (direct `go`, closure, chain, unbuffered single sender/receiver channel) | `internal/flow`, `internal/check` | Implemented; Tested; Statically established (rule-relative); Conditionally established (race-free input) | `TestTargetTransferCandidate`, `TestClosureSpawnCandidate`, `TestChannelTransferCandidate`, `TestGrandchildChainCandidate`; fixtures `target_transfer`, `closure_spawn`, `slice_send`, `grandchild_chain`. Buffered channels, `select`, worker pools, fan-out: **Unsupported** (`channel_buffered`, `select_send`, `worker_pool`) |
| 5 | Synchronization-aware lifetime inference: joined `WaitGroup` borrowing | `internal/check` wait mode | Implemented; Tested; Statically established (rule-relative); Bounded verified on fixtures (`model_checked_join`) | `TestWaitGroupJoinedCandidate`, `TestWaitGroupDeferredDoneCandidate`; 9 negative `TestWaitGroup*Unknown` tests over `testdata/waitgroup_*` (early done, no add, alias, reuse, variable delta, conditional wait, mutex dones, deferred access, unrelated done, grandchild). Multi-block joined parent: Unsupported |
| 6 | Synchronization: mutex/atomic publication | none | **Unsupported** | `testdata/mutex_publication` -> `unknown`; LIMITATIONS §1 |
| 7 | Bounded model checking (independent model of ownership + goroutine interleavings) | `internal/model`, `internal/model/frontend`; embedded in `golife analyse` as `model_check` / per-site `verification` | Implemented; Tested; **Bounded verified** only for sites reported `model_checked` | `internal/model/model_test.go`, `shadow_test.go` (`TestJoinedBorrowSafe`, `TestReadAfterFree`, `TestDoubleRelease`, `TestReleaseSurvivingAlias`, `TestUnsupportedFailsClosed`), `frontend` 16 `TestTranslate*` incl. fail-closed cases, `lifetime`: `TestModelCheckSoundMarksSiteChecked`, `TestModelCheckViolationDowngradesCandidate`, `TestModelCheckUnsupportedFailsClosed`. **Observed at baseline**: `go run ./cmd/golife analyse -format=json ./cmd/demo` gives 21 sites, 6 candidates, and all 21 `verification: model_unsupported` (`model_check.sound=false`, violations `call_unknown` on `Println`), i.e. the headline demo has zero bounded-verified sites (BASE-005). Independence: same go/ssa input as the analyser, so frontend-fidelity errors are correlated (assessed in §8 review) |
| 8 | Native shadow instrumentation (source-to-source, logical release, vector-clock ordering) | `pkg/nativeshadow`, `internal/nativetransform`; `golife run -shadow=native` | Implemented; Tested; Observed (executed paths and schedules only) | `pkg/nativeshadow` 25 tests (`TestUseAfterFreeDetection`, `TestConcurrentAccessDetection`, `TestReleaseUnorderedWithoutSync`, `TestSeededRegionFailuresAreDetected`, `TestSlotRetirementCatchesSurvivingReader`), `cmd/golife/native_*_test.go` over `testdata/native_*`, `testdata/adversarial*`, `TestNativeAdversarialDetection`, `TestUnsupportedGoShapesFailClosed`, `TestUnsynchronisedFixturesAreNotAcceptedAsSafe`. Supported subset: single `package main`; `select` is a gap. A clean native run is "evidence, never a proof" (LIMITATIONS §8.3). `TestNativeAdversarialDetection` is flaky at about 2% per run of one fixture (BASE-008). Passes under `-race` for `pkg/...`, `internal/model/...`, `internal/nativetransform` (run in this review) |
| 9 | Differential verification (model vs native) | `cmd/golife/verify.go`; `-differential` | Implemented; Tested (mostly on **hand-built synthetic reports**) | `cmd/golife/differential_test.go` constructs `NativeReport`/`model.ShadowReport` literals directly; end-to-end only via `TestVerifyEmitsReplayableFixture`, `TestDifferentialFlagsInvalidatedPlan` and fixture runs. Agreement is not proof (LIMITATIONS §8.3) |
| 10 | Allocation-weighted coverage | `internal/coverage`, `internal/attribution`; `golife coverage`, `attribute` | Implemented; Tested; Observed (profile-weighted) | `internal/coverage` 13 tests (`escape_test`, `pipeline_test`, `v2_test`), `internal/attribution` 17 tests. Coverage measures what the analyser *classifies*, not whether the classification is sound; `checked` is bounded-verified or native-observed, never a proof |
| 11 | Analyser-driven reclamation plans | `internal/reclaim`, `internal/iterlife`; `golife reclaim` | Implemented; Tested; Statically established (loop subset, rule-relative); Conditionally established (`io_no_retain`, `decoder_no_retain`) | `internal/reclaim` 8 tests (`reclaim_test.go`, `typed_test.go`); `TestNativeVerifiesReclamationPlans`; `testdata/native_reclaim_*`. Native observation does not promote conditional obligations (LIMITATIONS §11) |
| 12 | Automatic source transformation: byte buffer reuse | `internal/reuse/reuse.go`; `golife reuse` | Implemented; Tested (differential stock-vs-rewritten output); Observed (benchmarks); Conditionally established under `-trust-io-contract` | `TestTransformPreservesBehaviour` (8 positive shapes), `TestTransformRejectsEscapingBuffers` (14 rejected shapes), `TestTrustIOContractIsOptInAndMarked`, `TestPlanEngine*`; `cmd/golife` end-to-end tests that `go build -overlay` and run. Soundness argument "is the escape rules and the differential tests, not a mechanised proof" (LIMITATIONS §9) |
| 13 | Region inference and aggregate lifetime management | `internal/region`; `golife regions`; `reuse -regions` | Implemented; Tested; Statically established (analysis only, never a release point) | `internal/region` 12 tests, `TestRegionsCommandReportsCohort`, `reuse/region_test.go`, `testdata/region_*`; `TestNativeVerifiesRegionPlans`; `bench/RESULTS-regions.md` found slab reuse slower than per-site reuse |
| 14 | Append backing-storage generations; growth reuse | `internal/appendgen`; `golife appends`; `reuse -growth` | Implemented; Tested; Observed natively for `x = append(x, ...)` only | `internal/appendgen` 14 tests, `TestReuseGrowthEndToEnd`, `TestSeededIncorrectGenerationRetirementIsDetected`, `TestAppendObservesInPlaceAndReplacement`, `testdata/appendgen`, `native_append`. Other append shapes are gaps; `slices.Grow`, reflection unmodelled |
| 15 | Persistent state / storage replacement (slots) | `internal/slotgen`; `golife slots`; `reuse -slots` | Implemented; Tested; Observed (native slot events on fixtures only) | `internal/slotgen` 5 tests, `TestReuseSlotsEndToEnd`, `TestSlotPlanRetiresReplacedValuesCleanly`, `TestSeededRetirementIsDetectedAtTheSurvivingReader`, `TestLockDoesNotBoundReaderLifetimeNatively`, `testdata/slot_reuse`, `native_slots`. Arrays only; maps and slices Unsupported; any `go`-reachable store/reader blocks |
| 16 | Typed (pointer-containing) record and slice reuse | `internal/typedreset`, `internal/reuse/typed.go`, `internal/reclaim`; `reuse -typed` | Implemented; Tested (output equality plus 7 seeded faults detected); Conditionally established under `-trust-decoders` | `TestTypedReusePreservesBehaviour`, `TestSeededTypedFaultsAreDetected`, `TestDecoderDestinationNeedsTheAssumption`, `TestGeneratedTypedCodeIsOrdinaryGo`, `TestReuseTypedEndToEnd`, `TestNativeVerifiesTypedPlans`, `internal/typedreset` 5 tests. Typed **slices** are decided in `internal/reuse`, outside the plan the native engine reads, so they have only differential checks (`RESULTS-typed.md` "Limits"). GC-compatibility argued, not proved (`LIMITATIONS` §12.3 text predates #78) |
| 17 | Dependency-aware ownership analysis (scope, contracts, dep classification) | `internal/load` scope, `internal/contract`, `internal/depclass`, `internal/summary`; `-scope`, `-contracts`, `depreport` | Implemented; Tested; Conditionally established (contracts are user/auditor assumptions) | `internal/contract` 4 tests (`TestContractLiftsAnUnanalysedCalleeAndStaysConditional`, `TestRetainingContractNeverUnlocksAnything`, `TestContractNeverOverridesAnAnalysedBody`), `internal/depclass` 6, `TestCrossPackageLifetimePairedFixtures`, `testdata/scope_deps`, `xpkg`. Built-in "audited" contract tables have no independent audit record in repo (Unknown) |
| 18 | Allocation provenance for reflection/dependency allocations | `internal/provenance`, `pkg/ownership`; `golife provenance` | Implemented; Tested; Observed (profile + heap walk) | 9 + 4 tests, `TestProvenanceProfileJoin`; `bench/RESULTS-provenance.md`. Analysis only; feeds a research decision, no transformation |
| 19 | Allocation attribution / dependency-cost reporting | `internal/attribution`; `golife attribute` | Implemented; Tested; Observed | 17 tests; profile-driven |
| 20 | Fail-closed `unknown` decision for everything else (maps, interfaces, select, defer/panic, library callers) | all checkers | Implemented; Tested | Mutant/negative fixtures per LIMITATIONS §1-3. Negative coverage is by enumerated fixtures only; no generator or fuzzer (no `testing.F`) |
| 21 | Whole-system soundness ("Alloy never wrongly concludes an allocation is reclaimable") | n/a | **Unknown**. Not Formally proven | No proof, no mechanised model, no differential oracle independent of go/ssa, no fuzz/property tests; the repository's own wording: candidates are "evidence, not transformations" (LIMITATIONS §4) |
| 22 | Physical deallocation / backend freeing / GC-free execution | none | **Unsupported** (not attempted) | LIMITATIONS §5; reclamation is reuse-by-assignment only |

## 6. Findings

Severity per issue #92 §15 (P0 unsound transformation, P1 likely unsound / invalid verification, P2 weakens evidence or process, P3 doc/maintenance).
All findings below are about the baseline's documentation, evidence or process; none shows a miscompilation. Soundness probing belongs to the
other review areas. Reproducers, where a command is needed, are quoted in the finding; no source was mutated.

### 6.1 Confirmed

#### BASE-001 — Holdout v1 was not held out; the transformer changed after seeing it
- Severity: P2. Status: Confirmed (documentary). Classification affected: capability 16 evidence.
- Revision: `8025452`. Locations: `bench/HOLDOUT.md:3-6` ("not to be used for tuning inference rules before their results are recorded"), `bench/holdout-v1.json`, `bench/RESULTS-v2.md` "Frozen holdouts (v1)" (`golife reuse` finds no opportunity in either), `bench/RESULTS-typed.md:94`.
- Observation: `RESULTS-typed.md:94` says of the frozen holdout `bench/jsonparse`: "Before the callee-following change the site was rejected (`callee_retains`); afterwards it transforms." A transformer rule was therefore changed after the holdout was observed to be rejected, and the same holdout is then reported as a typed-reuse win (35188 to 37658 ops/s). Separately, `RESULTS-typed.md:104` labels `bench/jsondecode` "Holdout", but `holdout-v1.json` lists only `jsonparse` and `mutablecache`; `jsondecode` is a development/evaluation workload. `bench/HOLDOUT.md:44-49` still says "Alloy-generated reclamation does not exist yet", which is false at this revision.
- Expected: a frozen holdout is evaluated once with the pre-registered configuration; later rule changes are reported as post-hoc or a new holdout is frozen.
- Impact: the "holdout" evidence for the typed-reuse decision (`RESULTS-typed.md` Decision) is development evidence. This does not affect soundness, but it overstates generalisation.
- Recommendation: record the commit at which `jsonparse` was first observed rejected, label the result post-hoc, freeze a holdout v2 (untouched) before any further rule work.
- Verification: reproduce by reading the cited lines; no run needed.

#### BASE-002 — `go test -count=1 ./...` fails on `cmd/golife` at the default timeout on a loaded machine; suite has no time budget
- Severity: P3 (process). Status: Confirmed on this machine, **load-dependent**.
- Locations: `cmd/golife/*_test.go` (about 30 tests that `go build` and exec subprocesses, e.g. `reuse_growth_test.go:62`), `.github/workflows/ci.yml` (no `-timeout`).
- Observation: both full runs ended with `panic: test timed out after 10m0s` / `FAIL github.com/anicoll/alloy/cmd/golife 600.0s` (run A in `TestReuseGrowthEndToEnd`, run B in `TestSeededRetirementIsDetectedAtTheSurvivingReader`) while load average was 20-37 on 6 cores. All other packages passed in both runs. Run alone with `-timeout 90m` it completed in 860 s and then failed for an unrelated reason (BASE-008), so the timeout is a load symptom while the isolated failure is a distinct, real flake.
- Impact: the suite's wall time scales with machine load because tests shell out to `go build`; a failure here is a timeout, not a logic failure, and could be misread as flakiness (or hidden by raising `-timeout`). Later reviewers running tests concurrently should pass `-timeout` explicitly.
- Reproduction: `go test -count=1 ./cmd/golife` under heavy CPU load; compare `go test -count=1 -timeout 90m -v ./cmd/golife`.

#### BASE-003 — `LIMITATIONS.md` omits #77/#78/#45 capabilities and contradicts typed reuse
- Severity: P3. Status: Confirmed.
- Locations: `LIMITATIONS.md:345` ("Not covered: element types other than `byte`"), `:419` ("Not covered: pointer-containing elements (the plan declines reuse)"), `:711` ("element types other than `byte`"); against `internal/reclaim/reclaim.go:196` (`EligibleTyped`), `internal/reuse/typed.go`, `cmd/golife/reuse_typed_test.go:50` (`TestReuseTypedEndToEnd` on `testdata/typed_reuse`) and `internal/reclaim/typed_test.go:52`.
- Observation: `grep -n -i 'typed\|provenance\|trust-decoders' LIMITATIONS.md` returns no section for typed reuse, `-trust-decoders` (an assumption about undocumented stdlib behaviour), `golife provenance`, `golife attribute`, `depreport`, or the summary cache. The sections that exist state pointer-containing/non-byte reuse is not covered, which is no longer true. `§12.3` still says pointer-containing reuse "is a separate research item".
- Impact: the stated limitation inventory underreports the assumptions in force; `decoder_no_retain` appears only in `bench/RESULTS-typed.md`.
- Recommendation: add a typed-reuse section (reset obligation, GC visibility, `decoder_no_retain`, typed-slice native gap) when the orchestrator updates docs.

#### BASE-004 — `README.md` status block is stale ("analysis-only", "no performance results")
- Severity: P3. Status: Confirmed.
- Locations: `README.md:70-72` ("Feasibility experiment, analysis-only: nothing here transforms or frees memory ... and no performance or coverage results have been measured"); the Usage block (`README.md:30-45`) omits `verify`, `reuse`, `reclaim`, `regions`, `slots`, `appends`, `provenance`; the Layout table omits `internal/{reclaim,iterlife,region,reuse,appendgen,slotgen,typedreset,provenance,depclass,contract,summary,nativetransform}` and `pkg/{nativeshadow,ownership}`.
- Observation: `golife reuse -out` writes rewritten source and an overlay file (`cmd/golife/reuse.go:53`), and `bench/RESULTS-*.md` contain many measurements.
- Impact: a reader of the README would not know that a source transformer is shipped, which is the highest-risk component for the issue's guiding question.
- Recommendation: update the status and layout.

#### BASE-005 — The headline demo has no bounded-verified site; "independent model check" does not cover it
- Severity: P3. Status: Confirmed.
- Reproduce: `go run ./cmd/golife analyse -format=json ./cmd/demo`; at `8025452`: `summary: {sites: 21, candidates: 6, regions: 0, unknown: 15}`, every site `verification: "model_unsupported"`, `model_check: {sound: false, complete: false}`, violations of code `call_unknown` for `Println` and a `<dynamic>` callee. The README advertises that every report "carries an independent bounded model-check summary" with `model_checked` only when sound and complete; that is accurate but the worked example in the README ("Hard target") never reaches `model_checked`. `model_checked` is demonstrated only on small fixtures (`testdata/model_checked_join`, `TestModelCheckSoundMarksSiteChecked`).
- Also observed: the candidate's `properties` all read `proven` (`lifetime_safety`, `ownership_closure`, `bounded_retention`, `reclamation_progress`) while `pending_checks` remain; the word "proven" is relative to the modelled subset (LIMITATIONS preamble), not a proof, a wording hazard rather than a defect.
- Impact: the one end-to-end example has Statically-established evidence only; do not cite it as model-verified.

#### BASE-006 — JSON site IDs embed absolute checkout paths
- Severity: P3. Status: Confirmed.
- Reproduce: in the output above, `sites[0].id` is `github.com/anicoll/alloy/cmd/demo.build#alloc1@/home/anicoll/dev/alloy-wt/audit-baseline/cmd/demo/main.go:30:11`, and `position` is absolute. The build `fingerprint` (sha256 over Go version, GOOS/GOARCH, patterns, build flags, package-to-module@version lines; `internal/load/load.go` `fingerprint`) is stable (`TestLoadFingerprintStable`), but reports and any plan keyed by site ID differ between checkouts. `TestProvenanceJSONIsDeterministicAndRelative` shows the provenance command deliberately emits relative paths; `analyse` does not.
- Impact: cross-machine diffing of reports, regression-fixture IDs and `-native-plans` joins need path normalisation. Matters for the later differential-testing reviewer.

#### BASE-007 — Stale comment: "Only BufferReuse is consumed by a backend today"
- Severity: P3. Status: Confirmed. Location: `internal/reclaim/reclaim.go:41`; `TypedReuse` is consumed (`reclaim.go:196`, `EligibleTyped`; `internal/reuse/typed.go`). Documentation only.

#### BASE-008 — `TestNativeAdversarialDetection` is flaky: `channel_signal_class` does not force the violating schedule
- Severity: P3 (test reliability; the checker reported correctly for the schedule it observed). Status: Confirmed.
- Locations: `testdata/adversarial/channel_signal_class/channel_signal_class.go:13-31` (comment "The violating schedule is forced"; `close(finished)` at line 27, end of `worker` at line 28), `cmd/golife/native_adversarial_test.go:35` (`"channel_signal_class": "use_after_free"`, 4 GOMAXPROCS values x 2 repetitions).
- Observation: the instrumenter places the logical release at scope exit of `worker`, after `close(finished)`. Main is released by `close(finished)` and may read `buf` (line 44) before the worker executes the release. The program then has a release that is not ordered after main's access, which the tracker reports (correctly) as `unsynchronized_release`, and no use-after-free exists in that schedule. The test requires `use_after_free`.
- Reproduction: `sh docs/audit/testdata/BASE-008/reproduce.sh` (see `docs/audit/testdata/BASE-008/README.md`). Observed: 10 of 480 runs without `use_after_free` under load. The same failure ended the isolated `go test -count=1 -timeout 90m -v ./cmd/golife` run (`P8/0`, 1.89 s; `P8/1` passed).
- Impact: with 8 subtests of this fixture per suite run, a loaded CI machine fails this test in a noticeable fraction of runs, which trains maintainers to retry. More importantly the fixture's documentation overstates what is forced: the native result for this fixture is schedule-dependent, so it is not evidence of detection independent of schedule. This is also a concrete instance of LIMITATIONS §8 "Perturbation / only executed paths".
- Recommendation: make main wait for a signal that is sent after the release (or place the release before `close`), or accept either violation class explicitly.

### 6.2 Hypotheses

#### BASE-H01 — Plans are matched to instrumented statements by source line
- Severity: P2 (if confirmed). Status: Hypothesis (carried from the repo's own statement). `LIMITATIONS.md:214` says "Releases are matched by source line, so two statements on one line, or a plan point inside a compound statement header, can map to the wrong statement"; `LIMITATIONS.md:676` says the same for appends. A wrong mapping would let the native validator validate a different statement than the analyser planned, producing a false `observed_clean`. Confirm with a program with two allocations or a `for` header and release on one line under `-plan=analyser`/`reclaim`; owned by the §8 and §5 reviewers.

#### BASE-H02 — Differential logic is tested on hand-built reports
- Severity: P3. Status: Hypothesis. `cmd/golife/differential_test.go` feeds literal `NativeReport`/`model.ShadowReport` values to `buildDifferential`; only a few tests run real model and native passes together. Whether the categories fire on real divergent runs (rather than synthetic ones) is not shown by the unit tests. Confirm by running `golife verify -differential` over `testdata/adversarial*` and checking each of the five categories is reachable end-to-end.

### 6.3 Positive controls (fail closed, not defects)

| Case | Behaviour | Evidence |
|---|---|---|
| Parent read after `go` | `unknown` | `testdata/parent_read`, `TestMutantsUnknown` |
| Sending `p[:1]` instead of the scalar | `unknown` | `testdata/subslice_closure`, `slice_send` mutants |
| Store to global, map store, interface boxing | `unknown` | `global_store`, `map_store`, `interface_send` |
| Early/aliased/reused/variable-delta `WaitGroup` | `unknown` | `TestWaitGroup*Unknown` |
| Buffered channel, `select`, mutex publication, worker pool | `unknown` | `channel_buffered`, `select_send`, `mutex_publication`, `worker_pool` |
| Unsupported frontend construct | `model_unsupported`, never `model_checked` | `TestModelCheckUnsupportedFailsClosed`, `TestUnsupportedFailsClosed` |
| `go` on method/function value/computed arg under native | reported as coverage gap, run ends `Analysis incomplete` | `TestUnsupportedGoShapesFailClosed`, `testdata/adversarial_gaps` |
| Typed seeded faults (no reset, no field clear, forced lifetime, ...) | detected by differential execution | `TestSeededTypedFaultsAreDetected` |
| Decoder destination without `-trust-decoders` | declined | `TestDecoderDestinationNeedsTheAssumption` |
| Record the compiler already stack-allocates | left alone (`-typed-escape`) | `TestReuseTypedEndToEnd`, `stackrec` control in `RESULTS-typed.md` |

## 7. Use of this baseline by later reviewers

- Pin: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`, go1.27.5 linux/amd64. Cite `file:line` at that revision.
- The soundness-relevant trust base is: `golang.org/x/tools v0.54.0` go/ssa, the analyser's rules (`internal/flow`, `internal/check`, `internal/lifetime`, `internal/iterlife`, `internal/reclaim`), the model frontend (`internal/model/frontend`, which shares go/ssa), the native instrumenter (syntactic, line-matched), and the transformer's own checks (`internal/reuse`).
- Components with no dedicated tests: `internal/check` (0 test files), `internal/summary`.
- Components that have **no** independent oracle at the baseline: `internal/iterlife`/`reclaim` (checked only by `-plan` native observation and differential output equality on fixtures), typed slices (no native check), regions (analysis-only).
- Run suites with an explicit `-timeout` (see BASE-002) and keep timings out of any performance claim.
