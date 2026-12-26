package lower

import (
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// effect evaluates e and drops its value at the end of the statement.
func (c *fn) effect(e hir.Expr) {
	t := e.Type()
	if isVoid(t) {
		c.into(e, c.voidPlace())
		return
	}
	id := c.temp(t)
	c.into(e, mir.L(id))
	if t.NeedsDrop() {
		c.own(id)
	}
}

// newTemp evaluates e into a temporary of this statement.
func (c *fn) newTemp(e hir.Expr) mir.LocalID {
	id := c.temp(e.Type())
	c.into(e, mir.L(id))
	if e.Type().NeedsDrop() {
		c.own(id)
	}
	return id
}

// operand evaluates e to something an instruction can read. A Copy or Move
// operand is read by the instruction, so use stable if anything can happen in
// between.
func (c *fn) operand(e hir.Expr) mir.Operand {
	t := e.Type()
	if isVoid(t) {
		c.into(e, c.voidPlace())
		return constant(c.void(), nil)
	}
	switch e := e.(type) {
	case *hir.Const:
		return constant(t, e.V)
	case *hir.Copy:
		return mir.Operand{Kind: mir.OpCopy, Place: c.place(e.Place), Type: t}
	case *hir.Move:
		if d, ok := e.Place.(*hir.Deref); ok {
			return use(c.unbox(d), t)
		}
		return mir.Operand{Kind: mir.OpMove, Place: c.place(e.Place), Type: t}
	case *hir.Borrow:
		if s, ok := staticString(e); ok {
			return constant(t, s)
		}
	}
	return use(c.newTemp(e), t)
}

// unbox moves the content of an owned box into a temporary and frees the shell.
func (c *fn) unbox(d *hir.Deref) mir.LocalID {
	box := c.place(d.X)
	id := c.temp(d.Type())
	c.assign(mir.L(id), &mir.Use{X: read(box.With(mir.Proj{Kind: mir.ProjDeref, Type: d.Type()}), d.Type())})
	if d.Type().NeedsDrop() {
		c.own(id)
	}
	c.freeShell(box)
	c.emit(&mir.Forget{Local: box.Local})
	return id
}

func (c *fn) freeShell(box mir.Place) {
	t := c.f.PlaceType(box)
	pt := c.u.RawPtr(t.Elem)
	raw := c.temp(pt)
	c.assign(mir.L(raw), &mir.Cast{X: mir.Operand{Kind: mir.OpMove, Place: box, Type: t}, To: pt})
	c.intrinsic(c.voidPlace(), hir.MemFree, c.void(), []*types.Type{t.Elem}, use(raw, pt), c.intConst(1))
}

// staticString matches &"literal", which needs no storage.
func staticString(b *hir.Borrow) (string, bool) {
	if tmp, ok := b.Place.(*hir.Temp); ok && !b.Mut && tmp.Type().Kind == types.String {
		if k, ok := tmp.X.(*hir.Const); ok {
			s, ok := k.V.(string)
			return s, ok
		}
	}
	return "", false
}

// stable moves the value of op into a temporary, so that later code cannot
// change what it reads.
func (c *fn) stable(op mir.Operand) mir.Operand {
	if op.Kind == mir.OpConst || len(op.Place.Proj) == 0 && c.isTemp(op.Place.Local) {
		return op
	}
	id := c.temp(op.Type)
	c.assign(mir.L(id), &mir.Use{X: op})
	if op.Type.NeedsDrop() {
		c.own(id)
	}
	return use(id, op.Type)
}

func (c *fn) isTemp(id mir.LocalID) bool {
	return int(id) > c.f.NParams && c.f.Locals[id].Name == ""
}

// operands evaluates left to right, except that exclusive borrows are taken
// after everything else.
func (c *fn) operands(es []hir.Expr) []mir.Operand {
	var order, late []int
	for i, e := range es {
		if b, ok := e.(*hir.Borrow); ok && b.Mut {
			late = append(late, i)
		} else {
			order = append(order, i)
		}
	}
	// stable: everything before this position has to be read before what follows.
	until := 0
	for n, i := range order {
		if !pure(es[i]) {
			until = n
		}
	}
	if len(late) > 0 {
		until = len(order)
	}
	ops := make([]mir.Operand, len(es))
	for n, i := range order {
		ops[i] = c.operand(es[i])
		if n < until {
			ops[i] = c.stable(ops[i])
		}
	}
	for _, i := range late {
		ops[i] = c.operand(es[i])
	}
	return ops
}

// place lowers an expression that names storage.
func (c *fn) place(e hir.Expr) mir.Place {
	switch e := e.(type) {
	case *hir.Var:
		p, ok := c.locals[e.Local]
		if !ok && isVoid(e.Type()) {
			return c.voidPlace() // bound to a payload that has no storage
		}
		if !ok {
			panic("lower: variable without a local: " + e.Local.Name)
		}
		return p
	case *hir.Field:
		return c.place(e.X).With(mir.Proj{Kind: mir.ProjField, N: e.Index, Type: e.Type()})
	case *hir.Index:
		return c.index(e)
	case *hir.Deref:
		var base mir.Place
		switch x := e.X.(type) {
		case *hir.Copy:
			base = c.place(x.Place)
		case *hir.Borrow:
			return c.place(x.Place)
		default:
			if isPlace(x) {
				base = c.place(x)
			} else {
				base = mir.L(c.newTemp(x))
			}
		}
		return base.With(mir.Proj{Kind: mir.ProjDeref, Type: e.Type()})
	case *hir.Temp:
		id := c.temp(e.Type())
		c.into(e.X, mir.L(id))
		c.own(id)
		return mir.L(id)
	}
	// A value where a place is needed: give it storage.
	id := c.temp(e.Type())
	c.into(e, mir.L(id))
	c.own(id)
	return mir.L(id)
}

// length is the number of elements of a List, Array or String place.
func (c *fn) length(p mir.Place) mir.Operand {
	if t := c.f.PlaceType(p); t.Kind == types.Array {
		return c.intConst(t.Len)
	}
	n := c.temp(c.intT())
	c.assign(mir.L(n), &mir.Len{Place: p})
	return use(n, c.intT())
}

func (c *fn) toInt(op mir.Operand) mir.Operand {
	if op.Type == c.intT() {
		return op
	}
	if v, ok := op.Const.(int64); ok {
		return c.intConst(v)
	}
	id := c.temp(c.intT())
	c.assign(mir.L(id), &mir.Cast{X: op, To: c.intT()})
	return use(id, c.intT())
}

// indexesFirst evaluates the indexes of a place like xs[f()][g()], left to
// right, before the place itself: a bounds check made for xs[f()] would mean
// nothing after g() has changed xs. A place that starts with a call needs no
// care, because own sees the borrow the call returned.
//
// after is set when something impure still follows e. The result reports
// whether the place may be computed after that.
func (c *fn) indexesFirst(e hir.Expr, after bool) bool {
	var chain []*hir.Index
	for x := e; ; {
		switch p := x.(type) {
		case *hir.Index:
			chain = append(chain, p)
			x = p.X
			continue
		case *hir.Field:
			x = p.X
			continue
		case *hir.Deref:
			x = p.X
			continue
		case *hir.Copy:
			x = p.Place
			continue
		case *hir.Borrow:
			x = p.Place
			continue
		case *hir.Var:
		default:
			return false
		}
		break
	}
	impure := after
	for _, p := range chain {
		impure = impure || !pure(p.I)
	}
	if !impure || len(chain) < 2 && !after {
		return true
	}
	if c.early == nil {
		c.early = map[*hir.Index]mir.Operand{}
	}
	for n := len(chain) - 1; n >= 0; n-- {
		if _, ok := c.early[chain[n]]; ok {
			return true
		}
		c.early[chain[n]] = c.stable(c.toInt(c.operand(chain[n].I)))
	}
	return true
}

func (c *fn) index(e *hir.Index) mir.Place {
	c.indexesFirst(e, false)
	if i, ok := c.early[e]; ok {
		base := c.place(e.X)
		delete(c.early, e) // the node may be lowered again
		if !e.Unchecked {
			c.emit(&mir.BoundsCheck{Idx: i, Len: c.length(base), Pos: e.Position()})
		}
		return base.With(mir.Proj{Kind: mir.ProjIndex, Idx: i, Type: e.Type()})
	}
	base := c.place(e.X)
	if !pure(e.I) {
		// Index temporaries of base must not be read after e.I changes them.
		for i, j := range base.Proj {
			if j.Kind == mir.ProjIndex {
				base.Proj = append([]mir.Proj(nil), base.Proj...)
				base.Proj[i].Idx = c.stable(j.Idx)
			}
		}
	}
	i := c.toInt(c.operand(e.I))
	if i.Kind != mir.OpConst && len(i.Place.Proj) > 0 {
		i = c.stable(i)
	}
	if !e.Unchecked {
		c.emit(&mir.BoundsCheck{Idx: i, Len: c.length(base), Pos: e.Position()})
	}
	return base.With(mir.Proj{Kind: mir.ProjIndex, Idx: i, Type: e.Type()})
}

// into evaluates e and initialises dst, which holds nothing, with its value.
func (c *fn) into(e hir.Expr, dst mir.Place) {
	t := e.Type()
	switch e := e.(type) {
	case *hir.Const:
		c.set(dst, constant(t, e.V))
	case *hir.Copy:
		c.set(dst, mir.Operand{Kind: mir.OpCopy, Place: c.place(e.Place), Type: t})
	case *hir.Move:
		if d, ok := e.Place.(*hir.Deref); ok {
			c.set(dst, use(c.unbox(d), t))
			return
		}
		c.set(dst, mir.Operand{Kind: mir.OpMove, Place: c.place(e.Place), Type: t})
	case *hir.Borrow:
		if s, ok := staticString(e); ok {
			c.set(dst, constant(t, s))
			return
		}
		c.assign(dst, &mir.Ref{Place: c.place(e.Place), Mut: e.Mut})
	case *hir.Window:
		c.window(e, dst)
	case *hir.Call:
		c.call(e, dst)
	case *hir.Unary:
		c.assign(dst, &mir.Unary{Op: e.Op, X: c.operand(e.X)})
	case *hir.Binary:
		ops := c.operands([]hir.Expr{e.X, e.Y})
		if (e.Op == "/" || e.Op == "%") && ops[1].Type.IsInt() && !nonZeroConst(ops[1]) {
			c.emit(&mir.NonZero{X: ops[1], Pos: e.Position()})
		}
		c.assign(dst, &mir.Binary{Op: e.Op, X: ops[0], Y: ops[1]})
	case *hir.Logic:
		c.into(e.X, dst)
		rhs, join := c.f.NewBlock(), c.f.NewBlock()
		cond := mir.Operand{Kind: mir.OpCopy, Place: dst, Type: t}
		if e.And {
			c.term(&mir.If{Cond: cond, Then: rhs, Else: join})
		} else {
			c.term(&mir.If{Cond: cond, Then: join, Else: rhs})
		}
		c.b = rhs
		c.value(e.Y, dst)
		c.start(join)
	case *hir.Conv:
		x := c.operand(e.X)
		if x.Type == t {
			c.set(dst, x)
		} else {
			c.assign(dst, &mir.Cast{X: x, To: t})
		}
	case *hir.If:
		yes, no, join := c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock()
		c.branch(e.Cond, yes, no, 0)
		c.b = yes
		c.value(e.Then, dst)
		c.goTo(join)
		c.b = no
		if e.Else != nil {
			c.value(e.Else, dst)
		}
		c.start(join)
	case *hir.StructLit:
		c.aggregate(dst, t, 0, e.Fields)
	case *hir.EnumLit:
		c.aggregate(dst, t, e.Variant, e.Args)
	case *hir.ArrayLit:
		c.aggregate(dst, t, 0, e.Elems)
	case *hir.ListLit:
		c.listLit(e, dst)
	case *hir.Repeat:
		c.repeat(e, dst)
	case *hir.BoxNew:
		pt := c.u.RawPtr(t.Elem)
		v := c.operand(e.X)
		p := c.alloc(t.Elem, c.intConst(1))
		c.intrinsic(c.voidPlace(), hir.PtrStore, c.void(), nil, use(p, pt), v)
		c.consume(v)
		c.assign(dst, &mir.Cast{X: use(p, pt), To: t})
	case *hir.FuncRef:
		c.assign(dst, &mir.FuncVal{Type: t, Sym: c.shim(e.Fn), Env: constant(c.bytePtr(), nil)})
	case *hir.Closure:
		c.closure(e, dst)
	case *hir.Match:
		c.match(e, dst)
	case *hir.BlockExpr:
		c.push(false)
		c.stmts(e.Block.Stmts)
		if e.Value != nil {
			c.value(e.Value, dst)
		}
		c.pop()
	case *hir.Intrinsic:
		c.intrinsicExpr(e, dst)
	case *hir.Go:
		c.spawn(e, dst)
	case *hir.Var, *hir.Field, *hir.Index, *hir.Deref, *hir.Temp:
		c.set(dst, read(c.place(e), t))
	default:
		panic("lower: unknown expression")
	}
}

// value is into for a conditionally executed expression: its temporaries are
// dropped here.
func (c *fn) value(e hir.Expr, dst mir.Place) {
	c.push(true)
	c.conds++
	if isVoid(e.Type()) {
		c.effect(e)
	} else {
		c.into(e, dst)
	}
	c.conds--
	c.pop()
}

func (c *fn) set(dst mir.Place, op mir.Operand) {
	if isVoid(op.Type) {
		return
	}
	c.assign(dst, &mir.Use{X: op})
	c.consume(op)
}

func nonZeroConst(op mir.Operand) bool {
	switch v := op.Const.(type) {
	case int64:
		return v != 0
	case uint64:
		return v != 0
	}
	return false
}

func (c *fn) aggregate(dst mir.Place, t *types.Type, variant int, es []hir.Expr) {
	ops := c.operands(es)
	if t.Kind == types.Enum && len(t.Named.Variants[variant].Types) == 0 {
		ops = nil // a void payload has no storage
	}
	c.assign(dst, &mir.Aggregate{Type: t, V: variant, Elems: ops})
	c.consume(ops...)
}

func (c *fn) intrinsic(dst mir.Place, op hir.Op, t *types.Type, targs []*types.Type, args ...mir.Operand) {
	c.assign(dst, &mir.Intrinsic{Op: op, TArgs: targs, Args: args, Type: t})
}

// intrinsicTemp is intrinsic into a new temporary.
func (c *fn) intrinsicTemp(op hir.Op, t *types.Type, targs []*types.Type, args ...mir.Operand) mir.Operand {
	id := c.temp(t)
	c.intrinsic(mir.L(id), op, t, targs, args...)
	return use(id, t)
}

func (c *fn) alloc(elem *types.Type, n mir.Operand) mir.LocalID {
	p := c.temp(c.u.RawPtr(elem))
	c.intrinsic(mir.L(p), hir.MemAlloc, c.u.RawPtr(elem), []*types.Type{elem}, n)
	return p
}

// listLit evaluates the elements, then allocates once and stores them.
func (c *fn) listLit(e *hir.ListLit, dst mir.Place) {
	t := e.Type()
	if len(e.Elems) == 0 {
		c.assign(dst, &mir.Use{X: constant(t, nil)})
		return
	}
	ops := c.operands(e.Elems)
	pt := c.u.RawPtr(t.Elem)
	n := c.intConst(int64(len(ops)))
	p := c.alloc(t.Elem, n)
	for i, op := range ops {
		at := use(p, pt)
		if i > 0 {
			at = c.intrinsicTemp(hir.PtrAdd, pt, nil, at, c.intConst(int64(i)))
		}
		c.intrinsic(c.voidPlace(), hir.PtrStore, c.void(), nil, at, op)
		c.consume(op)
	}
	c.intrinsic(dst, hir.ListFromRaw, t, []*types.Type{t.Elem}, use(p, pt), n, n)
}

// repeat fills an array: with zero bytes, or by evaluating X once per element.
func (c *fn) repeat(e *hir.Repeat, dst mir.Place) {
	t := e.Type()
	c.assign(dst, &mir.Use{X: constant(t, nil)})
	if e.X == nil || t.Kind != types.Array {
		return
	}
	i := c.temp(c.intT())
	c.assign(mir.L(i), &mir.Use{X: c.intConst(0)})
	header, body, exit := c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock()
	header.Loop = true
	c.start(header)
	more := c.temp(c.boolT())
	c.assign(mir.L(more), &mir.Binary{Op: "<", X: use(i, c.intT()), Y: c.intConst(t.Len)})
	c.term(&mir.If{Cond: use(more, c.boolT()), Then: body, Else: exit})
	c.b = body
	c.value(e.X, dst.With(mir.Proj{Kind: mir.ProjIndex, Idx: use(i, c.intT()), Type: t.Elem}))
	c.assign(mir.L(i), &mir.Binary{Op: "+", X: use(i, c.intT()), Y: c.intConst(1)})
	c.goTo(header)
	c.b = exit
}

func (c *fn) window(e *hir.Window, dst mir.Place) {
	late := !(pure(e.Lo) && pure(e.Hi)) && c.indexesFirst(e.Place, true)
	var base mir.Place
	if !late {
		base = c.place(e.Place)
	}
	bound := func(x hir.Expr) mir.Operand {
		op := c.toInt(c.operand(x))
		if op.Kind != mir.OpConst {
			op = c.stable(op)
		}
		return op
	}
	var lo, hi mir.Operand
	if e.Lo != nil {
		lo = bound(e.Lo)
	} else {
		lo = c.intConst(0)
	}
	if e.Hi != nil {
		hi = bound(e.Hi)
	}
	if late {
		base = c.place(e.Place)
	}
	if e.Hi != nil {
		c.emit(&mir.BoundsCheck{Idx: hi, Len: c.length(base), Slice: true, Pos: e.Position()})
		if e.Lo != nil {
			c.emit(&mir.BoundsCheck{Idx: lo, Len: hi, Slice: true, Pos: e.Position()})
		}
	} else {
		hi = c.length(base)
		if e.Lo != nil {
			c.emit(&mir.BoundsCheck{Idx: lo, Len: hi, Slice: true, Pos: e.Position()})
		}
	}
	c.assign(dst, &mir.Window{Place: base, Lo: lo, Hi: hi, Mut: e.Mut})
}

func (c *fn) call(e *hir.Call, dst mir.Place) {
	call := &mir.Call{Dst: dst, Pos: e.Position(), Detached: e.Fn != nil && e.Fn.Detached}
	var res *types.Type
	if e.Fn != nil {
		f := c.declare(e.Fn)
		call.Sym, res = f.Sym, f.Locals[0].Type
		call.Args = c.operands(e.Args)
		if f.IsClosure { // only a closure without captures can be called by name
			call.Args = append(call.Args, constant(c.bytePtr(), nil))
		}
	} else {
		res = e.Ptr.Type().Elem.Result
		if pure(e.Ptr) {
			// The func value is borrowed last, so that f(f(x)) works for a
			// closure that needs exclusive access to itself.
			call.Args = c.operands(e.Args)
			ptr := c.operand(e.Ptr)
			call.Ptr = &ptr
		} else {
			ops := c.operands(append([]hir.Expr{e.Ptr}, e.Args...))
			call.Ptr, call.Args = &ops[0], ops[1:]
		}
	}
	c.finishCall(call, res)
}

func (c *fn) finishCall(call *mir.Call, res *types.Type) {
	if isVoid(res) {
		call.Dst = c.voidPlace()
	}
	c.emit(call)
	c.consume(call.Args...)
	if res.Kind == types.Never {
		c.term(&mir.Unreachable{})
	}
}

func (c *fn) intrinsicExpr(e *hir.Intrinsic, dst mir.Place) {
	t := e.Type()
	switch e.Op {
	case hir.Panic:
		c.term(&mir.Panic{Msg: c.operand(e.Args[0]), Pos: e.Position()})
		return
	case hir.Len:
		if b, ok := e.Args[0].(*hir.Borrow); ok {
			c.assign(dst, &mir.Len{Place: c.place(b.Place)})
			return
		}
		r := mir.L(c.newTemp(e.Args[0]))
		c.assign(dst, &mir.Len{Place: r.With(mir.Proj{Kind: mir.ProjDeref, Type: e.Args[0].Type().Elem})})
		return
	case hir.Forget:
		op := c.operand(e.Args[0])
		if isVoid(op.Type) || op.Kind == mir.OpConst {
			return
		}
		id := op.Place.Local
		if op.Kind != mir.OpMove || len(op.Place.Proj) > 0 {
			id = c.temp(op.Type)
			c.assign(mir.L(id), &mir.Use{X: op})
		}
		c.consume(use(id, op.Type))
		c.emit(&mir.Forget{Local: id})
		return
	case hir.FnPtr:
		if r, ok := e.Args[0].(*hir.FuncRef); ok {
			c.assign(dst, &mir.Use{X: constant(t, mir.FnSym(c.declare(r.Fn).Sym))})
			return
		}
	case hir.ScopeCurrent:
		for i := len(c.frames) - 1; i >= 0; i-- {
			if s := c.frames[i].scope; s >= 0 {
				p := c.scopePtr(s)
				c.assign(dst, &mir.Cast{X: p, To: t})
				return
			}
		}
		c.assign(dst, &mir.Use{X: constant(t, nil)})
		return
	}
	ops := c.operands(e.Args)
	if isVoid(t) {
		dst = c.voidPlace()
	}
	c.intrinsic(dst, e.Op, t, e.TArgs, ops...)
	c.consume(ops...)
}

// branch evaluates a condition and jumps.
func (c *fn) branch(e hir.Expr, yes, no *mir.Block, likely int) {
	switch x := e.(type) {
	case *hir.Unary:
		if x.Op == "!" {
			if likely == 1 || likely == 2 {
				likely = 3 - likely
			}
			c.branch(x.X, no, yes, likely)
			return
		}
	case *hir.Logic:
		mid := c.f.NewBlock()
		if x.And {
			c.branch(x.X, mid, no, likely)
		} else {
			c.branch(x.X, yes, mid, likely)
		}
		c.b = mid
		c.conds++
		c.branch(x.Y, yes, no, likely)
		c.conds--
		return
	case *hir.Intrinsic:
		switch x.Op {
		case hir.Likely:
			c.branch(x.Args[0], yes, no, 1)
			return
		case hir.Unlikely:
			c.branch(x.Args[0], yes, no, 2)
			return
		case hir.Unpredictable:
			c.branch(x.Args[0], yes, no, mir.Unpredictable)
			return
		}
	}
	fr := c.push(true)
	op := c.operand(e)
	if len(fr.items) > 0 && op.Kind != mir.OpConst {
		id := c.temp(op.Type)
		c.assign(mir.L(id), &mir.Use{X: op})
		op = use(id, op.Type)
	}
	c.pop()
	c.term(&mir.If{Cond: op, Then: yes, Else: no, Likely: likely})
}
