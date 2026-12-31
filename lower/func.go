package lower

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// fn is the state of lowering one function.
type fn struct {
	*lowerer
	f      *mir.Func
	b      *mir.Block
	locals map[*hir.Local]mir.Place
	frames []*frame
	init   []mir.Stmt // run first in the entry block
	voidID mir.LocalID
	defers []*deferred
	loops  int
	conds  int // depth of conditionally executed code
	// forDefer are the variables that the next defer takes over, see hir.Let.
	forDefer []mir.LocalID
	// Where defers that go through references stand, and where references are
	// pointed elsewhere, see checkPoints.
	through, points []point
	held            []held
	pos             ast.Pos
	early           map[*hir.Index]mir.Operand // indexes evaluated before their place
	cold            map[*mir.Block]bool        // rarely entered
}

// frame is a lexical scope: what to do when control leaves it.
type frame struct {
	items []item
	temps bool        // temporaries of one statement or branch
	label *hir.Label  // of a loop or labelled block
	loop  bool        // target of unlabelled break and continue
	brk   *mir.Block  // break target
	cont  *mir.Block  // continue target
	scope mir.LocalID // task scope, or -1
}

type item struct {
	id         mir.LocalID
	drop, dead bool
	run        func() // instead of the above
}

func (l *lowerer) body(hf *hir.Func) {
	f := l.funcs[hf]
	c := &fn{lowerer: l, f: f, locals: map[*hir.Local]mir.Place{}, voidID: -1,
		cold: map[*mir.Block]bool{}, pos: hf.Pos}
	c.b = f.NewBlock()
	top := c.push(false)
	for i, p := range hf.Params {
		id := mir.LocalID(i + 1)
		c.locals[p] = mir.L(id)
		if p.Type.Kind != types.Ref {
			top.items = append(top.items, item{id: id, drop: true, dead: true})
		}
	}
	if len(hf.Captures) > 0 {
		c.captures(hf, top)
	}
	if hf.HasGo {
		top.scope = c.newScope()
	}
	if hf.Body != nil {
		c.stmts(hf.Body.Stmts)
	}
	c.checkPoints()
	if hf.Result.Kind == types.Void {
		c.ret(false)
	} else {
		c.term(&mir.Unreachable{})
	}
	c.keepHeld()
	c.finish()
}

// captures maps the captured variables to fields of the environment.
func (c *fn) captures(hf *hir.Func, top *frame) {
	env := c.envType(hf)
	pt := c.u.RawPtr(env)
	envp := c.temp(pt)
	c.assign(mir.L(envp), &mir.Cast{X: use(mir.LocalID(c.f.NParams), c.bytePtr()), To: pt})
	base := mir.L(envp).With(mir.Proj{Kind: mir.ProjDeref, Type: env})
	for i, v := range hf.Captures {
		c.locals[v] = base.With(mir.Proj{Kind: mir.ProjField, N: i, Type: v.Type})
	}
	if hf.Guarded {
		busy := func() mir.Operand {
			word := c.basic(types.Uint64)
			r := c.temp(c.u.RefMut(word))
			c.assign(mir.L(r), &mir.Ref{Place: base.With(mir.Proj{Kind: mir.ProjField, N: len(hf.Captures), Type: word}), Mut: true})
			return c.intrinsicTemp(hir.PtrOfPlace, c.u.RawPtr(word), nil, use(r, c.u.RefMut(word)))
		}
		c.rtCall("rt_closure_enter", []mir.Operand{busy()}, c.void())
		// First in the frame, so released after everything else.
		top.items = append([]item{{run: func() { c.rtCall("rt_closure_leave", []mir.Operand{busy()}, c.void()) }}}, top.items...)
	}
}

// envType is the environment of a closure: its captures, then the busy word.
func (l *lowerer) envType(hf *hir.Func) *types.Type {
	ts := make([]*types.Type, 0, len(hf.Captures)+1)
	for _, v := range hf.Captures {
		ts = append(ts, v.Type)
	}
	if hf.Guarded {
		ts = append(ts, l.basic(types.Uint64))
	}
	return l.u.Tuple(ts...)
}

// ---- emitting ----

func (c *fn) emit(s mir.Stmt) { c.b.Stmts = append(c.b.Stmts, s) }

func (c *fn) assign(dst mir.Place, x mir.Rvalue) {
	c.emit(&mir.Assign{Dst: dst, X: x, Pos: c.pos})
}

// term ends the current block. What follows is unreachable until a new block
// is chosen; finish deletes it.
func (c *fn) term(t mir.Term) {
	c.b.Term = t
	c.b = c.f.NewBlock()
}

func (c *fn) goTo(to *mir.Block) { c.term(&mir.Goto{To: to}) }

// start ends the current block with a jump to b and continues there.
func (c *fn) start(b *mir.Block) {
	c.goTo(b)
	c.b = b
}

func (c *fn) temp(t *types.Type) mir.LocalID { return c.f.NewLocal("", t, c.pos) }

// variable makes the local of a source variable. It is always named, which is
// what tells it from a temporary.
func (c *fn) variable(v *hir.Local) mir.LocalID {
	name := v.Name
	if name == "" {
		name = "$"
	}
	return c.f.NewLocal(name, v.Type, v.Pos)
}

func (c *fn) voidPlace() mir.Place {
	if c.f.Locals[0].Type.Kind == types.Void {
		return mir.L(0)
	}
	if c.voidID < 0 {
		c.voidID = c.temp(c.void())
	}
	return mir.L(c.voidID)
}

// ---- scopes and drops ----

func (c *fn) push(temps bool) *frame {
	fr := &frame{temps: temps, scope: -1}
	c.frames = append(c.frames, fr)
	return fr
}

// pop leaves the innermost frame by falling through.
func (c *fn) pop() {
	fr := c.frames[len(c.frames)-1]
	if fr.scope >= 0 {
		c.join(fr.scope, false)
	}
	c.cleanup(fr)
	c.frames = c.frames[:len(c.frames)-1]
}

// discard removes the innermost frame without running it: the caller takes over
// its items.
func (c *fn) discard() []item {
	fr := c.frames[len(c.frames)-1]
	c.frames = c.frames[:len(c.frames)-1]
	return fr.items
}

func (c *fn) cleanup(fr *frame) {
	for i := len(fr.items) - 1; i >= 0; i-- {
		c.release(fr.items[i])
	}
}

func (c *fn) release(it item) {
	if it.run != nil {
		it.run()
		return
	}
	if it.drop {
		c.drop(mir.L(it.id))
	}
	if it.dead {
		c.emit(&mir.StorageDead{Local: it.id, Pos: c.pos})
	}
}

// drop emits a Drop if the type of p has anything to do.
func (c *fn) drop(p mir.Place) {
	if c.f.PlaceType(p).NeedsDrop() {
		c.emit(&mir.Drop{Place: p, Pos: c.pos})
	}
}

// unwind runs, without removing them, the frames from depth up, for a jump out
// of them: task scopes are joined before anything is dropped.
func (c *fn) unwind(depth int, cancel bool) {
	for i := len(c.frames) - 1; i >= depth; i-- {
		if s := c.frames[i].scope; s >= 0 {
			c.join(s, cancel)
		}
	}
	for i := len(c.frames) - 1; i >= depth; i-- {
		c.cleanup(c.frames[i])
	}
}

// ret runs the defers, leaves every scope and returns.
func (c *fn) ret(cancel bool) {
	c.runDefers()
	c.unwind(0, cancel)
	c.term(&mir.Return{})
}

// own makes the innermost frame drop the temporary.
func (c *fn) own(id mir.LocalID) {
	fr := c.frames[len(c.frames)-1]
	fr.items = append(fr.items, item{id: id, drop: true, dead: true})
}

// varFrame is the innermost frame that holds variables.
func (c *fn) varFrame() *frame {
	i := len(c.frames) - 1
	for i > 0 && c.frames[i].temps {
		i--
	}
	return c.frames[i]
}

// consume forgets the pending drop of a temporary that op has just moved.
func (c *fn) consume(ops ...mir.Operand) {
next:
	for _, op := range ops {
		if op.Kind != mir.OpMove || len(op.Place.Proj) > 0 {
			continue
		}
		for i := len(c.frames) - 1; i >= 0; i-- {
			fr := c.frames[i]
			if !fr.temps {
				continue
			}
			for j, it := range fr.items {
				if it.run == nil && it.id == op.Place.Local {
					fr.items = append(fr.items[:j:j], fr.items[j+1:]...)
					continue next
				}
			}
		}
	}
}

// ---- finishing ----

// finish adds the entry statements, removes unreachable blocks, shortcuts empty
// ones and marks branches into panics as cold.
func (c *fn) finish() {
	f := c.f
	f.Blocks[0].Stmts = append(c.init, f.Blocks[0].Stmts...)
	f.Blocks[len(f.Blocks)-1].Term = orUnreachable(f.Blocks[len(f.Blocks)-1].Term)
	resolve := func(b *mir.Block) *mir.Block {
		for n := 0; n < len(f.Blocks); n++ {
			g, ok := b.Term.(*mir.Goto)
			if !ok || len(b.Stmts) > 0 || b.Loop {
				break
			}
			b = g.To
		}
		return b
	}
	live := map[*mir.Block]bool{}
	var mark func(b *mir.Block)
	mark = func(b *mir.Block) {
		if live[b] {
			return
		}
		live[b] = true
		b.Term = orUnreachable(b.Term)
		switch t := b.Term.(type) {
		case *mir.Goto:
			t.To = resolve(t.To)
		case *mir.If:
			t.Then, t.Else = resolve(t.Then), resolve(t.Else)
		case *mir.Switch:
			for i := range t.To {
				t.To[i] = resolve(t.To[i])
			}
			if t.Default != nil {
				t.Default = resolve(t.Default)
			}
		}
		for _, s := range mir.Succs(b.Term) {
			mark(s)
		}
	}
	mark(f.Blocks[0])
	kept := f.Blocks[:0]
	for _, b := range f.Blocks {
		if live[b] {
			b.ID = len(kept)
			kept = append(kept, b)
		}
	}
	f.Blocks = kept
	cold := func(b *mir.Block) bool {
		for n := 0; n < 4; n++ {
			if c.cold[b] {
				return true
			}
			switch t := b.Term.(type) {
			case *mir.Panic:
				return true
			case *mir.Goto:
				b = t.To
			case *mir.Unreachable:
				if len(b.Stmts) > 0 {
					if call, ok := b.Stmts[len(b.Stmts)-1].(*mir.Call); ok {
						g := c.out.BySym[call.Sym]
						return g != nil && g.Cold
					}
				}
				return false
			default:
				return false
			}
		}
		return false
	}
	for _, b := range f.Blocks {
		if t, ok := b.Term.(*mir.If); ok && t.Likely == 0 {
			switch a, e := cold(t.Then), cold(t.Else); {
			case a && !e:
				t.Likely = 2
			case e && !a:
				t.Likely = 1
			}
		}
	}
}

func orUnreachable(t mir.Term) mir.Term {
	if t == nil {
		return &mir.Unreachable{}
	}
	return t
}

// unsupported reports a construct and makes the program panic there.
func (c *fn) unsupported(pos ast.Pos, what string) {
	c.d.Errorf(pos, "not supported yet: %s", what)
	c.term(&mir.Panic{Msg: constant(c.u.Ref(c.basic(types.String)), "not supported: "+what), Pos: pos})
}
