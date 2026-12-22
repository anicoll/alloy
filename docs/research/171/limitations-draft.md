# Issue #171: text for LIMITATIONS.md, sections 9 to 15

A draft for the owner of `LIMITATIONS.md`. Each part says where it goes.

## Section 9, new subsection "9.2 The shared ownership decision (#171)"

> A site is rewritten only if two things agree: the strategy's own checks, and one
> ownership decision that all strategies share (`internal/ownership`). The decision
> collects what may still reach the storage, from the deep flow trace and the callee
> summaries. Each such fact blocks unless a proof listed for that strategy discharges it
> at that instruction. A fact that no one listed blocks. An obligation that a strategy
> does not settle is open, not assumed. `golife reuse -decisions=FILE` writes the records.
>
> What a strategy has to show is in `docs/research/171/decision-table.md`.
>
> The decision is as good as the trace. It does not see code that is not loaded, except
> where a rule names that case, and it does not replace the checks on capacity, nil-ness,
> overlap and order, which each strategy still answers for.
>
> A loop in a generic function is rewritten only if every instantiation that can run was
> analysed. It declines when one is reached only through an interface, reflection or a
> method value (`instantiation_not_analysed`), when the function is in a library and no
> program that uses it is loaded (`callers_not_analysed`), and when a test file uses
> another one (`test_files_not_analysed`). So `alloy test ./lib` rewrites less than
> `alloy test ./...`.

## Section 9.1, the list item on `cmd/alloy`

Replace "its `-typed`, `-growth`, `-slots` and `-regions` flags enable only the supported
shapes above" with:

> its `-typed`, `-growth` and `-regions` flags enable only the supported shapes above,
> `-slots` is switched off (§14.2)

## Section 11.1

Add after "The backend never trusts a plan for transformation semantics.":

> A plan is made eligible only with the shared ownership decision (§9.2). Its declines
> name the open facts, for example `callee_retains` or `store_escape`.

## Section 12.5

> Every member of a cohort needs the shared ownership decision (§9.2). One open member
> declines the cohort; the others may still get a buffer each, if their own plans allow
> it. A single region is reported and never rewritten.

## Section 13

> Growth reuse replaces the appends `x = append(x, ...)` of one variable. Another append
> to the same buffer that the rewrite does not replace declines the site
> (`append_outside_rewrite`), and so does an open fact of the shared decision (§9.2).

## Section 14, first paragraph

Replace "the rewrite is `golife reuse -slots` (§14.2), which keeps the collector and frees
nothing" with "the rewrite (§14.2) is switched off".

## Section 14.2, replaces the heading and goes before the present text

> ### 14.2 Per-slot reuse (`-slots`): switched off
>
> **`-slots` rewrites nothing.** Five review rounds each found valid programs whose output
> it changed, with a new cause every time, and `docs/audit/decision.md` §6 stops a flag in
> that case. `golife reuse` and `alloy` accept the flag, decline every slot store as
> `strategy_disabled`, and say so on stderr, in the JSON report and in the decision record.
> The exit status and the other strategies do not change. `golife slots` still reports what
> the analysis finds; "eligible" there is not a statement that a rewrite is safe.
>
> `ALLOY_UNSAFE_SLOTS=1` turns the rewrite on for verification. Do not use its output.
> The rest of this section describes that code.

Add to the description of the code:

> Between the allocation and the store only a `copy` into the new value is allowed
> (`slot_may_move`). Files with a `//line` directive decline (`line_directive`). Any use of
> package `unsafe` in the analysed packages, functions included, declines
> (`holder_reaches_reflect_or_unsafe`). Test files count, and so do functions that nothing
> calls. A container in a library declines unless a program that uses it is loaded.

## Section 15

> - **Shared decision.** A record is reused only with the shared ownership decision
>   (§9.2). A reference to the record that is stored in memory reached from the record,
>   as in `r.next = r` or `r.child.parent = r`, also in a callee, declines it
>   (`stored_in_followed_memory`), even if nothing outlives the iteration. Keeping a child
>   of the record is allowed. The array of a slice field is kept only if a decision of its
>   own authorises that.
