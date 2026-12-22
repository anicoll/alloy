# Issue #172: independent check of the baseline

**Two P0 defects are open under `-slots` at `8c13d33`.** In both, `golife reuse -slots` and `alloy build -optimise -slots` silently change what a program prints. [B172-1](discrepancies/B172-1/README.md): a slot address that reaches a load through memory or a callee. [B172-2](discrepancies/B172-2/README.md): a copy of the struct that holds the slots. Seven of the 23 slot programs whose storage must be kept are affected. Both exist at `c401e17` too, so #170 neither caused nor fixed them.

No output change was found for byte reuse, growth, typed reuse or regions in these programs. That is bounded evidence from 165 small programs, not a proof. The harness still needs review by someone other than its author.

## What was run

| Item | Value |
|---|---|
| Revision checked | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, clean checkout |
| Toolchain | go1.27.5 linux/amd64, cgo enabled, no build tags, `GOFLAGS` empty |
| Programs and expectations | `testdata/challenge172`, commits `742d33e`, `770fe7c`, `cc901e6`; one correction, `05d9f87` |
| Harness | `internal/audit/challenge172` |
| Records | [`baseline.jsonl`](baseline.jsonl), 1124 lines |

```sh
# fast: every program, one invocation per flag set and tool
go test -count=1 -v ./internal/audit/challenge172

# large: also every program alone, and with -growth -slots -typed -regions together, 3 runs each (about 13 minutes on the loaded 4-CPU host)
ALLOY_CHALLENGE_FULL=1 go test -count=1 -timeout 60m -v ./internal/audit/challenge172

# another source tree, for example an exact candidate SHA
git worktree add --detach /tmp/cand <sha>
ALLOY_CHALLENGE_TREE=/tmp/cand ALLOY_CHALLENGE_FULL=1 \
  ALLOY_CHALLENGE_BASE=$PWD/docs/research/172/baseline.jsonl ALLOY_CHALLENGE_OUT=/tmp/cand.jsonl \
  go test -count=1 -timeout 60m -v ./internal/audit/challenge172
```

The other variables are described at the top of `challenge_test.go`. `ALLOY_CHALLENGE_BASE` lists every site whose status changed, which is how a loss of eligibility shows.

The ordinary test run does not fail on `known_discrepancies.json`. It logs each entry as "NOT A PASS", and the record's verdict stays `discrepant`. The list is ignored when another tree is checked or with `ALLOY_CHALLENGE_STRICT=1`, so the baseline itself fails there. An entry that stops happening fails the ordinary run until it is removed.

## Rewrites, by strategy

One row per strategy. Each program goes through each tool once in each of three modes (batch, isolated, all flags). All six results were the same for every program, so the counts below are programs.

| Strategy | generated | compiled | eligible | transformed, same as stock | declined | not reported | incomplete | violation | infrastructure failure | positive controls transformed |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| bytes | 86 | 86 | 17 | 17 | 67 | 2 | 0 | 0 | 0 | 5 of 5 |
| growth | 19 | 19 | 5 | 5 | 14 | 0 | 0 | 0 | 0 | 1 of 1 |
| slots | 34 | 34 | 14 | 7 | 20 | 0 | 0 | **7** | 0 | 1 of 1 |
| typed | 15 | 15 | 7 | 7 | 8 | 0 | 0 | 0 | 0 | 1 of 1 |
| regions | 11 | 11 | 5 | 5 | 6 | 0 | 0 | 0 | 0 | 2 of 2 |
| total | 165 | 165 | 48 | 41 | 115 | 2 | 0 | **7** | 0 | 10 of 10 |

Only the 41 programs in the "transformed" column are evidence about a rewrite. A decline is safe and says nothing about equivalence. "Not reported" is `cf_release_single` and `cf_release_branch`, whose allocations are not in a loop. Synchronization programs are all declined, so no rewrite was tested there.

### Safe programs that are declined

33 programs may reuse storage and are not transformed. This is lost opportunity, not a defect.

| Reason the tool gives | Programs |
|---|---|
| the callee may retain | `calls_depth13`, `calls_depth66`, `calls_selfrec`, `calls_mutualrec`, `calls_outparam`, `cf_panicvalue`, `id_calls`, `id_promoted`, `typed_fieldback` (both) |
| goroutine, closure, defer, dynamic call or atomic | `sync_signal`, `sync_token`, `sync_descendant`, `sync_opaque`, `sync_wggo`, `sync_atomic`, `sync_slot`, `cf_defer`, `id_instances` |
| growth syntax check | `growth_oldsub`, `growth_carried`, `growth_overlap`, `growth_stale` |
| slot container | `slots_locked`, `slots_capacity`, `slots_arraycopy` |
| other | `id_invocations`, `id_reenter`, `cf_rangefunc`, `refs_arrayptr`, `typed_child`; `cf_release_single` and `cf_release_branch` are not reported |

`calls_depth13_safe` is the effect summary's 12-round cap (F120-6): a harmless chain is reported as "may retain", with no mention of the limit.

## Native runs and plans

Three separate questions, 21 native runs and 2 plan checks:

| Question | Result |
|---|---|
| Is a seeded wrong plan reported as a use after release? | 6 of 6: early release (bytes, regions), forced plan (bytes, also beside an unrelated `select`), retired slot value, retired growth generation |
| When a reference leaves the variables the tracker follows, is the run never called clean? | 10 of 10. Six also name the use. `id_calls_retain`, `slots_address_retain`, `sync_signal_retain` and `refs_opaque_retain` do not: they are only not clean |
| Does a run without a seeded fault report no violation? | 3 of 5 |
| Does a plan release at most once per path? | 1 of 2; `cf_release_branch` is F120-4, still open |

The two false alarms:

- **B172-3.** `calls_carried_retain` with the unmodified `-plan=reclaim` reports `use_after_free`. The tool declined the site, so nothing planned a release; the tracker falls back to a release at the end of the scope, and the alias `prev` outlives it. `testdata/native_reclaim_carried` does the same. A forced plan on such a program is only told apart by the words "seeded: forced" in the message.
- **B172-4.** `slots_generations_safe` with the unmodified `-plan=slots` reports `unknown_access` as a violation. The trigger is a value converted with `[]byte("...")`; with `make` the run has no violation. The harness therefore does not count `unknown_access` as catching a fault.

Both err on the safe side, but a report of "violations: N" cannot be read as evidence of a bad plan.

## Does the harness catch faults?

| Fault | How it was injected | Caught by |
|---|---|---|
| Missing alias, incomplete summary | tools built at `c401e17` and `5bbc851` (before #170) | output comparison: `calls_alias9`, `calls_alias66`, `calls_mapkey`, `calls_dupnested`, `typed_mapkey`, `typed_alias9`, `region_mapkey`, `region_alias9`, `slots_mapkey`, `slots_alias9` (the `alias9` and `dupnested` programs of round 3 were run at `c401e17` only). Growth is declined there by its own syntax check |
| Missed retention | 95 hand-written overlays, one for each program with storage to keep | output comparison, 95 of 95 |
| Wrong instance | 4 overlays: same line, two invocations, overlapping carve, one record for several live children | output comparison |
| Stale generation | overlay on `id_reenter_safe` | output comparison |
| Missing zeroing or reset, wrong length, wrong panic, slab overflow | 11 overlays | output comparison |
| Early release, plan changed and source identical | `-plan-mutate=early` on `calls_direct_safe` and `region_pair_safe` | native `use_after_free`, `region_access_after_release` |
| Duplicate release | none: no hook. `cf_release_branch` has two releases on one path in the real plan | the path count in `TestPlansReleaseOncePerPath`. The native run excludes this plan and says so |
| Typed rewrite faults | `-typed-seed` | `force_lifetime`, `no_reset`, `no_buffer_clear` caught. `keep_nil_checked`, `no_field_clear`, `reuse_empty`, `uncapped` are not noticed by these programs |
| Failed build, hang, crash, empty or false report, no transformation, stale expectation | stub tools and an altered expectation | `TestMisbehavingToolsAreNotClean`, `TestStockMismatchIsNotAViolation`: never clean |

## Blind spots and gaps

- The comparison sees one execution of each program. A wrong rewrite that does not change output, exit status or panic is found only if the site is marked `must_retain`.
- Memory retention, allocation counts and performance are not measured. Coverage by attributed bytes, which #172 also asks for, is not measured either.
- No race detector run. Concurrent programs use gates, so only the listed order is tested.
- Four typed faults above go unnoticed here. `TestSeededTypedFaultsAreDetected` in `internal/reuse` covers them.
- Positive controls are thin for growth, slots and typed: one each.
- No program uses `-trust-io-contract`, `-trust-decoders`, cgo, reflection or build tags.
- One program can change the answers for others analysed with it. `slots_snapiface_retain` switches off every slot rewrite in the loaded program, and in a shared run it hid both P0s; the positive control exposed that. It runs alone now, and the large mode runs every program alone. Use the large mode for a verdict on a candidate.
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
- After `cc901e6` a process listing on the shared machine showed the author one command line of the #171 session. It held a passage of that team's inventory about the slot analysis. All programs and expectations were already written and committed, and none was added or changed afterwards. B172-1 and B172-2 had been found, reduced and varied before that.
