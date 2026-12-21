# Issue #133 — compiler-native observation experiment design (not approved)

Status: **recorded design only.** [`decision.md`](decision.md)
declines building this experiment now. This document fixes the shape
so that approval, if the revisit criteria are met, executes a
pre-registered protocol instead of improvising one.

## Isolation and pinning

- Pin one upstream Go revision by full commit hash; record it, the
  bootstrap toolchain version, and the host GOOS/GOARCH.
- Build two toolchains from that revision in an isolated directory
  outside the repository and outside the system installation:
  control (unmodified) and experimental (observation patch only).
  The default `go` on PATH is never replaced; experiments invoke the
  isolated binaries by absolute path.
- The patch is observation-only by construction: no code-generation,
  optimisation, runtime or GC changes. Any diff beyond added
  reporting is a protocol failure.

## Structured facts (versioned schema)

Opt-in via environment (e.g. `ALLOY_NATIVE_FACTS=path`) or a
`-compile` flag in the experimental toolchain only. One JSON object
per compilation unit:

```json
{
  "schema": 1,
  "stage": "escape|walk|ssagen",
  "toolchain": {"go_version": "...", "revision": "<commit>", "bootstrap": "..."},
  "build_fingerprint": "<hash of inputs, flags, revision>",
  "facts": [{
    "kind": "allocation_origin|escape_reason|inline_context|implicit_allocation|liveness",
    "position": {"package": "...", "file": "...", "line": 1, "column": 1},
    "function": "...", "ordinal": 1,
    "alloc_class": "make_slice|alloc|append_growth|closure_cell|interface_box|...",
    "type": "...", "pointer_layout": "...",
    "reason_path": ["..."],
    "stage": "pre_lowering|post_lowering"
  }]
}
```

Required fact families: allocation origins before and after
lowering; escape reasons (the `-m` chains, structured); inlining
context; implicit allocations (append growth, closure capture cells,
interface conversions, generic dictionary/shape allocations,
goroutine stacks); types and pointer layout as the compiler sees
them; liveness intervals where already computed — recorded as
*facts*, never as object-death conclusions (SSA value liveness does
not establish object death).

## Mapping to #118 identity

Facts join through `internal/allocid` (`Lookup`, fail-closed):
exact only when one candidate matches. One-to-many (generic
instantiations, inlined copies), eliminated (stack-kept / zero-size /
dead allocations), ambiguous and unmatched facts are all preserved
and counted; none is silently dropped or force-joined. Reports must
state, per fixture: sites resolved by native facts that external SSA
+ stock `-m` left unknown, split by site count and profiled bytes,
with remaining blockers by category.

## Equivalence before measurement

For each fixture and workload (`stock`, `instrumented-off`,
`instrumented-on`):

- identical program output and test results;
- generated-code comparison accounting for build IDs (normalise or
  strip build-ID/header fields, then diff disassembly/object
  content); any unexplained difference stops the experiment until
  explained;
- build-time and binary-size overhead of instrumented-off (must be
  zero-effect) and instrumented-on reporting.

Only after equivalence holds may resolution numbers be trusted.

## Evaluation set and independence

Representative development fixtures only: closures, append,
interfaces, generics, goroutines (the `testdata/compiler_native133`
shapes are the seed set), plus existing dev workloads. The frozen
#119 holdout corpus stays untouched and unmeasured. An independent
reviewer who did not write the patch reproduces the comparison from
the pinned revision and publishes proceed/refine/stop for #129;
findings go to #128.

## Explicit non-goals

No compiler optimisations, code-generation changes, runtime
modifications, physical reclamation, or consumption of candidate
release points. This design does not authorise backend investment,
and a positive resolution result would still need its own #92/#129
decision before any backend use.
