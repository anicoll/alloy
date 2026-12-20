Independent verification: PR #110 (fix/sync-model, head da4893d), cluster sync-model

| Finding | Verdict |
|---|---|
| CC-001 / CC-002 | VERIFIED |
| CC-010 | VERIFIED |
| ARCH-002 | VERIFIED |
| FM-003 / FM-004 | VERIFIED (covered by the differential: 0 spurious, 0 missed; no separate probe written) |
| VER-002 | VERIFIED (same basis) |

Original reproducers (golife analyse, main -> PR): CC-001, CC-002, REPRO-CC-001 and REPRO-CC-002 went from a candidate on main to no candidate. CC-010 (REPRO-CC-010 and the cap0 variant) went from candidate to unknown/model_violation at both allocation sites. REPRO-ARCH-002: on main MaxAlloc=1 reports sound=true complete=true; on the PR it reports sound=false complete=false, and MaxSteps=12 is reported incomplete.

Formal differential (100k programs each, run by me, harness from origin/audit/formal-model):
- main seed 11: refUnsafe 3972, incomplete 8676, missed 0, spurious 2077. Seed 13: incomplete 8672, missed 0, spurious 2084.
- PR seed 11: incomplete 108, missed 0, spurious 0. Seed 13: incomplete 103, missed 0, spurious 0.
- Residual: the harness only generates channels with cap 1, so the unbuffered rendezvous is not covered by it. The remaining ~0.1% incomplete is reported honestly through Verdict.Truncated (fails closed).

Join attacks (23 variants, candidate/not at main vs PR):
- Accepted at both, which is correct: defer wg.Done() (defer_ok), and Done deferred after an access with more accesses after the defer registration (defer_registered_late, sound because the deferred Done runs at return).
- Goexit after deferred Done: candidate on main, declined on PR. Recursive child: candidate on main, declined on PR.
- Declined at both (fail closed): Done in a closure, deferred closure Done, by-value WaitGroup, embedded WaitGroup, child-issued Add, wg.Go, grandchild after Done, panic with recover, loop spawn, two go statements, branch Done, Done through a helper, deferred access registered before the Done defer.
- No false clean found.

Model attacks: an unbuffered multi-sender with WaitGroup stays model_checked. A goroutine blocked forever while main exits (blockforever) is model_checked with no violation, so there is no false deadlock. The deadlock violation is recorded only by Verify, and applyModelCheck downgrades a candidate only from shadow violations. It therefore cannot turn a correct candidate into unknown; the effect is limited to Sound=false (status model_unsupported). close, select and the handshake variants are unchanged against main (declined or model_unsupported at both).

Over-restriction: golife analyse on all 18 testdata/waitgroup_* and channel_* fixtures, main vs PR. Positive controls waitgroup_joined and waitgroup_deferred_done keep the same decision (candidate, model_unsupported). Sites whose decision changed:
- waitgroup_parent_done:12 (candidate -> unknown): the Done is on the parent, a true unsoundness removed.
- waitgroup_partial_done:16 and waitgroup_partial_done_single:18 (candidate -> unknown): Done is not on every path.
- channel_unbuffered_handshake:16 and :21 (candidate -> unknown/model_violation): a real use-after-release and a release with an alias in a program that signals Done from the parent. Those are the intended catches.
- Other changes are only verification-detail text (not_modelled -> model_unsupported) on already-unknown sites.
No previously valid site declined.

Tests: go test of internal/check, internal/model/..., internal/lifetime passes on the PR. At main, the new check tests (ParentDone, EarlyDoneOnOtherGoroutine, DoneOnSomePaths) fail, and the model and frontend tests do not build because they need the new API. The tests assert decisions, not implementation.

Code read: the exactly-once dataflow, loop and goCount checks and exitsOnlyByReturn fail closed. Known gap: a recursive callee not at the top of the child is only caught for direct recursion (callClosure(g, callee)[fn] from fn itself, f == fn); mutual recursion through a helper is not caught (not exercised, low risk as the helper's Done count is still checked).

New defects: none.
CI test: pass on da4893d. Mergeable state was UNKNOWN when queried; re-check before merging.
