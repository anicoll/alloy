# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93242632 | 262387888 | 1106116648 | 13527328 | 949813432 | 1401461912 | 1821184 | 121271256 | 9627912 |
| Known allocation identity | 0.0% | 99.7% | 60.8% | 1.2% | 0.0% | 100.0% | 0.0% | 0.3% | 99.7% |
| Ownership understood | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Lifetime inferred | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Candidate retirement (unconditional) | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% |
| Candidate retirement (contract-dependent) | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Implicit operations | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% |
| Unmatched | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 100.0% | 99.7% | 0.3% |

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
| implicit_allocation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% | 0.0% | 0.0% |
| unmatched_allocation | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 100.0% | 99.7% | 0.3% | 59.8% | 40.7% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| C+ C plus accepted contract assumptions | 0.0% | 99.7% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% | 40.0% | 59.2% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 11.1% | 35.4% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 100.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 11.1% | 35.4% |

## Cost without an established lifetime, by primary blocker

Unresolved, runtime-assisted, implicit and unmatched cost. One primary blocker per byte.

| Blocker | Group | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|---|
| outside_analysis_scope | missing_dependency_information | 91.3% | 0.3% | 39.2% | 6.0% | 100.0% | 0.0% | 1.4% | 30.3% | 0.2% | 38.1% |
| reflection_created_storage | dynamic_information_unavailable_statically | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 69.4% | 0.0% | 2.4% |
| ambiguous_allocation_identity | missing_compiler_implementation | 8.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.0% | 0.0% | 0.0% | 0.2% |
| model_unsupported | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% | 0.0% |
| unresolved_pointer_alias | missing_analysis_precision | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| runtime_internal_allocation | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.0% |
| no_static_site | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| unknown_call_effect | missing_dependency_information | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| incomplete_frontend | missing_compiler_implementation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| missing_dependency_information | 1506686648 | 38.1% |
| dynamic_information_unavailable_statically | 96645936 | 2.4% |
| missing_compiler_implementation | 10428024 | 0.3% |
| missing_analysis_precision | 373888 | 0.0% |
| semantic_limitation_of_ownership_strategy | 169984 | 0.0% |

## Upper bound on what lifting one blocker could recover

Bytes whose every blocker is the named one: the most a single added capability could move, if nothing else then blocked those sites. Overlapping blockers are not split.

| Blocker | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | mean |
|---|---|---|---|---|---|---|---|---|---|---|
| outside_analysis_scope | 91.3% | 0.3% | 39.2% | 6.0% | 100.0% | 0.0% | 1.4% | 30.3% | 0.2% | 29.9% |
| reflection_created_storage | 0.0% | 0.0% | 0.0% | 92.7% | 0.0% | 0.0% | 0.0% | 69.4% | 0.0% | 18.0% |
| ambiguous_allocation_identity | 8.7% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 98.0% | 0.0% | 0.0% | 11.9% |
| runtime_internal_allocation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.5% | 0.0% | 0.1% | 0.1% |
| model_unsupported | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% | 0.0% |
| shared_mutable_state | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| no_static_site | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 2335365536 | 59.0% |
| unknown_type | 1613652440 | 40.8% |
| short_lived_pointer_containing | 9600176 | 0.2% |
| long_or_unknown_lived_pointer_free | 383872 | 0.0% |
| long_or_unknown_lived_pointer_containing | 160000 | 0.0% |
| runtime_managed | 108168 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| transformation_backend_checks | 2344965712 |
| no_retention_by_callee | 943704688 |
| bounded_lifetime | 0 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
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
