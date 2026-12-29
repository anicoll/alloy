package codegen

import (
	"fmt"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

func (e *fn) assign(s *mir.Assign) {
	g := e.g
	t := e.f.PlaceType(s.Dst)
	// dst is computed after the operands are read where that matters.
	dst := func() string { return e.place(s.Dst) }
	switch r := s.X.(type) {
	case *mir.Use:
		if !isVoid(t) {
			e.storeOperand(r.X, dst())
		}
	case *mir.Unary:
		x := e.operand(r.X)
		ty := g.regTy(r.X.Type)
		var v string
		switch {
		case r.Op == "-" && r.X.Type.IsFloat():
			v = e.val("fneg contract %s %s", ty, x)
		case r.Op == "-" && g.p.OverflowPanic && r.X.Type.IsSigned():
			f := g.intrinsic("llvm.ssub.with.overflow."+ty, "{ "+ty+", i1 }", ty+", "+ty)
			m := e.val("call { %s, i1 } %s(%s 0, %s %s)", ty, f, ty, ty, x)
			v = e.val("extractvalue { %s, i1 } %s, 0", ty, m)
			bad := e.val("extractvalue { %s, i1 } %s, 1", ty, m)
			xb := x
			if ty != "i64" {
				xb = e.val("sext %s %s to i64", ty, x)
			}
			e.check(bad, fmt.Sprintf("call void %s(i64 %s, i64 0, i64 0, %s)", g.rt("rt_panic_overflow"), xb, e.where(s.Pos)))
		case r.Op == "-":
			v = e.val("sub %s 0, %s", ty, x)
		case r.Op == "!":
			v = e.val("xor i1 %s, true", x)
		case r.Op == "^":
			v = e.val("xor %s %s, -1", ty, x)
		default:
			g.errorf("unknown unary %s", r.Op)
		}
		e.store(v, dst(), t)
	case *mir.Binary:
		v := e.binary(r, s.Dst, s.Pos)
		e.store(v, dst(), t)
	case *mir.Cast:
		v := e.cast(e.operand(r.X), r.X.Type, r.To)
		e.store(v, dst(), t)
	case *mir.Ref:
		a := e.address(r.Place)
		switch {
		case isPair(t):
			d, n := a.p, a.n
			if !a.view {
				d = e.val("load ptr, ptr %s, align 8%s", a.p, e.g.mark(outside))
				n = e.loadLen(a.p)
			}
			e.storePair(dst(), d, n)
		default:
			p := e.real(a)
			e.store(p, dst(), t)
		}
	case *mir.Window:
		e.window(s, r, t)
	case *mir.Aggregate:
		e.aggregate(s, r, t)
	case *mir.Discr:
		et := e.f.PlaceType(r.Place)
		l := g.layoutOf(et)
		p := e.place(r.Place)
		var v string
		if l.niche {
			q := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
			c := e.val("icmp eq ptr %s, null", q)
			v = e.val("select i1 %s, i64 %d, i64 %d", c, l.empty, l.full)
		} else {
			tag := e.val("load %s, ptr %s, align %d%s", l.tag, p, l.tagSize, g.tagRange(l.tag, len(et.Named.Variants)))
			v = e.val("zext %s %s to i64", l.tag, tag)
		}
		e.store(e.intResize(v, g.p.U.Basic(types.Int64), t.Bits()), dst(), t)
	case *mir.Len:
		v := e.length(r.Place)
		e.store(v, dst(), t)
	case *mir.FuncVal:
		e.funcVal(r, dst)
	case *mir.Intrinsic:
		e.intrinsicOp(s, r, t)
	default:
		g.errorf("%s: unknown rvalue %T", e.f.Sym, s.X)
	}
}

func (e *fn) storePair(dst, p, n string) {
	e.ins("store ptr %s, ptr %s, align 8%s", p, dst, e.g.mark(outside))
	q := e.gep(pairTy, dst, 1)
	e.ins("store i64 %s, ptr %s, align 8%s", n, q, e.g.mark(outside))
}

func (e *fn) storeHeader(dst, p, n, c string) {
	e.ins("store ptr %s, ptr %s, align 8%s", p, dst, e.g.mark(outside))
	q := e.gep(headerTy, dst, 1)
	e.ins("store i64 %s, ptr %s, align 8%s", n, q, e.g.mark(outside))
	q = e.gep(headerTy, dst, 2)
	e.ins("store i64 %s, ptr %s, align 8%s", c, q, e.g.mark(outside))
}

func (e *fn) length(p mir.Place) string {
	t := e.f.PlaceType(p)
	if t.Kind == types.Array {
		return fmt.Sprint(t.Len)
	}
	if t.Kind == types.Ref { // a borrow held in a place
		p = p.With(mir.Proj{Kind: mir.ProjDeref, Type: t.Elem})
		return e.length(p)
	}
	a := e.address(p)
	if a.view {
		return a.n
	}
	return e.loadLen(a.p)
}

func (e *fn) window(s *mir.Assign, r *mir.Window, t *types.Type) {
	src := e.f.PlaceType(r.Place)
	lo, hi := e.asI64(r.Lo), e.asI64(r.Hi)
	a := e.address(r.Place)
	data := a.p
	if src.Kind != types.Array && !a.view {
		data = e.val("load ptr, ptr %s, align 8%s", a.p, e.g.mark(outside))
	}
	elem := src.Elem
	if src.Kind == types.String {
		elem = e.g.p.U.Basic(types.Uint8)
	}
	p := e.elemPtr(elem, data, lo)
	n := e.val("sub nuw nsw i64 %s, %s", hi, lo)
	if isPair(t) {
		e.storePair(e.place(s.Dst), p, n)
		return
	}
	// An exclusive window is a pointer to a header that owns nothing.
	h := e.alloca(headerTy, 8)
	e.storeHeader(h, p, n, "0")
	e.store(h, e.place(s.Dst), t)
}

func mentions(ops []mir.Operand, l mir.LocalID) bool {
	found := false
	for _, o := range ops {
		if o.Kind != mir.OpConst {
			uses(&mir.NonZero{X: o}, func(x mir.LocalID) { found = found || x == l })
		}
	}
	return found
}

func (e *fn) aggregate(s *mir.Assign, r *mir.Aggregate, t *types.Type) {
	if isVoid(t) {
		return
	}
	g := e.g
	l := g.layoutOf(t)
	if l.niche {
		if r.V != l.full {
			e.ins("store ptr null, ptr %s, align 8%s", e.place(s.Dst), g.mark(outside))
			return
		}
		for _, o := range r.Elems {
			if !isVoid(o.Type) {
				p := e.val("load ptr, ptr %s, align 8%s", e.operandAddr(o), g.mark(outside))
				e.ins("store ptr %s, ptr %s, align 8%s", p, e.place(s.Dst), g.mark(outside))
			}
		}
		return
	}
	final := e.place(s.Dst)
	dst := final
	// Build aside if an element is read from the destination itself.
	if mentions(r.Elems, s.Dst.Local) || e.taken[s.Dst.Local] {
		dst = e.slot(t)
	}
	switch t.Kind {
	case types.Array:
		for i, o := range r.Elems {
			e.storeOperand(o, e.elemPtr(t.Elem, dst, fmt.Sprint(i)))
		}
	case types.Struct, types.Tuple:
		ts := memberTypes(t)
		for i, o := range r.Elems {
			if !isVoid(ts[i]) {
				e.storeOperand(o, e.gep(l.ll, dst, fieldIndex(ts, i)))
			}
		}
	case types.Enum:
		e.ins("store %s %d, ptr %s, align %d", l.tag, wrapTag(l.tag, r.V), dst, l.align)
		ts := t.Named.Variants[r.V].Types
		body, size, _ := g.fieldsOf(ts)
		if size > 0 {
			pay := e.gep(l.ll, dst, 1)
			for i, o := range r.Elems {
				if !isVoid(ts[i]) {
					e.storeOperand(o, e.gep(body, pay, fieldIndex(ts, i)))
				}
			}
		}
	default:
		g.errorf("aggregate of %s", t)
	}
	if dst != final {
		e.copyMem(final, dst, t)
	}
}

func (e *fn) binary(r *mir.Binary, dst mir.Place, pos ast.Pos) string {
	t := r.X.Type
	x, y := e.operand(r.X), e.operand(r.Y)
	ty := e.g.regTy(t)
	cmp := map[string][3]string{ // signed, unsigned, float
		"==": {"eq", "eq", "oeq"}, "!=": {"ne", "ne", "une"},
		"<": {"slt", "ult", "olt"}, "<=": {"sle", "ule", "ole"},
		">": {"sgt", "ugt", "ogt"}, ">=": {"sge", "uge", "oge"},
	}
	if c, ok := cmp[r.Op]; ok {
		switch {
		case t.IsFloat():
			return e.val("fcmp %s %s %s, %s", c[2], ty, x, y)
		case t.IsSigned():
			return e.val("icmp %s %s %s, %s", c[0], ty, x, y)
		}
		return e.val("icmp %s %s %s, %s", c[1], ty, x, y)
	}
	if t.IsFloat() {
		if v, ok := e.fused(r, x, y); ok {
			return v
		}
		e.noteProduct(dst, r, x, y)
		op, ok := map[string]string{"+": "fadd", "-": "fsub", "*": "fmul", "/": "fdiv", "%": "frem"}[r.Op]
		if !ok {
			e.g.errorf("float %s", r.Op)
		}
		return e.val("%s contract %s %s, %s", op, ty, x, y)
	}
	switch r.Op {
	case "+", "-", "*":
		if e.g.p.OverflowPanic && t.IsSigned() {
			ival := map[string]string{"+": "sadd", "-": "ssub", "*": "smul"}[r.Op]
			f := e.g.intrinsic("llvm."+ival+".with.overflow."+ty, "{ "+ty+", i1 }", ty+", "+ty)
			m := e.val("call { %s, i1 } %s(%s %s, %s %s)", ty, f, ty, x, ty, y)
			v := e.val("extractvalue { %s, i1 } %s, 0", ty, m)
			bad := e.val("extractvalue { %s, i1 } %s, 1", ty, m)
			xb, yb := x, y
			if ty != "i64" {
				xb = e.val("sext %s %s to i64", ty, x)
				yb = e.val("sext %s %s to i64", ty, y)
			}
			e.check(bad, fmt.Sprintf("call void %s(i64 %s, i64 %s, i64 %d, %s)", e.g.rt("rt_panic_overflow"), xb, yb, int64(r.Op[0]), e.where(pos)))
			return v
		}
		op := map[string]string{"+": "add", "-": "sub", "*": "mul"}[r.Op]
		return e.val("%s %s %s, %s", op, ty, x, y)
	case "&":
		return e.val("and %s %s, %s", ty, x, y)
	case "|":
		return e.val("or %s %s, %s", ty, x, y)
	case "^":
		return e.val("xor %s %s, %s", ty, x, y)
	case "&^":
		n := e.val("xor %s %s, -1", ty, y)
		return e.val("and %s %s, %s", ty, x, n)
	case "/", "%":
		op := "udiv"
		if r.Op == "%" {
			op = "urem"
		}
		if !t.IsSigned() {
			return e.val("%s %s %s, %s", op, ty, x, y)
		}
		op = "s" + op[1:]
		if c := e.constInt(r.Y); c != nil && *c != -1 {
			return e.val("%s %s %s, %s", op, ty, x, y)
		}
		// MinInt / -1 wraps: divide by 1 instead and negate.
		m := e.val("icmp eq %s %s, -1", ty, y)
		d := e.val("select i1 %s, %s 1, %s %s", m, ty, ty, y)
		q := e.val("%s %s %s, %s", op, ty, x, d)
		if r.Op == "%" {
			return q
		}
		neg := e.val("sub %s 0, %s", ty, x)
		return e.val("select i1 %s, %s %s, %s %s", m, ty, neg, ty, q)
	case "<<", ">>":
		return e.shift(r, x, y)
	}
	e.g.errorf("unknown binary %s", r.Op)
	return "0"
}

func (e *fn) constInt(o mir.Operand) *int64 {
	if o.Kind != mir.OpConst {
		return nil
	}
	switch v := o.Const.(type) {
	case int64:
		return &v
	case uint64:
		i := int64(v)
		return &i
	}
	return nil
}

// shift follows Go: a count of the width or more gives 0, or the sign.
func (e *fn) shift(r *mir.Binary, x, y string) string {
	t, w := r.X.Type, r.X.Type.Bits()
	ty := e.g.regTy(t)
	op := "shl"
	if r.Op == ">>" {
		op = "lshr"
		if t.IsSigned() {
			op = "ashr"
		}
	}
	if c := e.constInt(r.Y); c != nil {
		n := uint64(*c)
		if n >= uint64(w) {
			if op != "ashr" {
				return "0"
			}
			n = uint64(w - 1)
		}
		return e.val("%s %s %s, %d", op, ty, x, n)
	}
	cw := r.Y.Type.Bits()
	big := "false"
	if cw > 6 || uint64(1)<<cw > uint64(w) {
		big = e.val("icmp uge i%d %s, %d", cw, y, w)
	}
	amt := y
	if cw != w {
		if cw > w {
			amt = e.val("trunc i%d %s to i%d", cw, y, w)
		} else {
			amt = e.val("zext i%d %s to i%d", cw, y, w)
		}
	}
	if op == "ashr" {
		amt = e.val("select i1 %s, %s %d, %s %s", big, ty, w-1, ty, amt)
		return e.val("ashr %s %s, %s", ty, x, amt)
	}
	m := e.val("and %s %s, %d", ty, amt, w-1)
	v := e.val("%s %s %s, %s", op, ty, x, m)
	return e.val("select i1 %s, %s 0, %s %s", big, ty, ty, v)
}

func (e *fn) cast(x string, from, to *types.Type) string {
	g := e.g
	a, b := g.regTy(from), g.regTy(to)
	isInt := func(t *types.Type) bool { return t.IsInt() || t.Kind == types.Bool }
	bits := func(t *types.Type) int {
		if t.Kind == types.Bool {
			return 1
		}
		return t.Bits()
	}
	switch {
	case from == to:
		return x
	case isInt(from) && isInt(to):
		return e.intResize(x, from, bits(to))
	case isInt(from) && to.IsFloat():
		op := "uitofp"
		if from.IsSigned() {
			op = "sitofp"
		}
		return e.val("%s %s %s to %s", op, a, x, b)
	case from.IsFloat() && to.IsInt():
		op := "fptoui"
		if to.IsSigned() {
			op = "fptosi"
		}
		f := fmt.Sprintf("llvm.%s.sat.%s.f%d", op, b, from.Bits())
		g.intrinsic(f, b, a)
		return e.val("call %s @%s(%s %s)", b, f, a, x)
	case from.IsFloat() && to.IsFloat():
		if a == b {
			return x
		}
		op := "fpext"
		if from.Bits() > to.Bits() {
			op = "fptrunc"
		}
		return e.val("%s %s %s to %s", op, a, x, b)
	case isPair(from) && isPair(to): // &[]byte as &string and back
		return x
	case isPair(from) && b == "ptr":
		return e.val("extractvalue %s %s, 0", pairTy, x)
	case a == "ptr" && b == "ptr":
		return x
	case a == "ptr" && to.IsInt():
		return e.val("ptrtoint ptr %s to %s", x, b)
	case from.IsInt() && b == "ptr":
		return e.val("inttoptr %s %s to ptr", a, x)
	}
	g.errorf("cannot convert %s to %s", from, to)
	return x
}
