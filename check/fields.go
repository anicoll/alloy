package check

import (
	"math"
	"slices"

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
	variant   bool      // a variants round, not a fields round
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

// fieldsValue reports whether e is f.value for a fields loop variable f
// in its round. A variants round does not count.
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
	return v != nil && v.fields != nil && !v.fields.variant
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
	if f.hasVar(id.Name) {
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

// loopAssignsValue reports whether the body assigns to varName.value (or a
// part of it, or replaces it), looking through nested statements and blocks
// but not into func literals. This lexical scan is the v1 construction
// detection: there is no checker-native signal before the body is checked.
func loopAssignsValue(body *ast.Block, varName string) bool {
	if varName == "" || varName == "_" {
		return false
	}
	found := false
	var expr func(e ast.Expr)
	var stmt func(s ast.Stmt)
	var isValue func(ast.Expr) bool
	isValue = func(e ast.Expr) bool {
		sel, ok := e.(*ast.Selector)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); ok {
			return id.Name == varName && sel.Name == "value"
		}
		return isValue(sel.X)
	}
	expr = func(e ast.Expr) {
		if found || e == nil {
			return
		}
		switch e := e.(type) {
		case *ast.Call:
			if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "replace" && len(e.Args) > 0 && isValue(e.Args[0]) {
				found = true
				return
			}
			expr(e.Fun)
			for _, a := range e.Args {
				expr(a)
			}
		case *ast.Match:
			expr(e.X)
			for _, a := range e.Arms {
				if a.Guard != nil {
					expr(a.Guard)
				}
				expr(a.Body)
			}
		case *ast.BlockExpr:
			stmt(e.Block)
		case *ast.StmtExpr:
			stmt(e.Stmt)
		case *ast.Binary:
			expr(e.X)
			expr(e.Y)
		case *ast.Unary:
			expr(e.X)
		case *ast.Selector:
			expr(e.X)
		case *ast.Index:
			expr(e.X)
			for _, a := range e.Args {
				expr(a)
			}
		case *ast.Slice:
			expr(e.X)
			expr(e.Lo)
			expr(e.Hi)
		case *ast.Try:
			expr(e.X)
		case *ast.Tuple:
			for _, a := range e.Elems {
				expr(a)
			}
		case *ast.Go:
			expr(e.Call)
		}
	}
	stmt = func(s ast.Stmt) {
		if found || s == nil {
			return
		}
		switch s := s.(type) {
		case *ast.Block:
			for _, x := range s.Stmts {
				stmt(x)
			}
		case *ast.AssignStmt:
			for _, l := range s.Lhs {
				if isValue(l) {
					found = true
					return
				}
			}
			for _, r := range s.Rhs {
				expr(r)
			}
		case *ast.IncDecStmt:
			if isValue(s.X) {
				found = true
			}
		case *ast.IfStmt:
			stmt(s.Init)
			expr(s.Cond)
			expr(s.X)
			stmt(s.Then)
			stmt(s.Else)
		case *ast.ForStmt:
			stmt(s.Init)
			expr(s.Cond)
			expr(s.X)
			stmt(s.Post)
			stmt(s.Body)
		case *ast.RangeStmt:
			expr(s.X)
			stmt(s.Body)
		case *ast.SwitchStmt:
			stmt(s.Init)
			expr(s.Tag)
			for _, cs := range s.Cases {
				for _, v := range cs.Values {
					expr(v)
				}
				stmt(cs.Body)
			}
		case *ast.SelectStmt:
			for _, cs := range s.Cases {
				expr(cs.Chan)
				expr(cs.Value)
				stmt(cs.Body)
			}
		case *ast.LabeledBlock:
			stmt(s.Body)
		case *ast.ScopeStmt:
			stmt(s.Body)
		case *ast.ExprStmt:
			expr(s.X)
		case *ast.ReturnStmt:
			for _, v := range s.Values {
				expr(v)
			}
		case *ast.DeferStmt:
			expr(s.Call)
		case *ast.SendStmt:
			expr(s.Chan)
			expr(s.Value)
		case *ast.VarStmt:
			for _, v := range s.Values {
				expr(v)
			}
		case *ast.LetStmt:
			expr(s.X)
		}
	}
	stmt(body)
	return found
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
	assigns := loopAssignsValue(s.Body, varName)
	if kind == "variants" && assigns {
		f.errf(pos, "variants: can't assign to %s.value: a variants loop is read only", varName)
	}

	var visible []int
	for i, fd := range base.Named.Fields {
		if origin(base) != nil && origin(base).pkg == f.pkg || exported(fd.Name) {
			visible = append(visible, i)
		}
	}
	if kind == "fields" && assigns {
		f.constructCheck(pos, base, visible)
	}

	place = f.operandOnce(place, pos)
	n := len(visible)
	if kind == "variants" {
		n = len(base.Named.Variants)
	}
	round := func(k int) *hir.Block {
		if kind == "fields" {
			idx := visible[k]
			fd := base.Named.Fields[idx]
			fv := &fieldsVar{name: fd.Name, tag: fieldTag(base, idx), vt: fd.Type, whole: whole,
				makeValue: func() *opd { return f.field(place, idx) }}
			return f.block(func() {
				f.declareFieldsVar(varName, pos, fv)
				f.stmt(s.Body)
			})
		}
		return f.variantsRound(s, pos, varName, place, base, k)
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
	f.unrollLoop(s, pos, n, round, burn)
}

// operandOnce is the operand of a fields or variants loop, evaluated once
// before the first round. A variable and its fields are named again in each
// round, which is free and finds the same place. Anything else (an element,
// what a box, a borrow or a shared value holds) is borrowed here, mutably if
// a round changes it.
func (f *fn) operandOnce(place *opd, pos ast.Pos) *opd {
	if f.stablePlace(place.x) {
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

// stablePlace reports whether x is a variable, or a field of one, so that
// reading x again evaluates nothing and finds the same place.
func (f *fn) stablePlace(x hir.Expr) bool {
	switch x := x.(type) {
	case *hir.Var:
		return true
	case *hir.Field:
		return f.stablePlace(x.X)
	case *hir.Deref:
		// A capture, or a parameter that is a borrow: the variable can't be
		// made to refer to anything else.
		id, ok := x.X.(*hir.Var)
		if !ok {
			return false
		}
		for g := f; g != nil; g = g.parent {
			if id.Local.Type.Kind == types.Ref && g.hf != nil && slices.Contains(g.hf.Params, id.Local) {
				return true
			}
			for _, v := range g.caps {
				if v.local == id.Local {
					return v.byRef
				}
			}
		}
	}
	return false
}

// constructCheck reports a construction loop whose receiver or a skipped
// field has no zero value, once, at the call.
func (f *fn) constructCheck(pos ast.Pos, base *types.Type, visible []int) {
	c := f.c
	if c.hasZero(base) {
		return
	}
	seen := map[int]bool{}
	for _, i := range visible {
		seen[i] = true
	}
	for i, fd := range base.Named.Fields {
		if !seen[i] && !c.hasZero(fd.Type) {
			f.errf(pos, "fields: %s can't be constructed: the field %s is not in the loop and has no zero value", c.ts(base), fd.Name)
			return
		}
	}
	f.errf(pos, "fields: %s has no zero value, so a fields loop can't construct it", c.ts(base))
}

// variantsRound checks one variant round: a match on the receiver place
// binds the payloads as a match borrows them, and the body runs inside the
// arm that holds this variant.
func (f *fn) variantsRound(s *ast.RangeStmt, pos ast.Pos, varName string, place *opd, base *types.Type, k int) *hir.Block {
	c := f.c
	v := base.Named.Variants[k]
	src := matchSrc{ro: place.ro, up: place.up}
	if place.v != nil && place.v.owned && !place.v.byRef && !f.isCapture(place.v) {
		src.whole = place.v.name
	}
	return f.block(func() {
		f.push()
		pat := &ast.VariantPat{Pos: pos, Name: v.Name}
		var payloads []*variable
		for j := range v.Types {
			b := f.loopBind(pos, k, j)
			pat.Args = append(pat.Args, b)
			payloads = append(payloads, nil)
		}
		hp := f.pattern(pat, base, src)
		for j := range v.Types {
			payloads[j] = f.lookupVar(pat.Args[j].(*ast.BindPat).Name, pos)
		}
		var vt *types.Type
		var makeValue func() *opd
		switch len(v.Types) {
		case 0:
			vt = c.U.Tuple()
			makeValue = func() *opd {
				return val(&hir.StructLit{T: ht(vt, pos)}, vt, pos)
			}
		case 1:
			vt = v.Types[0]
			pv := payloads[0]
			makeValue = func() *opd {
				if pv == nil {
					return c.badOpd(pos)
				}
				return f.varOpd(pv, pos)
			}
		default:
			vt = c.U.Tuple(v.Types...)
			pvs := payloads
			makeValue = func() *opd {
				lit := &hir.StructLit{T: ht(vt, pos)}
				for _, pv := range pvs {
					if pv == nil {
						lit.Fields = append(lit.Fields, c.badOpd(pos).x)
						continue
					}
					lit.Fields = append(lit.Fields, f.cloneOf(f.varOpd(pv, pos), pos).x)
				}
				return val(lit, vt, pos)
			}
		}
		term := false
		armBody := f.block(func() {
			fv := &fieldsVar{name: v.Name, vt: vt, makeValue: makeValue, variant: true}
			f.declareFieldsVar(varName, pos, fv)
			term = f.stmt(s.Body)
		})
		f.pop()
		if hp == nil {
			hp = &hir.WildPat{}
		}
		m := &hir.Match{T: ht(c.tVoid, pos), X: place.x, Exhaustive: true, Arms: []*hir.Arm{
			{Pat: hp, Body: f.stmtsExpr(armBody, term, pos)},
			{Pat: &hir.WildPat{}, Body: f.stmtsExpr(&hir.Block{}, false, pos)},
		}}
		f.emit(&hir.ExprStmt{X: m, Pos: pos})
	})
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
