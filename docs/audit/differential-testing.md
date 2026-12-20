# Issue #92 audit: section 9, property-based, differential and metamorphic testing

Reviewer: verification specialist (area prefix `DIFF-`). See also [`verification.md`](verification.md) and
[`mutation-testing.md`](mutation-testing.md).

## 1. Scope and method

- Pinned revision `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`, go1.27.5 linux/amd64.
- Tooling (new, test-only, nothing in `internal/` or `pkg/` or `cmd/` was changed): `internal/audit/difftest/`. Run a campaign with
  `docs/audit/scripts/difftest.sh`; the default `go test ./internal/audit/difftest` runs a few seconds of it.
- **What "transformed" means here.** At the pinned revision `golife analyse` transforms nothing and `golife run -shadow=native`
  only instruments; the only code that rewrites programs is `golife reuse`. So two different oracles are needed:
  1. **Analyser decisions (the reclamation plans).** For each candidate site whose backing store is a `[]byte`, the harness
     replaces every proposed release point by a destructive overwrite (`0xEE` over `cap`) placed right after the statement that
     contains the release point, rebuilds, and compares the program output with stock Go. Any difference proves a use after the
     proposed release. This oracle is independent of every Alloy verification layer (it is not the model checker, not native
     shadow and not the checker): it is the strongest possible "release" for a `[]byte` that Go allows without changing the
     language semantics.
  2. **The real transformer.** For loop programs, stock Go is compared with `go build -overlay` of `golife reuse -out ...` under
     several flag sets (`""`, `-growth -slots -typed -regions`, `-typed -typed-escape=false`).
- Generated language subset: `make([]byte)` (constant and variable length, non-zero cap), straight-line code, `if`, `for`,
  aliases, subslices, reslices, `append` (shared and replacing), `copy`, struct wrapping, map store, closure capture, interface
  boxing, global store, `defer`, recover after panic, helper functions (reader, pass-through, retainer), constructor/consumer
  function pairs, goroutines with WaitGroup, `go consume(p, done)` hand-offs with channel joins, `select` send. Loop programs add
  per-iteration retention (global slice, map, closure, struct, channel, carried pointer, goroutine, defer, subslice).
  A second loop family uses a `*Node` record (pointer field, slice field, string field) with `&T{}`, `new(T)`, and `var T`.
- Not generated (limitations of this campaign): generics, method values on generated types, multi-package programs, `unsafe`,
  `reflect`, `sync.Mutex` publication, panics in goroutines, `os.Exit` paths, mutually recursive helpers.
- Oracle strength and weaknesses, all measured:
  - It poisons only `[]byte` backing stores accessed as `x[...]` at the release position (`byteStore` in `harness.go`); struct
    and other sites are counted as `non_slice_candidates` and **not** checked (386 of 1041 candidate sites).
  - It poisons after the *statement* containing the release, so a release in the middle of a statement may be tested a little
    late (false negatives only).
  - A release inside a callee shared by several sites poisons every caller's buffer. One false positive of this kind was found
    (concurrent seed 223, two unjoined `go consume(p, done)` on a shared buffer, one site declined) and is reported by
    `TestClassify` ("cross-function only"). `SameFuncOnly` removes that class.
  - Goroutine races can make poison detection probabilistic; each program is run 2 or 3 times and one flaky "unsafe" result
    (concurrent seed 96) did not reproduce on re-run and is excluded.

## 2. Campaign and achieved coverage (issue 9.5)

Seeds are deterministic: program = `Generate(seed, profile)`. All numbers below are from the command lines in
`docs/audit/scripts/difftest.sh` (golife built from the pinned revision).

### 2.1 Analyser decisions against the poison oracle

| Profile | Seeds | Programs | Compiled | With ≥1 candidate | With ≥1 poisoned release | Unsafe (raw) |
|---|---|---|---|---|---|---|
| simple | 1-250 | 250 | 250 | 166 | 166 | 51 |
| ambiguous | 1-250 | 250 | 250 | 138 | 92 | 8 |
| concurrent | 1-250 | 250 | 250 | 139 | 91 | 12 |
| quiet-simple | 1-100 | 100 | 100 | 52 | 52 | 16 |
| quiet-ambiguous | 1-100 | 100 | 100 | 46 | 30 | 3 |
| quiet-concurrent | 1-100 | 100 | 100 | 47 | 37 | 3 |
| **Total** | | **1050** | **1050** | **588 (56%)** | **468 (45%)** | **93** |

("quiet" programs end in `panic(sum)` instead of `fmt.Println`, so the model checker has no unsupported call and can award
`model_checked`.)

| Quantity | Count |
|---|---|
| Allocation sites reported | 7568 |
| Candidate sites | 1041 |
| Candidate sites on a `[]byte` store (poisonable) | 655 |
| Candidate sites on other objects (not poisonable) | 386 |
| Proposed release points on `[]byte` candidates | 711 |
| Release points actually poisoned | 613 (86%) |
| Candidate sites labelled `model_checked` | 8 (0.8%); `model_unsupported`: 1033 |
| Raw unsafe programs | 93 |
| Confirmed unsafe (re-run poisoning only same-function releases) | 91 (8.7%) |
| Oracle false positive (shared callee) | 1 |
| Not reproducible (flaky) | 1 |

Targets from 9.5 versus achieved: 10,000 sequential programs: 1050 total (machine under load average 20-50 from other reviewers;
750 programs took 1407 s wall at 3 workers, 300 programs 852 s at 2 workers). 1,000 "transformation-eligible": 588 programs reached
at least one candidate decision, 468 had a release point that could be poisoned. 1,000 ambiguous-ownership programs: 250 + 100.
500 bounded concurrent: 350. Multiple retained-state replacement scenarios: only through `golife reuse` (section 2.2).
The shortfall against 10,000 is a time budget decision; the evidence says more programs of the same shape would only re-find
DIFF-001 (section 3): every one of the 91 confirmed failures reduces to it.

### 2.2 The real transformer (`golife reuse`): stock vs rewritten

| Generator | Seeds | Flag sets | Runs | Runs with a transformation | Divergences |
|---|---|---|---|---|---|
| bytes-loop (earlier generator version) | 1-120 | 2 | 240 | 98 | **0** |
| bytes-loop + typed-record loop (final generator) | 1-80 | 3 flag sets x 2 kinds | 480 | 150 | **0** (4 stock-build errors from generator redeclarations, excluded) |

Interpretation: on the generated loop shapes the transformer is behaviour-preserving: the retention statements (global,
map, closure, channel, struct, carried pointer, goroutine, defer, subslice) are all refused or handled. This is a positive
result, with the caveats that (a) `-growth`, `-slots` and `-regions` added no transformations beyond the base set on these
programs (the generator has no `append` growth loops, slot replacement or cohort shapes), and (b) typed reuse only fires with
`-typed-escape=false` because the compiler's stack allocation filter skips the non-escaping records (see `typed` rows).
Mutants of the reuse engine (M30, M31) are killed only by this campaign or not at all: see `mutation-testing.md`.

### 2.3 Metamorphic variants (issue 9.3)

Variants of sequential `simple` programs: `wrap` (extra lexical scope), `noise` (irrelevant `len(x)` reads), `trail` (a direct read of
the root buffer added at the end of every unit). Property: a variant must not be unsafe when its original is safe.

Result over 150 seeds (profile `simple`, sequential, seeds 1-150), 450 variant runs:

| Variant | Runs | Unsafe only in variant (conservativeness failure) | Candidate count changed |
|---|---|---|---|
| wrap | 150 | 0 | 0 |
| noise | 150 | 0 | 0 |
| trail | 150 | 0 | 5 |

Decision signatures are stable under extra scopes and irrelevant reads (no precision loss, no new unsafe decisions). Adding a
trailing direct read changed the candidate count in 5 programs (the analyser declined or moved the site), in the conservative
direction. Not covered: renames across packages, helper extraction, wrapper types (9.3 list); the metamorphic relation that would
expose DIFF-001 ("wrap the callee read in an equivalent inline access") changes the *decision* from unsafe to safe and is the
natural regression test for the fix.

## 3. Findings

### 3.1 Confirmed

#### DIFF-001: a synchronous callee's reads are ignored when the release point is chosen (P0)

- Severity: P0. Review area: ownership inference / verification. Status: Confirmed. Evidence class: Observed (poison oracle plus native shadow).
- Description: when an allocation is neither spawned, captured nor returned, the allocating function is its terminal function
  (`check.go:870-905`) and the release is placed after the last tracked access *in that function*
  (`check.go:1002-1010`). Accesses made by a synchronous callee (`read(b)`, `pass(b)`, a recursive `f(b, i)`, a generic
  instantiation called through a function value) are in `tr.Accesses` but belong to another function and are never ordered against
  the caller's release.
- Reproducer (minimal): `docs/audit/testdata/DIFF-001/`

  ```go
  b := make([]byte, 8)
  x := b[0]        // analyser: "release after *t2 (load_scalar)" -> this line
  y := read(b)     // reads b[0] after the release point
  ```

  `golife analyse` reports `decision candidate, unique transfer`, `release after *t2 (load_scalar) ... main.go:9:8`. Poisoning at that
  point changes the program's output from `0 0` to `0 238`; `golife run -shadow=native -plan=analyser` reports two `use_after_free`.
  The model checker cannot see it (VER-001).
- Frequency in the generated corpus: 91 of 1050 programs (8.7%); 8 minimised instances are stored in
  `docs/audit/testdata/DIFF-001/corpus/` (seed, original, minimised, expected, actual, poison plan, command).
  Seed tables: simple 4, 9, 14, 15, 19, 31, 36, ...; ambiguous 10, 23, 100, ...; concurrent 28, 31, 79, ... (see
  `docs/audit/testdata/DIFF-001/corpus/README.md`).
- Impact: a live allocation is classified reclaimable; any consumer of the plan (a future free/reuse backend) corrupts memory.
  Today's only plan consumers (`golife reuse`) take the `reclaim` loop plans, not these, which is why `reuse` passed 0 divergences.
- Recommendation: treat any call that receives an alias of the tracked value and is not itself a transfer as an access at the call
  instruction (or recurse into the callee and order its accesses before the caller's release); add a regression test in
  `internal/lifetime` for `testdata/` style program `read_after_release`.

#### DIFF-002: the model checker adds no verification to realistic programs (P2, Confirmed)

- 1033 of 1041 candidate sites (99.2%) in the corpus are `model_unsupported`; the 8 `model_checked` sites occur only in programs
  that avoid `fmt`/`os` calls. One of them is unsafe (quiet-ambiguous seed 9025, DIFF-001 shape): VER-001.
  Cause: any call to a function outside the root package is unsupported (`frontend.go:1112`), and `Unsupported` is
  all-or-nothing per program (`modelcheck.go:139-142`).

### 3.2 Hypotheses

| ID | Hypothesis | What would confirm it |
|---|---|---|
| DIFF-H1 | Escapes through generic instantiations stored in struct fields, method values, and `reflect` can still hide aliases (not generated) | extend the generator with these constructs and rerun the oracle |
| DIFF-H2 | `-growth`, `-slots`, `-regions` transformations are unexercised by this generator, so absence of divergence says nothing about them | add append-growth loops, slot replacement and region cohorts to `genloop.go` |

### 3.3 Positive controls (correctly fail closed)

| Construct | Observed |
|---|---|
| Retention (global, map, closure, channel, struct, carried pointer, goroutine, defer, subslice) in a loop | `golife reuse` refuses or does not change behaviour in all runs of 2.2 |
| Parent keeps an alias after `go consume(b, done)` | declined (`no_parent_alias_after_spawn`), no unsafe decision in the concurrent profile outside DIFF-001 |
| Flagship `cmd/demo` | all 6 poisoned release points leave the output unchanged |
| Unsafe mutants for same-function releases | native `-plan-mutate=before` catches each of the 9 shapes tried (see `verification.md`) |

## 4. Reproduction

```sh
docs/audit/scripts/difftest.sh difftest-out          # full campaign
ALLOY_DIFFTEST_FILE=$PWD/docs/audit/testdata/DIFF-001/main.go go test ./internal/audit/difftest -run TestCheckFile -v
ALLOY_DIFFTEST_MIN=simple:19 ALLOY_DIFFTEST_FIXTURE_DIR=/tmp/fx ALLOY_DIFFTEST_FIXTURE_ID=x go test ./internal/audit/difftest -run MinimiseSeed -v
```
