# Slot-reuse challenge programs: results on main (#172)

Programs: `testdata/challenge172_slots`, written from Go semantics and committed in `c5e551e` before golife or alloy was run on any of them. Tools: `golife` and `alloy` built from main `8c13d337a`, go1.27.5 linux/amd64. No program or expectation was changed after the run.

Each program was rewritten and built twice: `golife reuse -slots -out DIR` followed by `go build -overlay`, and `alloy build -optimise -slots`. The two rewritten programs printed the same in every case. The golife build ran three times (GOMAXPROCS default, 1, 4), with the same output each time. `sx_testfile_retain` was also run with `alloy test -optimise -slots`.

## Counts

| Semantic | Programs | Transformed | Declined or not reported | Behaviour changed |
|---|---|---|---|---|
| must_retain | 53 | 7 | 46 | 7 |
| may_reuse | 20 | 12 | 8 | 0 |

Positive controls transformed: 3 of 3 (`sx_basic_safe`, `sx_global_safe`, `sx_constindex_safe`).

## Behaviour changes on main

The grouping is by what the programs have in common, seen from outside. The analyser source was not read. Smaller programs drew the lines a little differently later: the reports are [B172-2](discrepancies/B172-2/README.md) (`sx_embeddedrange`, `sx_chanstruct`), [B172-5](discrepancies/B172-5/README.md) (`sx_appendgrow`, `sx_copybuiltin`), [B172-6](discrepancies/B172-6/README.md) (dynamic targets) and [B172-7](discrepancies/B172-7/README.md) (test file).

### Containers copied by value through a route the analysis does not count as a copy

| Program | Route | Stock | Rewritten |
|---|---|---|---|
| `sx_appendgrow_retain` | `append` past capacity moves the structs that hold the slots | `"before after!\n"` | `"after! after!\n"` |
| `sx_copybuiltin_retain` | builtin `copy` over `[]struct` | `"bus ...\ncar ...\n"` | `"... ...\n... ...\n"` |
| `sx_embeddedrange_retain` | range value of a struct that embeds the container | `"0 k0 --\n1 k1 --\n"` | `"0 -- --\n1 -- --\n"` |
| `sx_chanstruct_retain` | the struct is sent on a channel by value | `"f0 f1 f2 \n"` | `"f2 f2 f2 \n"` |

### Old value held in a local across a call that puts through a dynamic target

| Program | Route | Stock | Rewritten |
|---|---|---|---|
| `sx_methodvalue_retain` | put called through a method value passed to a helper | `"knight rook\n"` | `"rookop rook\n"` |
| `sx_ifacedispatch_retain` | put inside one of two implementations of an interface method | `"ada bob cyd \nada bob cyd \nXYZ XYZ XYZ \n6\n"` | `"ada bob cyd \nXYZ XYZ XYZ \nXYZ XYZ XYZ \n6\n"` |

### Reader that exists only in a test file

`sx_testfile_retain`: the program prints the same before and after, but its own test passes with stock Go and fails under `alloy test -optimise -slots` with `first value became "two"`. The test file holds a slot value over a second put. `alloy build` of the same package is correct, so this case is about the test command only.

## How strong the declines are

A decline is safe but does not always show that the hazard was understood. These must_retain programs were declined only for a reason that is not the hazard, so a change to that rule could expose them:

- `concurrent_access_possible` in programs with no goroutine: `sx_hook_retain`, `sx_sortslice_retain`, `sx_once_retain`, `sx_iterresume_retain`.
- no slot decision reported at all: `sx_arrayrow_retain` (array of arrays).

May_reuse programs that main declines are lost eligibility, not errors.

## All programs

| Program | Semantic | Decision on main | Reported reason | Output |
|---|---|---|---|---|
| `sx_callerframes_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_recursion_retain` | must_retain | declined | surviving_reader | same |
| `sx_deferarg_retain` | must_retain | declined | reader_retains | same |
| `sx_deferput_retain` | must_retain | declined | reader_retains | same |
| `sx_methodvalue_retain` | must_retain | transformed |  | **changed** |
| `sx_hook_retain` | must_retain | declined | concurrent_access_possible | same |
| `sx_ifacedispatch_retain` | must_retain | transformed |  | **changed** |
| `sx_sortslice_retain` | must_retain | declined | concurrent_access_possible | same |
| `sx_sortbytes_retain` | must_retain | declined | concurrent_access_possible, reader_unknown_lifetime | same |
| `sx_stringer_retain` | must_retain | declined | container_reaches_reflect_or_unsafe, reader_retains, reader_retains | same |
| `sx_formatter_retain` | must_retain | declined | reader_retains, reader_retains | same |
| `sx_bytesmap_retain` | must_retain | declined | concurrent_access_possible, reader_unknown_lifetime | same |
| `sx_once_retain` | must_retain | declined | concurrent_access_possible | same |
| `sx_iterbody_retain` | must_retain | declined | concurrent_access_possible, reader_unknown_lifetime | same |
| `sx_iterresume_retain` | must_retain | declined | concurrent_access_possible | same |
| `sx_rangecopy_retain` | must_retain | declined | container_copied | same |
| `sx_rangebytes_retain` | must_retain | declined | surviving_reader | same |
| `sx_dupslot_retain` | must_retain | declined | container_holds_foreign_storage, reader_retains | same |
| `sx_rotate_retain` | must_retain | declined | container_holds_foreign_storage, reader_retains, reader_retains | same |
| `sx_doublestore_retain` | must_retain | declined | container_holds_foreign_storage, reader_retains | same |
| `sx_storedagain_retain` | must_retain | declined | container_holds_foreign_storage, stored_value_aliased | same |
| `sx_twocontainers_retain` | must_retain | declined | container_holds_foreign_storage, reader_retains | same |
| `sx_mapalias_retain` | must_retain | declined | surviving_reader | same |
| `sx_mapvalue_retain` | must_retain | declined | container_copied | same |
| `sx_appendgrow_retain` | must_retain | transformed |  | **changed** |
| `sx_copybuiltin_retain` | must_retain | transformed |  | **changed** |
| `sx_embeddedrange_retain` | must_retain | transformed |  | **changed** |
| `sx_generic_retain` | must_retain | declined | reader_returns_alias | same |
| `sx_arrayrow_retain` | must_retain | unchanged |  | same |
| `sx_ptrptr_retain` | must_retain | declined | reader_returns_alias | same |
| `sx_subcap_retain` | must_retain | declined | reader_returns_alias | same |
| `sx_appendinto_retain` | must_retain | declined | reader_retains | same |
| `sx_trimspace_retain` | must_retain | declined | reader_retains, reader_unknown_lifetime | same |
| `sx_split_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_reader_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_elemptrfield_retain` | must_retain | declined | reader_retains | same |
| `sx_arrayptr_retain` | must_retain | declined | reader_retains, reader_unknown_lifetime | same |
| `sx_identity_retain` | must_retain | declined | reader_retains, surviving_reader | same |
| `sx_buffered_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_handoff_retain` | must_retain | declined | reader_retains | same |
| `sx_chanstruct_retain` | must_retain | transformed |  | **changed** |
| `sx_recovered_retain` | must_retain | declined | reader_retains | same |
| `sx_panicval_retain` | must_retain | declined | reader_retains | same |
| `sx_putresult_retain` | must_retain | declined | container_holds_foreign_storage, stored_value_aliased | same |
| `sx_srcself_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_zeroview_retain` | must_retain | declined | capacity_observable, surviving_reader | same |
| `sx_loopprev_retain` | must_retain | declined | reader_unknown_lifetime | same |
| `sx_closurehold_retain` | must_retain | declined | reader_retains, reader_retains | same |
| `sx_writer_retain` | must_retain | declined | container_reaches_reflect_or_unsafe, reader_unknown_lifetime | same |
| `sx_variadic_retain` | must_retain | declined | container_escapes | same |
| `sx_structlit_retain` | must_retain | declined | reader_retains, reader_retains | same |
| `sx_pkgpeek_retain` | must_retain | declined | reader_returns_alias | same |
| `sx_testfile_retain` | must_retain | transformed |  | **changed** |
| `sx_basic_safe` | may_reuse | transformed |  | same |
| `sx_global_safe` | may_reuse | transformed |  | same |
| `sx_constindex_safe` | may_reuse | transformed |  | same |
| `sx_stringconv_safe` | may_reuse | transformed |  | same |
| `sx_copyout_safe` | may_reuse | transformed |  | same |
| `sx_clone_safe` | may_reuse | transformed |  | same |
| `sx_rangeindex_safe` | may_reuse | transformed |  | same |
| `sx_swap_safe` | may_reuse | declined | container_holds_foreign_storage, reader_retains, reader_retains | same |
| `sx_selfcopy_safe` | may_reuse | declined | reader_unknown_lifetime | same |
| `sx_selfoverlap_safe` | may_reuse | declined | reader_retains, reader_unknown_lifetime | same |
| `sx_arrayvalue_safe` | may_reuse | declined | reader_retains, reader_unknown_lifetime | same |
| `sx_appendfull_safe` | may_reuse | declined | reader_retains | same |
| `sx_emptynil_safe` | may_reuse | declined | capacity_observable | same |
| `sx_generic_safe` | may_reuse | declined | several slot stores on one line | same |
| `sx_pkgcopy_safe` | may_reuse | transformed |  | same |
| `sx_deferput_safe` | may_reuse | transformed |  | same |
| `sx_badindex_safe` | may_reuse | transformed |  | same |
| `sx_embedded_safe` | may_reuse | transformed |  | same |
| `sx_recursion_safe` | may_reuse | transformed |  | same |
| `sx_dupcopy_safe` | may_reuse | declined | reader_unknown_lifetime | same |

## Proof that the retain programs can fail

Every put was edited by hand to take the old backing array whenever `cap(old) >= len(v)`, with the capacity of the new value cut to its length. The edit changed what all 53 must_retain programs show (for `sx_testfile_retain`, its test result) and left all 20 may_reuse programs unchanged. `if_reused` in `expectations.json` holds the wrong output.
