# Deterministic reclamation feasibility: development workloads

Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).
Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.

| Metric | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse |
|---|---|---|---|---|---|---|---|---|---|
| Baseline allocated bytes | 93248128 | 262535072 | 1106121632 | 13527440 | 949538712 | 1401467736 | 1819136 | 121271184 | 9633440 |
| Known allocation identity | 91.3% | 99.8% | 96.0% | 7.2% | 74.7% | 100.0% | 0.8% | 51.1% | 99.8% |
| Ownership understood | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Lifetime inferred | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% |
| Candidate retirement | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Independently evaluated | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Contract-dependent | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% |
| Runtime-assisted opportunity | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Unresolved | 48.4% | 99.8% | 95.6% | 1.2% | 58.8% | 0.0% | 0.1% | 47.9% | 0.2% |
| Implicit operations | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.8% | 3.2% | 0.0% |
| Unmatched | 8.7% | 0.2% | 4.0% | 92.8% | 25.3% | 0.0% | 99.2% | 48.9% | 0.2% |

## Primary class by workload (share of baseline bytes)

| Class | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|
| stack_eligible | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| reusable_storage | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| unique_owner_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| transferred_ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| bounded_borrow_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| region_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| conditional_lifetime | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 99.7% | 0.2% |
| runtime_bookkeeping_required | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| unresolved_lifetime | 48.4% | 99.8% | 95.6% | 1.2% | 58.8% | 0.0% | 0.1% | 47.9% | 0.2% | 50.1% |
| implicit_allocation | 42.9% | 0.0% | 0.4% | 5.9% | 15.8% | 0.0% | 0.8% | 3.2% | 0.0% | 5.0% |
| unmatched_allocation | 8.7% | 0.2% | 4.0% | 92.8% | 25.3% | 0.0% | 99.2% | 48.9% | 0.2% | 9.3% |

## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)

| Strategy | cliparse | compress | httpreq | jsondecode | pprofparse | reusebuf | slogbench | tmplrender | typedreuse | pooled |
|---|---|---|---|---|---|---|---|---|---|---|
| A static lifetime inference only | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| B static inference plus inferred regions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| C static inference plus runtime-assisted ownership | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| C+ C plus accepted contract assumptions | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 99.7% | 35.6% |
| D hybrid compiler and tracing collector | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 100.0% | 0.0% | 0.0% | 0.0% | 35.4% |
| E strict GC-free compilation | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 100.0% (no) | 0.0% (no) | 0.0% (no) | 0.0% (no) | 35.4% |

## Unresolved and implicit cost by primary blocker (pooled bytes)

| Blocker | Group | Bytes | Share of pooled baseline |
|---|---|---|---|
| shared_mutable_state | semantic_limitation_of_ownership_strategy | 913750248 | 23.1% |
| unknown_interface_target | missing_analysis_precision | 673317200 | 17.0% |
| unknown_call_effect | missing_dependency_information | 261889920 | 6.6% |
| ambiguous_allocation_identity | missing_compiler_implementation | 199029784 | 5.0% |
| unresolved_pointer_alias | missing_analysis_precision | 103019584 | 2.6% |
| incomplete_frontend | missing_compiler_implementation | 18432288 | 0.5% |
| cross_package_retention | missing_dependency_information | 9985496 | 0.3% |
| unresolved_panic_cleanup | missing_compiler_implementation | 1288592 | 0.0% |

| Blocker group | Bytes | Share |
|---|---|---|
| semantic_limitation_of_ownership_strategy | 913750248 | 23.1% |
| missing_analysis_precision | 776336784 | 19.6% |
| missing_dependency_information | 271875416 | 6.9% |
| missing_compiler_implementation | 218750664 | 5.5% |

## GC classes (pooled bytes)

| Class | Bytes | Share |
|---|---|---|
| short_lived_pointer_free | 1401261024 | 35.4% |
| long_or_unknown_lived_pointer_free | 1318223568 | 33.3% |
| long_or_unknown_lived_pointer_containing | 663459760 | 16.8% |
| unknown_type | 566500520 | 14.3% |
| short_lived_pointer_containing | 9600288 | 0.2% |
| runtime_managed | 117320 | 0.0% |

## Outstanding obligations (pooled bytes of sites carrying each)

| Obligation | Bytes |
|---|---|
| transformation_backend_checks | 1410861312 |
| no_retention_by_callee | 9600288 |
| lowered_pointer_liveness | 0 |
| panic_cleanup | 0 |
| bounded_lifetime | 0 |
| region_or_per_iteration_lifetime | 0 |
| traversal_termination | 0 |
