package own

import (
	"bytes"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// tb builds one function by hand.
type tb struct {
	u    *types.Universe
	f    *mir.Func
	b    *mir.Block
	line int
}

func newTB(result *types.Type, u *types.Universe) *tb {
	f := &mir.Func{Sym: "t"}
	if result == nil {
		result = u.Basic(types.Void)
	}
	f.NewLocal("", result, ast.Pos{})
	t := &tb{u: u, f: f}
	t.b = f.NewBlock()
	return t
}

func (t *tb) pos() ast.Pos                               { t.line++; return ast.Pos{File: "t.alloy", Line: t.line, Col: 1} }
func (t *tb) local(n string, ty *types.Type) mir.LocalID { return t.f.NewLocal(n, ty, ast.Pos{}) }
func (t *tb) param(n string, ty *types.Type) mir.LocalID {
	t.f.NParams++
	return t.local(n, ty)
}
func (t *tb) add(s mir.Stmt) { t.b.Stmts = append(t.b.Stmts, s) }

func (t *tb) cp(l mir.LocalID) mir.Operand {
	return mir.Operand{Kind: mir.OpCopy, Place: mir.L(l), Type: t.f.Locals[l].Type}
}
func (t *tb) mv(l mir.LocalID) mir.Operand {
	o := t.cp(l)
	o.Kind = mir.OpMove
	return o
}
func (t *tb) int(v int64) mir.Operand {
	return mir.Operand{Kind: mir.OpConst, Type: t.u.Basic(types.Int64), Const: v}
}
func (t *tb) lit() mir.Operand {
	return mir.Operand{Kind: mir.OpConst, Type: t.u.Basic(types.String), Const: "x"}
}
func (t *tb) assign(dst mir.LocalID, x mir.Rvalue) {
	t.add(&mir.Assign{Dst: mir.L(dst), X: x, Pos: t.pos()})
}
func (t *tb) str(dst mir.LocalID)                { t.assign(dst, &mir.Use{X: t.lit()}) }
func (t *tb) use(dst mir.LocalID, o mir.Operand) { t.assign(dst, &mir.Use{X: o}) }
func (t *tb) ref(dst mir.LocalID, p mir.Place, mut bool) {
	t.assign(dst, &mir.Ref{Place: p, Mut: mut})
}
func (t *tb) call(dst mir.LocalID, args ...mir.Operand) {
	t.add(&mir.Call{Dst: mir.L(dst), Sym: "f", Args: args, Pos: t.pos()})
}
func (t *tb) drop(l mir.LocalID) { t.add(&mir.Drop{Place: mir.L(l), Pos: t.pos()}) }
func (t *tb) dead(l mir.LocalID) { t.add(&mir.StorageDead{Local: l, Pos: t.pos()}) }
func (t *tb) end() {
	if t.b.Term == nil {
		t.b.Term = &mir.Return{}
	}
}

func (t *tb) prog() *mir.Program {
	return &mir.Program{U: t.u, Funcs: []*mir.Func{t.f}}
}

// want runs Check; "" means no errors, else a substring of the output.
func want(t *testing.T, b *tb, sub string) {
	t.Helper()
	b.end()
	var d diag.List
	Check(b.prog(), &d)
	var out bytes.Buffer
	d.Print(&out)
	if sub == "" {
		if d.HasErrors() {
			t.Errorf("unexpected errors:\n%s", out.String())
		}
	} else if !strings.Contains(out.String(), sub) {
		t.Errorf("want %q, got:\n%s", sub, out.String())
	}
}

func TestMoves(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)

	b := newTB(nil, u)
	a, c := b.local("a", s), b.local("b", s)
	b.str(a)
	b.use(c, b.mv(a))
	b.use(c, b.mv(a))
	want(t, b, `use of moved value "a"`)

	b = newTB(nil, u)
	a, c = b.local("a", s), b.local("b", s)
	b.str(a)
	b.use(c, b.mv(a))
	b.str(a)
	b.use(c, b.mv(a))
	want(t, b, "")

	b = newTB(nil, u)
	a, c = b.local("a", s), b.local("b", s)
	b.use(c, b.mv(a))
	want(t, b, `"a" is used before`)

	// Moved on one branch only.
	b = newTB(nil, u)
	cond := b.param("c", u.Basic(types.Bool))
	a, c = b.local("a", s), b.local("b", s)
	b.str(a)
	then, join := b.f.NewBlock(), b.f.NewBlock()
	b.b.Term = &mir.If{Cond: b.cp(cond), Then: then, Else: join}
	b.b = then
	b.use(c, b.mv(a))
	b.b.Term = &mir.Goto{To: join}
	b.b = join
	b.use(c, b.mv(a))
	want(t, b, "moved on line 2")

	// Moved in a loop.
	b = newTB(nil, u)
	cond = b.param("c", u.Basic(types.Bool))
	a, c = b.local("a", s), b.local("b", s)
	b.str(a)
	head, body, exit := b.f.NewBlock(), b.f.NewBlock(), b.f.NewBlock()
	head.Loop = true
	b.b.Term = &mir.Goto{To: head}
	head.Term = &mir.If{Cond: b.cp(cond), Then: body, Else: exit}
	b.b = body
	b.use(c, b.mv(a))
	b.b.Term = &mir.Goto{To: head}
	b.b = exit
	want(t, b, "earlier pass of the loop")
}

// borrow of a list, then mutation while the borrow is still needed.
func TestBorrowConflict(t *testing.T) {
	u := types.NewUniverse()
	i := u.Basic(types.Int64)
	list := u.List(i)
	mk := func(useAfter bool) *tb {
		b := newTB(nil, u)
		nums := b.local("nums", list)
		first := b.local("first", u.Ref(list))
		m := b.local("", u.RefMut(list))
		x := b.local("x", i)
		b.assign(nums, &mir.Aggregate{Type: list})
		b.ref(first, mir.L(nums), false)
		b.ref(m, mir.L(nums), true)
		b.call(0, b.mv(m), b.int(1))
		if useAfter {
			b.assign(x, &mir.Len{Place: mir.L(first).With(mir.Proj{Kind: mir.ProjDeref, Type: list})})
		}
		return b
	}
	want(t, mk(true), `cannot change "nums" while "first" still refers to it`)
	want(t, mk(false), "")
}

func TestTwoPhase(t *testing.T) {
	u := types.NewUniverse()
	i := u.Basic(types.Int64)
	list := u.List(i)
	b := newTB(nil, u)
	v := b.local("v", list)
	m := b.local("", u.RefMut(list))
	n := b.local("", i)
	b.assign(v, &mir.Aggregate{Type: list})
	b.ref(m, mir.L(v), true)
	b.assign(n, &mir.Len{Place: mir.L(v)})
	b.call(0, b.mv(m), b.cp(n))
	b.ref(m, mir.L(v), true) // sequential mutable borrows are fine
	b.call(0, b.mv(m), b.cp(n))
	want(t, b, "")

	// f(&mut v, &v)
	b = newTB(nil, u)
	v = b.local("v", list)
	m = b.local("", u.RefMut(list))
	r := b.local("", u.Ref(list))
	b.assign(v, &mir.Aggregate{Type: list})
	b.ref(m, mir.L(v), true)
	b.ref(r, mir.L(v), false)
	b.call(0, b.mv(m), b.cp(r))
	want(t, b, "twice")

	// f(&mut v, &mut v)
	b = newTB(nil, u)
	v = b.local("v", list)
	m = b.local("", u.RefMut(list))
	m2 := b.local("", u.RefMut(list))
	b.assign(v, &mir.Aggregate{Type: list})
	b.ref(m, mir.L(v), true)
	b.ref(m2, mir.L(v), true)
	b.call(0, b.mv(m), b.mv(m2))
	want(t, b, "cannot")
}

func TestReturnBorrow(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	// Returning a borrow of a local.
	b := newTB(u.Ref(s), u)
	a := b.local("a", s)
	b.str(a)
	b.ref(0, mir.L(a), false)
	b.drop(a)
	b.dead(a)
	want(t, b, `cannot return a reference to local variable "a"`)

	// Derived from a parameter.
	b = newTB(u.Ref(s), u)
	p := b.param("p", u.Ref(s))
	b.ref(0, mir.L(p).With(mir.Proj{Kind: mir.ProjDeref, Type: s}), false)
	want(t, b, "")

	// A call result borrows from its argument.
	b = newTB(u.Ref(s), u)
	a = b.local("a", s)
	r := b.local("", u.Ref(s))
	b.str(a)
	b.ref(r, mir.L(a), false)
	b.call(0, b.cp(r))
	b.dead(a)
	want(t, b, "local variable")
}

func TestDeadAndMoveWhileBorrowed(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	b := newTB(nil, u)
	r := b.local("r", u.Ref(s))
	a, r2 := b.local("a", s), b.local("", u.Ref(s))
	b.str(a)
	b.ref(r, mir.L(a), false)
	b.drop(a)
	b.dead(a)
	b.use(r2, b.cp(r))
	b.call(0, b.cp(r2))
	want(t, b, "does not live long enough")

	b = newTB(nil, u)
	a = b.local("a", s)
	r = b.local("r", u.Ref(s))
	c := b.local("c", s)
	b.str(a)
	b.ref(r, mir.L(a), false)
	b.use(c, b.mv(a))
	b.call(0, b.cp(r))
	want(t, b, `cannot move "a"`)
}

func TestStoreThroughParam(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	ref := u.Ref(s)
	// *out = &local
	b := newTB(nil, u)
	out := b.param("out", u.RefMut(ref))
	a := b.local("a", s)
	r := b.local("", ref)
	b.str(a)
	b.ref(r, mir.L(a), false)
	b.add(&mir.Assign{Dst: mir.L(out).With(mir.Proj{Kind: mir.ProjDeref, Type: ref}), X: &mir.Use{X: b.cp(r)}, Pos: b.pos()})
	want(t, b, "outlives this function")
}

func TestDisjointFieldsAndHold(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	pt, _ := u.NamedType(types.Struct, "P")
	pt.Named.Fields = []types.Field{{Name: "a", Type: s}, {Name: "b", Type: s}}
	field := func(l mir.LocalID, n int) mir.Place {
		return mir.L(l).With(mir.Proj{Kind: mir.ProjField, N: n, Type: s})
	}
	b := newTB(nil, u)
	p := b.local("p", pt)
	ra, rb := b.local("ra", u.RefMut(s)), b.local("rb", u.RefMut(s))
	b.assign(p, &mir.Aggregate{Type: pt})
	b.ref(ra, field(p, 0), true)
	b.ref(rb, field(p, 1), true)
	b.call(0, b.mv(ra), b.mv(rb))
	want(t, b, "")

	// A task holds its mutable borrow until the scope ends.
	b = newTB(nil, u)
	x := b.local("x", s)
	m := b.local("", u.RefMut(s))
	sc := b.local("scope", u.RawPtr(u.Basic(types.Uint8)))
	b.str(x)
	b.ref(m, mir.L(x), true)
	b.add(&mir.Hold{Holder: sc, Args: []mir.Operand{b.cp(m)}})
	y := b.local("y", s)
	b.use(y, b.mv(x))
	b.add(&mir.Keep{Local: sc})
	want(t, b, "a running task")
}

func TestElaborate(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	count := func(f *mir.Func) (drops, ifs int) {
		for _, bl := range f.Blocks {
			for _, st := range bl.Stmts {
				if _, ok := st.(*mir.Drop); ok {
					drops++
				}
			}
			if _, ok := bl.Term.(*mir.If); ok {
				ifs++
			}
		}
		return
	}
	// Moved: the drop goes away.
	b := newTB(nil, u)
	a, c := b.local("a", s), b.local("b", s)
	b.str(a)
	b.use(c, b.mv(a))
	b.drop(c)
	b.drop(a)
	b.end()
	Elaborate(b.prog())
	if d, i := count(b.f); d != 1 || i != 0 {
		t.Errorf("moved: drops=%d ifs=%d", d, i)
	}
	// Conditionally moved: flag test.
	b = newTB(nil, u)
	cond := b.param("c", u.Basic(types.Bool))
	a, c = b.local("a", s), b.local("b", s)
	b.str(a)
	then, join := b.f.NewBlock(), b.f.NewBlock()
	b.b.Term = &mir.If{Cond: b.cp(cond), Then: then, Else: join}
	b.b = then
	b.use(c, b.mv(a))
	b.drop(c)
	b.b.Term = &mir.Goto{To: join}
	b.b = join
	b.drop(a)
	b.end()
	Elaborate(b.prog())
	if d, i := count(b.f); d != 2 || i != 2 {
		t.Errorf("conditional: drops=%d ifs=%d", d, i)
	}
}
