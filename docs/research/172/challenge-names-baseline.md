# Issue #172: names, positions, outside callers and self-stored records on main

**13 of 121 programs behave differently after the rewrite at `8c13d33`, and the tools report success.** Twelve print something else and one panics. Three byte programs and one region program show old bytes because the new buffer shadows its own copy source. Nine typed programs lose a record that a callee stored through the record itself. Three more typed programs stop building, which is loud. Growth showed no change.

This is bounded evidence from small programs, one execution each. A program that is declined says nothing about the rewrite.

On record: [B172-15](discrepancies/B172-15/README.md) (shadowed copy source), [B172-16](discrepancies/B172-16/README.md) (record stored through itself), [B172-17](discrepancies/B172-17/README.md) (failed builds) and [B172-18](discrepancies/B172-18/README.md) (not reported). The harness found the same 13 and 3 programs through `golife reuse`.

## What was run

| Item | Value |
|---|---|
| Revision checked | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, clean checkout |
| Toolchain | go1.27.5 linux/amd64, cgo enabled, `GOFLAGS` empty |
| Programs and expectations | `testdata/challenge172_names`: 119 in `d6184d7`, before any tool was run; 2 in `57352c8`, written after the first run and committed before they were run (key `added`) |
| Tools | `golife reuse` with the flags of the case, again with `-stack-filter=false`, and `alloy build` or `alloy test` with `-optimise` |

```sh
cd testdata/challenge172_names          # or the case's module directory
golife reuse -format=json -out $O [-tags=T] <flags> <patterns>
go build -overlay $O/overlay.json -o $B [-tags=T] <run> && $B
go test -count=1 -v -overlay $O/overlay.json <test>        # cases with a test key
alloy build -optimise [-tags=T] <flags> -o $B <run> && $B
```

Output, exit status and the first panic line are compared with stock Go. `expectations.json` explains every key. Each program was also run with a wrong rewrite made by hand, and its output then differs from stock (`if_reused`, `if_not_cleared`). The tool's own wrong output can differ from that record: typed reuse also clears the record at the end of each iteration, so a kept record reads as zero instead of as the last one.

## Outcomes by strategy

One row per strategy, counted in programs, for `golife reuse` with the default stack filter.

| Strategy | programs | transformed, same as stock | output changed | build fails | declined | not reported |
|---|--:|--:|--:|--:|--:|--:|
| bytes | 55 | 20 | **3** | 0 | 29 | 3 |
| growth | 21 | 4 | 0 | 0 | 17 | 0 |
| typed | 27 | 6 | **9** | 3 | 9 | 0 |
| regions | 18 | 12 | **1** | 0 | 5 | 0 |
| total | 121 | 42 | **13** | 3 | 60 | 3 |

A program counts as transformed when at least one of its sites is. In four `must_retain` programs (`nx_line_two_packages`, `nx_basename_no_line`, `nx_r_line_two_loops`, `nx_r_holder_child`) only a site that may be reused was rewritten, and the site to keep was declined. With `-stack-filter=false` two more byte programs are transformed and unchanged (`nx_short_read`, `nx_const_shadowed_by_var`), and `nx_r_copy_self_shadow` prints another wrong output. The three not reported are the two-value declarations.

Of the 44 programs whose storage must be kept, 9 changed, 31 were declined and 4 are the ones just named.

`alloy` on the package to run gave 12 changed and 3 failed builds: the same programs, except `nx_t_lib_owner_param`. It analyses only the packages it is given, so in 21 programs it did not look at the imported library. Given the library too (`alloy build -optimise -typed -o $O/ ./nx_t_lib_owner_param/...`) it changes that program as well.

## Programs whose output changes

### The new buffer shadows its own copy source

`buf := make([]byte, len(buf)); copy(buf, buf)`. The length is taken from the outer name and the copy reads the new one. The tool reports "zeroing elided (fully overwritten by the next copy)".

| Program | Strategy | Stock output | Output after the rewrite | alloy |
|---|---|---|---|---|
| `nx_copy_self_shadow` | bytes | `...... / ...... / ...... / outer!` | `...... / aaaaaa / bbbbbb / outer!` | same as golife |
| `nx_copy_param_shadow` | bytes | `7` | `40` | same as golife |
| `nx_dot_import_shadow` | bytes | `...... / ...... / ...... / shared` | `...... / aaaaaa / bbbbbb / shared` | same as golife |
| `nx_r_copy_self_shadow` | regions | `.... ..... / .... ..... / .... ..... / outer` | `.... ..... / .... ppppp / .... qqqqq / outer` | same as golife |

Copy sources that differ from the length for another reason were handled: a call with a different result each time, a source cut between the two statements, an offset, a condition, a loop, and a package-level `copy` of another meaning (`nx_copy_shadow_pkg`, `nx_r_copy_shadow_pkg`).

### A callee stores the record through the record

The record reaches an object that outlives the loop only through one of its own fields.

| Program | Strategy | Stock output | Output after the rewrite | alloy |
|---|---|---|---|---|
| `nx_t_owner_first` | typed | `1 3` | `0 0` | same as golife |
| `nx_t_owner_through_self` | typed | `1` | `0` | same as golife |
| `nx_t_owner_deep` | typed | `1` | `0` | same as golife |
| `nx_t_shared_slice` | typed | `0 / 1 / 2` | `0 / 0 / 0` | same as golife |
| `nx_t_ring_insert` | typed | `0 / 1 / 2` | `0` then `panic: runtime error: invalid memory address or nil pointer dereference` | same as golife |
| `nx_t_pointer_to_slot` | typed | `1` | `0` | same as golife |
| `nx_t_elements_head` | typed | `0 / 1 / 2` | `0` | same as golife |
| `nx_t_line_two_funcs` | typed | `12 / 0 / 1 / 2` | `12 / 0 / 0 / 0` | same as golife |
| `nx_t_lib_owner_param` | typed | `1` | `0` | site not analysed (see above) |

`nx_t_line_two_funcs` was meant for the shared position, but that is not its cause. With the `//line` comments removed it still prints zeros. With `append(out, r)` in place of `append(out, r.self)` it is declined, with and without them. So a load through a field that a callee set to the record is not seen as the record.

`nx_t_lib_owner_param` changes for the same reason as `nx_t_owner_first`. Whether its caller was analysed makes no difference.

The safe twins that are transformed keep their output: own field, child with a parent link, an owner made in the iteration, a list of one, and linked elements. Storage through an interface field, a closure, a map or an append to the record's own slice is declined.

## Programs that no longer build

`new` accepts a value since Go 1.26. The typed rewrite takes the argument for a type: `nx_t_new_value`, `nx_t_new_proto_value` (`proto (local variable) is not a type`) and `nx_t_new_literal_value` (`formatting rewritten source: 15:18: expected ';', found '{'`). Both tools exit 1. If only the spelling were repaired, the reset would still be wrong, because the record starts as a copy of the value and not at zero.

## Reported causes that did not show here

- **Shared source position.** No program changed because of it. Byte and region sites are declined as "one of 2 plans for this allocation" when one of the two keeps its buffer, and growth is declined as "ambiguous", also in the safe `nx_g_line_safe`. All directives here give both loops the same file, line and column, except `nx_line_generated`, which has no column.
- **Callers outside the analysed set.** Every library that calls an interface method, a function value or a hook is declined, whoever the caller is, so nothing was tested there beyond the decline. A caller that matters in another way is not covered.

## Limits

- The programs of the byte `names` group that shadow a builtin with a local function are declined, because calling a function value declines the loop. They say nothing about the inserted code.
- Growth programs that look past the length are all declined.
- No race detector run, no measurement of memory, no `-trust-*` flags, no combinations of strategies.
- After `d6184d7` and before `57352c8`, a process listing on the shared machine showed the author two fixture names of another session (a typed record with a same-type field and one with a blank field). No program was added or changed because of it; the two in `57352c8` follow from `nx_t_new_value`.
