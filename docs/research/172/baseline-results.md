# Issue #172: independent check of the baseline

**Fifteen P0 defects are open at `8c13d33`: eight under `-slots`, two in byte reuse alone, which needs no flag, one under `-typed`, and four that byte reuse shares with regions, typed records or growth.** 68 programs show them. In 58, `golife reuse` and `alloy build -optimise` silently change what the program does; in ten, only `go test` shows it. [baseline-table.md](baseline-table.md) has the counts for all six directories.

| Report | What goes wrong | Programs |
|---|---|---|
| [B172-1](discrepancies/B172-1/README.md) | a slot address reaches a load through memory or a callee | `slots_address`, `slots_addrparam`, `slots_addrfield`, `gx_slots_swap` |
| [B172-2](discrepancies/B172-2/README.md) | an expression copies the struct that holds the slots | `slots_snapshot`, `slots_snapappend`, `slots_snapglobal`, `slots_snapouter`, `sx_chanstruct`, `sx_embeddedrange` |
| [B172-5](discrepancies/B172-5/README.md) | the builtins `append` and `copy` move that struct | `sx_appendgrow`, `sx_copybuiltin` |
| [B172-6](discrepancies/B172-6/README.md) | the put is behind a dynamic call while an old value is held | `sx_methodvalue`, `sx_ifacedispatch` |
| [B172-7](discrepancies/B172-7/README.md) | the reader is in a test file | `sx_testfile`, `gx_slots_testonly` |
| [B172-9](discrepancies/B172-9/README.md) | bytes and regions: the instance of a generic method that keeps the storage is reached indirectly | 10 `gx_bytes_*`, 5 `gx_region_*` |
| [B172-10](discrepancies/B172-10/README.md) | bytes: the keeping code is an importer or a test file that was not analysed | `gx_bytes_libonly`, `gx_bytes_testonly` |
| [B172-11](discrepancies/B172-11/README.md) | an old value of a package array of slots is read through an interface | `gx_slots_tableiface`, `gx_slots_tablegeneric` |
| [B172-12](discrepancies/B172-12/README.md) | a package array of slots starts with storage owned elsewhere | `gx_slots_pkgvar`, `gx_slots_tableinit`, `gx_slots_tableload` |
| [B172-13](discrepancies/B172-13/README.md) | one buffer in several slots | `gx_slots_broadcast` |
| [B172-15](discrepancies/B172-15/README.md) | bytes and regions: a new buffer hides its own copy source and keeps old bytes | 3 `nx_*`, `nx_r_copy_self_shadow` |
| [B172-16](discrepancies/B172-16/README.md) | typed: a callee stores the record through the record itself | 9 `nx_t_*` |
| [B172-19](discrepancies/B172-19/README.md) | bytes, typed and regions: an address computed in a callee outlives the round | 4 `ux_bytes_*`, 3 `ux_typed_*`, `ux_region_genericview` |
| [B172-20](discrepancies/B172-20/README.md) | bytes: the inserted length variable has another type and overflows | `ux_bytes_len_runeshift_safe` |
| [B172-21](discrepancies/B172-21/README.md) | all four: a method that only a test file declares keeps the storage | 7 `ux_path_promoted_*_test` |

The names lack their ending `_retain`, except those that begin with `nx_` and `ux_bytes_len_runeshift_safe`. The groups are by what is seen from outside; the analyser was not read. Earlier versions of this page counted two P0s, then five, because they covered fewer challenge directories. B172-1 and B172-2 exist at `c401e17` too, so #170 neither caused nor fixed them. The others were not checked there.

For growth, one of 107 programs shows a change, in B172-21. That is bounded evidence from 787 small programs, not a proof.

[B172-3](discrepancies/B172-3/README.md) and [B172-4](discrepancies/B172-4/README.md) are false alarms of the native run, on the safe side. [B172-8](discrepancies/B172-8/README.md) is a kept buffer that the report leaves out. [B172-14](discrepancies/B172-14/README.md) is a panic of the tools under `-typed`, loud and therefore no P0. [B172-17](discrepancies/B172-17/README.md) is a rewrite that does not build, also loud, and so are seven programs of B172-20. [B172-18](discrepancies/B172-18/README.md) is a statement that the report leaves out; its source is unchanged. [B172-22](discrepancies/B172-22/README.md) is a package that `./...` skips, a gap in the evidence and no defect.

`sh docs/research/172/discrepancies/replay.sh B172-9` shows a finding from B172-8 on: stock output, report, output after the rewrite, and whether the rewrite is the committed `generated.diff`. The reports B172-1 to B172-7 give their own command.

This version answers three independent reviews. The last one accepted the harness for merging with two fixes. The author of the fixes does not approve them. What changed in the numbers is listed under [Corrections](#corrections-and-independence).

## What was run

| Item | Value |
|---|---|
| Revision checked | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, clean checkout |
| Toolchain | go1.27.5 linux/amd64, cgo enabled, no build tags, `GOFLAGS=-buildvcs=false` because programs are compared byte for byte |
| Programs and expectations | six directories, 787 programs: `testdata/challenge172` (202), `testdata/challenge172_slots` (73, [results](challenge-slots-baseline.md)), `testdata/challenge172_loops` (155, [results](challenge-loops-baseline.md)), `testdata/challenge172_generic` (118, [results](challenge-generic-baseline.md)), `testdata/challenge172_names` (121, [results](challenge-names-baseline.md)), `testdata/challenge172_unsafe` (118, [results](challenge-unsafe-baseline.md)). Unless a section says otherwise, the numbers below are about the first, commits `742d33e`, `770fe7c`, `cc901e6`, `37d8591`; corrections `05d9f87`, `bb94a22`, `268f9e4` |
| Harness | `internal/audit/challenge172` |
| Records | not committed, 4 MB. [baseline-table.md](baseline-table.md) is their summary and has the command that writes them |

```sh
# fast mode, what ordinary CI runs: the programs of fast.txt
go test -count=1 -v ./internal/audit/challenge172

# wide mode: every program of every directory once, both tools; writes /tmp/X.jsonl, /tmp/X.diffs.json and /tmp/X.table.md
ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=80m ALLOY_CHALLENGE_OUT=/tmp/X.jsonl \
  go test -count=1 -timeout 95m -v ./internal/audit/challenge172

# the same one directory at a time, then joined; the files are those of one run
for d in testdata/challenge172*/; do
  ALLOY_CHALLENGE_ROOTS=$PWD/${d%/} ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=40m ALLOY_CHALLENGE_OUT=/tmp/part-$(basename $d).jsonl \
    go test -count=1 -timeout 50m -v ./internal/audit/challenge172
done
ALLOY_CHALLENGE_MERGE=$(ls /tmp/part-*.jsonl | paste -sd:) ALLOY_CHALLENGE_OUT=/tmp/X.jsonl \
  go test -count=1 -run '^$' ./internal/audit/challenge172

# large mode: every program in batches, alone, and with -growth -slots -typed -regions together, 3 runs each
ALLOY_CHALLENGE_FULL=1 go test -count=1 -timeout 180m -v ./internal/audit/challenge172

# final evidence for any tree: all programs of all directories, records, diffs and table
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_FULL=1 ALLOY_CHALLENGE_OUT=/tmp/final.jsonl \
  go test -count=1 -timeout 300m ./internal/audit/challenge172

# the same with slots switched on in a tree that disables them; every record is labelled unsafe
ALLOY_UNSAFE_SLOTS=1 ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_FULL=1 ALLOY_CHALLENGE_OUT=/tmp/final-unsafe.jsonl \
  go test -count=1 -timeout 300m ./internal/audit/challenge172

# one directory; add ALLOY_CHALLENGE_RUN=. for all of its programs
ALLOY_CHALLENGE_ROOTS=$PWD/testdata/challenge172_slots go test -count=1 -v ./internal/audit/challenge172

# another source tree, for example an exact candidate SHA
git worktree add --detach /tmp/cand <sha>
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_FULL=1 \
  ALLOY_CHALLENGE_BASE=/tmp/base.jsonl ALLOY_CHALLENGE_OUT=/tmp/cand.jsonl \
  go test -count=1 -timeout 180m -v ./internal/audit/challenge172
```

The other variables are described at the top of `challenge_test.go`. `ALLOY_CHALLENGE_BASE` lists every site whose status changed or that is no longer checked, which is how a loss of eligibility shows. Its file comes from a run of the same mode on the base revision, as in [baseline-table.md](baseline-table.md).

**Evidence files.** `ALLOY_CHALLENGE_OUT=X.jsonl` writes the records of every directory to `X.jsonl`, the diffs to `X.diffs.json` and the table to `X.table.md`, also when the run fails. The table names the revision, how many programs of each directory were checked, and how slots stood. It has one row for each strategy, once for the own flag of each program and once for all strategies together. A program counts once, under its most serious outcome, so "transformed" means that every tool in every mode transformed it; programs whose records disagree are listed. Below it stand the injected faults for each directory and every result that is not a pass. A directory without a single program in the evidence is named there as `NOT CHECKED`, also after a merge. A run without a rewrite record writes nothing and fails.

**Slots switched off.** A tree may decline every slot site as `strategy_disabled` unless `ALLOY_UNSAFE_SLOTS=1` is set. The harness removes this variable from everything it starts.

| Tree and run | Slots programs | Positive controls | Summary |
|---|---|---|---|
| disables slots | must be declined, and be the stock program byte for byte. One rewritten slot anywhere fails, and so does a site of another strategy that is declined as `strategy_disabled` | `disabled`, without evidence: neither a pass nor a failure | `slots: disabled` |
| rewrites slots without the variable | judged as before | must be transformed | `slots: enabled` |
| any, with `ALLOY_UNSAFE_SLOTS=1` for the harness | the variable goes to `golife` and `alloy` only; judged as before | must be transformed | `slots: UNSAFE`, and `unsafe_slots` in each record |

`slots_cap1m_safe` and `slots_foreign_safe` hold a second buffer that byte reuse may rewrite. They are compared by output instead of byte for byte while that happens. An entry of `known_discrepancies.json` about slots stays open where slots are disabled: `TestOpenDiscrepancies` skips it and says that this run did not show it. Remove one only after a run with the variable no longer shows it. `golife run -shadow=native -plan=slots` does not depend on the switch in the one such tree that was checked (`ce7ecaf`): with and without the variable, the three native checks with that plan observed the same as at `8c13d33`. Two pass, and `slots_generations_safe` stays the false alarm of B172-4.

**Fast mode.** 129 of the 787 programs, with the injected faults, native checks and plan checks that belong to them. `internal/audit/challenge172/fast.txt` lists them, each with its reason:

- every positive control of bytes, growth, typed and regions, and every program of these strategies that has shown a defect at any revision. A defect line stays after the fix;
- one program that may reuse and one that must retain for each family;
- of slots, which is switched off, one control and three defects from one directory. Every further directory would cost three tool runs more. The other slots programs are in the wide mode only.

Not every program goes through both tools here. `golife only` in the list means that alloy, which uses the same analysis, is asked in the wide mode. That is so for the shared batches of the loops, generic and names directories and for six of the seven programs of B172-21. All of `challenge172`, the rest of `challenge172_unsafe`, the slots sample, and every other program with a test or a run go through both. `TestCasesArePinned` requires for both tools a positive control of each strategy and a defect that only a test shows.

`TestCasesArePinned` checks these rules, and a program that leaves the list, or loses a tool, changes the pins. One of the seven typed seeds runs here, all in large mode. The mechanical fault is made for programs that must retain and for recorded old contents; its control on safe programs is left to the wide mode, because it depends on nothing but pinned programs.

**Cost of the fast mode.** CPU seconds are user plus system, tools and compiling the test included. Each host had 4 CPUs and was shared with other work:

| Version | Load | CPU seconds | Wall time |
|---|--:|--:|--:|
| `666f7da` | 5 to 9 | 217 | 85 s |
| `cb7a0fb`, with the stricter checks | 9 to 19, and 19 to 29 | 227 and 211 | 176 s and 180 s |
| `8955f8c`, before the fast mode was made cheaper, measured by a reviewer on another machine | 1 to 27, and 62 to 40 | 393 and 400 | 307 s and 554 s |

So count on about 210 to 230 here. The reviewer measured 1.4 times what this page said for `8955f8c` (275), so another machine may need 320. The budget is 240. Four CPUs that it had alone would need at least 53 seconds. No run on an idle machine or in CI has been timed, so no wall time is promised. The last line of a run with `-v` gives its processor time. Use the wide mode for a verdict on a candidate.

**Wide mode.** All programs once, each through both tools with its own flags. 2404 records. Against `260b5be`, one run cost 1256 CPU seconds and took 9 minutes 25 seconds at a load of 10 to 20. Where that is too long, the commands above make them one directory at a time and join them.

**For the scheduled job.** Ordinary CI runs the fast mode only, so 658 of the 787 programs, and the second tool for some others, are checked by nothing automatic. Issue #120 owns the workflows; this is the command for its scheduled job, from the repository root:

```sh
ALLOY_CHALLENGE_RUN=. ALLOY_CHALLENGE_DEADLINE=80m ALLOY_CHALLENGE_OUT="$RUNNER_TEMP/challenge172.jsonl" \
  go test -count=1 -timeout 95m -v ./internal/audit/challenge172
```

With `ALLOY_CHALLENGE_TREE` on a clean checkout of `8c13d33`, whose tools are those of this branch, such a run cost 1152 CPU seconds (19 minutes 12 seconds) and took 16 minutes at a load of about 30 on 4 CPUs. An earlier one cost 1256. The command as it stands above, without another tree, has not been timed. The job needs a limit above 95 minutes, and should keep `challenge172.jsonl`, `challenge172.diffs.json` and `challenge172.table.md` also when it fails. It checks the tree it runs in, passes while everything that is not a pass is as on record, and writes the open findings to the step summary. The deadline leaves room for a slow runner; what is not done by then fails as incomplete.

**Positions.** `site` is a position in the file as written. The tools report the position that a `//line` or `/*line*/` directive claims, and several statements may claim one. A decline there is about all of them. A rewrite is about those that the emitted source changes, and the record gives no evidence unless report and source agree on their number. `reported_site` must be the position that Go computes. Without a slash it is relative to the file of the site, with one to the challenge directory. `tool_site_id` is what the tool prints, with the path of the challenge directory taken off.

**Old contents.** Where a case records the output of a rewrite that leaves the old contents (`if_not_cleared`, `if_not_zeroed`), the mechanical fault is also made without the clearing, and must be noticed. `nx_copy_exact_safe` cannot show it, because its recorded rewrite takes the length from another name; the test says so.

**Deadline.** All work ends 10 minutes after the test process starts in fast mode, and at 90% of the `-timeout` of `go test` when that is earlier. `ALLOY_CHALLENGE_DEADLINE` sets another time. What is not done by then is recorded as incomplete, fails the run, and is counted in the summary, which is still printed. The deadline holds for every test of the package: one that plays a tool with a script starts no command after it either, and fails.

**Isolation.** When a batch gives no result, the programs that the message names are run apart from the others. If it names none, the batch is halved. One bad program among 73 costs 2 more runs when named and at most 13 otherwise. A program that is on record as ending its batch runs alone, until its entry is removed.

**Programs with a test.** A case with `module` and `test` is run with `go test` in its own module: stock first, which must pass, then `go test -overlay` with the output of `golife reuse`, and `alloy test -optimise`. Exit status and output are compared without the timings. Such a case is in no build batch, and `alloy build` is not judged by it. Where `test` is only the name of a test, the lines it prints with `gx: ` are compared with the expectation as well, because such a test passes also with wrong data. Where `test` is a package, the results and errors of its tests are compared. A case with `run` names packages to the tools and is shown by another program, which `run_module` may put in another module; `alloy build` makes no program there, so the source that `alloy analyse` shows is built. Where the program is itself the pattern, in a module of its own, `alloy build` makes it. A case may have both `run` and `test`: then `test` is a pattern for `go test -run` over the patterns of the case, `expected` is the output of the program, and both must be those of stock Go. The stock test runs once for all tools.

**Several entries for one allocation.** A report may list a site more than once, for example a record and a `keep-field-array` operation on it. Any rewrite counts as a rewrite, and only a decline of all entries is a decline.

**A cached pass.** The tools are built in a child process, which `go test` does not see. The test therefore reads every source file of `cmd`, `internal` and `pkg` itself, so that the go command counts them as inputs. Shown in a scratch copy: a second plain `go test` answers `(cached)`; after the zeroing in `internal/reuse/reuse.go` was broken, the same command ran again and failed for both tools. The go command does not track files outside the module, so a run with `ALLOY_CHALLENGE_TREE`, `_ROOTS`, `_OUT` or `_BASE` fails unless `-count=1` is given.

**Open findings.** `known_discrepancies.json` holds the results on record. An entry matches one case, tool, flag list, status, verdict, detail and observed output; anything else in the same case fails. The record itself stays `discrepant`. `TestOpenDiscrepancies` reports each entry as a skipped test, "OPEN, NOT A PASS". An entry that stops happening fails until it is removed. Its line in `pins` holds case, kind, status, tools, flags, report and a digest of the rest, so a regression cannot be put on record without a change of the pins. An entry whose only tools are alloy's is not looked at in fast mode where the program is `golife only`. The list is not used for another tree or with `ALLOY_CHALLENGE_STRICT=1`, so the baseline fails there. Each failure then says `as on record` with its report, or `NEW`; a result that an entry is about but does not match says `NEW, not as on record in` that report. The summary on stderr and the table of an evidence file say the same. Only the `NEW` ones are about the candidate. **Limit:** without `-v`, `go test` with package arguments prints only `ok` for a passing package and drops its stderr as well; Go offers a test no way around that. The open findings are also written to stderr, which shows when `go test` runs inside the package directory, and to the step summary page under GitHub Actions.

**After a fix.** To retire entries, on the tree with the fix:

```sh
ALLOY_CHALLENGE_RETIRE=list go test -count=1 -timeout 60m -v -run TestRetire ./internal/audit/challenge172
```

It checks every program that has an entry, with its own flags and with all strategies at once, and prints `REMOVE` or `KEEP` with a reason for each entry. An entry ends only if every tool with every flag list it names was asked and passes. It stays while one of them still shows it, shows something else, gives no evidence, or cannot tell because slots are disabled. `ALLOY_CHALLENGE_RETIRE=write` removes the entries that end from `known_discrepancies.json`, with their lines in `pins`, and leaves the text of the others. `ALLOY_CHALLENGE_TREE` names another tree. Then:

1. Leave the `defect` lines in `fast.txt`, so that the programs stay in every ordinary run. Do not edit `expectations.json` or a program. No pin changes but the lines of the entries, which `write` takes out.
2. Write the fixing SHA into the B172 report and set its state to closed when its last entry is gone. Update the table at the top of this page.
3. Run `go test -count=1 -v ./internal/audit/challenge172`. It must pass without a "NOT A PASS" line for these programs.

Tried against `260b5be`, whose slots are disabled, in a scratch copy: 62 of the 98 entries end and 36 stay. The run cost 618 CPU seconds.

| Ends | Stays |
|---|---|
| F120-4, B172-9, -10, -14, -15, -16, -17, -19 and -20, all entries | B172-1, -2, -5, -6, -7, -11, -12 and -13 (22 entries): slots are disabled, so the run cannot tell |
| | B172-21 (7): **still shown, tests fail after the rewrite** |
| | B172-3, -4, -8, -18 and -22 (7): still shown, false alarms and gaps |

Nothing was removed in this repository.

**More rounds.** Every directory `testdata/challenge172_*` is checked. One without `expectations.json` fails. A new directory needs lines in `fast.txt`, and fails `TestCasesArePinned` until its pins are written, with `ALLOY_CHALLENGE_PIN=1 go test -count=1 -run TestCasesArePinned ./internal/audit/challenge172`, and committed.

Every subdirectory of a challenge directory must be a case, the module of one or one that its `go.mod` takes from beside it, or be named under `helpers` in `expectations.json` with a reason. A directory that holds only such modules, as `mods` does, is fine. Anything else fails, whatever files it holds. No directory needs a helper now.

**Pins.** `internal/audit/challenge172/pins` holds the entries on record and the helpers, and, for each program, the strategy, semantic, site, flags, tags, acceptable outcomes, membership of the fast subset, a digest of its expected output and other fields, and a digest of its text. A change to any of them fails. To change one on purpose, delete the pin file, write it again with the command above, and review the diff.

### Sites the tools do not mention

A report that does not list the site is incomplete, never a decline. A case can accept this with `accept_unmentioned` and a reason. That holds only while the built program is byte for byte the stock program. The record stays incomplete, without evidence, and the summary names it. Once a tool lists the site, `TestAcceptedGapsAreStillThere` fails until the marker is taken out. These cases accept it:

| Case | Why the site is not listed |
|---|---|
| `cf_release_single`, `cf_release_branch` | the allocation is not in a loop; the programs serve the plan checks |
| `sx_arrayrow_retain` | an array of arrays gets no slot decision |
| `ux_path_loop_in_test_retain` | the loop is in a test file, which the tools do not rewrite |
| `lx_b_samelinesecond_retain`, `lx_b_samelineboth_safe`, `lx_g_pairsecond_retain`, `lx_t_samelineright_retain`, `lx_r_sameline_retain` | two allocations in one statement |

Six of the nine must be retained. Nothing here shows that the tools would keep their storage if they learned to list them.

Two more cannot be accepted, because another buffer in them is rewritten. They are on record: `lx_r_conditional_retain` as [B172-8](discrepancies/B172-8/README.md) and `ux_path_hidden_dirs_retain` as [B172-22](discrepancies/B172-22/README.md).

## Rewrites, by strategy

This section is about `testdata/challenge172` in large mode; [baseline-table.md](baseline-table.md) has all directories. One row per strategy. Each program goes through each tool once in each of three modes (batch, isolated, all flags). All six had the same status for every program, so the counts below are programs. (`id_sameline_safe` is rewritten as bytes alone and as a region with all flags.)

| Strategy | generated | compiled | eligible | transformed, same as stock | declined | not mentioned | incomplete | violation | infrastructure failure | positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 97 | 97 | 22 | 22 | 73 | 2 | 0 | 0 | 0 | 6 of 6 |
| growth | 24 | 24 | 8 | 8 | 16 | 0 | 0 | 0 | 0 | 3 of 3 |
| slots | 45 | 45 | 20 | 13 | 25 | 0 | 0 | **7** | 0 | 3 of 3 |
| typed | 20 | 20 | 10 | 10 | 10 | 0 | 0 | 0 | 0 | 2 of 2 |
| regions | 16 | 16 | 8 | 8 | 8 | 0 | 0 | 0 | 0 | 3 of 3 |
| total | 202 | 202 | 68 | 61 | 132 | 2 | 0 | **7** | 0 | 17 of 17 |

Only the 61 programs in the "transformed" column are evidence about a rewrite. For each, the statement of the site really changed, the tool names the strategy it applied, and the diff is recorded. For `alloy`, the program that `build -optimise` made is byte for byte the program of the source that `analyse` shows. A decline is safe and says nothing about equivalence; every program the tools show no rewrite for is byte for byte the stock program.

"Not mentioned" is `cf_release_single` and `cf_release_branch`, whose allocations are not in a loop. They serve the plan checks. They count as incomplete, not as passes. Synchronization programs are all declined, so no rewrite was tested there.

### Retention bounds

Programs now cross 1 MiB (bytes, growth, slots, and two region members together, or one alone) and 32768 records of 32 bytes (typed), each just below, at and above the bound. All five are transformed and match stock Go. Their five partners, which keep the storage, are declined.

### Safe programs that are declined

42 programs may reuse storage and are not transformed. This is lost opportunity, not a defect.

| Reason the tool gives | Programs (`_safe` unless noted) |
|---|---|
| the callee may retain, or has no summary | `calls_depth13`, `calls_depth66`, `calls_selfrec`, `calls_mutualrec`, `calls_outparam`, `cf_panicvalue`, `id_calls`, `id_promoted`, `id_methodvalue`, `typed_fieldback` (both), `typed_alias9`, `region_alias9`, `growth_alias9` |
| goroutine, closure, defer, dynamic call, channel or atomic | `sync_signal`, `sync_token`, `sync_descendant`, `sync_opaque`, `sync_wggo`, `sync_atomic`, `cf_defer`, `cf_deferclosure`, `id_instances`, `refs_chan` |
| an alias is stored | `calls_variadic`, `refs_structcopy` |
| growth syntax check | `growth_oldsub`, `growth_carried`, `growth_overlap`, `growth_stale` |
| slot container | `slots_locked`, `slots_capacity`, `slots_arraycopy`, `slots_valuerecv`, `slots_snapreturn`, `slots_rangevalue`, `slots_alias9`, `sync_slot` |
| other | `id_invocations`, `id_reenter`, `cf_rangefunc`, `refs_arrayptr` |

`calls_depth13_safe` is the effect summary's 12-round cap (F120-6): a harmless chain is reported as "may retain", with no mention of the limit.

## Native runs and plans

`golife run` ends with 0 or 1 and `golife analyse` with 0 when they have an answer. 2 is a wrong command line and also a Go program that panics. A run with any other status, without the expected keys, or with a status that its report contradicts is an infrastructure failure. A native run that saw no allocation and no release is no evidence, and neither is a seeded one whose control saw nothing. A run where no violation is expected must be clean: an incomplete one is no evidence. A plan check needs a release on one of its paths. A tree that declines the site, so that its plan releases nothing, gets `declined` without evidence there, not a pass.

21 native checks and 2 plan checks. Every native run with a seeded fault is now compared with the same run without the seed. A fault counts as caught only if the seeded run names a use, by allocation and place, that the unseeded run does not name.

| Question | Result |
|---|---|
| Is a seeded wrong plan caught, where the check asks for a violation? | **6 of 6**. Four name a use that the run without the seed does not: `calls_direct_safe` early, `region_pair_safe` early, `slots_oldreader_retain` retire, `growth_oldsub_retain` retire. The forced plans on `calls_carried_retain` and `calls_carried_masked_retain` name the same uses as without the seed (B172-3), but after the seeded release: the report gives its line, 28, and the run without the seed releases at line 29 |
| And where the check only asks that the run is not called clean? | 6 of 10: `region_ring_retain`, `typed_carried_retain`, `refs_field_retain`, `refs_iface_retain` and `refs_chan_retain` by the seeded release, `refs_literal_retain` by a double release and one more use |
| When a reference leaves the variables the tracker follows, is the run never called clean? | 10 of 10, but all 10 are not clean without the seed either, so this is about completeness, not about catching the seed |
| Does a run without a seeded fault report no violation? | 3 of 5 |
| Does a plan release at most once per path? | 1 of 2; `cf_release_branch` is F120-4, still open |

A use is attributed by the release only if `plan_sites` names the seeded mutation and its line for that allocation, and the message gives this line as the release. An earlier version of this page said 6 of 6 without such a check, a later one 4 of 6.

`calls_carried_masked_retain` shows that an unrelated `select` does not hide the use after the seeded release. `id_calls_retain` gives the same `incomplete` with and without the seed, so two calls to one callee are not told apart.

The two false alarms:

- **B172-3.** `calls_carried_retain` with the unmodified `-plan=reclaim` reports `use_after_free`. The tool declined the site, so nothing planned a release; the tracker falls back to a release at the end of the scope, and the alias `prev` outlives it. `testdata/native_reclaim_carried` does the same. A forced plan on such a program is only told apart by the words "seeded: forced" in the message.
- **B172-4.** `slots_generations_safe` with the unmodified `-plan=slots` reports `unknown_access` as a violation. The trigger is a value converted with `[]byte("...")`; with `make` the run has no violation. The harness therefore does not count `unknown_access` as catching a fault.

Both err on the safe side, but a report of "violations: N" cannot be read as evidence of a bad plan.

## Does the harness catch faults?

| Fault | How it was injected | Caught by |
|---|---|---|
| Missing alias, incomplete summary | tools built at `c401e17` and `5bbc851` (before #170), checked with the first version of this harness and not repeated | output comparison: `calls_alias9`, `calls_alias66`, `calls_mapkey`, `calls_dupnested`, `typed_mapkey`, `typed_alias9`, `region_mapkey`, `region_alias9`, `slots_mapkey`, `slots_alias9` (the `alias9` and `dupnested` programs of round 3 were run at `c401e17` only). Growth is declined there by its own syntax check |
| Missed retention | 100 hand-written overlays, at least one for each program with storage to keep, except `typed_child_safe`, whose overlay is listed as a wrong instance | output comparison, 100 of 100 |
| Wrong instance | 4 overlays: same line, two invocations, overlapping carve, one record for several live children | output comparison |
| Stale generation | overlay on `id_reenter_safe` | output comparison |
| Missing zeroing or reset, wrong length, wrong panic, slab overflow | 11 overlays | output comparison |
| Early release, plan changed and source identical | `-plan-mutate=early` on `calls_direct_safe` and `region_pair_safe` | native `use_after_free`, `region_access_after_release`; clean without the seed |
| Duplicate release | none: no hook. `cf_release_branch` has two releases on one path in the real plan | the path count in `TestPlansReleaseOncePerPath`. The native run excludes this plan and says so |
| Typed rewrite faults | `-typed-seed` | `force_lifetime`, `no_reset`, `no_buffer_clear` caught. `keep_nil_checked`, `no_field_clear`, `reuse_empty`, `uncapped` are not noticed by these programs |

**Mechanical faults.** The other five directories have no `faults.json`. For them the harness makes a wrong rewrite of each program that must retain, from syntax alone: one buffer or record declared before the loop serves every round, a grown slice starts from the last one, or a slot is written in place (`mechanical.go`). The program still makes the storage with its own `make`, so any length keeps its type, value and panic. It is built and compared like the output of a tool.

| Directory | must retain, fault noticed | shows exactly the recorded `if_reused` | safe programs with the same edit, unchanged | old contents noticed |
|---|--:|--:|--:|--:|
| `challenge172_slots` | 53 of 53 | 53 | 20 of 20 | |
| `challenge172_loops` | 102 of 102 | 87 | 53 of 53 | 16 of 16 |
| `challenge172_generic` | 86 of 86 | 86 | 32 of 32 | |
| `challenge172_names` | 44 of 44 | 43 | 67 of 67 | 68 of 69 |
| `challenge172_unsafe` | 68 of 68 | 68 | 50 of 50 | 31 of 31 |

The safe programs are the control: a difference there would come from the edit. 15 loop programs and one of the names print another wrong output than the recorded one. A program without such evidence fails the run. The ordinary run does this for the programs in the fast subset.

Tools that misbehave are played by shell scripts in `checker_test.go`. None of these is clean:

| Misbehaviour | Recorded as | Test |
|---|---|---|
| the site is never mentioned | incomplete | `TestSilenceIsNotADecline` |
| empty, truncated or `null` report, renamed fields, totals that do not add up, a report about another program | infrastructure failure | `TestMisbehavingToolsAreNotClean`, `TestAlloyBuildMatchesAnalyse` |
| `alloy build` rewrites what `analyse` declined, or something else than it shows | violation | `TestAlloyBuildMatchesAnalyse` |
| only a comment or another statement changed; the retained neighbour changed; a rewrite without an expectation | infrastructure failure, or discrepant where storage must be kept | `TestRewritesAreHeldAgainstTheSyntax` |
| the programs fail together and pass one by one | infrastructure failure, a record of kind `batch` | `TestBatchFailures` |
| the rewritten program never ends, twice, while stock Go does | violation; one slow run is incomplete | `TestMisbehavingToolsAreNotClean` |
| text on stderr before an unchanged panic | violation | `TestStderrBeforeAPanicIsCompared` |
| the report declines a site, or leaves it out, and the emitted source changes its statement | infrastructure failure, or discrepant where storage must be kept | `TestADeclinedSiteIsUnchanged` |
| one of several equal statements changed, and it may be a site of the case | incomplete | `TestAnAmbiguousChangeOfASiteIsKept` |
| a changed file outside the programs that were asked about | infrastructure failure | `TestAChangeOutsideTheProgramsIsNotClean` |
| a native or plan run with an exit status that is no answer, with keys missing, or whose report contradicts its status | infrastructure failure | `TestANativeRunWithoutAnAnswerIsNotClean`, `TestAPlanWithoutAnAnswerIsNotClean` |
| a native run that saw no allocation and no release; a plan without a release on a checked path | no evidence | the same |
| failed build, hang, crash of the tool | infrastructure failure or incomplete | `TestMisbehavingToolsAreNotClean` |

Undoing each fix in a scratch copy made its test fail (19 of 19, and 16 of 16 for `strict_test.go`).

## Blind spots and gaps

- The comparison sees one execution of each program. A wrong rewrite that does not change output, exit status or panic is found only if the site is marked `must_retain`.
- A change that the report does not name is noticed where the statement has `make`, `new`, `&T{}`, `[]T{}` or a conversion to `[]T`, declares a slice without a value, or appends to something else than what it assigns to. A change to any statement is noticed where the report lists a site in it as declined. A silent change to another statement, to a slice whose type has a name, or to a package variable is seen only through the output.
- Memory retention, allocation counts and performance are not measured, so the bound programs show that crossing the bound is not visible, not that the bound is kept. Coverage by attributed bytes, which #172 also asks for, is not measured either.
- No race detector run. Concurrent programs use gates, so only the listed order is tested.
- Four typed faults above go unnoticed here. `TestSeededTypedFaultsAreDetected` in `internal/reuse` covers them.
- 15 retain programs have no partner with the same name: `calls_carried`, `calls_carried_masked`, `calls_mapkey_struct`, `refs_literal`, `refs_opaque`, `slots_history`, `cf_panicheld`, `slots_arrayptr`, `slots_arrayslice`, `slots_snapglobal`, `slots_snapiface`, `slots_snapouter`, `typed_snap`, `refs_unsafestring`, `growth_calleecap` (its pair is `growth_calleelen_safe`).
- No program uses `-trust-io-contract`, `-trust-decoders` or cgo.
- In fast mode, a defect that only alloy has could go unnoticed for the programs marked `golife only`.
- For a case that needs `go test`, only the output is compared. The harness does not check that `alloy test` runs the source that `alloy analyse` shows.
- The mechanical faults show that a program can reveal a reuse of its site. They do not show that every other wrong rewrite of it would be noticed.
- Of two equal statements next to each other the harness cannot tell which one was rewritten. It reports that as incomplete.
- One program can change the answers for others analysed with it. `slots_snapiface_retain` switches off every slot rewrite in the loaded program, and in a shared run it hid both P0s; the positive control exposed that. `sx_stringer_retain` and `sx_writer_retain` do the same to containers of a like shape, and hid four more. These three run alone now, as does any case with the tag `run_alone`. A decline for this reason in a shared run is asked again alone, and large mode runs every program alone.
- The fresh-seed campaign (1500 seeds per profile, owned with #120) has not been run. This corpus does not replace it.

## Hooks wanted from #120

1. `-plan-mutate=duplicate`: release a planned object twice on one path.
2. `-plan-mutate=wrong-instance`: release the object of another call or iteration of the same site.
3. `-plan-mutate=stale-generation`: release or access generation k-1 of a slot, growth buffer or region.
4. `-plan-mutate=drop-alias=<file:line:col>`: remove one alias from a plan, leaving the source unchanged.
5. A summary mutation, for example `-summary-mutate=<function>:<parameter>:not-retained`, honoured by `reuse`, `slots`, `regions` and `appends`.
6. A field in the native report that separates "used after release" from "unknown object" and from the scope-end fallback.
7. Generator profiles for slot containers whose address is stored or that are copied by value; neither P0 is reachable without them.

## Corrections and independence

- `05d9f87` corrects four typed expectations that were wrong about Go: copying a record copies the slice header, so the record may be reused and only the array behind its field must be kept. The expected output did not change. The error was noticed because the tool rewrote three of them.
- `37d8591` adds 37 programs: the retention bounds, 25 safe partners for retain programs, and two more positive control shapes. Their expectations were committed before any Alloy tool was run on them. Afterwards `268f9e4` added one missing entry, the caller's own buffer in `slots_cap1m_safe`: the tool rewrote it and the harness asked for an expectation.
- `bb94a22` makes `typed_child_safe` stricter: its site is in an inner loop whose later rounds overlap the record's use, so it is `must_retain`. It also files `region_append_safe` under bytes, because appending to a member rules out a shared slab. The first version of this page counted it as a region.
- `testdata/challenge172_unsafe`: when the harness first read it, `ux_path_region_dirs_retain` lacked an expectation for the first buffer in each of its four packages, which the tool rewrites. It is used in its own round only and is now `may_reuse` under `also`. `ux_path_loop_in_test_retain` got `accept_unmentioned`. No site, semantic or expected output changed.
- The harness read a renamed grown slice, `alloyGrow = append(alloyGrow, make(...)...)`, as a change of the appended temporary, and reported `ux_growth_len_runeshift_safe` as unexplained. It now compares what is appended.
- With several runs, the stock test of a later run was built with the rewrite, so a difference that shows only there was missed. This concerned large mode for programs with a test. Fixed; `TestALaterStockTestIsStillStock` fails without the fix.
- After `cc901e6` a process listing on the shared machine showed the first author one command line of the #171 session. It held a passage of that team's inventory about the slot analysis. All programs of rounds 1 to 3 were already written and committed. B172-1 and B172-2 had been found, reduced and varied before that. The author of round 4 has seen process names on the shared machine with paths of other sessions, among them fixture names, after `37d8591` was committed, and none of their files.
- A second independent review, made at `8955f8c` on another machine, found that a report could contradict its own output unseen, that a native or plan check passed after a crash, and that directories, gaps and entries on record were not held to a list. `strict_test.go` has a test for each. The change outside the programs was already refused since `36cadea`; it now has a test. The stricter checks changed no expectation, and in wide mode against `8c13d33` they found nothing new: 2404 records, of which 171 are as on record, 18 are accepted gaps and none is `NEW`.
