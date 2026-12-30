package check

import (
	"math"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Compile-time fields loops (SPEC 4.3): `for f := range fields(v)` and
// `for f := range variants(v)`.
//
// The checker unrolls one round per visible field or variant at
// instantiation time, checking the body once per round. The rounds run
// straight-line, each in its own labelled block inside the loop's outer
// labelled block (unrollLoop), so break, continue and return inside a
// round body behave exactly as in an ordinary loop, labelled or not,
// with no counter or dispatch between rounds.
//
// The loop variable is not a real local. It is a synthetic variable whose
// selectors are intercepted in expr.go: f.name and f.tag are the round's
// string constants, and f.value is the receiver's field place (fields) or
// the match-bound payload place (variants). Reads, moves and assignments
// therefore follow the ordinary field-access rules, as a range destructure
// binding a borrowed place does (bindPattern in check/match.go).

// fieldsVar is what a fields/variants loop variable stands for in one round.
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

// fieldsValue reports whether e is f.value for the variable f of a fields or
// variants loop.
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

// fieldsLoopVar finds the loop variable of a fields or variants loop by name, and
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

// fieldsCall reports whether e is a fields(v) or variants(v) call that the
// checker, not a user function of that name, should handle.
func (f *fn) fieldsCall(e ast.Expr) (string, *ast.Call, bool) {
	call, ok := e.(*ast.Call)
	if !ok || call.Spread {
		return "", nil, false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "fields" && id.Name != "variants" {
		return "", nil, false
	}
	if f.hasVar(id.Name) || f.c.isTypeName(&f.tscope, id.Name) {
		return "", nil, false
	}
	if fo, _ := f.funcRef(call.Fun); fo != nil {
		return "", nil, false
	}
	return id.Name, call, true
}

// biFieldsHead is fields(v) or variants(v) outside a range head.
func biFieldsHead(f *fn, b *bcall) *opd {
	return f.bad(b.pos, "%s may only be used in a range head: for f := range %s(v) { .. }", b.name, b.name)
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

// fieldsLoop checks a fields(v) or variants(v) range loop.
func (f *fn) fieldsLoop(s *ast.RangeStmt, kind string, call *ast.Call) {
	c := f.c
	pos := call.Pos
	varName := s.Key
	quiet := func() {
		f.quietly(func() { f.fieldsBodyOnce(s, varName, pos, c.bad) })
	}
	if s.Value != "" || s.KeyPat != nil || s.ValuePat != nil {
		f.errf(pos, "a %s loop gives one variable", kind)
		quiet()
		return
	}
	if len(call.Args) != 1 {
		f.errf(pos, "%s takes %s, got %d", kind, plural(1, "argument"), len(call.Args))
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
		f.errf(pos, "%s needs %s value, not %s", kind, an(map[string]string{"fields": "struct", "variants": "enum"}[kind]), c.ts(f.typeOf(place)))
		quiet()
		return
	}
	if kind == "fields" && (base.Kind != types.Struct || c.isIface(base)) ||
		kind == "variants" && base.Kind != types.Enum {
		want := map[string]string{"fields": "struct", "variants": "enum"}[kind]
		f.errf(pos, "%s needs %s value, not %s", kind, an(want), c.ts(base))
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
	n := len(visible)
	if kind == "variants" {
		n = len(base.Named.Variants)
	}
	// The arms of the one match of a variants loop.
	var arms []*hir.Arm
	round := func(k int) *hir.Block {
		if kind == "fields" {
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
		body, pat := f.variantsRound(s, pos, varName, base, k)
		arms = append(arms, &hir.Arm{Pat: pat})
		return body
	}
	burn := func() {
		var vt *types.Type
		if kind == "fields" {
			vt = c.bad
		} else {
			vt = c.U.Tuple()
		}
		f.fieldsBodyOnce(s, varName, pos, vt)
	}
	join := func(seq *hir.Block) {}
	if kind == "variants" {
		// The value is matched once, so only the round of the variant it
		// holds runs, whatever that round does to it.
		join = func(seq *hir.Block) {
			for k, a := range arms {
				a.Body = f.stmtsExpr(&hir.Block{Stmts: []hir.Stmt{seq.Stmts[k]}}, false, pos)
			}
			m := &hir.Match{T: ht(c.tVoid, pos), X: place.x, Exhaustive: true, Arms: arms}
			seq.Stmts = []hir.Stmt{&hir.ExprStmt{X: m, Pos: pos}}
		}
	}
	f.unrollLoop(s, pos, n, round, join, burn)
}

// operandOnce is the operand of a fields or variants loop, evaluated once
// before the first round. A variable, its fields and what a box or a borrow
// among them holds are named again in each round, which evaluates nothing.
// Anything else (an element, what a call or a shared value gives) is borrowed
// here, mutably if a round changes it.
func (f *fn) operandOnce(place *opd, pos ast.Pos) *opd {
	if stablePlace(place.x) {
		return place
	}
	c := f.c
	b := f.loopBind(pos, -1, 0)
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

// variantsRound checks one variant round, as the arm of a match that binds the
// payloads as a match borrows them, read only.
func (f *fn) variantsRound(s *ast.RangeStmt, pos ast.Pos, varName string, base *types.Type, k int) (body *hir.Block, pat hir.Pat) {
	c := f.c
	v := base.Named.Variants[k]
	const ro = "a variants loop is read only"
	body = f.block(func() {
		f.push()
		vp := &ast.VariantPat{Pos: pos, Name: v.Name}
		for j := range v.Types {
			vp.Args = append(vp.Args, f.loopBind(pos, k, j))
		}
		pat = f.pattern(vp, base, matchSrc{ro: ro})
		payloads := make([]*variable, len(v.Types))
		for j := range v.Types {
			payloads[j] = f.lookupVar(vp.Args[j].(*ast.BindPat).Name, pos)
			if p := payloads[j]; p != nil && varName != "" {
				// What the borrow checker calls it in its errors.
				p.local.Name = varName + ".value"
				if len(v.Types) > 1 {
					p.local.Name += "." + itoa(j)
				}
			}
		}
		// payload is what a binding holds: the payload itself if it is
		// copy, else a borrow of it.
		payload := func(j int) *opd {
			if payloads[j] == nil {
				return c.badOpd(pos)
			}
			o := f.varOpd(payloads[j], pos)
			o.v, o.name, o.ro, o.up = nil, "", ro, nil
			return o
		}
		var vt *types.Type
		var makeValue func() *opd
		switch len(v.Types) {
		case 0:
			vt = c.U.Tuple()
			makeValue = func() *opd {
				return f.void(pos)
			}
		case 1:
			vt = v.Types[0]
			makeValue = func() *opd {
				o := payload(0)
				// The borrow the binding added isn't part of the type.
				if o.t != nil && o.t.Kind == types.Ref && vt.Kind != types.Ref {
					o = f.deref(o)
					o.ro = ro
				}
				return o
			}
		default:
			// A tuple can't own what the value still owns, so its
			// elements are the bindings: borrows, or copies.
			elems := make([]*types.Type, len(v.Types))
			for j, t := range v.Types {
				elems[j] = t
				if payloads[j] != nil {
					elems[j] = payloads[j].t
				}
			}
			vt = c.U.Tuple(elems...)
			makeValue = func() *opd {
				lit := &hir.StructLit{T: ht(vt, pos)}
				for j := range v.Types {
					lit.Fields = append(lit.Fields, f.take(payload(j), ""))
				}
				o := val(lit, vt, pos)
				o.ro = ro
				return o
			}
		}
		f.emit(&hir.BlockStmt{Block: f.block(func() {
			fv := &fieldsVar{name: v.Name, vt: vt, makeValue: makeValue}
			f.declareFieldsVar(varName, pos, fv)
			f.stmt(s.Body)
		})})
		f.pop()
		if pat == nil {
			pat = &hir.WildPat{}
		}
	})
	return body, pat
}

// loopBind returns a stable BindPat for a synthesized payload binding, so
// the checker's recheck passes key their mutable-borrow notes to it.
func (f *fn) loopBind(pos ast.Pos, k, j int) *ast.BindPat {
	key := pos.String() + "/" + itoa(k) + "/" + itoa(j)
	if f.c.loopBinds == nil {
		f.c.loopBinds = map[string]*ast.BindPat{}
	}
	if b := f.c.loopBinds[key]; b != nil {
		return b
	}
	b := &ast.BindPat{Pos: pos, Name: "$p" + itoa(k) + "_" + itoa(j)}
	f.c.loopBinds[key] = b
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
// inside one outer labelled block; join may then rearrange them. Rounds are checked inside the jump
// scope, with a per-round jump whose break target is the outer label and
// whose continue target (jump.cont) is its own round block's label, so:
// break and labelled break/continue leave the whole sequence, an
// unlabelled continue leaves only its round, and return exits the
// function — exactly as the counted loop's Post and switch did, with no
// counter or dispatch. Lowering gives a labelled block's frame both its
// break and continue target at the block's join, which is what makes
// both exits work.
func (f *fn) unrollLoop(s *ast.RangeStmt, pos ast.Pos, n int, round func(k int) *hir.Block, join func(seq *hir.Block), burn func()) {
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
		join(seq)
		f.emit(&hir.BlockStmt{Block: seq, Label: outer.hl})
	})
}
