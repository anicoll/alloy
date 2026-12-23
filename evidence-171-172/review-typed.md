ACCEPT WITH FIXES

Reviewed: 6b43829 and 23417c5 (origin/work/171-typed, parent 27bba76), compared with main 8c13d33.
The commits only take eligibility away: no site is newly rewritten anywhere I looked. Within pointers that the analysis can see, I could not break `loaded_value_is_not_the_storage`. It does not hold as written, because a pointer that goes through `uintptr` arithmetic is lost without a fact (F1). F1 is a silent output change, in plain `-typed` and also with DEFAULT flags. It is also on main, so these commits did not introduce it. Fix F1 before this SHA is pinned. F2 to F5 can follow.

## F1 (P0, already on main, new to the known list): a reference converted to uintptr is dropped without a fact

`flow.step` (internal/flow/trace.go) follows `*ssa.Convert` to the uintptr value, and then ignores it at `*ssa.BinOp` ("scalar use"). The pointer converted back is not tracked. The effect summaries use the same walk, so `iterlife` and the shared decision both see a callee that keeps nothing. The programs use pattern (3) of package unsafe, one expression, and `go vet` accepts them.

results.md, step 4, "Why that is sound", lists every way out as a fact of its own. This one is not. docs/audit/transformations.md:119 says that `uintptr(unsafe.Pointer(r))` is declined. That is true only in the loop itself (`alias_converted`), not in a callee.

    type rec struct { name string; n int }
    var kept []*int
    func count(r *rec) *int { return (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(r)) + unsafe.Offsetof(r.n))) }
    func main() {
        for i := range 3 { r := &rec{name: "a", n: i}; kept = append(kept, count(r)) }
        for _, p := range kept { fmt.Print(*p, " ") }
    }

| Directory in review-typed/ | Flags | Stock | Rewritten, 23417c5 and 8c13d33 |
|---|---|---|---|
| uintptr_record (above) | `-typed` | `0 1 2` | `0 0 0` |
| uintptr_slice (`make([]el, n)`, `&b[0]` plus Sizeof) | `-typed` | `0 1 2` | `0 0 0` |
| uintptr_bytes_default (`&b[0]` plus 1) | none | `0 1 2` | `2 2 2` |
| uintptr_align_default (`(p + 63) &^ 63`, aligning a buffer) | none | `0 1 2` | `2 2 2` |
| uintptr_regions | `-regions -stack-filter=false` | `0 1 2 9` | `0 0 2 9` |

`-growth` declines its version (`callee second may retain the buffer`).

Command, for each directory D (its cmd.txt has the flags):

    golife reuse -dir D/src -out D/overlay <flags> .
    cd D/src && go run . ; go run -overlay D/overlay/overlay.json .

Fix that I tried: a blocker in `flow.step` when a tracked value is converted to uintptr (review-typed/suggested-uintptr-fix.patch, 3 lines). All five programs then print what stock prints, `typed_loaded` keeps its 4 rewrites, and the tests of flow, effects, ownership, iterlife and loopown pass. I did not run the rest of the suite or the fixture comparison with it. Add a fixture for each strategy and correct the soundness paragraph.

## F2 (known causes, still open with -typed)

Not new. I list them because results.md step 4 calls the generic case closed.
- typefor_typed: `Log[[2]int]` is named only in `reflect.TypeFor`, and its method is called by reflection. `-typed`: stock `1 3 / 1 3`, rewritten `1 3 / 0 0`. Same cause as the known g_typefor. With `reflect.TypeOf(holder{}).Field(0).Type` it declines correctly.
- line_unreached_typed: two loops on one `//line` position, one of them reached only through an interface. `-typed`: stock `0 1 2 [[0] [1] [2]]`, rewritten `0 0 0 [[0] [1] [2]]`. Same cause as the known ty_line. If both loops are analysed, the new code declines (`ambiguous_allocation_identity`), and main does not.

## F3 (medium, no wrong output today): the check of instantiations can take two types for one

loopown/instances.go keys a local type by name and source position. A type declared inside a generic function is another type in each instantiation, at one position. In latent_local_type_key, `sink[L]` with L from `job[*[4]byte]` keeps the buffer and is reached only through an interface. `sink[L]` with L from `job[[4]byte]` is analysed, so the other one is not reported missing: the record for main.go:33 says `authorise` with no blockers.
Only the re-entry check stops the rewrite (`retained_across_unproven_call: a dynamic call`). I found no program that gets past it, because behaviour that depends on such a type needs a method call through a type parameter. Fix: add the type arguments of the enclosing function to the key.
Command: `golife reuse -dir src -out O -decisions decisions.jsonl .`

## F4 (low, no wrong output today): FieldArrays misses fields used through a converted pointer

`Set.FieldArrays` looks only at values whose type is identical to the record's pointer. After `type recp *rec` or `type rec2 rec`, these all leave `xs` authorised: `recp(r).xs = slices[0]`, `slices = append(slices, recp(r).xs)`, `slices = append(slices, (*rec2)(r).xs)`. The three cases in latent_field_array_conversion/loaded_test.patch fail in `TestFieldArrays` (`got "xs ys", want "ys"`).
`retainableFields` refuses such records, and no command keeps an array today, because every decoder is `retained_across_unproven_call`. But the design makes this the authoritative answer, and `-decisions` prints it. Fix: decline when the record's pointer changes type.

## F5 (low): tests
- No test that I ran covers the wire from `Keepable` to the backend: ignoring it in reuse/typed.go passes the ownership tests, TestLoopReuseOwnership* and the default TestEnforcement. I did not run internal/reuse against that mutant.
- The existing case `typed_kept_field` passes for another reason than before. The record's own decision now authorises, and the `store_escape` that the test asks for comes from the new `keep-field-array:Xs` record. results.md says so. The test should name the operation it means.

## Answers

1. **The rule.** It is stated in internal/ownership/loaded.go:12-26, results.md step 4 "The rule", and design.md section 5. Sound for references that stay pointers; F1 is the exception. My programs covered: the record or an interior pointer stored in itself, a child, an embedded struct, a slice, map or interface field; pointers to pointers; local cells; structs, arrays and tuples that carry the pointer; method values; closures; generic setters; whole-record assignment; slices of arrays. Every real reference declined.
2. **Newly accepted: 0.**

| Compared with 8c13d33, stack filter off | Sites | Rewritten by both | Newly declined | Newly accepted |
|---|---|---|---|---|
| 381 package directories of testdata and bench, `-typed` | 295 | 74 | 8 | 0 |
| the same, with -growth -regions and both trust flags | 318 | 83 | 9 | 0 |
| 120 generated programs (seed 321987) | | 132 | 2 | 0 |

   Of the 8, 3 are the typed defects the author names; the other 5 are bytes or regions sites declined by earlier commits. The ninth is a growth site, also from earlier commits.
3. **Fresh programs.** 57 programs, most with several loops. 16 of them change output on main under `-typed` and print the same as stock here. Here 9 still differ: 7 through uintptr and the 2 of F2. One loop among the 7 (c08_unsafe f3) hides a pointer in a way unsafe does not allow, and I do not count it.
4. **Generated corpus.** 0 divergences and 0 errors in 480 programs: seeds 4711, 58213, 730021 and 321987, profiles typed, typedslices, generics, 40 each. For 321987 GOLIFE_BIN was a wrapper that ran 23417c5 and 8c13d33 on the same input.
5. **Tests.** They fail without the change. Typed not enforced: 3 fixtures of TestLoopReuseOwnershipDeclines fail. I tried 11 mutants and 9 were caught. The survivors are `Keepable` ignored (F5) and dropping `slot != f.value` in storedInside, which I believe changes nothing. No assertion was removed. The baseline list only gains lines; the two in older fixtures (typed_reuse:81, native_typed_ok:31) are rewritten on main as well.

## What I ran
- golife built from 8c13d33, 23417c5 and the trial tree. go1.27.5, linux/amd64.
- The 57 programs (review-typed/programs, with run.py) with `-typed -typed-escape=false` on both revisions. On 23417c5 also with plain `-typed`, and with -typed -growth -regions -trust-io-contract -trust-decoders -typed-escape=false.
- The comparison, corpus and mutants above. Mutants and the trial fix ran in copies outside the worktree, without bench/holdout-v2. Mutants were run against internal/ownership, then TestLoopReuseOwnership*, then the default TestEnforcement.
- The worktree is clean at 23417c5. Nothing was pushed or posted.

## What I did not check
- The full test suite, TestEnforcement with ALLOY_OWNERSHIP_ALL=1, the internal/reuse tests, and analysis cost. The machine was at a load of 20 to 60.
- Kept field arrays end to end: no command reaches them.
- cgo, assembly, other GOOS or build tags, overlays used for another main package, the race detector.
- -slots, and the author's own 128 programs.
- Each trust flag on its own with -typed; I ran them together.
- bench/holdout-v2 was not touched.
