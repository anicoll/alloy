package check

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// Func literals that leave out types: func(x) => x * 2 and func(x) { .. }. The
// parameter types come from the place the literal is used in. Where that is a
// generic call, it is checked after the other arguments have bound what they
// can, and its result binds the rest.

// funcWant is what is known about the func value a literal should be. Unknown
// types are nil.
type funcWant struct {
	params []*types.Type // as in types.Type.Elems
	result *types.Type
}

// arrow is the body of func(x) => expr.
type arrow struct{ x ast.Expr }

func (a *arrow) Position() ast.Pos { return a.x.Position() }

// openParam reports whether p has a name but no type. The parser reads the x of
// func(x) { .. } as a type.
func (f *fn) openParam(p *ast.Param) (string, bool) {
	if p.Type == nil {
		return p.Name, true
	}
	if nt, ok := p.Type.(*ast.NamedType); ok && p.Name == "" && nt.Pkg == "" && nt.Args == nil && !p.Variadic && !f.c.isTypeName(&f.tscope, nt.Name) {
		return nt.Name, true
	}
	return "", false
}

// openLit reports whether e needs types from its surroundings.
func (f *fn) openLit(e *ast.FuncLit) bool {
	if e.Expr != nil {
		return true
	}
	for i := range e.Type.Params {
		if _, open := f.openParam(&e.Type.Params[i]); open {
			return true
		}
	}
	return false
}

// litParams returns the parameters of e with the types that want gives to the
// open ones.
func (f *fn) litParams(e *ast.FuncLit, want *funcWant) ([]ast.Param, []*types.Type) {
	c := f.c
	params := append([]ast.Param{}, e.Type.Params...)
	lowered := make([]*types.Type, len(params))
	told := false
	for i := range params {
		p := &params[i]
		name, open := f.openParam(p)
		if !open {
			continue
		}
		p.Name, p.Type = name, nil
		lowered[i] = c.bad
		switch {
		case want != nil && len(want.params) != len(params):
			if !told {
				f.errf(e.Pos, "this func takes %s, but one with %d is needed here", plural(len(params), "argument"), len(want.params))
			}
			told = true
		case want == nil || want.params[i] == nil:
			if !told {
				f.errf(p.Pos, "the type of %s isn't known here", name).Help = "write it: func(" + name + " T)"
			}
			told = true
		case p.Mode == ast.ModeBorrow:
			lowered[i] = want.params[i]
		default:
			t := want.params[i]
			if t.Kind == types.Ref {
				t = t.Elem
			}
			lowered[i] = c.lowerParam(p.Mode, t)
		}
	}
	return params, lowered
}

// funcWant is what is known about parameter type pt of a generic function.
func (c *checker) funcWant(s *tscope, pt ast.TypeExpr, tps map[string]bool, env map[string]*types.Type) *funcWant {
	ft, ok := pt.(*ast.FuncType)
	if !ok {
		return nil
	}
	w := &funcWant{params: make([]*types.Type, len(ft.Params))}
	for i, p := range ft.Params {
		if !c.unresolved(p.Type, tps, env) {
			w.params[i] = c.lowerParam(p.Mode, c.resolve(s, p.Type))
		}
	}
	if !c.unresolved(ft.Result, tps, env) {
		w.result = c.resolve(s, ft.Result)
	}
	return w
}

// firstReturn checks a return of a func literal whose result type isn't known
// yet, and settles it.
func (f *fn) firstReturn(s *ast.ReturnStmt) {
	c := f.c
	settle := func(t *types.Type) { f.result, f.infers = t, false }
	if len(s.Values) == 0 {
		settle(c.tVoid)
		f.emit(&hir.Return{Pos: s.Pos})
		return
	}
	var o *opd
	if len(s.Values) > 1 {
		o = f.tuple(s.Values, nil, s.Pos)
	} else {
		o = f.expr(s.Values[0], nil)
	}
	switch {
	case o.isBad(c):
		settle(c.bad)
		return
	case o.t == c.tNever:
		f.emitOK(s.Pos, o)
		return
	case o.t != nil && o.t.Kind == types.Void:
		settle(c.tVoid)
		f.emitOK(s.Pos, o)
		f.emit(&hir.Return{Pos: s.Pos})
		return
	}
	t := f.typeOf(o)
	for t.Kind == types.Ref {
		t = t.Elem
	}
	settle(t)
	f.returnValue(o, s.Pos)
}
