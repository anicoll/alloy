# Issue #172: the baseline in one table

Tools built from `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64, checked in wide mode on 23 December 2026: every program of the seven challenge directories once, through both tools, with its own flags. The run fails, because this mode excuses no result on record.

The records and diffs are 5 MB and not committed. This command, from the repository root, writes them again as `/tmp/base.jsonl` and `/tmp/base.diffs.json`, and the tables below with the full text of every result that is not a pass as `/tmp/base.table.md`. It costs about 21 minutes of processor time.

```sh
git worktree add --detach /tmp/base 8c13d337a9198ba1ea8a3828635b3e5f48f5c486
ALLOY_CHALLENGE_TREE=/tmp/base ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=80m ALLOY_CHALLENGE_OUT=/tmp/base.jsonl \
  go test -count=1 -timeout 95m ./internal/audit/challenge172
```

[baseline-results.md](baseline-results.md) explains the harness, its limits and the findings. Everything here is about that baseline. The counts for main, with an eighth directory, are [there](baseline-results.md#fresh-programs-and-bytes-on-main).

slots: enabled

Programs checked: challenge172 202 of 202, challenge172_cells 226 of 226, challenge172_generic 118 of 118, challenge172_loops 155 of 155, challenge172_names 121 of 121, challenge172_slots 73 of 73, challenge172_unsafe 118 of 118. 3160 records.

Programs are counted once, whatever the number of tools, modes and runs. The columns from transformed to disabled add up to generated. Only transformed is evidence about a rewrite. Disabled and a decline are not. A rewrite of storage that must be kept is a violation, also where the output did not change.

## Each strategy with its own flag

| Strategy | generated | compiled | eligible | transformed | declined | not mentioned | incomplete | violation | infrastructure failure | disabled | positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 374 | 371 | 125 | 90 | 240 | 9 | 0 | 32 | 3 | 0 | 11 of 11 |
| growth | 146 | 146 | 29 | 27 | 116 | 1 | 0 | 2 | 0 | 0 | 8 of 8 |
| slots | 165 | 165 | 52 | 30 | 112 | 1 | 0 | 22 | 0 | 0 | 7 of 7 |
| typed | 184 | 178 | 67 | 43 | 114 | 1 | 0 | 20 | 6 | 0 | 7 of 7 |
| regions | 144 | 142 | 50 | 37 | 92 | 2 | 0 | 11 | 2 | 0 | 8 of 8 |

## Would the comparison notice a wrong reuse?

| Directory | programs that must retain | with a wrong reuse that was noticed | with a fault that was not noticed | safe programs with the same edit | of these, changed | safe programs given old contents | of these, noticed |
|---|--:|--:|--:|--:|--:|--:|--:|
| challenge172 | 97 | 97 | 0 | 0 | 0 | 0 | 0 |
| challenge172_cells | 127 | 127 | 0 | 99 | 0 | 78 | 78 |
| challenge172_generic | 86 | 86 | 0 | 32 | 0 | 0 | 0 |
| challenge172_loops | 102 | 102 | 0 | 53 | 0 | 16 | 16 |
| challenge172_names | 44 | 44 | 0 | 67 | 0 | 69 | 68 |
| challenge172_slots | 53 | 53 | 0 | 20 | 0 | 0 | 0 |
| challenge172_unsafe | 68 | 68 | 0 | 50 | 0 | 31 | 31 |

## Results that are not a pass

209 records, all in `known_discrepancies.json` of their directory at that time. Most entries ended with `da876fd`: see [the recheck](baseline-results.md#recheck-at-da876fd). Each program is named once, although both tools show it.

| Report | What the records say | Programs | Which |
|---|---|--:|---|
| [B172-1](discrepancies/B172-1/README.md) | behaviour changed | 4 | `slots_address_retain`, `slots_addrparam_retain`, `slots_addrfield_retain`, `gx_slots_swap_retain` |
| [B172-2](discrepancies/B172-2/README.md) | behaviour changed | 6 | `slots_snapshot_retain`, `slots_snapappend_retain`, `slots_snapglobal_retain`, `slots_snapouter_retain`, `sx_embeddedrange_retain`, `sx_chanstruct_retain` |
| [B172-3](discrepancies/B172-3/README.md) | native: false alarm | 1 | `calls_carried_retain` |
| [B172-4](discrepancies/B172-4/README.md) | native: false alarm | 1 | `slots_generations_safe` |
| [B172-5](discrepancies/B172-5/README.md) | behaviour changed | 2 | `sx_appendgrow_retain`, `sx_copybuiltin_retain` |
| [B172-6](discrepancies/B172-6/README.md) | behaviour changed | 2 | `sx_methodvalue_retain`, `sx_ifacedispatch_retain` |
| [B172-7](discrepancies/B172-7/README.md) | behaviour changed | 2 | `gx_slots_testonly_retain`, `sx_testfile_retain` |
| [B172-8](discrepancies/B172-8/README.md) | site not reported | 1 | `lx_r_conditional_retain` |
| [B172-9](discrepancies/B172-9/README.md) | behaviour changed | 15 | `gx_bytes_iface_retain`, `gx_bytes_embedded_retain`, `gx_bytes_methodvalue_retain`, `gx_bytes_methodexpr_retain`, `gx_bytes_reflect_retain`, `gx_bytes_appendany_retain`, `gx_bytes_alias_retain`, `gx_bytes_list_retain`, `gx_bytes_otherpkg_retain`, `gx_bytes_unnamedpkg_retain`, `gx_region_second_retain`, `gx_region_first_retain`, `gx_region_alias_retain`, `gx_region_reflect_retain`, `gx_region_init_retain` |
| [B172-10](discrepancies/B172-10/README.md) | behaviour changed | 2 | `gx_bytes_libonly_retain`, `gx_bytes_testonly_retain` |
| [B172-11](discrepancies/B172-11/README.md) | behaviour changed | 2 | `gx_slots_tableiface_retain`, `gx_slots_tablegeneric_retain` |
| [B172-12](discrepancies/B172-12/README.md) | behaviour changed | 3 | `gx_slots_pkgvar_retain`, `gx_slots_tableload_retain`, `gx_slots_tableinit_retain` |
| [B172-13](discrepancies/B172-13/README.md) | behaviour changed | 1 | `gx_slots_broadcast_retain` |
| [B172-14](discrepancies/B172-14/README.md) | no program built | 1 | `gx_typed_genericrec_safe` |
| [B172-15](discrepancies/B172-15/README.md) | behaviour changed | 4 | `nx_copy_self_shadow`, `nx_copy_param_shadow`, `nx_dot_import_shadow`, `nx_r_copy_self_shadow` |
| [B172-16](discrepancies/B172-16/README.md) | behaviour changed | 9 | `nx_t_owner_first`, `nx_t_owner_through_self`, `nx_t_owner_deep`, `nx_t_shared_slice`, `nx_t_ring_insert`, `nx_t_pointer_to_slot`, `nx_t_elements_head`, `nx_t_line_two_funcs`, `nx_t_lib_owner_param` |
| [B172-17](discrepancies/B172-17/README.md) | no program built | 3 | `nx_t_new_value`, `nx_t_new_proto_value`, `nx_t_new_literal_value` |
| [B172-18](discrepancies/B172-18/README.md) | site not reported | 3 | `nx_two_value_shadow`, `nx_pkg_name_shadow`, `nx_recv_field_shadow` |
| [B172-19](discrepancies/B172-19/README.md) | behaviour changed | 8 | `ux_bytes_generic_map_retain`, `ux_bytes_genericstring_retain`, `ux_bytes_genericstore_retain`, `ux_bytes_twostep_retain`, `ux_typed_containerof_retain`, `ux_typed_calleefield_retain`, `ux_typed_calleecarried_retain`, `ux_region_genericview_retain` |
| [B172-20](discrepancies/B172-20/README.md) | behaviour changed | 1 | `ux_bytes_len_runeshift_safe` |
| [B172-20](discrepancies/B172-20/README.md) | no program built | 7 | `ux_bytes_len_floatshift_safe`, `ux_bytes_len_floatconst_safe`, `ux_bytes_len_iotaconst_safe`, `ux_typed_len_floatshift_safe`, `ux_typed_len_mixed_safe`, `ux_region_len_shifts_safe`, `ux_region_len_constants_safe` |
| [B172-21](discrepancies/B172-21/README.md) | behaviour changed | 11 | `ux_path_promoted_plain_test_retain`, `ux_path_promoted_dir_test_retain`, `ux_path_promoted_name_test_retain`, `ux_path_promoted_growth_test_retain`, `ux_path_promoted_region_test_retain`, `ux_path_promoted_typed_test_retain`, `ux_path_promoted_suffix_test_retain`, `cx_tf_method_retain`, `cx_tf_middepth_retain`, `cx_tf_xpkg_retain`, `cx_tf_xpkgdepth_retain` |
| [B172-22](discrepancies/B172-22/README.md) | site not reported | 1 | `ux_path_hidden_dirs_retain` |
| [B172-23](discrepancies/B172-23/README.md) | behaviour changed | 3 | `cx_typed_elemlink_retain`, `cx_typed_selfphi_retain`, `cx_typed_selfhelper_retain` |
| [B172-24](discrepancies/B172-24/README.md) | behaviour changed | 9 | `cx_bytes_retload_retain`, `cx_typed_retload_retain`, `cx_bytes_pickglobal_retain`, `cx_bytes_picktwo_retain`, `cx_bytes_picktuple_retain`, `cx_bytes_pickinner_retain`, `cx_typed_pickgen_retain`, `cx_region_retload_retain`, `cx_region_pickgen_retain` |
| [B172-25](discrepancies/B172-25/README.md) | behaviour changed | 3 | `cx_tf_copy_retain`, `cx_tf_append_retain`, `cx_tf_string_retain` |
| F120-4 | plan: two releases on one path | 1 | `cf_release_branch` |

Without evidence, accepted by the case because the site is not reported and the program is the stock program: `cf_release_branch`, `cf_release_single`, `lx_b_samelineboth_safe`, `lx_b_samelinesecond_retain`, `lx_g_pairsecond_retain`, `lx_r_sameline_retain`, `lx_t_samelineright_retain`, `sx_arrayrow_retain`, `ux_path_loop_in_test_retain`.
