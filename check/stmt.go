package check

import (
	"go/constant"
	"math"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// discard is a compiler-made statement: a call whose result, if any, is dropped.
type discard struct{ call *ast.Call }

func (d *discard) Position() ast.Pos { return d.call.Pos }

// stmts checks statements and reports whether control never gets past them.
func (f *fn) stmts(ss []ast.Stmt) bool {
	term := false
	for _, s := range ss {
		term = f.stmt(s) || term
	}
	return term
}

func (f *fn) stmtBlock(b *ast.Block) (*hir.Block, bool) {
	term := false
	h := f.block(func() { term = f.stmts(b.Stmts) })
	return h, term
}

func (f *fn) stmt(s ast.Stmt) bool {
	c := f.c
	switch s := s.(type) {
	case *ast.Block:
		b, term := f.stmtBlock(s)
		f.emit(&hir.BlockStmt{Block: b})
		return term
	case *ast.ExprStmt:
		return f.exprStmt(s)
	case *hook:
		s.run(f)
	case *arrow:
		if f.infers || f.result.Kind != types.Void {
			f.returnStmt(&ast.ReturnStmt{Pos: s.Position(), Values: []ast.Expr{s.x}})
			return true
		}
		return f.exprStmt(&ast.ExprStmt{X: s.x})
	case *ast.FuncStmt:
		f.funcStmt(s)
	case *discard:
		o := f.call(s.call, nil)
		if !o.isBad(c) && o.x != nil {
			f.emit(&hir.ExprStmt{X: o.x, Pos: s.call.Pos})
		}
	case *ast.VarStmt:
		f.varStmt(s)
	case *ast.ConstStmt:
		for _, d := range s.Decls {
			o := f.constDecl(d)
			if f.scope.konst == nil {
				f.scope.konst = map[string]*opd{}
			}
			if d.Name != "_" {
				f.scope.konst[d.Name] = o
			}
		}
	case *ast.LetStmt:
		f.destructure(s.Pat, f.expr(s.X, nil), s.Pos)
	case *ast.TypeStmt:
		for _, d := range s.Decls {
			f.localType(d)
		}
	case *ast.LabeledBlock:
		return f.labeledBlock(s)
	case *ast.AssignStmt:
		f.assign(s)
	case *ast.IncDecStmt:
		op := "-"
		if s.Inc {
			op = "+"
		}
		f.opAssign(s.X, op, &ast.BasicLit{Pos: s.Pos, Kind: ast.IntLit, Text: "1"}, s.Pos)
	case *ast.SendStmt:
		f.send(s)
	case *ast.IfStmt:
		return f.ifStmt(s)
	case *ast.ForStmt:
		return f.forStmt(s)
	case *ast.RangeStmt:
		f.rangeStmt(s)
	case *ast.SwitchStmt:
		return f.switchStmt(s)
	case *ast.SelectStmt:
		return f.selectStmt(s)
	case *ast.ReturnStmt:
		f.returnStmt(s)
		return true
	case *ast.BranchStmt:
		return f.branch(s)
	case *ast.DeferStmt:
		f.deferStmt(s)
	case *ast.ScopeStmt:
		f.inScope++
		b, term := f.stmtBlock(s.Body)
		f.inScope--
		f.emit(&hir.Scope{Body: b, Pos: s.Pos})
		return term
	default:
		f.errf(s.Position(), "unexpected statement")
	}
	return false
}

func (f *fn) exprStmt(s *ast.ExprStmt) bool {
	c := f.c
	switch e := s.X.(type) {
	case *ast.Match:
		o := f.match(e, nil, true)
		if !o.isBad(c) {
			f.emit(&hir.ExprStmt{X: o.x, Pos: e.Pos})
		}
		return o.t.Kind == types.Never
	case *ast.Call, *ast.Try, *ast.Go:
	case *ast.Unary:
		if e.Op != "<-" {
			f.expr(e, nil)
			f.errf(e.Pos, "%s is worked out but not used", exprString(e))
			return false
		}
	case *ast.BlockExpr:
		_, term := f.valueBlock(e.Block, nil, true)
		return term
	case *ast.StmtExpr:
		return f.stmt(e.Stmt)
	default:
		o := f.expr(e, nil)
		if !o.isBad(c) {
			f.errf(e.Position(), "%s is worked out but not used", exprString(e))
		}
		return false
	}
	if call, ok := s.X.(*ast.Call); ok {
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "append" && !f.hasVar("append") {
			h := f.errf(id.Pos, "append gives back the list, which is not used here")
			if len(call.Args) > 0 {
				h.Help = "write " + exprString(call.Args[0]) + ".append(..) to add in place"
			}
			return false
		}
	}
	o := f.expr(s.X, nil)
	if o.isBad(c) {
		return false
	}
	if o.cv != nil || o.x == nil {
		f.errf(s.X.Position(), "%s is worked out but not used", exprString(s.X))
		return false
	}
	pos := s.X.Position()
	if g, ok := s.X.(*ast.Go); ok {
		if r := o.t.Named.Args[0]; c.isPrelude(r, "Result") || c.isPrelude(r, "Option") {
			f.errf(g.Pos, "go %s: the %s of the task is never looked at", exprString(g.Call.Fun), c.ts(r)).Help =
				"keep the task and wait for it, t := go " + shortExprString(g.Call) + " and t.wait(), or write _ = go .."
			return false
		}
	} else if c.isPrelude(o.t, "Result") && !f.isFmtWrite(s.X) {
		f.errf(pos, "the Result of %s is not used, so an error would go unnoticed", shortExprString(s.X)).Help =
			"add ? to pass the error on, use match, or write _ = " + shortExprString(s.X)
		return false
	}
	x := o.x
	if o.place {
		f.touch(o, pos)
		return false
	}
	f.emit(&hir.ExprStmt{X: x, Pos: pos})
	return o.t.Kind == types.Never
}

// touch evaluates a place whose value is thrown away: index checks and calls in
// it still happen.
func (f *fn) touch(o *opd, pos ast.Pos) {
	if o.place && !pure(o.x) {
		q := *o
		q.ro, q.up = "", nil
		f.emit(&hir.ExprStmt{X: f.borrow(&q, false), Pos: pos})
	}
}

// ---- declarations ----

func (f *fn) let(name string, x hir.Expr, o *opd, pos ast.Pos) {
	c := f.c
	t := x.Type()
	if t.Kind == types.Void || t.Kind == types.Never {
		if o.noValue != nil {
			f.errf(*o.noValue, armNoValue)
		} else {
			f.errf(pos, "%s has no value", orDefault(o.name, "this"))
		}
		t = c.bad
	}
	if name == "_" {
		if t != c.bad && !o.place && o.cv == nil {
			f.emit(&hir.ExprStmt{X: x, Pos: pos})
		} else if t != c.bad {
			f.touch(o, pos)
		}
		return
	}
	v := f.declare(name, t, pos)
	v.clo, v.borrows, v.window = o.clo, o.borrows, o.window
	if t == c.bad {
		return
	}
	f.emit(&hir.Let{Local: v.local, Init: x, Pos: pos, Extend: t.HoldsBorrow()})
}

func (f *fn) varStmt(s *ast.VarStmt) {
	old := f.defines
	f.defines = s.Names
	defer func() { f.defines = old }()
	c := f.c
	var t *types.Type
	if s.Type != nil {
		t = c.resolve(&f.tscope, s.Type)
	}
	reuse := make([]*variable, len(s.Names))
	if s.Short {
		fresh := false
		for i, n := range s.Names {
			reuse[i] = f.scope.vars[n]
			fresh = fresh || n != "_" && reuse[i] == nil
		}
		if !fresh {
			for _, v := range s.Values {
				f.expr(v, nil)
			}
			f.errf(s.Pos, "no new variables on the left of :=").Help = "use = to assign"
			return
		}
	}
	if len(s.Values) == 0 {
		for _, n := range s.Names {
			o := c.badOpd(s.Pos)
			if t != nil {
				o = f.zero(t, s.Pos, n)
			}
			x := o.x
			if o.cv != nil {
				x = f.toValue(o)
			}
			f.let(n, x, o, s.Pos)
		}
		return
	}
	if len(s.Values) == 1 && len(s.Names) > 1 {
		f.unpack(s, t, reuse)
		return
	}
	if len(s.Values) != len(s.Names) {
		for _, v := range s.Values {
			f.expr(v, nil)
		}
		f.errf(s.Pos, "%s on the left, %s on the right", plural(len(s.Names), "name"), plural(len(s.Values), "value"))
		for _, n := range s.Names {
			f.declare(n, c.bad, s.Pos)
		}
		return
	}
	type init struct {
		x hir.Expr
		o *opd
	}
	inits := make([]init, len(s.Names))
	for i, v := range s.Values {
		o := f.expr(v, orType(t, reuse[i]))
		var x hir.Expr
		switch {
		case t != nil:
			ok := *o
			ok.borrows = false
			x = f.use(&ok, t, "variable "+s.Names[i])
		case s.Names[i] == "_":
			x = o.x
			if o.cv != nil {
				x = f.toValue(o)
			}
		case reuse[i] != nil:
			x = f.use(o, reuse[i].t, "variable "+s.Names[i])
		default:
			x = f.bindValue(o)
		}
		if o.t != nil && o.t.Kind == types.Never && x.Type() != c.bad {
			f.emit(&hir.ExprStmt{X: x, Pos: s.Pos})
			x = c.badOpd(s.Pos).x
		}
		inits[i] = init{x, o}
	}
	if len(inits) == 1 {
		f.let(s.Names[0], inits[0].x, inits[0].o, s.Pos)
		return
	}
	for i, in := range inits {
		if v := reuse[i]; v != nil {
			if in.x.Type() != c.bad {
				f.emit(&hir.Assign{Place: f.varOpd(v, s.Pos).x, Value: in.x, Pos: s.Pos})
			}
			continue
		}
		f.let(s.Names[i], in.x, in.o, s.Pos)
	}
}

func orType(t *types.Type, v *variable) *types.Type {
	if t == nil && v != nil {
		return v.t
	}
	return t
}

// tupleParts evaluates a tuple into one operand per part.
func (f *fn) tupleParts(o *opd, names []string, pos ast.Pos) []*opd {
	c := f.c
	if o.isBad(c) {
		return nil
	}
	if o.t != nil && o.t.Kind == types.Ref {
		o = f.noRef(o)
	}
	if o.t == nil || o.t.Kind != types.Tuple {
		if o.t != nil && (c.isPrelude(o.t, "Result") || c.isPrelude(o.t, "Option")) {
			h := f.errf(pos, "%s is one value of type %s, not %d", o.text(), c.ts(o.t), len(names))
			x := orDefault(o.name, "f()")
			if c.isPrelude(o.t, "Option") {
				h.Help = "there is no second ok result: write if Some(v) := " + x + " { .. }, or for a map m.get_or(k, default)"
			} else {
				h.Help = "errors aren't a second result here: write v := " + x + "? to pass the error on, or match " + x + " { Ok(v) => .. Err(e) => .. }"
			}
		} else {
			f.errf(pos, "%s on the left, but %s is one value", plural(len(names), "name"), f.describe(o))
		}
		return nil
	}
	if len(o.t.Elems) != len(names) {
		f.errf(pos, "%s on the left, but %s gives %d", plural(len(names), "name"), o.text(), len(o.t.Elems))
		return nil
	}
	var parts []*opd
	if o.place {
		for i := range names {
			parts = append(parts, f.field(o, i))
		}
		return parts
	}
	lt := &hir.LetTuple{Init: o.x, Pos: pos, Extend: o.t.HoldsBorrow()}
	for i, t := range o.t.Elems {
		if names[i] == "_" {
			lt.Locals = append(lt.Locals, nil)
			parts = append(parts, nil)
			continue
		}
		l := &hir.Local{Name: names[i], Type: t, Pos: pos}
		lt.Locals = append(lt.Locals, l)
		parts = append(parts, f.synthVar(l))
	}
	f.emit(lt)
	return parts
}

func (f *fn) unpack(s *ast.VarStmt, t *types.Type, reuse []*variable) {
	c := f.c
	parts := f.tupleParts(f.expr(s.Values[0], nil), s.Names, s.Pos)
	if parts == nil {
		for i, n := range s.Names {
			if reuse[i] == nil {
				f.declare(n, c.bad, s.Pos)
			}
		}
		return
	}
	for i, n := range s.Names {
		p := parts[i]
		switch {
		case n == "_":
		case reuse[i] != nil:
			if x := f.use(p, reuse[i].t, "variable "+n); x.Type() != c.bad {
				f.emit(&hir.Assign{Place: f.varOpd(reuse[i], s.Pos).x, Value: x, Pos: s.Pos})
			}
		case p.place && p.v != nil && t == nil: // fresh from LetTuple
			v := f.declare(n, p.t, s.Pos)
			v.local = p.v.local
		case t != nil:
			f.let(n, f.use(p, t, "variable "+n), p, s.Pos)
		default:
			f.let(n, f.bindValue(p), p, s.Pos)
		}
	}
}

// ---- assignment ----

func (f *fn) assign(s *ast.AssignStmt) {
	if s.Op != "=" {
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			f.errf(s.Pos, "%s needs one place and one value", s.Op)
			return
		}
		f.opAssign(s.Lhs[0], s.Op[:len(s.Op)-1], s.Rhs[0], s.Pos)
		return
	}
	switch {
	case len(s.Lhs) == 1 && len(s.Rhs) == 1:
		f.assignOne(s.Lhs[0], arg{e: s.Rhs[0]}, s.Pos)
	case len(s.Rhs) == 1:
		names := make([]string, len(s.Lhs))
		for i, l := range s.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name == "_" {
				names[i] = "_"
			} else {
				names[i] = "part" + itoa(i)
			}
		}
		parts := f.tupleParts(f.expr(s.Rhs[0], nil), names, s.Pos)
		for i, p := range parts {
			if p != nil {
				p.name = "part " + itoa(i+1)
				f.assignOne(s.Lhs[i], arg{o: p}, s.Pos)
			}
		}
	case len(s.Lhs) != len(s.Rhs):
		f.errf(s.Pos, "%s on the left, %s on the right", plural(len(s.Lhs), "place"), plural(len(s.Rhs), "value"))
	default:
		if len(s.Lhs) == 2 && exprString(s.Lhs[0]) == exprString(s.Rhs[1]) && exprString(s.Lhs[1]) == exprString(s.Rhs[0]) &&
			repeatable(s.Lhs[0]) && repeatable(s.Lhs[1]) && f.swapStmt(s) {
			return
		}
		var vals []arg
		for i, r := range s.Rhs {
			o := f.expr(r, f.lhsType(s.Lhs[i]))
			if o.isBad(f.c) {
				return
			}
			if o.cv == nil {
				if o.place && !f.c.isCopy(o.t) && (o.v == nil || !o.v.owned) && o.t.Kind != types.Ref {
					f.cantMove(o, "")
					return
				}
				o = f.hidden("t", o)
			}
			vals = append(vals, arg{o: o})
		}
		for i, l := range s.Lhs {
			f.assignOne(l, vals[i], s.Pos)
		}
	}
}

func (f *fn) lhsType(e ast.Expr) *types.Type {
	if id, ok := e.(*ast.Ident); ok {
		if v := f.lookupVar(id.Name, id.Pos); v != nil {
			return v.t
		}
	}
	return nil
}

// swapStmt handles a, b = b, a for places whose type moves.
func (f *fn) swapStmt(s *ast.AssignStmt) bool {
	c := f.c
	x, y := f.expr(s.Lhs[0], nil), f.expr(s.Lhs[1], nil)
	if x.isBad(c) || y.isBad(c) {
		return true
	}
	if x.t == nil || y.t == nil || !x.place || !y.place {
		return false
	}
	if x.t.Kind == types.Ref && x.t.Mut {
		x = f.deref(x)
	}
	if y.t.Kind == types.Ref && y.t.Mut {
		y = f.deref(y)
	}
	if x.t != y.t || c.isCopy(x.t) || x.t.Kind == types.Ref {
		return false
	}
	if f.canMutate(x, "assign to") && f.canMutate(y, "assign to") {
		f.emitCall(s.Pos, f.swapPlaces(x, y, s.Pos))
	}
	return true
}

// mapIndex recognises m[k] and returns the map.
func (f *fn) mapIndex(e ast.Expr) (*opd, ast.Expr) {
	ix, ok := e.(*ast.Index)
	if !ok || len(ix.Args) != 1 || f.typeExpr(ix.X) != nil {
		return nil, nil
	}
	if fo, _ := f.funcRef(ix.X); fo != nil {
		return nil, nil
	}
	var o *opd
	n := len(f.c.d.Diags)
	o = f.expr(ix.X, nil)
	f.c.dropFnDiags(n) // reported when the place is checked as a whole
	if o.isBad(f.c) || o.t == nil {
		return nil, nil
	}
	if o = f.container(o); o == nil || o.t.Kind != types.Struct {
		return nil, nil
	}
	return o, ix.Args[0]
}

// place checks the left side of an assignment.
func (f *fn) place(e ast.Expr) *opd {
	c := f.c
	if id, ok := e.(*ast.Ident); ok {
		v := f.lookupVar(id.Name, id.Pos)
		if v == nil || v.lf != nil || f.lookupConst(id.Name) != nil {
			n := len(c.d.Diags)
			o := f.expr(e, nil)
			if !o.isBad(c) {
				what := "it is not a variable"
				if o.cv != nil {
					what = "it is a constant"
				}
				f.errf(id.Pos, "can't assign to %s: %s", id.Name, what)
			} else if len(c.d.Diags) == n+1 && c.d.Diags[n].Help == "" {
				c.d.Diags[n].Help = "declare a variable with " + id.Name + " := .."
			}
			return c.badOpd(id.Pos)
		}
		if v.fields != nil {
			f.errf(id.Pos, "can't assign to %s: it is a compile-time loop variable", id.Name)
			return c.badOpd(id.Pos)
		}
		o := f.varOpd(v, id.Pos)
		if v.t == c.bad {
			return c.badOpd(id.Pos)
		}
		return o
	}
	o := f.expr(e, nil)
	if o.isBad(c) {
		return o
	}
	if o.t != nil && o.t.Kind == types.Ref && o.t.Mut {
		o = f.deref(o)
	}
	if !o.place {
		return f.bad(e.Position(), "can't assign to %s: it is not a variable or a part of one", exprString(e))
	}
	return o
}

func (f *fn) assignOne(lhs ast.Expr, rhs arg, pos ast.Pos) {
	c := f.c
	if id, ok := lhs.(*ast.Ident); ok && id.Name == "_" {
		o := f.argOpd(&rhs, nil)
		if o.isBad(c) || o.cv != nil {
			return
		}
		if o.place {
			f.touch(o, pos)
			return
		}
		if o.t.Kind == types.Void {
			f.errf(pos, "%s has no value", o.text())
			return
		}
		f.emit(&hir.ExprStmt{X: o.x, Pos: pos})
		return
	}
	if f.mapListAssign(lhs, rhs, pos) {
		return
	}
	if m, k := f.mapIndex(lhs); m != nil {
		f.emitOK(pos, f.callMethod(m, "insert", []arg{{e: k}, rhs}, nil, lhs.Position()))
		return
	}
	p := f.place(lhs)
	if p.isBad(c) {
		f.quietly(func() { f.argOpd(&rhs, nil) })
		return
	}
	if f.appendInPlace(lhs, p, rhs, pos) || f.fmtAppendInPlace(lhs, p, rhs, pos) {
		return
	}
	v := p.v
	if v != nil && !v.byRef && !p.box && v.t.Kind == types.Ref {
		o := f.argOpd(&rhs, v.t)
		if o.isBad(c) {
			return
		}
		isRef := o.t != nil && o.t.Kind == types.Ref
		switch {
		case !v.t.Mut && v.param >= 0:
			f.errf(p.pos, "can't assign to %s: the parameter only borrows it", v.name).Help = "to move on to another part of it, use a variable that borrows it too: y := " + v.name + "; to change the caller's value, declare the parameter with mut"
			return
		case !v.t.Mut && v.up != nil && !isRef:
			v.up() // a binding that writes through once it is mutable
			return
		case !v.t.Mut && !isRef && !(o.place && o.v != nil) && o.cv == nil && !o.place:
			f.errf(p.pos, "can't assign to %s: it borrows a %s and can't hold a new one", v.name, c.ts(v.t.Elem)).Help =
				"clone where it is declared, so that it owns its value: " + v.name + " := .. .clone()"
			return
		case !v.t.Mut || isRef && o.t.Mut && v.param < 0:
			f.repoint(v, p.pos)
			if x := f.use(o, v.t, "variable "+v.name); x.Type() != c.bad {
				f.emit(&hir.Assign{Place: p.x, Value: x, Pos: pos})
			}
			return
		}
		p = f.deref(p)
	}
	if !f.canMutate(p, "assign to") {
		return
	}
	o := f.argOpd(&rhs, p.t)
	oo := *o
	if v != nil && !p.box {
		if o.clo != v.clo && o.clo == cloMut {
			v.clo = cloMut
		} else if o.clo != v.clo && v.clo == cloPure {
			v.clo = cloUnknown
		}
		v.borrows = v.borrows || o.borrows
		oo.borrows = false
	}
	x := f.use(&oo, p.t, "the assignment to "+shortExprString(lhs))
	if x.Type() != c.bad {
		if _, whole := lhs.(*ast.Ident); whole && v != nil && v.t.Kind == types.Box && !p.box {
			f.repoint(v, p.pos)
		}
		f.emit(&hir.Assign{Place: p.x, Value: x, Pos: pos})
	}
}

// repoint records that the reference or box in v is about to be pointed
// elsewhere, which a deferred call that goes through it forbids.
func (f *fn) repoint(v *variable, pos ast.Pos) {
	f.emit(&hir.Repoint{Local: v.local, Pos: pos})
	// The variable that a closure captured changes too.
	for o := f.captured(v); o != nil; o = f.captured(o) {
		o.local.ClosurePoints = true
	}
}

// repointPlace is repoint for swap and replace of a whole variable.
func (f *fn) repointPlace(o *opd) {
	if v := o.v; v != nil && (v.t.Kind == types.Box || v.t.Kind == types.Ref) && o.t == v.t {
		f.repoint(v, o.pos)
	}
}

func (f *fn) emitOK(pos ast.Pos, o *opd) {
	if !o.isBad(f.c) {
		f.emit(&hir.ExprStmt{X: o.x, Pos: pos})
	}
}

// appendInPlace turns xs = append(xs, v) into xs.append(v).
func (f *fn) appendInPlace(lhs ast.Expr, p *opd, rhs arg, pos ast.Pos) bool {
	call, ok := rhs.e.(*ast.Call)
	if !ok || len(call.Args) == 0 || p.t.Kind != types.List && !(p.t.Kind == types.Ref && p.t.Elem.Kind == types.List) {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "append" || f.hasVar("append") || exprString(call.Args[0]) != exprString(lhs) || !simplePlace(lhs) {
		return false
	}
	q := *p
	q.name = exprString(lhs)
	f.appendTo(&q, &bcall{name: "append", args: argsOf(call.Args), pos: pos, spread: call.Spread})
	return true
}

func simplePlace(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.Selector:
		return simplePlace(e.X)
	case *ast.Index:
		return simplePlace(e.X) && len(e.Args) == 1 && simplePlace(e.Args[0])
	case *ast.Unary:
		return e.Op == "*" && simplePlace(e.X)
	}
	return false
}

func (f *fn) opAssign(lhs ast.Expr, op string, rhs ast.Expr, pos ast.Pos) {
	c := f.c
	e := &ast.Binary{Pos: pos, Op: op, X: lhs, Y: rhs}
	if m, k := f.mapIndex(lhs); m != nil {
		vt := m.t.Named.Args[1]
		o := f.expr(rhs, vt)
		if o.isBad(c) {
			return
		}
		h := c.method(m.t, "__entry")
		if h.obj == nil {
			f.errf(pos, "the prelude has no method __entry for maps")
			return
		}
		z := f.zero(vt, pos, "m[k] "+op+"= x")
		if z.isBad(c) {
			return
		}
		b := f.block(func() {
			// The key comes first, as in Go.
			if ko := f.expr(k, m.t.Named.Args[0]); !ko.isBad(c) && ko.cv == nil && !ko.place {
				if h := f.hidden("k", ko); h.v != nil {
					k = &ast.Ident{Pos: pos, Name: "$key"}
					f.bindHidden("$key", h)
				}
			}
			if o.cv == nil && !(vt.Kind == types.String && o.place) {
				o = f.hidden("v", o)
			}
			m.tempOK = true
			r := f.callFunc(h.obj, h.env, m, []arg{{e: k}, {o: z}}, nil, nil, pos)
			if r.isBad(c) {
				return
			}
			f.update(f.deref(f.hidden("e", r)), op, o, e)
		})
		f.emit(&hir.BlockStmt{Block: b})
		return
	}
	p := f.place(lhs)
	if p.isBad(c) {
		f.quietly(func() { f.expr(rhs, nil) })
		return
	}
	if p.t.Kind == types.Ref && p.t.Mut {
		p = f.deref(p)
	} else if p.t.Kind == types.Ref && p.bindUp != nil {
		p = f.deref(p)
	}
	if p.t.Kind == types.Ref {
		f.errf(p.pos, "can't assign to %s: it is a read-only borrow", exprString(lhs)).Help = "clone it where it is declared to own it"
		return
	}
	if p.name == "" {
		p.name = exprString(lhs)
	}
	if !f.canMutate(p, "assign to") {
		f.expr(rhs, p.t)
		return
	}
	var hint *types.Type = p.t
	if op == "<<" || op == ">>" {
		hint = nil
	}
	o := f.expr(rhs, hint)
	if o.isBad(c) {
		return
	}
	// s += s and the like: the right side is read before s changes.
	if p.t.Kind == types.String && op == "+" && o.cv == nil && rootName(exprString(lhs)) == rootName(exprString(rhs)) {
		o = f.hidden("v", f.cloneOf(f.noRef(o), pos))
	}
	if pure(p.x) {
		f.update(p, op, o, e)
		return
	}
	// Work the place out once. As in Go its indices are evaluated before the
	// value, but it is borrowed after it, so the value may read the container.
	b := f.block(func() {
		p.x = f.hoistIndex(p.x, pos)
		if o.cv == nil && !(p.t.Kind == types.String && o.place) {
			o = f.hidden("v", o)
		}
		x := f.borrow(p, true)
		r := f.deref(f.hidden("p", val(x, x.Type(), pos)))
		r.name = p.name
		f.update(r, op, o, e)
	})
	f.emit(&hir.BlockStmt{Block: b})
}

// update emits place = place op value.
func (f *fn) update(p *opd, op string, o *opd, e *ast.Binary) {
	c := f.c
	if p.t.Kind == types.String && op == "+" {
		t := f.noRef0(f.typeOf(o))
		if t.Kind == types.String {
			f.emitOK(e.Pos, f.callMethod(p, "append", []arg{{o: o}}, nil, e.Pos))
			return
		}
	}
	r := f.binaryOp(e, p, o)
	if r.isBad(c) {
		return
	}
	f.emit(&hir.Assign{Place: p.x, Value: f.use(r, p.t, "the result of "+op), Pos: e.Pos})
}

func (f *fn) chanOf(o *opd) *opd {
	for o.t != nil {
		if f.c.isPrelude(o.t, "Chan") {
			return o
		}
		if !f.canDeref(o.t) {
			return nil
		}
		o = f.deref(o)
	}
	return nil
}

func (f *fn) send(s *ast.SendStmt) {
	c := f.c
	o := f.expr(s.Chan, nil)
	if o.isBad(c) {
		return
	}
	if f.chanOf(o) == nil {
		f.errf(s.Pos, "can't send to %s", f.describe(o))
		return
	}
	f.emitOK(s.Pos, f.callMethod(o, "send", []arg{{e: s.Value}}, nil, s.Pos))
}

func (f *fn) returnStmt(s *ast.ReturnStmt) {
	c := f.c
	if f.infers {
		f.firstReturn(s)
		return
	}
	want := f.result
	if want == nil {
		return
	}
	ret := func(x hir.Expr) { f.emit(&hir.Return{Value: x, Pos: s.Pos}) }
	if len(s.Values) == 0 {
		if want.Kind != types.Void && want != c.bad {
			h := f.errf(s.Pos, "return needs a value of type %s", c.ts(want))
			if c.isPrelude(want, "Result") && want.Named.Args[0].Kind == types.Void {
				h.Help = "write return Ok()"
			}
		}
		ret(nil)
		return
	}
	if want.Kind == types.Void {
		o := f.expr(s.Values[0], nil)
		if o.t == c.tNever {
			f.emitOK(s.Pos, o)
			return
		}
		if o.t != nil && o.t.Kind == types.Void && f.note != "" { // T is void here
			f.emitOK(s.Pos, o)
			ret(nil)
			return
		}
		if !o.isBad(c) {
			f.errf(s.Pos, "this function returns nothing, but return has a value").Help = "add a result type to the function"
		}
		return
	}
	var x hir.Expr
	if len(s.Values) > 1 {
		if want.Kind != types.Tuple || len(want.Elems) != len(s.Values) {
			for _, v := range s.Values {
				f.expr(v, nil)
			}
			if want != c.bad {
				f.errf(s.Pos, "return has %d values, but the function returns %s", len(s.Values), c.ts(want))
			}
			return
		}
		x = f.tuple(s.Values, want.Elems, s.Pos).x
	} else {
		f.returnValue(f.expr(s.Values[0], want), s.Pos)
		return
	}
	if x.Type() != c.bad {
		ret(x)
	}
}

func (f *fn) returnValue(o *opd, pos ast.Pos) {
	want := f.result
	if o.t == f.c.tNever {
		f.emitOK(pos, o)
		return
	}
	if o.borrows && want.Kind == types.Func {
		if cl, ok := o.x.(*hir.Closure); !ok || !copiesOnly(cl) {
			f.errf(o.pos, "this closure borrows variables of the function, so it can't be returned").Help = "write own func(..) to move them into the closure"
			return
		}
	}
	if x := f.use(o, want, "the result of the function"); x.Type() != f.c.bad {
		f.emit(&hir.Return{Value: x, Pos: pos})
	}
}

func (f *fn) branch(s *ast.BranchStmt) bool {
	for i := len(f.jumps) - 1; i >= 0; i-- {
		j := f.jumps[i]
		if s.Label != "" && j.label != s.Label || s.Label == "" && j.plain || s.Tok == "continue" && !j.loop {
			if s.Label != "" && j.label == s.Label {
				f.errf(s.Pos, "continue needs the label of a loop")
				return true
			}
			continue
		}
		if s.Tok == "continue" {
			// An unrolled round continues to its own block end, even for
			// a labelled continue naming the unrolled loop itself: the
			// nearest round jump sharing the matched jump's label is the
			// current round.
			lab := j.hl
			for k := len(f.jumps) - 1; k >= i; k-- {
				if cj := f.jumps[k]; cj.cont != nil && cj.hl == j.hl {
					lab = cj.cont
					break
				}
			}
			f.emit(&hir.Continue{Label: lab})
		} else {
			j.broken = true
			f.emit(&hir.Break{Label: j.hl})
		}
		return true
	}
	if s.Label != "" {
		f.errf(s.Pos, "no loop, switch or select around this %s is labelled %s", s.Tok, s.Label)
	} else {
		f.errf(s.Pos, "%s outside a loop", s.Tok)
	}
	return true
}

func (f *fn) jump(label string, loop bool, body func()) *jump {
	j := &jump{label: label, loop: loop, hl: &hir.Label{Name: orDefault(label, map[bool]string{true: "loop", false: "switch"}[loop])}}
	f.jumps = append(f.jumps, j)
	if loop {
		f.inLoop++
	}
	body()
	if loop {
		f.inLoop--
	}
	f.jumps = f.jumps[:len(f.jumps)-1]
	return j
}

// withInit runs body in a scope that starts with an init statement.
func (f *fn) withInit(init ast.Stmt, body func()) {
	if init == nil {
		body()
		return
	}
	b := f.block(func() {
		f.stmt(init)
		body()
	})
	f.emit(&hir.BlockStmt{Block: b})
}

func (f *fn) ifStmt(s *ast.IfStmt) bool {
	c := f.c
	term := false
	f.withInit(s.Init, func() {
		if s.Pat != nil {
			term = f.ifPattern(s)
			return
		}
		o := f.cond(s.Cond, "if")
		if o.cv != nil && o.t == nil && f.pkgStd() { // needs_drop[T](), type_is[T, U]()
			if constant.BoolVal(o.cv) {
				b, t := f.stmtBlock(s.Then)
				f.emit(&hir.BlockStmt{Block: b})
				term = t
			} else if s.Else != nil {
				term = f.stmt(s.Else)
			}
			return
		}
		then, t1 := f.stmtBlock(s.Then)
		h := &hir.IfStmt{Then: then}
		t2 := false
		if s.Else != nil {
			h.Else = f.block(func() {
				if b, ok := s.Else.(*ast.Block); ok {
					t2 = f.stmts(b.Stmts)
				} else {
					t2 = f.stmt(s.Else)
				}
			})
		}
		term = t1 && t2
		if o.t == c.bad {
			return
		}
		h.Cond = f.toValue(o)
		f.emit(h)
	})
	return term
}

func (f *fn) forStmt(s *ast.ForStmt) bool {
	c := f.c
	forever := s.Cond == nil && s.Pat == nil
	var j *jump
	f.withInit(s.Init, func() {
		f.countRoom(s)
		loop := &hir.Loop{}
		if s.Init != nil {
			for _, st := range *f.out {
				if let, ok := st.(*hir.Let); ok {
					loop.Vars = append(loop.Vars, let.Local)
				}
			}
		}
		j = f.jump(s.Label, true, func() {
			loop.Label = f.jumps[len(f.jumps)-1].hl
			if s.Pat != nil {
				out := f.never(s.Pos, &hir.Break{Label: loop.Label})
				loop.Body = f.block(func() {
					f.matchPattern(s.Pat, s.X, s.Pos, s.Body, func() hir.Expr {
						b, term := f.stmtBlock(s.Body)
						return f.stmtsExpr(b, term, s.Pos)
					}, out)
				})
				return
			}
			if s.Cond != nil {
				o := f.cond(s.Cond, "for")
				if !o.isBad(c) {
					loop.Cond = f.toValue(o)
				}
			}
			loop.Body, _ = f.stmtBlock(s.Body)
			if s.Post != nil {
				loop.Post = f.block(func() { f.stmt(s.Post) })
			}
		})
		f.emit(loop)
	})
	return forever && !j.broken
}

func (f *fn) stmtsExpr(b *hir.Block, term bool, pos ast.Pos) hir.Expr {
	t := f.c.tVoid
	if term {
		t = f.c.tNever
	}
	return &hir.BlockExpr{T: ht(t, pos), Block: b}
}

// ---- range ----

func (f *fn) rangeStmt(s *ast.RangeStmt) {
	c := f.c
	if s.KeyPat != nil || s.ValuePat != nil {
		s = rangePatterns(s)
	}
	b := f.block(func() {
		if call, ok := f.fieldsCall(s.X); ok {
			f.fieldsLoop(s, call)
			return
		}
		o := f.expr(s.X, nil)
		if o.isBad(c) {
			f.quietly(func() { // names in the body still count as used
				f.block(func() {
					for _, n := range []string{s.Key, s.Value} {
						if n != "" {
							f.declare(n, c.bad, s.Pos)
						}
					}
					f.jump(s.Label, true, func() { f.stmts(s.Body.Stmts) })
				})
			})
			return
		}
		if o.t == nil && o.ut != utString || o.t != nil && f.noRef(o).t.IsInt() {
			f.rangeInt(s, o)
			return
		}
		if q := f.container(o); q != nil {
			switch {
			case c.isPrelude(q.t, "Map"):
				f.rangeMap(s, q)
			case q.t.Kind == types.String:
				f.rangeString(s, q)
			case f.isMove(s.X) && !q.place && q.t.Kind == types.List && !c.isCopy(q.t.Elem) && s.Value != "" && s.Value != "_":
				f.rangeOwned(s, q)
			default:
				f.rangeList(s, q)
			}
			return
		}
		m := "next"
		if f.chanOf(o) != nil {
			m = "recv"
		}
		h, _, _ := f.findMethod(o, m)
		if h == nil {
			f.errf(s.Pos, "can't range over %s", f.describe(o))
			return
		}
		f.rangeNext(s, o, m)
	})
	f.emit(&hir.BlockStmt{Block: b})
}

// loopVar declares a range variable at the start of the body.
func (f *fn) loopVar(name string, o *opd, pos ast.Pos) {
	if name == "" || name == "_" {
		return
	}
	f.let(name, f.bindValue(o), o, pos)
}

func (f *fn) rangeLoop(s *ast.RangeStmt, cond hir.Expr, head func(), post func()) {
	loop := &hir.Loop{Cond: cond}
	f.jump(s.Label, true, func() {
		loop.Label = f.jumps[len(f.jumps)-1].hl
		loop.Body = f.block(func() {
			head()
			f.stmts([]ast.Stmt{s.Body}) // a scope of its own, as x := x is common
		})
		if post != nil {
			loop.Post = f.block(post)
		}
	})
	f.emit(loop)
}

func (f *fn) less(a, b *opd, pos ast.Pos) hir.Expr {
	return &hir.Binary{T: ht(f.c.tBool, pos), Op: "<", X: f.toValue(a), Y: f.toValue(b)}
}

func (f *fn) rangeInt(s *ast.RangeStmt, o *opd) {
	c := f.c
	if s.Value != "" {
		f.errf(s.Pos, "ranging over a number gives one variable")
		return
	}
	if o.t == nil {
		if o = f.typed(o, c.tInt); o.isBad(c) {
			return
		}
	} else {
		o = f.noRef(o)
	}
	n := o
	if o.cv == nil {
		n = f.hidden("n", o)
	}
	i := f.hidden("i", f.typed(konst(constant.MakeInt64(0), utInt, nil, s.Pos), o.t))
	one := f.typed(konst(constant.MakeInt64(1), utInt, nil, s.Pos), o.t)
	if o.t == c.tInt {
		f.makeRoom(f.rooms(s.Body, s.X), n, maxRoom)
	}
	f.rangeLoop(s, f.less(i, n, s.Pos), func() { f.loopVar(s.Key, i, s.Pos) }, func() {
		f.emit(&hir.Assign{Place: i.x, Pos: s.Pos, Value: &hir.Binary{T: ht(o.t, s.Pos), Op: "+", X: f.take(i, ""), Y: f.toValue(one)}})
	})
}

// source evaluates what a loop runs over once and keeps it borrowed.
func (f *fn) source(o *opd) *opd {
	if o.place {
		x := f.borrow(o, false)
		o = val(x, x.Type(), o.pos)
		return f.deref(f.hidden("xs", o))
	}
	return f.hidden("xs", o)
}

func (f *fn) lenOf(o *opd, pos ast.Pos) *opd {
	if o.t.Kind == types.Array {
		return f.intOpd(o.t.Len, pos)
	}
	return val(intr(f.c.tInt, pos, hir.Len, f.borrow(o, false)), f.c.tInt, pos)
}

func (f *fn) rangeList(s *ast.RangeStmt, o *opd) {
	var xs, n *opd
	if s.Value == "" || s.Value == "_" { // only the length matters, so nothing stays borrowed
		n = f.lenOf(o, s.Pos)
	} else {
		xs = f.source(o)
		n = f.lenOf(xs, s.Pos)
	}
	if n.cv == nil {
		n = f.hidden("n", n)
	}
	f.makeRoom(f.rooms(s.Body, s.X), n, math.MaxInt64)
	i := f.hidden("i", f.intOpd(0, s.Pos))
	f.rangeLoop(s, f.less(i, n, s.Pos), func() {
		f.loopVar(s.Key, i, s.Pos)
		if xs != nil {
			el := f.elem(xs, f.take(i, ""), true, s.Pos)
			el.name = "an element of " + orDefault(o.name, "the list")
			f.loopVar(s.Value, el, s.Pos)
		}
	}, func() { f.emit(f.incr(i, 1)) })
}

func (f *fn) isMove(e ast.Expr) bool {
	call, ok := e.(*ast.Call)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "move" && !f.hasVar("move")
}

// rangeOwned is the loop over range move(xs): the
// elements are moved out one by one, and those left after a break are dropped.
func (f *fn) rangeOwned(s *ast.RangeStmt, o *opd) {
	c := f.c
	list := *o
	list.t = c.base(o.t)
	d := f.preludeCall(s.Pos, "__drain", &list)
	if d.isBad(c) {
		return
	}
	d = f.hidden("xs", d)
	more := f.preludeCall(s.Pos, "__drain_more", d)
	f.rangeLoop(s, more.x, func() {
		if s.Key != "" && s.Key != "_" {
			f.loopVar(s.Key, val(f.take(f.field(d, 1), ""), c.tInt, s.Pos), s.Pos)
		}
		el := f.preludeCall(s.Pos, "__drain_take", d)
		el.name = "an element of " + orDefault(o.name, "the list")
		f.loopVar(s.Value, el, s.Pos)
	}, nil)
}

func (f *fn) rangeString(s *ast.RangeStmt, o *opd) {
	c := f.c
	xs := f.source(o)
	n := f.hidden("n", f.lenOf(xs, s.Pos))
	i := f.hidden("i", f.intOpd(0, s.Pos))
	w := f.hidden("w", f.intOpd(0, s.Pos))
	f.rangeLoop(s, f.less(i, n, s.Pos), func() {
		f.loopVar(s.Key, i, s.Pos)
		r := f.preludeCall(s.Pos, "__rune_at", xs, i)
		if r.isBad(c) {
			return
		}
		rl := &hir.Local{Name: "r", Type: c.tRune, Pos: s.Pos}
		wl := &hir.Local{Name: "w1", Type: c.tInt, Pos: s.Pos}
		f.emit(&hir.LetTuple{Locals: []*hir.Local{rl, wl}, Init: r.x, Pos: s.Pos})
		f.emit(&hir.Assign{Place: w.x, Value: f.readLocal(wl, s.Pos), Pos: s.Pos})
		f.loopVar(s.Value, f.synthVar(rl), s.Pos)
	}, func() {
		f.emit(&hir.Assign{Place: i.x, Pos: s.Pos, Value: &hir.Binary{T: ht(c.tInt, s.Pos), Op: "+", X: f.take(i, ""), Y: f.take(w, "")}})
	})
}

func (f *fn) rangeMap(s *ast.RangeStmt, o *opd) {
	c := f.c
	m := f.source(o)
	i := f.hidden("i", f.intOpd(0, s.Pos))
	call := func(name string) *opd {
		h := c.method(m.t, name)
		if h.obj == nil {
			return f.bad(s.Pos, "the prelude has no method %s for maps", name)
		}
		return f.callFunc(h.obj, h.env, m, []arg{{o: i}}, nil, nil, s.Pos)
	}
	cond := f.blockExpr(s.Pos, func() *opd {
		f.emit(&hir.Assign{Place: i.x, Value: call("__next").x, Pos: s.Pos})
		return val(&hir.Binary{T: ht(c.tBool, s.Pos), Op: ">=", X: f.take(i, ""), Y: f.intConst(0, s.Pos)}, c.tBool, s.Pos)
	})
	f.rangeLoop(s, cond.x, func() {
		for _, v := range []struct{ name, method string }{{s.Key, "__key"}, {s.Value, "__value"}} {
			if v.name != "" && v.name != "_" {
				if r := call(v.method); !r.isBad(c) {
					f.loopVar(v.name, f.deref(r), s.Pos)
				}
			}
		}
	}, func() { f.emit(f.incr(i, 1)) })
}

// rangeNext loops over a channel, or anything with next() Option[T].
func (f *fn) rangeNext(s *ast.RangeStmt, o *opd, method string) {
	c := f.c
	if s.Value != "" {
		f.errf(s.Pos, "ranging over %s gives one variable", f.describe(o))
		return
	}
	it := o
	if !o.place {
		it = f.hidden("it", o)
	}
	it.tempOK = true
	next := f.callMethod(it, method, nil, nil, s.Pos)
	if next.isBad(c) {
		return
	}
	if !c.isPrelude(next.t, "Option") {
		f.errf(s.Pos, "can't range over %s: its next method returns %s, not an Option", f.describe(o), c.ts(next.t))
		return
	}
	f.rangeLoopMatch(s, next)
}

func (f *fn) rangeLoopMatch(s *ast.RangeStmt, next *opd) {
	c := f.c
	loop := &hir.Loop{}
	f.jump(s.Label, true, func() {
		loop.Label = f.jumps[len(f.jumps)-1].hl
		loop.Body = f.block(func() {
			t := next.t.Named.Args[0]
			pat := &hir.VariantPat{Type: next.t, Variant: variantIndex(next.t, "Some")}
			f.push()
			switch {
			case t.Kind == types.Void:
			case s.Key == "" || s.Key == "_":
				pat.Args = []hir.Pat{&hir.WildPat{}}
			default:
				v := f.declare(s.Key, t, s.Pos)
				pat.Args = []hir.Pat{&hir.BindPat{Local: v.local, Mode: f.bindOwned(t)}}
			}
			b, term := f.stmtBlock(s.Body)
			f.pop()
			f.emit(&hir.ExprStmt{Pos: s.Pos, X: &hir.Match{T: ht(c.tVoid, s.Pos), X: next.x, ByMove: true, Exhaustive: true, Arms: []*hir.Arm{
				{Pat: pat, Body: f.stmtsExpr(b, term, s.Pos)},
				{Pat: &hir.WildPat{}, Body: f.never(s.Pos, &hir.Break{Label: loop.Label})},
			}}})
		})
	})
	f.emit(loop)
}

// ---- switch ----

func (f *fn) switchStmt(s *ast.SwitchStmt) bool {
	c := f.c
	term := false
	f.withInit(s.Init, func() {
		var tag *opd
		b := f.block(func() {
			if s.Tag != nil {
				o := f.expr(s.Tag, nil)
				if o.isBad(c) {
					tag = o
				} else if o = f.noRef(o); o.t != nil && !c.isCopy(o.t) {
					tag = f.source(o)
				} else {
					tag = f.hidden("tag", o)
				}
			}
			term = f.switchBody(s, tag)
		})
		f.emit(&hir.BlockStmt{Block: b})
	})
	return term
}

func (f *fn) switchBody(s *ast.SwitchStmt, tag *opd) bool {
	c := f.c
	type kase struct {
		cond hir.Expr
		pats []hir.Pat
		body *hir.Block
	}
	var cases []kase
	var def *hir.Block
	allTerm, hasDef := true, false
	byMatch := tag != nil && !tag.isBad(c) && (tag.t.IsInt() || tag.t.Kind == types.Enum)
	seen := map[string]bool{}
	j := f.jump(s.Label, false, func() {
		for _, cs := range s.Cases {
			k := kase{}
			for _, v := range cs.Values {
				if tag != nil && tag.isBad(c) {
					f.expr(v, nil)
					continue
				}
				if tag != nil && tag.t.Kind == types.Enum {
					if p := f.casePattern(v); p != nil {
						k.pats = append(k.pats, f.pattern(p, tag.t, matchSrc{ro: "a switch only looks at it"}))
						continue
					}
				}
				if tag == nil {
					o := f.cond(v, "case")
					if o.isBad(c) {
						continue
					}
					k.cond = f.or(k.cond, f.toValue(o), v.Position())
					continue
				}
				o := f.expr(v, tag.t)
				if o.isBad(c) {
					continue
				}
				if o.cv != nil {
					key := o.cv.ExactString()
					if seen[key] {
						f.errf(v.Position(), "%s is a case twice in this switch", exprString(v))
					}
					seen[key] = true
				}
				if o.cv != nil && tag.t.IsInt() {
					x, ok := f.constExpr(o, tag.t).(*hir.Const)
					if !ok {
						continue
					}
					k.pats = append(k.pats, &hir.ConstPat{Value: x})
				} else {
					byMatch = false
				}
				if eq := f.binaryOp(&ast.Binary{Pos: v.Position(), Op: "==", X: s.Tag, Y: v}, tag, o); !eq.isBad(c) {
					k.cond = f.or(k.cond, f.toValue(eq), v.Position())
				}
			}
			b, term := f.stmtBlock(cs.Body)
			allTerm = allTerm && term
			if cs.Default {
				if hasDef {
					f.errf(cs.Pos, "this switch has two defaults")
				}
				hasDef = true
				def = b
				continue
			}
			k.body = b
			cases = append(cases, k)
		}
	})
	if tag != nil && tag.isBad(c) {
		return hasDef && allTerm && !j.broken
	}
	out := &hir.Block{}
	if byMatch {
		m := &hir.Match{T: ht(c.tVoid, s.Pos), X: tag.x, Exhaustive: true}
		for _, k := range cases {
			var p hir.Pat = &hir.OrPat{Alts: k.pats}
			if len(k.pats) == 1 {
				p = k.pats[0]
			} else if len(k.pats) == 0 {
				continue
			}
			m.Arms = append(m.Arms, &hir.Arm{Pat: p, Body: f.stmtsExpr(k.body, false, s.Pos)})
		}
		if def == nil {
			def = &hir.Block{}
		}
		m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: f.stmtsExpr(def, false, s.Pos)})
		out.Stmts = []hir.Stmt{&hir.ExprStmt{X: m, Pos: s.Pos}}
	} else {
		rest := def
		for i := len(cases) - 1; i >= 0; i-- {
			if cases[i].cond != nil {
				rest = &hir.Block{Stmts: []hir.Stmt{&hir.IfStmt{Cond: cases[i].cond, Then: cases[i].body, Else: rest}}}
			}
		}
		if rest != nil {
			out = rest
		}
	}
	f.emit(&hir.BlockStmt{Block: out, Label: j.hl})
	return hasDef && allTerm && !j.broken
}

func (f *fn) or(x, y hir.Expr, pos ast.Pos) hir.Expr {
	if x == nil {
		return y
	}
	return &hir.Logic{T: ht(f.c.tBool, pos), X: x, Y: y}
}

// casePattern reads a case value of an enum switch as a pattern.
func (f *fn) casePattern(e ast.Expr) ast.Pattern {
	switch e := e.(type) {
	case *ast.Ident:
		if f.hasVar(e.Name) {
			return nil
		}
		return &ast.VariantPat{Pos: e.Pos, Name: e.Name}
	case *ast.Selector:
		if te := f.typeExpr(e.X); te != nil {
			return &ast.VariantPat{Pos: e.X.Position(), Enum: te, Name: e.Name}
		}
	case *ast.Call:
		p, ok := f.casePattern(e.Fun).(*ast.VariantPat)
		if !ok {
			return nil
		}
		for _, a := range e.Args {
			if id, ok := a.(*ast.Ident); ok {
				if id.Name != "_" {
					return nil
				}
				p.Args = append(p.Args, &ast.WildPat{Pos: id.Pos})
			} else if l, ok := a.(*ast.BasicLit); ok {
				p.Args = append(p.Args, &ast.LitPat{Pos: l.Pos, X: l})
			} else {
				return nil
			}
		}
		return p
	}
	return nil
}

// ---- select ----

// selectStmt builds an array of the runtime's rt_select_case, calls rt_select
// and branches on the index it returns. A received value lands in a zeroed slot
// that is read with PtrLoad and then forgotten.
func (f *fn) selectStmt(s *ast.SelectStmt) bool {
	c := f.c
	ptr, i32 := c.U.RawPtr(c.tByte), c.tI32
	if c.selectRT == nil {
		t, _ := c.U.NamedType(types.Struct, "rt_select_case")
		t.Named.Fields = []types.Field{{Name: "ch", Type: ptr}, {Name: "elem", Type: ptr}, {Name: "is_send", Type: i32}, {Name: "ok", Type: i32}}
		c.selectCase = t
		c.selectRT = &hir.Func{Sym: "rt_select", Extern: true, Pos: s.Pos, Result: c.tInt, Params: []*hir.Local{
			{Name: "cases", Type: c.U.RawPtr(t)}, {Name: "n", Type: c.tInt}, {Name: "has_default", Type: c.tBool}}}
		c.deps[c.selectRT] = []*hir.Func{}
	}
	pos := s.Pos
	term, hasDef, firstRecv := true, false, -1
	b := f.block(func() {
		cast := func(x hir.Expr) hir.Expr { return &hir.Conv{T: ht(ptr, pos), X: x} }
		addr := func(o *opd) hir.Expr {
			return cast(intr(c.U.RawPtr(o.t), pos, hir.PtrOfPlace, f.borrow(o, true)))
		}
		type kase struct {
			sc    *ast.SelectCase
			slot  *opd
			elem  *types.Type
			index int
		}
		var ks []*kase
		var def *ast.SelectCase
		var lits []hir.Expr
		for _, sc := range s.Cases {
			if sc.Default {
				def, hasDef = sc, true
				continue
			}
			o := f.expr(sc.Chan, nil)
			if o.isBad(c) {
				continue
			}
			ch := f.chanOf(o)
			if ch == nil {
				f.errf(sc.Pos, "%s is not a channel", f.describe(o))
				continue
			}
			ch = f.source(ch)
			k := &kase{sc: sc, elem: ch.t.Named.Args[0], index: len(ks)}
			if sc.Send {
				x := f.value(sc.Value, k.elem, "the value sent")
				if x.Type() == c.bad {
					continue
				}
				k.slot = f.hidden("send", val(x, k.elem, sc.Pos))
			} else {
				if firstRecv < 0 {
					firstRecv = k.index
				}
				k.slot = f.hidden("slot", val(&hir.Repeat{T: ht(k.elem, sc.Pos)}, k.elem, sc.Pos))
			}
			ks = append(ks, k)
			if ch.t.Named.Fields[0].Type.Kind != types.RawPtr {
				f.errf(sc.Pos, "the first field of the prelude's Chan must be a rawptr")
				continue
			}
			isSend := int64(0)
			if sc.Send {
				isSend = 1
			}
			var elem hir.Expr = &hir.Repeat{T: ht(ptr, pos)}
			if k.elem.Kind != types.Void {
				elem = addr(k.slot)
			}
			lits = append(lits, &hir.StructLit{T: ht(c.selectCase, pos), Fields: []hir.Expr{cast(f.take(f.field(ch, 0), "")), elem,
				&hir.Const{T: ht(i32, pos), V: isSend}, &hir.Const{T: ht(i32, pos), V: int64(0)}}})
		}
		at := c.U.Array(int64(len(lits)), c.selectCase)
		cases := f.hidden("cases", val(&hir.ArrayLit{T: ht(at, pos), Elems: lits}, at, pos))
		cp := c.U.RawPtr(c.selectCase)
		idx := f.hidden("idx", val(f.callHIR(pos, c.selectRT, &hir.Conv{T: ht(cp, pos), X: intr(c.U.RawPtr(at), pos, hir.PtrOfPlace, f.borrow(cases, true))},
			f.intConst(int64(len(lits)), pos), f.boolConst(def != nil, pos)), c.tInt, pos))
		if def == nil && firstRecv >= 0 { // cancelled: the first receive gives None
			f.emit(&hir.IfStmt{Cond: f.less(idx, f.intOpd(0, pos), pos), Then: &hir.Block{Stmts: []hir.Stmt{
				&hir.Assign{Place: idx.x, Value: f.intConst(int64(firstRecv), pos), Pos: pos}}}})
		}
		// Empty the slots, so that every one of them is unset after this point.
		recv := map[*kase]*opd{}
		for _, k := range ks {
			isIdx := &hir.Binary{T: ht(c.tBool, pos), Op: "==", X: f.take(idx, ""), Y: f.intConst(int64(k.index), pos)}
			forget := func() hir.Stmt {
				return &hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.Forget, f.take(k.slot, ""))}
			}
			if k.elem.Kind == types.Void {
				continue
			}
			if k.sc.Send {
				if !c.isCopy(k.elem) {
					f.emit(&hir.IfStmt{Cond: isIdx, Then: &hir.Block{Stmts: []hir.Stmt{forget()}}})
				}
				continue
			}
			ot := c.preludeType(pos, "Option", k.elem)
			if k.sc.Name != "" && k.sc.Name != "_" && ot != c.bad {
				ok := f.take(f.field(f.elem(cases, f.intConst(int64(k.index), pos), true, pos), 3), "")
				got := &hir.Logic{T: ht(c.tBool, pos), And: true, X: isIdx, Y: &hir.Binary{T: ht(c.tBool, pos), Op: "!=", X: ok, Y: &hir.Const{T: ht(i32, pos), V: int64(0)}}}
				load := intr(k.elem, pos, hir.PtrLoad, intr(c.U.RawPtr(k.elem), pos, hir.PtrOfPlace, f.borrow(k.slot, true)))
				recv[k] = f.hidden("got", val(&hir.If{T: ht(ot, pos), Cond: got,
					Then: &hir.EnumLit{T: ht(ot, pos), Variant: variantIndex(ot, "Some"), Args: []hir.Expr{load}},
					Else: &hir.EnumLit{T: ht(ot, pos), Variant: variantIndex(ot, "None")}}, ot, pos))
			} else if !c.isCopy(k.elem) {
				ok := f.take(f.field(f.elem(cases, f.intConst(int64(k.index), pos), true, pos), 3), "")
				got := &hir.Logic{T: ht(c.tBool, pos), And: true, X: isIdx, Y: &hir.Binary{T: ht(c.tBool, pos), Op: "!=", X: ok, Y: &hir.Const{T: ht(i32, pos), V: int64(0)}}}
				f.emit(&hir.IfStmt{Cond: got, Then: &hir.Block{Stmts: []hir.Stmt{&hir.ExprStmt{Pos: pos,
					X: intr(c.tVoid, pos, hir.DropAt, intr(c.U.RawPtr(k.elem), pos, hir.PtrOfPlace, f.borrow(k.slot, true)))}}}})
			}
			if !c.isCopy(k.elem) {
				f.emit(forget())
			}
		}
		m := &hir.Match{T: ht(c.tVoid, pos), X: idx.x, Exhaustive: true}
		j := f.jump(s.Label, false, func() {
			for _, k := range ks {
				t := false
				b := f.block(func() {
					if o := recv[k]; o != nil {
						f.let(k.sc.Name, f.take(o, ""), o, k.sc.Pos)
					} else if k.sc.Name != "" && k.sc.Name != "_" {
						f.declare(k.sc.Name, c.bad, k.sc.Pos)
					}
					t = f.stmts(k.sc.Body.Stmts)
				})
				term = term && t
				m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.ConstPat{Value: &hir.Const{T: ht(c.tInt, pos), V: int64(k.index)}}, Body: f.stmtsExpr(b, t, pos)})
			}
			var rest hir.Expr = f.void(pos).x
			if def != nil {
				b, t := f.stmtBlock(def.Body)
				term = term && t
				rest = f.stmtsExpr(b, t, pos)
			}
			m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: rest})
		})
		term = term && !j.broken && (hasDef || firstRecv >= 0)
		f.emit(&hir.BlockStmt{Block: &hir.Block{Stmts: []hir.Stmt{&hir.ExprStmt{X: m, Pos: pos}}}, Label: j.hl})
		if term {
			f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tNever, pos, hir.Panic, &hir.Const{T: ht(c.U.Ref(c.tString), pos), V: "unreachable"})})
		}
	})
	f.emit(&hir.BlockStmt{Block: b})
	return term
}

// hoistIndex binds the impure indices of a place to hidden locals.
func (f *fn) hoistIndex(e hir.Expr, pos ast.Pos) hir.Expr {
	switch e := e.(type) {
	case *hir.Field:
		x := *e
		x.X = f.hoistIndex(e.X, pos)
		return &x
	case *hir.Deref:
		x := *e
		x.X = f.hoistIndex(e.X, pos)
		return &x
	case *hir.Index:
		x := *e
		x.X = f.hoistIndex(e.X, pos)
		if !pure(e.I) {
			x.I = f.toValue(f.hidden("i", val(e.I, e.I.Type(), pos)))
		}
		return &x
	}
	return e
}
