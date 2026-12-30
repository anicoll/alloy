package codegen

import (
	"math"
	"testing"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

func TestScalars(t *testing.T) {
	p, m := start()
	i, i8, u8, i32 := m.intT(), m.basic(types.Int8), m.basic(types.Uint8), m.basic(types.Int32)
	f64, f32 := m.basic(types.Float64), m.basic(types.Float32)
	min := m.cp(m.let(i, &mir.Use{X: m.n(math.MinInt64)}))
	neg := m.cp(m.let(i, &mir.Use{X: m.n(-1)}))
	m.stmt(&mir.NonZero{X: neg})
	m.print(m.bin("/", min, neg))
	m.print(m.bin("%", min, neg))
	m.print(m.bin("/", m.n(-7), neg))
	m.print(m.bin("/", m.n(-7), m.n(2)))
	seven := m.cp(m.let(i, &mir.Use{X: m.n(-7)}))
	c64 := m.cp(m.let(i, &mir.Use{X: m.n(64)}))
	c3 := m.cp(m.let(u8, &mir.Use{X: konst(u8, uint64(3))}))
	m.print(m.bin("<<", seven, c64))
	m.print(m.bin(">>", seven, c64))
	m.print(m.bin("<<", seven, c3))
	m.print(m.bin(">>", seven, m.n(100)))
	m.print(m.bin("<<", konst(i8, int64(1)), c3))
	m.print(m.bin("&^", m.n(15), m.n(5)))
	m.print(m.cp(m.let(i, &mir.Unary{Op: "^", X: m.n(5)})))
	big := m.cp(m.let(f64, &mir.Use{X: konst(f64, 1e30)}))
	m.print(m.cp(m.let(i32, &mir.Cast{X: big, To: i32})))
	m.print(m.cp(m.let(u8, &mir.Cast{X: konst(f64, -5.0), To: u8})))
	half := m.cp(m.let(f32, &mir.Cast{X: konst(f64, 2.5), To: f32}))
	m.print(m.bin("*", half, konst(f32, 4.0)))
	m.print(m.cp(m.let(f64, &mir.Unary{Op: "-", X: konst(f64, 9.0)})))
	ok := m.bin("<", konst(u8, uint64(200)), konst(u8, uint64(100)))
	m.print(m.cp(m.let(m.boolT(), &mir.Unary{Op: "!", X: ok})))

	// intrinsics
	nine := m.cp(m.let(f64, &mir.Use{X: konst(f64, 9.0)}))
	for _, o := range []hir.Op{hir.Sqrt, hir.Floor, hir.Ceil, hir.Trunc, hir.Fabs} {
		m.print(m.intr(f64, o, nil, nine))
	}
	m.print(m.intr(f64, hir.Fma, nil, nine, nine, nine))
	x := m.cp(m.let(i, &mir.Use{X: m.n(0xF0)}))
	for _, o := range []hir.Op{hir.Popcount, hir.Clz, hir.Ctz, hir.Bswap} {
		m.print(m.intr(i, o, nil, x))
	}
	m.print(m.intr(i, hir.RotL, nil, x, m.n(60)))
	u64 := m.basic(types.Uint64)
	h := m.cp(m.let(u64, &mir.Use{X: konst(u64, uint64(1)<<63)}))
	m.print(m.intr(u64, hir.MulHi, nil, h, konst(u64, uint64(10))))
	m.print(m.intr(m.boolT(), hir.Likely, nil, konst(m.boolT(), true)))
	m.print(m.intr(i, hir.SizeOf, []*types.Type{m.basic(types.String)}))
	m.print(m.intr(i, hir.AlignOf, []*types.Type{i32}))
	m.print(m.intr(m.boolT(), hir.NeedsDrop, []*types.Type{i32}))

	// atomics through raw pointers
	ip := p.u.RawPtr(i)
	mem := m.intr(ip, hir.MemAlloc, []*types.Type{i}, m.n(4))
	m.intr(m.void(), hir.MemZero, nil, mem, m.n(4))
	m.intr(m.void(), hir.AtomicStore, nil, mem, m.n(10))
	m.print(m.intr(i, hir.AtomicAdd, nil, mem, m.n(5)))
	m.print(m.intr(m.boolT(), hir.AtomicCAS, nil, mem, m.n(15), m.n(16)))
	m.print(m.intr(i, hir.AtomicLoad, nil, mem))
	second := m.intr(ip, hir.PtrAdd, nil, mem, m.n(2))
	m.intr(m.void(), hir.PtrStore, nil, second, m.n(77))
	m.print(m.intr(i, hir.PtrLoad, nil, second))
	m.print(m.intr(i, hir.PtrSub, nil, second, mem))
	m.intr(m.void(), hir.MemCopy, nil, mem, second, m.n(1))
	m.intr(m.void(), hir.MemMove, nil, second, mem, m.n(1))
	grown := m.intr(ip, hir.MemRealloc, nil, mem, m.n(4), m.n(8))
	m.print(m.intr(i, hir.PtrLoad, nil, grown))
	m.intr(m.void(), hir.MemFree, nil, grown, m.n(8))
	m.ret()
	expect(t, p.p, 0, `-9223372036854775808 0 7 -3 0 -1 -56 -1 8 10 -6 2147483647 0 10 -9 1
		3 9 9 9 9 90  4 56 4 -1152921504606846976 15 5 1 24 4 0  10 1 16 77 2 77 live 0`)
}

func TestAggregates(t *testing.T) {
	p, m := start()
	u, i, b := p.u, m.intT(), m.boolT()
	small := p.structT("S", b, m.void(), i)
	big := p.structT("B", i, i, i, small)
	tup := u.Tuple(i, i)

	// big is passed by pointer and returned through sret.
	f := p.fn("bump", big, big)
	f.set(mir.L(0), &mir.Use{X: f.mv(1)})
	f.set(mir.L(0).With(field(1, i)), &mir.Binary{Op: "+", X: f.cp(0, field(1, i)), Y: f.n(1)})
	f.ret()
	g := p.fn("swap", tup, tup, b)
	g.set(mir.L(0), &mir.Aggregate{Type: tup, Elems: []op{g.cp(1, field(1, i)), g.cp(1, field(0, i))}})
	g.ret()
	h := p.fn("not", b, b)
	h.set(mir.L(0), &mir.Unary{Op: "!", X: h.cp(1)})
	h.ret()

	s := m.let(small, &mir.Aggregate{Type: small, Elems: []op{konst(b, true), konst(m.void(), nil), m.n(42)}})
	v := m.let(big, &mir.Aggregate{Type: big, Elems: []op{m.n(1), m.n(2), m.n(3), m.cp(s)}})
	w := m.run(big, "bump", m.cp(v))
	m.print(m.cp(w, field(1, i)))
	m.print(m.cp(v, field(1, i)))
	m.print(m.cp(w, field(3, small), field(2, i)))
	m.print(m.cp(w, field(3, small), field(0, b)))
	m.call(mir.L(w), "bump", m.mv(w)) // destination is also the argument
	m.print(m.cp(w, field(1, i)))
	x := m.let(tup, &mir.Aggregate{Type: tup, Elems: []op{m.n(5), m.n(6)}})
	m.set(mir.L(x), &mir.Aggregate{Type: tup, Elems: []op{m.cp(x, field(1, i)), m.cp(x, field(0, i))}})
	m.print(m.cp(x, field(0, i)))
	y := m.run(tup, "swap", m.cp(x), konst(b, true))
	m.print(m.cp(y, field(0, i)))
	m.print(m.cp(m.run(b, "not", konst(b, false))))

	arr := u.Array(3, i)
	a := m.let(arr, &mir.Aggregate{Type: arr, Elems: []op{m.n(10), m.n(20), m.n(30)}})
	m.set(mir.L(a).With(index(m.n(1), i)), &mir.Use{X: m.n(21)})
	m.print(m.cp(a, index(m.n(1), i)))
	m.print(m.cp(m.let(i, &mir.Len{Place: mir.L(a)})))
	w2 := m.let(u.Ref(u.List(i)), &mir.Window{Place: mir.L(a), Lo: m.n(1), Hi: m.n(3)})
	m.print(m.cp(w2, deref(u.List(i)), index(m.n(1), i)))
	m.print(m.cp(m.let(i, &mir.Len{Place: mir.L(w2).With(deref(u.List(i)))})))
	m.ret()
	expect(t, p.p, 0, `3 2 42 1 4 6 5 1 21 3 30 2 live 0`)
}

func TestEnums(t *testing.T) {
	p, m := start()
	u, i := p.u, m.intT()
	str := m.basic(types.String)
	box := u.Box(i)
	opt := p.enum("Option[int]", nil, []*types.Type{i})
	optBox := p.enum("Option[*int]", nil, []*types.Type{box})
	mixed := p.enum("Mixed", []*types.Type{m.boolT(), i}, []*types.Type{m.basic(types.Float64)}, []*types.Type{str}, nil)
	res := p.enum("Result[void]", nil, []*types.Type{str})
	res.Named.Variants[0].Types = []*types.Type{m.void()}

	some := m.let(opt, &mir.Aggregate{Type: opt, V: 1, Elems: []op{m.n(8)}})
	m.print(m.cp(m.let(i, &mir.Discr{Place: mir.L(some)})))
	m.print(m.cp(some, variant(1, 0, i)))

	bx := m.let(box, &mir.Use{X: konst(box, nil)})
	raw := m.intr(u.RawPtr(i), hir.MemAlloc, []*types.Type{i}, m.n(1))
	m.intr(m.void(), hir.PtrStore, nil, raw, m.n(123))
	m.set(mir.L(bx), &mir.Cast{X: raw, To: box})
	ob := m.let(optBox, &mir.Aggregate{Type: optBox, V: 1, Elems: []op{m.mv(bx)}})
	m.print(m.cp(m.let(i, &mir.Discr{Place: mir.L(ob)})))
	m.print(m.cp(ob, variant(1, 0, box), deref(i)))
	m.stmt(&mir.Drop{Place: mir.L(ob)})
	m.set(mir.L(ob), &mir.Aggregate{Type: optBox, V: 0})
	m.print(m.cp(m.let(i, &mir.Discr{Place: mir.L(ob)})))
	m.stmt(&mir.Drop{Place: mir.L(ob)})

	mx := m.let(mixed, &mir.Aggregate{Type: mixed, V: 0, Elems: []op{konst(m.boolT(), true), m.n(-5)}})
	copyMx := m.let(mixed, &mir.Use{X: m.mv(mx)})
	m.print(m.cp(copyMx, variant(0, 0, m.boolT())))
	m.print(m.cp(copyMx, variant(0, 1, i)))
	d := m.let(i, &mir.Discr{Place: mir.L(copyMx)})
	one, two, end := m.f.NewBlock(), m.f.NewBlock(), m.f.NewBlock()
	m.cur.Term = &mir.Switch{X: m.cp(d), Vals: []int64{0, 1}, To: []*mir.Block{one, two}}
	two.Term = &mir.Goto{To: end}
	m.cur = one
	m.print(m.n(100))
	m.jump(end)
	s := m.let(mixed, &mir.Aggregate{Type: mixed, V: 2, Elems: []op{m.str("owned")}})
	m.stmt(&mir.Drop{Place: mir.L(s)})

	r := m.let(res, &mir.Aggregate{Type: res, V: 0, Elems: []op{konst(m.void(), nil)}})
	m.print(m.cp(m.let(i, &mir.Discr{Place: mir.L(r)})))
	m.stmt(&mir.Drop{Place: mir.L(r)})
	m.ret()
	expect(t, p.p, 0, `1 8 1 123 0 1 -5 100 0 live 0`)
}

func TestListsAndStrings(t *testing.T) {
	p, m := start()
	u, i, str := p.u, m.intT(), m.basic(types.String)
	list := u.List(str)
	ref := u.Ref(list)
	sref := u.Ref(str)
	mref := u.RefMut(list)
	p.extern("puts_alloy", m.void(), sref)

	// shared borrows travel as ptr, len; exclusive ones as a pointer.
	f := p.fn("second", sref, ref)
	f.stmt(&mir.BoundsCheck{Idx: f.n(1), Len: f.cp(f.let(i, &mir.Len{Place: mir.L(1).With(deref(list))}))})
	f.set(mir.L(0), &mir.Ref{Place: mir.L(1).With(deref(list)).With(index(f.n(1), str))})
	f.ret()
	g := p.fn("grow", m.void(), mref)
	sh := g.ref(ref, mir.L(1).With(deref(list)), false)
	g.print(g.intr(i, hir.ListCap, nil, sh))
	data := g.intr(u.RawPtr(str), hir.ListPtr, nil, sh)
	g.intr(g.void(), hir.ListSet, nil, g.mv(1), data, g.n(2), g.n(3))
	g.ret()

	sp := u.RawPtr(str)
	mem := m.intr(sp, hir.MemAlloc, []*types.Type{str}, m.n(3))
	m.intr(m.void(), hir.PtrStore, nil, mem, m.str("zero"))
	heap := m.intr(u.RawPtr(m.basic(types.Uint8)), hir.MemAlloc, []*types.Type{m.basic(types.Uint8)}, m.n(3))
	m.intr(m.void(), hir.MemCopy, nil, heap, m.intr(u.RawPtr(m.basic(types.Uint8)), hir.StrPtr, nil, m.ref(sref, mir.L(m.let(str, &mir.Use{X: m.str("one")})), false)), m.n(3))
	owned := m.intr(str, hir.StrFromRaw, nil, heap, m.n(3), m.n(3))
	m.intr(m.void(), hir.PtrStore, nil, m.intr(sp, hir.PtrAdd, nil, mem, m.n(1)), owned)
	xs := m.local(list)
	m.set(mir.L(xs), &mir.Intrinsic{Op: hir.ListFromRaw, Args: []op{mem, m.n(2), m.n(3)}, Type: list})
	second := m.run(sref, "second", m.ref(ref, mir.L(xs), false))
	m.call(mir.L(0), "puts_alloy", m.cp(second))
	m.call(mir.L(0), "puts_alloy", konst(sref, "lit \"q\" \\ \n x"))
	mr := m.let(mref, &mir.Ref{Place: mir.L(xs), Mut: true})
	m.call(mir.L(0), "grow", m.mv(mr))
	win := m.let(sref, &mir.Window{Place: mir.L(xs).With(index(m.n(0), str)), Lo: m.n(1), Hi: m.n(4)})
	m.call(mir.L(0), "puts_alloy", m.cp(win))
	m.print(m.intr(m.basic(types.Uint8), hir.PtrLoad, nil, m.intr(u.RawPtr(m.basic(types.Uint8)), hir.StrPtr, nil, m.cp(win))))
	m.print(m.intr(i, hir.Len, nil, m.cp(win)))

	// a list in a box in a struct, dropped as a whole
	box := p.structT("Holder", u.Box(list), u.Array(2, str))
	bp := m.intr(u.RawPtr(list), hir.MemAlloc, []*types.Type{list}, m.n(1))
	m.intr(m.void(), hir.PtrStore, nil, bp, m.mv(xs))
	bx := m.let(u.Box(list), &mir.Cast{X: bp, To: u.Box(list)})
	two := m.let(u.Array(2, str), &mir.Aggregate{Type: u.Array(2, str), Elems: []op{m.str("a"), m.str("b")}})
	hold := m.let(box, &mir.Aggregate{Type: box, Elems: []op{m.mv(bx), m.mv(two)}})
	m.stmt(&mir.Drop{Place: mir.L(hold)})
	m.stmt(&mir.StorageDead{Local: hold})
	m.ret()
	got, code := compile(t, p.p)
	want := "one\nlit \"q\" \\ \n x\n3\nero\n101\n3\nlive 0\n"
	if got != want || code != 0 {
		t.Errorf("%d %q want %q", code, got, want)
	}
}

func TestFuncsAndLoops(t *testing.T) {
	p, m := start()
	u, i := p.u, m.intT()
	env := u.Tuple(i, m.basic(types.String))
	ft := u.Func([]*types.Type{i}, i)

	dbl := p.fn("dbl", i, i)
	dbl.set(mir.L(0), &mir.Binary{Op: "*", X: dbl.cp(1), Y: dbl.n(2)})
	dbl.ret()
	clo := p.fn("clo", i, i, u.RawPtr(env))
	clo.f.IsClosure = true
	clo.set(mir.L(0), &mir.Binary{Op: "+", X: clo.cp(1), Y: clo.cp(2, deref(env), field(0, i))})
	clo.ret()
	apply := p.fn("apply", i, u.Ref(ft), i)
	fp := apply.cp(1)
	apply.stmt(&mir.Call{Dst: mir.L(0), Ptr: &fp, Args: []op{apply.cp(2)}})
	apply.ret()
	bp := u.RawPtr(m.basic(types.Uint8))
	task := p.fn("task", m.void(), bp, bp)
	task.print(task.intr(i, hir.PtrLoad, nil, task.cp(task.let(u.RawPtr(i), &mir.Cast{X: task.cp(2), To: u.RawPtr(i)}))))
	task.ret()
	p.extern("callentry", m.void(), bp, bp, bp, bp)
	p.extern("cbool", m.boolT(), m.boolT(), m.basic(types.Uint8), m.basic(types.Int8), u.RefMut(m.basic(types.Float64)))

	f := m.let(ft, &mir.FuncVal{Type: ft, Sym: "dbl", Env: konst(u.RawPtr(env), nil)})
	m.print(m.cp(m.run(i, "apply", m.ref(u.Ref(ft), mir.L(f), false), m.n(21))))
	ep := m.intr(u.RawPtr(env), hir.MemAlloc, []*types.Type{env}, m.n(1))
	ev := m.let(env, &mir.Aggregate{Type: env, Elems: []op{m.n(1000), m.str("x")}})
	m.intr(m.void(), hir.PtrStore, nil, ep, m.mv(ev))
	g := m.let(ft, &mir.FuncVal{Type: ft, Sym: "clo", Env: ep, EnvDrop: "clo$drop"})
	m.print(m.cp(m.run(i, "apply", m.ref(u.Ref(ft), mir.L(g), false), m.n(1))))
	m.stmt(&mir.Drop{Place: mir.L(g)})

	entry := m.let(ft, &mir.FuncVal{Type: ft, Sym: "task", Env: konst(u.RawPtr(env), nil)})
	ep2 := m.intr(bp, hir.FnPtr, nil, m.cp(m.let(u.Ref(ft), &mir.Ref{Place: mir.L(entry)})))
	val := m.intr(u.RawPtr(i), hir.MemAlloc, []*types.Type{i}, m.n(1))
	m.intr(m.void(), hir.PtrStore, nil, val, m.n(55))
	raw := m.cp(m.let(bp, &mir.Cast{X: val, To: bp}))
	drop := m.intr(bp, hir.DropFn, []*types.Type{m.basic(types.String)})
	strp := m.intr(u.RawPtr(m.basic(types.String)), hir.MemAlloc, []*types.Type{m.basic(types.String)}, m.n(1))
	m.intr(m.void(), hir.PtrStore, nil, strp, m.str("s"))
	m.call(mir.L(0), "callentry", ep2, konst(bp, nil), raw, raw)
	m.call(mir.L(0), "callentry", ep2, drop, m.cp(m.let(bp, &mir.Cast{X: strp, To: bp})), raw)
	m.intr(m.void(), hir.DropAt, nil, strp)
	m.intr(m.void(), hir.MemFree, nil, strp, m.n(1))
	m.intr(m.void(), hir.MemFree, nil, val, m.n(1))

	fl := m.local(m.basic(types.Float64))
	m.set(mir.L(fl), &mir.Use{X: konst(m.basic(types.Float64), 0.0)})
	cb := m.run(m.boolT(), "cbool", konst(m.boolT(), false), konst(m.basic(types.Uint8), uint64(200)), konst(m.basic(types.Int8), int64(-3)), m.ref(u.RefMut(m.basic(types.Float64)), mir.L(fl), true))
	m.print(m.cp(cb))
	m.print(m.cp(fl))

	// a loop with a large local that lives for one iteration
	arr := u.Array(8, i)
	sum := m.let(i, &mir.Use{X: m.n(0)})
	n := m.let(i, &mir.Use{X: m.n(0)})
	head, body, exit := m.f.NewBlock(), m.f.NewBlock(), m.f.NewBlock()
	head.Loop = true
	m.jump(head)
	c := m.bin("<", m.cp(n), m.n(5))
	m.cur.Term = &mir.If{Cond: c, Then: body, Else: exit, Likely: 1}
	m.cur = body
	a := m.local(arr)
	for k := int64(0); k < 8; k++ {
		m.set(mir.L(a).With(index(m.n(k), i)), &mir.Use{X: m.cp(n)})
	}
	m.stmt(&mir.BoundsCheck{Idx: m.cp(n), Len: m.n(8)})
	m.set(mir.L(sum), &mir.Binary{Op: "+", X: m.cp(sum), Y: m.cp(a, index(m.cp(n), i))})
	m.stmt(&mir.StorageDead{Local: a})
	m.set(mir.L(n), &mir.Binary{Op: "+", X: m.cp(n), Y: m.n(1)})
	m.cur.Term = &mir.Goto{To: head}
	m.cur = exit
	m.print(m.cp(sum))
	m.stmt(&mir.BoundsCheck{Idx: m.cp(sum), Len: m.n(8)})
	m.ret()
	expect(t, p.p, 2, `42 1001 55 55 1 197 10 index 10/8 line 0`)
}

func TestMainResult(t *testing.T) {
	p := newProg()
	u := p.u
	str := u.Basic(types.String)
	errT := p.structT("error", str)
	res := p.enum("Result[void]", []*types.Type{u.Basic(types.Void)}, []*types.Type{errT})
	m := p.fn("main.main", res)
	p.p.Main = m.f
	e := m.let(errT, &mir.Aggregate{Type: errT, Elems: []op{m.str("boom")}})
	m.set(mir.L(0), &mir.Aggregate{Type: res, V: 1, Elems: []op{m.mv(e)}})
	m.ret()
	expect(t, p.p, 1, `error: boom live 0`)
}

func TestPanic(t *testing.T) {
	p, m := start()
	sref := p.u.Ref(m.basic(types.String))
	m.cur.Term = &mir.Panic{Msg: konst(sref, "bad"), Pos: pos}
	expect(t, p.p, 2, `panic: bad t.alloy:7`)
}

// Dropping niche-enum members tests null at the member site (in dropMembers),
// while a list of them goes through dropElems into the glue, whose own entry
// test covers the nulls. Putting the test in dropAt instead splits blocks in
// dropElems' loop and breaks its PHI nodes; this test must stay compilable.
func TestDropNicheMembers(t *testing.T) {
	p, m := start()
	u, i := p.u, m.intT()
	node := p.structT("Node", i)
	boxNode := u.Box(node)
	opt := p.enum("Option[*Node]", nil, []*types.Type{boxNode})
	listT := u.List(opt)
	holder := p.structT("Holder", opt, opt)

	boxed := func(v int64) op {
		raw := m.intr(u.RawPtr(node), hir.MemAlloc, []*types.Type{node}, m.n(1))
		m.intr(m.void(), hir.PtrStore, nil, raw, m.n(v))
		bx := m.let(boxNode, &mir.Cast{X: raw, To: boxNode})
		return m.mv(bx)
	}
	some := func(bx op) id {
		return m.let(opt, &mir.Aggregate{Type: opt, V: 1, Elems: []op{bx}})
	}
	none := func() id { return m.let(opt, &mir.Aggregate{Type: opt, V: 0}) }
	payload := func(place mir.Place) op {
		place.Proj = append(place.Proj, variant(1, 0, boxNode), deref(node), field(0, i))
		return m.cp(place.Local, place.Proj...)
	}

	// []Option[*Node]{Some(11), None, Some(33)}, dropped as a whole.
	arr := m.intr(u.RawPtr(opt), hir.MemAlloc, []*types.Type{opt}, m.n(3))
	s1, s2, sn := some(boxed(11)), some(boxed(33)), none()
	m.intr(m.void(), hir.PtrStore, nil, arr, m.mv(s1))
	m.intr(m.void(), hir.PtrStore, nil, m.intr(u.RawPtr(opt), hir.PtrAdd, nil, arr, m.n(1)), m.cp(sn))
	m.intr(m.void(), hir.PtrStore, nil, m.intr(u.RawPtr(opt), hir.PtrAdd, nil, arr, m.n(2)), m.mv(s2))
	xs := m.local(listT)
	m.set(mir.L(xs), &mir.Intrinsic{Op: hir.ListFromRaw, Args: []op{arr, m.n(3), m.n(3)}, Type: listT})
	m.print(m.cp(m.let(i, &mir.Discr{Place: mir.L(xs).With(index(m.n(1), opt))})))
	m.print(payload(mir.L(xs).With(index(m.n(2), opt))))
	m.stmt(&mir.Drop{Place: mir.L(xs)})

	// Struct members: (Some(44), None) and (None, Some(55)).
	a, b := some(boxed(44)), none()
	h1 := m.let(holder, &mir.Aggregate{Type: holder, Elems: []op{m.mv(a), m.mv(b)}})
	m.print(payload(mir.L(h1).With(field(0, opt))))
	m.stmt(&mir.Drop{Place: mir.L(h1)})
	m.stmt(&mir.StorageDead{Local: h1})
	c, d := none(), some(boxed(55))
	h2 := m.let(holder, &mir.Aggregate{Type: holder, Elems: []op{m.mv(c), m.mv(d)}})
	m.stmt(&mir.Drop{Place: mir.L(h2)})
	m.stmt(&mir.StorageDead{Local: h2})

	// A bare None still drops (a no-op) through the glue entry test.
	m.stmt(&mir.Drop{Place: mir.L(none())})
	m.ret()
	expect(t, p.p, 0, `0 33 44 live 0`)
}
