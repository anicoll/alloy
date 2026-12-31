package lower

import (
	"slices"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// A defer outside conditional code is run by every exit lowered after it: they
// all pass through it. One inside a branch has a flag. The checker rejects
// defer in loops and scope blocks.

type deferred struct {
	flag mir.LocalID // -1: unconditional
	call *hir.Call
	// late are the arguments (the func value first, if the call is indirect)
	// that are borrows: they are taken when the call runs. The others were
	// evaluated into ops.
	args  []hir.Expr
	ops   []mir.Operand
	late  []bool
	items []item // temporaries that live until the call has run
}

func (c *fn) deferStmt(s *hir.Defer) {
	call, ok := s.Call.(*hir.Call)
	if !ok || c.loops > 0 {
		c.unsupported(s.Pos, "this form of defer")
		return
	}
	for _, l := range s.Through {
		c.through = append(c.through, point{l, c.b, len(c.b.Stmts), s.Pos})
	}
	d := &deferred{flag: -1, call: call}
	if call.Fn == nil {
		d.args = append(d.args, call.Ptr)
	}
	d.args = append(d.args, call.Args...)
	d.ops, d.late = make([]mir.Operand, len(d.args)), make([]bool, len(d.args))
	first := len(c.f.Locals)
	kept := c.takeForDefer()
	c.push(false)
	for i, a := range d.args {
		if b, ok := a.(*hir.Borrow); ok {
			if _, static := staticString(b); !static {
				d.late[i] = true
				if tmp, ok := b.Place.(*hir.Temp); ok && !isClosure(tmp.X) {
					// The temporary is made now and borrowed later.
					id := c.temp(tmp.Type())
					c.into(tmp.X, mir.L(id))
					c.own(id)
					v := &hir.Local{Type: tmp.Type()}
					c.locals[v] = mir.L(id)
					n := *b
					n.Place = &hir.Var{T: tmp.T, Local: v}
					d.args[i] = &n
				}
				continue
			}
		}
		d.ops[i] = c.stable(c.operand(a))
	}
	d.items = c.discard()
	keep := map[mir.LocalID]bool{}
	for _, it := range kept {
		keep[it.id] = true
	}
	// Released after the temporaries, which may borrow them.
	d.items = append(kept, d.items...)
	// The argument temporaries are now owned by the defer.
	have := map[mir.LocalID]bool{}
	for _, it := range d.items {
		have[it.id] = true
	}
	for i, op := range d.ops {
		if !d.late[i] && op.Kind != mir.OpConst && !have[op.Place.Local] {
			d.items = append(d.items, item{id: op.Place.Local, drop: true, dead: true})
		}
	}
	if c.conds > 0 {
		d.flag = c.f.NewLocal("deferred", c.boolT(), s.Pos)
		c.init = append(c.init, &mir.Assign{Dst: mir.L(d.flag), X: &mir.Use{X: constant(c.boolT(), false)}})
		// Zeroed at entry so that they are initialised on every path.
		for _, it := range d.items {
			if it.run == nil && (int(it.id) >= first || keep[it.id]) {
				c.init = append(c.init, &mir.Assign{Dst: mir.L(it.id), X: &mir.Use{X: constant(c.f.Locals[it.id].Type, nil)}})
			}
		}
		c.assign(mir.L(d.flag), &mir.Use{X: constant(c.boolT(), true)})
	}
	c.defers = append(c.defers, d)
}

// takeForDefer removes the variables of forDefer from the frames that would
// drop them.
func (c *fn) takeForDefer() (items []item) {
	for _, id := range c.forDefer {
		for _, fr := range c.frames {
			i := slices.IndexFunc(fr.items, func(it item) bool { return it.run == nil && it.id == id })
			if i >= 0 {
				items = append(items, fr.items[i])
				fr.items = slices.Delete(slices.Clone(fr.items), i, i+1)
				break
			}
		}
	}
	c.forDefer = nil
	return items
}

// run performs a deferred call and drops what it kept.
func (c *fn) run(d *deferred) {
	c.push(false) // for closure environments
	c.push(true)
	ops := append([]mir.Operand(nil), d.ops...)
	for i, a := range d.args {
		if d.late[i] {
			ops[i] = c.operand(a)
		}
	}
	call := &mir.Call{Pos: d.call.Position()}
	res := d.call.Type()
	if d.call.Fn != nil {
		f := c.declare(d.call.Fn)
		call.Sym, call.Args, res = f.Sym, ops, f.Locals[0].Type
		if f.IsClosure {
			call.Args = append(call.Args, constant(c.bytePtr(), nil))
		}
	} else {
		call.Ptr, call.Args, res = &ops[0], ops[1:], d.call.Ptr.Type().Elem.Result
	}
	if !isVoid(res) {
		call.Dst = mir.L(c.temp(res))
	}
	c.finishCall(call, res)
	if !isVoid(res) {
		c.drop(call.Dst)
	}
	c.pop()
	c.pop()
	c.cleanup(&frame{items: d.items})
}

func (c *fn) runDefers() {
	for i := len(c.defers) - 1; i >= 0; i-- {
		d := c.defers[i]
		if d.flag < 0 {
			c.run(d)
			continue
		}
		yes, no, join := c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock()
		c.term(&mir.If{Cond: use(d.flag, c.boolT()), Then: yes, Else: no})
		c.b = yes
		c.run(d)
		c.goTo(join)
		c.b = no
		for _, it := range d.items {
			if it.run == nil {
				c.emit(&mir.Forget{Local: it.id})
			}
		}
		c.start(join)
	}
}

func isClosure(e hir.Expr) bool {
	_, ok := e.(*hir.Closure)
	return ok
}

// point is a place in the code that concerns a reference or box variable.
type point struct {
	local *hir.Local
	b     *mir.Block
	i     int
	pos   ast.Pos
}

// checkPoints refuses to point a reference or box elsewhere where a deferred
// call that goes through it may already be waiting: it would then change
// another place than the defer statement named.
func (c *fn) checkPoints() {
	// A variable that is also pointed elsewhere has a bit.
	bit := map[*hir.Local]int{}
	for _, p := range c.points {
		if _, ok := bit[p.local]; !ok {
			bit[p.local] = len(bit)
		}
	}
	closure := map[ast.Pos]bool{}
	gen := map[*mir.Block][]point{}
	roots := []*mir.Block{c.f.Blocks[0]}
	for _, d := range c.through {
		if t := d.local.Type; t.Kind != types.Ref && t.Kind != types.Box {
			continue
		}
		if d.local.ClosurePoints && !closure[d.pos] {
			closure[d.pos] = true
			c.d.Errorf(d.pos, "a deferred call can't go through %s: a func literal or local function points it elsewhere", d.local.Name)
		}
		if _, ok := bit[d.local]; ok {
			gen[d.b] = append(gen[d.b], d)
			roots = append(roots, d.b)
		}
	}
	if len(gen) == 0 {
		return
	}
	// The variables with a call waiting where each block starts, found in one
	// flow over the graph: the number of passes grows with how deep loops
	// nest, not with how many variables there are.
	order := postorder(roots)
	in := map[*mir.Block][]uint64{}
	words := (len(bit) + 63) / 64
	for _, b := range order {
		in[b] = make([]uint64, words)
	}
	out := make([]uint64, words)
	for changed := true; changed; {
		changed = false
		for _, b := range slices.Backward(order) {
			copy(out, in[b])
			for _, d := range gen[b] {
				n := bit[d.local]
				out[n/64] |= 1 << (n % 64)
			}
			for _, s := range mir.Succs(b.Term) {
				to := in[s]
				for i, w := range out {
					if w&^to[i] != 0 {
						to[i] |= w
						changed = true
					}
				}
			}
		}
	}
	bad := map[ast.Pos]bool{}
	for _, p := range c.points {
		n := bit[p.local]
		waiting := in[p.b] != nil && in[p.b][n/64]&(1<<(n%64)) != 0
		for _, d := range gen[p.b] {
			waiting = waiting || d.local == p.local && d.i <= p.i
		}
		if waiting && !bad[p.pos] {
			bad[p.pos] = true
			c.d.Errorf(p.pos, "can't point %s elsewhere: a deferred call above uses what it points to", p.local.Name)
		}
	}
}

// postorder lists the blocks that the roots reach, each after its successors
// apart from those that lead back to it.
func postorder(roots []*mir.Block) (order []*mir.Block) {
	seen := map[*mir.Block]bool{}
	var visit func(b *mir.Block)
	visit = func(b *mir.Block) {
		if seen[b] {
			return
		}
		seen[b] = true
		for _, s := range mir.Succs(b.Term) {
			visit(s)
		}
		order = append(order, b)
	}
	for _, b := range roots {
		visit(b)
	}
	return order
}

// held is a local that stands for the copies deferred calls have of a
// variable: what it holds stays borrowed however often it is added to.
type held struct{ by, of mir.LocalID }

func (c *fn) hold(s *hir.Hold) {
	name := "defers.copy"
	if !s.Loop {
		name = "defers.copy.outside"
	}
	for _, e := range readPlaces(s.Fn, captured(s.Fn, s.Captured), s.Args) {
		if isVoid(e.Type()) {
			continue
		}
		p := c.place(e)
		t := c.u.Ref(e.Type())
		by := c.f.NewLocal(name, t, s.Pos)
		c.init = append(c.init, &mir.Assign{Dst: mir.L(by), X: &mir.Use{X: constant(t, nil)}})
		ref := c.temp(t)
		c.assign(mir.L(ref), &mir.Ref{Place: p})
		c.emit(&mir.Hold{Holder: by, Args: []mir.Operand{use(ref, t)}, Pos: s.Pos})
		c.held = append(c.held, held{by, p.Local})
	}
}

// captured maps the captures of fn that are copies to what they are copies of.
func captured(fn *hir.Func, with []hir.Expr) map[*hir.Local]hir.Expr {
	of := map[*hir.Local]hir.Expr{}
	for i, x := range with {
		if x, ok := x.(*hir.Copy); ok {
			of[fn.Captures[i]] = x.Place
		}
	}
	return of
}

// readPlaces lists what fn reads of the variables it has copies of, in terms of
// the function around it: a field where only that is read, else the whole.
// With skipOwn, the own funcs that fn makes don't count.
func readPlaces(fn *hir.Func, of map[*hir.Local]hir.Expr, skipOwn bool) (read []hir.Expr) {
	// place is e in the function around fn, if it is a copy or a field of one.
	var place func(e hir.Expr) (hir.Expr, bool)
	place = func(e hir.Expr) (hir.Expr, bool) {
		switch e := e.(type) {
		case *hir.Var:
			p, ok := of[e.Local]
			return p, ok
		case *hir.Field:
			if x, ok := place(e.X); ok {
				return &hir.Field{T: e.T, X: x, Index: e.Index}, true
			}
		}
		return nil, false
	}
	var visit func(n any) bool
	visit = func(n any) bool {
		switch n := n.(type) {
		case *hir.Var, *hir.Field:
			p, ok := place(n.(hir.Expr))
			if ok {
				read = append(read, p)
			}
			return !ok
		case *hir.Closure:
			if skipOwn && n.Heap {
				return false
			}
			// What a literal inside copies of a copy is read where it does.
			inner := map[*hir.Local]hir.Expr{}
			for i, x := range n.Captured {
				if cp, ok := x.(*hir.Copy); ok {
					if p, ok := place(cp.Place); ok {
						inner[n.Fn.Captures[i]] = p
						continue
					}
				}
				walk(x, visit)
			}
			read = append(read, readPlaces(n.Fn, inner, false)...)
			return false
		}
		return true
	}
	walk(fn.Body, visit)
	return read
}

// newRound lets go of what is held of the variable in of.
func (c *fn) newRound(of mir.LocalID) {
	for _, h := range c.held {
		if h.of == of {
			c.b.Stmts = append(append(c.b.Stmts, &mir.Keep{Local: h.by}), c.letGo(h.by)...)
		}
	}
}

func (c *fn) letGo(by mir.LocalID) []mir.Stmt {
	t := c.f.Locals[by].Type
	return []mir.Stmt{&mir.Forget{Local: by}, &mir.Assign{Dst: mir.L(by), X: &mir.Use{X: constant(t, nil)}}}
}

// keepHeld keeps what is held up to where its variable ends, on every way
// there: a change in between is then one to something borrowed.
func (c *fn) keepHeld() {
	if len(c.held) == 0 {
		return
	}
	of := map[mir.LocalID][]mir.LocalID{}
	for _, h := range c.held {
		of[h.of] = append(of[h.of], h.by)
	}
	dies := map[mir.LocalID]bool{}
	for _, b := range c.f.Blocks {
		stmts := make([]mir.Stmt, 0, len(b.Stmts))
		for _, s := range b.Stmts {
			if d, ok := s.(*mir.StorageDead); ok {
				for _, by := range of[d.Local] {
					stmts = append(stmts, &mir.Keep{Local: by})
					stmts = append(stmts, c.letGo(by)...)
					dies[d.Local] = true
				}
			}
			stmts = append(stmts, s)
		}
		b.Stmts = stmts
	}
	// A parameter lives until the function returns.
	for _, b := range c.f.Blocks {
		if _, ok := b.Term.(*mir.Return); !ok {
			continue
		}
		for _, h := range c.held {
			if !dies[h.of] {
				b.Stmts = append(b.Stmts, &mir.Keep{Local: h.by})
			}
		}
	}
}
