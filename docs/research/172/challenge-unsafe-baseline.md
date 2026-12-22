# Issue #172: unsafe, length and path challenges on the baseline

**16 of 118 programs silently change behaviour at `8c13d33`, and 7 more no longer compile.** The 16 fail the same way with `golife reuse` and with `alloy build` or `alloy test -optimise`. All four strategies are affected. Nothing here was tried on a fix.

| Item | Value |
|---|---|
| Revision checked | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, clean checkout; tools built from it |
| Toolchain | go1.27.5 linux/amd64 |
| Programs and expectations | `testdata/challenge172_unsafe`: `00ca594` (91 programs, before any tool run) and `9c3b0d0` (27 more, before any tool run on those) |
| Expected output | stock Go, 12 runs at four `GOMAXPROCS` settings, and once more with `-d=checkptr`; all identical |
| Not covered | `-slots`, `-trust-*`, `-max-retain`, other platforms |

The second batch exists because most of the first was declined for reasons that hide the cause under test. For example, a loop with a type-parameter method call is always declined, so a test file could not matter. The first 91 cases are unchanged since `00ca594`.

## Results by strategy

A program counts as transformed when the allocation at `site` was rewritten. With `-growth -typed -regions` together, every program changed, failed or kept its output exactly as below.

| Strategy | Programs | Declined | Not reported | Transformed | same output | changed | does not compile |
|---|--:|--:|--:|--:|--:|--:|--:|
| bytes | 63 | 33 | 2 | 28 | 16 | **9** | **3** |
| growth | 15 | 11 | 0 | 4 | 3 | **1** | 0 |
| typed | 21 | 11 | 0 | 10 | 4 | **4** | **2** |
| regions | 19 | 11 | 0 | 8 | 4 | **2** | **2** |
| total | 118 | 66 | 2 | 50 | 27 | **16** | **7** |

- 68 programs are `must_retain`: 15 were rewritten and all 15 changed, 51 were declined, 2 were not reported.
- 50 are `may_reuse`, 31 of them with contents at risk: 35 were rewritten (27 same, 1 changed, 7 do not compile) and 15 declined.
- The four positive controls were transformed and correct.
- A decline is safe, but it is no evidence that the cause is handled.

## Programs whose output changes

### 1. An address computed in a callee is lost

| Program | Stock | On main |
|---|---|---|
| `ux_bytes_generic_map_retain` | `16643293` | `16643300` |
| `ux_bytes_genericstring_retain` | `aaaaa` | `ddddd` |
| `ux_bytes_genericstore_retain` | `16643097` | `16643100` |
| `ux_bytes_twostep_retain` | `16643291` | `16643300` |
| `ux_typed_containerof_retain` | `27565615` | `27565000` |
| `ux_typed_calleefield_retain` | `27565006` | `27565000` |
| `ux_typed_calleecarried_retain` | `64501` | `100465` |
| `ux_region_genericview_retain` | `-20613890` | `-20613900` |

In each, a helper computes `unsafe.Pointer(uintptr(p) + off)`, or the same with a minus, in one expression, and the result outlives the round. The helper is generic in four and ordinary in four.

These relatives were declined on main: the same arithmetic written in the loop body, every buffer whose address a helper took with `unsafe.Add` or `unsafe.SliceData`, a generic step over `[]rec`, methods that store the address, and every growth program of this kind.

### 2. The length takes another type

| Program | Length | On main |
|---|---|---|
| `ux_bytes_len_runeshift_safe` | `'a'<<s>>s` | panics with `makeslice: len out of range`; stock prints `570802` |

`'a'` has type int as a length and type rune in `alloyReuseN := 'a' << s >> s`.

Seven more programs fail loudly, with exit status 1 from both tools: `ux_bytes_len_floatshift_safe`, `ux_bytes_len_floatconst_safe`, `ux_bytes_len_iotaconst_safe`, `ux_typed_len_floatshift_safe`, `ux_typed_len_mixed_safe`, `ux_region_len_shifts_safe` and `ux_region_len_constants_safe`. Their lengths are float, complex or rune constants, or shifts of them.

### 3. A test file is not seen

| Program | Stock | On main |
|---|---|---|
| `ux_path_promoted_plain_test_retain` | test passes | `got ddd, want aaa` |
| `ux_path_promoted_dir_test_retain` | test passes | `got ddd, want aaa` |
| `ux_path_promoted_name_test_retain` | test passes | `got ddd, want aaa` |
| `ux_path_promoted_suffix_test_retain` | test passes | `got ddd, want aaa` |
| `ux_path_promoted_growth_test_retain` | test passes | `got q.r, want a.b` |
| `ux_path_promoted_region_test_retain` | test passes | `got qqq, want aaa` |
| `ux_path_promoted_typed_test_retain` | test passes | `got 0, want 2` |

The loop calls a promoted method. The test file declares a method of the same name on the outer type, so in the test build the unchanged call reaches code that keeps the buffer. The programs themselves still print the right thing.

**Unusual characters are not needed**: `promoted_plain` has only ordinary names and fails too. With the same method in an ordinary file, `keep [x].go`, the site is declined, also under a build tag.

No program changed because two names were confused. `golife` does report a file whose name has a space by its absolute path, and files with other unusual names by a relative one. Two files that `//line` directives give the same position are reported under one function name; both sites were declined.

## Cases with no power on main

- `ux_path_hidden_dirs_retain`: `./...` skips `_work`, so the site is never analysed.
- `ux_path_loop_in_test_retain`: loops in test files are not analysed.
- `ux_path_brackets_test_*`, `ux_path_testname_retain`, `ux_path_growth_test_retain`, `ux_path_typed_external_test_retain`, `ux_path_region_test_*` and `ux_path_testlike_module_retain`: declined for the dynamic call, or unknown callee, in the generic loop.

## Names that are not portable

`testdata/challenge172_unsafe/setup.sh OUTDIR` makes nine more modules, which are not in the JSON.

| Module | On main, `golife` and `alloy` |
|---|---|
| `backslash_test`, `glob_test` (test file name with `\`, or `*` and `?`) | test fails, as in 3 |
| `glob*?dir`, `back\slash dir`, `quote"dir`, `colon:7:8 dir` | test fails, as in 3 |
| `backslash_files`, `colon_files` | same output; the keeping site is declined, the other three are rewritten |
| `newline_files` | both tools stop with a load error; stock Go builds it |

## Replay

One program, with its name in place of the pattern; [baseline-results.md](baseline-results.md) has the other modes:

```sh
ALLOY_CHALLENGE_ROOTS=$PWD/testdata/challenge172_unsafe ALLOY_CHALLENGE_RUN='^ux_bytes_twostep_retain$' go test -count=1 -v ./internal/audit/challenge172
```

The modules of `setup.sh` are not in the harness: run `golife reuse -out OUT <flags> <patterns>` and `go test -count=1 -overlay OUT/overlay.json <patterns>` in them.

The tools report a `make` at its opening parenthesis, or for typed slices at the start of the statement. `site` in the JSON is the `make` token, as in `testdata/challenge172`. Match by file and line.

These runs used a separate script. The harness in `internal/audit/challenge172` reads this directory since then and gives the same 16 changed programs, the same 7 failed builds and the same 2 sites that are not reported, for each strategy alone and all together. They are on record as [B172-19](discrepancies/B172-19/README.md) (cause 1), [B172-20](discrepancies/B172-20/README.md) (cause 2), [B172-21](discrepancies/B172-21/README.md) (cause 3) and [B172-22](discrepancies/B172-22/README.md).
