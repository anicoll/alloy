# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93248128 | 262535072 | 1106121632 | 13527440 | 949538712 | 1401467736 | 1819136 | 121271184 | 9633440 |
| Known allocation identity | 0.0% | 99.7% | 60.8% | 1.2% | 0.0% | 100.0% | 0.0% | 0.3% | 99.7% |
| Ownership understood | 0.0% | 99.6% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Lifetime inferred | 0.0% | 99.6% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Candidate retirement | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 99.6% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Implicit operations | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% |
| Unmatched | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 100.0% | 99.7% | 0.3% |

## Primary class by workload (share of baseline bytes)

| Class | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|
| stack_eligible | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| reusable_storage | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| unique_owner_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| transferred_ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| bounded_borrow_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| region_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| conditional_lifetime | 0.0% | 99.6% | 60.8% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% | 23.8% |
| runtime_bookkeeping_required | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| unresolved_lifetime | 0.0% | 0.0% | 0.0% | 1.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| implicit_allocation | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.3% | 0.0% | 0.0% |
| unmatched_allocation | 100.0% | 0.3% | 39.2% | 98.8% | 100.0% | 0.0% | 100.0% | 99.7% | 0.3% | 40.7% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| C+ C plus accepted contract assumptions | 0.0% | 99.6% | 60.8% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% | 59.2% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 100.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 35.4% |

## Unresolved and implicit cost by primary blocker (pooled bytes)

| Blocker | Group | Bytes | Share of pooled baseline |
|---|---|---|---|
| ambiguous_allocation_identity | missing_compiler_implementation | 449568 | 0.0% |
| unresolved_pointer_alias | missing_analysis_precision | 333312 | 0.0% |
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 183424 | 0.0% |
| unknown_call_effect | missing_dependency_information | 0 | 0.0% |
| incomplete_frontend | missing_compiler_implementation | 0 | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| missing_compiler_implementation | 449568 | 0.0% |
| missing_analysis_precision | 333312 | 0.0% |
| semantic_limitation_of_ownership_strategy | 183424 | 0.0% |
| missing_dependency_information | 0 | 0.0% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 2335365536 | 59.0% |
| unknown_type | 1613562600 | 40.8% |
| short_lived_pointer_containing | 9600288 | 0.2% |
| long_or_unknown_lived_pointer_free | 356736 | 0.0% |
| long_or_unknown_lived_pointer_containing | 160000 | 0.0% |
| runtime_managed | 117320 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| transformation_backend_checks | 2344965824 |
| no_retention_by_callee | 943704800 |
| bounded_lifetime | 0 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
| region_or_per_iteration_lifetime | 0 |
| traversal_termination | 0 |
