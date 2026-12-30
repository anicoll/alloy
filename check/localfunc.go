package check

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Named functions inside functions: func fib(n int) int { .. fib(n-1) .. }. One
// is compiled like a declared function that takes the variables it uses from
// outside as extra parameters, and every call passes them. So there is no func
// value, calls are direct, and the borrow of an outer variable lasts only as
// long as a call. Which variables these are is learnt in one pass over the
// enclosing function and used by calls inside the body in the next one.

type localFunc struct {
	g      *fn         // the body
	outer  []*variable // the captured variables of the enclosing function, in order
	params []*types.Type
}

func (f *fn) funcStmt(s *ast.FuncStmt) {
	c := f.c
	if o := f.scope.vars[s.Name]; o != nil && s.Name != "_" {
		o.noUse = true
		f.errf(s.Pos, "%s is already declared in this block", s.Name)
	}
	if s.Name == "init" || s.Name == "main" {
		f.errf(s.Pos, "a function inside a function can't be named %s", s.Name)
	}
	lf := &localFunc{}
	g := &fn{c: c, tscope: f.tscope, info: f.info, note: f.note, parent: f, lit: s.Lit,
		caps: map[*variable]*variable{}, hf: &hir.Func{Sym: f.subSym(s.Name), Pos: s.Pos}}
	lf.g, g.named = g, lf
	g.result = c.resolve(&f.tscope, s.Lit.Type.Result)
	g.hf.Result = g.result
	bad := g.result == c.bad
	for _, p := range s.Lit.Type.Params {
		if r, ok := p.Type.(*ast.RefType); ok && !f.pkgStd() {
			c.errf(r.Pos, "a parameter borrows already: write %s %s", p.Name, typeString(r.Elem))
		}
		t := c.lowerParam(p.Mode, c.resolve(&f.tscope, p.Type))
		bad = bad || t == c.bad
		lf.params = append(lf.params, t)
	}
	t := c.bad
	if !bad {
		t = c.U.Func(lf.params, g.result)
	}
	v := f.declare(s.Name, t, s.Pos)
	v.lf = lf
	for _, k := range f.info.localCaps[s.Lit] {
		if o := f.declared(k); o != nil {
			g.capture(f.reach(o, s.Pos), s.Pos)
		}
	}
	g.runBody(s.Lit.Type.Params, lf.params, s.Lit.Body, nil)
	var now []capKey
	for _, o := range lf.outer {
		now = append(now, capKey{pos: o.pos, name: o.name})
	}
	old := f.info.localCaps[s.Lit]
	same := len(old) == len(now)
	for i := range now {
		same = same && old[i] == now[i]
	}
	if !same {
		f.info.localCaps[s.Lit] = now
		f.info.again = true
	}
	g.hf.Params = append(g.hf.Captures, g.hf.Params...)
	g.hf.Captures = nil
}

// localFunc is the local function that name means here, if it means one.
func (f *fn) localFunc(name string) *variable {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if v := s.vars[name]; v != nil {
				if v.lf == nil {
					return nil
				}
				return v
			}
			if s.konst[name] != nil {
				return nil
			}
		}
	}
	return nil
}

// declared is the variable that k names, in this function or one around it. It
// may be shadowed here: a local function called here still reaches it.
func (f *fn) declared(k capKey) *variable {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if v := s.vars[k.name]; v != nil && v.pos == k.pos && v.lf == nil {
				return v
			}
		}
	}
	return nil
}

// reach is the variable v of an enclosing function, captured down to f.
func (f *fn) reach(v *variable, pos ast.Pos) *variable {
	if v.fn == f {
		return v
	}
	return f.capture(f.parent.reach(v, pos), pos)
}

func (f *fn) callLocal(v *variable, args []arg, pos ast.Pos) *opd {
	c, lf := f.c, v.lf
	inside := false
	for g := f; g != nil; g = g.parent {
		inside = inside || g == lf.g
	}
	v.used = v.used || !inside
	if len(args) != len(lf.params) || v.t == c.bad {
		f.quietly(func() {
			for i := range args {
				f.argOpd(&args[i], nil)
			}
		})
		if v.t == c.bad {
			return c.badOpd(pos)
		}
		return f.bad(pos, "%s takes %s, got %d", v.name, plural(len(lf.params), "argument"), len(args))
	}
	if n := len(args); n > 0 && args[n-1].spread {
		return f.bad(pos, "%s is not variadic, so ... can't be used", v.name)
	}
	call := &hir.Call{T: ht(lf.g.result, pos), Fn: f.dep(lf.g.hf)}
	for _, o := range lf.outer {
		w := lf.g.caps[o]
		x := f.varOpd(f.reach(o, pos), pos)
		if o.t == c.bad {
			return c.badOpd(pos)
		}
		t := w.local.Type
		base := t
		if base.Kind == types.Ref {
			base = base.Elem
		}
		if f.inGo && base.Kind == types.Func {
			f.shareFunc(x, pos)
		}
		if w.byRef {
			call.Args = append(call.Args, f.borrow(x, t.Mut))
		} else {
			call.Args = append(call.Args, f.use(x, t, "a capture"))
		}
	}
	for i := range args {
		t := lf.params[i]
		x := f.use(f.argOpd(&args[i], t), t, "argument "+itoa(i+1)+" of "+v.name)
		if x.Type() == c.bad {
			call.T.Ty = c.bad
		}
		call.Args = append(call.Args, x)
	}
	return val(call, call.T.Ty, pos)
}

// localValue is a local function used as a func value: a closure that calls it.
func (f *fn) localValue(v *variable, pos ast.Pos) *opd {
	if v.t == f.c.bad {
		return f.c.badOpd(pos)
	}
	key := capKey{pos: pos, name: v.name}
	lit := f.info.wraps[key]
	if lit == nil {
		call := &ast.Call{Pos: pos, Fun: &ast.Ident{Pos: pos, Name: v.name}}
		lit = &ast.FuncLit{Pos: pos, Type: &ast.FuncType{Pos: pos}, Expr: call}
		for i, p := range v.lf.g.lit.Type.Params {
			name := "$" + itoa(i)
			lit.Type.Params = append(lit.Type.Params, ast.Param{Pos: pos, Name: name})
			var a ast.Expr = &ast.Ident{Pos: pos, Name: name}
			if p.Mode == ast.ModeOwn {
				a = &ast.Call{Pos: pos, Fun: &ast.Ident{Pos: pos, Name: "move"}, Args: []ast.Expr{a}}
			}
			call.Args = append(call.Args, a)
		}
		f.info.wraps[key] = lit
	}
	return f.closureAs(lit, &funcWant{v.lf.params, v.lf.g.result})
}
