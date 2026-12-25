package codegen

import (
	"fmt"
	"math"
	"strings"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// addr is where a place lives. A view is what a shared &string or &[]T points
// at: no header exists, only the data pointer p and the length n.
type addr struct {
	p    string
	view bool
	n    string
}

// gep steps into a struct or array type.
func (e *fn) gep(ty, p string, idx ...int) string {
	var b strings.Builder
	b.WriteString("i32 0")
	for _, i := range idx {
		fmt.Fprintf(&b, ", i32 %d", i)
	}
	return e.val("getelementptr inbounds %s, ptr %s, %s", ty, p, b.String())
}

func (e *fn) elemPtr(t *types.Type, p, idx string) string {
	if isVoid(t) {
		return p
	}
	return e.val("getelementptr inbounds %s, ptr %s, i64 %s", e.g.ty(t), p, idx)
}

func (e *fn) loadLen(header string) string {
	q := e.gep(headerTy, header, 1)
	return e.val("load i64, ptr %s, align 8, !range %s%s", q, e.g.nonNeg(), e.g.mark(outside))
}

func (e *fn) loadCap(header string) string {
	q := e.gep(headerTy, header, 2)
	return e.val("load i64, ptr %s, align 8, !range %s%s", q, e.g.nonNeg(), e.g.mark(outside))
}

// loadPtr loads a pointer of pointer-like type t from p.
func (e *fn) loadPtr(p string, t *types.Type) string {
	md := ""
	switch t.Kind {
	case types.Box, types.Ref:
		md = ", !nonnull " + e.g.emptyMD()
		if s := e.g.size(t.Elem); s > 0 {
			md += ", !dereferenceable " + e.g.cached(fmt.Sprint("deref", s), fmt.Sprintf("!{i64 %d}", s))
		}
	}
	return e.val("load ptr, ptr %s, align 8%s%s", p, md, e.g.mark(outside))
}

// payload is the address of an enum's payload. A payload of size 0 may not be
// part of the enum's LLVM type at all, and any address will do.
func (e *fn) payload(l *layout, p string, size int64) string {
	if size == 0 {
		return p
	}
	return e.gep(l.ll, p, 1)
}

// view loads a {ptr, len} pair stored at p.
func (e *fn) view(p string) addr {
	d := e.val("load ptr, ptr %s, align 8%s", p, e.g.mark(outside))
	q := e.gep(pairTy, p, 1)
	n := e.val("load i64, ptr %s, align 8, !range %s%s", q, e.g.nonNeg(), e.g.mark(outside))
	return addr{p: d, view: true, n: n}
}

// real gives a view a header, with cap 0.
func (e *fn) real(a addr) string {
	if !a.view {
		return a.p
	}
	h := e.alloca(headerTy, 8)
	v := e.val("insertvalue %s { ptr poison, i64 poison, i64 0 }, ptr %s, 0", headerTy, a.p)
	v = e.val("insertvalue %s %s, i64 %s, 1", headerTy, v, a.n)
	e.ins("store %s %s, ptr %s, align 8", headerTy, v, h)
	return h
}

func (e *fn) address(p mir.Place) addr {
	t := e.f.Locals[p.Local].Type
	a := addr{p: e.locals[p.Local]}
	if a.p == "" {
		a.p = "null" // void
	}
	for _, j := range p.Proj {
		switch j.Kind {
		case mir.ProjField:
			if !isVoid(j.Type) {
				a.p = e.gep(e.g.ty(t), a.p, fieldIndex(memberTypes(t), j.N))
			}
		case mir.ProjVariant:
			l := e.g.layoutOf(t)
			if !l.niche && !isVoid(j.Type) {
				ts := t.Named.Variants[j.V].Types
				body, size, _ := e.g.fieldsOf(ts)
				pay := e.payload(l, a.p, size)
				a.p = e.gep(body, pay, fieldIndex(ts, j.N))
			}
		case mir.ProjIndex:
			idx := e.asI64(j.Idx)
			switch {
			case t.Kind == types.Array:
				a.p = e.elemPtr(j.Type, a.p, idx)
			case a.view:
				a = addr{p: e.elemPtr(j.Type, a.p, idx)}
			default:
				d := e.val("load ptr, ptr %s, align 8%s", a.p, e.g.mark(outside))
				a.p = e.elemPtr(j.Type, d, idx)
			}
		case mir.ProjDeref:
			if isPair(t) {
				a = e.view(e.real(a))
			} else {
				a = addr{p: e.loadPtr(e.real(a), t)}
			}
		}
		t = j.Type
	}
	if !a.view && len(p.Proj) > 0 {
		if k := e.placeKind(p, e.points); k == inPlain || k == outside && !hasArray(t) {
			e.kind[a.p] = k
		}
	}
	return a
}

func (e *fn) place(p mir.Place) string { return e.real(e.address(p)) }

// load reads a value of type t at p, as its register type.
func (e *fn) load(p string, t *types.Type) string {
	g := e.g
	switch {
	case isVoid(t):
		return ""
	case t.Kind == types.Bool:
		v := e.val("load i8, ptr %s, align 1, !range %s%s", p, g.cached("bool", "!{i8 0, i8 2}"), e.at(p, t))
		return e.val("trunc i8 %s to i1", v)
	case t.Kind == types.Box || t.Kind == types.Ref && !isPair(t):
		return e.loadPtr(p, t)
	}
	return e.val("load %s, ptr %s, align %d%s", g.ty(t), p, g.alignOf(t), e.at(p, t))
}

// store writes a register value.
func (e *fn) store(v, p string, t *types.Type) {
	if isVoid(t) {
		return
	}
	if t.Kind == types.Bool {
		if v == "true" || v == "false" || v == "zeroinitializer" {
			v = map[string]string{"true": "1"}[v]
			if v == "" {
				v = "0"
			}
		} else {
			v = e.val("zext i1 %s to i8", v)
		}
	}
	e.ins("store %s %s, ptr %s, align %d%s", e.g.ty(t), v, p, e.g.alignOf(t), e.at(p, t))
}

// copyMem copies a value of type t between two places.
func (e *fn) copyMem(dst, src string, t *types.Type) {
	g := e.g
	switch {
	case isVoid(t) || g.size(t) == 0 || dst == src:
	case g.isScalar(t):
		e.store(e.load(src, t), dst, t)
	case t.Kind == types.Enum && g.size(t) == 16 && g.alignOf(t) == 8:
		// Its parts were just stored one by one as a rule, and one wide load
		// would have to wait for both to reach the cache.
		l := g.layoutOf(t)
		tag := e.val("load %s, ptr %s, align 8", l.tag, src)
		pay := e.val("load i64, ptr %s, align 8", e.payload(l, src, 8))
		e.ins("store %s %s, ptr %s, align 8", l.tag, tag, dst)
		e.ins("store i64 %s, ptr %s, align 8", pay, e.payload(l, dst, 8))
	default:
		f := g.intrinsic("llvm.memcpy.p0.p0.i64", "void", "ptr noalias nocapture writeonly, ptr noalias nocapture readonly, i64, i1 immarg")
		al := g.alignOf(t)
		e.ins("call void %s(ptr align %d %s, ptr align %d %s, i64 %d, i1 false)", f, al, dst, al, src, g.size(t))
	}
}

// constant is a constant operand as a register value.
func (e *fn) constant(o mir.Operand) string {
	t := o.Type
	if s, ok := o.Const.(string); ok {
		p, n := e.g.str(s), len(s)
		if isPair(t) {
			return fmt.Sprintf("{ ptr %s, i64 %d }", p, n)
		}
		if t.Kind == types.Ref {
			h := e.alloca(headerTy, 8)
			e.ins("store %s { ptr %s, i64 %d, i64 0 }, ptr %s, align 8", headerTy, p, n, h)
			return h
		}
		return fmt.Sprintf("{ ptr %s, i64 %d, i64 0 }", p, n)
	}
	switch v := o.Const.(type) {
	case mir.FnSym:
		if f := e.g.p.BySym[string(v)]; f != nil {
			return e.g.cfunc(f)
		}
		e.g.errorf("%s: address of unknown function %s", e.f.Sym, v)
		return "null"
	case bool:
		return fmt.Sprint(v)
	case int64:
		if t.IsFloat() {
			return floatLit(float64(v), t)
		}
		return fmt.Sprint(v)
	case uint64:
		if t.IsFloat() {
			return floatLit(float64(v), t)
		}
		return fmt.Sprint(int64(v))
	case float64:
		return floatLit(v, t)
	}
	switch {
	case t.Kind == types.Bool:
		return "false"
	case t.IsInt():
		return "0"
	case t.IsFloat():
		return "0.0"
	case e.g.isScalar(t):
		return "null"
	}
	return "zeroinitializer"
}

func floatLit(v float64, t *types.Type) string {
	if t.Kind == types.Float32 {
		v = float64(float32(v))
	}
	return fmt.Sprintf("0x%016X", math.Float64bits(v))
}

// operand is the register value of o.
func (e *fn) operand(o mir.Operand) string {
	if isVoid(o.Type) {
		return ""
	}
	if o.Kind == mir.OpConst {
		return e.constant(o)
	}
	a := e.address(o.Place)
	if a.view {
		a.p = e.real(a)
	}
	return e.load(a.p, o.Type)
}

// operandAddr is memory holding o, without copying if it is a place.
func (e *fn) operandAddr(o mir.Operand) string {
	if o.Kind != mir.OpConst {
		return e.place(o.Place)
	}
	s := e.slot(o.Type)
	e.store(e.constant(o), s, o.Type)
	return s
}

// storeOperand writes o to dst.
func (e *fn) storeOperand(o mir.Operand, dst string) {
	switch {
	case isVoid(o.Type):
	case o.Kind == mir.OpConst:
		if o.Const == nil && !e.g.isScalar(o.Type) {
			e.zero(dst, fmt.Sprint(e.g.size(o.Type)), e.g.alignOf(o.Type))
			return
		}
		e.store(e.constant(o), dst, o.Type)
	default:
		e.copyMem(dst, e.place(o.Place), o.Type)
	}
}

func (e *fn) zero(dst, bytes string, align int64) {
	f := e.g.intrinsic("llvm.memset.p0.i64", "void", "ptr nocapture writeonly, i8, i64, i1 immarg")
	e.ins("call void %s(ptr align %d %s, i8 0, i64 %s, i1 false)", f, align, dst, bytes)
}

// asI64 widens an integer operand to i64 by its signedness.
func (e *fn) asI64(o mir.Operand) string {
	v := e.operand(o)
	return e.intResize(v, o.Type, 64)
}

func (e *fn) intResize(v string, t *types.Type, bits int) string {
	from := 64
	signed := true
	if t.Kind == types.Bool {
		from, signed = 1, false
	} else if t.IsInt() {
		from, signed = t.Bits(), t.IsSigned()
	}
	switch {
	case from == bits:
		return v
	case from > bits:
		return e.val("trunc i%d %s to i%d", from, v, bits)
	case signed:
		return e.val("sext i%d %s to i%d", from, v, bits)
	}
	return e.val("zext i%d %s to i%d", from, v, bits)
}
