# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93242632 | 262387888 | 1106116648 | 13527328 | 949813432 | 1401461912 | 1821184 | 121271256 | 9627912 |
| Known allocation identity | 91.3% | 99.8% | 96.0% | 7.2% | 74.7% | 100.0% | 0.8% | 51.1% | 99.8% |
| Ownership understood | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Lifetime inferred | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Candidate retirement (unconditional) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 29.6% | 0.0% | 5.7% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 48.4% | 99.8% | 66.0% | 1.2% | 53.1% | 0.0% | 0.1% | 47.9% | 0.1% |
| Implicit operations | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.7% | 3.2% | 0.0% |
| Unmatched | 8.7% | 0.2% | 4.0% | 92.8% | 25.3% | 0.0% | 99.2% | 48.9% | 0.2% |

## Primary class by workload (share of baseline bytes)

| Class | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| stack_eligible | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| reusable_storage | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| unique_owner_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| transferred_ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| bounded_borrow_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| region_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| conditional_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% | 11.1% | 0.2% |
| runtime_bookkeeping_required | 0.0% | 0.0% | 29.6% | 0.0% | 5.7% | 0.0% | 0.0% | 0.0% | 0.0% | 3.9% | 9.7% |
| unresolved_lifetime | 48.4% | 99.8% | 66.0% | 1.2% | 53.1% | 0.0% | 0.1% | 47.9% | 0.1% | 35.2% | 40.4% |
| implicit_allocation | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.7% | 3.2% | 0.0% | 7.7% | 5.0% |
| unmatched_allocation | 8.7% | 0.2% | 4.0% | 92.8% | 25.3% | 0.0% | 99.2% | 48.9% | 0.2% | 31.0% | 9.3% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 29.6% | 0.0% | 5.7% | 100.0% | 0.0% | 0.0% | 0.0% | 15.0% | 45.0% |
| C+ C plus accepted contract assumptions | 0.0% | 0.0% | 29.6% | 0.0% | 5.7% | 100.0% | 0.0% | 0.0% | 99.7% | 26.1% | 45.3% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 29.6% | 0.0% | 5.7% | 100.0% | 0.0% | 0.0% | 0.0% | 15.0% | 45.0% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 29.6% (no) | 0.0% (no) | 5.7% (no) | 100.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 15.0% | 45.0% |

## Cost without an established lifetime, by primary blocker

Unresolved, runtime-assisted, implicit and unmatched cost. One primary blocker per byte.

| Blocker | Group | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 31.8% | 0.1% | 31.4% | 0.0% | 55.5% | 0.0% | 0.0% | 8.2% | 0.1% | 23.1% |
| unknown_interface_target | missing_analysis_precision | 0.0% | 0.0% | 60.8% | 0.0% | 0.1% | 0.0% | 0.0% | 0.0% | 0.0% | 17.0% |
| ambiguous_allocation_identity | missing_compiler_implementation | 8.7% | 0.0% | 0.0% | 0.0% | 25.3% | 0.0% | 98.2% | 10.6% | 0.0% | 6.7% |
| unknown_call_effect | missing_dependency_information | 0.0% | 99.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 6.6% |
| model_unsupported | missing_compiler_implementation | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.7% | 3.2% | 0.0% | 5.0% |
| unresolved_pointer_alias | missing_analysis_precision | 3.3% | 0.0% | 3.4% | 1.2% | 1.0% | 0.0% | 0.0% | 15.2% | 0.0% | 1.7% |
| reflection_created_storage | dynamic_information_unavailable_statically | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 38.3% | 0.0% | 1.5% |
| no_static_site | missing_compiler_implementation | 0.0% | 0.1% | 4.0% | 0.1% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 1.1% |
| incomplete_frontend | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 2.3% | 0.0% | 0.0% | 15.2% | 0.0% | 1.0% |
| no_release_point_found | missing_analysis_precision | 13.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% |
| cross_package_retention | missing_dependency_information | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 8.2% | 0.0% | 0.3% |
| unresolved_panic_cleanup | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 1.1% | 0.0% | 0.0% |
| runtime_internal_allocation | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| semantic_limitation_of_ownership_strategy | 913998552 | 23.1% |
| missing_analysis_precision | 754609840 | 19.1% |
| missing_compiler_implementation | 548914816 | 13.9% |
| missing_dependency_information | 271874456 | 6.9% |
| dynamic_information_unavailable_statically | 59011328 | 1.5% |

## Upper bound on what lifting one blocker could recover

Bytes whose every blocker is the named one: the most a single added capability could move, if nothing else then blocked those sites. Overlapping blockers are not split.

| Blocker | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean |
|---|---|---|---|---|---|---|---|---|---|---|
| ambiguous_allocation_identity | 8.7% | 0.0% | 0.0% | 0.0% | 25.3% | 0.0% | 98.2% | 10.6% | 0.0% | 15.9% |
| reflection_created_storage | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 38.3% | 0.0% | 14.6% |
| unknown_call_effect | 0.0% | 99.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 11.1% |
| shared_mutable_state | 24.2% | 0.0% | 30.7% | 0.0% | 20.3% | 0.0% | 0.0% | 8.2% | 0.1% | 9.3% |
| model_unsupported | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.7% | 3.2% | 0.0% | 7.7% |
| no_release_point_found | 13.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 1.5% |
| no_static_site | 0.0% | 0.1% | 4.0% | 0.1% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.5% |
| runtime_internal_allocation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.1% |
| cross_package_retention | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 1401261024 | 35.4% |
| long_or_unknown_lived_pointer_free | 1318250176 | 33.3% |
| long_or_unknown_lived_pointer_containing | 663575392 | 16.8% |
| unknown_type | 566475256 | 14.3% |
| short_lived_pointer_containing | 9600176 | 0.2% |
| runtime_managed | 108168 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| transformation_backend_checks | 1410861200 |
| no_retention_by_callee | 9600176 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
| bounded_lifetime | 0 |
| region_or_per_iteration_lifetime | 0 |
| traversal_termination | 0 |

## Collector cost in one ordinary run (descriptive, not a benchmark)

Default GC settings, no profiling, one process on a shared machine. Scan bytes are heap, stacks and globals the collector walked.

| Workload | Allocated | Objects | GC cycles | GC CPU share | Scanned per cycle | Scanned / allocated | Live heap at end | Peak RSS |
|---|---|---|---|---|---|---|---|---|
| cliparse | 93.2 MB | 1408302 | 27 | 9.8% | 77.8 kB | 0.0225 | 3.45 MB | 10.5 MB |
| compress | 262.0 MB | 12094 | 104 | 4.5% | 0.1 kB | 0.0000 | 3.19 MB | 11.4 MB |
| httpreq | 1105.9 MB | 1356476 | 231 | 11.8% | 0.9 kB | 0.0002 | 9.12 MB | 29.2 MB |
| jsondecode | 13.5 MB | 80070 | 3 | 4.1% | 912.8 kB | 0.2025 | 3.19 MB | 9.7 MB |
| pprofparse | 949.1 MB | 9316726 | 347 | 22.4% | 0.7 kB | 0.0003 | 1.87 MB | 18.4 MB |
| reusebuf | 1401.3 MB | 320089 | 81 | 6.9% | 0.1 kB | 0.0000 | 31.49 MB | 52.2 MB |
| slogbench | 1.8 MB | 111670 | 0 | 0.0% | 14.5 kB | 0.0080 | 1.99 MB | 5.9 MB |
| tmplrender | 121.3 MB | 5112338 | 40 | 5.9% | 18.1 kB | 0.0060 | 2.39 MB | 12.0 MB |
| typedreuse | 9.6 MB | 200073 | 2 | 0.8% | 981.9 kB | 0.2040 | 2.56 MB | 8.5 MB |
