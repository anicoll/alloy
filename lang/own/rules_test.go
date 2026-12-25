package own

import (
	"testing"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Rules that programs seldom reach, because the type checker rejects most of
// what would break them. Each is tested on MIR written by hand, as a mistake
// in lower or a rewrite in Improve could make it.

// kit has the types the tests share.
type kit struct {
	*tb
	s, fn *types.Type
}

func newKit(result func(*types.Universe) *types.Type) kit {
	u := types.NewUniverse()
	var res *types.Type
	if result != nil {
		res = result(u)
	}
	return kit{newTB(res, u), u.Basic(types.String), u.Func(nil, u.Basic(types.Void))}
}

func (k kit) deref(l mir.LocalID) mir.Place {
	return mir.L(l).With(mir.Proj{Kind: mir.ProjDeref, Type: k.f.Locals[l].Type.Elem})
}

func field(p mir.Place, n int, t *types.Type) mir.Place {
	return p.With(mir.Proj{Kind: mir.ProjField, N: n, Type: t})
}

func move(p mir.Place, t *types.Type) mir.Operand {
	return mir.Operand{Kind: mir.OpMove, Place: p, Type: t}
}

// closure makes fn a closure that borrows x.
func (k kit) closure(name string, x mir.LocalID) mir.LocalID {
	ref := k.u.Ref(k.s)
	caps := k.u.Tuple(ref)
	r, c, e, fv := k.local("", ref), k.local("", caps), k.local("", k.u.Ref(caps)), k.local(name, k.fn)
	k.ref(r, mir.L(x), false)
	k.assign(c, &mir.Aggregate{Type: caps, Elems: []mir.Operand{k.cp(r)}})
	k.ref(e, mir.L(c), false)
	k.assign(fv, &mir.FuncVal{Type: k.fn, Sym: "c", Env: k.cp(e)})
	return fv
}

// f(&mut v) while a borrow of v made after the reservation is still needed.
func TestReservedBorrowActivates(t *testing.T) {
	for _, useAfter := range []bool{true, false} {
		k := newKit(nil)
		v, m, r := k.local("v", k.s), k.local("", k.u.RefMut(k.s)), k.local("r", k.u.Ref(k.s))
		k.str(v)
		k.ref(m, mir.L(v), true)
		k.ref(r, mir.L(v), false)
		k.call(0, k.mv(m))
		if useAfter {
			k.call(0, k.cp(r))
			want(t, k.tb, `cannot change "v" while "r" still refers to it`)
		} else {
			want(t, k.tb, "")
		}
	}
}

// A borrow of a local in the result, without a StorageDead that would tell.
func TestReturnOfLocalAlone(t *testing.T) {
	k := newKit(func(u *types.Universe) *types.Type { return u.Ref(u.Basic(types.String)) })
	a := k.local("a", k.s)
	k.str(a)
	k.ref(0, mir.L(a), false)
	want(t, k.tb, `cannot return a reference to local variable "a"`)
}

func TestMovedParts(t *testing.T) {
	for _, part := range []int{0, 1} {
		k := newKit(nil)
		pair := k.u.Tuple(k.s, k.s)
		p, a, r := k.local("p", pair), k.local("a", k.s), k.local("", k.u.Ref(k.s))
		k.assign(p, &mir.Aggregate{Type: pair, Elems: []mir.Operand{k.lit(), k.lit()}})
		k.use(a, move(field(mir.L(p), 0, k.s), k.s))
		k.ref(r, field(mir.L(p), part, k.s), false)
		if part == 0 {
			want(t, k.tb, "use of moved value")
		} else {
			want(t, k.tb, "")
		}
	}
}

func TestMoveOutOfWhatIsNotOwned(t *testing.T) {
	// A capture.
	k := newKit(nil)
	caps := k.u.Tuple(k.s)
	raw := k.u.RawPtr(caps)
	env := k.param("env", k.u.RawPtr(k.u.Basic(types.Uint8)))
	k.f.IsClosure = true
	e, a := k.local("", raw), k.local("a", k.s)
	k.assign(e, &mir.Cast{X: k.cp(env), To: raw})
	k.use(a, move(field(k.deref(e), 0, k.s), k.s))
	want(t, k.tb, "cannot move a captured variable out of a closure")

	// A borrow.
	k = newKit(nil)
	p := k.param("p", k.u.Ref(k.s))
	a = k.local("a", k.s)
	k.use(a, move(k.deref(p), k.s))
	want(t, k.tb, `cannot move "p" out of a borrow`)

	// An element of a list; what is in a box may go.
	k = newKit(nil)
	list := k.param("list", k.u.List(k.s))
	a = k.local("a", k.s)
	k.use(a, move(mir.L(list).With(mir.Proj{Kind: mir.ProjIndex, Idx: k.int(0), Type: k.s}), k.s))
	want(t, k.tb, `cannot move an element out of "list"`)

	k = newKit(nil)
	box := k.param("box", k.u.Box(k.s))
	a = k.local("a", k.s)
	k.use(a, move(k.deref(box), k.s))
	want(t, k.tb, "")
}

// f(&mut held, &x) may leave the borrow of x in held.
func TestCalleeStoresIntoArgument(t *testing.T) {
	k := newKit(nil)
	ref := k.u.Ref(k.s)
	list := k.u.List(ref)
	held, x := k.local("held", list), k.local("x", k.s)
	m, r, h := k.local("", k.u.RefMut(list)), k.local("", ref), k.local("", k.u.Ref(list))
	k.assign(held, &mir.Aggregate{Type: list})
	k.str(x)
	k.ref(m, mir.L(held), true)
	k.ref(r, mir.L(x), false)
	k.call(0, k.mv(m), k.cp(r))
	k.dead(x)
	k.ref(h, mir.L(held), false)
	k.call(0, k.cp(h))
	want(t, k.tb, `"x" does not live long enough`)
}

// old = replace(&mut c, ..) hands back the closure, with what it borrows.
func TestClosureHandedBack(t *testing.T) {
	k := newKit(nil)
	x := k.local("x", k.s)
	k.str(x)
	c := k.closure("c", x)
	m, old := k.local("", k.u.RefMut(k.fn)), k.local("old", k.fn)
	k.ref(m, mir.L(c), true)
	k.call(old, k.mv(m))
	k.str(x)
	k.add(&mir.Keep{Local: old})
	want(t, k.tb, `cannot change "x" while "old" still refers to it`)
}

// Dropping a closure runs code that may look at what it borrows.
func TestClosureDropSeesBorrows(t *testing.T) {
	k := newKit(nil)
	x := k.local("x", k.s)
	k.str(x)
	c := k.closure("c", x)
	m, old := k.local("", k.u.RefMut(k.fn)), k.local("old", k.fn)
	k.ref(m, mir.L(c), true)
	k.call(old, k.mv(m))
	k.dead(x)
	k.drop(old)
	want(t, k.tb, `"x" does not live long enough: "old"`)
}

// A closure without a heap environment has a drop that does nothing, until
// somebody else may have put another one there.
func TestClosureReplacedThroughBorrow(t *testing.T) {
	for _, lent := range []bool{true, false} {
		k := newKit(nil)
		x := k.local("x", k.s)
		k.str(x)
		c := k.closure("c", x)
		if lent {
			m := k.local("", k.u.RefMut(k.fn))
			k.ref(m, mir.L(c), true)
			k.call(0, k.mv(m))
		}
		k.dead(x)
		k.drop(c)
		if lent {
			want(t, k.tb, `"x" does not live long enough: "c"`)
		} else {
			want(t, k.tb, "")
		}
	}
}

// An environment passed as a raw pointer still borrows.
func TestRawEnvironmentBorrows(t *testing.T) {
	k := newKit(nil)
	ref := k.u.Ref(k.s)
	caps, raw := k.u.Tuple(ref), k.u.RawPtr(k.u.Basic(types.Uint8))
	x, r, c := k.local("x", k.s), k.local("", ref), k.local("", caps)
	e, p, fv := k.local("", k.u.Ref(caps)), k.local("", raw), k.local("fv", k.fn)
	k.str(x)
	k.ref(r, mir.L(x), false)
	k.assign(c, &mir.Aggregate{Type: caps, Elems: []mir.Operand{k.cp(r)}})
	k.ref(e, mir.L(c), false)
	k.assign(p, &mir.Cast{X: k.cp(e), To: raw})
	k.assign(fv, &mir.FuncVal{Type: k.fn, Sym: "c", Env: k.cp(p)})
	k.str(x)
	k.add(&mir.Keep{Local: fv})
	want(t, k.tb, `cannot change "x" while "fv" still refers to it`)
}

func TestBorrowingClosureKept(t *testing.T) {
	const msg = "cannot store or give away a closure that borrows"
	// list[0] = c
	k := newKit(nil)
	list := k.param("list", k.u.List(k.fn))
	x := k.local("x", k.s)
	k.str(x)
	c := k.closure("c", x)
	k.add(&mir.Assign{Dst: mir.L(list).With(mir.Proj{Kind: mir.ProjIndex, Idx: k.int(0), Type: k.fn}),
		X: &mir.Use{X: k.mv(c)}, Pos: k.pos()})
	want(t, k.tb, msg)

	// f(own c)
	k = newKit(nil)
	x = k.local("x", k.s)
	k.str(x)
	c = k.closure("c", x)
	k.call(0, k.mv(c))
	want(t, k.tb, msg)
}

// A closure that changes what it borrowed, used by a task: in the task's entry
// function a borrow of it is exclusive.
func TestChangerInTask(t *testing.T) {
	for _, changes := range []bool{true, false} {
		k := newKit(nil)
		mref := k.u.Ref(k.s)
		if changes {
			mref = k.u.RefMut(k.s)
		}
		caps, fref := k.u.Tuple(mref), k.u.Ref(k.fn)
		x, m, c := k.local("x", k.s), k.local("", mref), k.local("", caps)
		e, fv, r := k.local("", k.u.Ref(caps)), k.local("fv", k.fn), k.local("", fref)
		sc := k.local("scope", k.u.RawPtr(k.u.Basic(types.Uint8)))
		k.str(x)
		k.ref(m, mir.L(x), changes)
		k.assign(c, &mir.Aggregate{Type: caps, Elems: []mir.Operand{k.mv(m)}})
		k.ref(e, mir.L(c), false)
		k.assign(fv, &mir.FuncVal{Type: k.fn, Sym: "c", Env: k.cp(e)})
		k.ref(r, mir.L(fv), false)
		k.add(&mir.Hold{Holder: sc, Args: []mir.Operand{k.cp(r)}})
		k.add(&mir.Call{Dst: mir.L(0), Sym: "rt_task_new", Pos: k.pos(),
			Args: []mir.Operand{{Kind: mir.OpConst, Const: mir.FnSym("task"), Type: k.u.RawPtr(k.u.Basic(types.Uint8))}}})
		k.add(&mir.Keep{Local: sc})
		k.end()

		// The entry takes the arguments and lends the closure twice.
		g := kit{newTB(nil, k.u), k.s, k.fn}
		g.f.Sym = "task"
		args := k.u.Tuple(fref)
		p := g.param("args", k.u.RawPtr(args))
		a, b := g.local("a", fref), g.local("b", fref)
		from := field(g.deref(p), 0, fref)
		g.use(a, mir.Operand{Kind: mir.OpCopy, Place: from, Type: fref})
		g.use(b, mir.Operand{Kind: mir.OpCopy, Place: from, Type: fref})
		g.call(0, g.cp(a), g.cp(b))
		g.end()

		prog := &mir.Program{U: k.u, Funcs: []*mir.Func{k.f, g.f},
			BySym: map[string]*mir.Func{"t": k.f, "task": g.f}}
		if got := len(errorsOf(prog)) > 0; got != changes {
			t.Errorf("closure changes its capture %v: errors %v", changes, errorsOf(prog))
		}
	}
}

func errorsOf(p *mir.Program) (out []string) {
	d := discard()
	Check(p, d)
	for _, x := range d.Diags {
		out = append(out, x.Msg)
	}
	return out
}
