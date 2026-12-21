# Issue #133 — public-diagnostics comparison (pre-decision evidence)

Question: how much of Alloy's unresolved allocation cost is caused by
missing compiler information? This document measures what the
*existing public* surfaces already provide — external SSA analysis
(`golife analyse`) and the stock compiler's escape/inlining
diagnostics (`go build -gcflags=-m`, fused by `golife coverage
-escape=auto`) — on five small development fixtures. Per the issue's
scope gate ("Until approved, limit work to design and existing public
compiler diagnostics"), no toolchain was forked or modified for this
evaluation; the fork decision is recorded separately in
[`decision.md`](decision.md) and the would-be experiment design in
[`design.md`](design.md).

Revision: `main` @ `4588d0f` (plus this directory's fixtures),
go1.27.5 linux/amd64. Reproduce with
[`reproduce.sh`](reproduce.sh) (writes `results/*.json` +
`results/summary.json`; absolute worktree paths inside the raw JSON
vary by checkout, counts do not depend on them). Site decisions,
reason codes and counts repeat between runs; the example witness
inside some `analyse` explanation strings (which alias path or use is
named) does not. The frozen #119
holdout corpus is not used.

## Fixtures

`testdata/compiler_native133/{closures,append,interfaces,generics,goroutines}`
(module `example.com/compiler133`), each a deterministic `main`
printing a checksum (2664 / 3060 / 1139 / 23 / 2625 at measurement
time). Each fixture mixes a confined pattern with a retained/escaping
variant of the same construct, so "unknown" is meaningful rather than
uniform.

## Measured comparison

| fixture | SSA sites | unknown | -m diagnostics | matched | ambiguous | unmatched | candidate to stack | unknown to stack |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| closures | 11 | 9 | 32 | 6 | 0 | 26 | 1 | 0 |
| append | 2 | 2 | 28 | 1 | 0 | 27 | 0 | 1 |
| interfaces | 7 | 4 | 24 | 5 | 0 | 19 | 2 | 0 |
| generics | 17 | 12 | 49 | 6 | 2 | 41 | 2 | 2 |
| goroutines | 13 | 12 | 27 | 6 | 0 | 21 | 1 | 0 |
| **total** | **50** | **39** | **160** | **24** | **2** | **134** | **6** | **3** |

Definitions: *unknown* = `golife analyse` decision before any
diagnostics. *matched* = a `-m` diagnostic joined exactly one SSA site
(coverage semantics). *candidate to stack* / *unknown to stack* = a
site with that analyse decision that coverage reports as stack-kept
from escape diagnostics (heap classification only, never an
eligibility change). "Candidate" includes iteration and region
candidates.

Findings:

1. **Stock escape diagnostics add heap/stack classification, not
   ownership resolution.** 9 of 50 sites are reported stack-kept: 6
   former candidates and 3 former unknowns. The 3 former unknowns are
   composite literals building fixture input data in `main`. They
   need no heap reclamation, so 36 sites remain unknown. That no
   unknown site became a candidate is true by construction: coverage
   only reclassifies to stack, so it is not evidence about compiler
   facts.
2. **Most `-m` output does not join to allocation sites** (134/160
   diagnostics unmatched). The unmatched set mixes inlining and
   parameter-flow notes with real heap diagnostics that have no joined
   site, for example `append escapes to heap` (append/main.go:35:20,
   44:15), `func literal escapes to heap` (closures/main.go:29:6) and
   `make([]byte, len(m)) escapes to heap` from an inlined copy
   (interfaces/main.go:62:23).
3. **Much of that gap is Alloy's inventory choice, not missing
   compiler information.** The external inventory
   (`internal/flow.AllocSitesIn`) lists only `Alloc`, `MakeSlice`,
   `MakeMap` and `MakeChan`. Closures (`MakeClosure`), interface
   boxing (`MakeInterface`) and append growth are never sites, although
   external SSA represents the first two explicitly. The append
   fixture has three append loops but only 2 sites, both in `main`.
   Existing surfaces already see the appends: `golife appends
   ./append` reports all three with structured facts
   ([`results/append.appends.txt`](results/append.appends.txt)), `-m`
   reports each one (`does not escape` at line 23, `escapes to heap`
   at lines 35 and 44), and `GOSSAFUNC=<fn>` dumps show `growslice`
   calls in all three functions.
4. **Generics multiply identities, not diagnostics.** 17 sites from
   few source allocations (per-instantiation SSA sites, `go.shape`
   types in `-m` output, the only 2 ambiguous diagnostics in the
   set). #118 identities already separate instantiations externally;
   native facts would mainly stabilise the join, not the counting.
5. **Cost of the public route is small but real**: `-escape=auto`
   adds one cached `go build -gcflags=-m` per coverage invocation
   (about 0.2 s on the ~1 s closures fixture: two timings per mode,
   warm cache, one machine; indicative only). The maintenance cost is the `-m` text format
   itself: `internal/coverage/escape.go` regex-parses prose that is
   not a stable interface. A fork would replace that fragility with a
   much larger one — tracking every upstream Go release.

Byte-weighted resolution is **not** reported: neither public surface
carries allocation bytes, and these fixtures are not profiled
workloads. Any byte claim for a fork would need the full
instrumented-vs-control protocol in `design.md`; site-count
resolution above is the honest public-diagnostics number.

## Would compiler-native facts resolve the remaining unknowns?

A qualitative judgement about the blocker families behind the
unknown sites, not a per-site count or a measurement:

| Blocker family (fixtures) | Native origin/liveness facts would… |
|---|---|
| Implicit append-growth origins (append) | Add little on these fixtures: `golife appends` and `-m` already identify all three appends. Allocation size and count per growth would need measurement. |
| Capture-cell / closure-environment origins (closures, goroutines) | Help partially: pre-lowering origins name capture cells; retention still turns on spawn/join semantics SSA must model. |
| Interface boxing origins (interfaces) | Help partially: external SSA already has `MakeInterface`, so what is new is whether it allocates; whether the boxed alias is retained remains a flow question. |
| `unmodelled_callee` / dynamic calls (all) | Mostly **no**: facts about the *allocation* do not summarise unknown callees. Inlining context helps only for inlinable bodies. |
| Store-to-global / returned-to-caller retention (all) | **No**: retention is the semantics, not missing compiler data. |
| Same-line / instantiation ambiguity (generics) | Help the join only; #118 keys already disambiguate externally. |

## Overhead and maintenance estimate for comparison

- Public route (measured): no toolchain change; one extra cached
  compiler invocation per escape-fused report;
  text-format parsing debt in `escape.go`.
- Fork route (design.md protocol): clone + bootstrap-build an
  upstream Go revision per experiment, maintain an out-of-tree patch
  against `cmd/compile` across releases, prove instrumented-off ≡
  stock (build IDs, generated code, tests) before trusting any
  number. That is a standing maintenance commitment, not a one-off
  experiment cost, and #129's non-goals currently forbid forking.

Conclusion carried into `decision.md`: nothing about a fork was
measured. This evidence shows that the append gap is visible without
one, and that closure and boxing sites are missing because the
external inventory does not list them. It does not show that the join
problems can be solved without a fork. It gives no reason to fund one
now.
