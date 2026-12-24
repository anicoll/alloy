# Issue #172: independent check of the baseline

**Eighteen P0 defects were open at the baseline, `8c13d33`. #174, merged as `da876fd`, ends the ten outside `-slots` and switches `-slots` off.** [Recheck](#recheck-at-da876fd) has the result there; the rest of this page describes the baseline where it names no other revision.

Of the eighteen, eight need `-slots`, two are in byte reuse alone, which needs no flag, two need `-typed`, and six are shared by byte reuse and other strategies. 87 programs showed them. In 70, `golife reuse` and `alloy build -optimise` silently changed what the program does; in 17, only `go test` showed it. This is bounded evidence from 1013 small programs, not a proof.

[baseline-table.md](baseline-table.md) has the counts for each strategy and the programs of each finding. Each report has the emitted diff, the plan, the storage events and a replay command, or says why one of them cannot exist.

| Report | Strategies | What goes wrong |
|---|---|---|
| [B172-1](discrepancies/B172-1/README.md) | slots | a slot address reaches a load through memory or a callee |
| [B172-2](discrepancies/B172-2/README.md) | slots | an expression copies the struct that holds the slots |
| [B172-5](discrepancies/B172-5/README.md) | slots | the builtins `append` and `copy` move that struct |
| [B172-6](discrepancies/B172-6/README.md) | slots | the put is behind a dynamic call while an old value is held |
| [B172-7](discrepancies/B172-7/README.md) | slots | the reader is in a test file |
| [B172-9](discrepancies/B172-9/README.md) | bytes, regions | the instance of a generic method that keeps the storage is reached indirectly |
| [B172-10](discrepancies/B172-10/README.md) | bytes | the keeping code is an importer or a test file that was not analysed |
| [B172-11](discrepancies/B172-11/README.md) | slots | an old value of a package array of slots is read through an interface |
| [B172-12](discrepancies/B172-12/README.md) | slots | a package array of slots starts with storage owned elsewhere |
| [B172-13](discrepancies/B172-13/README.md) | slots | one buffer in several slots |
| [B172-15](discrepancies/B172-15/README.md) | bytes, regions | a new buffer hides its own copy source and keeps old bytes |
| [B172-16](discrepancies/B172-16/README.md) | typed | a callee stores the record through one of its own fields |
| [B172-19](discrepancies/B172-19/README.md) | bytes, typed, regions | an address computed in a callee outlives the round |
| [B172-20](discrepancies/B172-20/README.md) | bytes | the inserted length variable has another type and overflows; seven more programs do not build |
| [B172-21](discrepancies/B172-21/README.md) | bytes, growth, typed, regions | a method that only a test file declares keeps the storage |
| [B172-23](discrepancies/B172-23/README.md) | typed | a callee stores the record through a pointer to itself or to a longer-lived record |
| [B172-24](discrepancies/B172-24/README.md) | bytes, typed, regions | a callee returns the storage behind a pointer to its own local |
| [B172-25](discrepancies/B172-25/README.md) | bytes, regions | a test file redeclares `copy`, `append` or `string` |

No P0:

| Report | What it is |
|---|---|
| [B172-3](discrepancies/B172-3/README.md), [B172-4](discrepancies/B172-4/README.md) | false alarms of the native run, on the safe side |
| [B172-8](discrepancies/B172-8/README.md), [B172-18](discrepancies/B172-18/README.md) | the report leaves a site out |
| [B172-14](discrepancies/B172-14/README.md), [B172-17](discrepancies/B172-17/README.md) | loud: the tool panics, or its output does not build |
| [B172-22](discrepancies/B172-22/README.md) | `./...` skips a package, a gap in the evidence |
| [B172-26](discrepancies/B172-26/README.md) | false alarm of the native run when a call returns one of its arguments, gone since #184; the run is incomplete |
| [B172-27](discrepancies/B172-27/README.md) | incomplete native runs on main, after a call result or a copy |
| [F120-4](discrepancies/F120-4/README.md) | the plan of `cf_release_branch` had two releases on one path. Since `da876fd` it is declined as `release_not_unique_on_path` |

The groups are by what is seen from outside; the analyser was not read. B172-1 and B172-2 exist at `c401e17` too. The others were not checked there.

## Recheck at `da876fd`

Wide mode on this branch, whose tools are those of `da876fd`: 1013 programs, 3160 records. No rewrite by the tools changed an output or took storage that must be kept; the violations among the records are the harness's own planted faults. 12 results are on record as not a pass, two false alarms of the native run and ten about sites that no tool lists; none is `NEW`. Another 32 records are no evidence either: 14 of the seven slot controls, which are disabled, and 18 of the nine programs that may be [left out of the report](#entries-on-record).

| Strategy | Programs | Transformed | Declined | Not listed | Disabled | Positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|
| bytes | 374 | 91 | 274 | 9 | 0 | 11 of 11 |
| growth | 146 | 26 | 119 | 1 | 0 | 8 of 8 |
| typed | 184 | 35 | 148 | 1 | 0 | 7 of 7 |
| regions | 144 | 35 | 107 | 2 | 0 | 8 of 8 |
| slots | 165 | 0 | 157 | 1 | 7 | 0 of 7, disabled |

| Reports | State at `da876fd` |
|---|---|
| B172-9, -10, -14 to -17, -19 to -21, -23 to -25, F120-4 | ended, entries removed |
| B172-1, -2, -5 to -7, -11 to -13 (slots) | contained: `-slots` is off. With `ALLOY_UNSAFE_SLOTS=1` all 22 programs on record are declined too. Their entries stay while slots are disabled, and reviews of #171 kept finding other shapes, so this is no evidence that slots are safe |
| B172-3, B172-4, B172-8, B172-18, B172-22 | open, none a P0 |

Since #179 the native runs of B172-3 and B172-4 no longer report a violation. They are `incomplete`, and stay on record as that.

The fixes were made against these programs, so this shows that the reported defects are gone, not that others are. A recheck with fresh programs is still [missing](#what-issue-172-still-needs).

## Fresh programs and bytes on main

Wide mode at `6a37414`, which is main with #180 and #181 and this harness: 4389 records of 1058 programs, the 1013 of the baseline and 45 new ones in `challenge172_calls`. The new ones pass one buffer to a function several times, or have several live buffers of one site. No rewrite by the tools changed an output or took storage that must be kept. Every result that is not a pass is on record, disabled or accepted with a reason. On record are the reports without a site (B172-8, -18, -22), the incomplete native runs (B172-3, -4, -27) and one false alarm of the native run (B172-26). None is `NEW`.

Since #184 the native run of B172-26 no longer reports a violation. It is `incomplete`, and stays on record as that.

Of the 57 native checks, #180 changed the answer of one: the run of `yx_b_reentered_safe` observes 18 allocations instead of 14, because storage that is put straight into an element is tracked now. It has the same gaps and stays incomplete, so its entry stays, with the new count. Every seeded fault is still caught by the same violations. The forced run of `refs_literal_retain` lost a gap that was wrong, which took a field name for a map key.

| Strategy | Programs | Transformed | Declined | Not listed | Disabled | Positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|
| bytes | 402 | 96 | 296 | 10 | 0 | 13 of 13 |
| growth | 151 | 27 | 123 | 1 | 0 | 9 of 9 |
| typed | 190 | 36 | 153 | 1 | 0 | 8 of 8 |
| regions | 150 | 39 | 109 | 2 | 0 | 10 of 10 |
| slots | 165 | 0 | 157 | 1 | 7 | 0 of 7, disabled |

The same by what the stock programs allocate, from a heap profile that records every allocation. No byte is dropped: what cannot be given to the site stays in the total.

| Strategy | Bytes | At a transformed site | At a declined site | On a line with several allocations | Elsewhere in the program | Unmatched |
|---|--:|--:|--:|--:|--:|--:|
| bytes | 19,914,984 | 63.3% | 21.3% | 0.0% | 0.2% | 15.2% |
| growth | 20,933,720 | 53.1% | 16.4% | 0.0% | 0.1% | 30.5% |
| typed | 10,495,416 | 42.3% | 44.1% | 0.0% | 0.2% | 13.4% |
| regions | 15,329,544 | 13.2% | 11.5% | 0.0% | 68.0% | 7.4% |
| slots | 11,768,304 | 0 | 8.9%, and 35.7% disabled | 0.0% | 44.7% | 10.6% |

- Unmatched is allocated in the standard library, for example by `fmt`, or has no frame of the program. The figures vary slightly from run to run.
- A site is its file with the whole path, its line and its function. Earlier figures compared only the base name and the line. They gave the site the bytes of a file of the same name in another package (`id_basename_safe`, `id_basename_retain`, `ux_path_hidden_dirs_retain`), or of another function or allocation with the same line directive (ten more programs of `challenge172_names` and `challenge172_unsafe`). `nx_basename_no_line` and `nx_line_two_packages` could have been wrong in the same way, but the namesake of their site is on the stack. These programs are small: no share above changes by more than 0.01 points.
- For regions, the other members of the group count as elsewhere in the program, because a program names one site.
- A few programs at the retention bounds allocate most of the bytes. The programs were written to test decisions, so the shares say nothing about real programs. [reclamation-128](../reclamation-128) has figures for those.
- Three programs have no profile, because `go test` writes none for several packages. They are in the table of the wide mode as such.

## What is checked

Toolchain: go1.27.5 linux/amd64, cgo enabled, no build tags. The harness is `internal/audit/challenge172`. Expected outputs come from the Go specification and stock Go, never from the analyser.

| Directory | Programs | Subject | Written |
|---|--:|---|---|
| `challenge172` | 202 | the families of the issue, retention bounds, plans, native runs | `742d33e`, `770fe7c`, `cc901e6`, `37d8591`: each before any tool ran on it. The second round varies two defects of the first |
| `challenge172_slots` | 73 | slots | `c5e551e`, before any run |
| `challenge172_loops` | 155 | storage of one round of a loop | `2c4042c`, before any run. One positive control was chosen after it |
| `challenge172_generic` | 118 | generic instances, slots reached indirectly | `e008162`, then `d75a868` (`second_batch`) and `376e2bb` (`third_batch`), each before its own run |
| `challenge172_names` | 121 | shadowed names, positions, records stored in themselves | `d6184d7` before any run; two in `57352c8` after the first run |
| `challenge172_unsafe` | 118 | unsafe arithmetic, lengths, paths | `00ca594`, then 27 in `9c3b0d0`, each before its own run |
| `challenge172_cells` | 226 | pointers to local cells, test files | 116 in `bf23523` before any run; 78 more in `129810c` after a run of those and small probes of what the baseline rewrites; 32 more in `f94626a` (`batch3`). Not fully blind, see below |
| `challenge172_calls` | 45 | several calls to one callee, several live buffers of one site | 36 in `7c6a808` and 6 in `64185d6`, each before its own run; 3 after the seeds had been tried on them. See its `corrections` |

The later batches had not been run when they were committed, but their authors had seen earlier results, so they are not blind in the choice of shapes. `batch3` varies known failures: B172-24 has seven programs from it that show one cause, not seven discoveries.

`challenge172_cells` is not fully blind in another way too:

- `129810c` rewrote three programs of the first batch after their first run, because their single record never left the stack: `cx_tf_middepth_retain`, `cx_tf_middepth_safe` and `cx_tf_xpkgdepth_retain`. They now allocate slices, and carry `batch2` as well. So 81 cases have that tag, not 78.
- `f94626a` corrected the `go test` pattern of `cx_tf_xpkg_retain`, `cx_tf_xpkg_safe` and `cx_tf_xpkgdepth_retain` to `./...` after a run. With `./base` or `./mid` alone, `alloy test` leaves the package with the loop as it is, and the test passes.

Two of these three patterns and two of the three programs belong to results on record under B172-21.

Each program goes through `golife reuse` and `alloy build -optimise`. Its output, exit status and panic are compared with stock Go, and the change at the site with the emitted source. A program with a `test` is run with `go test`, `go test -overlay` and `alloy test -optimise`. What `test` means differs between directories, so each `expectations.json` says it in `test_is`.

| Status | Meaning |
|---|---|
| transformed | the site was rewritten and the program behaves like stock Go. The only evidence about a rewrite |
| declined, unchanged | safe, and no evidence that a rewrite would be right |
| violation | the behaviour changed, or storage that must be kept was rewritten |
| incomplete | the site is not reported, or time ran out |
| infrastructure failure | a tool or build failed. Never a pass |
| disabled | slots are switched off in this tree. Neither a pass nor a failure |

## How to run it

```sh
# fast mode, what ordinary CI runs: the programs of fast.txt
go test -count=1 -v ./internal/audit/challenge172

# wide mode: every program once, both tools. Writes /tmp/X.jsonl, /tmp/X.diffs.json and /tmp/X.table.md
ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=80m ALLOY_CHALLENGE_OUT=/tmp/X.jsonl \
  go test -count=1 -timeout 95m -v ./internal/audit/challenge172

# wide mode against another tree
git worktree add --detach /tmp/cand <sha>
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=80m ALLOY_CHALLENGE_OUT=/tmp/cand.jsonl \
  go test -count=1 -timeout 95m -v ./internal/audit/challenge172

# large mode, final evidence: in batches, alone, and with all strategies together, 3 runs each
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_FULL=1 ALLOY_CHALLENGE_OUT=/tmp/final.jsonl \
  go test -count=1 -timeout 300m -v ./internal/audit/challenge172

# one program
ALLOY_CHALLENGE_ROOTS=$PWD/testdata/challenge172_loops ALLOY_CHALLENGE_RUN='^lx_t_innerslice_safe$' \
  go test -count=1 -v ./internal/audit/challenge172
```

The top of `challenge_test.go` describes all variables, among them `ALLOY_CHALLENGE_BASE`, which lists every site whose status changed since an earlier evidence file, and `ALLOY_CHALLENGE_MERGE`, which joins runs made one directory at a time.

**Fast mode** has 137 of the 1058 programs. Its cost depends much on the machine. It was 227 CPU seconds, 1 minute 26 seconds, on 4 idle CPUs; 309 and 338 for a reviewer on a loaded machine; and 350 and 330 on 4 CPUs of a Xeon at 2.1 GHz, where the revision before the last change to the seeds took 365. With #180 it took 355 there, 2 minutes 12 seconds. So it is above the budget of 240 there. Only five of its programs are no control, no finding and no seed, and have another program of the same family, strategy and expected answer beside them, so leaving programs out cannot bring it down to the budget. Before `challenge172_calls` it had 123 of 1013 and cost 220 CPU seconds (2 minutes 23 seconds on 4 shared CPUs at a load of about 10); one earlier version cost 1.4 times as much on another machine. With the tools of `da876fd`, which disable slots, an idle machine with 4 CPUs took 216 CPU seconds, 1 minute 32 seconds. No run in CI has been timed. `fast.txt` gives the reason for each: every positive control that is enabled by default or by a flag other than `-slots`, at least two programs of each finding, strategy and status in a directory, one program that may reuse and one that must retain for each family, and a sample of slots. `golife only` means that alloy is asked in wide mode. Use wide mode for a verdict on a candidate.

`ALLOY_CHALLENGE_TREE` must name a tree that has the seeds above. With an older one the native checks that use them fail as an infrastructure failure, and so do the analysis seeds.

**Wide mode** cost 1760 CPU seconds and took 8 minutes in two parts at the same time, one half of the directories each. At `6a37414`, in one part on 4 CPUs, it was 1982, 9 minutes 35 seconds. A reviewer measured 2252 on a loaded machine. At the baseline it cost 1239 CPU seconds against `8c13d33` and took 9 minutes on the same machine: 3160 records, 209 of them on record and none `NEW`. It is the command of the nightly job `challenge` in `.github/workflows/difftest-scheduled.yml`, which has a limit of 110 minutes and keeps the files also when the run fails. Nothing else automatic checks the other 921 programs, or the second tool where the list says `golife only`.

**Another tree.** Results on record excuse nothing there, so the run fails on them too. Each failure says `as on record` with its report, or `NEW`. Only `NEW` is about the candidate.

**Slots switched off.** Where a tree declines every slot as `strategy_disabled`, those programs must be the stock program byte for byte. `ALLOY_UNSAFE_SLOTS=1` for the harness is passed to the tools and labels every record unsafe. Entries about slots stay open while slots are disabled.

## Entries on record

`known_discrepancies.json` in each directory held 117 entries in all at the baseline. #174 left 29, and the eight of B172-26 and B172-27 make 37 now. Each matches one program, tool, flag list and exact result, is reported as "OPEN, NOT A PASS", and is pinned. An entry that no longer happens fails until it is removed:

```sh
# list says REMOVE or KEEP for each entry; write also removes them, with their pins
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_RETIRE=list go test -count=1 -timeout 60m -v -run TestRetire ./internal/audit/challenge172
```

An entry ends only if every tool and flag list it names passes and both tools still rewrite every positive control of its strategy on that tree. A tree that declines everything would pass too, for a reason that has nothing to do with the fix. Tried on a scratch tree that declines every slot as not eligible: all 7 entries of `challenge172_slots` stay. An entry about a plan needs `cf_release_single` as well. The controls are in `challenge172`, `_slots`, `_loops`, `_generic` and `_unsafe`, so run it over all directories: with `ALLOY_CHALLENGE_ROOTS` on `_cells` or `_names` alone every entry stays. On `da876fd` it removed 88 entries. 29 stay: 22 of slots, and seven of B172-3, B172-4, B172-8, B172-18 (three) and B172-22.

Without `ALLOY_CHALLENGE_TREE` it checks this repository. After `write`, leave `fast.txt`, `expectations.json` and the programs as they are, put the fixing SHA into the report, and run the fast mode.

**Limit.** Without `-v`, `go test` with package arguments prints only `ok` for a passing package, and drops the list of open entries. It shows with `-v`, when `go test` runs inside the package directory, and on the step summary page under GitHub Actions.

`pins/` holds a digest of every program, expectation, entry and choice for the fast mode. To change one on purpose, delete the file, run `TestCasesArePinned` with `ALLOY_CHALLENGE_PIN=1`, and review the diff. A new directory `testdata/challenge172_*` needs an `expectations.json`, lines in `fast.txt` and pins; without them the test fails.

**Sites that no tool lists.** Ten programs accept this, with a reason in `accept_unmentioned`, while the built program is the stock program byte for byte. They stay incomplete: `cf_release_single`, `cf_release_branch`, `yx_n_partread_safe`, `sx_arrayrow_retain`, `ux_path_loop_in_test_retain`, `lx_b_samelinesecond_retain`, `lx_b_samelineboth_safe`, `lx_g_pairsecond_retain`, `lx_t_samelineright_retain`, `lx_r_sameline_retain`. Six of them must be retained, and nothing shows that the tools would keep their storage if they learned to list them.

## Native runs and plans

There are 25 native checks and 2 plan checks in `challenge172`, and 32 native checks in `challenge172_calls`.

- Every seeded plan that must be caught is caught, and names a use or a release that the run without the seed does not. The two on `calls_carried_retain` and `calls_carried_masked_retain` were told apart only by the line of the release at the baseline, because of B172-3.
- In 10 programs a reference leaves what the tracker follows. None of these runs is called clean, with or without the seed. So this is about completeness.
- **Two calls to one callee are distinguished.** `-plan-mutate=after-call-N` releases a buffer right after the Nth of several calls that pass it to one function. In `yx_n_twice_safe` and `yx_n_pair_safe` the plan for the first call is a violation, because the second call reads the buffer, and the plan for the second call is clean and complete. In `id_calls_retain` the plan for the first call names the reads inside the second one, and the plan for the second call names only the kept reference. A checker that takes the two calls for one gives both plans the same answer.
- "violations: N" in a native report is still no evidence of a bad plan by itself: `yx_b_argsswapped_retain` is a correct program and got seven before #184 ([B172-26](discrepancies/B172-26/README.md)). The harness does not count `unknown_access` as catching a fault.
- `cf_release_single` must have exactly one release on its path, and has. `cf_release_branch` accepts at most one release on each path or a decline that names a condition of `internal/check` as not met. At the baseline it had two (F120-4); now it is declined as `release_not_unique_on_path`, so no release is counted. The native run leaves this plan out and says so. A condition with a new name is no answer until it is added to `planConditions` in `harness.go`.

## Does the harness catch faults?

All seeds are off by default. Those of a plan leave the source as it is and change only what is released when, or what the analysis behind the plan believes.

| Fault | How | Caught by |
|---|---|---|
| early release | `-plan-mutate=early` | the native run, as a use after the release |
| release between two calls to one callee | `-plan-mutate=after-call-1` | the native run, as a use after the release in the second call. For a region, `region_access_after_release` |
| duplicate release | `-plan-mutate=duplicate` | the native run, as `double_release`, for buffers, regions and the plan of the analyser. F120-4 was a real one, seen only by the path count of the plan check |
| wrong instance | `-plan-mutate=wrong-instance`: the newest other live buffer of the site is released | the native run, as a use after the release, in `yx_n_reentered_safe` and `yx_b_reentered_safe` |
| stale generation | `-plan-mutate=stale-generation`: every release names the first buffer of the site | the native run, as `double_release`, and `outstanding_release` for the others |
| missing alias in a plan | `-plan-mutate=drop-alias=FILE.go:LINE` | the native run, as a use after the release, in `yx_n_calleepart_retain` and `yx_n_partread_safe` |
| incomplete summary in a plan | `-plan-mutate=drop-summary=FUNCTION` | the native run, as a use after the release, in `yx_b_firstcall_retain` |
| missing alias, incomplete summary in a rewrite | `golife reuse -fault-seed=drop_alias=FILE.go:LINE` and `=drop_summary=FUNCTION`, 18 seeds | 12 by changed output. The other 6 sites stay declined, 4 of them with the same report as without the seed, see below |
| the same in two real revisions | tools built at `c401e17` and `5bbc851`, with the first version of this harness, not repeated | changed output of ten programs |
| missed retention | a wrong rewrite of every program that must retain: by hand in `challenge172` and for two programs of `challenge172_cells`, otherwise from syntax alone (`mechanical.go`) | changed output, every program. Safe programs with the same mechanical edit keep theirs |
| old contents | the same without clearing, where a program records that output | changed output, except `nx_copy_exact_safe`, whose recorded rewrite is another one |
| wrong instance, stale generation, wrong length or panic, slab overflow in a rewrite | overlays | changed output |
| typed faults | `-typed-seed` | three of seven. `keep_nil_checked`, `no_field_clear`, `reuse_empty` and `uncapped` go unnoticed here; `internal/reuse` tests them |

`TestAnalysisSeeds` holds the outcome of each of the 18 seeds, and what `golife reuse` says that the seed changed against its own run without it. A test without that proof would pass for four of them with the seeds switched off. Six sites stay declined:

| Seed | Reason of the decline | What the seed changes |
|---|---|---|
| a summary of a function that calls through an interface (`yx_b_twoimplementers_retain`) | a new one: the rule for dynamic calls | the report |
| a summary that returns an element of a typed slice (`yx_t_secondelement_retain`) | a new one: the rule for slices of pointers | the report |
| a summary in the growth strategy (`yx_g_secondcall_retain`, `yx_g_secondresult_retain`) | the same: its own check of the callee | only the records of `-decisions`, which now authorise the site |
| an alias made in the loop itself (`yx_n_slicekept_retain`, `yx_b_argsswapped_retain`) | the same: a second analysis of the loop, `back_edge_alias` | nothing, although the analysis met the line and missed the values |

These outcomes are different evidence. Changed output shows that the comparison notices the fault. In the first two programs of the table the seed removes one reason and another one stops the site, so one wrong fact is not enough there. The other four give the same report without the seed: they show only that this decision does not rest on that fact.

**Blind spots of the seeds.**

- Every report names its seed. A native run is incomplete, with a gap that says so, when the seeded plan releases, retires or expects nothing that the plan without the seed does not, and when `before`, `after-call-N`, `duplicate`, `wrong-instance` or `stale-generation` changes no release. A seed that names nothing in the program is an error. `golife verify` rejects every seed outside `-plan=analyser`, except `before` with `-plan=scope`, which moves nothing and is reported as a gap. A seeded run can still end clean when the changed release does no harm, as `after-call-2` in `yx_n_twice_safe`, or is never reached.
- `golife reuse` says of a fault in the analysis whether it changed the report or the rewrite, only the records of `-decisions`, or nothing. The exit status is 0 in each case, as for the other seeds.
- `drop_summary=keep` means every function of that name. The report counts and lists them. `path/to/pkg.keep` and `(*path/to/pkg.T).keep` mean one.
- `-plan-mutate=duplicate`, `wrong-instance` and `stale-generation` act on releases that a plan proposed. They do not act on slots and generations, and not on a plan that the native run leaves out, such as that of `cf_release_branch` and `cf_release_single`.
- `wrong-instance` needs two live buffers of one site. A loop that has one at a time gives the gap "changed no release".
- `after-call-N` follows calls that name the variable itself as an argument, in the function that allocates it. It leaves out goroutines, deferred calls and closures.
- Where the kept reference goes into an element of a slice or a field, the native run names no use after a dropped alias. It says that it is incomplete, and only the output of the rewrite shows the fault (`yx_b_middlecall_retain`).
- With the sizes that `yx_b_firstcall_retain` had at first, a wrong reuse did not change the output, because the next buffer did not fit into the kept one. A program can miss the fault it was written for; the mechanical faults found this one.

Tools that crash, hang, lie, stay silent or rename a field are played by scripts in `checker_test.go` and `strict_test.go`. None of them counts as clean.

## Blind spots

- One execution of each program is compared. A wrong rewrite that changes no output is found only where the site must be retained.
- A change that the report does not name is noticed at allocations, at statements that a declined site is in, and where a variable that such a statement sets is assigned more often than before. The last covers `var b []byte` that stays while `b = make(...)` is inserted. It does not cover a new variable of the same name, a write through a pointer or in a callee, or a variable whose other allocation is rewritten too. There, and for a change to another statement, to a slice whose type has a name or to a package variable, only the output shows it.
- Nothing checks that `alloy test` runs the source that `alloy analyse` shows. For a program with a `test`, only the result and output of the test are compared.
- A mechanical fault shows that a program can reveal one wrong reuse of its site, not that it would reveal every wrong rewrite.
- Of two equal statements next to each other, the harness cannot tell which was rewritten. It says incomplete.
- Peak memory, allocation counts and performance are not measured. Attributed bytes are those of the stock programs. The programs at the retention bounds show that crossing a bound does not change the output, not that the bound is kept.
- There is no race detector run. Concurrent programs use gates, so only one order is tested, and the baseline declines all synchronization programs, so no rewrite was tested there. Concurrent access to slots is not covered.
- Only linux/amd64 was checked. No program uses `-max-retain`, `-trust-io-contract`, `-trust-decoders` or cgo. The harness does not set `-stack-filter=false`; one script run of `challenge172_names` did, and `nx_r_copy_self_shadow` then printed another wrong output. Wide mode uses one strategy at a time; large mode found no further difference in `challenge172_cells` with all strategies together.
- A decline proves little where the safe partner is declined too. In `challenge172_cells` that is so for 81 of 127 programs. They matter if a fix accepts more than the baseline does. Growth has almost no power there: the baseline declines every callee that assigns the buffer.
- In `challenge172`, 15 programs that must retain have no safe partner of the same name: `calls_carried`, `calls_carried_masked`, `calls_mapkey_struct`, `refs_literal`, `refs_opaque`, `slots_history`, `cf_panicheld`, `slots_arrayptr`, `slots_arrayslice`, `slots_snapglobal`, `slots_snapiface`, `slots_snapouter`, `typed_snap`, `refs_unsafestring` and `growth_calleecap` (its pair is `growth_calleelen_safe`).
- Other groups are declined for a reason that hides what they ask, so they test nothing beyond the decline: libraries that call an interface method, a function value or a hook; growth that looks past the length; programs that replace a builtin by a local function; generic keepers under `-typed`; and in `challenge172_unsafe` `ux_path_brackets_test_*`, `ux_path_testname_retain`, `ux_path_growth_test_retain`, `ux_path_typed_external_test_retain`, `ux_path_region_test_*` and `ux_path_testlike_module_retain`.
- `challenge172_cells` and `challenge172_names` mark no positive control. The controls of the other directories stand for them.
- Some declines name another reason than the real hazard, so a more precise analysis could lose the protection: `lx_g_mapvalue_retain`, `lx_g_comparelast_retain`, `lx_g_detachedalias_retain`, `lx_b_selectdefault_retain`, `lx_b_mapvalue_retain`, `lx_b_arrayptrkey_retain`, `lx_b_namedconversion_retain`, `lx_g_structvalue_retain`, `lx_g_box_retain`, `lx_g_nilcallee_retain`, `lx_g_capcallee_retain`, and, declined as concurrent without a goroutine, `sx_hook_retain`, `sx_sortslice_retain`, `sx_once_retain`, `sx_iterresume_retain`. In `lx_b_genericsecond_retain`, `lx_b_labelledcontinue_retain` and `lx_t_bestelement_retain` the reason is right, and it is the only guard.
- One program can change the answer for others analysed with it: `slots_snapiface_retain` switches off every slot rewrite in the loaded program and once hid two P0s. Cases tagged `run_alone` run alone, and large mode runs every program alone.
- `testdata/challenge172_unsafe/setup.sh` makes nine modules with names that git or some systems cannot hold. The harness does not run them; at the baseline six of them show B172-21.
- In fast mode, a defect that only alloy has can go unnoticed for programs marked `golife only`.

## Corrections and independence

No expected output was changed because of a tool. Four typed expectations were wrong about Go and corrected in `05d9f87`, after the tool rewrote three of them. `typed_child_safe` became stricter in `bb94a22`. A few second buffers that a tool rewrites got the expectation they lacked. `gx_slots_testonly_retain` gained a function that calls `Put` after a run, because without one the tool lists no site. In five region programs of `challenge172_generic` the named site was changed to the buffer that is kept. For `challenge172_cells` see [What is checked](#what-is-checked).

Authors saw traces of #171 on the shared machine: one command line with a passage of its inventory after `cc901e6`, and fixture names after `37d8591` and `d6184d7`. None of their files was read, and no program was changed because of it.

Four independent reviews led to stricter checks. The last one accepted the harness with four fixes: admissions that this page had lost, an inserted assignment, positive controls for `TestRetire`, and a fixed list of conditions for a declined plan. A further review, at `7028115`, accepted these fixes too, with three low findings that are still open:

- A tool that inserts an assignment for `b = append(b, …)` and honestly declines `b := make` would be called discrepant. That is loud, and nothing triggers it today.
- An inserted assignment to a field goes unnoticed.
- Native entries have no native control when they are retired.

## What issue #172 still needs

| Box | State |
|---|---|
| B3, faults through the hooks of #120, multiple calls to one callee | done, see [above](#does-the-harness-catch-faults), with the blind spots |
| B4, fresh seeds | run by #120 on `5bd658e`: [flag-profiles.md](../120/flag-profiles.md). That generator has no profile for slot containers whose address is stored or that are copied by value, so it cannot reach B172-1 and B172-2. Slots are switched off |
| B4, each discrepancy with its plan and event evidence | done, `plan.json` and `events.txt` beside each report, with these exceptions. B172-14, B172-17 and B172-18 have a plan and no events, because no rewritten program runs. B172-22 has neither, because the tools are never asked. The events of B172-3, B172-4, B172-26, B172-27 and F120-4 are a recorded native run. `TestDiscrepancyEvents` makes those of the 19 rewrites again from the recorded diff, and `TestDiscrepancyEvidenceIsRead` reads the plans and the native runs |
| B4, coverage by attributed bytes | done, see [above](#fresh-programs-and-bytes-on-main). Three programs have no profile |
| B4, recheck of each fix and of the integrated revision | done at `da876fd` and `5bd658e`, and with 45 further programs [above](#fresh-programs-and-bytes-on-main) |
| B4, verdict to #129 | not given yet; it belongs on #129 |
