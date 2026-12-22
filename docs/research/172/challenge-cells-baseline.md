# Destination and test-file programs on the baseline

`testdata/challenge172_cells` has 226 programs: 127 whose storage must be kept and 99 that may reuse it. On `8c13d33`, **19 of the 127 print something else after the rewrite**, with no `-trust` flag and no `-slots`. `golife reuse` and `alloy build` or `alloy test -optimise` agree on all 19. All 42 safe programs that are rewritten keep their output.

## Outcome by strategy

| Strategy | keep: total | keep: declined | keep: rewritten, output changes | keep: with power | safe: total | safe: rewritten |
|---|--:|--:|--:|--:|--:|--:|
| bytes | 40 | 32 | **8** | 18 | 32 | 16 |
| growth | 22 | 21 | **1** | 2 | 17 | 2 |
| typed | 37 | 30 | **7** | 16 | 30 | 15 |
| regions | 28 | 25 | **3** | 10 | 20 | 9 |
| total | 127 | 108 | **19** | 46 | 99 | 42 |

A program has power when its safe twin is rewritten, or when it is rewritten itself. For the other 81 a decline proves little: the baseline declines the safe twin too, or there is no twin. They matter if a fix accepts more than the baseline does. Every program that must keep its storage and is rewritten changes its output; none is rewritten harmlessly.

## Programs whose output changes

| Cause | Programs |
|---|---|
| The new record is stored through a pointer that is either the record itself or a package-level record | `cx_typed_selfphi_retain`, `cx_typed_selfhelper_retain`, `cx_typed_elemlink_retain` |
| A callee puts the buffer in a local and returns the address of that local through a chosen pointer; the caller loads the buffer from it and keeps it | `cx_bytes_retload_retain`, `cx_bytes_pickglobal_retain`, `cx_bytes_picktwo_retain`, `cx_bytes_picktuple_retain`, `cx_bytes_pickinner_retain`, `cx_typed_retload_retain`, `cx_typed_pickgen_retain`, `cx_region_retload_retain`, `cx_region_pickgen_retain` |
| A test file declares a method closer than the promoted one | `cx_tf_method_retain`, `cx_tf_middepth_retain`; across packages `cx_tf_xpkg_retain` (growth), `cx_tf_xpkgdepth_retain` (typed) |
| A test file redeclares `copy`, `append` or `string` | `cx_tf_copy_retain`, `cx_tf_append_retain`, `cx_tf_string_retain` |

The second row was not in the brief for these programs. It needs no test file and no pointer into long-lived memory:

```go
func pick(v []byte, i int) *[]byte {
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d // "return &tmp" is declined
}
// in the loop: if i == 0 { kept = *pick(b, i) }
```

When the caller keeps the returned pointer itself, or when the load is in a callee, the baseline declines (`cx_bytes_retptr_retain`, `cx_bytes_pickstore_retain`).

The two cross-package cases fail with `alloy test -optimise -growth ./...` (or `-typed`). With only `./base` or `./mid` named, alloy does not rewrite the package that holds the loop, so the test passes.

## Limits

- Growth has almost no power for the pointer cause. The baseline declines any callee that assigns the buffer; only `cx_growth_viewsum_safe` is rewritten.
- 57 safe programs are declined. That is lost opportunity, not a defect. The main reasons are `alias_stored` (22), `callee_retains` (18) and the growth callee check (14).
- Each program was built and run once per tool, with the flags of its own strategy only, all programs of a strategy in one call (`./...` for a module). No run used all flags together.
- `if_reused` comes from reuse applied by hand. The typed and region rewrites clear or place storage differently, so a wrong output need not equal it. The check is that the output differs from `expected`.

## Order of work

| Commit | Content |
|---|---|
| `bf23523` | first 116 programs, before any tool was run on them |
| `129810c` | 78 more (`batch2`) and three test-file programs changed from a record to a slice, before any run on them |
| `f94626a` | 32 more (`batch3`), before any run on them |

The first batch had power only for the test-file cause. Before the second and third batch I ran the baseline on small throwaway programs that use only locals, to see which shapes it rewrites. `batch3` was written after `cx_bytes_retload_retain` and `cx_typed_retload_retain` were seen to change output, so its `pick` programs are variations of a known failure. No expected output or classification was changed after a run. The one correction after a run is the `go test` pattern of the three cross-package cases, now `./...`.

## Commands

```sh
cd testdata/challenge172_cells
golife reuse -format json -out $OUT [flags] ./<id> ...   # then go build -overlay $OUT/overlay.json, and run
alloy build -optimise [flags] -- -o $BIN/ ./<id> ...
cd <module> && golife reuse -out $OUT [flags] ./... && go test -count=1 -overlay $OUT/overlay.json <test>
cd <module> && alloy test -optimise [flags] -- -count=1 <test>
```
