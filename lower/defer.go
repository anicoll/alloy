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
	bad := map[ast.Pos]bool{}
	for _, d := range c.through {
		if t := d.local.Type; t.Kind != types.Ref && t.Kind != types.Box {
			continue
		}
		if d.local.ClosurePoints && !bad[d.pos] {
			bad[d.pos] = true
			c.d.Errorf(d.pos, "a deferred call can't go through %s: a func literal or local function points it elsewhere", d.local.Name)
		}
		// from is how much of a block has been looked at, from its start.
		from := map[*mir.Block]int{}
		work := []point{d}
		for len(work) > 0 {
			w := work[len(work)-1]
			work = work[:len(work)-1]
			if n, ok := from[w.b]; ok && n <= w.i {
				continue
			}
			from[w.b] = w.i
			for _, p := range c.points {
				if p.local == d.local && p.b == w.b && p.i >= w.i && !bad[p.pos] {
					bad[p.pos] = true
					c.d.Errorf(p.pos, "can't point %s elsewhere: a deferred call above uses what it points to", p.local.Name)
				}
			}
			for _, s := range mir.Succs(w.b.Term) {
				work = append(work, point{b: s})
			}
		}
	}
}
