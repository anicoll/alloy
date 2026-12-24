# Deterministic reclamation feasibility: programs outside the development set

## A program of useful size: golife

golife analysing one small package of this repository, profiled through a benchmark in its test binary. The scope is the program's own code, cmd/golife and internal/, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.

| Metric | golife |
|---|---|
| Baseline allocated bytes | 535986472 |
| Known allocation identity | 82.5% |
| Class known, identity ambiguous | 1.4% |
| Ownership understood | 0.0% |
| Lifetime inferred | 0.0% |
| Candidate retirement (unconditional) | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% |
| Independently evaluated | 0.0% |
| Contract-dependent | 0.0% |
| Runtime-assisted opportunity | 0.0% |
| Region shape, bound not shown | 0.0% |
| Unresolved | 27.3% |
| Implicit operations | 56.7% |
| Unmatched | 16.0% |
| Lifetime withheld (inside the rows above) | 0.0% |

| Primary class | golife |
|---|---|
| implicit_allocation | 56.7% |
| unresolved_lifetime | 27.3% |
| unmatched_allocation | 16.0% |
| runtime_bookkeeping_required | 0.0% |

| Primary blocker | golife |
|---|---|
| model_unsupported | 56.7% |
| unresolved_pointer_alias | 12.6% |
| shared_mutable_state | 11.6% |
| no_static_site | 8.0% |
| outside_analysis_scope | 5.8% |
| unknown_call_effect | 2.8% |
| ambiguous_allocation_identity | 2.2% |
| incomplete_frontend | 0.2% |
| reflection_created_storage | 0.1% |
| runtime_internal_allocation | 0.0% |
| no_release_point_found | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| golife | 4430 | 9 | 2247 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |

## Public programs written by others: gofmt and callgraph

Unmodified. gofmt from the Go toolchain formats package net/http, profiled through its own test TestAll with one goroutine. callgraph from golang.org/x/tools analyses bench/cliparse. The scope is the command's own package, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.

| Metric | callgraph | gofmt |
|---|---|---|
| Baseline allocated bytes | 505553496 | 72420408 |
| Known allocation identity | 56.8% | 77.6% |
| Class known, identity ambiguous | 1.5% | 4.8% |
| Ownership understood | 0.0% | 0.0% |
| Lifetime inferred | 0.0% | 0.0% |
| Candidate retirement (unconditional) | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% |
| Runtime-assisted opportunity | 0.0% | 1.8% |
| Region shape, bound not shown | 0.0% | 0.0% |
| Unresolved | 21.5% | 46.0% |
| Implicit operations | 36.8% | 34.6% |
| Unmatched | 41.7% | 17.5% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% |

| Primary class | callgraph | gofmt |
|---|---|---|
| implicit_allocation | 36.8% | 34.6% |
| unresolved_lifetime | 21.5% | 46.0% |
| unmatched_allocation | 41.7% | 17.5% |
| runtime_bookkeeping_required | 0.0% | 1.8% |

| Primary blocker | callgraph | gofmt |
|---|---|---|
| model_unsupported | 36.8% | 34.6% |
| no_static_site | 32.9% | 14.6% |
| shared_mutable_state | 10.5% | 23.3% |
| unresolved_pointer_alias | 8.4% | 24.2% |
| outside_analysis_scope | 5.8% | 2.6% |
| ambiguous_allocation_identity | 2.5% | 0.4% |
| unknown_call_effect | 1.8% | 0.1% |
| reflection_created_storage | 0.8% | 0.0% |
| unknown_interface_target | 0.3% | 0.0% |
| incomplete_frontend | 0.2% | 0.0% |
| runtime_internal_allocation | 0.1% | 0.0% |
| no_release_point_found | 0.0% | 0.0% |
| unresolved_panic_cleanup | 0.0% | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| callgraph | 2224 | 8 | 19469 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |
| gofmt | 494 | 1 | 120 | 0.0% | 0.0% | 1.8% | 1.8% | does not qualify |
