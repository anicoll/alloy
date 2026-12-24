# challenge172: 6a37414f3582c3b4eaaeed5a4bc46ac448a475a2

slots: disabled

Programs checked: challenge172 202 of 202, challenge172_calls 45 of 45, challenge172_cells 226 of 226, challenge172_generic 118 of 118, challenge172_loops 155 of 155, challenge172_names 121 of 121, challenge172_slots 73 of 73, challenge172_unsafe 118 of 118. 4389 records.

Programs are counted once, whatever the number of tools, modes and runs. The columns from transformed to disabled add up to generated. Only transformed is evidence about a rewrite. Disabled and a decline are not. A rewrite of storage that must be kept is a violation, also where the output did not change.

## Each strategy with its own flag

| Strategy | generated | compiled | eligible | transformed | declined | not mentioned | incomplete | violation | infrastructure failure | disabled | positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 402 | 402 | 96 | 96 | 296 | 10 | 0 | 0 | 0 | 0 | 13 of 13 |
| growth | 151 | 151 | 27 | 27 | 123 | 1 | 0 | 0 | 0 | 0 | 9 of 9 |
| slots (disabled) | 165 | 165 | 0 | 0 | 157 | 1 | 0 | 0 | 0 | 7 | 0 of 7, disabled |
| typed | 190 | 190 | 36 | 36 | 153 | 1 | 0 | 0 | 0 | 0 | 8 of 8 |
| regions | 150 | 150 | 39 | 39 | 109 | 2 | 0 | 0 | 0 | 0 | 10 of 10 |

## Would the comparison notice a wrong reuse?

| Directory | programs that must retain | with a wrong reuse that was noticed | with a fault that was not noticed | safe programs with the same edit | of these, changed | safe programs given old contents | of these, noticed |
|---|--:|--:|--:|--:|--:|--:|--:|
| challenge172 | 97 | 97 | 0 | 0 | 0 | 0 | 0 |
| challenge172_calls | 18 | 18 | 0 | 27 | 0 | 0 | 0 |
| challenge172_cells | 127 | 127 | 0 | 99 | 0 | 78 | 78 |
| challenge172_generic | 86 | 86 | 0 | 32 | 0 | 0 | 0 |
| challenge172_loops | 102 | 102 | 0 | 53 | 0 | 16 | 16 |
| challenge172_names | 44 | 44 | 0 | 67 | 0 | 69 | 68 |
| challenge172_slots | 53 | 53 | 0 | 20 | 0 | 0 | 0 |
| challenge172_unsafe | 68 | 68 | 0 | 50 | 0 | 31 | 31 |

## Coverage by bytes

What the stock programs allocate in one run, from a heap profile of every allocation. All of it is counted. Unmatched is allocated in the standard library or without a frame of the program. The programs are small and written to test decisions, so the shares say nothing about real programs.

| Strategy | outcome | programs | profiled | bytes | at the site | on a line with several allocations | elsewhere in the program | unmatched |
|---|---|--:|--:|--:|--:|--:|--:|--:|
| bytes | transformed | 96 | 96 | 13316704 | 12599872 (94.6%) | 400 (0.0%) | 5680 (0.0%) | 710752 (5.3%) |
| bytes | declined | 296 | 296 | 6523632 | 4233528 (64.9%) | 416 (0.0%) | 41320 (0.6%) | 2248368 (34.5%) |
| bytes | not mentioned | 10 | 10 | 74648 | 240 (0.3%) | 16 (0.0%) | 1648 (2.2%) | 72744 (97.4%) |
| bytes | all | 402 | 402 | 19914984 | 16833640 (84.5%) | 832 (0.0%) | 48648 (0.2%) | 3031864 (15.2%) |
| growth | transformed | 27 | 26 | 14455096 | 11110072 (76.9%) | 576 (0.0%) | 2824 (0.0%) | 3341624 (23.1%) |
| growth | declined | 123 | 122 | 6471360 | 3430880 (53.0%) | 0 (0.0%) | 14048 (0.2%) | 3026432 (46.8%) |
| growth | not mentioned | 1 | 1 | 7264 | 48 (0.7%) | 0 (0.0%) | 192 (2.6%) | 7024 (96.7%) |
| growth | all | 151 | 149 | 20933720 | 14541000 (69.5%) | 576 (0.0%) | 17064 (0.1%) | 6375080 (30.5%) |
| slots | declined | 157 | 157 | 3298072 | 1050648 (31.9%) | 0 (0.0%) | 1059248 (32.1%) | 1188176 (36.0%) |
| slots | disabled | 7 | 7 | 8463216 | 4203048 (49.7%) | 0 (0.0%) | 4202784 (49.7%) | 57384 (0.7%) |
| slots | not mentioned | 1 | 1 | 7016 | 0 (0.0%) | 0 (0.0%) | 64 (0.9%) | 6952 (99.1%) |
| slots | all | 165 | 165 | 11768304 | 5253696 (44.6%) | 0 (0.0%) | 5262096 (44.7%) | 1252512 (10.6%) |
| typed | transformed | 36 | 36 | 4713496 | 4435952 (94.1%) | 384 (0.0%) | 6944 (0.1%) | 270216 (5.7%) |
| typed | declined | 153 | 152 | 5774696 | 4630848 (80.2%) | 256 (0.0%) | 17792 (0.3%) | 1125800 (19.5%) |
| typed | not mentioned | 1 | 1 | 7224 | 0 (0.0%) | 72 (1.0%) | 88 (1.2%) | 7064 (97.8%) |
| typed | all | 190 | 189 | 10495416 | 9066800 (86.4%) | 712 (0.0%) | 24824 (0.2%) | 1403080 (13.4%) |
| regions | transformed | 39 | 39 | 7084608 | 2017904 (28.5%) | 0 (0.0%) | 4786456 (67.6%) | 280248 (4.0%) |
| regions | declined | 109 | 109 | 8230152 | 1758320 (21.4%) | 32 (0.0%) | 5635968 (68.5%) | 835832 (10.2%) |
| regions | not mentioned | 2 | 2 | 14784 | 16 (0.1%) | 16 (0.1%) | 384 (2.6%) | 14368 (97.2%) |
| regions | all | 150 | 150 | 15329544 | 3776240 (24.6%) | 48 (0.0%) | 10422808 (68.0%) | 1130448 (7.4%) |

3 programs without a profile: no heap profile: exit status 1: cannot use -memprofile flag with multiple packages

## Results that are not a pass

22:

- NO_EVIDENCE (as on record, B172-8): challenge172_loops/lx_r_conditional_retain, golife reuse -regions: the report does not mention the site
- NO_EVIDENCE (as on record, B172-8): challenge172_loops/lx_r_conditional_retain, alloy build -optimise -regions: the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_two_value_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_pkg_name_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_recv_field_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_two_value_shadow, alloy build -optimise : the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_pkg_name_shadow, alloy build -optimise : the report does not mention the site
- NO_EVIDENCE (as on record, B172-18): challenge172_names/nx_recv_field_shadow, alloy build -optimise : the report does not mention the site
- NO_EVIDENCE (as on record, B172-22): challenge172_unsafe/ux_path_hidden_dirs_retain, golife reuse : the report does not mention the site
- NO_EVIDENCE (as on record, B172-22): challenge172_unsafe/ux_path_hidden_dirs_retain, alloy analyse, go build -overlay : the report does not mention the site
- NO_EVIDENCE (as on record, B172-3): challenge172/calls_carried_retain, golife run -shadow=native -plan=reclaim: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-4): challenge172/slots_generations_safe, golife run -shadow=native -plan=slots: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_b_twice_safe, golife run -shadow=native -plan=reclaim: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_b_twice_safe, golife run -shadow=native -plan=reclaim -plan-mutate=after-call-2: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_b_reentered_safe, golife run -shadow=native -plan=reclaim: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_r_twice_safe, golife run -shadow=native -plan=regions: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_r_twice_safe, golife run -shadow=native -plan=regions -plan-mutate=after-call-2: no violation is named, but the run did not see everything
- DISCREPANT (as on record, B172-26): challenge172_calls/yx_b_argsswapped_retain, golife run -shadow=native -plan=reclaim: want no_violation, the run says violation: the program never reads a buffer that it no longer holds
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_n_slicekept_retain, golife run -shadow=native -plan=reclaim: no violation is named, but the run did not see everything
- NO_EVIDENCE (as on record, B172-27): challenge172_calls/yx_n_slicekept_safe, golife run -shadow=native -plan=reclaim: no violation is named, but the run did not see everything
- slots: disabled, so no slot rewrite was checked. Positive controls without a rewrite: challenge172/slots_cap1m_safe, challenge172/slots_generations_safe, challenge172/slots_global_safe, challenge172_generic/gx_slots_plain_safe, challenge172_slots/sx_basic_safe, challenge172_slots/sx_constindex_safe, challenge172_slots/sx_global_safe
- NO EVIDENCE, accepted: the tool does not mention the site of challenge172/cf_release_branch, challenge172/cf_release_single, challenge172_calls/yx_n_partread_safe, challenge172_loops/lx_b_samelineboth_safe, challenge172_loops/lx_b_samelinesecond_retain, challenge172_loops/lx_g_pairsecond_retain, challenge172_loops/lx_r_sameline_retain, challenge172_loops/lx_t_samelineright_retain, challenge172_slots/sx_arrayrow_retain, challenge172_unsafe/ux_path_loop_in_test_retain
