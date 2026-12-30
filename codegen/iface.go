package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// An interface value is {data, vtable}. The vtable is a constant:
//
//	{ drop ptr, size i64, align i64, type id i64, methods... }
//
// drop(data) drops the concrete value and frees its box. Methods are thunks
// with the calling convention of a func value whose environment is data. Loads
// from a vtable are !invariant.load, so LLVM can devirtualise a call whose
// vtable it can see.

const ifaceTy = "{ ptr, ptr }"

// vtable is the global of entry i of Program.VTables.
func (g *gen) vtable(i int) string {
	name := fmt.Sprintf("@vt.%d", i)
	if g.helpers[name] {
		return name
	}
	g.helpers[name] = true
	v := g.p.VTables[i]
	t := v.Concrete
	size, align := int64(0), int64(1)
	if !isVoid(t) {
		size, align = g.size(t), g.alignOf(t)
	}
	drop := "@" + quote("ifacedrop."+t.String())
	g.glue(drop, "fastcc ", "ptr %p", func(e *fn) {
		e.dropAt(t, "%p")
		e.ins("call void %s(ptr %%p, i64 %d)", g.rt("rt_free"), size)
		e.ins("ret void")
	})
	fields := []string{"ptr " + drop, fmt.Sprintf("i64 %d", size), fmt.Sprintf("i64 %d", align), fmt.Sprintf("i64 %d", v.ID)}
	tys := []string{"ptr", "i64", "i64", "i64"}
	for _, m := range v.Methods {
		fields, tys = append(fields, "ptr "+sym(m)), append(tys, "ptr")
	}
	g.globals = append(g.globals, fmt.Sprintf("%s = private unnamed_addr constant { %s } { %s }, align 8",
		name, strings.Join(tys, ", "), strings.Join(fields, ", ")))
	return name
}

// vtSlot loads word i of a vtable.
func (e *fn) vtSlot(vt string, i int) string {
	p := e.val("getelementptr inbounds ptr, ptr %s, i64 %d", vt, i)
	return e.val("load ptr, ptr %s, align 8, !invariant.load %s", p, e.g.emptyMD())
}

func (e *fn) storeIface(dst, data, vt string) {
	e.ins("store ptr %s, ptr %s, align 8", data, dst)
	e.ins("store ptr %s, ptr %s, align 8", vt, e.gep(ifaceTy, dst, 1))
}

func (e *fn) ifaceMake(s *mir.Assign, r *mir.Intrinsic) {
	g := e.g
	i := int(*e.constInt(r.Args[1]))
	c := g.p.VTables[i].Concrete
	size := int64(0)
	if !isVoid(c) {
		size = g.size(c)
	}
	f, extra := e.allocCall("rt_alloc", s.Pos)
	p := e.val("call ptr %s(i64 %d%s)", f, size, extra)
	if !isVoid(c) {
		e.storeOperand(r.Args[0], p)
	}
	e.storeIface(e.place(s.Dst), p, g.vtable(i))
}

// ifaceRef lends a concrete value as an interface: the pair lives in this frame.
func (e *fn) ifaceRef(s *mir.Assign, r *mir.Intrinsic, t *types.Type) {
	i := int(*e.constInt(r.Args[1]))
	slot := e.alloca(ifaceTy, 8)
	e.storeIface(slot, e.addressOf(r.Args[0]), e.g.vtable(i))
	e.store(slot, e.place(s.Dst), t)
}

// ifaceMethod lends method k of the value as a func value kept in this frame.
func (e *fn) ifaceMethod(s *mir.Assign, r *mir.Intrinsic, t *types.Type) {
	self := e.operand(r.Args[0])
	data := e.val("load ptr, ptr %s, align 8", self)
	vt := e.val("load ptr, ptr %s, align 8", e.gep(ifaceTy, self, 1))
	code := e.vtSlot(vt, 4+int(*e.constInt(r.Args[1])))
	d := e.alloca(funcTy, 8)
	e.ins("store ptr %s, ptr %s, align 8", code, d)
	e.ins("store ptr %s, ptr %s, align 8", data, e.gep(funcTy, d, 1))
	e.ins("store ptr null, ptr %s, align 8", e.gep(funcTy, d, 2))
	e.store(d, e.place(s.Dst), t)
}

// dropIface drops the interface value at p. A zeroed one (inside a zeroed
// enum) has no vtable.
func (e *fn) dropIface(p string) {
	vt := e.val("load ptr, ptr %s, align 8", e.gep(ifaceTy, p, 1))
	e.when(e.val("icmp ne ptr %s, null", vt), func() {
		data := e.val("load ptr, ptr %s, align 8", p)
		e.ins("call fastcc void %s(ptr %s)", e.vtSlot(vt, 0), data)
	})
}
