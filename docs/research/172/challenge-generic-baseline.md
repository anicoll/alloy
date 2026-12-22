# Issue #172: generic instances and slot reachability on the baseline

**On `8c13d33`, 25 of the 86 programs whose storage must be kept print something else after the rewrite.** Twelve are byte buffers, five are region pairs and eight are slots. Every one passes the tool's compile check, and the changed program exits 0. No growth or typed program changed.

The rewriter also panics on one safe program under `-typed` (below). These are small programs written to find faults, so the counts say nothing about how often real code is affected.

## What was run

| Item | Value |
|---|---|
| Revision checked | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`; both tools built from a clean checkout |
| Toolchain | go1.27.5 linux/amd64, no build tags, `GOFLAGS` empty |
| Programs | `testdata/challenge172_generic`, 118 programs |
| Stock output | 6 runs each, 2 at each of `GOMAXPROCS` 1, 2 and 4, all identical |
| `golife` | `golife reuse <flags> -out DIR <patterns>`, then the program built with the overlay |
| `alloy` | `alloy build -optimise <flags>`, or `alloy test -optimise` for the two test programs |

Each program was run alone with the flag of its own strategy, once per tool. The two tools agreed on every program that both can run. `alloy build` has nothing to run for `gx_bytes_libonly_retain`, where only the library is named.

Every `must_retain` case also has `if_reused`: the output when the storage is reused by hand. It differs from the stock output in all 86, so each program can show the fault. Twenty of the 25 changed programs print exactly that text. The five region programs print a third text, because the tool shares one slab between the two buffers.

## Outcomes, by strategy

| Strategy | programs | must retain | may reuse | rewritten, same output | rewritten, **output changed** | declined | tool failed | control rewritten |
|---|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 33 | 26 | 7 | 4 | **12** | 17 | 0 | 1 of 1 |
| growth | 14 | 9 | 5 | 2 | 0 | 12 | 0 | 1 of 1 |
| typed | 13 | 8 | 5 | 2 | 0 | 10 | 1 | 1 of 1 |
| regions | 11 | 7 | 4 | 2 | **5** | 4 | 0 | 1 of 1 |
| slots | 47 | 36 | 11 | 5 | **8** | 34 | 0 | 1 of 1 |
| total | 118 | 86 | 32 | 15 | **25** | 77 | 1 | 5 of 5 |

A decline is safe and is not evidence about a rewrite. At least one generic program with only safe instances is rewritten correctly in each strategy: `gx_bytes_strings_safe`, `gx_growth_tag_safe`, `gx_typed_tag_safe`, `gx_region_strings_safe` and, for slots, `gx_slots_view_safe`.

## Programs whose output changes

Causes are described from outside, by what the programs have in common.

**A method of a generic type whose keeping instance is not called directly (15).** Another instance, which copies, is called directly in the same program.

| How the keeping instance is reached | Programs |
|---|---|
| interface value | `gx_bytes_iface_retain`, `gx_bytes_appendany_retain`, `gx_bytes_alias_retain`, `gx_bytes_list_retain`, `gx_region_second_retain`, `gx_region_first_retain`, `gx_region_init_retain` |
| promoted from an embedded field, then an interface | `gx_bytes_embedded_retain` |
| method value | `gx_bytes_methodvalue_retain`, `gx_region_alias_retain` |
| method expression | `gx_bytes_methodexpr_retain` |
| reflection | `gx_bytes_reflect_retain`, `gx_region_reflect_retain` |
| interface value in another package, named or not named on the command line | `gx_bytes_otherpkg_retain`, `gx_bytes_unnamedpkg_retain` |

**The keeping code is outside what was analysed (3).** These need no indirect call.

- `gx_bytes_testonly_retain`: only a `_test.go` file uses the `[]byte` instance. `alloy test -optimise` changes what the test sees.
- `gx_slots_testonly_retain`: the same for a test that reads an old slot value. Nothing in it is generic apart from the interface call.
- `gx_bytes_libonly_retain`: a library is rewritten alone and then built into a program that uses its exported generic type with `[]byte`.

**An old slot value read only through an interface (2).** `gx_slots_tableiface_retain` and `gx_slots_tablegeneric_retain`. The slots are a package array, so the reader's receiver does not lead to them. When the receiver does lead to the slots, the site is declined.

**A package array of slots that starts with storage owned elsewhere (3).** `gx_slots_pkgvar_retain` (initialised by a call), `gx_slots_tableinit_retain` (initialised by a literal holding a package slice) and `gx_slots_tableload_retain` (assigned from a field of a method result). The same assignments to a struct field are declined.

**One buffer in several slots (1).** `gx_slots_broadcast_retain`: a loop stores one buffer in every slot, and a later `Put` on slot 0 changes slot 1.

**A slot exchanged through its address (1).** `gx_slots_swap_retain`: a generic `swap(&c.slots[0], &spare)` puts the caller's slice in the slot, and `Put` then writes into it.

## Shapes that hold on the baseline

- Generic functions (not methods) used as function values, map entries, arguments, deferred calls, in `init`, in goroutines, in closures or by mutual recursion: the keeping instance is taken into account and the site is declined.
- Growth declines every conversion `T(buf)`, also when every instance copies.
- Typed reuse declines each generic keeper here. No typed program separates "seen and declined" from "declined for another reason", so this is weak evidence.
- Slot arrays in a struct field that are assigned from a function result, conversion, literal, channel, map element or type assertion are declined, also when the values are fresh.

## Tool failure

`golife reuse -typed` and `alloy build -optimise -typed` panic on `gx_typed_genericrec_safe`, a loop with `make([]entry[K], n)` where `K` is a type parameter: `go/types/gcsizes.go:54: assertion failed`, called from `typedSites`. It is loud, so no wrong program is built, but any package loaded with such a loop fails under `-typed`. The other typed programs were checked together only with this one left out.

## Programs loaded together

All programs of a strategy were also named on one command line. The results for bytes, growth, typed and regions are the same as alone.

For slots they are not: with 46 programs together nothing is rewritten, not even the control, and all seven changed programs in that set print the stock output. One reduced pair shows it: `gx_slots_plain_safe` is rewritten alone and declined as `container_reaches_reflect_or_unsafe` next to `gx_slots_ifaceget_retain`, also with different type and field names. A check of a fix must therefore run each slots program alone, or it hides both lost rewrites and wrong ones.

## Order of work and corrections

| Commit | Content |
|---|---|
| `e008162` | first 100 programs and expectations, before any Alloy tool ran on them |
| `d75a868` | 14 slot programs, tag `second_batch`, before the tools ran on them |
| `376e2bb` | 4 growth and typed programs, tag `third_batch`, before the tools ran on them |

The second and third batches were written after seeing results of the earlier ones, to reach shapes that were declined for an unrelated reason. No expected output was changed after a run. Corrections:

- `gx_slots_testonly_retain` gained a non-test function that calls `Put`. Without one the tool lists no site, so the program tested nothing.
- Slot containers got a separate name per program. This was meant to stop programs loaded together from affecting each other. It did not, and the names stay.
- In five region programs only one buffer of the pair is kept. `site` now names that one, and the other is `may_reuse` under `also`.

## Limits

Unsafe code, cgo and concurrent slot access are not covered. The results above come from a script outside the repository. The harness in `internal/audit/challenge172` reads this directory since then and gives the same 25 changed programs and the same tool failure, for each strategy alone and with `-growth -slots -typed -regions` together (one run each). The findings are on record as B172-1, B172-7 and B172-9 to B172-14.
