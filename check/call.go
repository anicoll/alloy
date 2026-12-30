package check

import (
	"fmt"
	"go/constant"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// arg is an argument: written in the source, or already checked.
type arg struct {
	e      ast.Expr
	o      *opd
	spread bool  // written x...
	pack   []arg // the arguments that make up a variadic parameter
	at     ast.Pos
}

func (a arg) pos() ast.Pos {
	if a.pack != nil {
		return a.at
	}
	if a.o != nil {
		return a.o.pos
	}
	return a.e.Position()
}

func argsOf(es []ast.Expr) []arg {
	as := make([]arg, len(es))
	for i, e := range es {
		as[i].e = e
	}
	return as
}

func (f *fn) argOpd(a *arg, want *types.Type) *opd {
	if a.o == nil && a.pack != nil {
		a.o = f.packList(a, want)
	}
	if a.o == nil {
		a.o = f.expr(a.e, want)
	}
	return a.o
}

// funcRef returns the declared function an expression names.
func (f *fn) funcRef(e ast.Expr) (*funcObj, bool) {
	switch e := e.(type) {
	case *ast.Ident:
		if f.pkg == nil || f.hasVar(e.Name) {
			return nil, false
		}
		if o, ok := f.pkg.objs[e.Name]; ok {
			fo, ok := o.(*funcObj)
			return fo, ok
		}
		if strings.HasPrefix(e.Name, "__") && !f.pkg.std() {
			return nil, false
		}
		fo, ok := f.c.prelude.objs[e.Name].(*funcObj)
		if ok && strings.HasPrefix(e.Name, "rt_") && !f.pkg.std() {
			return nil, false
		}
		return fo, ok
	case *ast.Selector:
		if im := f.importOf(e.X); im != nil && reachable(f.pkg, e.Name) {
			fo, ok := im.pkg.objs[e.Name].(*funcObj)
			if ok && !f.c.callable(f.pkg, fo) {
				return nil, false // selector reports it
			}
			return fo, ok
		}
	}
	return nil, false
}

func (f *fn) typeArgs(es []ast.Expr) ([]*types.Type, bool) {
	var ts []*types.Type
	for _, e := range es {
		te := f.typeExpr(e)
		if te == nil {
			f.errf(e.Position(), "%s is not a type", exprString(e))
			return nil, false
		}
		t := f.c.resolve(&f.tscope, te)
		if t == f.c.bad {
			return nil, false
		}
		ts = append(ts, t)
	}
	return ts, true
}

func (f *fn) call(e *ast.Call, want *types.Type) *opd {
	c := f.c
	args := argsOf(e.Args)
	fun := e.Fun
	if e.Spread && len(args) > 0 {
		args[len(args)-1].spread = true
		if id, ok := fun.(*ast.Ident); ok && builtins[id.Name] != nil && id.Name != "append" && !f.hasVar(id.Name) {
			return f.bad(e.Pos, "... only works in append and variadic functions")
		}
	}
	if ix, ok := fun.(*ast.Index); ok {
		if fo, _ := f.funcRef(ix.X); fo != nil {
			targs, ok := f.typeArgs(ix.Args)
			if !ok {
				return c.badOpd(e.Pos)
			}
			return f.callFunc(fo, nil, nil, args, targs, want, e.Pos)
		}
		switch x := ix.X.(type) {
		case *ast.Ident:
			if b := f.builtinFor(x.Name); b != nil {
				targs, ok := f.typeArgs(ix.Args)
				if !ok {
					return c.badOpd(e.Pos)
				}
				return b(f, &bcall{name: x.Name, targs: targs, args: args, want: want, pos: x.Pos})
			}
		case *ast.Selector:
			if f.importOf(x.X) == nil && f.typeExpr(x.X) == nil {
				o := f.expr(x.X, nil)
				if o.isBad(c) {
					return o
				}
				if m, _, _ := f.findMethod(o, x.Name); m != nil {
					targs, ok := f.typeArgs(ix.Args)
					if !ok {
						return c.badOpd(e.Pos)
					}
					return f.callMethodT(o, x.Name, args, targs, want, x.Pos)
				}
			}
		}
	}
	if id, ok := fun.(*ast.Ident); ok && !f.hasVar(id.Name) {
		if t, i := f.variantIn(want, id.Name); t != nil {
			return f.variant(t, i, e.Args, e.Fun.Position())
		}
	}
	if id, ok := fun.(*ast.Ident); ok {
		if v := f.localFunc(id.Name); v != nil {
			return f.callLocal(v, args, id.Pos)
		}
	}
	if fo, _ := f.funcRef(fun); fo != nil {
		if r, ok := f.foldStringsIndex(fo, args, fun.Position()); ok {
			return r
		}
		return f.callFunc(fo, nil, nil, args, nil, want, fun.Position())
	}
	switch fun := fun.(type) {
	case *ast.Ident:
		if f.hasVar(fun.Name) {
			break
		}
		if b := f.builtinFor(fun.Name); b != nil {
			return b(f, &bcall{name: fun.Name, args: args, want: want, pos: fun.Pos, spread: e.Spread})
		}
		if en := c.preludeVariant(fun.Name); en != nil {
			return f.inferVariant(en, fun.Name, e.Args, want, fun.Pos)
		}
		if f.isVariantName(fun) {
			f.quietly(func() {
				for i := range args {
					f.argOpd(&args[i], nil)
				}
			})
			return f.bad(fun.Pos, "undefined: %s", fun.Name).help(f, "write "+c.enumWith(f.pkg, fun.Name).d.Name+"."+fun.Name+"(..)")
		}
	case *ast.Selector:
		if im := f.importOf(fun.X); im != nil {
			if im.pkg.path == "fmt" && im.pkg.kind == pkgStd {
				if _, ok := fmtFuncs[fun.Name]; ok {
					return f.fmtCall(fun.Name, args, fun.X.Position())
				}
			}
			if im.pkg.path == "log" && im.pkg.kind == pkgStd && isLogCall(fun.Name) {
				return f.logCall(fun.Name, args, fun.X.Position())
			}
			break
		}
		if o, ok := f.enumRef(fun.X, fun.Name, e.Args, want, fun.X.Position()); ok {
			return o
		}
		if r, ok := f.mapListCall(fun.X, fun.Name, args, fun.Pos); ok {
			return r
		}
		o := f.expr(fun.X, nil)
		c.noteDot(fun.Pos, o.t)
		if o.isBad(c) {
			f.quietly(func() {
				for i := range args {
					f.argOpd(&args[i], nil)
				}
			})
			return o
		}
		if r, ok := f.testingCall(o, fun.Name, args, fun.Pos); ok {
			return r
		}
		return f.callMethod(o, fun.Name, args, want, fun.Pos)
	}
	if te := f.typeExpr(fun); te != nil {
		return f.conversion(te, args, fun.Position())
	}
	o := f.expr(fun, nil)
	if o.isBad(c) {
		f.quietly(func() {
			for i := range args {
				f.argOpd(&args[i], nil)
			}
		})
		return o
	}
	return f.callValue(o, args, e.Pos)
}

// foldStringsIndex folds a call to the std strings.Index on two constant
// string arguments to the byte index, as an ordinary value: a call is never a
// constant, so nothing the program may or may not do changes. It gives matching the std
// implementation (__find with from 0): the first index of sub in s, 0 for
// an empty sub, -1 when absent. It keys on the resolved function's origin
// package, never on the written import name, so a user package's own Index
// never folds. ok is false when the call isn't that Index or an argument
// isn't a constant string; the arguments are still checked and cached for
// the ordinary call path.
func (f *fn) foldStringsIndex(fo *funcObj, args []arg, pos ast.Pos) (*opd, bool) {
	if fo.pkg == nil || fo.pkg.kind != pkgStd || fo.pkg.path != "strings" || fo.d == nil || fo.d.Name != "Index" || len(args) != 2 {
		return nil, false
	}
	for i := range args {
		if args[i].spread || args[i].pack != nil {
			return nil, false
		}
	}
	var ss [2]string
	for i := range args {
		o := f.argOpd(&args[i], f.c.tString)
		s, ok := constStringValue(o)
		if o.isBad(f.c) || !ok {
			return nil, false
		}
		ss[i] = s
	}
	f.c.noteFunc(fo, pos)
	k := &hir.Const{T: ht(f.c.tInt, pos), V: int64(strings.Index(ss[0], ss[1])), Folded: true}
	return val(k, f.c.tInt, pos), true
}

// callValue calls a func value.
func (f *fn) callValue(o *opd, args []arg, pos ast.Pos) *opd {
	name := o.text()
	for o.t != nil && o.t.Kind != types.Func && f.canDeref(o.t) {
		o = f.deref(o)
	}
	if o.t == nil || o.t.Kind != types.Func {
		return f.bad(pos, "%s is not a function", f.describe(o))
	}
	t := o.t
	if len(args) > 0 && args[len(args)-1].spread {
		return f.bad(pos, "... only works in append and variadic functions, not func values")
	}
	if len(args) != len(t.Elems) {
		return f.bad(pos, "%s takes %s, got %d", name, plural(len(t.Elems), "argument"), len(args))
	}
	call := &hir.Call{T: ht(t.Result, pos), Ptr: f.borrow(o, false)}
	argOps := make([]*opd, len(args))
	for i := range args {
		a := f.argOpd(&args[i], t.Elems[i])
		argOps[i] = a
		call.Args = append(call.Args, f.use(a, t.Elems[i], "argument "+itoa(i+1)+" of "+name))
	}
	if pi, ok := f.sourceIndex(o); ok {
		// Calling a func value that is exactly a parameter: the unknown
		// is explained by that parameter, so a caller that supplied a
		// literal for it does not inherit it (see funcUses).
		f.c.seedIndirectParam(f.hf, pi)
	} else if tgt := f.directTarget(o); tgt != nil && len(tgt.Params) == len(t.Elems) {
		// Calling a value that unwraps to a known function: record the
		// arguments like a direct call, so a forwarded caller parameter
		// is not hidden by literal-only recorded calls to it.
		for i, a := range argOps {
			f.recordCallArg(tgt, i, a)
		}
	} else if loc := varLocal(o); loc != nil {
		// A local func value: its target is known once the body is
		// complete. Pend the call for funcUses to resolve and record.
		p := pendCall{from: f.hf, local: loc, lit: make([]bool, len(args)), litFn: make([]*hir.Func, len(args)), param: make([]int, len(args))}
		for i, a := range argOps {
			p.param[i] = -1
			if pj, ok := f.sourceIndex(a); ok {
				p.param[i] = pj
				if typeMayCall(a.t) {
					p.anyParamCall = true
				}
			}
			p.lit[i] = f.isLiteralFunc(a)
			if p.lit[i] {
				p.litFn[i] = f.directTarget(a)
			}
		}
		f.c.pend = append(f.c.pend, p)
	} else if !f.isLiteralFunc(o) {
		// A func value from a field, a local holding an unknown func, or
		// anything else whose body funcUses did not walk through a dep
		// edge here: opaque, and never explained by a parameter.
		f.c.seedIndirectRest(f.hf)
	} else {
		// A literal-ish func value we cannot resolve (a capture): a
		// forwarded caller parameter escapes recording here.
		for _, a := range argOps {
			if _, ok := f.sourceIndex(a); ok && typeMayCall(a.t) {
				f.c.seedIndirectRest(f.hf)
				break
			}
		}
	}
	if o.clo == cloMut && f.parent != nil && o.v != nil && f.isCapture(o.v) {
		f.mutates = true
	}
	return val(call, t.Result, pos)
}

// ---- methods ----

// findMethod looks for a method through borrows, boxes and shared handles, and
// returns the receiver it applies to. fail says why a method didn't fit.
func (f *fn) findMethod(o *opd, name string) (*methodHit, *opd, string) {
	c := f.c
	fail := ""
	if o.t == nil {
		x := f.toValue(o)
		n := o.name
		o = val(x, x.Type(), o.pos)
		o.name = n
	}
	for o != nil && o.t != c.bad {
		if o.t.Kind != types.Ref {
			for _, t := range []*types.Type{o.t, c.base(o.t)} {
				h := c.method(t, name)
				if h.obj != nil {
					r := *o
					r.t = t
					return h, &r, ""
				}
				fail = orDefault(fail, h.fail)
			}
			if h, r := f.promotedMethod(o, name); h != nil {
				if h.obj == nil {
					return nil, nil, h.fail
				}
				return h, r, ""
			}
		}
		if c.isPrelude(o.t, "__Window") {
			o = f.windowList(o)
			continue
		}
		if !f.canDeref(o.t) {
			break
		}
		if c.isPrelude(o.t, "Shared") && name == "get" {
			break
		}
		o = f.deref(o)
	}
	return nil, nil, fail
}

func (f *fn) callMethod(o *opd, name string, args []arg, want *types.Type, pos ast.Pos) *opd {
	return f.callMethodT(o, name, args, nil, want, pos)
}

// resizing lists methods that change the length of a list, which a borrowed
// window doesn't own.
var resizing = map[string]bool{"append": true, "extend": true, "pop": true, "remove": true, "insert": true, "clear": true, "truncate": true, "reserve": true}

func (f *fn) callMethodT(o *opd, name string, args []arg, targs []*types.Type, want *types.Type, pos ast.Pos) *opd {
	c := f.c
	if o.isBad(c) {
		return o
	}
	h, recv, fail := f.findMethod(o, name)
	if h != nil {
		c.noteFunc(h.obj, pos)
	}
	if h == nil {
		// A constant string receiver clones to itself: cloning a constant
		// is its text, including a window over a constant base with
		// constant in-range bounds. Checked before an untyped receiver is
		// materialised below, which would drop its cv and allocate.
		if name == "clone" && len(args) == 0 {
			if s, ok := constStringValue(o); ok {
				return val(&hir.Const{T: ht(c.tString, pos), V: s, Folded: o.cv == nil}, c.tString, pos)
			}
		}
		if o.t == nil {
			x := f.toValue(o)
			n := o.name
			o = val(x, x.Type(), o.pos)
			o.name = n
		}
		if name == "clone" && len(args) == 0 {
			o = f.noRef(o)
			if c.isPrelude(o.t, "__Window") {
				o = f.windowList(o)
			}
			return f.cloneOf(o, pos)
		}
		if r := f.findField(o, name, pos); r != nil {
			if r.isBad(c) {
				return r
			}
			return f.callValue(r, args, pos)
		}
		if fail != "" {
			return f.bad(pos, "%s", fail)
		}
		return f.noMember(o, name, pos)
	}
	// Every type has a clone, so a type's own is as public as the type.
	if name != "clone" && !f.visible(h.obj.pkg.prefix, name) && (h.obj.pkg != c.prelude || strings.HasPrefix(name, "__")) {
		return f.bad(pos, "%s has no method %s that can be used here: it is not exported", c.ts(recv.t), name)
	}
	if name == "drop" && len(args) == 0 && recv.t.Named != nil && !f.pkgStd() {
		// It runs again when the value dies, and for a std type frees twice.
		return f.bad(pos, "drop can't be called: it runs by itself when %s dies", o.text()).
			help(f, "end the value early by moving it into a smaller scope: { _ = move("+orDefault(o.name, "x")+") }")
	}
	recv.pos = o.pos
	recv.tempOK = true
	recv.recast = false
	if h.obj.d.Recv.Mode == ast.ModeMut {
		if resizing[name] && (o.window || recv.window) {
			return f.bad(pos, "can't %s to %s: a window xs[a:b] borrows its elements and can't change length", name, o.text()).
				help(f, "clone it into a list of its own first: .clone()")
		}
		if recv.place && recv.ro != "" && !recv.isBad(c) {
			r := f.bad(pos, "can't call %s.%s: it changes %s, but %s", o.text(), name, o.text(), recv.ro)
			if strings.Contains(recv.ro, "parameter") {
				r.help(f, "declare the parameter with mut, or work on a clone")
			} else if strings.Contains(recv.ro, "borrow") {
				r.help(f, "change it in the place that owns it, or work on a .clone()")
			}
			return r
		}
	}
	return f.callFunc(h.obj, h.env, recv, args, targs, want, pos)
}

// preludeCall calls a prelude function the desugaring relies on.
func (f *fn) preludeCall(pos ast.Pos, name string, args ...*opd) *opd {
	fo, ok := f.c.prelude.objs[name].(*funcObj)
	if !ok {
		return f.bad(pos, "the prelude has no function %s", name)
	}
	as := make([]arg, len(args))
	for i, o := range args {
		as[i].o = o
	}
	return f.callFunc(fo, nil, nil, as, nil, nil, pos)
}

// ---- calls of declared functions ----

// callFunc checks a call: infers the type arguments, instantiates, and passes
// every argument the way its parameter wants it.
func (f *fn) callFunc(fo *funcObj, env0 map[string]*types.Type, recv *opd, args []arg, targs []*types.Type, want *types.Type, pos ast.Pos) *opd {
	c := f.c
	name := fo.d.Name
	if r := f.inConst(); r != nil {
		return r
	}
	f.warnDeprecated(fo, pos)
	c.noteFunc(fo, pos)
	spread := len(args) > 0 && args[len(args)-1].spread
	if n := len(fo.params) - 1; n >= 0 && fo.params[n].Variadic {
		if spread && len(args) != n+1 {
			return f.bad(pos, "%s: x... must be the only variadic argument", name)
		}
		if !spread && len(args) >= n {
			args = append(args[:n:n], arg{pack: append([]arg{}, args[n:]...), at: pos})
		}
	} else if spread {
		return f.bad(pos, "%s is not variadic, so ... can't be used", name)
	}
	if len(args) != len(fo.params) {
		f.quietly(func() {
			for i := range args {
				f.argOpd(&args[i], nil)
			}
		})
		r := f.bad(pos, "%s takes %s, got %d", name, plural(len(fo.params), "argument"), len(args))
		var ps []string
		for _, p := range fo.d.Params {
			ps = append(ps, strings.TrimSpace(p.Name+" "+[]string{"", "mut ", "own "}[p.Mode]+typeString(p.Type)))
		}
		return r.help(f, "it is declared as "+name+"("+strings.Join(ps, ", ")+")")
	}
	env := map[string]*types.Type{}
	for k, v := range env0 {
		env[k] = v
	}
	if len(targs) > 0 {
		var free []string
		for _, tp := range fo.tparams {
			if env[tp.name] == nil && !strings.HasPrefix(tp.name, "$") {
				free = append(free, tp.name)
			}
		}
		if len(targs) > len(free) {
			return f.bad(pos, "%s takes %s, got %d", name, plural(len(free), "type argument"), len(targs))
		}
		for i, t := range targs {
			env[free[i]] = t
		}
	}
	if !f.infer(fo, env, args, want, pos) {
		return c.badOpd(pos)
	}
	s := &tscope{pkg: fo.pkg, file: fo.file, env: env}
	for _, tp := range fo.tparams {
		if why := c.satisfies(env[tp.name], tp.con, s); why != "" {
			if typeString(tp.con) == "__owned" {
				return f.bad(pos, "%s can't return a %s: %s", name, c.ts(env[tp.name]), why)
			}
			return f.bad(pos, "%s can't be used here, %s needs a type that is %s: %s", c.ts(env[tp.name]), name, typeString(tp.con), why)
		}
	}
	c.checkJSONCall(fo, env, pos)
	in := c.instantiate(fo, env, pos)
	if fo.bad || in.result == c.bad {
		return c.badOpd(pos)
	}
	if fo.pkg == c.prelude && (name == "__drain_take" || name == "next" && recv != nil && c.isPrelude(recv.t, "__Chunks")) {
		in.hf.Detached = true
	}
	call := &hir.Call{T: ht(in.result, pos), Fn: f.dep(in.hf)}
	ps := in.params
	pass := func(o *opd, i int, what string) {
		p := ps[i]
		f.recordCallArg(in.hf, i, o)
		if typeMayCall(p) && calleeTerminal(fo) {
			// A callable handed to a terminal: the terminal may call
			// it where funcUses cannot see (os.Walk calls its
			// callback, http.Server.ListenAndServe serves the
			// server's handler), so this function is opaque there
			// too. Exactly a parameter of this function, it is
			// explained by that parameter, so a caller that supplied
			// a literal for it does not inherit the unknown. Anything
			// else that is not a literal func value — an alias local
			// of a parameter, a func from a field, an index, a match
			// binding, or a composite literal — is opaque outright:
			// no parameter explains it, and the literal's body is
			// never walked here. A literal func value (a func
			// literal, a named function, or a local holding one)
			// passes instead: its body funcUses walks through a dep
			// edge. A non-terminal callee that calls a func value it
			// was given is opaque itself, which reaches this
			// function through the call edge without a seed here.
			if pi, ok := f.sourceIndex(o); ok {
				c.seedIndirectParam(f.hf, pi)
			} else if !f.isLiteralFunc(o) {
				c.seedIndirectRest(f.hf)
			}
		}
		x := f.use(o, p, what)
		if x.Type() == c.bad {
			call.T.Ty = c.bad
		}
		f.trackFunc(o, p, paramRef{in.hf, i})
		call.Args = append(call.Args, x)
	}
	first := 0
	if recv != nil {
		pass(recv, 0, "the receiver of "+name)
		first = 1
	}
	for i := range args {
		what := "argument " + itoa(i+1) + " of " + name
		pass(f.argOpd(&args[i], ps[first+i]), first+i, what)
	}
	if call.T.Ty == c.bad {
		return c.badOpd(pos)
	}
	if !f.pkgStd() && (listOfFuncs(in.result) || holdsRef(in.result) && c.fills(fo)) {
		return f.bad(pos, "%s would return %s, and a list can't hold borrows", name, c.ts(in.result)).
			help(f, "return owned values from the function you pass, for example with .clone()")
	}
	if fo.pkg.path == "os" && fo.pkg.kind == pkgStd && name == "Exit" && !f.pkgStd() {
		return f.neverReturns(val(call, in.result, pos), pos)
	}
	return val(call, in.result, pos)
}

func (f *fn) pkgStd() bool { return f.pkg == nil || f.pkg.std() }

// listOfFuncs reports a list of values with a func in them that may borrow.
func listOfFuncs(t *types.Type) bool {
	return (t.Kind == types.List || t.Kind == types.Array) && t.Elem.Kind != types.Func && holdsFunc(t.Elem)
}

func holdsFunc(t *types.Type) bool {
	switch t.Kind {
	case types.Func:
		return true
	case types.Array, types.List, types.Box:
		return holdsFunc(t.Elem)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, holdsFunc)
	case types.Struct, types.Enum:
		return slices.ContainsFunc(t.Named.Args, holdsFunc)
	}
	return false
}

// calleeTerminal reports whether fo is a function funcUses cannot see
// through: a std or prelude function with a "Uses:" line, or a declared
// extern of the program's own.
func calleeTerminal(fo *funcObj) bool {
	if fo == nil || fo.d == nil || fo.pkg == nil {
		return false
	}
	if fo.d.Extern && fo.pkg.kind == pkgUser {
		return true
	}
	if fo.pkg.kind == pkgUser {
		return false
	}
	_, ok := usesNote(fo.d.Doc)
	return ok
}

// sourceIndex is paramIndex, and for a capture its index numbered after the
// parameters: what a closure does with it is explained by where the closure was
// made.
func (f *fn) sourceIndex(o *opd) (int, bool) {
	if o == nil || f.hf == nil {
		return 0, false
	}
	return sourceOf(f.hf, o.x)
}

// paramIndex returns the index in f.hf.Params of the parameter o is exactly,
// through borrows and derefs, if any.
func (f *fn) paramIndex(o *opd) (int, bool) {
	if o == nil || f.hf == nil {
		return 0, false
	}
	x := o.x
	for {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		default:
			goto done
		}
	}
done:
	v, ok := x.(*hir.Var)
	if !ok || v == nil || v.Local == nil {
		return 0, false
	}
	for i, p := range f.hf.Params {
		if p == v.Local {
			return i, true
		}
	}
	return 0, false
}

// isLiteralFunc reports whether o is a func value whose body is written in
// this program and was walked through a dep edge where it was made: a func
// literal or named function used as a value (a FuncRef or Closure), or a
// local holding one (cloPure or cloMut, which parameter and capture-of-
// parameter values never carry). A parameter forwarded as-is is not one.
func (f *fn) isLiteralFunc(o *opd) bool {
	if o == nil || o.isBad(f.c) {
		return false
	}
	x := o.x
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.BlockExpr:
			if len(e.Block.Stmts) > 0 || e.Value == nil {
				x = nil
				break
			}
			x = e.Value
		default:
			goto done
		}
	}
done:
	switch x.(type) {
	case *hir.FuncRef, *hir.Closure:
		return true
	}
	if o.fparam >= 0 {
		return false
	}
	if _, ok := f.paramIndex(o); ok {
		return false
	}
	return o.clo == cloPure || o.clo == cloMut
}

// directTarget unwraps a func value that is directly a known function: a
// FuncRef or Closure, through borrows, derefs and a bare block. Nil when
// the value is anything else (a variable, a field, a parameter).
func (f *fn) directTarget(o *opd) *hir.Func {
	if o == nil || o.isBad(f.c) {
		return nil
	}
	x := o.x
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Temp:
			x = e.X
		case *hir.BlockExpr:
			if len(e.Block.Stmts) > 0 || e.Value == nil {
				return nil
			}
			x = e.Value
		case *hir.FuncRef:
			return e.Fn
		case *hir.Closure:
			return e.Fn
		default:
			return nil
		}
	}
	return nil
}

// varLocal returns the local o is exactly, through borrows, derefs, copies,
// moves and temps: a capture read by copy of a borrowed func value is still
// exactly that local (see funcUses' resolvePendings seeding).
func varLocal(o *opd) *hir.Local {
	if o == nil {
		return nil
	}
	x := o.x
	for {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Copy:
			x = e.Place
		case *hir.Move:
			x = e.Place
		case *hir.Temp:
			x = e.X
		default:
			if v, ok := x.(*hir.Var); ok {
				return v.Local
			}
			return nil
		}
	}
}

// callRec returns the record for (from, to), creating it if needed.
func (c *checker) callRec(from, to *hir.Func) *callArgsRec {
	if c.callArgs == nil {
		c.callArgs = map[callEdge]*callArgsRec{}
	}
	rec := c.callArgs[callEdge{from, to}]
	if rec == nil {
		rec = &callArgsRec{seen: map[int]bool{}, allLit: map[int]bool{}, paramSrc: map[int]map[int]bool{}, otherSrc: map[int]bool{}, litFns: map[int]map[*hir.Func]bool{}}
		c.callArgs[callEdge{from, to}] = rec
	}
	return rec
}

// add notes one supplied argument for callee parameter i.
func (rec *callArgsRec) add(i int, lit bool, litFn *hir.Func, paramIdx int) {
	if !rec.seen[i] {
		rec.seen[i], rec.allLit[i] = true, lit
	} else if !lit {
		rec.allLit[i] = false
	}
	if lit {
		if litFn != nil {
			m := rec.litFns[i]
			if m == nil {
				m = map[*hir.Func]bool{}
				rec.litFns[i] = m
			}
			m[litFn] = true
		}
		return
	}
	if paramIdx >= 0 {
		m := rec.paramSrc[i]
		if m == nil {
			m = map[int]bool{}
			rec.paramSrc[i] = m
		}
		m[paramIdx] = true
	} else {
		rec.otherSrc[i] = true
	}
}

// recordCallArg notes what a direct call supplied for callee parameter i:
// a literal closure, one of the caller's own parameters, or anything else.
// Repeated calls from the same caller to the same callee accumulate: a
// parameter counts as literal only when every recorded call supplied one.
func (f *fn) recordCallArg(to *hir.Func, i int, o *opd) {
	if to == nil || f.hf == nil {
		return
	}
	lit := f.isLiteralFunc(o)
	var litFn *hir.Func
	if lit {
		litFn = f.directTarget(o)
	}
	pi, isParam := f.sourceIndex(o)
	if !isParam {
		pi = -1
	}
	f.c.callRec(f.hf, to).add(i, lit, litFn, pi)
}

// seedIndirectParam marks h as calling through its parameter i.
func (c *checker) seedIndirectParam(h *hir.Func, i int) {
	if c.indirectParam == nil || h == nil {
		return
	}
	m := c.indirectParam[h]
	if m == nil {
		m = map[int]bool{}
		c.indirectParam[h] = m
	}
	m[i] = true
}

// seedIndirectRest marks h as opaque through a func value or stub that no
// parameter of h explains.
func (c *checker) seedIndirectRest(h *hir.Func) {
	if c.indirectRest != nil && h != nil {
		c.indirectRest[h] = true
	}
}

// typeMayCall reports whether a value of type t carries something callable
// from outside: a func, an interface to dispatch through, or a struct or
// container holding one.
func typeMayCall(t *types.Type) bool {
	return mayCall(t, map[*types.Type]bool{})
}

func mayCall(t *types.Type, seen map[*types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind {
	case types.Func:
		return true
	case types.Ref, types.Box, types.List, types.Array:
		return mayCall(t.Elem, seen)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, func(e *types.Type) bool { return mayCall(e, seen) })
	case types.Struct, types.Enum:
		if t.Named != nil && t.Named.Iface {
			return true
		}
		if t.Named == nil {
			return false
		}
		for _, a := range t.Named.Args {
			if mayCall(a, seen) {
				return true
			}
		}
		for _, fd := range t.Named.Fields {
			if mayCall(fd.Type, seen) {
				return true
			}
		}
		for _, v := range t.Named.Variants {
			for _, e := range v.Types {
				if mayCall(e, seen) {
					return true
				}
			}
		}
	}
	return false
}

// trackFunc records where func values that change their captures go.
func (f *fn) trackFunc(o *opd, p *types.Type, to paramRef) {
	t := p
	if t.Kind == types.Ref {
		t = t.Elem
	}
	if t.Kind != types.Func {
		return
	}
	switch {
	case o.fparam >= 0:
		from := paramRef{f.top().hf, o.fparam}
		f.c.shareEdges[from] = append(f.c.shareEdges[from], to)
	case o.clo == cloMut:
		f.c.mutSites = append(f.c.mutSites, mutSite{to: to, pos: o.pos})
	case o.clo == cloUnknown:
		f.c.mutSites = append(f.c.mutSites, mutSite{to: to, pos: o.pos, typ: f.c.base(t)})
	}
}

// infer finds the type arguments. Arguments that need no hint are looked at
// first, then those that need one (None, variants), untyped constants last.
func (f *fn) infer(fo *funcObj, env map[string]*types.Type, args []arg, want *types.Type, pos ast.Pos) bool {
	c := f.c
	if len(fo.tparams) == 0 {
		return true
	}
	tps := fo.tpset()
	s := &tscope{pkg: fo.pkg, file: fo.file, env: env}
	missing := func() bool {
		for _, tp := range fo.tparams {
			if env[tp.name] == nil {
				return true
			}
		}
		return false
	}
	bindTo := func(pt ast.TypeExpr, o *opd) bool {
		t := f.typeOf(o)
		if t == c.bad {
			return false
		}
		nt, bare := pt.(*ast.NamedType)
		if t.Kind == types.Ref && bare && tps[nt.Name] {
			t = t.Elem
		}
		for {
			if c.unify(s, pt, t, tps, env) {
				return true
			}
			if t.Kind == types.Ref || t.Kind == types.Box {
				t = t.Elem
				continue
			}
			break
		}
		return true // the mismatch is reported when the argument is passed
	}
	bind := func(i int, o *opd) bool { return bindTo(fo.params[i].Type, o) }
	hinted := make([]bool, len(args))
	var open []int // func literals that need to know their types
	ok := true
	for i := range args {
		if !missing() {
			break
		}
		if args[i].e != nil && f.isVariantName(args[i].e) {
			hinted[i] = true
			continue
		}
		pt := fo.params[i].Type
		if !c.unresolved(pt, tps, env) {
			continue
		}
		if lit, isLit := args[i].e.(*ast.FuncLit); isLit && args[i].o == nil && f.openLit(lit) {
			open = append(open, i)
			continue
		}
		if args[i].pack != nil { // typed arguments first, then constants
			et := pt.(*ast.ListType).Elem
			for _, constants := range []bool{false, true} {
				for j := range args[i].pack {
					if a := &args[i].pack[j]; c.unresolved(et, tps, env) && (a.e == nil || !f.isVariantName(a.e)) {
						if o := f.argOpd(a, nil); (o.cv != nil && o.t == nil) == constants {
							ok = bindTo(et, o) && ok
						}
					}
				}
			}
			continue
		}
		if cl, isLit := args[i].e.(*ast.CompositeLit); isLit && cl.Type == nil {
			hinted[i] = true
			continue
		}
		o := f.argOpd(&args[i], nil)
		if o.cv != nil && o.t == nil {
			hinted[i] = true
			continue
		}
		ok = bind(i, o) && ok
	}
	if missing() && want != nil && fo.d.Result != nil {
		w := want
		if _, isRef := fo.d.Result.(*ast.RefType); w.Kind == types.Ref && !isRef {
			w = w.Elem
		}
		tmp := map[string]*types.Type{}
		for k, v := range env {
			tmp[k] = v
		}
		if c.unify(s, fo.d.Result, w, tps, tmp) {
			for k, v := range tmp {
				env[k] = v
			}
		}
	}
	for i := range args {
		if hinted[i] && missing() && args[i].o != nil {
			ok = bind(i, args[i].o) && ok
		}
	}
	for _, i := range open {
		if !missing() {
			break
		}
		args[i].o = f.closureAs(args[i].e.(*ast.FuncLit), c.funcWant(s, fo.params[i].Type, tps, env))
		ok = bind(i, args[i].o) && ok
	}
	if !ok {
		return false
	}
	for _, tp := range fo.tparams {
		if env[tp.name] != nil {
			continue
		}
		h := f.errf(pos, "can't tell the type argument %s of %s", tp.name, fo.d.Name)
		if strings.HasPrefix(tp.name, "$") {
			h.Msg = "can't tell the type of an argument of " + fo.d.Name
		} else {
			h.Help = "write it: " + fo.d.Name + "[..](..)"
		}
		return false
	}
	return true
}

// funcValue uses a declared function as a value.
func (f *fn) funcValue(fo *funcObj, targs []*types.Type, want *types.Type, pos ast.Pos) *opd {
	f.c.noteFunc(fo, pos)
	c := f.c
	if r := f.inConst(); r != nil {
		return r
	}
	if fo.d.Extern {
		return f.bad(pos, "%s is a C function; wrap it in a func to use it as a value", fo.d.Name)
	}
	env := map[string]*types.Type{}
	if len(fo.tparams) > 0 {
		if len(targs) > len(fo.tparams) {
			return f.bad(pos, "%s takes %s", fo.d.Name, plural(len(fo.tparams), "type argument"))
		}
		for i, t := range targs {
			env[fo.tparams[i].name] = t
		}
		if want != nil && want.Kind == types.Ref {
			want = want.Elem
		}
		s := &tscope{pkg: fo.pkg, file: fo.file, env: env}
		if want != nil && want.Kind == types.Func {
			c.unify(s, &ast.FuncType{Params: fo.params, Result: fo.d.Result}, want, fo.tpset(), env)
		}
		for _, tp := range fo.tparams {
			if env[tp.name] == nil {
				return f.bad(pos, "%s is generic; write its type arguments: %s[..]", fo.d.Name, fo.d.Name)
			}
			if why := c.satisfies(env[tp.name], tp.con, s); why != "" {
				return f.bad(pos, "%s can't be used for %s of %s: %s", c.ts(env[tp.name]), tp.name, fo.d.Name, why)
			}
		}
	} else if len(targs) > 0 {
		return f.bad(pos, "%s is not generic", fo.d.Name)
	}
	c.checkJSONCall(fo, env, pos)
	in := c.instantiate(fo, env, pos)
	if fo.bad || in.result == c.bad {
		return c.badOpd(pos)
	}
	t := c.U.Func(in.params, in.result)
	r := val(&hir.FuncRef{T: ht(t, pos), Fn: f.dep(in.hf)}, t, pos)
	r.clo = cloPure
	return r
}

// ---- conversions ----

func (f *fn) conversion(te ast.TypeExpr, args []arg, pos ast.Pos) *opd {
	c := f.c
	t := c.resolve(&f.tscope, te)
	if t == c.bad {
		return c.badOpd(pos)
	}
	if len(args) != 1 {
		return f.bad(pos, "a conversion to %s takes one value", c.ts(t))
	}
	want := t
	if m, ok := args[0].e.(*ast.Match); args[0].o == nil && ok && (!t.IsNumber() || typedArms(m)) {
		// Go's conversions don't type their operand: a match keeps its own type.
		want = nil
	}
	if _, ok := args[0].e.(*ast.Call); ok && args[0].o == nil && t.IsNumber() {
		want = nil // nor does a call: float64(m.with(func(l) => len(l)))
	}
	o := f.argOpd(&args[0], want)
	if o.isBad(c) {
		return o
	}
	if o.cv != nil {
		if t.Kind == types.String && (o.ut == utRune || o.t == c.tRune) {
			n, _ := constant.Int64Val(constant.ToInt(o.cv))
			return f.typed(konst(constant.MakeString(string(rune(n))), utString, nil, pos), t)
		}
		if r := f.convertConst(o, t, pos); r != nil {
			return r
		}
		x := f.toValue(o)
		o = val(x, x.Type(), pos)
	}
	o = f.noRef(o)
	from := o.t
	list := func(t, elem *types.Type) bool { return t.Kind == types.List && t.Elem == elem }
	switch {
	case t.IsNumber() && from.IsNumber():
		x := f.take(o, "")
		if from == t {
			return val(x, t, pos)
		}
		return val(&hir.Conv{T: ht(t, pos), X: x}, t, pos)
	case t.IsInt() && from.Kind == types.Enum && emptyVariants(from):
		return f.retype(f.conversionTo(t, val(f.tagOf(o, pos), c.tInt, pos), pos), t, pos)
	case t.Kind == types.String && list(from, c.tByte):
		return f.retype(f.preludeCall(pos, "__str_from_bytes", o), t, pos)
	case t.Kind == types.String && list(from, c.tRune):
		return f.retype(f.runesToString(o, pos), t, pos)
	case t.Kind == types.String && from == c.tRune:
		return f.retype(f.preludeCall(pos, "__str_from_rune", o), t, pos)
	case t.Kind == types.String && from.IsInt():
		return f.bad(pos, "string(%s) would make a character, not digits", o.text()).help(f, "use strconv.Itoa(n) or fmt.Sprintf(\"%d\", n); for a character write string(rune(n))")
	case list(t, c.tByte) && from.Kind == types.String:
		return f.retype(f.preludeCall(pos, "__bytes_from_str", o), t, pos)
	case list(t, c.tRune) && from.Kind == types.String:
		return f.retype(f.stringToRunes(o, pos), t, pos)
	case c.base(t) == c.base(from):
		if o.place && !c.isCopy(from) && (t == from || o.v == nil || !o.v.owned) {
			o = f.cloneOf(o, pos)
		}
		return f.retype(val(f.take(o, ""), from, pos), t, pos)
	}
	return f.bad(pos, "can't convert %s to %s", f.describe(o), c.ts(t))
}

func (f *fn) conversionTo(t *types.Type, o *opd, pos ast.Pos) *opd {
	if o.t == t {
		return o
	}
	return val(&hir.Conv{T: ht(t, pos), X: o.x}, t, pos)
}

// typedArms reports whether m has an arm that may have a type of
// its own.
func typedArms(m *ast.Match) bool {
	for _, a := range m.Arms {
		switch x := a.Body.(type) {
		case *ast.BasicLit:
		case *ast.Unary:
			if _, lit := x.X.(*ast.BasicLit); !lit {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// retype gives a value a declared type with the same representation.
func (f *fn) retype(o *opd, t *types.Type, pos ast.Pos) *opd {
	if o.t == t || o.isBad(f.c) {
		return o
	}
	return val(&hir.BlockExpr{T: ht(t, pos), Block: &hir.Block{}, Value: o.x}, t, pos)
}

// The conversions between strings and []rune are written as source.
func (f *fn) stringToRunes(o *opd, pos ast.Pos) *opd {
	id := func(n string) *ast.Ident { return &ast.Ident{Pos: pos, Name: n} }
	return f.blockExpr(pos, func() *opd {
		out := f.hidden("out", val(&hir.ListLit{T: ht(f.c.U.List(f.c.tRune), pos)}, f.c.U.List(f.c.tRune), pos))
		f.bindHidden("$out", out)
		f.bindHidden("$s", o)
		f.stmt(&ast.RangeStmt{Pos: pos, Key: "_", Value: "$r", X: id("$s"), Body: &ast.Block{Pos: pos, Stmts: []ast.Stmt{
			&ast.ExprStmt{X: &ast.Call{Pos: pos, Fun: &ast.Selector{Pos: pos, X: id("$out"), Name: "append"}, Args: []ast.Expr{id("$r")}}}}}})
		return f.moveOf(out)
	})
}

func (f *fn) runesToString(o *opd, pos ast.Pos) *opd {
	id := func(n string) *ast.Ident { return &ast.Ident{Pos: pos, Name: n} }
	return f.blockExpr(pos, func() *opd {
		out := f.hidden("out", f.strOpd("", pos))
		f.bindHidden("$out", out)
		f.bindHidden("$s", o)
		f.stmt(&ast.RangeStmt{Pos: pos, Key: "_", Value: "$r", X: id("$s"), Body: &ast.Block{Pos: pos, Stmts: []ast.Stmt{
			&ast.AssignStmt{Pos: pos, Op: "+=", Lhs: []ast.Expr{id("$out")}, Rhs: []ast.Expr{
				&ast.Call{Pos: pos, Fun: id("string"), Args: []ast.Expr{id("$r")}}}}}}})
		return f.moveOf(out)
	})
}

// bindHidden makes a compiler-made operand available under a name that can't
// be written in source.
func (f *fn) bindHidden(name string, o *opd) {
	if o.v == nil || o.cv != nil {
		if o.place {
			x := f.borrow(o, false)
			o = val(x, x.Type(), o.pos)
		}
		o = f.hidden(name, o)
	}
	v := o.v
	v.noUse = true
	f.scope.vars[name] = v
}

// ---- closures ----

func (f *fn) closure(e *ast.FuncLit, want *types.Type) *opd {
	for want != nil && want.Kind == types.Ref {
		want = want.Elem
	}
	var sig *funcWant
	if want != nil && want.Kind == types.Func {
		sig = &funcWant{want.Elems, want.Result}
	}
	return f.closureAs(e, sig)
}

func (f *fn) closureAs(e *ast.FuncLit, want *funcWant) *opd {
	c := f.c
	g := f.closureBody(e, want, false, false, false)
	if g.result == c.bad {
		return c.badOpd(e.Pos)
	}
	for _, p := range g.hf.Params {
		if p.Type == c.bad {
			return c.badOpd(e.Pos)
		}
	}
	t := g.hfType()
	f.dep(g.hf)
	if len(g.hf.Captures) == 0 {
		r := val(&hir.FuncRef{T: ht(t, e.Pos), Fn: g.hf}, t, e.Pos)
		r.clo = cloPure
		return r
	}
	r := val(&hir.Closure{T: ht(t, e.Pos), Fn: g.hf, Captured: g.capVals, Heap: e.Own}, t, e.Pos)
	r.borrows = !e.Own
	r.clo = cloPure
	if g.mutates {
		r.clo = cloMut
		if e.Own {
			c.ownMut[t] = true
			g.hf.Guarded = true
			if g.result.HoldsBorrow() && g.result.Kind != types.Func {
				// The next call could free what this result points to.
				f.errf(e.Pos, "an own func that changes what it captured can't return a borrow").Help = "return a copy made with .clone()"
			}
		}
	}
	return r
}

func (f *fn) hfType() *types.Type {
	var ps []*types.Type
	for _, p := range f.hf.Params {
		ps = append(ps, p.Type)
	}
	return f.c.U.Func(ps, f.hf.Result)
}

func (f *fn) subSym(tag string) string {
	t := f.top()
	t.nclo++
	return t.hf.Sym + "$" + tag + itoa(t.nclo)
}

// closureBody checks a func literal. A lifted one runs exactly once.
func (f *fn) closureBody(e *ast.FuncLit, want *funcWant, lift, task, late bool) *fn {
	c := f.c
	g := &fn{c: c, tscope: f.tscope, info: f.info, note: f.note, parent: f, lit: e, lift: lift, task: task, late: late,
		caps: map[*variable]*variable{}, hf: &hir.Func{Sym: f.subSym("func"), Pos: e.Pos}}
	params, lowered := f.litParams(e, want)
	body := e.Body
	if body == nil {
		body = &ast.Block{Pos: e.Expr.Position(), End: e.Expr.Position(), Stmts: []ast.Stmt{&arrow{e.Expr}}}
	}
	switch {
	case !f.openLit(e) || e.Type.Result != nil:
		g.result = c.resolve(&f.tscope, e.Type.Result)
	case want != nil && want.result != nil:
		g.result = want.result
	default:
		g.infers = true
	}
	g.runBody(params, lowered, body, nil)
	g.hf.Body.Stmts = append(g.takes, g.hf.Body.Stmts...)
	return g
}

// runBody declares the parameters and checks a function body: that of decl, or
// of a func literal if decl is nil.
func (f *fn) runBody(params []ast.Param, lowered []*types.Type, body *ast.Block, decl *ast.FuncDecl) {
	c := f.c
	f.push()
	for i, p := range params {
		var t *types.Type
		if p.Variadic && f.parent != nil {
			f.errf(p.Pos, "a func literal can't be variadic; take a []T")
		}
		if lowered != nil && lowered[i] != nil {
			t = lowered[i]
		} else {
			t = c.lowerParam(p.Mode, c.resolve(&f.tscope, p.Type))
			if r, ok := p.Type.(*ast.RefType); ok && !f.pkgStd() {
				c.errf(r.Pos, "a parameter borrows already: write %s %s", p.Name, typeString(r.Elem))
			}
		}
		v := f.declare(p.Name, t, p.Pos)
		v.noUse = true
		if v.name == "" {
			v.name = "_"
			v.local.Name = "_"
		}
		if f.parent == nil {
			v.param = i
		}
		switch {
		case t == c.bad:
		case t.Kind == types.Ref && t.Mut:
		case c.isCopy(t):
			v.ro = "a parameter can't be assigned to"
		}
		f.hf.Params = append(f.hf.Params, v.local)
	}
	term := false
	f.hf.Body = f.block(func() {
		if f.info.loopDefer && f.parent == nil {
			f.deferList(body.Pos)
		}
		term = f.stmts(body.Stmts)
	})
	if f.infers {
		f.result, f.infers = c.tVoid, false
	}
	f.hf.Result = f.result
	if !term && f.result.Kind != types.Void && f.result != c.bad {
		h := f.errf(body.End, "missing return: this function must return %s on every path", c.ts(f.result))
		if c.isPrelude(f.result, "Result") && f.result.Named.Args[0].Kind == types.Void {
			h.Help = "end it with return Ok()"
		}
	}
	f.pop()
	c.deps[f.hf] = append([]*hir.Func{}, f.deps...)
	c.owners[f.hf] = owner{pkg: f.pkg, decl: decl}
	c.funcs = append(c.funcs, f.hf)
}

// maxPasses bounds checkBody. A test lowers it.
var maxPasses = 200

// checkBody checks a function until nothing new is learnt about what has to be
// borrowed mutably (see info).
func (c *checker) checkBody(in *inst) {
	d := in.obj.d
	if in.obj.bad {
		return
	}
	params := in.obj.params
	if d.Recv != nil {
		params = append([]ast.Param{*d.Recv}, params...)
	}
	inf := newInfo()
	start := in.hf
	c.from = in.from
	defer func() { c.from = nil }()
	for pass := 1; ; pass++ {
		inf.again = false
		n, nf := len(c.d.Diags), len(c.funcs)
		*start = hir.Func{Sym: start.Sym, Pos: d.Pos, Result: in.result, Detached: start.Detached, Lends: start.Lends, Clones: start.Clones}
		f := &fn{c: c, tscope: tscope{pkg: in.obj.pkg, file: in.obj.file, env: in.env}, info: inf, hf: start, result: in.result, note: in.note}
		f.runBody(params, in.params, d.Body, d)
		if !inf.again {
			break
		}
		if pass >= maxPasses {
			// The last pass's result isn't settled, so it must not be built.
			c.errf(d.Pos, "internal limit: checking %s didn't settle after %d passes", d.Name, pass).Help =
				"this is a bug in the compiler; please report it, with this function"
			break
		}
		c.dropFnDiags(n)
		c.funcs = c.funcs[:nf]
	}
	start.Inline = in.obj.pkg.std() && small(d.Body)
}

// small decides which library functions are always inlined: a few simple
// statements without loops.
func small(b *ast.Block) bool {
	n := 0
	var walk func(s ast.Stmt) bool
	walk = func(s ast.Stmt) bool {
		n++
		switch s := s.(type) {
		case *ast.Block:
			for _, s := range s.Stmts {
				if !walk(s) {
					return false
				}
			}
		case *ast.IfStmt:
			return walk(s.Then) && (s.Else == nil || walk(s.Else))
		case *ast.ForStmt, *ast.RangeStmt, *ast.SelectStmt, *ast.SwitchStmt, *ast.DeferStmt, *ast.ScopeStmt:
			return false
		}
		return true
	}
	return walk(b) && n <= 9
}

// synth prepares generated code: a function without source.
func (c *checker) synth(hf *hir.Func, pos ast.Pos) *fn {
	f := &fn{c: c, tscope: tscope{pkg: c.prelude, file: &file{pkg: c.prelude}}, info: newInfo(), hf: hf, result: hf.Result}
	hf.Body = &hir.Block{}
	f.out = &hf.Body.Stmts
	f.push()
	c.deps[hf] = []*hir.Func{}
	return f
}

// finish ends generated code with the function's result (nil for none).
func (f *fn) finish(x hir.Expr) {
	if x != nil {
		f.emit(&hir.Return{Value: x, Pos: f.hf.Pos})
	}
	f.c.deps[f.hf] = append(f.c.deps[f.hf], f.deps...)
	f.c.funcs = append(f.c.funcs, f.hf)
}

func (f *fn) callHIR(pos ast.Pos, h *hir.Func, args ...hir.Expr) hir.Expr {
	return &hir.Call{T: ht(h.Result, pos), Fn: f.dep(h), Args: args}
}

// ---- go and defer ----

// lifted checks a func literal that runs once as a function whose first
// parameters are the captured variables.
func (f *fn) lifted(e *ast.FuncLit, args []ast.Expr, task, late bool) (*hir.Func, []hir.Expr) {
	c := f.c
	g := f.closureBody(e, nil, true, task, late)
	if len(args) != len(g.hf.Params) {
		f.errf(e.Pos, "this func takes %s, got %d", plural(len(g.hf.Params), "argument"), len(args))
		return nil, nil
	}
	vals := g.capVals
	ok := g.result != c.bad
	for i, a := range args {
		x := f.value(a, g.hf.Params[i].Type, "argument "+itoa(i+1))
		ok = ok && x.Type() != c.bad
		vals = append(vals, x)
	}
	g.hf.Params = append(g.hf.Captures, g.hf.Params...)
	g.hf.Captures = nil
	if !ok {
		return nil, nil
	}
	return f.dep(g.hf), vals
}

func (f *fn) goExpr(e *ast.Go) *opd {
	c := f.c
	f.noLend++
	defer func() { f.noLend-- }()
	var h *hir.Func
	var args []hir.Expr
	if lit, ok := e.Call.Fun.(*ast.FuncLit); ok {
		h, args = f.lifted(lit, e.Call.Args, true, false)
	} else {
		old := f.inGo
		f.inGo = true
		o := f.call(e.Call, nil)
		f.inGo = old
		if o.isBad(c) {
			return o
		}
		if call, ok := o.x.(*hir.Call); ok {
			h, args = f.once(call, e.Pos)
		} else { // fmt.Println and the like
			lit := f.synthLit(e, e.Pos, &ast.ExprStmt{X: e.Call})
			h, args = f.lifted(lit, nil, true, false)
		}
	}
	if h == nil {
		return c.badOpd(e.Pos)
	}
	if f.inScope == 0 {
		f.hf.HasGo = true
	}
	r := h.Result
	if r.Kind == types.Never {
		r = c.tVoid
	}
	t := c.preludeType(e.Pos, "Task", r)
	return val(&hir.Go{T: ht(t, e.Pos), Fn: h, Args: args}, t, e.Pos)
}

// once turns a call into a function and arguments that outlive the statement:
// unnamed values the call would borrow are passed owned to a wrapper.
func (f *fn) once(call *hir.Call, pos ast.Pos) (*hir.Func, []hir.Expr) {
	c := f.c
	temp := func(x hir.Expr) *hir.Temp {
		b, ok := x.(*hir.Borrow)
		if !ok {
			return nil
		}
		place := b.Place
		if p, ok := place.(*hir.Field); ok && c.isPrelude(p.X.Type(), "__Window") {
			place = p.X
		}
		t, _ := place.(*hir.Temp)
		return t
	}
	plain := call.Fn != nil && !call.Fn.Extern
	for _, a := range call.Args {
		plain = plain && temp(a) == nil
	}
	if plain {
		return call.Fn, call.Args
	}
	w := &hir.Func{Sym: f.subSym("go"), Pos: pos, Result: call.Ty}
	g := c.synth(w, pos)
	inner := &hir.Call{T: call.T, Fn: call.Fn}
	var args []hir.Expr
	pass := func(x hir.Expr) hir.Expr {
		t := x.Type()
		tmp := temp(x)
		if tmp != nil {
			t = tmp.X.Type()
		}
		l := &hir.Local{Name: "p", Type: t, Pos: pos}
		w.Params = append(w.Params, l)
		v := &hir.Var{T: ht(t, pos), Local: l}
		if tmp != nil {
			args = append(args, tmp.X)
			var place hir.Expr = v
			if p, ok := x.(*hir.Borrow).Place.(*hir.Field); ok {
				place = &hir.Field{T: p.T, X: v, Index: p.Index}
			}
			return &hir.Borrow{T: ht(x.Type(), pos), Place: place, Mut: x.(*hir.Borrow).Mut}
		}
		args = append(args, x)
		return g.readLocal(l, pos)
	}
	if call.Fn != nil {
		g.dep(call.Fn)
	} else {
		inner.Ptr = pass(call.Ptr)
	}
	// Windows move into the task last: go f(w, len(w)).
	inner.Args = make([]hir.Expr, len(call.Args))
	window := func(x hir.Expr) bool {
		t := temp(x)
		return t != nil && c.isPrelude(t.X.Type(), "__Window")
	}
	for _, last := range []bool{false, true} {
		for i, a := range call.Args {
			if window(a) == last {
				inner.Args[i] = pass(a)
			}
		}
	}
	if call.Ty.Kind == types.Void {
		g.emit(&hir.ExprStmt{X: inner, Pos: pos})
		g.finish(nil)
	} else {
		g.finish(inner)
	}
	return f.dep(w), args
}

func (f *fn) deferStmt(s *ast.DeferStmt) {
	f.noLend++
	defer func() { f.noLend-- }()
	c := f.c
	home := f
	if f.inLoop > 0 && !f.info.loopDefer {
		if f.parent != nil {
			f.errf(s.Pos, "defer in a loop inside a func literal isn't supported yet").Help = "make the loop body a function of its own"
			return
		}
		f.info.loopDefer, f.info.again = true, true
	}
	lit, isLit := s.Call.Fun.(*ast.FuncLit)
	call := f.deferPlaces(s.Call)
	changed := 0 // the leading arguments that a builtin changes in place
	if !isLit {
		o := f.call(call, nil)
		if o.isBad(c) {
			return
		}
		h, ok := o.x.(*hir.Call)
		if ok && home.defers == nil {
			f.through = nil
			for _, a := range h.Args {
				if a.Type().Kind == types.Ref {
					f.deferThrough(a)
				}
			}
			f.emit(&hir.Defer{Call: h, Pos: s.Pos, Through: f.through})
			return
		}
		if !ok {
			changed = f.builtinChanges(call)
		}
	}
	f.through = nil
	if !isLit || len(call.Args) > 0 && home.defers != nil {
		args := call
		if !isLit {
			args = f.deferArgs(call, changed)
		} else if home.defers != nil {
			args = f.deferLitArgs(lit, call)
		}
		lit = f.synthLit(s, s.Pos, &discard{args})
	}
	if home.defers != nil {
		o := f.closure(lit, nil)
		if o.isBad(c) {
			return
		}
		if cl, ok := o.x.(*hir.Closure); ok {
			cl.Heap = true
		}
		o.borrows = false
		f.emitCall(s.Pos, f.callMethod(home.defers, "append", []arg{{o: o}}, nil, s.Pos))
		return
	}
	through := f.through
	args := call.Args
	if !isLit {
		args = nil
	}
	h, vals := f.lifted(lit, args, false, isLit)
	if h == nil {
		return
	}
	if isLit {
		for _, a := range vals[len(vals)-len(args):] {
			if a.Type().Kind == types.Ref {
				f.deferThrough(a)
			}
		}
		through = f.through
	}
	f.emit(&hir.Defer{Call: &hir.Call{T: ht(h.Result, s.Pos), Fn: h, Args: vals}, Pos: s.Pos, Through: through})
}

// synthLit is the func literal that runs body for the go or defer statement at
// key. Every pass gets the same one: what a pass learns about its captures is
// recorded under it.
func (f *fn) synthLit(key any, pos ast.Pos, body ast.Stmt) *ast.FuncLit {
	lit := f.info.synth[key]
	if lit == nil {
		lit = &ast.FuncLit{Pos: pos, Type: &ast.FuncType{Pos: pos}}
		f.info.synth[key] = lit
	}
	lit.Body = &ast.Block{Pos: pos, End: pos, Stmts: []ast.Stmt{body}}
	return lit
}

// A deferred call changes places when the function ends, but which places is
// settled by the defer statement, as in Go: the indices in them, and references
// that calls return, are worked out there. deferPlaces does that for the
// receiver and the arguments of call.
func (f *fn) deferPlaces(call *ast.Call) *ast.Call {
	out := *call
	switch fun := call.Fun.(type) {
	case *ast.Selector:
		sel := *fun
		sel.X = f.deferPlace(fun.X)
		out.Fun = &sel
	case *ast.Index:
		if fo, _ := f.funcRef(fun.X); fo == nil { // fs[i](), not F[T]()
			out.Fun = f.deferPlace(fun)
		}
	}
	out.Args = append([]ast.Expr(nil), call.Args...)
	for i, e := range out.Args {
		if _, ok := e.(*ast.Call); ok {
			out.Args[i] = f.deferValue(e, true, nil)
		} else {
			out.Args[i] = f.deferPlace(e)
		}
	}
	return &out
}

// deferPlace is the place e with everything that finds it, apart from its
// variables and fields, evaluated now.
func (f *fn) deferPlace(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.Ident:
		// A shared reference is just copied: the variable can then be
		// pointed elsewhere.
		if v := f.lookupVar(e.Name, e.Pos); v != nil && v.t.Kind == types.Ref && !v.t.Mut && v.up == nil {
			return f.deferValue(e, false, nil)
		}
	case *ast.Selector:
		x := *e
		x.X = f.deferPlace(e.X)
		return &x
	case *ast.Unary:
		if e.Op == "*" || e.Op == "&" {
			x := *e
			x.X = f.deferPlace(e.X)
			return &x
		}
	case *ast.Index:
		if fo, _ := f.funcRef(e.X); fo == nil && len(e.Args) == 1 {
			x := *e
			x.X = f.deferPlace(e.X)
			x.Args = []ast.Expr{f.deferValue(e.Args[0], false, nil)}
			return &x
		}
	case *ast.Slice:
		x := *e
		x.X = f.deferPlace(e.X)
		if e.Lo != nil {
			x.Lo = f.deferValue(e.Lo, false, nil)
		}
		if e.Hi != nil {
			x.Hi = f.deferValue(e.Hi, false, nil)
		}
		return &x
	case *ast.Call:
		return f.deferValue(e, false, nil)
	}
	return e
}

// deferValue evaluates e now and names the value, as deferArgs does. With
// refOnly it does so only for a reference. What it can't type on its own, a
// constant that needs an expected type, is left for the call.
func (f *fn) deferValue(e ast.Expr, refOnly bool, want *types.Type) ast.Expr {
	if _, lit := e.(*ast.BasicLit); lit {
		return e
	}
	var o *opd
	n := len(f.c.d.Diags)
	failed := false
	f.quietly(func() {
		o = f.argOpd(&arg{e: e}, want)
		failed = len(f.c.d.Diags) != n
	})
	if o.isBad(f.c) || o.cv != nil || o.t == nil || o.place && !f.c.isCopy(o.t) || refOnly && o.t.Kind != types.Ref || failed {
		return e
	}
	if name, ok := f.bindDeferred(o, e); ok {
		return &ast.Ident{Pos: e.Position(), Name: name, Source: exprString(e)}
	}
	return e
}

func (f *fn) bindDeferred(o *opd, e ast.Expr) (string, bool) {
	// The borrow checker names the local, other messages the variable.
	h, let := f.hiddenLet("a deferred call", o)
	// Where a function or literal has a defer in a loop, its deferred calls
	// are closures, which hold what they read.
	let.ForDefer = f.defers == nil
	if h.v == nil {
		return "", false // no value: the call itself is wrong
	}
	f.c.deferred++
	name := fmt.Sprintf("$d%d", f.c.deferred)
	f.bindHidden(name, h)
	h.v.name = exprString(e)
	h.v.give = f.defers != nil
	return name, true
}

// deferArgs evaluates a deferred call's arguments now, as Go does, for calls
// that are wrapped in a closure to run later. Constants stay, and so do places
// that own storage and the first changed places, which the closure borrows.
func (f *fn) deferArgs(call *ast.Call, changed int) *ast.Call {
	out := *call
	out.Args = append([]ast.Expr(nil), call.Args...)
	for i, e := range out.Args {
		o := f.argOpd(&arg{e: e}, nil)
		if o.isBad(f.c) || o.cv != nil || o.t == nil {
			continue
		}
		if o.place && (i < changed || !f.c.isCopy(o.t)) {
			f.deferThrough(o.x)
			continue
		}
		if name, ok := f.bindDeferred(o, e); ok {
			out.Args[i] = &ast.Ident{Pos: e.Position(), Name: name, Source: exprString(e)}
		}
	}
	return &out
}

// deferLitArgs evaluates the arguments of a func literal that a deferred call
// in a list makes, which would otherwise be left to the closure. Those of mut
// parameters name the places to change.
func (f *fn) deferLitArgs(lit *ast.FuncLit, call *ast.Call) *ast.Call {
	out := *call
	out.Args = append([]ast.Expr(nil), call.Args...)
	for i, e := range out.Args {
		if _, fun := e.(*ast.FuncLit); !fun && i < len(lit.Type.Params) && lit.Type.Params[i].Mode != ast.ModeMut {
			// The parameter's type says what Some(1) is.
			var want *types.Type
			f.quietly(func() { want = f.c.resolve(&f.tscope, lit.Type.Params[i].Type) })
			out.Args[i] = f.deferValue(e, false, want)
		}
	}
	return &out
}

// deferThrough notes the variable that a deferred call finds the place x by,
// when it runs.
func (f *fn) deferThrough(x hir.Expr) {
	for {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Copy:
			x = e.Place
		case *hir.Field:
			x = e.X
		case *hir.Index:
			x = e.X
		case *hir.Deref:
			x = e.X
		case *hir.Var:
			f.through = append(f.through, e.Local)
			return
		default:
			return
		}
	}
}

// builtinChanges is how many of its leading arguments a builtin call changes.
func (f *fn) builtinChanges(call *ast.Call) int {
	id, ok := call.Fun.(*ast.Ident)
	if !ok || f.hasVar(id.Name) || f.pkg != nil && f.pkg.objs[id.Name] != nil {
		return 0
	}
	switch id.Name {
	case "swap":
		if len(call.Args) == 2 {
			return 2
		}
		return 1
	case "replace", "copy", "clear", "delete":
		return 1
	}
	return 0
}

// deferList opens a function that has a defer in a loop: every deferred call
// becomes a closure in a list, and one Defer runs the list backwards.
func (f *fn) deferList(pos ast.Pos) {
	c := f.c
	ft := c.U.Func(nil, c.tVoid)
	lt := c.U.List(ft)
	f.defers = f.hidden("defers", val(&hir.ListLit{T: ht(lt, pos)}, lt, pos))
	run := c.gen["run_defers"]
	if run == nil {
		l := &hir.Local{Name: "ds", Type: c.U.RefMut(lt), Pos: pos}
		run = &hir.Func{Sym: "run_defers", Pos: pos, Result: c.tVoid, Params: []*hir.Local{l}}
		c.gen["run_defers"] = run
		g := c.synth(run, pos)
		pop := g.callMethod(g.synthVar(l), "pop", nil, nil, pos)
		if pop.isBad(c) {
			return
		}
		lab := &hir.Label{Name: "loop"}
		d := &hir.Local{Name: "d", Type: ft, Pos: pos}
		g.emit(&hir.Loop{Label: lab, Body: &hir.Block{Stmts: []hir.Stmt{&hir.ExprStmt{Pos: pos, X: &hir.Match{T: ht(c.tVoid, pos), X: pop.x, ByMove: true, Exhaustive: true, Arms: []*hir.Arm{
			{Pat: &hir.VariantPat{Type: pop.t, Variant: 1, Args: []hir.Pat{&hir.BindPat{Local: d, Mode: hir.BindMove}}},
				Body: &hir.Call{T: ht(c.tVoid, pos), Ptr: &hir.Borrow{T: ht(c.U.Ref(ft), pos), Place: &hir.Var{T: ht(ft, pos), Local: d}}}},
			{Pat: &hir.VariantPat{Type: pop.t, Variant: 0}, Body: g.never(pos, &hir.Break{Label: lab})},
		}}}}}})
		g.finish(nil)
	}
	f.emit(&hir.Defer{Call: f.callHIR(pos, run, f.borrow(f.defers, true)), Pos: pos})
}

// packList is the new list the extra arguments of a variadic call go into.
func (f *fn) packList(a *arg, want *types.Type) *opd {
	c := f.c
	for want != nil && want.Kind == types.Ref {
		want = want.Elem
	}
	if want == nil || want.Kind != types.List {
		return c.badOpd(a.at)
	}
	lit := &hir.ListLit{T: ht(want, a.at)}
	for i := range a.pack {
		x := f.use(f.argOpd(&a.pack[i], want.Elem), want.Elem, "a variadic argument")
		if x.Type() == c.bad {
			return c.badOpd(a.at)
		}
		lit.Elems = append(lit.Elems, x)
	}
	return val(lit, want, a.at)
}
