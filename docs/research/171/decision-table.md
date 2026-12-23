# Issue #171: what each reuse strategy has to show, and where

One row per strategy. A site is rewritten only if every line of its row holds.
`Decide` (`internal/ownership/decide.go`) puts the evidence together. A fact without a
proof in `internal/ownership/proofs.go` blocks, and so does an obligation that the
strategy owes and does not pass.

## State

| Strategy | Flag | State | Obligations owed (`ownership.Owed`) |
|---|---|---|---|
| bytes | none | enabled | `not_loop_carried` |
| growth | `-growth` | enabled | `previous_generation_dead` |
| typed | `-typed` | enabled | `not_loop_carried` |
| regions | `-regions` | enabled | `cohort_in_one_iteration`, and the bytes decision of each member |
| slots | `-slots` | **disabled** (`strategy_disabled`) | `old_value_dead`, `owned_storage`, `supported_slot` |

## Shared evidence

Every strategy needs these. The facts come from the deep trace and the callee summaries
(`ownership.Set.collect`, `about`); for slots, from the container as well
(`Set.Holder`, `holderTrace.scan`).

| Obligation | Refused as |
|---|---|
| `identity_unique` | `ambiguous_allocation_identity`, `no_decision_for_allocation` |
| `no_retention` | `store_escape`, `store_to_map`, `interface_box`, `panic_escape`, `closure_capture_escape`, `append_may_replace`, `callee_retains`, `prints_reference`, `stored_in_followed_memory`, `held_in_aggregate`, `holder_copied` |
| `no_publication` | `returned`, `returned_to_unknown_caller`, `captured`, `spawned`, `callee_spawns`, `spawn_in_sync_callee`, `channel_reference_transfer`, `select_participation`, `holder_published`, `holder_type_converted` |
| `no_unknown_effect` | `dynamic_call`, `unmodelled_callee`, `callee_unknown`, `external_contract`, `accessor_not_analysed`, `holder_reaches_reflect_or_unsafe`, `reference_to_integer`, `unsafe_conversion`, and every code that is not listed |
| `analysis_complete` | `analysis_limit_exceeded`, `summary_not_converged`, `methods_not_enumerated`; no proof discharges these |
| `operation_valid` | `unknown_strategy`, `operation_not_identified`, `operation_not_about_allocation`, `holder_not_traced` |
| any owed obligation | `obligation_not_passed` |

A store of a reference is no fact only if every memory that its address can denote is
followed ([results.md](results.md#a-store-through-an-address-that-can-mean-several-things)).

Tests: `TestDecide`, `TestObligationNotPassedIsOpen`, `TestWithRefusesAnotherSet`,
`TestFactsCannotBeChanged`, `TestDecideChecksTheOperation`, `TestForcedLimitsDecline`,
`TestIdentity` (`internal/ownership`); `TestEnforcement` (`internal/ownership/compare`)
for the whole path to the rewritten source.

## Strategy evidence

| Strategy | Own evidence | Refused as (own codes) | Decided in | Rewritten in |
|---|---|---|---|---|
| bytes | no alias crosses the iteration; every instantiation analysed; no re-entry; length type; zeroing | `alias_stored`, `loop_carried_alias`, `instantiation_not_analysed`, `callers_not_analysed`, `test_files_not_analysed`, `test_files_change_callee`, `retained_across_unproven_call`, `retention_bound_exceeds_length_type` | `iterlife.go:Analyse`, `reclaim.go:Plan.authorise`, `loopown.go:Authority.Allocation` | `reuse.go:planEligible`, `transformFile` |
| growth | the previous generation is dead; capacity, nil-ness and overlap are not observed; every append of the variable is replaced | `previous_generation_*`, `capacity_observable`, `source_overlaps_destination`, `result_escapes`, `append_outside_rewrite` | `appendgen/decision.go:decider.authorise`, `loopown.go:Authority.Growth` | `growth.go:growthPlanEligible`, `growthSites` |
| typed | as bytes, and no reference to the record is stored in memory reached from it; the type can be reset; for a kept field array, a decision of its own | `stored_in_followed_memory`, `field_not_only_read`, `record_not_reused`, `post_statement_after_release`, `unsupported_type_*` | `loaded.go:storedInside`, `FieldArrays`; `reclaim.go:Plan.authorise` | `typed.go:typedEligibleOne`, `retainableFields`, `typedSites` |
| regions | all members allocated and dead in one iteration, no pointers | `spans_regions`, `loop_carried_alias`, `pointer_containing_region`, `external_alias` codes | `region/decision.go:authorise` | `reuse.go:cohortOf` |
| slots | the old value of the slot is dead; each store has its own fresh allocation; the container is seen whole; the rewritten statement is the analysed one and names the same slot | `surviving_reader`, `replacement_order_unknown`, `concurrent_access_possible`, `stored_value_*`, `container_*`, `capacity_observable`, `line_directive`, `store_not_analysed`, `slot_may_move` | `slotgen/order.go:oldValues`, `slotgen/decision.go:decide`, `require`; `slotgen/switch.go:ForCommand` | `slots.go:slotPlanFor`, `slotBetween`, `slotSites` |

## Paired regression tests

Programs are in `testdata/ownership171` unless a path is given.

| Strategy | Rewritten, same output | Declined, or the output would change | Test |
|---|---|---|---|
| bytes | `bytes_control`, `bytes_same_line`, `bytes_local_pointer`, `bytes_held_address_control` | `bytes_deep_chain`, `bytes_cond_dest`, `bytes_held_address`, `bytes_map_key`, `bytes_dup_arg`, `bytes_returned_alias`, `bytes_method_receiver`, `bytes_generic_*`, `bytes_test_*` | `TestLoopReuseOwnershipControls`, `TestLoopReuseOwnershipDeclines`, `TestLoopReuseCountsTestInstantiations`, `TestLoopReuseCountsCalleesOfTheTestBuild` (`cmd/golife`) |
| growth | `growth_control` | `growth_deep_chain`, `growth_cond_dest`, `growth_held_address`, `growth_map_key`, `growth_returned`, `growth_old_subslice`, `growth_generic_iface` | the first two of these |
| typed | `typed_control`, `typed_loaded`, `typed_held_address_control` | `typed_self_reference`, `typed_child_parent`, `typed_generic_iface`, `typed_cond_dest`, `typed_cond_owner`, `typed_held_address` and ten more `typed_*` | the first two of these |
| regions | `regions_control`, `regions_held_address_control` | `regions_deep_chain`, `regions_cond_dest`, `regions_held_address`, `regions_map_key`, `regions_captured`, `regions_generic_iface` | the first two of these |
| slots, off | none | every `slot_*` and `order_*`, `testdata/slot_reuse`, `testdata/slotgen`: all decline as `strategy_disabled` | `TestSlotReuseIsSwitchedOff` (`cmd/golife`, `cmd/alloy`), `TestSlotSwitchLeavesOtherStrategies`, `TestSlotSwitchInEveryCommand` |
| slots, `ALLOY_UNSAFE_SLOTS=1` | `slot_control`, `testdata/slot_reuse` | `slot_*`, `order_*` | `TestSlotReuse*`, `TestReuseSlotsEndToEnd`, `TestUnsafeSlotsAreMarked` (`cmd/golife`) |

`test_files_change_callee` (`loopown/testbuild.go`) applies to bytes, growth, typed and regions.
Its programs are `*_test_override*`, `bytes_test_builtin` and `typed_test_decoder`, and
`test_files_control` is rewritten under each of the four strategies
(`TestLoopReuseCountsCalleesOfTheTestBuild`).

`TestLoopOwnershipReasonIsTheSameEverywhere` (`cmd/alloy`) checks that all commands give
the same answer for the loop strategies.
