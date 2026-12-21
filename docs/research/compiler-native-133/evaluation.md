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
vary by checkout, counts do not depend on them). The frozen #119
holdout corpus is not used.

## Fixtures

`testdata/compiler_native133/{closures,append,interfaces,generics,goroutines}`
(module `example.com/compiler133`), each a deterministic `main`
printing a checksum (2664 / 3060 / 1139 / 23 / 2625 at measurement
time). Each fixture mixes a confined pattern with a retained/escaping
variant of the same construct, so "unknown" is meaningful rather than
uniform.

## Measured comparison

| fixture | SSA sites | unknown | -m diagnostics | matched | ambiguous | unmatched | reclassified to stack |
|---|---:|---:|---:|---:|---:|---:|---:|
| closures | 11 | 9 | 32 | 6 | 0 | 26 | 1 |
| append | 2 | 2 | 28 | 1 | 0 | 27 | 0 |
| interfaces | 7 | 4 | 24 | 5 | 0 | 19 | 2 |
| generics | 17 | 12 | 49 | 6 | 2 | 41 | 2 |
| goroutines | 13 | 12 | 27 | 6 | 0 | 21 | 1 |
| **total** | **50** | **39** | **160** | **24** | **2** | **134** | **6** |

Definitions: *matched* = a `-m` diagnostic joined exactly one SSA
site by `file:line:col` (coverage semantics); *reclassified to stack*
= a site the lifetime analyser called candidate/iteration/region
candidate that coverage reclassifies as stack-kept from escape
diagnostics (heap classification only — never an eligibility change).

Findings:

1. **Stock escape diagnostics add heap/stack classification, not
   ownership resolution.** 6 of 50 sites were reclassified to stack.
   Zero unknown sites became resolved: every unknown site's blockers
   (alias retention, unmodelled callees, dynamic calls, capture
   escapes) survived the diagnostics unchanged. `-m` answers "does
   this escape, and where does it flow?" — the ownership question
   ("who may still alias it, and until when?") is exactly what it
   does not answer.
2. **Most `-m` output does not join to allocation sites** (134/160
   diagnostics unmatched). The bulk is parameter-flow and inlining
   prose about values that are not allocation sites. A native
   structured dump would fix the *join* (stable site keys instead of
   text scraping), but the unmatched lines are mostly not missing
   allocation facts — they are facts about non-allocations.
3. **Implicit allocations are the one genuine external-SSA blind
   spot.** The append fixture has three append loops (local, global,
   returned) but only 2 SSA sites total, both in `main`: append
   growth backing stores are not allocation sites in the external
   SSA inventory at all. (Alloy's `appendgen` pass recovers some
   growth sites by special-casing append chains; a compiler-native
   origin record would name every growth allocation directly.) The
   generated-code/GOSSAFUNC surface confirms the same gap from the
   other side: `GOSSAFUNC=<fn>` dumps per-function SSA HTML in the
   stock compiler — native, but unstructured, whole-program-hostile,
   and still post-SSA.
4. **Generics multiply identities, not diagnostics.** 17 sites from
   few source allocations (per-instantiation SSA sites, `go.shape`
   types in `-m` output, the only 2 ambiguous diagnostics in the
   set). #118 identities already separate instantiations externally;
   native facts would mainly stabilise the join, not the counting.
5. **Cost of the public route is small but real**: `-escape=auto`
   adds one cached `go build -gcflags=-m` per coverage invocation
   (~0.2 s on the ~1 s closures fixture, warm cache, this machine;
   loading dominates). The maintenance cost is the `-m` text format
   itself: `internal/coverage/escape.go` regex-parses prose that is
   not a stable interface. A fork would replace that fragility with a
   much larger one — tracking every upstream Go release.

Byte-weighted resolution is **not** reported: neither public surface
carries allocation bytes, and these fixtures are not profiled
workloads. Any byte claim for a fork would need the full
instrumented-vs-control protocol in `design.md`; site-count
resolution above is the honest public-diagnostics number.

## Would compiler-native facts resolve the remaining unknowns?

Manual disposition of the 39 unknown sites' dominant blockers:

| Blocker family (fixtures) | Native origin/liveness facts would… |
|---|---|
| Implicit append-growth origins (append) | **Help directly**: name each growth allocation with its append site — the clearest incremental value. |
| Capture-cell / closure-environment origins (closures, goroutines) | Help partially: pre-lowering origins name capture cells; retention still turns on spawn/join semantics SSA must model. |
| Interface boxing origins (interfaces) | Help partially: the conversion allocation becomes explicit; whether the boxed alias is retained remains a flow question. |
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

Conclusion carried into `decision.md`: the measurable incremental
value of a fork concentrates in implicit-allocation origins
(append growth foremost) and join stability — both addressable
without a fork (appendgen-style recovery; structured capture of the
public diagnostics we already join). The fork is not justified by
this evidence.
