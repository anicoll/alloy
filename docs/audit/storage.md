# Audit §5: storage evolution and replacement

Issue #92, section 5. Reviewer area prefix `ST-`.
Pinned revision: `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc`. Toolchain go1.27.5 linux/amd64.
Reproducers: `docs/audit/testdata/ST-*/`; harness `docs/audit/testdata/_storage-transform-runtime-harness.sh`.
Companion reports: `transformations.md` (§6), `runtime.md` (§7).

## 1. Scope and method

"Replacement of storage" in this codebase means four implemented capabilities, all in `golife reuse`: append-growth reuse (`-growth`, `internal/reuse/growth.go`), slot reuse (`-slots`, `internal/reuse/slots.go` with `internal/slotgen`), region slabs (`-regions`) and typed record/slice reuse (`-typed`). The per-iteration byte buffer reuse is the baseline. For each I read the plan code, the rewrite code and attacked it with differential execution (original versus `-overlay` rewrite), covering every bullet of §5.1 and §5.2 that the transformation can touch. Method details and the inventory are in `transformations.md` section 1-2.

There is no dynamic "generation" object in the source rewrite: the physical identity of a logical allocation is a Go variable (`alloyReuseStorage`, `alloyGrow`, `alloyRec`, `alloyBuf`) or a slot of a container. Generations exist only in the native shadow (`internal/nativetransform`, `x = append(x, ...)` observation), which is instrumentation and out of scope of this report.

## 2. Invariants and the code that establishes each

| Invariant the transformation relies on | Established by | Classification |
|---|---|---|
| I1. No reference to iteration k's storage is reachable in iteration k+1 (loop-carried alias, goroutine, closure, defer, store) | `reclaim` plans from `internal/iterlife` (SSA, per allocation) | Implemented, Tested; defeated per instantiation by TR-001 |
| I2. Reused storage is zero-filled before the body can read it | zeroing loop or elision proof `overwritesAll` (`reuse.go:524-545`); typed `clear` | Statically established for T1/T3/T5/T6 by construction |
| I3. Observable length and capacity equal the original's | `storage[:n:n]` (`reuse.go:455`); typed `buf[:n:n]`; growth rejects every cap/reslice use | Statically established for T1/T3/T6; FALSE for T4 slots (ST-001) |
| I4. nil versus non-nil preserved | non-nil `make` fallback; growth rejects nil checks | FALSE for region slabs with a zero length (ST-005) |
| I5. The previous value of a slot is dead | `slotgen` reader analysis | Implemented; unsound for reslice-beyond-len, panic-between, reflect/unsafe readers (ST-001, ST-002, ST-004) |
| I6. Panic order and side-effect order unchanged | bounds check `uint(i) < uint(len(c))`, `slots.go:140` | Holds for out-of-range index, FALSE for nil container (ST-003) |
| I7. A buffer only ever has one live writer | single goroutine (plan declines concurrency) | Conditionally established (plan) |
| I8. Retention bounded | `MaxRetain` 1 MiB per site, `reuse.go:44` | Bounds bytes of one array, not the object graph it points to (RT-001), nor the number of live activations (RT-002) |

## 3. §5.1 slice backing-storage evolution: coverage

| §5.1 item | What I ran | Result |
|---|---|---|
| Append within capacity / requiring reallocation | growth loops with appends crossing size classes, `gr1`/`gr2` style | identical, or declined |
| Conditional append growth | `if i != 2 { buf = append(buf, s...) }` then callee observing nil/cap | declined: callee "may retain" under `strictObserve` |
| Self-append, overlapping append | `buf = append(buf, buf[i])`, `append(buf, buf...)` | declined: "an append argument reads the buffer" |
| Full slice expressions / capacity restriction | rewrites emit `[:n:n]`; slot reuse emits `[:n]` | T1/T6 preserve cap; slot reuse does not (ST-001) |
| Surviving subslices | `s := buf[:2]` then append then write `s[0]`; subslice stored in package slice | declined |
| Interior pointers | `&buf[0]`, `unsafe.Pointer(&buf[0])`, `&buf` | declined |
| Growth across loop iterations | all growth fixtures | identical |
| Storage replacement across package boundaries | callee in `lib` retains; app analysed alone and with `./...` | declined in both cases (alone: `no_summary`; with lib: `callee_retains`) |
| Observable capacity | `cap(buf)`, `buf[:cap(buf)]` in callee | growth/T1: declined or capped; slots: `cap()` declined, reslice beyond len NOT (ST-001) |
| Nil versus empty | `b == nil` in callee, `make([]byte, 0)`, zero-length region cohort | T1/T3 preserved; regions broken (ST-005) |
| `copy` with overlapping storage | `copy(buf[1:], buf)`, `copy(buf, buf[2:])` in a transformed loop | identical output (Go `copy` is memmove) |
| Example `make([]byte, 4, 8)` with alias then append | run as written | not transformed ("make with a capacity argument is not supported"); unchanged |

## 4. §5.2 persistent state

| Item | Result |
|---|---|
| Struct fields / array slots / slice entries as the slot container | supported container kinds are indexed arrays and slices of `[]byte` (`slots.go:56-120`; the analysis decides which stores are sites); maps are declined (`surviving_reader, unbounded_slot_identity`) |
| Cache replacement `Put` while a previous value is held | local alias held across Put: declined (`surviving_reader`); `Get` returning the slot: declined (`reader_returns_alias`); slice of the slot returned: `reader_retains`; stored elsewhere (`register`): `reader_unknown_lifetime` |
| Eviction / container clearing | not a separate transformation; `c.slots[i] = nil` stores are not slot sites |
| Returned readers, multiple slots on one allocation | `Dup(a,b)` slot-to-slot copy: declined (`stored_value_aliased` / "not a plain variable"); value copy of the container (`snap := c`): `container_copied`; `copy(out, c.slots[:])`: `container_escapes` |
| Conditional replacement, borrowed inputs | `in` aliasing the old slot: `A.Rot` declined (`reader_unknown_lifetime, stored_value_aliased`) |
| Concurrent readers | `concurrent_access_possible` |
| Reflect or unsafe readers | NOT detected (ST-004) |
| Reader that reslices beyond len | NOT detected (ST-001) |
| Panic between the allocation and the store | NOT handled (ST-002, ST-003) |

Conclusion for §5.2: replacing a container entry does not end the previous allocation's lifetime, and the slot analysis models that for plain Go readers; it does not model the three constructs above.

## 5. §5.3 storage generations

- Dynamic generations remain distinguishable: not applicable to source rewrites; one variable or one slot holds one live generation at a time. The rewrite never keeps two generations of the same slot, so there is nothing to distinguish; correctness reduces to I1 and I5.
- Earlier generations cannot be incorrectly retired: Alloy retires nothing; the stock GC frees storage. "Retirement" here means overwriting the previous generation in place (T4). That is exactly where ST-001/002/004 are.
- Reused physical addresses do not validate stale references: Go does not free explicitly, so no address is recycled behind a reference; a stale reference is simply an alias to storage that has been reused logically (ST-004 is such a reference).
- Outstanding readers prevent unsafe reuse: modelled for plain Go (section 4), not for reflect/unsafe.
- Reclamation progress evaluated independently from lifetime safety: yes, plans carry separate `Properties`; but the backend treats "safe" as sufficient and never checks progress, so a transformed site may free nothing (RT-003 shows one that adds allocation).

## 6. Findings

### 6.1 Confirmed

#### ST-001 (P0, Confirmed): slot reuse exposes stale bytes and removes a bounds panic when a reader reslices beyond `len`

Rewrite (`slots.go:141`): `d = alloyOld[:alloyN]`, capacity stays `cap(alloyOld)`. The slot analysis treats only a `cap` call as capacity observation (`slotgen/analyse.go:481`, `model.go:53`); a reslice `s[:len(s)+k]` is not classified as an observation.
Reproducer `ST-001/`: `Put(0,"abcdefgh")` then `Put(0,"xy")`; reader `Ext` does `string(s[:len(s)+2])`. Original: `panic: runtime error: slice bounds out of range [:4] with capacity 2` (recovered and printed). Rewritten: prints `xycd`, the stale bytes of the previous value, and does not panic.
Impact. A bounds panic that guards an error path disappears and stale data of a previous entry is served. This is plain Go.
Likelihood. Low-medium (needs a reader that reslices past the length, as parsers and frame readers sometimes do).
Remediation. Reject reslice-beyond-len readers in `slotgen`, or restrict the reused slice to `alloyOld[:alloyN:alloyN]` (this also fixes the capacity contract).

#### ST-002 (P0, Confirmed): a recovered panic between the allocation and the store corrupts the previous entry

The old storage is taken at the `make` statement and overwritten/cleared immediately, but the slot is only replaced at the store. Statements in between may be calls with the new value or numbers (`slotBetween`, `slots.go:203-247`). If one panics and the caller recovers, the slot still holds the old slice, now partly overwritten.
Reproducer `ST-002/`: `Put` calls `fill(d, n)` between copy and store, which panics for `n > len(d)`. Original after the recovered panic: slot reads `abcd`. Rewritten: `ZZZZ`.
Impact. Failed update leaves the cache corrupt instead of unchanged (breaks the usual atomic-replace expectation).
Remediation. Move the read/reuse of the old storage to the store statement, or decline any between-statement that may panic.

#### ST-005 (P0, Confirmed): region slab turns a zero-length buffer into `nil`

Slab carve is `slab[off : off+m : off+m]` (`reuse.go:446`). With `m == 0` and an unallocated slab (`cap(slab) < off+m` is false for 0), `slab` is nil and the slice expression yields nil, not a non-nil empty slice. The single-buffer path allocates (`reuse.go:454`) and is correct.
Reproducer `ST-005/` (`-regions`): two zero-length buffers in one iteration, checks `a == nil` (via a callee) and `b == nil`. Original prints `0 36`; rewritten prints `303000 36` (both nil checks flip). The plan engine accepts the nil comparisons.
Impact. nil versus empty is observable through `== nil`, `json.Marshal`, `reflect.DeepEqual`.
Remediation. Allocate the slab with `cap >= 1` before carving, or fall back to `make` when `m == 0`.

#### ST-003 (P1, Confirmed): slot reuse evaluates the container before side effects that precede the store, contradicting the documented panic order

`slots.go:140` reads `container[i]` at the make site: `len(c.slots)` dereferences `c`. With a nil `c` the nil dereference occurs before the intervening calls, so their side effects are lost. The out-of-range index case is handled correctly.
Reproducer `ST-003/`: `note(len(d))` between copy and store, nil receiver. Original side-effect counter `5`, rewritten `4`.
Impact. A program that recovers from the nil dereference sees a different effect count. Narrow.
Remediation. Evaluate the container at the store, or decline when a statement precedes the store.

#### ST-004 (P1, Confirmed): reflect and unsafe readers of a slot are not modelled; the old value is mutated under them

`ST-004/` holds one reader through `reflect.ValueOf(&a).Elem().Field(0).Index(0).Bytes()` and one through `*(*[]byte)(unsafe.Pointer(&b))`, then calls `Put` again. Both were TRANSFORMED; original prints `aaaa 4` twice, rewritten prints `bbbb 4` twice. (The map and slice-of-slices variants in the same file were declined with `surviving_reader`.)
Impact. Unsupported behaviour is interpreted as safe. The byte-buffer transformation declines every reflect/unsafe use of the buffer; the slot transformation does not look at reflect/unsafe access to the container at all.
Remediation. When a container type (or a pointer to it) reaches `reflect` or `unsafe`, or the program imports `reflect`/`unsafe` and the container's address escapes to an `any`, decline the slot sites.

### 6.2 Hypotheses

- H-ST-1 (P2): slot reuse across a long-lived container where `MaxRetain` holds 1 MiB per slot. Retention is bounded per slot but the number of slots is the container's; not measured here (see `runtime.md`).
- H-ST-2 (P3): `slotPlanFor` matches stores by file and line only (`slots.go:162-190`); two stores on one line decline, but a store line shared between a generic instantiation and a non-generic call is untested.

### 6.3 Positive controls

All declined cases of section 4, the growth rejections of section 3, and the identical-output cases (copy overlap, cross-package, T1 in labeled loops, composition of T1+T2+T4+T5) are the positive controls for this section. Full list in `transformations.md` section 3.3.

## 7. Required outcome status

Documented replacement invariants: section 2. Surviving-generation lifetime is preserved for T1, T3, T5 and T6 on every plain-Go construct I tried (apart from TR-001 for T1/T5/T6 and ST-005 for T2). It is NOT preserved for T4 (ST-001, ST-002, ST-003, ST-004). Those four findings sit in one backend whose only safeguard is the slot analysis; the backend adds none of its own (`slots.go:42-150` checks structure only).
