package codegen

import (
	"fmt"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// header is the address of the String or List header an argument borrows, or ""
// if only {ptr, len} is known.
func (e *fn) header(o mir.Operand) string {
	switch {
	case o.Type.Kind == types.Ref && !isPair(o.Type):
		return e.operand(o)
	case o.Type.Kind != types.Ref:
		return e.operandAddr(o)
	}
	if o.Kind != mir.OpConst && len(o.Place.Proj) == 0 {
		if src, ok := e.refSrc[o.Place.Local]; ok {
			if a := e.address(src); !a.view {
				return a.p
			}
		}
	}
	return ""
}

// addressOf is the address of the place a borrow refers to.
func (e *fn) addressOf(o mir.Operand) string {
	if o.Type.Kind == types.Ref && !isPair(o.Type) {
		return e.operand(o)
	}
	p := e.header(o)
	if p == "" {
		d, n := e.pairParts(o)
		p = e.real(addr{p: d, view: true, n: n})
	}
	return p
}

func (e *fn) dataLen(o mir.Operand) (data, n string) {
	if isPair(o.Type) {
		return e.pairParts(o)
	}
	if o.Type.Kind == types.Ref && o.Type.Elem.Kind == types.Array {
		return e.operand(o), fmt.Sprint(o.Type.Elem.Len)
	}
	h := e.header(o)
	data = e.val("load ptr, ptr %s, align 8%s", h, e.g.mark(outside))
	return data, e.loadLen(h)
}

func (e *fn) intrinsicOp(s *mir.Assign, r *mir.Intrinsic, t *types.Type) {
	g := e.g
	a := r.Args
	targ := func() *types.Type {
		if len(r.TArgs) > 0 {
			return r.TArgs[0]
		}
		g.errorf("%s: intrinsic %d lacks a type argument", e.f.Sym, r.Op)
		return g.p.U.Basic(types.Uint8)
	}
	// pointee of the first argument, a RawPtr
	elem := func() *types.Type {
		if x := a[0].Type; x.Elem != nil {
			return x.Elem
		}
		return targ()
	}
	set := func(v string) {
		if !isVoid(t) {
			e.store(v, e.place(s.Dst), t)
		}
	}
	bytes := func(o mir.Operand, size int64) string {
		return e.val("mul nuw nsw i64 %s, %d", e.asI64(o), size)
	}
	// allocation sizes saturate, so that an absurd count can't wrap to a small one
	allocSize := func(o mir.Operand, size int64) string {
		v := e.asI64(o)
		if size <= 1 {
			return e.val("mul i64 %s, %d", v, size)
		}
		f := g.intrinsic("llvm.umul.with.overflow.i64", "{ i64, i1 }", "i64, i64")
		m := e.val("call { i64, i1 } %s(i64 %s, i64 %d)", f, v, size)
		prod := e.val("extractvalue { i64, i1 } %s, 0", m)
		over := e.val("extractvalue { i64, i1 } %s, 1", m)
		return e.val("select i1 %s, i64 9223372036854775807, i64 %s", over, prod)
	}
	call := func(name string, x mir.Operand, more string) string {
		v := e.operand(x)
		ty := g.regTy(x.Type)
		return fmt.Sprintf("call %s %s(%s %s%s)", ty, name, ty, v, more)
	}
	unary := func(base string) string {
		x := a[0]
		ty := g.regTy(x.Type)
		suffix := ty
		if x.Type.IsFloat() {
			suffix = fmt.Sprintf("f%d", x.Type.Bits())
		}
		name := g.intrinsic("llvm."+base+"."+suffix, ty, ty)
		return e.val("%s", call(name, x, ""))
	}

	switch r.Op {
	case hir.StaticRef:
		set(g.table(int(*e.constInt(a[0]))))
	case hir.IfaceMake:
		e.ifaceMake(s, r)
	case hir.IfaceRef:
		e.ifaceRef(s, r, t)
	case hir.IfaceMethod:
		e.ifaceMethod(s, r, t)
	case hir.IfaceTypeID:
		vt := e.val("load ptr, ptr %s, align 8", e.gep(ifaceTy, e.operand(a[0]), 1))
		p := e.val("getelementptr inbounds i64, ptr %s, i64 3", vt)
		set(e.val("load i64, ptr %s, align 8, !invariant.load %s", p, g.emptyMD()))
	case hir.VTablePtr:
		set(g.vtable(int(*e.constInt(a[0]))))
	case hir.IfaceRecast:
		slot := e.alloca(ifaceTy, 8)
		e.storeIface(slot, e.val("load ptr, ptr %s, align 8", e.operand(a[0])), e.operand(a[1]))
		e.store(slot, e.place(s.Dst), t)
	case hir.PtrLoad:
		if isVoid(t) {
			return
		}
		p := e.operand(a[0])
		e.copyMem(e.place(s.Dst), p, t)
	case hir.PtrStore:
		p := e.operand(a[0])
		e.storeOperand(a[1], p)
	case hir.PtrAdd:
		p := e.operand(a[0])
		set(e.elemPtr(elem(), p, e.asI64(a[1])))
	case hir.PtrSub:
		x := e.val("ptrtoint ptr %s to i64", e.operand(a[0]))
		y := e.val("ptrtoint ptr %s to i64", e.operand(a[1]))
		d := e.val("sub i64 %s, %s", x, y)
		if size := g.size(elem()); size > 1 {
			d = e.val("sdiv exact i64 %s, %d", d, size)
		}
		set(d)
	case hir.PtrOfPlace:
		set(e.addressOf(a[0]))
	case hir.SizeOf:
		set(fmt.Sprint(g.size(targ())))
	case hir.AlignOf:
		set(fmt.Sprint(g.alignOf(targ())))
	case hir.NeedsDrop:
		set(fmt.Sprint(!isVoid(targ()) && targ().NeedsDrop()))
	case hir.DropAt:
		p := e.operand(a[0])
		e.dropAt(elem(), p)
	case hir.DropFn:
		v := "null"
		if x := targ(); !isVoid(x) && x.NeedsDrop() {
			v = g.cdrop(x)
		}
		set(v)
	case hir.Forget:
	case hir.MemAlloc:
		f, extra := e.allocCall("rt_alloc", s.Pos)
		set(e.val("call ptr %s(i64 %s%s)", f, allocSize(a[0], g.size(targ())), extra))
	case hir.MemAllocZero:
		f, extra := e.allocCall("rt_alloc_zeroed", s.Pos)
		set(e.val("call ptr %s(i64 %s%s)", f, allocSize(a[0], g.size(targ())), extra))
	case hir.MemFree:
		p := e.operand(a[0])
		e.ins("call void %s(ptr %s, i64 %s)", g.rt("rt_free"), p, bytes(a[1], g.size(elem())))
	case hir.MemRealloc:
		p := e.operand(a[0])
		size := g.size(elem())
		old := bytes(a[1], size)
		f, extra := e.allocCall("rt_realloc", s.Pos)
		set(e.val("call ptr %s(ptr %s, i64 %s, i64 %s%s)", f, p, old, allocSize(a[2], size), extra))
	case hir.MemCopy, hir.MemMove:
		d, src := e.operand(a[0]), e.operand(a[1])
		n := bytes(a[2], g.size(elem()))
		name := "llvm.memcpy.p0.p0.i64"
		params := "ptr noalias nocapture writeonly, ptr noalias nocapture readonly, i64, i1 immarg"
		if r.Op == hir.MemMove {
			name, params = "llvm.memmove.p0.p0.i64", "ptr nocapture writeonly, ptr nocapture readonly, i64, i1 immarg"
		}
		al := g.alignOf(elem())
		e.ins("call void %s(ptr align %d %s, ptr align %d %s, i64 %s, i1 false)", g.intrinsic(name, "void", params), al, d, al, src, n)
	case hir.MemZero:
		p := e.operand(a[0])
		e.zero(p, bytes(a[1], g.size(elem())), g.alignOf(elem()))
	case hir.ListPtr, hir.StrPtr:
		d, _ := e.dataLen(a[0])
		set(d)
	case hir.ListCap, hir.StrCap:
		if h := e.header(a[0]); h != "" {
			set(e.loadCap(h))
		} else {
			_, n := e.pairParts(a[0])
			set(n)
		}
	case hir.ListFromRaw, hir.StrFromRaw:
		p, n, c := e.operand(a[0]), e.asI64(a[1]), e.asI64(a[2])
		e.storeHeader(e.place(s.Dst), p, n, c)
	case hir.ListSet, hir.StrSet:
		h := e.header(a[0])
		if h == "" {
			g.errorf("%s: list_set needs a mutable borrow", e.f.Sym)
			return
		}
		p, n, c := e.operand(a[1]), e.asI64(a[2]), e.asI64(a[3])
		e.storeHeader(h, p, n, c)
	case hir.WindowRaw, hir.StrWindow:
		p, n := e.operand(a[0]), e.asI64(a[1])
		if isPair(t) {
			e.storePair(e.place(s.Dst), p, n)
		} else {
			h := e.alloca(headerTy, 8)
			e.storeHeader(h, p, n, "0")
			set(h)
		}
	case hir.Len:
		_, n := e.dataLen(a[0])
		set(n)
	case hir.Likely, hir.Unlikely:
		f := g.intrinsic("llvm.expect.i1", "i1", "i1, i1")
		x := e.operand(a[0])
		set(e.val("call i1 %s(i1 %s, i1 %v)", f, x, r.Op == hir.Likely))
	case hir.Panic:
		e.panicString(a[0], s.Pos)
	case hir.RefFromPtr, hir.RefMutFromPtr:
		p := e.operand(a[0])
		if isPair(t) {
			d := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
			n := e.loadLen(p)
			e.storePair(e.place(s.Dst), d, n)
		} else {
			set(p)
		}
	case hir.Sqrt:
		set(unary("sqrt"))
	case hir.Floor:
		set(unary("floor"))
	case hir.Ceil:
		set(unary("ceil"))
	case hir.Trunc:
		set(unary("trunc"))
	case hir.Fabs:
		set(unary("fabs"))
	case hir.Fma:
		x, y, z := e.operand(a[0]), e.operand(a[1]), e.operand(a[2])
		ty := g.regTy(a[0].Type)
		f := g.intrinsic(fmt.Sprintf("llvm.fma.f%d", a[0].Type.Bits()), ty, ty+", "+ty+", "+ty)
		set(e.val("call %s %s(%s %s, %s %s, %s %s)", ty, f, ty, x, ty, y, ty, z))
	case hir.Popcount, hir.Clz, hir.Ctz:
		x := a[0]
		ty := g.regTy(x.Type)
		var v string
		if r.Op == hir.Popcount {
			v = unary("ctpop")
		} else {
			base := "llvm.ctlz."
			if r.Op == hir.Ctz {
				base = "llvm.cttz."
			}
			f := g.intrinsic(base+ty, ty, ty+", i1 immarg")
			v = e.val("%s", call(f, x, ", i1 false"))
		}
		if !isVoid(t) {
			u := g.p.U.Basic(types.Kind(int(types.Uint8) + int(x.Type.Kind-types.Int8)%4))
			set(e.intResize(v, u, t.Bits()))
		}
	case hir.Bswap:
		if a[0].Type.Bits() == 8 {
			set(e.operand(a[0]))
		} else {
			set(unary("bswap"))
		}
	case hir.RotL:
		x := e.operand(a[0])
		k := e.intResize(e.operand(a[1]), a[1].Type, a[0].Type.Bits())
		ty := g.regTy(a[0].Type)
		f := g.intrinsic("llvm.fshl."+ty, ty, ty+", "+ty+", "+ty)
		set(e.val("call %s %s(%s %s, %s %s, %s %s)", ty, f, ty, x, ty, x, ty, k))
	case hir.MulHi:
		x := e.val("zext i64 %s to i128", e.operand(a[0]))
		y := e.val("zext i64 %s to i128", e.operand(a[1]))
		m := e.val("mul nuw i128 %s, %s", x, y)
		h := e.val("lshr i128 %s, 64", m)
		set(e.val("trunc i128 %s to i64", h))
	case hir.AtomicLoad:
		set(e.val("load atomic i64, ptr %s seq_cst, align 8", e.operand(a[0])))
	case hir.AtomicStore:
		p, v := e.operand(a[0]), e.operand(a[1])
		e.ins("store atomic i64 %s, ptr %s seq_cst, align 8", v, p)
	case hir.AtomicAdd:
		p, v := e.operand(a[0]), e.operand(a[1])
		set(e.val("atomicrmw add ptr %s, i64 %s seq_cst, align 8", p, v))
	case hir.AtomicCAS:
		p, o, n := e.operand(a[0]), e.operand(a[1]), e.operand(a[2])
		c := e.val("cmpxchg ptr %s, i64 %s, i64 %s seq_cst seq_cst, align 8", p, o, n)
		set(e.val("extractvalue { i64, i1 } %s, 1", c))
	case hir.FnPtr:
		o := a[0]
		var f *mir.Func
		if sym := e.funcOf(o); sym != "" {
			f = g.p.BySym[sym]
		}
		if f != nil {
			set(g.cfunc(f))
		} else {
			g.errorf("%s: fn_ptr needs a function named directly", e.f.Sym)
		}
	default:
		g.errorf("%s: intrinsic %d not supported", e.f.Sym, r.Op)
	}
}

// funcOf finds the function behind a func value operand set from FuncVal.
func (e *fn) funcOf(o mir.Operand) string {
	if s, ok := o.Const.(string); ok && o.Kind == mir.OpConst {
		return s
	}
	id := o.Place.Local
	for i := 0; i < 4; i++ {
		var next mir.LocalID = -1
		for _, b := range e.f.Blocks {
			for _, s := range b.Stmts {
				a, ok := s.(*mir.Assign)
				if !ok || a.Dst.Local != id || len(a.Dst.Proj) != 0 {
					continue
				}
				switch r := a.X.(type) {
				case *mir.FuncVal:
					return r.Sym
				case *mir.Ref:
					next = r.Place.Local
				case *mir.Use:
					if r.X.Kind != mir.OpConst {
						next = r.X.Place.Local
					}
				}
			}
		}
		if next < 0 {
			break
		}
		id = next
	}
	return ""
}
