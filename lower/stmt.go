package lower

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

func (c *fn) stmts(ss []hir.Stmt) {
	for _, s := range ss {
		c.stmt(s)
	}
}

// block lowers b in a frame of its own.
func (c *fn) block(b *hir.Block) {
	if b == nil {
		return
	}
	c.push(false)
	c.stmts(b.Stmts)
	c.pop()
}

func (c *fn) stmt(s hir.Stmt) {
	switch s := s.(type) {
	case *hir.Let:
		c.pos = s.Pos
		id := c.variable(s.Local)
		fr := c.varFrame()
		n := len(fr.items)
		if s.Init != nil {
			c.initial(s.Init, mir.L(id), s.Extend)
		}
		c.declareVar(s.Local, id)
		if s.ForDefer {
			for _, it := range fr.items[n:] {
				c.forDefer = append(c.forDefer, it.id)
			}
		}
	case *hir.LetTuple:
		c.pos = s.Pos
		c.letTuple(s)
	case *hir.Assign:
		c.pos = s.Pos
		c.push(true)
		c.assignStmt(s)
		c.pop()
	case *hir.ExprStmt:
		c.pos = s.Pos
		c.push(true)
		c.effect(s.X)
		c.pop()
	case *hir.IfStmt:
		yes, no, join := c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock()
		c.sourcePos(s.Cond)
		c.branch(s.Cond, yes, no, 0)
		c.conds++
		c.b = yes
		c.block(s.Then)
		c.goTo(join)
		c.b = no
		c.block(s.Else)
		c.start(join)
		c.conds--
	case *hir.Loop:
		c.loop(s)
	case *hir.Break:
		c.jump(s.Label, false)
	case *hir.Continue:
		c.jump(s.Label, true)
	case *hir.Return:
		c.pos = s.Pos
		c.returnStmt(s)
	case *hir.BlockStmt:
		join := c.f.NewBlock()
		fr := c.push(false)
		fr.label, fr.brk, fr.cont = s.Label, join, join
		if s.Label != nil {
			c.conds++ // a break may skip the rest
		}
		c.block(s.Block)
		if s.Label != nil {
			c.conds--
		}
		c.pop()
		c.start(join)
	case *hir.Scope:
		c.pos = s.Pos
		c.push(false).scope = c.newScope()
		c.block(s.Body)
		c.pop()
	case *hir.Defer:
		c.pos = s.Pos
		c.deferStmt(s)
	case *hir.Hold:
		c.pos = s.Pos
		c.hold(s)
	case *hir.Repoint:
		c.points = append(c.points, point{s.Local, c.b, len(c.b.Stmts), s.Pos})
	default:
		panic("lower: unknown statement")
	}
}

// initial evaluates the value of a new variable. With extend, its temporaries
// live as long as the variable.
func (c *fn) initial(e hir.Expr, dst mir.Place, extend bool) {
	if !extend {
		c.push(true)
		defer c.pop()
	}
	c.into(e, dst)
}

func (c *fn) declareVar(v *hir.Local, id mir.LocalID) {
	c.locals[v] = mir.L(id)
	fr := c.varFrame()
	fr.items = append(fr.items, item{id: id, drop: true, dead: true})
}

func (c *fn) letTuple(s *hir.LetTuple) {
	t := s.Init.Type()
	tuple := c.temp(t)
	c.initial(s.Init, mir.L(tuple), s.Extend)
	moved := false
	for i, v := range s.Locals {
		part := c.part(mir.L(tuple), t, 0, i)
		et := c.f.PlaceType(part)
		if v == nil {
			c.drop(part)
			continue
		}
		id := c.variable(v)
		if !isVoid(et) {
			op := read(part, et)
			moved = moved || op.Kind == mir.OpMove
			c.assign(mir.L(id), &mir.Use{X: op})
		}
		c.declareVar(v, id)
	}
	if moved {
		c.emit(&mir.Forget{Local: tuple})
	}
}

func (c *fn) jump(label *hir.Label, cont bool) {
	for i := len(c.frames) - 1; i >= 0; i-- {
		fr := c.frames[i]
		if label == nil && !fr.loop || label != nil && fr.label != label {
			continue
		}
		to := fr.brk
		if cont {
			to = fr.cont
		}
		c.unwind(i+1, false)
		c.goTo(to)
		return
	}
	panic("lower: break or continue without a target")
}

func (c *fn) loop(s *hir.Loop) {
	header, body, post, exit := c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock(), c.f.NewBlock()
	header.Loop = true
	c.loops++
	c.conds++
	c.start(header)
	if s.Cond != nil {
		c.sourcePos(s.Cond)
		c.branch(s.Cond, body, exit, 0)
	} else {
		c.goTo(body)
	}
	fr := c.push(false)
	fr.label, fr.loop, fr.brk, fr.cont = s.Label, true, exit, post
	c.b = body
	c.block(s.Body)
	c.goTo(post)
	c.b = post
	for _, v := range s.Vars {
		if p, ok := c.locals[v]; ok {
			c.newRound(p.Local)
		}
	}
	c.block(s.Post)
	c.goTo(header)
	c.pop()
	c.loops--
	c.conds--
	c.b = exit
}

func (c *fn) returnStmt(s *hir.Return) {
	if s.Value == nil {
		c.ret(s.Cancel)
		return
	}
	if isVoid(s.Value.Type()) {
		c.push(true)
		c.effect(s.Value)
		c.pop()
		c.ret(s.Cancel)
		return
	}
	c.push(true)
	// A plain variable can be read after the tasks are joined, which lets a
	// function return what its tasks filled in.
	early := len(c.defers) == 0 && simple(s.Value)
	if early {
		for i := len(c.frames) - 1; i >= 0; i-- {
			if sc := c.frames[i].scope; sc >= 0 {
				c.join(sc, s.Cancel)
			}
		}
	}
	c.into(s.Value, mir.L(0))
	c.runDefers()
	if early {
		for i := len(c.frames) - 1; i >= 0; i-- {
			c.cleanup(c.frames[i])
		}
	} else {
		c.unwind(0, s.Cancel)
	}
	c.term(&mir.Return{})
	c.discard()
}

// simple reports an expression that only reads a variable or a constant.
func simple(e hir.Expr) bool {
	switch e := e.(type) {
	case *hir.Const:
		return true
	case *hir.Move:
		return true
	case *hir.Copy:
		_, ok := e.Place.(*hir.Var)
		return ok
	}
	return false
}

// pure reports that evaluating e cannot change any storage, so reads made
// before it may be delayed until after it.
func pure(e hir.Expr) bool {
	switch e := e.(type) {
	case nil:
		return true
	case *hir.Const, *hir.Var, *hir.Move, *hir.FuncRef:
		return true
	case *hir.Field:
		return pure(e.X)
	case *hir.Deref:
		return pure(e.X)
	case *hir.Index:
		return pure(e.X) && pure(e.I)
	case *hir.Temp:
		return pure(e.X)
	case *hir.Copy:
		return pure(e.Place)
	case *hir.Borrow:
		return pure(e.Place)
	case *hir.Window:
		return pure(e.Place) && pure(e.Lo) && pure(e.Hi)
	case *hir.Unary:
		return pure(e.X)
	case *hir.Conv:
		return pure(e.X)
	case *hir.Binary:
		return pure(e.X) && pure(e.Y)
	case *hir.Logic:
		return pure(e.X) && pure(e.Y)
	case *hir.StructLit:
		return pureAll(e.Fields)
	case *hir.EnumLit:
		return pureAll(e.Args)
	case *hir.ArrayLit:
		return pureAll(e.Elems)
	}
	return false
}

func pureAll(es []hir.Expr) bool {
	for _, e := range es {
		if !pure(e) {
			return false
		}
	}
	return true
}

func isPlace(e hir.Expr) bool {
	switch e.(type) {
	case *hir.Var, *hir.Field, *hir.Index, *hir.Deref, *hir.Temp:
		return true
	}
	return false
}

// scalar reports a type that fits a register.
func scalar(t *types.Type) bool {
	return t.IsNumber() || t.Kind == types.Bool || t.Kind == types.RawPtr
}

// assignStmt: evaluate the value, then the place, drop the old value, store.
func (c *fn) assignStmt(s *hir.Assign) {
	t := s.Place.Type()
	if isVoid(t) {
		c.effect(s.Value)
		return
	}
	if scalar(t) && pure(s.Place) && pure(s.Value) {
		switch s.Value.(type) {
		case *hir.Const, *hir.Copy, *hir.Unary, *hir.Binary, *hir.Conv:
			c.into(s.Value, c.place(s.Place))
			return
		}
	}
	dst := s.Place
	if !pure(s.Place) && !pure(s.Value) {
		// Go evaluates the indices on the left before the value on the right.
		dst = c.hoistIndex(dst)
	}
	op := c.operand(s.Value)
	if t.NeedsDrop() || !pure(dst) {
		op = c.stable(op)
	}
	p := c.place(dst)
	c.drop(p)
	c.assign(p, &mir.Use{X: op})
	c.consume(op)
}

// hoistIndex evaluates the impure indices of a place into locals of their own.
func (c *fn) hoistIndex(e hir.Expr) hir.Expr {
	switch e := e.(type) {
	case *hir.Field:
		x := *e
		x.X = c.hoistIndex(e.X)
		return &x
	case *hir.Deref:
		x := *e
		x.X = c.hoistIndex(e.X)
		return &x
	case *hir.Index:
		x := *e
		x.X = c.hoistIndex(e.X)
		if !pure(e.I) {
			l := &hir.Local{Type: e.I.Type(), Pos: c.pos}
			id := c.variable(l)
			c.into(e.I, mir.L(id))
			c.declareVar(l, id)
			t := hir.T{Ty: l.Type, Pos: l.Pos}
			x.I = &hir.Copy{T: t, Place: &hir.Var{T: t, Local: l}}
		}
		return &x
	}
	return e
}

// sourcePos moves to the position of e, for the statements that have none.
func (c *fn) sourcePos(e hir.Expr) {
	if p, ok := e.(interface{ Position() ast.Pos }); ok && p.Position().Line > 0 {
		c.pos = p.Position()
	}
}
