# challenge172: ce7ecaf42d9bbb208052081e34f2bd9a0c49af81

slots: UNSAFE, ALLOY_UNSAFE_SLOTS=1 was passed on to the tools

Programs checked: challenge172 202 of 202, challenge172_generic 118 of 118, challenge172_loops 155 of 155, challenge172_names 121 of 121, challenge172_slots 73 of 73. 2019 records.

Programs are counted once, whatever the number of tools, modes and runs. The columns from transformed to disabled add up to generated. Only transformed is evidence about a rewrite. Disabled and a decline are not. A rewrite of storage that must be kept is a violation, also where the output did not change.

## Each strategy with its own flag

| Strategy | generated | compiled | eligible | transformed | declined | not mentioned | incomplete | violation | infrastructure failure | disabled | positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 239 | 239 | 59 | 59 | 173 | 7 | 0 | 0 | 0 | 0 | 10 of 10 |
| growth | 92 | 92 | 21 | 21 | 70 | 1 | 0 | 0 | 0 | 0 | 7 of 7 |
| slots (UNSAFE) | 165 | 165 | 25 | 25 | 139 | 1 | 0 | 0 | 0 | 0 | 7 of 7 |
| typed | 96 | 96 | 18 | 18 | 77 | 1 | 0 | 0 | 0 | 0 | 6 of 6 |
| regions | 77 | 77 | 23 | 23 | 52 | 2 | 0 | 0 | 0 | 0 | 7 of 7 |

## Would the comparison notice a wrong reuse?

| Directory | programs that must retain | with a wrong reuse that was noticed | with a fault that was not noticed | safe programs with the same edit | of these, changed | safe programs given old contents | of these, noticed |
|---|--:|--:|--:|--:|--:|--:|--:|
| challenge172 | 97 | 97 | 0 | 0 | 0 | 0 | 0 |
| challenge172_generic | 86 | 86 | 0 | 32 | 0 | 0 | 0 |
| challenge172_loops | 102 | 102 | 0 | 53 | 0 | 16 | 16 |
| challenge172_names | 44 | 44 | 0 | 67 | 0 | 69 | 68 |
| challenge172_slots | 53 | 53 | 0 | 20 | 0 | 0 | 0 |

## Results that are not a pass

14:

- slots: UNSAFE, ALLOY_UNSAFE_SLOTS=1 was passed on to the tools
- NO_EVIDENCE: challenge172_loops/lx_r_conditional_retain, golife reuse -regions: the report does not mention the site
- NO_EVIDENCE: challenge172_loops/lx_r_conditional_retain, alloy build -optimise -regions: the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_two_value_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_pkg_name_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_recv_field_shadow, golife reuse : the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_two_value_shadow, alloy build -optimise : the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_pkg_name_shadow, alloy build -optimise : the report does not mention the site
- NO_EVIDENCE: challenge172_names/nx_recv_field_shadow, alloy build -optimise : the report does not mention the site
- DISCREPANT: challenge172/calls_carried_retain, golife run -shadow=native -plan=reclaim: want no_violation, the run says violation: a declined site has no release, so nothing can be used after it; this is a safe decline, not evidence of a safe rewrite
- NO_EVIDENCE: challenge172/calls_carried_retain, golife run -shadow=native -plan=reclaim -plan-mutate=force: the run without the seeded fault reports the same uses, so the report does not show that the fault was caught
- NO_EVIDENCE: challenge172/calls_carried_masked_retain, golife run -shadow=native -plan=reclaim -plan-mutate=force: the run without the seeded fault reports the same uses, so the report does not show that the fault was caught
- DISCREPANT: challenge172/slots_generations_safe, golife run -shadow=native -plan=slots: want no_violation, the run says violation: no reader outlives a replacement
- NO EVIDENCE, accepted: the tool does not mention the site of challenge172/cf_release_branch, challenge172/cf_release_single, challenge172_loops/lx_b_samelineboth_safe, challenge172_loops/lx_b_samelinesecond_retain, challenge172_loops/lx_g_pairsecond_retain, challenge172_loops/lx_r_sameline_retain, challenge172_loops/lx_t_samelineright_retain, challenge172_slots/sx_arrayrow_retain
