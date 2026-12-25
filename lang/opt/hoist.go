package opt

import (
	"slices"

	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// hoist finds, once before a loop, the lists the loop indexes through other
// memory (c[i] in `c[i][j] += x`, g.cells in `g.cells[k]`), and runs the bounds
// checks that can't change between iterations once.
//
// LLVM can't do this alone: the header of c[i] may only be read after i was
// checked, and that check sits inside the loop, after others.
//
// The first iteration's straight-line beginning is copied in front of the loop,
// up to the first statement with an effect:
//
//	guard: the header's statements; if the loop runs at all, go to pre
//	pre:   copies of the body's first statements, checks included, on fresh
//	       locals, and `h = &c[i]` for every list place that is invariant
//	loop:  as before, with (*h) in place of c[i], less the invariant checks
//
// Sound because:
//   - pre does exactly what the first iteration would do first, in the same
//     order, so the same check panics with the same values, and h is only
//     read after the checks that make its place valid;
//   - a place is invariant if no statement of the loop assigns one of its
//     locals, or writes, moves, drops or mutably borrows the place or
//     something that contains it. Nobody else can: own.Check rejects a program
//     that uses another mutable borrow of the same storage while this function
//     still reads it. Loops with raw memory intrinsics (std) are left alone;
//   - stores met on the way are left out of the copy. Doing a later check
//     before a store is not observable: a panic ends the process without
//     unwinding, and memory being written is visible to no other task. The
//     copy stops at a statement that would read what such a store wrote.
func hoist(u *types.Universe, f *mir.Func) {
	done := map[*mir.Block]bool{}
	for {
		g := flow.NewGraph(f)
		var best *loopInfo
		for _, b := range g.Order {
			if b.Loop && !done[b] {
				if l := naturalLoop(g, b); l == nil {
					done[b] = true
				} else if best == nil || len(l.blocks) < len(best.blocks) {
					best = l // innermost first
				}
			}
		}
		if best == nil {
			return
		}
		done[best.head] = true
		h := &hoister{u: u, f: f, l: best}
		h.run()
	}
}

type loopInfo struct {
	head    *mir.Block
	in      map[*mir.Block]bool // only for lookups
	blocks  []*mir.Block
	entries []*mir.Block
	g       *flow.Graph
}

func naturalLoop(g *flow.Graph, head *mir.Block) *loopInfo {
	at := map[*mir.Block]int{}
	for i, b := range g.Order {
		at[b] = i
	}
	l := &loopInfo{head: head, in: map[*mir.Block]bool{head: true}, g: g}
	var work []*mir.Block
	for _, p := range g.Preds[head] {
		if at[p] >= at[head] {
			work = append(work, p)
		} else if !slices.Contains(l.entries, p) {
			l.entries = append(l.entries, p)
		}
	}
	if len(work) == 0 || len(l.entries) == 0 {
		return nil
	}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if l.in[b] {
			continue
		}
		if at[b] < at[head] { // not a natural loop
			return nil
		}
		l.in[b] = true
		work = append(work, g.Preds[b]...)
	}
	for _, b := range g.Order {
		if l.in[b] {
			l.blocks = append(l.blocks, b)
		}
	}
	return l
}

type view struct {
	h      mir.LocalID
	inHead bool // made in guard, so also valid in the header
}

type hoister struct {
	u        *types.Universe
	f        *mir.Func
	l        *loopInfo
	assigned map[mir.LocalID]bool       // in the loop
	src      map[mir.LocalID]mir.Rvalue // of locals set once
	defs     map[mir.LocalID]int
	touched  []mir.Place // places the loop may change
	set      []mir.Place // locals it sets as a whole, or ends
	exposed  map[mir.LocalID]bool
	views    map[string]*view
	fresh    map[mir.LocalID]mir.LocalID // the copy's name for a local
	stores   []mir.Place                 // left out of the copy so far
	fixedLen map[mir.LocalID]bool        // temporaries holding an invariant length
	once     map[mir.Stmt]bool           // invariant checks, done by the copy
	inHead   bool
	onceCopy map[mir.Stmt]bool // their copies
	out      *mir.Block
}

// pureOp lists intrinsics that read no memory but a list header, or none.
func pureOp(op hir.Op) bool {
	switch op {
	case hir.SizeOf, hir.AlignOf, hir.NeedsDrop, hir.Len, hir.Likely, hir.Unlikely, hir.Sqrt, hir.Floor, hir.Ceil,
		hir.Trunc, hir.Fabs, hir.Fma, hir.Popcount, hir.Clz, hir.Ctz, hir.Bswap, hir.RotL, hir.MulHi:
		return true
	}
	return false
}

func (h *hoister) run() {
	if !h.survey() {
		return
	}
	nlocals, nblocks := len(h.f.Locals), len(h.f.Blocks)
	guard := h.f.NewBlock()
	h.out, h.inHead = guard, true
	head := h.l.head
	if !h.copyAll(head.Stmts) {
		h.undo(nlocals, nblocks)
		return
	}
	var first *mir.Block // the loop's first block after the header
	switch t := head.Term.(type) {
	case *mir.Goto:
		first = t.To
		guard.Term = &mir.Goto{To: head}
	case *mir.If:
		if h.l.in[t.Then] && h.l.in[t.Else] {
			guard.Term = &mir.Goto{To: head}
			break
		}
		if !h.l.in[t.Then] || h.taintedOperand(t.Cond) {
			h.undo(nlocals, nblocks)
			return
		}
		first = t.Then
		pre := h.f.NewBlock()
		pre.Term = &mir.Goto{To: head}
		guard.Term = &mir.If{Cond: h.operand(t.Cond), Then: pre, Else: head, Likely: t.Likely}
		h.out, h.inHead = pre, false
	default:
		// An endless loop that branches straight away: its header is all there is.
		guard.Term = &mir.Goto{To: head}
	}
	for b := first; b != nil && b != head && h.l.in[b] && len(h.l.g.Preds[b]) == 1; {
		if !h.copyAll(b.Stmts) {
			break
		}
		t, ok := b.Term.(*mir.Goto)
		if !ok {
			break
		}
		b = t.To
	}
	if len(h.views) == 0 {
		h.undo(nlocals, nblocks)
		return
	}
	h.trim()
	h.rewrite()
	for _, p := range h.l.entries {
		switch t := p.Term.(type) {
		case *mir.Goto:
			t.To = guard
		case *mir.If:
			if t.Then == head {
				t.Then = guard
			}
			if t.Else == head {
				t.Else = guard
			}
		case *mir.Switch:
			for i := range t.To {
				if t.To[i] == head {
					t.To[i] = guard
				}
			}
			if t.Default == head {
				t.Default = guard
			}
		}
	}
}

func (h *hoister) undo(locals, blocks int) {
	h.f.Locals, h.f.Blocks = h.f.Locals[:locals], h.f.Blocks[:blocks]
}

// survey collects what the loop assigns and may change. False: leave it alone.
func (h *hoister) survey() bool {
	h.assigned, h.src = map[mir.LocalID]bool{}, map[mir.LocalID]mir.Rvalue{}
	h.exposed, h.views = map[mir.LocalID]bool{}, map[string]*view{}
	h.fresh, h.fixedLen, h.once = map[mir.LocalID]mir.LocalID{}, map[mir.LocalID]bool{}, map[mir.Stmt]bool{}
	h.defs, h.onceCopy = map[mir.LocalID]int{}, map[mir.Stmt]bool{}
	for _, b := range h.l.g.Order {
		for _, s := range b.Stmts {
			switch s := s.(type) {
			case *mir.Assign:
				if len(s.Dst.Proj) == 0 {
					h.defs[s.Dst.Local]++
					h.src[s.Dst.Local] = s.X
				}
				if in, ok := s.X.(*mir.Intrinsic); ok {
					if h.l.in[b] && !pureOp(in.Op) {
						return false
					}
					if in.Op == hir.PtrOfPlace {
						for _, a := range in.Args {
							h.exposed[a.Place.Local] = true
						}
					}
				}
			case *mir.Call:
				if len(s.Dst.Proj) == 0 {
					h.defs[s.Dst.Local]++
				}
			}
			flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				if a == flow.BorrowMut && len(p.Proj) == 0 {
					h.defs[p.Local] += 2 // whoever holds it may set it, any number of times
				}
			})
			if h.l.in[b] {
				h.note(s)
			}
		}
		if h.l.in[b] {
			flow.Term(b.Term, h.visit)
		}
	}
	for l := range h.defs {
		if h.defs[l] != 1 || int(l) <= h.f.NParams {
			delete(h.src, l)
		}
	}
	// The address of a borrowed local escapes with the borrow.
	for l := range h.exposed {
		if r, ok := h.src[l].(*mir.Ref); ok {
			h.exposed[r.Place.Local] = true
		}
	}
	for i := range h.touched {
		h.touched[i] = h.resolve(h.touched[i])
	}
	// Setting r in `r = p` doesn't change what p points to.
	h.touched = append(h.touched, h.set...)
	return true
}

func (h *hoister) note(s mir.Stmt) {
	flow.Stmt(s, h.visit)
	if s, ok := s.(*mir.Forget); ok {
		h.touched = append(h.touched, mir.L(s.Local))
	}
}

// carriesMut reports types whose copy may let someone else write.
func carriesMut(t *types.Type) bool {
	return t.Kind == types.Ref && t.Mut || t.Kind != types.Ref && t.HoldsBorrow() || t.Kind == types.Func || t.Kind == types.RawPtr
}

func (h *hoister) visit(p mir.Place, a flow.Acc, _ *mir.Operand) {
	switch a {
	case flow.Read:
		if carriesMut(h.f.PlaceType(p)) {
			h.touched = append(h.touched, p)
		}
	case flow.Move, flow.BorrowMut, flow.Write, flow.Drop, flow.Dead:
		if len(p.Proj) == 0 {
			h.assigned[p.Local] = true
			if a == flow.Write || a == flow.Dead {
				h.set = append(h.set, p)
				return
			}
		}
		h.touched = append(h.touched, p)
	}
}

// resolve replaces a once-assigned borrow or copy at the root of p by what it
// stands for, as long as that names the same storage throughout the loop.
func (h *hoister) resolve(p mir.Place) mir.Place {
	for n := 0; n < 8; n++ {
		switch r := h.src[p.Local].(type) {
		case *mir.Use:
			if r.X.Kind == mir.OpConst || len(r.X.Place.Proj) != 0 || !h.steadySince(p.Local, r.X.Place) ||
				h.f.Locals[p.Local].Type.Kind != types.Ref {
				return p
			}
			p.Local = r.X.Place.Local
		case *mir.Ref:
			if len(p.Proj) == 0 || p.Proj[0].Kind != mir.ProjDeref || !h.steadySince(p.Local, r.Place) {
				return p
			}
			p = mir.Place{Local: r.Place.Local, Proj: append(append([]mir.Proj(nil), r.Place.Proj...), p.Proj[1:]...)}
		default:
			return p
		}
	}
	return p
}

// steady: p's locals have the same values in every iteration.
func (h *hoister) steady(p mir.Place) bool {
	if h.assigned[p.Local] {
		return false
	}
	for _, j := range p.Proj {
		if j.Kind == mir.ProjIndex && !h.constant(j.Idx) {
			return false
		}
	}
	return true
}

// constant: o has the same value whenever the loop evaluates it.
func (h *hoister) constant(o mir.Operand) bool {
	return o.Kind == mir.OpConst || len(o.Place.Proj) == 0 && (!h.assigned[o.Place.Local] || h.sameTemp(o.Place.Local, 0))
}

// sameTemp: l is set once in the function, in the loop, to a computation on
// numbers that don't change in the loop: the y-1 of `h[y-1][x]`. Every use comes
// after it in the same iteration, as own.Check rejects a use before a
// definition, so every use sees the one value. Its copy has another name.
func (h *hoister) sameTemp(l mir.LocalID, depth int) bool {
	ok := func(o mir.Operand) bool {
		if o.Kind == mir.OpConst {
			return true
		}
		if len(o.Place.Proj) != 0 || !h.f.Locals[o.Place.Local].Type.IsNumber() {
			return false
		}
		return !h.assigned[o.Place.Local] || depth < 8 && h.sameTemp(o.Place.Local, depth+1)
	}
	if h.exposed[l] || !h.f.Locals[l].Type.IsNumber() {
		return false
	}
	switch r := h.src[l].(type) {
	case *mir.Use:
		return ok(r.X)
	case *mir.Unary:
		return ok(r.X)
	case *mir.Cast:
		return ok(r.X)
	case *mir.Binary:
		return ok(r.X) && ok(r.Y)
	}
	return false
}

// steadySince: p, evaluated anywhere in the loop, is what it was when l was
// set to it. For an l set before the loop, a local of p may have changed in
// between (r := c[i]; i++).
func (h *hoister) steadySince(l mir.LocalID, p mir.Place) bool {
	if !h.steady(p) {
		return false
	}
	if h.assigned[l] {
		return true
	}
	if h.defs[p.Local] > 1 {
		return false
	}
	for _, j := range p.Proj {
		if j.Kind == mir.ProjIndex && j.Idx.Kind != mir.OpConst && (h.defs[j.Idx.Place.Local] > 1 || h.assigned[j.Idx.Place.Local]) {
			return false
		}
	}
	return true
}

// meet reports whether q and p may name overlapping storage, treating one as a
// path from the other's end.
func meet(q, p mir.Place) bool {
	if q.Local != p.Local {
		return false
	}
	for i := range min(len(q.Proj), len(p.Proj)) {
		a, b := q.Proj[i], p.Proj[i]
		if a.Kind == mir.ProjField && b.Kind == mir.ProjField && a.N != b.N {
			return false
		}
	}
	return true
}

// invariant reports whether the list header at p (resolved) stays the same, at
// the same address, for the whole loop.
func (h *hoister) invariant(p mir.Place) bool {
	if !h.steady(p) || h.exposed[p.Local] {
		return false
	}
	t := h.f.Locals[p.Local].Type
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref && t.Kind == types.RawPtr {
			return false
		}
		t = j.Type
	}
	for _, q := range h.touched {
		// Something inside the list's elements does not hold its header.
		if len(q.Proj) <= len(p.Proj) && meet(q, p) {
			return false
		}
	}
	return true
}

func isList(t *types.Type) bool { return t.Kind == types.List || t.Kind == types.String }

// listAt returns the longest prefix of p that is a list worth a view: one that
// p indexes, or p itself if whole, reached through other memory.
func (h *hoister) listAt(p mir.Place, whole bool) int {
	for n := len(p.Proj); n > 0; n-- {
		if isList(p.Proj[n-1].Type) && (n < len(p.Proj) || whole) {
			return n
		}
	}
	return 0
}

// viewOf rewrites p to go through the view of its list, making one if make is
// set.
func (h *hoister) viewOf(p mir.Place, whole, create bool) mir.Place {
	n := h.listAt(p, whole)
	if n == 0 {
		return p
	}
	rest := p.Proj[n:]
	q := h.resolve(mir.Place{Local: p.Local, Proj: p.Proj[:n]})
	// A shared borrow of a list is a view already.
	if t := h.f.Locals[q.Local].Type; len(q.Proj) == 1 && q.Proj[0].Kind == mir.ProjDeref && !t.Mut {
		return p
	}
	k := key(q)
	v := h.views[k]
	if v == nil {
		if !create || !h.invariant(q) {
			return p
		}
		at := mir.Place{Local: q.Local, Proj: slices.Clone(q.Proj)}
		for i := range at.Proj {
			if j := &at.Proj[i]; j.Kind == mir.ProjIndex && j.Idx.Kind != mir.OpConst && h.assigned[j.Idx.Place.Local] {
				l, ok := h.fresh[j.Idx.Place.Local]
				if !ok {
					return p // not copied yet
				}
				j.Idx.Place = mir.L(l)
			}
		}
		t := h.u.Ref(h.f.PlaceType(q))
		v = &view{h: h.f.NewLocal("", t, h.f.Pos), inHead: h.inHead}
		h.views[k] = v
		h.out.Stmts = append(h.out.Stmts, &mir.Assign{Dst: mir.L(v.h), X: &mir.Ref{Place: at}, Pos: h.f.Pos})
	}
	if !create && h.inHead && !v.inHead {
		return p
	}
	return mir.Place{Local: v.h, Proj: append([]mir.Proj{{Kind: mir.ProjDeref, Type: h.f.PlaceType(q)}}, rest...)}
}

// ---- the copy ----

func (h *hoister) name(l mir.LocalID) mir.LocalID {
	if n, ok := h.fresh[l]; ok {
		return n
	}
	return l
}

func (h *hoister) place(p mir.Place, whole bool) mir.Place {
	p = h.viewOf(p, whole, true)
	q := mir.Place{Local: h.name(p.Local), Proj: slices.Clone(p.Proj)}
	for i := range q.Proj {
		if q.Proj[i].Kind == mir.ProjIndex {
			q.Proj[i].Idx = h.operand(q.Proj[i].Idx)
		}
	}
	return q
}

func (h *hoister) operand(o mir.Operand) mir.Operand {
	if o.Kind != mir.OpConst {
		o.Place = h.place(o.Place, false)
	}
	return o
}

// origin is the place p is part of, followed through borrows of places that
// vary too, as far as the borrows are known.
func (h *hoister) origin(p mir.Place) mir.Place {
	q := h.resolve(p)
	for n := 0; n < 8; n++ {
		r, ok := h.src[q.Local].(*mir.Ref)
		if !ok || len(q.Proj) == 0 {
			break
		}
		q = h.resolve(mir.Place{Local: r.Place.Local, Proj: append(append([]mir.Proj(nil), r.Place.Proj...), q.Proj[1:]...)})
	}
	return q
}

// tainted reports that p may hold what a left out store wrote.
func (h *hoister) tainted(p mir.Place) bool {
	if len(h.stores) == 0 {
		return false
	}
	r := h.origin(p)
	t := h.f.PlaceType(p)
	// A borrow of unknown origin made in the loop could reach any store. One
	// from before the loop can't: it would still be in use at the store.
	if rt := h.f.Locals[r.Local].Type; len(r.Proj) > 0 && rt.Kind == types.Ref && int(r.Local) > h.f.NParams &&
		(rt.Mut || h.assigned[r.Local]) {
		return true
	}
	for _, q := range h.stores {
		if meet(q, r) && !(len(q.Proj) > len(r.Proj) && (isList(t) || t.Kind == types.Ref || t.Kind == types.Box)) {
			return true
		}
	}
	return false
}

func (h *hoister) taintedOperand(o mir.Operand) bool {
	bad := false
	flow.Operand(&o, func(p mir.Place, _ flow.Acc, _ *mir.Operand) { bad = bad || h.tainted(p) })
	return bad
}

// copyAll copies stmts to h.out and reports whether it got through all of them.
func (h *hoister) copyAll(stmts []mir.Stmt) bool {
	for _, s := range stmts {
		bad := false
		flow.Stmt(s, func(p mir.Place, a flow.Acc, o *mir.Operand) {
			switch a {
			case flow.Read, flow.Borrow, flow.BorrowMut:
				bad = bad || h.tainted(p)
			case flow.Move:
				bad = bad || h.tainted(p) || h.f.PlaceType(p).Kind != types.Ref
			}
		})
		if bad {
			return false
		}
		switch s := s.(type) {
		case *mir.StorageDead, *mir.Forget, *mir.Keep, *mir.Hold:
		case *mir.BoundsCheck:
			c := &mir.BoundsCheck{Idx: h.operand(s.Idx), Len: h.operand(s.Len), Slice: s.Slice, Pos: s.Pos}
			if h.constant(s.Idx) && s.Len.Kind != mir.OpConst && len(s.Len.Place.Proj) == 0 && h.fixedLen[s.Len.Place.Local] {
				h.once[s], h.onceCopy[c] = true, true
			}
			h.out.Stmts = append(h.out.Stmts, c)
		case *mir.NonZero:
			h.out.Stmts = append(h.out.Stmts, &mir.NonZero{X: h.operand(s.X), Pos: s.Pos})
		case *mir.Assign:
			if len(s.Dst.Proj) != 0 {
				if !h.leaveOut(s) {
					return false
				}
				continue
			}
			x := h.rvalue(s.X)
			if x == nil {
				return false
			}
			if ln, ok := s.X.(*mir.Len); ok {
				if _, single := h.src[s.Dst.Local]; single && h.invariant(h.resolve(ln.Place)) {
					h.fixedLen[s.Dst.Local] = true
				}
			}
			old := h.f.Locals[s.Dst.Local]
			n := h.f.NewLocal("", old.Type, old.Pos)
			h.out.Stmts = append(h.out.Stmts, &mir.Assign{Dst: mir.L(n), X: x, Pos: s.Pos})
			h.fresh[s.Dst.Local] = n
		default:
			return false
		}
	}
	return true
}

// trim takes out of pre what follows the last statement the loop relies on: a
// check it no longer has, or a view whose place is only there once an index or a
// variant was checked. Other views name a field, so they need nothing in front
// of them. The loop still does all the rest itself, in its first round too, and
// for a loop of few rounds doing it twice is a good part of the work.
func (h *hoister) trim() {
	if h.inHead {
		return // the guard's test needs its statements
	}
	view := func(s mir.Stmt) (r *mir.Ref) {
		if a, ok := s.(*mir.Assign); ok && len(a.Dst.Proj) == 0 {
			for _, v := range h.views {
				if v.h == a.Dst.Local {
					r, _ = a.X.(*mir.Ref)
				}
			}
		}
		return r
	}
	last := -1
	for i, s := range h.out.Stmts {
		if h.onceCopy[s] {
			last = i
		}
		if r := view(s); r != nil && slices.ContainsFunc(r.Place.Proj, func(j mir.Proj) bool {
			return j.Kind != mir.ProjField && j.Kind != mir.ProjDeref
		}) {
			last = i
		}
	}
	keep := h.out.Stmts[:last+1]
	for _, s := range h.out.Stmts[last+1:] {
		if view(s) != nil {
			keep = append(keep, s)
		}
	}
	h.out.Stmts = keep
}

// leaveOut skips a store of plain data, remembering where it went.
func (h *hoister) leaveOut(s *mir.Assign) bool {
	switch s.X.(type) {
	case *mir.Use, *mir.Binary, *mir.Unary, *mir.Cast:
	default:
		return false
	}
	q := h.origin(s.Dst)
	// An unknown borrow could reach anything.
	if h.f.Locals[q.Local].Type.Kind == types.Ref && int(q.Local) > h.f.NParams {
		return false
	}
	h.stores = append(h.stores, q)
	return true
}

// rvalue copies x, or returns nil if it isn't pure.
func (h *hoister) rvalue(x mir.Rvalue) mir.Rvalue {
	switch r := x.(type) {
	case *mir.Use:
		return &mir.Use{X: h.operand(r.X)}
	case *mir.Unary:
		return &mir.Unary{Op: r.Op, X: h.operand(r.X)}
	case *mir.Binary:
		return &mir.Binary{Op: r.Op, X: h.operand(r.X), Y: h.operand(r.Y)}
	case *mir.Cast:
		return &mir.Cast{X: h.operand(r.X), To: r.To}
	case *mir.Ref:
		return &mir.Ref{Place: h.place(r.Place, !r.Mut), Mut: r.Mut}
	case *mir.Len:
		return &mir.Len{Place: h.place(r.Place, true)}
	case *mir.Discr:
		return &mir.Discr{Place: h.place(r.Place, false)}
	case *mir.Intrinsic:
		if !pureOp(r.Op) {
			return nil
		}
		c := &mir.Intrinsic{Op: r.Op, TArgs: r.TArgs, Type: r.Type, Args: slices.Clone(r.Args)}
		for i := range c.Args {
			c.Args[i] = h.operand(c.Args[i])
		}
		return c
	}
	return nil
}

// ---- the loop ----

// rewrite makes the loop use the views and drops the checks done once.
func (h *hoister) rewrite() {
	for _, b := range h.l.blocks {
		h.inHead = b == h.l.head
		out := b.Stmts[:0]
		for _, s := range b.Stmts {
			if h.once[s] {
				continue
			}
			h.rewriteStmt(s)
			out = append(out, s)
		}
		b.Stmts = out
		switch t := b.Term.(type) {
		case *mir.If:
			h.fix(&t.Cond)
		case *mir.Switch:
			h.fix(&t.X)
		case *mir.Panic:
			h.fix(&t.Msg)
		}
	}
}

func (h *hoister) fixPlace(p *mir.Place, whole bool) {
	*p = h.viewOf(*p, whole, false)
	for i := range p.Proj {
		if p.Proj[i].Kind == mir.ProjIndex {
			q := slices.Clone(p.Proj)
			h.fix(&q[i].Idx)
			p.Proj = q
		}
	}
}

func (h *hoister) fix(o *mir.Operand) {
	if o.Kind != mir.OpConst {
		h.fixPlace(&o.Place, false)
	}
}

func (h *hoister) rewriteStmt(s mir.Stmt) {
	switch s := s.(type) {
	case *mir.Assign:
		switch r := s.X.(type) {
		case *mir.Ref:
			h.fixPlace(&r.Place, !r.Mut)
		case *mir.Window:
			h.fixPlace(&r.Place, !r.Mut)
		case *mir.Len:
			h.fixPlace(&r.Place, true)
		case *mir.Discr:
			h.fixPlace(&r.Place, false)
		}
		s.X = flow.RvalueOperands(s.X, h.fix)
		h.fixPlace(&s.Dst, false)
	case *mir.Call:
		if s.Ptr != nil {
			h.fix(s.Ptr)
		}
		for i := range s.Args {
			h.fix(&s.Args[i])
		}
		h.fixPlace(&s.Dst, false)
	case *mir.Drop:
		h.fixPlace(&s.Place, false)
	case *mir.BoundsCheck:
		h.fix(&s.Idx)
		h.fix(&s.Len)
	case *mir.NonZero:
		h.fix(&s.X)
	}
}
