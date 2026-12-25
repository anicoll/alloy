package codegen

import (
	"testing"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Which accesses may claim to be inside or outside a block of plain numbers.
func TestPlaceKinds(t *testing.T) {
	p := newProg()
	u := p.u
	integer := u.Basic(types.Int64)
	ints := u.List(integer)
	rows := u.List(ints)
	arr := u.Array(4, integer)
	mixed := p.structT("Mixed", integer, arr, ints)
	f := p.fn("f", u.Basic(types.Void), u.RefMut(rows), u.RefMut(integer), u.RefMut(mixed), u.RawPtr(integer))
	i := f.n(0)
	place := func(l id, js ...mir.Proj) mir.Place { return mir.Place{Local: l, Proj: js} }
	elem := f.let(u.RefMut(integer), &mir.Ref{Place: place(1, deref(rows), index(i, ints), index(i, integer)), Mut: true})
	f.ret()
	g := &gen{p: p.p, layouts: map[*types.Type]*layout{}, plains: map[*types.Type]bool{}}
	e := &fn{g: g, f: f.f}
	e.kinds()
	for _, c := range []struct {
		name string
		p    mir.Place
		want blockKind
	}{
		{"row header", place(1, deref(rows), index(i, ints)), outside},
		{"number in a row", place(1, deref(rows), index(i, ints), index(i, integer)), inPlain},
		{"through a borrow of that number", place(elem, deref(integer)), inPlain},
		{"mut int parameter", place(2, deref(integer)), unsure},
		{"raw pointer", place(4, deref(integer)), unsure},
		{"field beside a header", place(3, deref(mixed), field(0, integer)), outside},
		{"element of an inline array", place(3, deref(mixed), field(1, arr), index(i, integer)), unsure},
		{"list in a field", place(3, deref(mixed), field(2, ints), index(i, integer)), inPlain},
	} {
		if got := e.placeKind(c.p, e.points); got != c.want {
			t.Errorf("%s: kind %d, want %d", c.name, got, c.want)
		}
	}
	if !hasArray(mixed) || hasArray(rows) {
		t.Error("hasArray")
	}
}
