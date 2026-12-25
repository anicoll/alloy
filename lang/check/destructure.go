package check

import (
	"fmt"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// structParts gives the pattern for every field of t, nil for those the pattern
// doesn't look at, or why the pattern doesn't fit.
func (f *fn) structParts(p *ast.StructPat, t *types.Type) ([]ast.Pattern, string) {
	c := f.c
	nt := p.Type.(*ast.NamedType)
	to, _ := c.lookupType(&f.tscope, nt, true).(*typeObj)
	if t.Kind != types.Struct || c.isIface(t) {
		return nil, fmt.Sprintf("a pattern %s{..} can't match a %s", typeString(nt), c.ts(t))
	}
	if to == nil || len(nt.Args) > 0 || len(to.d.TypeParams) == 0 {
		switch want := c.resolve(&f.tscope, nt); want {
		case t:
		case c.bad:
			return nil, fmt.Sprintf("%s is not a type that can match a %s", typeString(nt), c.ts(t))
		default:
			return nil, fmt.Sprintf("a pattern %s{..} can't match a %s", typeString(nt), c.ts(t))
		}
	} else if origin(t) != to {
		return nil, fmt.Sprintf("a pattern %s{..} can't match a %s", typeString(nt), c.ts(t))
	}
	fs := t.Named.Fields
	parts := make([]ast.Pattern, len(fs))
	for i, a := range p.Fields {
		at := i
		if a.Name != "" {
			at = fieldNamed(t, a.Name)
			if at < 0 {
				return nil, fmt.Sprintf("%s has no field %s", c.ts(t), a.Name)
			}
		} else if at >= len(fs) {
			return nil, fmt.Sprintf("%s has %s, the pattern has %d", c.ts(t), plural(len(fs), "field"), len(p.Fields))
		}
		if (a.Name == "") != (p.Fields[0].Name == "") {
			return nil, "give either all fields names or none"
		}
		if !f.visible(t.Named.Pkg, fs[at].Name) {
			return nil, fmt.Sprintf("field %s of %s is not exported", fs[at].Name, c.ts(t))
		}
		if parts[at] != nil {
			return nil, fmt.Sprintf("field %s is given twice", fs[at].Name)
		}
		parts[at] = a.Pat
	}
	if !p.Rest {
		for i, x := range parts {
			if x == nil {
				return nil, fmt.Sprintf("the pattern leaves out field %s; end it with .. to ignore the other fields", fs[i].Name)
			}
		}
	}
	return parts, ""
}

func fieldNamed(t *types.Type, name string) int {
	for i, fd := range t.Named.Fields {
		if fd.Name == name {
			return i
		}
	}
	return -1
}

func movesOut(p hir.Pat) bool {
	some := func(ps []hir.Pat) bool {
		for _, x := range ps {
			if movesOut(x) {
				return true
			}
		}
		return false
	}
	switch p := p.(type) {
	case *hir.BindPat:
		return p.Mode == hir.BindMove
	case *hir.TuplePat:
		return some(p.Args)
	case *hir.VariantPat:
		return some(p.Args)
	case *hir.DerefPat:
		return movesOut(p.X)
	}
	return false
}

// destructure declares the names of a pattern that always matches, in the
// current block. Parts of a place are borrowed, those of a value are moved out.
func (f *fn) destructure(p ast.Pattern, o *opd, pos ast.Pos) {
	c := f.c
	fail := func(format string, args ...any) {
		f.errf(p.Position(), format, args...)
		f.quietly(func() { f.bindAll(p) })
	}
	if o.isBad(c) {
		f.bindAll(p)
		return
	}
	var subs []ast.Pattern
	switch p := p.(type) {
	case *ast.WildPat:
		f.let("_", f.bindValue(o), o, pos)
		return
	case *ast.BindPat:
		if v := f.scope.vars[p.Name]; v != nil {
			v.noUse = true
			fail("%s is already declared in this block", p.Name)
			return
		}
		f.let(p.Name, f.bindValue(o), o, p.Pos)
		return
	case *ast.TuplePat, *ast.StructPat:
	default:
		fail("this pattern may not match; use match, or if pattern := x { .. }")
		return
	}
	if o.cv != nil {
		x := f.toValue(o)
		o = val(x, x.Type(), o.pos)
	}
	for f.canDeref(o.t) {
		if !o.place && o.t.Kind != types.Ref {
			o = f.hidden("b", o)
		}
		o = f.deref(o)
	}
	switch p := p.(type) {
	case *ast.TuplePat:
		if o.t.Kind != types.Tuple {
			fail("a tuple pattern can't match a %s", c.ts(o.t))
			return
		}
		if len(p.Elems) != len(o.t.Elems) {
			fail("%s in the pattern, but the tuple has %d", plural(len(p.Elems), "part"), len(o.t.Elems))
			return
		}
		subs = p.Elems
	case *ast.StructPat:
		var why string
		if subs, why = f.structParts(p, o.t); why != "" {
			fail("%s", why)
			return
		}
		if o.t.Named.DropFn != "" && !o.place { // it dies as a whole, at the end of the block
			o = f.hidden("s", o)
		}
	}
	if o.place {
		for i, s := range subs {
			if s != nil {
				f.destructure(s, f.field(o, i), pos)
			}
		}
		return
	}
	lt := &hir.LetTuple{Init: o.x, Pos: pos, Extend: o.t.HoldsBorrow()}
	f.emit(lt)
	var rest []func()
	for i, s := range subs {
		t := f.partType(o.t, i)
		if _, wild := s.(*ast.WildPat); wild || s == nil {
			lt.Locals = append(lt.Locals, nil)
			continue
		}
		l := &hir.Local{Name: "part", Type: t, Pos: pos}
		if b, ok := s.(*ast.BindPat); ok && f.scope.vars[b.Name] == nil {
			v := f.declare(b.Name, t, b.Pos)
			l = v.local
			v.borrows = o.borrows
		} else {
			rest = append(rest, func() { f.destructure(s, val(f.readLocal(l, pos), t, pos), pos) })
		}
		lt.Locals = append(lt.Locals, l)
	}
	for _, r := range rest {
		r()
	}
}

func (f *fn) partType(t *types.Type, i int) *types.Type {
	if t.Kind == types.Tuple {
		return t.Elems[i]
	}
	return t.Named.Fields[i].Type
}

// rangePatterns gives the patterns of a range loop hidden names, which are
// taken apart at the start of the body. An element the loop owns is moved out
// of, a borrowed one stays borrowed.
func rangePatterns(s *ast.RangeStmt) *ast.RangeStmt {
	r := *s
	r.KeyPat, r.ValuePat = nil, nil
	body := &ast.Block{Pos: s.Body.Pos}
	name := func(n string, p ast.Pattern, hidden string) string {
		if p == nil {
			return n
		}
		body.Stmts = append(body.Stmts, &hook{func(f *fn) {
			id := &ast.Ident{Pos: p.Position(), Name: hidden}
			o := f.expr(id, nil)
			if !o.isBad(f.c) && o.t != nil && o.t.Kind != types.Ref && !f.c.isCopy(o.t) {
				o = f.expr(&ast.Call{Pos: id.Pos, Fun: &ast.Ident{Pos: id.Pos, Name: "move"}, Args: []ast.Expr{id}}, nil)
			}
			f.destructure(p, o, p.Position())
		}})
		return hidden
	}
	r.Key = name(s.Key, s.KeyPat, "$k")
	r.Value = name(s.Value, s.ValuePat, "$v")
	body.Stmts = append(body.Stmts, s.Body)
	r.Body = body
	return &r
}
