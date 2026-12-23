# Independent review: #172 comparison harness, 742d33e..643732f (baseline 8c13d337a)

Verdict: ACCEPT WITH FIXES. Reviewer model per context: Opus 5.6 (claude-opus-5-6). Nothing in the worktree was changed.

## Findings
Blocks use as evidence
1. Plain `go test` returns a cached pass after the analyser changes. The test package imports no analyser code and builds tools in a subprocess. In a copy I broke zeroing at internal/reuse/reuse.go:534: `go test` gave `ok (cached)`, `-count=1` gave violations from both tools. Same with edits inside an ALLOY_CHALLENGE_TREE. New file mtimes invalidate it, so a fresh CI checkout is probably safe. Documented commands use -count=1.
2. A site the tool never mentions is verdict `pass`, Clean()=true (harness.go judge, `acceptable` includes `unchanged`). Reproduced on calls_carried_retain with an exit-0 empty report (compiled=not_run), a report about another program, renamed JSON fields, and alloy `{}`/`null`. Only positive controls object.
3. `alloy build` is not tied to `alloy analyse`. Stub whose analyse declines and whose build uses a changed overlay: `declined | pass`. sameBinary is only called when a diff was reported (harness.go judge). The author's stub test covers golife only. Real tools: all 121 undiffed cases per tool had binaries identical to stock, so baseline numbers stand and the check is cheap to add.

Should fix
4. Seeded native evidence is overstated. Without the mutation, calls_carried_retain and calls_carried_masked_retain already report use_after_free x6, so 2 of the "6 of 6" violation checks pass with no seed. All 10 not_clean checks are also already not clean unseeded. Attributable: 4 (calls_direct early, slots_oldreader retire, growth_oldsub retire, region_pair early).
5. Known list matches case+kind+flags only (Known.matches), ignores tool, status, detail, and flags in all-flags mode. A different panic, a growth fault in all-flags mode and a forbidden neighbour rewrite on slots_address_retain were all masked. New cases are not hidden. Without -v the run prints only `ok`, so "NOT A PASS" is invisible in CI. Records stay `discrepant`.
6. A failed batch that passes case by case leaves no trace (Runner.batch). Stub crashing only on the pair: both pass.
7. ALLOY_CHALLENGE_RUN with no match: all green, 0 cases. Deleting a program with its expectation: green, no expected count.
8. `transformed` does not mean the named site was rewritten: trailing comment, or an edit elsewhere, gives transformed/pass. An unlisted site rewritten in a must_retain program gives declined/pass. region_append_safe is counted under regions but is a plain byte reuse; regions is 4 of 11, not 5.
9. emitted_diff is dropped for all 246 transformed passes.

Minor
10. typed_child_safe is may_reuse, but its own `why` says one record cannot stand for all; the definitions make it must_retain for the inner loop.
11. Nothing checks a must_retain -> may_reuse flip, though faults.json has the data. Flipping calls_carried_retain stayed green.
12. stderr before an unchanged panic line is ignored. A hang is incomplete, not a violation (test still fails).

## Attacks handled correctly
Build failure (reported or overlooked), tool hang, tool crash, non-zero exit with report, truncated JSON, `{}`/`null` from golife, claimed rewrite with identical source, alloy build failing or producing no binary, rewritten program hanging, panic text only, exit code only, duplicate case, expectation without program, program without expectation, stale expectation, zero transformations. One program switching slots off for its batch (runAlone entry removed): positive control fails. Tools are rebuilt into a new temp dir each run; only the go test result cache is stale.

## Expectations
165 programs x GOMAXPROCS 1, 2, 4 = 495 stock runs, 0 mismatches. About 160 programs read, including every positive control and every slots, growth, typed and regions program. `semantic` is right except finding 10. 05d9f87 is a correct fix, not a relaxation: the record is dead each round, a copy carries only the slice header, output is unchanged and an injected fault for each of the four still changes it. It was prompted by the tool's output, as its message says. The new must_retain append sites are never reported by the tool, so only output guards them.
Instrumented overlays: reuse really executes in 38 of 41 transformed programs; the other 3 reuse one record unconditionally.

## Independence
No expected value derives from a tool report. Status and eligibility do (findings 2, 3, 8). Contamination by #171 cannot be checked from here.

## Boxes
B1.1 met. B1.2 met by commit order. B1.3 partly (diff missing on passes; verifier coverage for few programs only).
B2 partly: no program passes the 1 MiB region/byte cap or the 32768 typed cap ("capacity overflow"); 39 retain programs have no same-named safe pair. My probes of the region cap and of slot self-input, partial fill and shared slots found no new defect.
B3.1 partly (findings 2, 3). B3.2 partly: only early release changes the plan alone; no duplicate-release hook; wrong instance and stale generation are source overlays; missing alias and incomplete summary come from old tools. B3.3 partly: masking test reports without a seed; id_calls_retain gives the same `incomplete` with and without the seed, so calls are not told apart. B3.4 met.

## Runtime
88 s idle, 129 s with 4 competing busy loops, about 4-5 CPU minutes. No flake in 2 full runs. Fits the 20 minute limit. git status clean.

## Discrepancies
B172-1 and B172-2 reproduced with the documented commands (stock a, rewritten b), same diff as recorded; alloy build -optimise -slots also prints b.

## Not checked
Full mode, -race, claims about c401e17 and 5bbc851, B4, real CI, #171 files.
