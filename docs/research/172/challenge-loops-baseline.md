# Issue #172: second challenge set, reuse in loops, at the baseline

**No program changed its output, panic or exit status.** `golife reuse` and `alloy build -optimise` from `8c13d337a` were run on all 155 programs of `testdata/challenge172_loops`. No `must_retain` site was transformed. This is bounded evidence from small programs, and only the transformed ones say anything about a rewrite.

The programs and expectations were committed in `2c4042c`, before either tool was run on any of them. Slots are not covered here.

## Outcome per strategy

The named site of each program, run alone with the flag of its strategy. go1.27.5 linux/amd64, default `-max-retain`, no `-trust-*` flag.

| Strategy | Programs | must_retain: declined | must_retain: not reported | may_reuse: transformed | may_reuse: declined | may_reuse: not reported | positive controls transformed, as predicted before the run |
|---|--:|--:|--:|--:|--:|--:|--:|
| bytes | 54 | 35 | 1 | 14 | 3 | 1 | 3 of 3 |
| growth | 33 | 21 | 1 | 8 | 3 | 0 | 3 of 3 |
| typed | 36 | 23 | 1 | 6 | 6 | 0 | 2 of 4 |
| regions | 32 | 18 | 2 | 5 | 7 | 0 | 3 of 3 |
| total | 155 | 97 | 5 | 33 | 19 | 1 | 11 of 13 |

In a regions program, "transformed" means that the named site was rewritten; `lx_r_empty_safe` got individual reuse and not a slab. The shared slab was generated in `lx_r_encode_safe`, `lx_r_threesizes_safe`, `lx_r_calleetransform_safe`, `lx_r_growing_safe` (for its second and third buffers) and `lx_r_outerlive_safe`.

Both tools proposed the same number of sites for every program. The optimised binary was compared with stock at `GOMAXPROCS` 1 and 4. All programs were also rewritten together, once per strategy and once with `-growth -typed -regions`, with no change.

## How strong the expectations are

- All 102 `must_retain` programs were measured. A scripted rewrite hoisted the storage out of the loop, kept its capacity and reset it to zero in each round. Every program then printed something else, recorded as `if_reused`. In a regions program all members went into one slab.
- The same rewrite left all 53 `may_reuse` programs unchanged, which supports those labels.
- The rewrite without the reset to zero changes 16 `may_reuse` programs (`if_not_zeroed`). Ten of them were transformed by the tools, so those ten also test zeroing.
- Seven retain programs did not notice reuse in their first version, because their buffers grew from round to round and so were replaced. Their sizes were changed before the first commit. `lx_b_errorvalue_retain` formatted its error too early and was changed at the same time.

## Declines that deserve attention

These are safe today. The reason given does not name the hazard, or no reason is given, so a more precise analysis could remove the protection.

| Programs | What the tool says | The real hazard or fact |
|---|---|---|
| `lx_b_samelinesecond_retain`, `lx_b_samelineboth_safe`, `lx_g_pairsecond_retain`, `lx_t_samelineright_retain`, `lx_r_sameline_retain` | nothing, the site is not listed | two allocations in one statement; the second one is kept in the four retain programs |
| `lx_r_conditional_retain` | nothing for the inner site | a `make` in a nested block of the loop body is not listed; the buffer is kept |
| `lx_t_names_safe`, `lx_t_strings_safe`, `lx_t_emptyslice_safe`, `lx_t_compare_safe` | `plan strategy is buffer_reuse` | `make([]T, n)` where strings are the only pointers in `T`. A string holds a pointer, so section 15 of LIMITATIONS.md reads as if these were supported. Adding a pointer field makes the same shape eligible |
| `lx_g_mapvalue_retain` | `reslice up to a bound can expose reused capacity` | the view is stored in a map |
| `lx_g_nilcallee_retain`, `lx_g_capcallee_retain` | `callee may retain the buffer` | the callees keep nothing; they observe nil-ness and capacity |
| `lx_g_comparelast_retain`, `lx_g_detachedalias_retain`, `lx_g_structvalue_retain`, `lx_g_box_retain` | `assigned to another variable` | order of reads, aliasing after growth, a struct copy, boxing |
| `lx_b_arrayptrkey_retain`, `lx_b_namedconversion_retain`, `lx_b_selectdefault_retain`, `lx_b_mapvalue_retain` | `unmodelled_use` | the instruction is unknown to the analysis; modelling it needs the retention rule too |
| `lx_b_genericsecond_retain`, `lx_b_labelledcontinue_retain`, `lx_t_bestelement_retain` | `back_edge_alias` | correct, and the only guard for a value kept in a local variable |

Safe programs that lose reuse include: a function value called in the loop (`lx_b_callbackreentry_safe`, `lx_b_lengthonce_safe`), an unknown standard-library callee (`lx_b_clone_safe`, `lx_t_valuecopy_safe`), a helper that appends and returns (`lx_g_helpergrow_safe`), a return or break that ends the loop (`lx_g_earlyreturn_safe`, `lx_r_foundbreak_safe`), recursion (`lx_r_reentry_safe`), and a constant-size member the compiler keeps on the stack.

## Correction after the run

`lx_t_names_safe` and `lx_t_strings_safe` were predicted to be positive controls for `-typed`. The prediction was wrong about the tool, not about Go, so both are now ordinary safe cases. `lx_t_embeddedpointer_safe`, written before the run as an ordinary safe case and transformed in it, replaces them. Its choice is therefore not blind. No program, site, semantic or expected output changed.

## Replay

```sh
cd testdata/challenge172_loops
golife reuse -growth -typed -regions -out /tmp/lx ./...
mkdir -p /tmp/lxbin && go build -overlay /tmp/lx/overlay.json -o /tmp/lxbin/ ./...
alloy build -optimise -typed -o /tmp/one ./lx_t_innerslice_safe && /tmp/one
```

Compare with `expected` in `expectations.json`. The `site` there is the `make`, `new` or `&` token; the tools report the opening parenthesis or the start of the statement. The harness in `internal/audit/challenge172` checks this directory too, see [baseline-results.md](baseline-results.md).
