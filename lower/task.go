package lower

import (
	"fmt"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// ---- task scopes ----

func (c *fn) scopeType() *types.Type { return c.u.Array(8, c.basic(types.Uint64)) }

// newScope declares and initialises a task scope here.
func (c *fn) newScope() mir.LocalID {
	id := c.f.NewLocal("scope", c.scopeType(), c.pos)
	c.assign(mir.L(id), &mir.Use{X: constant(c.scopeType(), nil)})
	c.rtCall("rt_scope_init", []mir.Operand{c.scopePtr(id)}, c.void())
	return id
}

func (c *fn) scopePtr(id mir.LocalID) mir.Operand {
	rt := c.u.RefMut(c.scopeType())
	r := c.temp(rt)
	c.assign(mir.L(r), &mir.Ref{Place: mir.L(id), Mut: true})
	return c.intrinsicTemp(hir.PtrOfPlace, c.u.RawPtr(c.scopeType()), nil, use(r, rt))
}

// join waits for the tasks of a scope; the loans they hold end here.
func (c *fn) join(id mir.LocalID, cancel bool) {
	if cancel {
		c.rtCall("rt_scope_cancel", []mir.Operand{c.scopePtr(id)}, c.void())
	}
	c.rtCall("rt_scope_join", []mir.Operand{c.scopePtr(id)}, c.void())
	c.emit(&mir.Keep{Local: id})
}

// ---- go ----

// spawn starts e.Fn as a task: the arguments move into the task's environment
// and a generated trampoline takes them out again.
func (c *fn) spawn(e *hir.Go, dst mir.Place) {
	var scope mir.LocalID = -1
	for i := len(c.frames) - 1; i >= 0 && scope < 0; i-- {
		scope = c.frames[i].scope
	}
	if scope < 0 || e.Fn == nil {
		c.unsupported(e.Position(), "go outside a task scope or of a func value")
		return
	}
	target := c.declare(e.Fn)
	res := target.Locals[0].Type
	ops := c.operands(e.Args)
	var held []mir.Operand
	var ts []*types.Type
	for i, op := range ops {
		ops[i] = c.stable(op)
		ts = append(ts, op.Type)
		// The header of a mutable window looks like a plain list; own knows.
		if op.Kind != mir.OpConst && (op.Type.HoldsBorrow() || op.Type.Kind == types.List) {
			held = append(held, mir.Operand{Kind: mir.OpCopy, Place: ops[i].Place, Type: op.Type})
		}
	}
	if len(held) > 0 {
		c.emit(&mir.Hold{Holder: scope, Args: held, Pos: e.Position()})
	}
	env := c.u.Tuple(ts...)
	tramp := c.trampoline(target, env)

	bp := c.bytePtr()
	size := func(t *types.Type) mir.Operand {
		if isVoid(t) {
			return c.intConst(0)
		}
		return c.intrinsicTemp(hir.SizeOf, c.intT(), []*types.Type{t})
	}
	drop := constant(bp, nil)
	if !isVoid(res) && res.NeedsDrop() {
		drop = c.intrinsicTemp(hir.DropFn, bp, []*types.Type{res})
	}
	sp := c.scopePtr(scope)
	task := c.rtCall("rt_task_new", []mir.Operand{sp, constant(bp, mir.FnSym(tramp)), size(env), size(res), drop}, bp)
	if !isVoid(env) {
		et := c.temp(env)
		c.assign(mir.L(et), &mir.Aggregate{Type: env, Elems: ops})
		c.consume(ops...)
		envp := c.rtCall("rt_task_env", []mir.Operand{task}, bp)
		pt := c.u.RawPtr(env)
		p := c.temp(pt)
		c.assign(mir.L(p), &mir.Cast{X: envp, To: pt})
		c.intrinsic(c.voidPlace(), hir.PtrStore, c.void(), nil, use(p, pt), use(et, env))
	}
	c.rtCall("rt_task_start", []mir.Operand{task}, c.void())

	t := e.Type() // Task[R]
	if want := t.Named.Fields[0].Type; want != task.Type {
		x := c.temp(want)
		c.assign(mir.L(x), &mir.Cast{X: task, To: want})
		task = use(x, want)
	}
	c.assign(dst, &mir.Aggregate{Type: t, Elems: []mir.Operand{task}})
}

// trampoline returns the entry function of a task running target: it takes the
// arguments out of the environment, calls, and stores the result.
func (c *fn) trampoline(target *mir.Func, env *types.Type) string {
	sym := target.Sym + "$task"
	if c.made[sym] {
		return sym
	}
	c.made[sym] = true
	f := c.newFunc(sym, c.pos, c.void(), c.bytePtr(), c.bytePtr())
	f.Locals[1].Name, f.Locals[2].Name = "env", "result"
	c.add(f)
	t := &fn{lowerer: c.lowerer, f: f, voidID: -1, pos: c.pos}
	t.b = f.NewBlock()
	var ops []mir.Operand
	tuple, moved := mir.LocalID(-1), false
	if !isVoid(env) {
		pt := c.u.RawPtr(env)
		p := t.temp(pt)
		t.assign(mir.L(p), &mir.Cast{X: use(1, c.bytePtr()), To: pt})
		tuple = t.temp(env)
		t.intrinsic(mir.L(tuple), hir.PtrLoad, env, nil, use(p, pt))
		for i, et := range env.Elems {
			op := read(mir.L(tuple).With(mir.Proj{Kind: mir.ProjField, N: i, Type: et}), et)
			moved = moved || op.Kind == mir.OpMove
			ops = append(ops, op)
		}
	}
	res := target.Locals[0].Type
	dst := t.voidPlace()
	if !isVoid(res) {
		dst = mir.L(t.temp(res))
	}
	t.finishCall(&mir.Call{Sym: target.Sym, Args: ops, Dst: dst, Pos: c.pos}, res)
	if moved { // every part was moved out or needs no drop
		t.emit(&mir.Forget{Local: tuple})
	}
	if !isVoid(res) {
		pt := c.u.RawPtr(res)
		p := t.temp(pt)
		t.assign(mir.L(p), &mir.Cast{X: use(2, c.bytePtr()), To: pt})
		t.intrinsic(t.voidPlace(), hir.PtrStore, c.void(), nil, use(p, pt), use(dst.Local, res))
	}
	t.term(&mir.Return{})
	t.finish()
	return sym
}

// ---- closures ----

func (c *fn) closure(e *hir.Closure, dst mir.Place) {
	f := c.declare(e.Fn)
	ops := c.operands(e.Captured)
	v := &mir.FuncVal{Type: e.Type(), Sym: f.Sym, Env: constant(c.bytePtr(), nil)}
	if len(ops) == 0 {
		c.assign(dst, v)
		return
	}
	env := c.envType(e.Fn)
	if e.Fn.Guarded {
		ops = append(ops, constant(c.basic(types.Uint64), uint64(0)))
	}
	agg := &mir.Aggregate{Type: env, Elems: ops}
	if !e.Heap {
		// The environment lives in the frame, as long as the variables do. The
		// func value borrows it, which is how own sees what the closure holds.
		id := c.temp(env)
		c.assign(mir.L(id), agg)
		c.consume(ops...)
		fr := c.varFrame()
		fr.items = append(fr.items, item{id: id, drop: true, dead: true})
		rt := c.u.Ref(env)
		r := c.temp(rt)
		c.assign(mir.L(r), &mir.Ref{Place: mir.L(id)})
		v.Env = use(r, rt)
		c.assign(dst, v)
		return
	}
	var held []mir.Operand
	for _, op := range ops {
		if op.Kind == mir.OpCopy && op.Type.HoldsBorrow() {
			held = append(held, op)
		}
	}
	if len(held) > 0 && len(dst.Proj) == 0 {
		c.emit(&mir.Hold{Holder: dst.Local, Args: held, Pos: e.Position()})
	}
	id := c.temp(env)
	c.assign(mir.L(id), agg)
	c.consume(ops...)
	pt := c.u.RawPtr(env)
	p := c.alloc(env, c.intConst(1))
	c.intrinsic(c.voidPlace(), hir.PtrStore, c.void(), nil, use(p, pt), use(id, env))
	raw := c.temp(c.bytePtr())
	c.assign(mir.L(raw), &mir.Cast{X: use(p, pt), To: c.bytePtr()})
	v.Env, v.EnvDrop = use(raw, c.bytePtr()), c.envDrop(env, e.Fn.Guarded)
	c.assign(dst, v)
}

// envDrop returns the function that frees a heap environment of this type. One
// with a busy word is left alone if that is still set: a panic has ended a call,
// and what the captures hold is unknown.
func (c *fn) envDrop(env *types.Type, busy bool) string {
	sym := fmt.Sprintf("envdrop$%d", env.ID())
	if busy {
		sym += "$busy"
	}
	if c.made[sym] {
		return sym
	}
	c.made[sym] = true
	f := c.newFunc(sym, c.pos, c.void(), c.bytePtr())
	f.Locals[1].Name = "env"
	c.add(f)
	t := &fn{lowerer: c.lowerer, f: f, voidID: -1, pos: c.pos}
	t.b = f.NewBlock()
	pt := c.u.RawPtr(env)
	p := t.temp(pt)
	t.assign(mir.L(p), &mir.Cast{X: use(1, c.bytePtr()), To: pt})
	if busy {
		n := len(env.Elems) - 1
		word := env.Elems[n]
		r := t.temp(c.u.RefMut(word))
		t.assign(mir.L(r), &mir.Ref{Mut: true, Place: mir.L(p).With(mir.Proj{Kind: mir.ProjDeref, Type: env}).
			With(mir.Proj{Kind: mir.ProjField, N: n, Type: word})})
		w := t.intrinsicTemp(hir.PtrOfPlace, c.u.RawPtr(word), nil, use(r, c.u.RefMut(word)))
		idle := t.rtCall("rt_closure_idle", []mir.Operand{w}, c.basic(types.Bool))
		yes, no := f.NewBlock(), f.NewBlock()
		t.term(&mir.If{Cond: idle, Then: yes, Else: no})
		t.b = no
		t.term(&mir.Return{})
		t.b = yes
	}
	if env.NeedsDrop() {
		v := t.temp(env)
		t.intrinsic(mir.L(v), hir.PtrLoad, env, nil, use(p, pt))
		t.drop(mir.L(v))
	}
	t.intrinsic(t.voidPlace(), hir.MemFree, c.void(), []*types.Type{env}, use(p, pt), c.intConst(1))
	t.term(&mir.Return{})
	t.finish()
	return sym
}
