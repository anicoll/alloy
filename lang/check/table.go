package check

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// constTable is `const t = [N]T{..}` of numbers, bools or strings: read-only
// data in the executable. A use is a place behind a shared borrow of it.
func (f *fn) constTable(d *ast.ConstDecl, o *opd) (*opd, bool) {
	c := f.c
	lit, ok := o.x.(*hir.ArrayLit)
	if !ok || d.Type != nil && c.resolve(&f.tscope, d.Type) != o.t {
		return nil, false
	}
	t := o.t
	if e := t.Elem; !e.IsNumber() && e.Kind != types.Bool && e.Kind != types.String {
		return nil, false
	}
	tab := &hir.Table{Type: t}
	for _, x := range lit.Elems {
		k, ok := x.(*hir.Const)
		if !ok {
			return nil, false
		}
		tab.Values = append(tab.Values, k.V)
	}
	ref := &hir.Intrinsic{T: ht(c.U.Ref(t), d.Pos), Op: hir.StaticRef, Args: []hir.Expr{f.intConst(int64(len(c.tables)), d.Pos)}}
	c.tables = append(c.tables, tab)
	return &opd{x: &hir.Deref{T: ht(t, d.Pos), X: ref}, t: t, pos: d.Pos, name: d.Name, place: true,
		ro: "it is a constant", fparam: -1}, true
}
