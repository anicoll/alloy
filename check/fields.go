package check

import (
	"math"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Compile-time fields loops (SPEC 4.3): `for f := range fields(v)`.
//
// The checker unrolls one round per visible field at instantiation time, checking the body once per round. The rounds run
// straight-line, each in its own labelled block inside the loop's outer
// labelled block (unrollLoop), so break, continue and return inside a
// round body behave exactly as in an ordinary loop, labelled or not,
// with no counter or dispatch between rounds.
//
// The loop variable is not a real local. It is a synthetic variable whose
// selectors are intercepted in expr.go: f.name and f.tag are the round's
// string constants, and f.value is the receiver's field place. Reads, moves
// and assignments therefore follow the ordinary field-access rules.

// fieldsVar is what a fields loop variable stands for in one round.
type fieldsVar struct {
	name, tag string
	vt        *types.Type // the type of f.value
	makeValue func() *opd
	whole     *variable // fields: the receiver variable, for move(f.value)
}

// loopVarType is the synthetic struct type of a loop variable holding a
// value of type vt, for messages.
func (c *checker) loopVarType(vt *types.Type) *types.Type {
	if c.fieldsTypes == nil {
		c.fieldsTypes = map[*types.Type]*types.Type{}
	}
	if t := c.fieldsTypes[vt]; t != nil {
		return t
	}
	t, fresh := c.U.NamedType(types.Struct, "$fields["+vt.String()+"]")
	if fresh {
		t.Named.Fields = []types.Field{
			{Name: "name", Type: c.tString},
			{Name: "tag", Type: c.tString},
			{Name: "value", Type: vt},
		}
	}
	c.fieldsTypes[vt] = t
	return t
}

// declareFieldsVar declares the loop variable in the current scope.
func (f *fn) declareFieldsVar(name string, pos ast.Pos, fv *fieldsVar) {
	if name == "" || name == "_" {
		return
	}
	v := f.declare(name, f.c.loopVarType(fv.vt), pos)
	v.fields = fv
}

// fieldsValue reports whether e is f.value for the variable f of a fields
// loop.
func (f *fn) fieldsValue(e ast.Expr) bool {
	sel, ok := e.(*ast.Selector)
	if !ok || sel.Name != "value" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	v := f.localVar(id.Name)
	return v != nil && v.fields != nil
}

// fieldsLoopVar finds the loop variable of a fields loop by name, and
// reports whether it belongs to an enclosing function.
func (f *fn) fieldsLoopVar(name string) (v *variable, outer bool) {
	for g := f; g != nil; g = g.parent {
		if v := g.localVar(name); v != nil {
			if v.fields == nil {
				break
			}
			return v, g != f
		}
	}
	return nil, false
}

// localVar finds a variable in this function's own scopes, without capturing.
func (f *fn) localVar(name string) *variable {
	for s := f.scope; s != nil; s = s.up {
		if v, ok := s.vars[name]; ok {
			return v
		}
	}
	return nil
}

// fieldsCall reports whether e is a fields(v) call that the checker, not a
// user function of that name, should handle.
func (f *fn) fieldsCall(e ast.Expr) (*ast.Call, bool) {
	call, ok := e.(*ast.Call)
	if !ok || call.Spread {
		return nil, false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "fields" || f.hasVar(id.Name) || f.c.isTypeName(&f.tscope, id.Name) {
		return nil, false
	}
	if fo, _ := f.funcRef(call.Fun); fo != nil {
		return nil, false
	}
	return call, true
}

// biFieldsHead is fields(v) outside a range head.
func biFieldsHead(f *fn, b *bcall) *opd {
	return f.bad(b.pos, "%s may only be used in a range head: for f := range %s(v) { .. }", b.name, b.name)
}

// biVariantsRemoved tells code written for the variants loop what to write:
// a match, which says what each variant holds.
func biVariantsRemoved(f *fn, b *bcall) *opd {
	f.quietly(func() {
		for i := range b.args {
			f.argOpd(&b.args[i], nil)
		}
	})
	return f.bad(b.pos, "there is no variants(..): match on the value, with an arm for each variant").help(f, "match v { A(x) => .., B => .. }")
}

// fieldTag is the full tag of field i of t as written, "" if it has none.
func fieldTag(t *types.Type, i int) string {
	if o := origin(t); o != nil {
		if d, ok := o.d.Type.(*ast.StructType); ok && i < len(d.Fields) {
			return d.Fields[i].Tag
		}
	}
	return ""
}

// fieldsLoop checks a fields(v) range loop.
func (f *fn) fieldsLoop(s *ast.RangeStmt, call *ast.Call) {
	c := f.c
	pos := call.Pos
	varName := s.Key
	quiet := func() {
		f.quietly(func() { f.fieldsBodyOnce(s, varName, pos, c.bad) })
	}
	if s.Value != "" || s.KeyPat != nil || s.ValuePat != nil {
		f.errf(pos, "a fields loop gives one variable")
		quiet()
		return
	}
	if len(call.Args) != 1 {
		f.errf(pos, "fields takes %s, got %d", plural(1, "argument"), len(call.Args))
		quiet()
		return
	}
	recv := f.expr(call.Args[0], nil)
	if recv.isBad(c) {
		quiet()
		return
	}
	if !recv.place && recv.cv == nil {
		recv = f.hidden("v", recv)
	}
	place := recv
	for place.t != nil && (place.t.Kind == types.Ref || place.t.Kind == types.Box) {
		place = f.deref(place)
	}
	base := place.t
	if base == nil {
		f.errf(pos, "fields needs a struct value, not %s", c.ts(f.typeOf(place)))
		quiet()
		return
	}
	if base.Kind != types.Struct || c.isIface(base) {
		f.errf(pos, "fields needs a struct value, not %s", c.ts(base))
		quiet()
		return
	}
	var whole *variable
	if id, ok := call.Args[0].(*ast.Ident); ok {
		if v := f.lookupVar(id.Name, id.Pos); v != nil && v.fields == nil {
			whole = v
		}
	}

	var visible []int
	for i, fd := range base.Named.Fields {
		if f.shown(base, fd) {
			visible = append(visible, i)
		}
	}

	place = f.operandOnce(place, pos)
	round := func(k int) *hir.Block {
		idx := visible[k]
		fd := base.Named.Fields[idx]
		fv := &fieldsVar{name: fd.Name, tag: fieldTag(base, idx), vt: fd.Type, whole: whole,
			makeValue: func() *opd { return f.field(place, idx) }}
		// What the round instantiates is for this field.
		outer := c.from
		from := instFrom{pos: pos}
		if outer != nil {
			from = *outer
		}
		if from.field == "" {
			from.field = c.ts(base)
		}
		from.field += "." + fd.Name
		c.from = &from
		defer func() { c.from = outer }()
		return f.block(func() {
			f.declareFieldsVar(varName, pos, fv)
			f.stmt(s.Body)
		})
	}
	burn := func() { f.fieldsBodyOnce(s, varName, pos, c.bad) }
	f.unrollLoop(s, pos, len(visible), round, burn)
}

// operandOnce is the operand of a fields loop, evaluated once
// before the first round. A variable, its fields and what a box or a borrow
// among them holds are named again in each round, which evaluates nothing.
// Anything else (an element, what a call or a shared value gives) is borrowed
// here, mutably if a round changes it.
func (f *fn) operandOnce(place *opd, pos ast.Pos) *opd {
	if stablePlace(place.x) {
		return place
	}
	c := f.c
	b := f.operandBind(pos)
	mut := f.info.mutBind[b] && place.ro == ""
	name := place.name
	if name == "" {
		name = "the operand of the loop"
	}
	t := c.U.Ref(place.t)
	if mut {
		t = c.U.RefMut(place.t)
		if place.up != nil {
			place.up() // on every pass, as in bindPattern
		}
	}
	l := &hir.Local{Name: name, Type: t, Pos: place.pos}
	f.emit(&hir.Let{Local: l, Init: f.borrow(place, mut), Pos: place.pos, Extend: true})
	// The variable stands for the place, as a mut parameter stands for the
	// caller's.
	v := &variable{name: name, pos: place.pos, t: place.t, fn: f, local: l, byRef: true, param: -1, used: true, ro: place.ro}
	// Once it is borrowed mutably there is no more to ask for: asking on
	// every pass would never let the passes end.
	if place.ro == "" && !mut {
		up := place.up
		v.up = func() {
			f.info.mutBind[b] = true
			f.info.again = true
			if up != nil {
				up()
			}
		}
	}
	return f.varOpd(v, place.pos)
}

// stablePlace reports whether reading x again evaluates nothing: it can't
// panic or call anything. A round that puts a new box or borrow on the way is
// seen by the rounds after it, as one that assigns the variable is.
func stablePlace(x hir.Expr) bool {
	switch x := x.(type) {
	case *hir.Var:
		return true
	case *hir.Field:
		return stablePlace(x.X)
	case *hir.Deref:
		return stablePlace(x.X)
	}
	return false
}

// operandBind is the key under which the passes of the checker remember that
// the operand of the loop at pos is changed.
func (f *fn) operandBind(pos ast.Pos) *ast.BindPat {
	if f.c.loopBinds == nil {
		f.c.loopBinds = map[ast.Pos]*ast.BindPat{}
	}
	if b := f.c.loopBinds[pos]; b != nil {
		return b
	}
	b := &ast.BindPat{Pos: pos}
	f.c.loopBinds[pos] = b
	return b
}

// fieldsBodyOnce checks the body once with a placeholder loop variable: for
// a rejected head, and for a receiver with no rounds.
func (f *fn) fieldsBodyOnce(s *ast.RangeStmt, varName string, pos ast.Pos, vt *types.Type) {
	c := f.c
	f.block(func() {
		f.jump(s.Label, true, func() {
			fv := &fieldsVar{vt: vt, makeValue: func() *opd { return c.badOpd(pos) }}
			f.declareFieldsVar(varName, pos, fv)
			f.stmts(s.Body.Stmts)
		})
	})
}

// unrollLoop emits the rounds straight-line, each in a labelled block
// inside one outer labelled block. Rounds are checked inside the jump
// scope, with a per-round jump whose break target is the outer label and
// whose continue target (jump.cont) is its own round block's label, so:
// break and labelled break/continue leave the whole sequence, an
// unlabelled continue leaves only its round, and return exits the
// function — exactly as the counted loop's Post and switch did, with no
// counter or dispatch. Lowering gives a labelled block's frame both its
// break and continue target at the block's join, which is what makes
// both exits work.
func (f *fn) unrollLoop(s *ast.RangeStmt, pos ast.Pos, n int, round func(k int) *hir.Block, burn func()) {
	if n > 0 {
		f.makeRoom(f.rooms(s.Body, s.X), f.intOpd(int64(n), pos), math.MaxInt64)
	}
	f.jump(s.Label, true, func() {
		outer := f.jumps[len(f.jumps)-1]
		seq := &hir.Block{}
		if n == 0 {
			burn()
		}
		for k := 0; k < n; k++ {
			rl := &hir.Label{Name: "round"}
			f.jumps = append(f.jumps, &jump{loop: true, hl: outer.hl, cont: rl})
			rb := round(k)
			f.jumps = f.jumps[:len(f.jumps)-1]
			seq.Stmts = append(seq.Stmts, &hir.BlockStmt{Block: rb, Label: rl})
		}
		f.emit(&hir.BlockStmt{Block: seq, Label: outer.hl})
	})
}
