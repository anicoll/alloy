package interp

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

func (m *machine) assign(fr *frame, s *mir.Assign) {
	t := fr.f.PlaceType(s.Dst)
	switch r := s.X.(type) {
	case *mir.Use:
		m.set(fr, s.Dst, m.operand(fr, r.X))
	case *mir.Unary:
		m.set(fr, s.Dst, m.unary(r, m.operand(fr, r.X)))
	case *mir.Binary:
		x := m.operand(fr, r.X)
		y := m.operand(fr, r.Y)
		m.set(fr, s.Dst, m.binary(r, x, y))
	case *mir.Cast:
		m.set(fr, s.Dst, m.cast(m.operand(fr, r.X), r.X.Type, r.To))
	case *mir.Ref:
		if isPair(t) {
			c := m.place(fr, r.Place)
			h, ok := c.v.(header)
			if !ok {
				m.fail("borrow of %s, which has no value", m.name(fr, r.Place))
			}
			// The pair has no capacity, but std asks for it through a shared
			// borrow and codegen finds the header; keep it.
			m.set(fr, s.Dst, h)
			return
		}
		m.set(fr, s.Dst, m.address(fr, r.Place))
	case *mir.Window:
		lo, hi := m.operand(fr, r.Lo).(int64), m.operand(fr, r.Hi).(int64)
		c := m.place(fr, r.Place)
		var data pointer
		switch v := c.v.(type) {
		case header:
			if lo < 0 || lo > hi || hi > v.len {
				m.fail("window [%d:%d] outside %s of length %d", lo, hi, m.name(fr, r.Place), v.len)
			}
			data = v.data
		case *agg:
			_, l := m.placeLife(fr, r.Place)
			data = pointer{cells: v.c, life: l}
		default:
			m.fail("window of %s, which has no value", m.name(fr, r.Place))
		}
		data.i += int(lo)
		m.window(fr, s.Dst, data, hi-lo)
	case *mir.Aggregate:
		m.aggregate(fr, s, r, t)
	case *mir.Discr:
		c := m.place(fr, r.Place)
		e, ok := c.v.(*enum)
		if !ok {
			m.fail("test of %s, which has no value", m.name(fr, r.Place))
		}
		m.set(fr, s.Dst, int64(e.tag))
	case *mir.Len:
		m.set(fr, s.Dst, m.length(fr, m.place(fr, r.Place), r.Place))
	case *mir.FuncVal:
		env := m.operand(fr, r.Env)
		m.set(fr, s.Dst, closure{sym: r.Sym, env: env, drop: r.EnvDrop})
	case *mir.Intrinsic:
		m.intrinsic(fr, s, r, t)
	default:
		m.unsupported("rvalue %T", r)
	}
}

func (m *machine) length(fr *frame, c *cell, p mir.Place) int64 {
	switch v := c.v.(type) {
	case header:
		return v.len
	case *agg:
		return int64(len(v.c))
	case pointer:
		return m.length(fr, m.deref(v), p)
	}
	m.fail("length of %s, which has no value", m.name(fr, p))
	return 0
}

// window stores {data, n} as the borrow the destination's type calls for.
func (m *machine) window(fr *frame, dst mir.Place, data pointer, n int64) {
	h := header{data, n, 0}
	if isPair(fr.f.PlaceType(dst)) {
		m.set(fr, dst, h)
		return
	}
	// An exclusive window is a pointer to a header of the frame's own.
	m.set(fr, dst, pointer{cells: []*cell{{h}}, life: fr.lives[dst.Local]})
}

func (m *machine) aggregate(fr *frame, s *mir.Assign, r *mir.Aggregate, t *types.Type) {
	if isVoid(t) {
		return
	}
	vals := make([]value, len(r.Elems))
	for i, o := range r.Elems {
		if !isVoid(o.Type) {
			vals[i] = m.operand(fr, o)
		}
	}
	if t.Kind == types.Enum {
		e := &enum{tag: r.V, vars: map[int][]*cell{}}
		ts := t.Named.Variants[r.V].Types
		cs := make([]*cell, len(ts))
		for i := range cs {
			cs[i] = &cell{vals[i]}
		}
		e.vars[r.V] = cs
		m.set(fr, s.Dst, e)
		return
	}
	a := &agg{make([]*cell, len(vals))}
	for i := range vals {
		a.c[i] = &cell{vals[i]}
	}
	m.set(fr, s.Dst, a)
}

func (m *machine) unary(r *mir.Unary, x value) value {
	t := r.X.Type
	switch {
	case r.Op == "-" && t.IsFloat():
		return -x.(float64)
	case r.Op == "-" && t.IsSigned() && m.p.OverflowPanic:
		xv := x.(int64)
		if xv == minInt(t.Bits()) {
			m.die(fmt.Sprintf("integer overflow: -(%d)", xv))
		}
		return wrap(-xv, t)
	case r.Op == "-":
		return wrap(-x.(int64), t)
	case r.Op == "!":
		return x.(int64) ^ 1
	case r.Op == "^":
		return wrap(^x.(int64), t)
	}
	m.unsupported("unary %s", r.Op)
	return nil
}

func (m *machine) binary(r *mir.Binary, x, y value) value {
	t := r.X.Type
	if a, ok := x.(float64); ok {
		b := y.(float64)
		var v float64
		switch r.Op {
		case "+":
			v = a + b
		case "-":
			v = a - b
		case "*":
			v = a * b
		case "/":
			v = a / b
		case "%":
			v = math.Mod(a, b)
		case "==":
			return b2i(a == b)
		case "!=":
			return b2i(a != b)
		case "<":
			return b2i(a < b)
		case "<=":
			return b2i(a <= b)
		case ">":
			return b2i(a > b)
		case ">=":
			return b2i(a >= b)
		default:
			m.unsupported("float %s", r.Op)
		}
		if t.Kind == types.Float32 {
			v = float64(float32(v))
		}
		return v
	}
	a, ok := x.(int64)
	b, ok2 := y.(int64)
	if !ok || !ok2 {
		// The table an interface value would have, or null.
		if p, null := y.(pointer); ok && null && p.null() && (r.Op == "==" || r.Op == "!=") {
			return b2i(r.Op == "!=")
		}
		if p, ok := x.(pointer); ok {
			q, ok := y.(pointer)
			if ok && (r.Op == "==" || r.Op == "!=") {
				same := p.null() && q.null() || !p.null() && !q.null() && p.life == q.life && p.i == q.i && p.off == q.off && &p.cells[0] == &q.cells[0]
				return b2i(same == (r.Op == "=="))
			}
		}
		m.unsupported("%s on %T", r.Op, x)
	}
	signed := t.IsSigned()
	less := func(a, b int64) bool {
		if signed {
			return a < b
		}
		return uint64(a) < uint64(b)
	}
	width := 1
	if t.IsInt() {
		width = t.Bits()
	}
	var v int64
	switch r.Op {
	case "==":
		return b2i(a == b)
	case "!=":
		return b2i(a != b)
	case "<":
		return b2i(less(a, b))
	case "<=":
		return b2i(!less(b, a))
	case ">":
		return b2i(less(b, a))
	case ">=":
		return b2i(!less(a, b))
	case "+":
		if m.p.OverflowPanic && signed {
			m.checkOverflow(t, a, b, r.Op)
		}
		v = a + b
	case "-":
		if m.p.OverflowPanic && signed {
			m.checkOverflow(t, a, b, r.Op)
		}
		v = a - b
	case "*":
		if m.p.OverflowPanic && signed {
			m.checkOverflow(t, a, b, r.Op)
		}
		v = a * b
	case "&":
		v = a & b
	case "|":
		v = a | b
	case "^":
		v = a ^ b
	case "&^":
		v = a &^ b
	case "/", "%":
		if b == 0 {
			m.fail("division by zero was not checked")
		}
		switch {
		case !signed && r.Op == "/":
			v = int64(uint64(a) / uint64(b))
		case !signed:
			v = int64(uint64(a) % uint64(b))
		case b == -1 && r.Op == "/":
			v = -a
		case b == -1:
			v = 0
		case r.Op == "/":
			v = a / b
		default:
			v = a % b
		}
	case "<<", ">>":
		n := uint64(b)
		if r.Y.Type.IsInt() && r.Y.Type.Bits() < 64 {
			n &= 1<<r.Y.Type.Bits() - 1
		}
		switch {
		case r.Op == "<<" && n >= uint64(width):
			v = 0
		case r.Op == "<<":
			v = a << n
		case signed:
			v = a >> min(n, 63)
		case n >= uint64(width):
			v = 0
		default:
			mask := uint64(1)<<width - 1
			if width == 64 {
				mask = ^uint64(0)
			}
			v = int64((uint64(a) & mask) >> n)
		}
	default:
		m.unsupported("binary %s", r.Op)
	}
	return wrap(v, t)
}

func minInt(w int) int64 {
	if w >= 64 {
		return math.MinInt64
	}
	return -(int64(1) << (w - 1))
}

// checkOverflow dies when a op b overflows the signed width of t. a and b are
// already wrapped (sign-extended) values of that width.
func (m *machine) checkOverflow(t *types.Type, a, b int64, op string) {
	w := t.Bits()
	over := false
	if w < 64 {
		var exact int64
		switch op {
		case "+":
			exact = a + b
		case "-":
			exact = a - b
		case "*":
			exact = a * b
		}
		over = exact != wrap(exact, t)
	} else {
		switch op {
		case "+":
			over = b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b
		case "-":
			over = b < 0 && a > math.MaxInt64+b || b > 0 && a < math.MinInt64+b
		case "*":
			hi, lo := bits.Mul64(uint64(a), uint64(b))
			// bits.Mul64 multiplies the unsigned bit patterns. The signed
			// product's high word is that hi minus the sign extensions of
			// the negative operands: a = ua - (a<0 ? 2^64 : 0), so
			// a*b = ua*ub - (a<0 ? ub : 0)*2^64 - (b<0 ? ua : 0)*2^64
			// (mod 2^128).
			if a < 0 {
				hi -= uint64(b)
			}
			if b < 0 {
				hi -= uint64(a)
			}
			over = int64(hi) != int64(lo)>>63
		}
	}
	if over {
		m.die(fmt.Sprintf("integer overflow: %d %s %d", a, op, b))
	}
}

func (m *machine) cast(x value, from, to *types.Type) value {
	isInt := func(t *types.Type) bool { return t.IsInt() || t.Kind == types.Bool }
	switch {
	case from == to:
		return x
	case isInt(from) && isInt(to):
		v := x.(int64)
		if !from.IsSigned() && from.Kind != types.Bool {
			// Kept as the bits; widening from unsigned adds zeros.
			if w := from.Bits(); w < 64 {
				v &= 1<<w - 1
			}
		}
		return wrap(v, to)
	case isInt(from) && to.IsFloat():
		v := x.(int64)
		f := float64(v)
		if !from.IsSigned() {
			f = float64(uint64(v))
		}
		if to.Kind == types.Float32 {
			if from.IsSigned() {
				return float64(float32(v))
			}
			return float64(float32(uint64(v)))
		}
		return f
	case from.IsFloat() && to.IsInt():
		return saturate(x.(float64), to)
	case from.IsFloat() && to.IsFloat():
		if to.Kind == types.Float32 {
			return float64(float32(x.(float64)))
		}
		return x
	case to.Kind == types.RawPtr || to.Kind == types.Box || to.Kind == types.Ref:
		if h, ok := x.(header); ok {
			if isPair(to) {
				return h // &[]byte as &string and back: still {ptr, len}
			}
			return h.data
		}
		p, ok := x.(pointer)
		if !ok {
			m.unsupported("cast of %T to %s", x, to)
		}
		if from.Elem != nil && from.Elem.Kind == types.Array && !p.null() && to.Elem != from.Elem {
			return m.reuse(p, from.Elem, to.Elem)
		}
		if !p.null() {
			return m.recast(p, from.Elem, to.Elem)
		}
		return p
	}
	m.unsupported("cast %s to %s", from, to)
	return nil
}

// reuse casts a pointer to an array, which std takes as scratch space: the
// bytes of a [N]uint, or room for one value of another type.
func (m *machine) reuse(p pointer, from, to *types.Type) pointer {
	c := m.deref(p)
	a, ok := c.v.(*agg)
	if !ok {
		return p
	}
	if to == from.Elem {
		return pointer{cells: a.c, life: p.life}
	}
	if to.Kind == types.Uint8 {
		size, _ := sizeOf(from)
		b := &agg{make([]*cell, size)}
		for i := range b.c {
			b.c[i] = &cell{int64(0)}
		}
		c.v = b
		return pointer{cells: b.c, life: p.life}
	}
	// Zeroed words read as the zero value of the other type.
	for _, x := range a.c {
		if x.v != int64(0) {
			c.v = blank(to).v
			return p
		}
	}
	c.v = zeroValue(to)
	return p
}

// first is a pointer to the first word of a box: atomics are applied to what
// a pointer to a whole struct was cast to.
func (m *machine) first(p pointer) *cell {
	c := m.deref(p)
	for {
		a, ok := c.v.(*agg)
		if !ok || len(a.c) == 0 {
			return c
		}
		c = a.c[0]
	}
}

func saturate(f float64, t *types.Type) int64 {
	if f != f {
		return 0
	}
	w := t.Bits()
	if t.IsSigned() {
		lo, hi := -math.Ldexp(1, w-1), math.Ldexp(1, w-1)
		switch {
		case f <= lo:
			return int64(-1) << (w - 1)
		case f >= hi:
			return int64(uint64(1)<<(w-1) - 1)
		}
		return int64(f)
	}
	switch {
	case f <= 0:
		return 0
	case f >= math.Ldexp(1, w):
		return wrap(-1, t)
	}
	return wrap(int64(uint64(f)), t)
}

// sizes in bytes, near enough to what codegen lays out.
func sizeOf(t *types.Type) (size, align int64) {
	switch t.Kind {
	case types.Void, types.Never:
		return 0, 1
	case types.Bool, types.Int8, types.Uint8:
		return 1, 1
	case types.Int16, types.Uint16:
		return 2, 2
	case types.Int32, types.Uint32, types.Float32:
		return 4, 4
	case types.String, types.List, types.Func:
		return 24, 8
	case types.Ref:
		if isPair(t) {
			return 16, 8
		}
		return 8, 8
	case types.Array:
		s, a := sizeOf(t.Elem)
		return s * t.Len, a
	case types.Struct, types.Tuple:
		var s, al int64 = 0, 1
		for _, x := range memberTypes(t) {
			n, a := sizeOf(x)
			s = (s+a-1)/a*a + n
			al = max(al, a)
		}
		return (s + al - 1) / al * al, al
	case types.Enum:
		var s, al int64 = 0, 1
		for _, v := range t.Named.Variants {
			var n int64
			for _, x := range v.Types {
				k, a := sizeOf(x)
				n = (n+a-1)/a*a + k
				al = max(al, a)
			}
			s = max(s, n)
		}
		s += al
		return (s + al - 1) / al * al, al
	}
	return 8, 8
}

func (m *machine) intrinsic(fr *frame, s *mir.Assign, r *mir.Intrinsic, t *types.Type) {
	args := make([]value, len(r.Args))
	for i, o := range r.Args {
		if !isVoid(o.Type) {
			args[i] = m.operand(fr, o)
		}
	}
	set := func(v value) { m.set(fr, s.Dst, v) }
	ptr := func(i int) pointer {
		switch p := args[i].(type) {
		case pointer:
			return p
		case header:
			return p.data
		}
		m.unsupported("pointer argument %T of intrinsic %d", args[i], r.Op)
		return pointer{}
	}
	num := func(i int) int64 {
		n, ok := args[i].(int64)
		if !ok {
			m.unsupported("integer argument %T of intrinsic %d", args[i], r.Op)
		}
		return n
	}
	targ := func() *types.Type {
		if len(r.TArgs) == 0 {
			m.unsupported("intrinsic %d without a type", r.Op)
		}
		return r.TArgs[0]
	}
	elem := func() *types.Type {
		if x := r.Args[0].Type; x.Elem != nil {
			return x.Elem
		}
		return targ()
	}
	// listCell is the header a borrow of a list or string refers to.
	listCell := func() header {
		switch v := args[0].(type) {
		case header:
			return v
		case pointer:
			h, ok := m.deref(v).v.(header)
			if !ok {
				m.fail("use of a list that has no value, in %s", m.where())
			}
			return h
		}
		m.unsupported("list argument %T", args[0])
		return header{}
	}
	float := func(f func(float64) float64) {
		v := f(args[0].(float64))
		if r.Args[0].Type.Kind == types.Float32 {
			v = float64(float32(v))
		}
		set(v)
	}
	// Atomics work on the first word of what a shared box was cast to.
	word := func() *cell { return m.first(ptr(0)) }

	switch r.Op {
	case hir.PtrLoad:
		if isVoid(t) {
			return
		}
		if p := ptr(0); p.str && t.IsInt() {
			n, _ := sizeOf(t)
			set(wrap(m.loadKey(p, n), t))
			return
		}
		c := m.deref(ptr(0))
		if c.v == nil {
			m.fail("ptr_load of a slot with no value, in %s", m.where())
		}
		// A bit copy, as in the program: std stores over the slot, forgets
		// the block, or, swapping one element with itself, reads it twice.
		set(clone(c.v))
	case hir.PtrStore:
		if isVoid(r.Args[1].Type) {
			return
		}
		if p, x := ptr(0), r.Args[1].Type; p.str && x.IsInt() {
			n, _ := sizeOf(x)
			m.storeKey(p, n, num(1))
			return
		}
		put(m.deref(ptr(0)), args[1])
	case hir.PtrAdd:
		p := ptr(0)
		if n := num(1); n != 0 {
			if p.null() {
				m.fail("arithmetic on a null pointer")
			}
			if p.str {
				size, _ := sizeOf(elem())
				p.off += n * size
			} else {
				p.i += int(n)
			}
		}
		set(p)
	case hir.PtrSub:
		p, q := ptr(0), ptr(1)
		d := int64(p.i - q.i)
		if len(p.cells) > 0 && len(q.cells) > 0 && &p.cells[0] != &q.cells[0] {
			d += 1 << 40 // different blocks are apart
		}
		set(d)
	case hir.PtrOfPlace:
		switch v := args[0].(type) {
		case pointer:
			// The optimiser's lists in the frame: a pointer to the array typed
			// as a pointer to its first element.
			if a := r.Args[0].Type.Elem; a != nil && a.Kind == types.Array && t.Elem == a.Elem {
				v = m.reuse(v, a, t.Elem)
			}
			set(v)
		default:
			set(pointer{cells: []*cell{{v}}, life: fr.lives[s.Dst.Local]})
		}
	case hir.SizeOf:
		n, _ := sizeOf(targ())
		set(n)
	case hir.AlignOf:
		_, a := sizeOf(targ())
		set(a)
	case hir.NeedsDrop:
		set(b2i(!isVoid(targ()) && targ().NeedsDrop()))
	case hir.DropAt:
		if x := elem(); !isVoid(x) && x.NeedsDrop() {
			m.drop(x, m.deref(ptr(0)), "drop_at")
		}
	case hir.DropFn:
		if x := targ(); !isVoid(x) && x.NeedsDrop() {
			set(closure{dropOf: x})
		} else {
			set(pointer{})
		}
	case hir.Forget:
	case hir.MemAlloc:
		x := targ()
		if isVoid(x) {
			x = nil
		}
		if num(0) < 0 {
			m.die("out of memory")
		}
		set(m.alloc(num(0), x, m.where()))
	case hir.MemAllocZero:
		zt := targ()
		x := zt
		if isVoid(x) {
			x = nil
		}
		if num(0) < 0 {
			m.die("out of memory")
		}
		p := m.alloc(num(0), x, m.where())
		for i := range num(0) {
			put(m.elem(p, i), zeroValue(zt))
		}
		set(p)
	case hir.MemFree:
		p := ptr(0)
		if !p.null() && int64(len(p.cells)) != num(1) {
			m.fail("mem_free of %d elements of a block of %d, in %s", num(1), len(p.cells), m.where())
		}
		m.free(p, m.where())
	case hir.MemRealloc:
		p, old, n := ptr(0), num(1), num(2)
		if !p.null() && int64(len(p.cells)) != old {
			m.fail("mem_realloc of %d elements of a block of %d, in %s", old, len(p.cells), m.where())
		}
		x := elem()
		if isVoid(x) {
			x = nil
		}
		q := m.alloc(n, x, m.where())
		for i := range min(old, n) {
			c := m.elem(p, i)
			q.cells[i] = &cell{c.v}
		}
		m.free(p, m.where())
		set(q)
	case hir.MemCopy, hir.MemMove:
		m.copyCells(ptr(0), ptr(1), num(2), elem())
	case hir.MemZero:
		p := ptr(0)
		for i := range num(1) {
			put(m.elem(p, i), zeroValue(elem()))
		}
	case hir.ListPtr, hir.StrPtr:
		set(listCell().data)
	case hir.ListCap, hir.StrCap:
		set(listCell().cap)
	case hir.ListFromRaw, hir.StrFromRaw:
		set(header{ptr(0), num(1), num(2)})
	case hir.ListSet, hir.StrSet:
		p, ok := args[0].(pointer)
		if !ok {
			m.unsupported("list_set of %T", args[0])
		}
		m.deref(p).v = header{ptr(1), num(2), num(3)}
	case hir.WindowRaw, hir.StrWindow:
		p := ptr(0)
		if p.str {
			p = m.text(p)
		}
		m.window(fr, s.Dst, p, num(1))
	case hir.Len:
		switch v := args[0].(type) {
		case header:
			set(v.len)
		case pointer:
			set(m.length(fr, m.deref(v), s.Dst))
		default:
			m.unsupported("len of %T", v)
		}
	case hir.Likely, hir.Unlikely:
		set(args[0])
	case hir.Panic:
		m.die(m.str(args[0]))
	case hir.RefFromPtr, hir.RefMutFromPtr:
		p := ptr(0)
		if isPair(t) {
			h, ok := m.deref(p).v.(header)
			if !ok {
				m.fail("borrow of a list that has no value, in %s", m.where())
			}
			set(h)
			return
		}
		m.deref(p)
		set(p)
	case hir.Sqrt:
		float(math.Sqrt)
	case hir.Floor:
		float(math.Floor)
	case hir.Ceil:
		float(math.Ceil)
	case hir.Trunc:
		float(math.Trunc)
	case hir.Fabs:
		float(math.Abs)
	case hir.Fma:
		v := math.FMA(args[0].(float64), args[1].(float64), args[2].(float64))
		if r.Args[0].Type.Kind == types.Float32 {
			v = float64(float32(v))
		}
		set(v)
	case hir.Popcount, hir.Clz, hir.Ctz:
		x := r.Args[0].Type
		w := x.Bits()
		u := uint64(num(0))
		if w < 64 {
			u &= 1<<w - 1
		}
		var n int
		switch r.Op {
		case hir.Popcount:
			n = bits.OnesCount64(u)
		case hir.Clz:
			n = bits.LeadingZeros64(u) - (64 - w)
		default:
			n = min(bits.TrailingZeros64(u), w)
		}
		set(wrap(int64(n), t))
	case hir.Bswap:
		w := r.Args[0].Type.Bits()
		set(wrap(int64(bits.ReverseBytes64(uint64(num(0)))>>(64-w)), t))
	case hir.RotL:
		w := r.Args[0].Type.Bits()
		u := uint64(num(0))
		if w < 64 {
			u &= 1<<w - 1
		}
		k := int(uint64(num(1))) & (w - 1)
		set(wrap(int64(u<<k|u>>(w-k)), t))
	case hir.MulHi:
		h, _ := bits.Mul64(uint64(num(0)), uint64(num(1)))
		set(int64(h))
	case hir.AtomicLoad:
		set(word().v)
	case hir.AtomicStore:
		word().v = num(1)
	case hir.AtomicAdd:
		c := word()
		old, ok := c.v.(int64)
		if !ok {
			m.fail("atomic on a slot with no value")
		}
		c.v = old + num(1)
		set(old)
	case hir.AtomicCAS:
		c := word()
		ok := c.v == args[1]
		if ok {
			c.v = args[2]
		}
		set(b2i(ok))
	case hir.FnPtr:
		set(args[0])
	case hir.StaticRef:
		set(m.table(int(num(0))))
	case hir.IfaceMake:
		i := int(num(1))
		c := m.p.VTables[i].Concrete
		var p pointer
		if isVoid(c) {
			p = m.alloc(0, nil, "interface")
		} else {
			p = m.alloc(1, nil, "interface value in "+m.where())
			p.cells[0].v = args[0]
		}
		set(&agg{[]*cell{{p}, {int64(i + 1)}}})
	case hir.IfaceRef:
		p, ok := args[0].(pointer)
		if !ok {
			p = pointer{cells: []*cell{{args[0]}}, life: fr.lives[s.Dst.Local]}
		}
		pair := &agg{[]*cell{{p}, {num(1) + 1}}}
		set(pointer{cells: []*cell{{pair}}, life: fr.lives[s.Dst.Local]})
	case hir.IfaceTypeID, hir.IfaceRecast:
		self, ok := m.deref(ptr(0)).v.(*agg)
		if !ok {
			m.fail("look inside an interface value that is gone")
		}
		vt, ok := self.c[1].v.(int64)
		if !ok {
			m.fail("look inside an interface value that is gone")
		}
		if r.Op == hir.IfaceTypeID {
			set(m.p.VTables[vt-1].ID)
			return
		}
		pair := &agg{[]*cell{{self.c[0].v}, {num(1)}}}
		set(pointer{cells: []*cell{{pair}}, life: fr.lives[s.Dst.Local]})
	case hir.VTablePtr:
		set(num(0) + 1)
	case hir.IfaceMethod:
		self, ok := m.deref(ptr(0)).v.(*agg)
		if !ok {
			m.fail("method of an interface value that is gone")
		}
		vt := self.c[1].v.(int64)
		fn := closure{sym: m.p.VTables[vt-1].Methods[num(1)], env: self.c[0].v}
		set(pointer{cells: []*cell{{fn}}, life: fr.lives[s.Dst.Local]})
	default:
		m.unsupported("intrinsic %d", r.Op)
	}
}

// copyCells is mem_copy. The one reinterpretation std makes, loading a word
// from bytes for hashing, is put together by hand.
func (m *machine) copyCells(dst, src pointer, n int64, elem *types.Type) {
	if n == 0 {
		return
	}
	if dst.str || src.str {
		m.copyKey(dst, src, n)
		return
	}
	if first := m.deref(dst); n > 1 && len(dst.cells) == 1 {
		if _, isInt := first.v.(int64); isInt || first.v == nil {
			var v uint64
			for i := n - 1; i >= 0; i-- {
				b, ok := m.elem(src, i).v.(int64)
				if !ok {
					m.fail("mem_copy from a slot with no value")
				}
				v = v<<8 | uint64(b)&255
			}
			first.v = int64(v)
			return
		}
	}
	if m.splitWord(dst, src, n) {
		return
	}
	tmp := make([]value, n)
	for i := range n {
		tmp[i] = clone(m.elem(src, i).v)
	}
	for i := range n {
		put(m.elem(dst, i), tmp[i])
	}
}

// table is a borrow of a constant: a header for a list, else a pointer.
func (m *machine) table(i int) value {
	if v, ok := m.tables[i]; ok {
		return v
	}
	t := m.p.Tables[i]
	v := m.tableValue(t.Value, t.Type)
	if t.Type.Kind != types.List {
		v = pointer{cells: []*cell{{v}}, life: &life{what: "constant table"}}
	}
	m.tables[i] = v
	return v
}

// tableValue is a constant of a Table. Lists in it have capacity 0, as
// literals do: they are never freed.
func (m *machine) tableValue(v any, t *types.Type) value {
	switch v := v.(type) {
	case hir.TableTag:
		return &enum{tag: int(v), vars: map[int][]*cell{}}
	case []any:
		cs := make([]*cell, len(v))
		for i, x := range v {
			e := t.Elem
			if t.Kind != types.Array && t.Kind != types.List {
				e = memberTypes(t)[i]
			}
			cs[i] = &cell{m.tableValue(x, e)}
		}
		if t.Kind == types.List {
			return header{data: pointer{cells: cs, life: &life{what: "constant table"}}, len: int64(len(cs))}
		}
		return &agg{cs}
	}
	x := m.constant(v, t)
	if h, ok := x.(header); ok {
		h.cap = 0
		return h
	}
	return x
}
