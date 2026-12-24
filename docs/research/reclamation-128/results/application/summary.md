# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93240424 | 262363800 | 1106151208 | 13532744 | 949805488 | 1401469416 | 1817912 | 121265992 | 9627912 |
| Known allocation identity | 0.0% | 99.7% | 60.8% | 1.2% | 0.0% | 100.0% | 0.0% | 0.3% | 99.7% |
| Class known, identity ambiguous | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.2% | 0.0% | 0.0% |
| Ownership understood | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Lifetime inferred | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Candidate retirement (unconditional) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Region shape, bound not shown | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Implicit operations | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.2% | 0.3% | 0.0% |
| Unmatched | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 1.8% | 99.7% | 0.3% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

## Ordinary workloads and those built for reuse

Mean of the workloads' shares, with the lowest and highest. Built for reuse: reusebuf, typedreuse.

| Share of baseline bytes | ordinary (7) | built for reuse (2) |
|---|---|---|
| Unconditional lifetime | 0.0% (0.0% to 0.0%) | 50.0% (0.0% to 100.0%) |
| Contract-dependent lifetime | 22.9% (0.0% to 99.7%) | 49.9% (0.0% to 99.7%) |
| Independently evaluated | 0.0% (0.0% to 0.0%) | 0.0% (0.0% to 0.0%) |
| Runtime-assisted opportunity | 0.0% (0.0% to 0.0%) | 0.0% (0.0% to 0.0%) |
| Unresolved | 0.2% (0.0% to 1.2%) | 0.0% (0.0% to 0.0%) |
| Implicit operations | 14.1% (0.0% to 98.2%) | 0.0% (0.0% to 0.0%) |
| Unmatched | 62.8% (0.3% to 100.0%) | 0.1% (0.0% to 0.3%) |

## Sites

Static sites, not bytes. Heap sites leave out the ones only guessed to be on the stack. A region is not counted as an inferred lifetime.

| Workload | Heap sites | With an inferred lifetime | Bytes those carry | Region shape | Guessed on the stack | Stack, by the compiler | Eliminated |
|---|---|---|---|---|---|---|---|
| cliparse | 2 | 0 (0.0%) | 0.0% | 0 | 0 | 3 | 0 |
| compress | 8 | 1 (12.5%) | 99.7% | 0 | 0 | 4 | 1 |
| httpreq | 5 | 1 (20.0%) | 60.8% | 0 | 0 | 3 | 0 |
| jsondecode | 4 | 0 (0.0%) | 0.0% | 0 | 2 | 3 | 1 |
| pprofparse | 15 | 0 (0.0%) | 0.0% | 0 | 1 | 3 | 6 |
| reusebuf | 5 | 1 (20.0%) | 100.0% | 0 | 0 | 2 | 0 |
| slogbench | 0 | 0 (n/a) | 0.0% | 0 | 0 | 3 | 0 |
| tmplrender | 2 | 0 (0.0%) | 0.0% | 0 | 2 | 4 | 0 |
| typedreuse | 21 | 6 (28.6%) | 99.7% | 0 | 8 | 13 | 1 |

## Primary class by workload (share of baseline bytes)

| Class | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| stack_eligible | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| reusable_storage | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| unique_owner_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| transferred_ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| bounded_borrow_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| region_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| conditional_lifetime | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% | 28.9% | 23.8% |
| runtime_bookkeeping_required | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| unresolved_lifetime | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.1% | 0.0% |
| implicit_allocation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.2% | 0.3% | 0.0% | 11.0% | 0.1% |
| unmatched_allocation | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 1.8% | 99.7% | 0.3% | 48.9% | 40.7% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C+ C plus accepted contract assumptions | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% | 40.0% | 59.2% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% | 0.0% |

## Cost without an established lifetime, by primary blocker

Unresolved, runtime-assisted, implicit and unmatched cost. One primary blocker per byte.

| Blocker | Group | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| outside_analysis_scope | missing_dependency_information | 91.3% | 0.3% | 39.2% | 6.0% | 100.0% | 0.0% | 1.4% | 30.3% | 0.2% | 38.1% |
| reflection_created_storage | dynamic_information_unavailable_statically | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 69.4% | 0.0% | 2.4% |
| ambiguous_allocation_identity | missing_compiler_implementation | 8.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.2% |
| model_unsupported | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.2% | 0.3% | 0.0% | 0.1% |
| unresolved_pointer_alias | missing_analysis_precision | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| runtime_internal_allocation | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.1% | 0.0% | 0.0% | 0.3% | 0.0% | 0.1% | 0.0% |
| no_static_site | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| unknown_call_effect | missing_dependency_information | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| incomplete_frontend | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| missing_dependency_information | 1506717232 | 38.1% |
| dynamic_information_unavailable_statically | 96643184 | 2.4% |
| missing_compiler_implementation | 10426288 | 0.3% |
| missing_analysis_precision | 326400 | 0.0% |
| semantic_limitation_of_ownership_strategy | 196416 | 0.0% |

## Upper bound on what lifting one blocker could recover

Bytes whose every blocker is the named one: the most a single added capability could move, if nothing else then blocked those sites. Overlapping blockers are not split.

| Blocker | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean |
|---|---|---|---|---|---|---|---|---|---|---|
| outside_analysis_scope | 91.3% | 0.3% | 39.2% | 6.0% | 100.0% | 0.0% | 1.4% | 30.3% | 0.2% | 29.9% |
| reflection_created_storage | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 69.4% | 0.0% | 18.0% |
| model_unsupported | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.2% | 0.3% | 0.0% | 11.0% |
| ambiguous_allocation_identity | 8.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 1.0% |
| runtime_internal_allocation | 0.0% | 0.0% | 0.0% | 0.1% | 0.0% | 0.0% | 0.3% | 0.0% | 0.1% | 0.1% |
| shared_mutable_state | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| no_static_site | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 2335365200 | 59.0% |
| unknown_type | 1613696528 | 40.8% |
| short_lived_pointer_containing | 9600176 | 0.2% |
| long_or_unknown_lived_pointer_free | 362752 | 0.0% |
| long_or_unknown_lived_pointer_containing | 160064 | 0.0% |
| runtime_managed | 90176 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| transformation_backend_checks | 2344965376 |
| no_retention_by_callee | 943704352 |
| no_blockers | 522816 |
| access_completes_before_reuse | 362816 |
| not_in_loop | 362816 |
| terminal_release_point | 362816 |
| no_retention_in_longer_lived_object | 362816 |
| no_loop_carried_alias | 0 |
| compiler_stack_placement | 0 |
| supported_site_kind | 0 |
| bounded_lifetime | 0 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
| region_or_per_iteration_lifetime | 0 |
| traversal_termination | 0 |
| no_parent_alias_after_spawn | 0 |

## Pointer density (share of baseline bytes)

Whether the allocated type can hold pointers, for sites whose type is known. It says nothing about how many of an object's words are pointers: a heap profile does not record that.

| Workload | Pointer-free | Pointer-containing | Type unknown or runtime |
|---|---|---|---|
| cliparse | 0.0% | 0.0% | 100.0% |
| compress | 99.7% | 0.0% | 0.3% |
| httpreq | 60.8% | 0.0% | 39.2% |
| jsondecode | 0.0% | 1.2% | 98.8% |
| pprofparse | 0.0% | 0.0% | 100.0% |
| reusebuf | 100.0% | 0.0% | 0.0% |
| slogbench | 0.0% | 0.0% | 100.0% |
| tmplrender | 0.0% | 0.0% | 100.0% |
| typedreuse | 0.0% | 99.7% | 0.3% |

## Retrospective holdouts: not independent evidence

Holdout v1, unmodified. An analysis rule was once changed until jsonparse passed (bench/HOLDOUT.md), so this says nothing about programs Alloy has not seen. The profile is the test binary's: the stock mode, the hand-reuse mode twice, the fixture and the testing package together. It is not comparable with a stock run above, and there are no runtime totals or collector figures.

| Metric | jsonparse | mutablecache |
|---|---|---|
| Baseline allocated bytes | 7234896 | 53658984 |
| Known allocation identity | 10.2% | 99.3% |
| Class known, identity ambiguous | 0.0% | 0.0% |
| Ownership understood | 4.4% | 0.0% |
| Lifetime inferred | 4.4% | 0.0% |
| Candidate retirement (unconditional) | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 4.4% | 0.0% |
| Independently evaluated | 0.0% | 0.0% |
| Contract-dependent | 4.4% | 0.0% |
| Runtime-assisted opportunity | 0.0% | 24.4% |
| Region shape, bound not shown | 0.0% | 0.0% |
| Unresolved | 3.8% | 74.9% |
| Implicit operations | 2.0% | 0.0% |
| Unmatched | 89.8% | 0.7% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% |

| Primary class | jsonparse | mutablecache |
|---|---|---|
| unmatched_allocation | 89.8% | 0.7% |
| unresolved_lifetime | 3.8% | 74.9% |
| runtime_bookkeeping_required | 0.0% | 24.4% |
| conditional_lifetime | 4.4% | 0.0% |
| implicit_allocation | 2.0% | 0.0% |

| Primary blocker | jsonparse | mutablecache |
|---|---|---|
| shared_mutable_state | 0.6% | 84.1% |
| reflection_created_storage | 73.3% | 0.0% |
| outside_analysis_scope | 16.4% | 0.6% |
| incomplete_frontend | 0.0% | 15.3% |
| unresolved_pointer_alias | 3.2% | 0.0% |
| model_unsupported | 2.0% | 0.0% |
| runtime_internal_allocation | 0.1% | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| jsonparse | 9 | 1 | 4 | 0.0% | 0.0% | 0.0% | 4.4% | does not qualify |
| mutablecache | 3 | 0 | 0 | 0.0% | 0.0% | 24.4% | 24.4% | does not qualify |

Where the bytes were allocated, by entry point of the program. The rest is the testing package, the test itself and the start of the process.

| Workload | Under | Share of the profile |
|---|---|---|
| jsonparse | runStock | 71.4% |
| jsonparse | runHandReuse | 19.2% |
| jsonparse | buildInput | 4.8% |
| jsonparse | the rest | 4.6% |
| mutablecache | runStock | 74.9% |
| mutablecache | runHandReuse | 24.4% |
| mutablecache | the rest | 0.7% |

## A program of useful size: golife

golife analysing one small package of this repository, profiled through a benchmark in its test binary. The scope is the program's own code, cmd/golife and internal/, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.

| Metric | golife |
|---|---|
| Baseline allocated bytes | 535986472 |
| Known allocation identity | 0.0% |
| Class known, identity ambiguous | 0.0% |
| Ownership understood | 0.0% |
| Lifetime inferred | 0.0% |
| Candidate retirement (unconditional) | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% |
| Independently evaluated | 0.0% |
| Contract-dependent | 0.0% |
| Runtime-assisted opportunity | 0.0% |
| Region shape, bound not shown | 0.0% |
| Unresolved | 0.0% |
| Implicit operations | 0.0% |
| Unmatched | 99.9% |
| Lifetime withheld (inside the rows above) | 0.0% |

| Primary class | golife |
|---|---|
| unmatched_allocation | 99.9% |
| implicit_allocation | 0.0% |
| unresolved_lifetime | 0.0% |
| runtime_bookkeeping_required | 0.0% |

| Primary blocker | golife |
|---|---|
| outside_analysis_scope | 99.9% |
| reflection_created_storage | 0.1% |
| model_unsupported | 0.0% |
| runtime_internal_allocation | 0.0% |
| shared_mutable_state | 0.0% |
| ambiguous_allocation_identity | 0.0% |
| incomplete_frontend | 0.0% |
| unresolved_pointer_alias | 0.0% |
| no_static_site | 0.0% |
| no_release_point_found | 0.0% |
| unknown_call_effect | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| golife | 3239 | 7 | 1863 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |

## Public programs written by others: gofmt and callgraph

Unmodified. gofmt from the Go toolchain formats package net/http, profiled through its own test TestAll with one goroutine. callgraph from golang.org/x/tools analyses bench/cliparse. The scope is the command's own package, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.

| Metric | callgraph | gofmt |
|---|---|---|
| Baseline allocated bytes | 505553496 | 72420408 |
| Known allocation identity | 0.0% | 0.0% |
| Class known, identity ambiguous | 0.0% | 0.0% |
| Ownership understood | 0.0% | 0.0% |
| Lifetime inferred | 0.0% | 0.0% |
| Candidate retirement (unconditional) | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% |
| Runtime-assisted opportunity | 0.0% | 0.0% |
| Region shape, bound not shown | 0.0% | 0.0% |
| Unresolved | 0.0% | 0.0% |
| Implicit operations | 0.0% | 0.0% |
| Unmatched | 100.0% | 100.0% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% |

| Primary class | callgraph | gofmt |
|---|---|---|
| unmatched_allocation | 100.0% | 100.0% |
| implicit_allocation | 0.0% | 0.0% |
| unresolved_lifetime | 0.0% | 0.0% |

| Primary blocker | callgraph | gofmt |
|---|---|---|
| outside_analysis_scope | 99.1% | 100.0% |
| reflection_created_storage | 0.8% | 0.0% |
| runtime_internal_allocation | 0.1% | 0.0% |
| model_unsupported | 0.0% | 0.0% |
| no_static_site | 0.0% | 0.0% |
| unresolved_pointer_alias | 0.0% | 0.0% |
| unknown_call_effect | 0.0% | 0.0% |
| ambiguous_allocation_identity | 0.0% | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| callgraph | 8 | 0 | 1 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |
| gofmt | 30 | 0 | 6 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |

## Collector cost in one ordinary run (descriptive, not a benchmark)

Default GC settings, no profiling, one process on a shared machine. Rates are over the wall time of the operation loop.
Scannable is the pointer-bearing heap, stack and global space at the last collection: what one cycle walks.
Heap at end is what was allocated and not yet swept when the loop ended, dead objects included. No collection is forced, so it is not the live heap and not the heap after drain.

| Workload | Allocated | Objects | Allocation rate | GC cycles | Cycles per second | GC CPU share | Scannable | Heap at end | Peak RSS |
|---|---|---|---|---|---|---|---|---|---|
| cliparse | 93.2 MB | 1408238 | 586 MB/s | 25 | 157 | 8.5% | 2.29 MB | 2.93 MB | 10.1 MB |
| compress | 262.0 MB | 12078 | 172 MB/s | 96 | 63 | 3.2% | 0.30 MB | 5.39 MB | 10.5 MB |
| httpreq | 1105.9 MB | 1356455 | 787 MB/s | 262 | 187 | 10.8% | 0.61 MB | 8.35 MB | 20.9 MB |
| jsondecode | 13.5 MB | 80071 | 185 MB/s | 3 | 41 | 2.0% | 2.73 MB | 2.85 MB | 9.5 MB |
| pprofparse | 949.1 MB | 9316677 | 531 MB/s | 303 | 170 | 10.0% | 2.05 MB | 3.36 MB | 11.4 MB |
| reusebuf | 1401.3 MB | 320053 | 694 MB/s | 79 | 39 | 2.9% | 0.38 MB | 34.76 MB | 42.1 MB |
| slogbench | 1.8 MB | 111666 | 10 MB/s | 0 | 0 | 0.0% | 0.30 MB | 1.97 MB | 5.8 MB |
| tmplrender | 121.3 MB | 5112229 | 142 MB/s | 32 | 37 | 1.9% | 2.62 MB | 3.86 MB | 10.6 MB |
| typedreuse | 9.6 MB | 200061 | 66 MB/s | 2 | 14 | 0.7% | 2.22 MB | 2.49 MB | 8.3 MB |

Not measured: how long objects live, the live heap, and the heap after drain.
