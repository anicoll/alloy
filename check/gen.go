package check

import (
	"go/constant"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Generated functions: clone, ==, ordering, hashing and the variant number.
// They are named clone$T and so on, and made once per type.

// generated returns the function kind$t, building it on first use. params are
// lowered types.
func (c *checker) generated(kind string, t *types.Type, params []*types.Type, res *types.Type, pos ast.Pos, body func(f *fn, ps []*opd) hir.Expr) *hir.Func {
	sym := kind + "$" + t.String()
	if h := c.gen[sym]; h != nil {
		return h
	}
	h := &hir.Func{Sym: sym, Pos: pos, Result: res}
	c.gen[sym] = h
	f := c.synth(h, pos)
	var ps []*opd
	for i, p := range params {
		l := &hir.Local{Name: string(rune('a' + i)), Type: p, Pos: pos}
		h.Params = append(h.Params, l)
		o := f.synthVar(l)
		if p.Kind == types.Ref {
			o = f.deref(o)
		}
		ps = append(ps, o)
	}
	f.finish(body(f, ps))
	return h
}

func (f *fn) callGen(h *hir.Func, pos ast.Pos, args ...*opd) *opd {
	var xs []hir.Expr
	for i, a := range args {
		xs = append(xs, f.use(a, h.Params[i].Type, ""))
	}
	return val(f.callHIR(pos, h, xs...), h.Result, pos)
}

func (c *checker) readParam(t *types.Type) *types.Type { return c.lowerParam(ast.ModeBorrow, t) }

// boolean and (x && y) that drops constant sides.
func (f *fn) and(x, y hir.Expr, pos ast.Pos) hir.Expr {
	if x == nil {
		return y
	}
	return &hir.Logic{T: ht(f.c.tBool, pos), And: true, X: x, Y: y}
}

func (f *fn) boolConst(b bool, pos ast.Pos) hir.Expr {
	return &hir.Const{T: ht(f.c.tBool, pos), V: b}
}

// parts binds the payload of variant i of a matched place and gives the operands.
func (f *fn) variantParts(t *types.Type, i int, pos ast.Pos, use bool) (hir.Pat, []*opd) {
	p := &hir.VariantPat{Type: t, Variant: i}
	var ps []*opd
	for _, pt := range t.Named.Variants[i].Types {
		if !use {
			p.Args = append(p.Args, &hir.WildPat{})
			continue
		}
		l := &hir.Local{Name: "x", Type: pt, Pos: pos}
		mode := hir.BindCopy
		if !f.c.isCopy(pt) {
			l.Type, mode = f.c.U.Ref(pt), hir.BindRef
		}
		p.Args = append(p.Args, &hir.BindPat{Local: l, Mode: mode})
		o := f.synthVar(l)
		if mode == hir.BindRef {
			o = f.deref(o)
		}
		ps = append(ps, o)
	}
	return p, ps
}

func emptyVariants(t *types.Type) bool {
	for _, v := range t.Named.Variants {
		if len(v.Types) > 0 {
			return false
		}
	}
	return true
}

// tagOf is the variant number of an enum operand.
func (f *fn) tagOf(o *opd, pos ast.Pos) hir.Expr {
	c := f.c
	if o.t.Kind != types.Enum {
		return f.intConst(0, pos)
	}
	h := c.generated("tag", o.t, []*types.Type{c.readParam(o.t)}, c.tInt, pos, func(g *fn, ps []*opd) hir.Expr {
		m := &hir.Match{T: ht(c.tInt, pos), X: ps[0].x, Exhaustive: true}
		for i := range o.t.Named.Variants {
			p, _ := g.variantParts(o.t, i, pos, false)
			m.Arms = append(m.Arms, &hir.Arm{Pat: p, Body: g.intConst(int64(i), pos)})
		}
		return m
	})
	h.Inline = true
	return f.callGen(h, pos, o).x
}

// ---- comparison ----

// compare is x op y for operands of the same type.
func (f *fn) compare(op string, x, y *opd, pos ast.Pos) *opd {
	c := f.c
	t := x.t
	b := func(e hir.Expr) *opd { return val(e, c.tBool, pos) }
	eq := op == "==" || op == "!="
	if t.IsNumber() || t.Kind == types.RawPtr || eq && t.Kind == types.Bool {
		return b(&hir.Binary{T: ht(c.tBool, pos), Op: op, X: f.toValue(x), Y: f.toValue(y)})
	}
	if eq {
		if why := c.whyNotComparable(t); why != "" {
			r := f.bad(pos, "%s", why)
			switch t.Kind {
			case types.Box:
				r.help(f, "compare what is in the boxes: *a == *b")
			case types.List:
				r.help(f, "use slices.Equal(a, b)")
			}
			return r
		}
		e := f.equal(x, y, pos)
		if op == "!=" {
			e = &hir.Unary{T: ht(c.tBool, pos), Op: "!", X: e}
		}
		return b(e)
	}
	if !c.isOrdered(t) {
		return f.bad(pos, "operator %s doesn't work on %s", op, f.describe(x))
	}
	return b(&hir.Binary{T: ht(c.tBool, pos), Op: op, X: f.order(x, y, pos), Y: f.intConst(0, pos)})
}

func (f *fn) equal(x, y *opd, pos ast.Pos) hir.Expr {
	c := f.c
	t := x.t
	switch t.Kind {
	case types.Ref:
		return f.equal(f.deref(x), f.deref(y), pos)
	case types.String:
		return f.preludeCall(pos, "__str_eq", f.asString(x), f.asString(y)).x
	case types.Struct, types.Tuple, types.Enum, types.Array:
	default:
		return &hir.Binary{T: ht(c.tBool, pos), Op: "==", X: f.toValue(x), Y: f.toValue(y)}
	}
	if t.Kind == types.Enum && emptyVariants(t) {
		return &hir.Binary{T: ht(c.tBool, pos), Op: "==", X: f.tagOf(x, pos), Y: f.tagOf(y, pos)}
	}
	p := c.readParam(t)
	h := c.generated("eq", t, []*types.Type{p, p}, c.tBool, pos, func(g *fn, ps []*opd) hir.Expr {
		a, b := ps[0], ps[1]
		if t.Kind == types.Array {
			g.count_(g.intOpd(t.Len, pos), pos, func(i *opd) {
				ne := &hir.Unary{T: ht(c.tBool, pos), Op: "!", X: g.equal(g.elem(a, g.take(i, ""), true, pos), g.elem(b, g.take(i, ""), true, pos), pos)}
				g.emit(&hir.IfStmt{Cond: ne, Then: &hir.Block{Stmts: []hir.Stmt{&hir.Return{Value: g.boolConst(false, pos), Pos: pos}}}})
			})
			return g.boolConst(true, pos)
		}
		if t.Kind != types.Enum {
			var all hir.Expr
			for i := range numParts(t) {
				all = g.and(all, g.equal(g.field(a, i), g.field(b, i), pos), pos)
			}
			if all == nil {
				return g.boolConst(true, pos)
			}
			return all
		}
		m := &hir.Match{T: ht(c.tBool, pos), X: a.x, Exhaustive: true}
		for i := range t.Named.Variants {
			pa, xs := g.variantParts(t, i, pos, true)
			pb, ys := g.variantParts(t, i, pos, true)
			var all hir.Expr
			for j := range xs {
				all = g.and(all, g.equal(xs[j], ys[j], pos), pos)
			}
			if all == nil {
				all = g.boolConst(true, pos)
			}
			in := &hir.Match{T: ht(c.tBool, pos), X: b.x, Exhaustive: true, Arms: []*hir.Arm{{Pat: pb, Body: all}}}
			if len(t.Named.Variants) > 1 {
				in.Arms = append(in.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: g.boolConst(false, pos)})
			}
			m.Arms = append(m.Arms, &hir.Arm{Pat: pa, Body: in})
		}
		return m
	})
	return f.callGen(h, pos, x, y).x
}

func numParts(t *types.Type) int {
	if t.Kind == types.Tuple {
		return len(t.Elems)
	}
	return len(t.Named.Fields)
}

// asString lets library functions that take a string read a value of a type
// declared as `type ID string`.
func (f *fn) asString(o *opd) *opd {
	if o.t == nil {
		return o
	}
	if o.cv == nil {
		o = f.noRef(o)
	}
	if o.t.Kind != types.String || o.t == f.c.tString {
		return o
	}
	s := *o
	s.t = f.c.tString
	return &s
}

// order is a negative, zero or positive int.
func (f *fn) order(x, y *opd, pos ast.Pos) hir.Expr {
	c := f.c
	t := x.t
	switch t.Kind {
	case types.Ref:
		return f.order(f.deref(x), f.deref(y), pos)
	case types.String:
		return f.preludeCall(pos, "__str_cmp", f.asString(x), f.asString(y)).x
	}
	p := c.readParam(t)
	h := c.generated("cmp", t, []*types.Type{p, p}, c.tInt, pos, func(g *fn, ps []*opd) hir.Expr {
		ret := func(op string, n int64) {
			g.emit(&hir.IfStmt{Cond: &hir.Binary{T: ht(c.tBool, pos), Op: op, X: g.toValue(ps[0]), Y: g.toValue(ps[1])},
				Then: &hir.Block{Stmts: []hir.Stmt{&hir.Return{Value: g.intConst(n, pos), Pos: pos}}}})
		}
		if t.IsNumber() {
			ret("<", -1)
			ret(">", 1)
			return g.intConst(0, pos)
		}
		for i := range numParts(t) {
			d := g.hidden("d", val(g.order(g.field(ps[0], i), g.field(ps[1], i), pos), c.tInt, pos))
			g.emit(&hir.IfStmt{Cond: &hir.Binary{T: ht(c.tBool, pos), Op: "!=", X: g.take(d, ""), Y: g.intConst(0, pos)},
				Then: &hir.Block{Stmts: []hir.Stmt{&hir.Return{Value: g.take(d, ""), Pos: pos}}}})
		}
		return g.intConst(0, pos)
	})
	return f.callGen(h, pos, x, y).x
}

// ---- hashing ----

func (f *fn) hashOf(o *opd, pos ast.Pos) *opd {
	c := f.c
	t := f.typeOf(o)
	if why := c.whyNotComparable(t); why != "" {
		return f.bad(pos, "%s can't be a key: %s", c.ts(t), why)
	}
	hashInt := func(x hir.Expr) *opd {
		if x.Type() != c.tUint {
			x = &hir.Conv{T: ht(c.tUint, pos), X: x}
		}
		return f.preludeCall(pos, "__hash_int", val(x, c.tUint, pos))
	}
	switch {
	case t.IsInt():
		return hashInt(f.toValue(o))
	case t.Kind == types.Bool:
		return hashInt(&hir.If{T: ht(c.tUint, pos), Cond: f.toValue(o), Then: f.uintConst(1, pos), Else: f.uintConst(0, pos)})
	case t.IsFloat(): // 0.0 and -0.0 are equal, so they need one hash: add 0.0
		return f.blockExpr(pos, func() *opd {
			x := f.toValue(o)
			if t.Kind == types.Float32 {
				x = &hir.Conv{T: ht(c.tF64, pos), X: x}
			}
			v := f.hidden("v", val(&hir.Binary{T: ht(c.tF64, pos), Op: "+", X: x, Y: &hir.Const{T: ht(c.tF64, pos), V: 0.0}}, c.tF64, pos))
			fp, up := c.U.RawPtr(c.tF64), c.U.RawPtr(c.tUint)
			p := &hir.Conv{T: ht(up, pos), X: intr(fp, pos, hir.PtrOfPlace, f.borrow(v, true))}
			return hashInt(intr(c.tUint, pos, hir.PtrLoad, p))
		})
	case t.Kind == types.String:
		return f.preludeCall(pos, "__hash_str", f.asString(o))
	case t.Kind == types.Ref:
		return f.hashOf(f.deref(o), pos)
	case t.Kind == types.RawPtr:
		return f.bad(pos, "%s can't be hashed", c.ts(t))
	case t.Kind == types.Enum && emptyVariants(t):
		return hashInt(f.tagOf(o, pos))
	}
	h := c.generated("hash", t, []*types.Type{c.readParam(t)}, c.tUint, pos, func(g *fn, ps []*opd) hir.Expr {
		mix := func(h *opd, part *opd) *opd {
			x := &hir.Binary{T: ht(c.tUint, pos), Op: "^", X: g.toValue(h), Y: g.toValue(part)}
			return g.preludeCall(pos, "__mix", val(x, c.tUint, pos), val(g.uintConst(0x9e3779b97f4a7c15, pos), c.tUint, pos))
		}
		acc := val(g.uintConst(0x243f6a8885a308d3, pos), c.tUint, pos)
		switch t.Kind {
		case types.Array:
			hv := g.hidden("h", acc)
			g.count_(g.intOpd(t.Len, pos), pos, func(i *opd) {
				g.emit(&hir.Assign{Place: hv.x, Pos: pos, Value: mix(hv, g.hashOf(g.elem(ps[0], g.take(i, ""), true, pos), pos)).x})
			})
			return g.take(hv, "")
		case types.Enum:
			m := &hir.Match{T: ht(c.tUint, pos), X: ps[0].x, Exhaustive: true}
			for i := range t.Named.Variants {
				p, xs := g.variantParts(t, i, pos, true)
				a := val(g.uintConst(0x243f6a8885a308d3+uint64(i)*0x9e3779b97f4a7c15, pos), c.tUint, pos)
				for _, x := range xs {
					a = mix(a, g.hashOf(x, pos))
				}
				m.Arms = append(m.Arms, &hir.Arm{Pat: p, Body: a.x})
			}
			return m
		}
		for i := range numParts(t) {
			acc = mix(acc, g.hashOf(g.field(ps[0], i), pos))
		}
		return acc.x
	})
	return f.callGen(h, pos, o)
}

func (f *fn) uintConst(n uint64, pos ast.Pos) hir.Expr {
	return &hir.Const{T: ht(f.c.tUint, pos), V: n}
}

// ---- clone ----

// whyNoClone explains why a type can't be cloned, or returns "".
func (c *checker) whyNoClone(t *types.Type, seen map[*types.Type]bool) string {
	if c.isCopy(t) || seen[t] {
		return ""
	}
	seen[t] = true
	if c.method(t, "clone").obj != nil {
		return ""
	}
	switch t.Kind {
	case types.Func:
		return "a func value can't be cloned"
	case types.Ref:
		return "a mutable borrow can't be cloned"
	case types.List, types.Array, types.Box:
		return c.whyNoClone(t.Elem, seen)
	case types.Tuple:
		for _, e := range t.Elems {
			if why := c.whyNoClone(e, seen); why != "" {
				return why
			}
		}
	case types.Struct, types.Enum:
		if c.isIface(t) {
			return c.ts(t) + " is an interface value; declare clone in the interface to copy it"
		}
		if t.Exclusive() {
			return "it lends its elements exclusively"
		}
		if t.Named.DropFn != "" {
			return c.ts(t) + " has a drop method, so it needs a clone method of its own"
		}
		for _, fd := range t.Named.Fields {
			if why := c.whyNoClone(fd.Type, seen); why != "" {
				return why
			}
		}
		for _, v := range t.Named.Variants {
			for _, e := range v.Types {
				if why := c.whyNoClone(e, seen); why != "" {
					return why
				}
			}
		}
	}
	return ""
}

// cloneOf makes an owned copy of an operand that isn't a borrow itself.
func (f *fn) cloneOf(o *opd, pos ast.Pos) *opd {
	c := f.c
	if o.isBad(c) {
		return o
	}
	if o.cv != nil {
		x := f.toValue(o)
		return val(x, x.Type(), pos)
	}
	t := o.t
	if c.isCopy(t) {
		return val(f.take(o, ""), t, pos)
	}
	if why := c.whyNoClone(t, map[*types.Type]bool{}); why != "" {
		return f.bad(pos, "%s can't be cloned: %s", o.text(), why)
	}
	return f.clone(o, pos)
}

func (f *fn) clone(o *opd, pos ast.Pos) *opd {
	c := f.c
	t := o.t
	if c.isCopy(t) {
		return val(f.take(o, ""), t, pos)
	}
	if c.method(t, "clone").obj != nil {
		return f.callMethod(o, "clone", nil, nil, pos)
	}
	h := c.generated("clone", t, []*types.Type{c.U.Ref(t)}, t, pos, func(g *fn, ps []*opd) hir.Expr {
		v := ps[0]
		switch t.Kind {
		case types.String, types.List:
			elem, ptr, from := c.tByte, hir.StrPtr, hir.StrFromRaw
			if t.Kind == types.List {
				elem, ptr, from = t.Elem, hir.ListPtr, hir.ListFromRaw
			}
			pt := c.U.RawPtr(elem)
			n := g.hidden("n", val(intr(c.tInt, pos, hir.Len, g.borrow(v, false)), c.tInt, pos))
			var empty hir.Expr = &hir.ListLit{T: ht(t, pos)}
			if t.Kind == types.String {
				empty = &hir.Const{T: ht(t, pos), V: ""}
			}
			g.emit(&hir.IfStmt{Cond: &hir.Binary{T: ht(c.tBool, pos), Op: "==", X: g.take(n, ""), Y: g.intConst(0, pos)},
				Then: &hir.Block{Stmts: []hir.Stmt{&hir.Return{Value: empty, Pos: pos}}}})
			p := g.hidden("p", val(&hir.Intrinsic{T: ht(pt, pos), Op: hir.MemAlloc, TArgs: []*types.Type{elem}, Args: []hir.Expr{g.take(n, "")}}, pt, pos))
			if c.isCopy(elem) {
				g.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.MemCopy, g.take(p, ""), intr(pt, pos, ptr, g.borrow(v, false)), g.take(n, ""))})
			} else {
				g.count_(n, pos, func(i *opd) {
					at := intr(pt, pos, hir.PtrAdd, g.take(p, ""), g.take(i, ""))
					g.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.PtrStore, at, g.clone(g.elem(v, g.take(i, ""), true, pos), pos).x)})
				})
			}
			return intr(t, pos, from, g.take(p, ""), g.take(n, ""), g.take(n, ""))
		case types.Box:
			return &hir.BoxNew{T: ht(t, pos), X: g.clone(g.deref(v), pos).x}
		case types.Struct, types.Tuple:
			lit := &hir.StructLit{T: ht(t, pos)}
			for i := range numParts(t) {
				lit.Fields = append(lit.Fields, g.clone(g.field(v, i), pos).x)
			}
			return lit
		case types.Enum:
			m := &hir.Match{T: ht(t, pos), X: v.x, Exhaustive: true}
			for i := range t.Named.Variants {
				p, xs := g.variantParts(t, i, pos, true)
				lit := &hir.EnumLit{T: ht(t, pos), Variant: i}
				for _, x := range xs {
					lit.Args = append(lit.Args, g.clone(x, pos).x)
				}
				m.Arms = append(m.Arms, &hir.Arm{Pat: p, Body: lit})
			}
			return m
		}
		// An array: fill raw storage, so that no zero value is needed.
		pt := c.U.RawPtr(t.Elem)
		out := g.hidden("out", val(&hir.Repeat{T: ht(t, pos)}, t, pos))
		p := g.hidden("p", val(&hir.Conv{T: ht(pt, pos), X: intr(c.U.RawPtr(t), pos, hir.PtrOfPlace, g.borrow(out, true))}, pt, pos))
		g.count_(g.intOpd(t.Len, pos), pos, func(i *opd) {
			at := intr(pt, pos, hir.PtrAdd, g.take(p, ""), g.take(i, ""))
			g.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.PtrStore, at, g.clone(g.elem(v, g.take(i, ""), true, pos), pos).x)})
		})
		return g.take(out, "")
	})
	// The copies go through raw storage, unseen by the borrow checker.
	h.Lends = hir.NewLends(1)
	h.Lends.Written, h.Lends.Result[0] = true, hir.Inside
	return f.callGen(h, pos, o)
}

// ---- zero values ----

// zeroBytes reports whether all-zero memory is the zero value of t.
func (c *checker) zeroBytes(t *types.Type) bool {
	switch t.Kind {
	case types.String, types.List, types.Bool:
		return true
	case types.RawPtr, types.Func, types.Box, types.Ref, types.Void:
		return false
	case types.Array:
		return c.zeroBytes(t.Elem)
	case types.Enum:
		return c.isPrelude(t, "Option") && len(t.Named.Variants) > 0 && t.Named.Variants[0].Name == "None"
	case types.Tuple:
		for _, e := range t.Elems {
			if !c.zeroBytes(e) {
				return false
			}
		}
		return true
	case types.Struct:
		if t.Named.DropFn != "" {
			return false
		}
		for _, fd := range t.Named.Fields {
			if !c.zeroBytes(fd.Type) {
				return false
			}
		}
		return true
	}
	return t.IsNumber()
}

// zero is the zero value of a type, or an error asking for a value for what.
func (f *fn) zero(t *types.Type, pos ast.Pos, what string) *opd {
	c := f.c
	switch {
	case t == c.bad:
		return c.badOpd(pos)
	case c.isIface(t):
		return f.bad(pos, "%s is an interface and has no zero value, so %s needs a value", c.ts(t), what)
	case t.IsNumber():
		return konst(constant.MakeInt64(0), utNone, t, pos)
	case t.Kind == types.Bool:
		return konst(constant.MakeBool(false), utNone, t, pos)
	case t.Kind == types.String:
		return konst(constant.MakeString(""), utNone, t, pos)
	case t.Kind == types.List:
		return val(&hir.ListLit{T: ht(t, pos)}, t, pos)
	case t.Kind == types.Void:
		return f.void(pos)
	case c.isPrelude(t, "Option"):
		return val(&hir.EnumLit{T: ht(t, pos), Variant: variantIndex(t, "None")}, t, pos)
	case c.isPrelude(t, "Map"):
		fo, ok := c.prelude.objs["__map_new"].(*funcObj)
		if !ok {
			return f.bad(pos, "the prelude has no function __map_new")
		}
		return f.callFunc(fo, nil, nil, nil, t.Named.Args, nil, pos)
	case t.Kind == types.Array && (t.Len == 0 || c.zeroBytes(t)):
		return val(&hir.Repeat{T: ht(t, pos)}, t, pos)
	case t.Kind == types.Array && t.Len <= 256:
		lit := &hir.ArrayLit{T: ht(t, pos)}
		for range t.Len {
			z := f.zero(t.Elem, pos, what)
			if z.isBad(c) {
				return z
			}
			lit.Elems = append(lit.Elems, f.toValue(z))
		}
		return val(lit, t, pos)
	case t.Kind == types.Tuple || t.Kind == types.Struct && (t.Named.DropFn == "" || origin(t) != nil && origin(t).pkg.kind == pkgUser):
		lit := &hir.StructLit{T: ht(t, pos)}
		for i := range numParts(t) {
			var pt *types.Type
			part := itoa(i)
			if t.Kind == types.Tuple {
				pt = t.Elems[i]
			} else {
				pt, part = t.Named.Fields[i].Type, t.Named.Fields[i].Name
				if !f.visible(t.Named.Pkg, part) && !c.hasZero(pt) {
					return f.bad(pos, "%s has no zero value, so %s needs a value", c.ts(t), what)
				}
			}
			z := f.zero(pt, pos, "field "+part+" of "+c.ts(t))
			if z.isBad(c) {
				return z
			}
			lit.Fields = append(lit.Fields, f.toValue(z))
		}
		return val(lit, t, pos)
	}
	r := f.bad(pos, "%s has no zero value, so %s needs a value", c.ts(t), what)
	if t.Kind == types.Box {
		r.help(f, "a box is never empty; use Option["+c.ts(t)+"] for one that may be")
	}
	return r
}

func (c *checker) hasZero(t *types.Type) bool {
	switch t.Kind {
	case types.Enum, types.Box, types.Func, types.Ref, types.RawPtr:
		return c.isPrelude(t, "Option")
	case types.Array:
		return c.hasZero(t.Elem)
	case types.Tuple:
		for _, e := range t.Elems {
			if !c.hasZero(e) {
				return false
			}
		}
	case types.Struct:
		if c.isPrelude(t, "Map") {
			return true
		}
		if c.isIface(t) {
			return false
		}
		for _, fd := range t.Named.Fields {
			if !c.hasZero(fd.Type) {
				return false
			}
		}
		return t.Named.DropFn == ""
	}
	return true
}
