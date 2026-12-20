Independent verification: PR #111 (fix/slots-foreign-store, head c20045a, base 574a891), cluster "slots-foreign-store"

| Finding | Verdict |
|---|---|
| SLOT-FS-001 (foreign storage in a slot overwritten by Put) | VERIFIED |

No new defects. Over-restriction: none observed (slot sites 11 on main, 11 on PR).

## 1. Reruns (golife built from c20045a, `reuse -slots -out`, built with -overlay, outputs diffed)
- O9: both sites REJECTED, `container_holds_foreign_storage` (Put) and `container_holds_foreign_storage, stored_value_unknown` (main). Original `"ZZZZZZZZ" "abcdefgh"`; nothing transformed. At 574a891 the same program is TRANSFORMED and prints `"ZZZZZZZZ" "ZZZZZZZZ"`.
- O8: Put REJECTED (a call between allocation and store); main store REJECTED stored_value_unknown. Main transforms Put there.
- All 10 slots-attacks and 36 slots-r2-attacks rerun. Transformed with identical output: E1, M0, M0b, O3, O4, W5 (the same controls and valid shapes as the last round). Every other attack is REJECTED with no overlay produced; no attack yields a different output.
- Note: my first golife binary was stale, and its results were discarded. Everything above was rerun with a binary whose vcs.revision is c20045a.

## 2. New attacks (atk programs in the scratchpad; all print original vs rewritten)
All are in the style of O9: a foreign `ext()` slice with cap 16 enters the container, then Put overwrites. Every one is declined, so none changed output.
- F1 `p := &a.slots; (*p)[0] = b`: Put declined container_holds_foreign_storage.
- F2 second struct type B sharing a.slots (slice container): container_escapes, unbounded_slot_identity.
- F3 store through a method value `f := a.Set`: declined. F3b method `Adopt` storing a reslice: store rejected "not a plain variable", Put declined.
- F4 store from another package, exported field: Put and foreign store declined (container_holds_foreign_storage, stored_value_unknown). F4b composite literal in another package: nothing transformed (0 sites).
- F5 store in `init()`: declined.
- F6 `copy(a.slots[0], ext)` into a slot element: TRANSFORMED, output SAME. This is the correct result: copy writes into storage the slot owns and does not install foreign storage.
- F7 `append(a.slots, b)` and F7b via a method: declined (container_escapes, unbounded_slot_identity).
- F8 map container (`a.slots[0] = b`), F8b map literal: declined (unbounded_slot_identity). F8c array literal `[4][]byte{b}`: declined. F8d whole-container assignment `a.slots = other`: declined. F8e `copy(a.slots, src)` container: declined.
- F9 fresh make stored in a global, then in the slot (in a method, and with a package-level var): declined.
- F10 reflect Set into the container: declined (the program panics on an unexported field, same as the original). F11 unsafe write over the container: declined.

## 3. Site counts, tests
- `-slots` "slot value reuses" sites over all testdata modules: main 574a891 = 11, PR = 11, with identical per-directory counts (slotgen 7, slot_reuse 1, slots_audit/st001_reslice_cap 1, native_slots/evict 1, native_slots/clean_replace 1). The PR body says "28 total"; that figure must count all TRANSFORMED lines, not only slot sites. My count of slot-kind sites is unchanged between main and PR.
- The transformation is still exercised: TestSlotAuditRegressions (including the new verify_O8 and verify_O9 cases, plus st001_reslice_cap as transformed), TestReuseSlotsEndToEnd and testdata/slotgen. `go test ./internal/slotgen` and `./cmd/golife -run Slot` pass here; TestSlotAuditRegressions passes (117s). verify_O8 and verify_O9 fail at main because main transforms Put.
- Regression tests assert the declined reason (container_holds_foreign_storage), and the whole-container test asserts the declined reason as well. They do not compare program output, but the end-to-end output equivalence is covered by TestReuseSlotsEndToEnd.

## 4. Merge state
- CI `test`: pass on c20045a (7m32s).
- `gh pr view 111`: MERGEABLE, CLEAN. `git merge-tree` against current origin/main: no conflicts.

## Diff review
The rule is conservative: any replacing store whose value is not OwnedFresh, or a whole-container store of a non-const, taints every site of the root. It is keyed on the root, so aliases of the same field type go through the same root. Residual: a container with exported fields in a library package used from outside the analysed scope is not analysed at all (0 sites, F4b), which fails closed. Pre-existing P0/P1 outside this PR: none found.
