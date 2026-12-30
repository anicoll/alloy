package check

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// constTable is a const that isn't one number or string: an array, list, struct
// or tuple of numbers, bools, strings, enums without data and more of these. It is
// read-only data in the executable. A use is a place behind a shared borrow.
func (f *fn) constTable(d *ast.ConstDecl, o *opd) (*opd, bool) {
	c := f.c
	if o.x == nil || d.Type != nil && c.resolve(&f.tscope, d.Type) != o.t || !c.tableType(o.t) {
		return nil, false
	}
	v, ok := c.tableValue(o.x)
	if !ok {
		return nil, false
	}
	t := o.t
	ref := &hir.Intrinsic{T: ht(c.U.Ref(t), d.Pos), Op: hir.StaticRef, Args: []hir.Expr{f.intConst(int64(len(c.tables)), d.Pos)}}
	c.tables = append(c.tables, &hir.Table{Type: t, Value: v})
	return &opd{x: &hir.Deref{T: ht(t, d.Pos), X: ref}, t: t, pos: d.Pos, name: d.Name, place: true,
		ro: "it is a constant", fparam: -1}, true
}

// tableType reports whether values of t can be read-only data. Nothing in one
// is ever freed (lists have capacity 0), so a type with a drop method can't.
func (c *checker) tableType(t *types.Type) bool {
	return c.tableTypeIn(t, map[*types.Type]bool{})
}

// tableTypeIn takes a type that holds itself through a list to be fine as far
// as that goes: its other parts decide.
func (c *checker) tableTypeIn(t *types.Type, seen map[*types.Type]bool) bool {
	if seen[t] {
		return true
	}
	seen[t] = true
	switch t.Kind {
	case types.Bool, types.String:
		return true
	case types.Array, types.List:
		return c.tableTypeIn(t.Elem, seen)
	case types.Tuple:
		for _, e := range t.Elems {
			if !c.tableTypeIn(e, seen) {
				return false
			}
		}
		return true
	case types.Struct:
		if t.Named.DropFn != "" || t.Named.Iface {
			return false
		}
		for _, fd := range t.Named.Fields {
			if !c.tableTypeIn(fd.Type, seen) {
				return false
			}
		}
		return true
	case types.Enum:
		return t.Named.DropFn == "" && emptyVariants(t)
	}
	return t.IsNumber()
}

func (c *checker) tableValue(x hir.Expr) (any, bool) {
	list := func(xs []hir.Expr) (any, bool) {
		vs := []any{}
		for _, x := range xs {
			v, ok := c.tableValue(x)
			if !ok {
				return nil, false
			}
			vs = append(vs, v)
		}
		return vs, true
	}
	switch x := x.(type) {
	case *hir.Const:
		if x.Folded {
			return nil, false
		}
		return x.V, true
	case *hir.ArrayLit:
		return list(x.Elems)
	case *hir.ListLit:
		return list(x.Elems)
	case *hir.Repeat:
		return nil, x.X == nil
	case *hir.StructLit:
		return list(x.Fields)
	case *hir.EnumLit:
		return hir.TableTag(x.Variant), len(x.Args) == 0
	case *hir.Copy: // another constant
		if d, ok := x.Place.(*hir.Deref); ok {
			if in, ok := d.X.(*hir.Intrinsic); ok && in.Op == hir.StaticRef {
				return c.tables[in.Args[0].(*hir.Const).V.(int64)].Value, true
			}
		}
	}
	return nil, false
}
