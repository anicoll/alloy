ACCEPT WITH FIXES

Reviewed: `45b8ec8..8955f8c` (work/172-harness-3), detached at `/home/claude/wt/revh`. I read no `work/171-*` or `integration/*` branch, no `internal/ownership`, `internal/loopown` or `docs/research/171`. golife came from this worktree.

Short answers:

1. **Can it call anything clean wrongly?** Yes, in four narrow ways. M1 and M3 need a tool whose report does not match its own output, M2 needs a native run that crashes (all three shown with stub tools), and L1 needs a program directory laid out unusually. None is happening in the corpus today, as far as I could measure. Every ordinary failure I tried was caught.
2. **Is any expectation relaxed?** The three `may_reuse` additions are truly safe. The eight `accept_unmentioned` markers are the only relaxation made after a run. They are disclosed, but nothing ever retires them (L2).
3. **Does the known list hide anything?** I found nothing. A fixed program forces its entry out, and a different failure in a listed program fails the run.
4. **Is fast mode fit for CI?** Correct and safe against stale passes, but the 2-minute target is not shown. I measured about 395 CPU seconds, not the documented 275 (M4).
5. **Do the positive controls control?** Yes. A decline-everything tool fails in all 10 tool/strategy pairs.

M1 and M2 should be fixed before this is the gate for a candidate. The rest can follow.

## Findings

### Medium

**M1. A rewrite of a growth buffer that the tool reports as declined is clean, if another site in the program is honestly reported.**
`judge` (harness.go:1186, 1228 to 1234; `allocates` in syntax.go:89) flags an unreported change only when the statement `allocates`, meaning `make`, `new` or `&T{}`. `var b []byte` and `append` do not count. It also never compares a site the tool lists as declined with the emitted source, unless that site is in `expectations.json`.

Repro: a program with growth buffers `outer` and `inner` in one loop and an expectation for `outer` only. The stub overlay changes both.

    inner growth rewritten, not reported          clean=true status=transformed verdict=pass
    inner growth rewritten, reported as DECLINED  clean=true status=transformed verdict=pass

A second variant hits a `must_retain` target. If the target is `var b []byte` next to an equal `var b []byte`, the change is "ambiguous", and ambiguous changes are dropped when the statement does not `allocate`:

    retained growth target rewritten, equal neighbour   clean=true status=declined verdict=pass

Exposure today: small. I replaced the statement of each of the 504 expected sites, one at a time: all 504 were located, none ambiguous. A syntactic scan found five `x := append(...)` statements in loops with no expectation: `sync_atomic_safe:29`, `refs_closure_safe:27`, `lx_g_twoappends_retain:15` and `:16`, `lx_r_appendpast_safe:19`. The docs do admit that silent changes outside `make`/`new`/`&T{}` are seen only through output. They do not say that this includes a site the report calls declined.

Fix: (a) a site reported as not rewritten whose statement changed is `unexplained`; (b) count a declaration of a nil slice, `[]T{}` and `append` to a new variable as allocating; (c) put an ambiguous change into `unclear` whenever its span is the target or an `also` site, allocating or not. I did not check whether (a) or (b) raises alarms at the baseline.

**M2. Native and plan checks pass when golife crashes.**
`native` (harness.go:1511, 1567 to 1570) folds the exit status into `complete`, and `no_violation` accepts an incomplete run. `not_clean` accepts anything that is not clean, including a run that saw nothing. `Plans` (harness.go:1591) ignores the exit status.

    native, tool exits 2, want no_violation   clean=true status=incomplete verdict=pass
    native, tool exits 2, want not_clean      clean=true status=incomplete verdict=pass
    native, nothing seen, want not_clean      clean=true status=incomplete verdict=pass
    plan, renamed releases, exit 2            clean=true status=declined   verdict=pass

This contradicts the package's own rule that an incomplete result is no evidence. The four `violation` checks still fail if the tracker is dead everywhere, so a total outage shows; a crash on one program does not. The plan check is protected against a renamed `releases` field only while `cf_release_branch` is on the known list.

Fix: for `no_violation` require result `clean`; for `not_clean` require at least one observed allocation or release and an exit status golife documents for an incomplete run or a violation; for plans require exit 0 and a present `releases` key. This should cost nothing today: in `baseline.jsonl` all 3 passing `no_violation` checks are `unchanged` (clean), and all 10 `not_clean` checks saw allocations.

**M3. A changed file that belongs to no program is ignored when a program in the batch has an honest rewrite.**
`changes` (harness.go:1337) keeps only files under `<case>/`. Without a claimed rewrite, the byte comparison with the stock program catches a foreign change. With one, nothing does.

    shared package rewritten, not reported    clean=true status=transformed verdict=pass

Exposure today: none in the corpus. Every helper package lies inside its program's directory. It would matter for a tool that edits a dependency.
Fix: in `batch`, any key of `o.diffs` outside the directories of `b.cases` is an infrastructure failure.

**M4. The cost of fast mode is understated and the 2-minute target is not demonstrated.**

| Run (`go test -count=1`, warm build cache) | Load average (1 min) | Wall | CPU (user + sys) |
|---|---|--:|--:|
| 1 | 1.3 at the start, 27.5 at the end | 307 s | 393 s |
| 2 | 62 at the start, 40 at the end | 554 s | 400 s |

The document says about 275 CPU seconds and "at least 70 seconds on 4 CPUs". From my numbers the floor is about 98 to 100 s with perfect parallelism, which the run does not have, because its tests run one after another. Contention can inflate CPU time, so an idle machine may do better. I never had an idle machine, so I can neither confirm nor rule out 2 minutes.
Run 2 split: rewrites 332 s, native checks 105 s, typed seeds 43 s, stub tests, faults and plans about 70 s.
Consequence: with the default `go test` timeout of 10 minutes all work ends at 9 minutes. Run 2 took 9 min 12 s, so a plain `go test ./...` on a machine this busy is at the edge of failing as incomplete. That is a false alarm, never a false pass. CI uses `-timeout 20m` and is not affected.
Fix: correct the numbers, and take the wall time from one real CI run before promising 2 minutes. If it is too slow, the native checks are the first place to look.

### Low

**L1. A program directory without a top-level `main.go` is not noticed.** `TestExpectationsAreWellFormed` (challenge_test.go:612) looks only for `<dir>/main.go`. Adding `new_safe/prog.go` or `new_safe/cmd/main.go` with no expectation gave `PASS`; `new_safe/main.go` failed as it should.
Fix: every subdirectory must be a case ID.

**L2. `accept_unmentioned` never expires.** Unlike a known-defects entry, a marker whose gap has closed is not reported, so a later return to silence would be tolerated again. Stub run: `gap closed, marker still there: clean=true accepted="" announced []`.
All eight are needed today: golife lists no site at all in those programs. Five of the eight are `must_retain`. The marker is accepted only for a byte-identical stock program, so it cannot hide a rewrite.
Fix: fail when a case has the marker and the tools list the site.

**L3. The known list is not pinned.** Adding an entry for `slots_mapkey_retain` passed `TestCasesArePinned`, because that program already has a `defect` line in `fast.txt`. A regression could be put "on record" in the same change that causes it. A reviewer would see it in the diff.
Fix: pin case, kind, flags and report of each entry.

**L4. 319 of 430 programs are run by nothing automatic.** `ci.yml` runs fast mode only, and there is no scheduled or manual large run. The document does say to use large mode for a verdict on a candidate.
Fix: a scheduled or manually started job with `ALLOY_CHALLENGE_RUN=.`.

**L5. A candidate tree can only be red until every entry is fixed.** `ALLOY_CHALLENGE_TREE` forces strict mode, which also skips `TestOpenDiscrepancies`. That is honest, but the output does not separate "still the recorded defect" from "a new failure". Whoever gives the verdict must compare by hand.
Fix: keep failing, and add "as on record" or "NEW" to each line.

## Question by question

**1. Attempts that were caught.** The branch's own stub tests cover crash, nonzero exit with a report, hang, deadlock, empty or `null` or renamed report, claimed but not emitted, emitted but not claimed, stderr-only difference, `alloy build` differing from `analyse`, and one unparsable program in a batch. I read them and they pass.

My own tampering, static checks only:

| Change | Result |
|---|---|
| program text changed; program renamed; `main.go` without an expectation | fails |
| pin file deleted; challenge directory deleted or renamed | fails |
| `must_retain` flipped to `may_reuse` | fails twice (pin, and contradiction with its fault) |
| `acceptable` widened; line dropped from `fast.txt` | fails |
| directory, its pins and its `fast.txt` lines all deleted together | passes; needs three visible deletions, so I don't count it |

`t.Skip`: `-short` skips all program runs. CI does not use it.

Batching: one program can switch off a strategy for others, and the retry keys on one literal reason string. I ran 194 programs alone (the batchable slot programs plus the batchable fast ones) and compared site, decision and reason with the full batch and the fast batch, golife only: 0 differences. A tool with a new wording for such a program-wide reason would not trigger the retry. Large mode covers that.

**2. Expectations.** I compared every field of every case across all commits that touch the three files. In this range only these changed:

- three `may_reuse` entries (`lx_g_nestedloop_safe:12`, `lx_r_outerlive_safe:29` and `:30`)
- `accept_unmentioned` on nine cases, one of them (`lx_r_conditional_retain`) withdrawn again and put on record as B172-8

No program, site, semantic, `acceptable` list or expected output changed. `faults.json` is untouched.

The three additions, from the program text: `append(outer, inner...)` copies the bytes and nothing looks at `inner` for nil; `x` and `y` are filled completely by `fill`, then only summed. By hand, with storage pre-filled with `0xEE`/`0xDD` and never zeroed:

| Forced rewrite | Output |
|---|---|
| `inner` reuses one dirty array for the whole run; also `outer` from a second one | same as stock |
| `x`, `y` reuse dirty arrays; also `a`, `b` | same as stock |
| BAD: `inner` shares the array of `outer` | `ca\|c\|`, `fed\|`, `jhih\|j\|` instead of `ba\|c\|`, `fed\|`, `g\|ih\|j\|` |
| BAD: `x`, `y` carved from the slab of `a`, `b` | `a` and `b` print garbage |
| BAD: `x` and `y` overlap | 168, 192, 216 instead of 108, 165, 222 |

So reuse is safe, and the programs do show a wrong one. The real golife rewrite keeps the storage separate.

Wider check: I hoisted the storage of the simple `make([]byte, n)` sites in the first and loops directories into one global. 81 of 85 `may_reuse` programs were unchanged. The other four re-enter the function or run it twice, where a single global is not a valid rewrite. 102 of 107 `must_retain` programs changed. The other five are region programs, where I moved only the one listed buffer; I did not look into them further.

**3. Known list.** Mutated analysers in a scratch clone, run without `-count=1`, on six programs:

| Mutant | Result |
|---|---|
| none | passes |
| declines everything | fails: all 10 tool/strategy pairs "transformed nothing", and the entry "differs, correct or remove it" |
| declines slots only | fails the same way for slots |
| fixes only `slots_address_retain` | `TestOpenDiscrepancies` fails until the entry is removed; everything else passes |
| `slots_address_retain` wrong in a new way | fails in three tests |

An entry matches on tool, flags, status, verdict, the full detail text and the observed output. New stderr text in a listed program was not covered either. In the slots directory, the recorded output of all six entries that have an `if_reused` equals that hand-measured value.
Fast mode checks the entries only under their own flags. The all-flags half is checked in large mode.

**4. Cache.** Without `-count=1`: a second identical run is `(cached)`. Every mutation of `internal/reuse` caused a real run, and so did a change to a challenge program's `main_test.go`. I found no stale pass. `TREE`, `ROOTS`, `OUT` and `BASE` are refused without an explicit `-count` (read in the code and its unit test, not run by hand).

**5. Positive controls.** See the "declines everything" row. The controls also fail if a strategy other than the expected one did the rewrite.

## What I ran

- `go vet` on the package, and the whole package in fast mode twice (both pass, timings above)
- 4 mutants of the analyser and an unmutated control, 14 tampering experiments, and stub attacks for M1 to M3 and L2, in a scratch clone (`/tmp/rh3/c`)
- the 504-site check, the 194-program batch comparison, and the hand-forced reuse programs
- golife on the eight `accept_unmentioned` programs

The review worktree is clean at `8955f8c`. Nothing was pushed, posted or sent. `bench/holdout-v2` was not touched.

## Not checked

- Large mode, and `ALLOY_CHALLENGE_RUN=.` over all 430 programs
- Fast mode on an idle machine or in real CI, and with a cold build cache
- `ALLOY_CHALLENGE_TREE` with another tree
- Batch against alone for `alloy`, and for non-slot programs outside the fast subset
- The `if_reused` outputs of the slots directory beyond the six above. For loops, 39 of the 54 I could compare equalled my cruder rewrite; I did not chase the other 15
- The expectations written before this range, beyond the hoisting check
- The claim that undoing each fix breaks its test ("19 of 19")
- Whether `alloy test` runs the source that `alloy analyse` shows; the document already lists this as a gap
