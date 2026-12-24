# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93240424 | 262363800 | 1106151208 | 13532744 | 949805488 | 1401469416 | 1817912 | 121265992 | 9627912 |
| Known allocation identity | 91.3% | 99.7% | 96.0% | 7.1% | 74.6% | 100.0% | 0.8% | 51.1% | 99.8% |
| Class known, identity ambiguous | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.3% | 0.0% | 0.0% |
| Ownership understood | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Lifetime inferred | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Candidate retirement (unconditional) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 29.6% | 0.0% | 5.3% | 0.0% | 0.0% | 0.0% | 0.0% |
| Region shape, bound not shown | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 48.4% | 99.7% | 66.0% | 1.2% | 53.5% | 0.0% | 0.2% | 47.9% | 99.8% |
| Implicit operations | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 99.0% | 3.2% | 0.0% |
| Unmatched | 8.7% | 0.3% | 4.0% | 92.9% | 25.4% | 0.0% | 0.9% | 48.9% | 0.2% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% | 0.0% | 0.0% | 7.4% | 0.0% | 0.0% | 0.0% | 0.0% |

## Ordinary workloads and those built for reuse

Mean of the workloads' shares, with the lowest and highest. Built for reuse: reusebuf, typedreuse.

| Share of baseline bytes | ordinary (7) | built for reuse (2) |
|---|---|---|
| Unconditional lifetime | 0.0% (0.0% to 0.0%) | 50.0% (0.0% to 100.0%) |
| Contract-dependent lifetime | 0.0% (0.0% to 0.0%) | 0.0% (0.0% to 0.0%) |
| Independently evaluated | 0.0% (0.0% to 0.0%) | 0.0% (0.0% to 0.0%) |
| Runtime-assisted opportunity | 5.0% (0.0% to 29.6%) | 0.0% (0.0% to 0.0%) |
| Unresolved | 45.3% (0.2% to 99.7%) | 49.9% (0.0% to 99.8%) |
| Implicit operations | 23.9% (0.0% to 99.0%) | 0.0% (0.0% to 0.0%) |
| Unmatched | 25.9% (0.3% to 92.9%) | 0.1% (0.0% to 0.2%) |

## Sites

Static sites, not bytes. Heap sites leave out the ones only guessed to be on the stack. A region is not counted as an inferred lifetime.

| Workload | Heap sites | With an inferred lifetime | Bytes those carry | Region shape | Guessed on the stack | Stack, by the compiler | Eliminated |
|---|---|---|---|---|---|---|---|
| cliparse | 2076 | 59 (2.8%) | 0.0% | 4 | 10228 | 3 | 217 |
| compress | 1939 | 59 (3.0%) | 0.0% | 4 | 10133 | 4 | 181 |
| httpreq | 3204 | 273 (8.5%) | 0.0% | 4 | 14955 | 3 | 228 |
| jsondecode | 1945 | 61 (3.1%) | 0.0% | 4 | 10137 | 3 | 181 |
| pprofparse | 2290 | 64 (2.8%) | 0.0% | 5 | 10260 | 3 | 279 |
| reusebuf | 1936 | 60 (3.1%) | 100.0% | 4 | 10133 | 2 | 180 |
| slogbench | 1969 | 61 (3.1%) | 0.0% | 4 | 10163 | 3 | 191 |
| tmplrender | 2187 | 64 (2.9%) | 0.0% | 4 | 10288 | 4 | 210 |
| typedreuse | 1962 | 61 (3.1%) | 0.0% | 4 | 10143 | 13 | 181 |

## Primary class by workload (share of baseline bytes)

| Class | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| stack_eligible | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| reusable_storage | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| unique_owner_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| transferred_ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| bounded_borrow_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| region_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| conditional_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| runtime_bookkeeping_required | 0.0% | 0.0% | 29.6% | 0.0% | 5.3% | 0.0% | 0.0% | 0.0% | 0.0% | 3.9% | 9.5% |
| unresolved_lifetime | 48.4% | 99.7% | 66.0% | 1.2% | 53.5% | 0.0% | 0.2% | 47.9% | 99.8% | 46.3% | 40.7% |
| implicit_allocation | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 99.0% | 3.2% | 0.0% | 18.6% | 5.1% |
| unmatched_allocation | 8.7% | 0.3% | 4.0% | 92.9% | 25.4% | 0.0% | 0.9% | 48.9% | 0.2% | 20.1% | 9.3% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 29.6% | 0.0% | 5.3% | 100.0% | 0.0% | 0.0% | 0.0% | 15.0% | 44.9% |
| C+ C plus accepted contract assumptions | 0.0% | 0.0% | 29.6% | 0.0% | 5.3% | 100.0% | 0.0% | 0.0% | 0.0% | 15.0% | 44.9% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 29.6% | 0.0% | 5.3% | 100.0% | 0.0% | 0.0% | 0.0% | 15.0% | 44.9% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% | 0.0% |

## Cost without an established lifetime, by primary blocker

Unresolved, runtime-assisted, implicit and unmatched cost. One primary blocker per byte.

| Blocker | Group | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 24.2% | 0.0% | 31.4% | 0.0% | 55.0% | 0.0% | 0.0% | 0.6% | 0.1% | 22.6% |
| unknown_interface_target | missing_analysis_precision | 0.0% | 0.0% | 60.8% | 0.0% | 0.1% | 0.0% | 0.0% | 0.0% | 0.0% | 17.0% |
| unknown_call_effect | missing_dependency_information | 7.7% | 99.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 6.8% |
| ambiguous_allocation_identity | missing_compiler_implementation | 8.7% | 0.1% | 0.0% | 0.0% | 25.4% | 0.0% | 0.0% | 10.6% | 0.0% | 6.6% |
| model_unsupported | missing_compiler_implementation | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 99.0% | 3.2% | 0.0% | 5.1% |
| unresolved_pointer_alias | missing_analysis_precision | 3.3% | 0.0% | 3.4% | 1.2% | 1.4% | 0.0% | 0.1% | 15.2% | 99.7% | 2.1% |
| reflection_created_storage | dynamic_information_unavailable_statically | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 38.3% | 0.0% | 1.5% |
| no_static_site | missing_compiler_implementation | 0.0% | 0.1% | 4.0% | 0.1% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 1.1% |
| incomplete_frontend | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 2.3% | 0.0% | 0.0% | 15.2% | 0.0% | 1.0% |
| no_release_point_found | missing_analysis_precision | 13.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% |
| cross_package_retention | missing_dependency_information | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 8.2% | 0.0% | 0.3% |
| unsafe_boundary | semantic_limitation_of_ownership_strategy | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 7.6% | 0.0% | 0.2% |
| unresolved_panic_cleanup | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 1.1% | 0.0% | 0.0% |
| runtime_internal_allocation | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.1% | 0.0% | 0.0% | 0.3% | 0.0% | 0.1% | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| semantic_limitation_of_ownership_strategy | 902226360 | 22.8% |
| missing_analysis_precision | 768431920 | 19.4% |
| missing_compiler_implementation | 549493744 | 13.9% |
| missing_dependency_information | 278853096 | 7.0% |
| dynamic_information_unavailable_statically | 59008752 | 1.5% |

## Upper bound on what lifting one blocker could recover

Bytes whose every blocker is the named one: the most a single added capability could move, if nothing else then blocked those sites. Overlapping blockers are not split.

| Blocker | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean |
|---|---|---|---|---|---|---|---|---|---|---|
| model_unsupported | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 99.0% | 3.2% | 0.0% | 18.6% |
| reflection_created_storage | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 38.3% | 0.0% | 14.6% |
| unknown_call_effect | 0.0% | 99.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 11.1% |
| shared_mutable_state | 24.2% | 0.0% | 30.7% | 0.0% | 19.8% | 0.0% | 0.0% | 0.6% | 0.1% | 8.4% |
| ambiguous_allocation_identity | 8.7% | 0.1% | 0.0% | 0.0% | 25.4% | 0.0% | 0.0% | 10.6% | 0.0% | 5.0% |
| no_release_point_found | 13.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 1.5% |
| no_static_site | 0.0% | 0.1% | 4.0% | 0.1% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.5% |
| runtime_internal_allocation | 0.0% | 0.0% | 0.0% | 0.1% | 0.0% | 0.0% | 0.3% | 0.0% | 0.1% | 0.1% |
| unresolved_pointer_alias | 0.0% | 0.0% | 0.0% | 0.0% | 0.4% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| cross_package_retention | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 1401261024 | 35.4% |
| long_or_unknown_lived_pointer_free | 1318228000 | 33.3% |
| long_or_unknown_lived_pointer_containing | 672621648 | 17.0% |
| unknown_type | 567074048 | 14.3% |
| runtime_managed | 90176 | 0.0% |
| short_lived_pointer_containing | 0 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| no_blockers | 1947339568 |
| transformation_backend_checks | 1410861200 |
| terminal_release_point | 1285305856 |
| no_retention_by_callee | 943704352 |
| not_in_loop | 935330992 |
| access_completes_before_reuse | 935330992 |
| no_parent_alias_after_spawn | 55558512 |
| supported_site_kind | 49394784 |
| no_deferred_or_panic_use | 48391416 |
| shared_ownership_decision | 9600176 |
| no_retention_in_longer_lived_object | 1226816 |
| single_result_transfer | 1056000 |
| compiler_stack_placement | 0 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
| no_loop_carried_alias | 0 |
| release_not_unique_on_path | 0 |
| no_closure_or_goroutine_alias | 0 |
| bounded_lifetime | 0 |
| region_or_per_iteration_lifetime | 0 |
| traversal_termination | 0 |
| spawn_not_in_loop | 0 |

## Pointer density (share of baseline bytes)

Whether the allocated type can hold pointers, for sites whose type is known. It says nothing about how many of an object's words are pointers: a heap profile does not record that.

| Workload | Pointer-free | Pointer-containing | Type unknown or runtime |
|---|---|---|---|
| cliparse | 1.1% | 47.3% | 51.6% |
| compress | 99.7% | 0.0% | 0.3% |
| httpreq | 90.4% | 5.2% | 4.4% |
| jsondecode | 0.0% | 1.2% | 98.8% |
| pprofparse | 5.8% | 53.0% | 41.2% |
| reusebuf | 100.0% | 0.0% | 0.0% |
| slogbench | 0.0% | 0.1% | 99.9% |
| tmplrender | 0.0% | 47.9% | 52.1% |
| typedreuse | 0.0% | 99.8% | 0.2% |

## Retrospective holdouts: not independent evidence

Holdout v1, unmodified. An analysis rule was once changed until jsonparse passed (bench/HOLDOUT.md), so this says nothing about programs Alloy has not seen. The profile is the test binary's: the stock mode, the hand-reuse mode twice, the fixture and the testing package together. It is not comparable with a stock run above, and there are no runtime totals or collector figures.

| Metric | jsonparse | mutablecache |
|---|---|---|
| Baseline allocated bytes | 7234896 | 53658984 |
| Known allocation identity | 20.6% | 99.4% |
| Class known, identity ambiguous | 0.0% | 0.0% |
| Ownership understood | 0.0% | 0.0% |
| Lifetime inferred | 0.0% | 0.0% |
| Candidate retirement (unconditional) | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% |
| Runtime-assisted opportunity | 0.0% | 24.4% |
| Region shape, bound not shown | 0.0% | 0.0% |
| Unresolved | 8.5% | 74.9% |
| Implicit operations | 12.2% | 0.0% |
| Unmatched | 79.4% | 0.6% |
| Lifetime withheld (inside the rows above) | 0.0% | 0.0% |

| Primary class | jsonparse | mutablecache |
|---|---|---|
| unresolved_lifetime | 8.5% | 74.9% |
| unmatched_allocation | 79.4% | 0.6% |
| runtime_bookkeeping_required | 0.0% | 24.4% |
| implicit_allocation | 12.2% | 0.0% |

| Primary blocker | jsonparse | mutablecache |
|---|---|---|
| shared_mutable_state | 0.7% | 84.1% |
| reflection_created_storage | 73.3% | 0.0% |
| incomplete_frontend | 0.0% | 15.3% |
| model_unsupported | 12.2% | 0.0% |
| unresolved_pointer_alias | 7.6% | 0.0% |
| outside_analysis_scope | 4.4% | 0.6% |
| ambiguous_allocation_identity | 1.5% | 0.0% |
| unsafe_boundary | 0.2% | 0.0% |
| runtime_internal_allocation | 0.1% | 0.0% |
| no_static_site | 0.0% | 0.0% |
| unresolved_panic_cleanup | 0.0% | 0.0% |

| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |
|---|---|---|---|---|---|---|---|---|
| jsonparse | 1778 | 58 | 9924 | 0.0% | 0.0% | 0.0% | 0.0% | does not qualify |
| mutablecache | 1324 | 38 | 9601 | 0.0% | 0.0% | 24.4% | 24.4% | does not qualify |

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
