package check

import (
	"go/constant"
	"slices"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// expr checks an expression. want is the type the context would like, or nil;
// it guides inference only, the caller still has to call use.
func (f *fn) expr(e ast.Expr, want *types.Type) *opd {
	o := f.expr1(e, want)
	if o.name == "" && o.pos.File == "" {
		o.pos = e.Position()
	}
	switch e.(type) {
	case *ast.Ident, *ast.Selector, *ast.Index, *ast.Call, *ast.Unary, *ast.Slice, *ast.FuncLit:
		if o.name == "" || o.v == nil {
			o.name = shorten(exprString(e))
		}
	case *ast.BasicLit, *ast.Binary:
		if o.cv != nil {
			o.name = shorten(exprString(e))
		}
	}
	return o
}

func shorten(s string) string {
	if len(s) > 50 {
		return s[:47] + "..."
	}
	return s
}

// value checks e and turns it into a value of type want.
func (f *fn) value(e ast.Expr, want *types.Type, what string) hir.Expr {
	return f.use(f.expr(e, want), want, what)
}

func (f *fn) expr1(e ast.Expr, want *types.Type) *opd {
	c := f.c
	switch e := e.(type) {
	case *ast.Ident:
		return f.ident(e, want)
	case *ast.BasicLit:
		return f.literal(e)
	case *ast.CompositeLit:
		return f.composite(e, want)
	case *ast.FuncLit:
		return f.closure(e, want)
	case *ast.Selector:
		return f.selector(e, want)
	case *ast.Index:
		return f.index(e, want)
	case *ast.Slice:
		return f.slice(e)
	case *ast.Call:
		return f.call(e, want)
	case *ast.Unary:
		return f.unary(e, want)
	case *ast.Binary:
		return f.binary(e)
	case *ast.Try:
		return f.try(e)
	case *ast.Tuple:
		if len(e.Elems) == 0 {
			return f.void(e.Pos)
		}
		var wants []*types.Type
		if want != nil && want.Kind == types.Tuple && len(want.Elems) == len(e.Elems) {
			wants = want.Elems
		}
		return f.tuple(e.Elems, wants, e.Pos)
	case *ast.Go:
		return f.goExpr(e)
	case *ast.Match:
		return f.match(e, want, false)
	case *ast.TypeExprE:
		if r, ok := e.Type.(*ast.RefType); ok && r.Mut {
			if nt, ok := r.Elem.(*ast.NamedType); ok && len(nt.Args) == 0 {
				var x ast.Expr = &ast.Ident{Pos: nt.Pos, Name: nt.Name}
				if nt.Pkg != "" {
					x = &ast.Selector{Pos: nt.Pos, X: &ast.Ident{Pos: nt.Pos, Name: nt.Pkg}, Name: nt.Name}
				}
				o := f.noRef(f.expr(x, nil))
				if o.isBad(c) {
					return o
				}
				if !o.place {
					return f.bad(e.Pos, "&mut needs a variable or a part of one")
				}
				x2 := f.borrow(o, true)
				return val(x2, x2.Type(), e.Pos)
			}
		}
		return f.bad(e.Pos, "%s is a type, not a value", typeString(e.Type))
	case *ast.BlockExpr:
		o, _ := f.valueBlock(e.Block, want, false)
		return o
	case *ast.StmtExpr:
		return f.stmtExpr(e)
	}
	return f.bad(e.Position(), "unexpected expression")
}

func (f *fn) stmtExpr(e *ast.StmtExpr) *opd {
	term := false
	b := f.block(func() { term = f.stmt(e.Stmt) })
	t := f.c.tVoid
	if term {
		t = f.c.tNever
	}
	return val(&hir.BlockExpr{T: ht(t, e.Pos), Block: b}, t, e.Pos)
}

// valueBlock is a block whose last expression is its value. In statement
// position the value is thrown away.
func (f *fn) valueBlock(b *ast.Block, want *types.Type, stmt bool) (*opd, bool) {
	term := false
	o := f.blockExpr(b.Pos, func() *opd {
		stmts := b.Stmts
		var last ast.Expr
		if n := len(stmts); n > 0 && !stmt {
			switch s := stmts[n-1].(type) {
			case *ast.ExprStmt:
				last, stmts = s.X, stmts[:n-1]
			case *ast.IfStmt:
				if x := ifValue(s); x != nil {
					last, stmts = x, stmts[:n-1]
				}
			}
		}
		term = f.stmts(stmts)
		if last != nil {
			o := f.expr(last, want)
			if o.t != nil && o.t.Kind == types.Never {
				term = true
			}
			if want != nil && o.t != f.c.tNever && o.t != f.c.tVoid {
				x := f.use(o, want, "the value of this block")
				return val(x, x.Type(), o.pos)
			}
			if o.cv != nil && !term {
				return o
			}
			x := f.bindValue(o)
			r := val(x, x.Type(), o.pos)
			r.borrows, r.clo = o.borrows, o.clo
			if !term {
				return r
			}
			f.emit(&hir.ExprStmt{X: x, Pos: o.pos})
		}
		if term {
			return val(nil, f.c.tNever, b.Pos)
		}
		return f.void(b.Pos)
	})
	if o.x == nil && o.cv == nil {
		o.x = f.never(b.Pos)
	}
	return o, term
}

// ---- names ----

func (f *fn) ident(e *ast.Ident, want *types.Type) *opd {
	c := f.c
	if e.Name == "_" {
		return f.bad(e.Pos, "_ can't be used as a value")
	}
	if o := f.lookupConst(e.Name); o != nil {
		r := *o
		r.pos = e.Pos
		return &r
	}
	if v := f.lookupVar(e.Name, e.Pos); v != nil {
		v.used = true
		if v.fields != nil {
			return f.bad(e.Pos, "%s is a compile-time loop variable; use %s.name, %s.tag or %s.value", e.Name, e.Name, e.Name, e.Name)
		}
		o := f.varOpd(v, e.Pos)
		if f.inGo {
			t := v.t
			if t.Kind == types.Ref {
				t = t.Elem
			}
			if t.Kind == types.Func {
				f.shareFunc(o, e.Pos)
			}
		}
		return o
	}
	if e.Name == "iota" && f.iota != nil {
		return konst(constant.MakeInt64(int64(*f.iota)), utInt, nil, e.Pos)
	}
	if t, i := f.variantIn(want, e.Name); t != nil {
		return f.variant(t, i, nil, e.Pos)
	}
	if f.pkg != nil {
		if o := f.object(f.pkg.objs[e.Name], want, e.Pos); o != nil {
			return o
		}
	}
	switch e.Name {
	case "true", "false":
		return konst(constant.MakeBool(e.Name == "true"), utBool, nil, e.Pos)
	}
	if en := c.preludeVariant(e.Name); en != nil {
		return f.inferVariant(en, e.Name, nil, want, e.Pos)
	}
	if o := f.object(c.prelude.objs[e.Name], want, e.Pos); o != nil {
		if strings.HasPrefix(e.Name, "__") && !f.pkg.std() {
			return f.bad(e.Pos, "undefined: %s", e.Name)
		}
		return o
	}
	if builtins[e.Name] != nil {
		return f.bad(e.Pos, "%s must be called", e.Name)
	}
	if c.isTypeName(&f.tscope, e.Name) {
		return f.bad(e.Pos, "%s is a type, not a value", e.Name)
	}
	if f.file != nil && f.file.imports[e.Name] != nil {
		f.file.imports[e.Name].used = true
		return f.bad(e.Pos, "%s is a package; name something in it: %s.X", e.Name, e.Name)
	}
	h := f.errf(e.Pos, "undefined: %s", e.Name)
	defined := false
	for g := f.parent; g != nil; g = g.parent {
		defined = defined || slices.Contains(g.defines, e.Name)
	}
	switch {
	case defined:
		h.Help = "a func literal can't use the variable it is assigned to; to call itself it needs a name: func " + e.Name + "(..) { .. }"
	case f.pkg != nil && c.otherLabel(f.pkg.path, e.Name) != "":
		h.Help = e.Name + " exists only on " + c.otherLabel(f.pkg.path, e.Name) + "; this build is for " + c.targetLabel()
	case e.Name == "nil":
		h.Help = "there is no nil: a value that may be absent is an Option[T] (Some(x) or None); a call that may fail returns a Result[T] (Ok(v), or errorf(..))"
	case c.enumWith(f.pkg, e.Name) != nil:
		h.Help = "write " + c.enumWith(f.pkg, e.Name).d.Name + "." + e.Name
	case c.in.Std[e.Name] != nil || c.in.StdNames[e.Name] || e.Name == "fmt":
		h.Help = "add import \"" + e.Name + "\""
	case e.Name == "recover":
		h.Help = "there is no recover: a panic ends the program; return a Result for failures you expect"
	case e.Name == "fallthrough":
		h.Help = "there is no fallthrough: list the values in one case, as in case 1, 2:"
	default:
		if s := f.suggestName(e.Name); s != "" {
			h.Help = "did you mean " + s + "?"
		}
	}
	return c.badOpd(e.Pos)
}

// object is the operand for a package-level name.
func (f *fn) object(o any, want *types.Type, pos ast.Pos) *opd {
	switch o := o.(type) {
	case *constObj:
		r := *f.c.constValue(o, pos)
		if f.c.ix != nil {
			f.c.note(Ref{Pos: pos, Name: o.d.Name, Def: o.d.Pos, Kind: RefConst, Detail: "const " + o.d.Name + " " + f.c.ts(r.t)})
		}
		r.pos = pos
		return &r
	case *funcObj:
		return f.funcValue(o, nil, want, pos)
	case *typeObj:
		return f.bad(pos, "%s is a type, not a value", o.d.Name)
	}
	return nil
}

// enumWith finds an enum of the package that has a variant of this name.
func (c *checker) enumWith(p *pkg, name string) *typeObj {
	if p == nil {
		return nil
	}
	var best *typeObj
	for _, o := range p.objs {
		to, ok := o.(*typeObj)
		if !ok || best != nil && best.order < to.order {
			continue
		}
		if en, ok := to.d.Type.(*ast.EnumType); ok {
			for _, v := range en.Variants {
				if v.Name == name {
					best = to
				}
			}
		}
	}
	return best
}

func (c *checker) preludeVariant(name string) *typeObj {
	switch name {
	case "Some", "None":
		o, _ := c.prelude.objs["Option"].(*typeObj)
		return o
	case "Ok", "Err":
		o, _ := c.prelude.objs["Result"].(*typeObj)
		return o
	}
	return nil
}

func variantIndex(t *types.Type, name string) int {
	for i, v := range t.Named.Variants {
		if v.Name == name {
			return i
		}
	}
	return -1
}

// variantIn looks a variant up in the expected type.
func (f *fn) variantIn(want *types.Type, name string) (*types.Type, int) {
	if want != nil && want.Kind == types.Ref {
		want = want.Elem
	}
	if want == nil || want.Kind != types.Enum {
		return nil, 0
	}
	if i := variantIndex(want, name); i >= 0 {
		return want, i
	}
	return nil, 0
}

// variant builds variant i of t.
func (f *fn) variant(t *types.Type, i int, args []ast.Expr, pos ast.Pos) *opd {
	v := t.Named.Variants[i]
	f.c.noteVariant(t, i, pos)
	if len(args) == 1 && len(v.Types) == 0 && f.voidPayload(t, i) { // Ok(f()) of Result[void]
		return f.blockExpr(pos, func() *opd {
			f.emit(&hir.ExprStmt{X: f.value(args[0], f.c.tVoid, v.Name+"(..)"), Pos: pos})
			return val(&hir.EnumLit{T: ht(t, pos), Variant: i}, t, pos)
		})
	}
	if len(args) != len(v.Types) {
		if len(args) == 0 && len(v.Types) > 0 {
			return f.bad(pos, "%s needs %s: %s(..)", v.Name, plural(len(v.Types), "value"), v.Name)
		}
		return f.bad(pos, "%s takes %s, got %d", v.Name, plural(len(v.Types), "value"), len(args))
	}
	lit := &hir.EnumLit{T: ht(t, pos), Variant: i}
	for j, a := range args {
		lit.Args = append(lit.Args, f.value(a, v.Types[j], v.Name+"(..)"))
	}
	return val(lit, t, pos)
}

// voidPayload reports whether the variant is declared with one payload that is
// void in this instance.
func (f *fn) voidPayload(t *types.Type, i int) bool {
	o := origin(t)
	if o == nil {
		return false
	}
	en, ok := o.d.Type.(*ast.EnumType)
	return ok && len(en.Variants[i].Types) == 1 && len(t.Named.Variants[i].Types) == 0
}

// inferVariant builds a variant of a generic enum whose type arguments aren't
// known from the context.
func (f *fn) inferVariant(en *typeObj, name string, args []ast.Expr, want *types.Type, pos ast.Pos) *opd {
	c := f.c
	et := en.d.Type.(*ast.EnumType)
	for i, v := range et.Variants {
		if v.Name != name {
			continue
		}
		s := en.scope(nil)
		tps, env := map[string]bool{}, map[string]*types.Type{}
		for _, tp := range en.d.TypeParams {
			tps[tp.Name] = true
		}
		if len(args) != len(v.Types) {
			return f.bad(pos, "%s takes %s, got %d", name, plural(len(v.Types), "value"), len(args))
		}
		lit := &hir.EnumLit{Variant: i}
		for j, a := range args {
			o := f.expr(a, nil)
			if o.isBad(c) {
				return o
			}
			x := f.bindValue(o)
			if x.Type().Kind == types.Ref && c.isCopy(x.Type().Elem) && o.cv == nil {
				x = f.take(f.deref(o), "")
			}
			if o.borrows {
				f.use(o, x.Type(), name+"(..)")
			}
			if !c.unify(s, v.Types[j], x.Type(), tps, env) {
				// A value that turns into the type wanted, such as an error.
				if x = f.use(o, c.resolve(en.scope(env), v.Types[j]), name+"(..)"); x.Type() == c.bad {
					return c.badOpd(pos)
				}
			}
			lit.Args = append(lit.Args, x)
		}
		var targs []*types.Type
		for _, tp := range en.d.TypeParams {
			if env[tp.Name] == nil {
				h := f.errf(pos, "can't tell the type of %s here", name)
				if want != nil && want != c.bad {
					h.Msg = "cannot use " + name + " as " + c.ts(want)
				} else {
					h.Help = "give the variable a type: var x " + en.d.Name + "[..] = " + name
				}
				return c.badOpd(pos)
			}
			targs = append(targs, env[tp.Name])
		}
		t := c.typeInst(en, targs, pos)
		lit.T = ht(t, pos)
		return val(lit, t, pos)
	}
	return f.bad(pos, "%s has no variant %s", en.d.Name, name)
}

// ---- selectors ----

// importOf returns the package an identifier names, if no variable hides it.
func (f *fn) importOf(e ast.Expr) *importRef {
	id, ok := e.(*ast.Ident)
	if !ok || f.file == nil || f.file.imports[id.Name] == nil || f.hasVar(id.Name) {
		return nil
	}
	im := f.file.imports[id.Name]
	im.used = true
	return im
}

func (f *fn) hasVar(name string) bool {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if s.vars[name] != nil || s.konst[name] != nil {
				return true
			}
		}
	}
	return false
}

// typeExpr reads an expression as a type if it names one.
func (f *fn) typeExpr(e ast.Expr) ast.TypeExpr {
	switch e := e.(type) {
	case *ast.TypeExprE:
		return e.Type
	case *ast.Ident:
		if f.hasVar(e.Name) || !f.c.isTypeName(&f.tscope, e.Name) {
			return nil
		}
		return &ast.NamedType{Pos: e.Pos, Name: e.Name}
	case *ast.Selector:
		im := f.importOf(e.X)
		if im == nil {
			return nil
		}
		if _, ok := im.pkg.objs[e.Name].(*typeObj); ok {
			return &ast.NamedType{Pos: e.X.Position(), Pkg: e.X.(*ast.Ident).Name, Name: e.Name}
		}
	case *ast.Index:
		nt, ok := f.typeExpr(e.X).(*ast.NamedType)
		if !ok || len(nt.Args) > 0 {
			return nil
		}
		r := *nt
		for _, a := range e.Args {
			t := f.typeExpr(a)
			if t == nil {
				return nil
			}
			r.Args = append(r.Args, t)
		}
		return &r
	case *ast.Unary:
		if t := f.typeExpr(e.X); t != nil && e.Op == "*" {
			return &ast.BoxType{Pos: e.Pos, Elem: t}
		} else if t != nil && e.Op == "&" {
			return &ast.RefType{Pos: e.Pos, Elem: t}
		}
	case *ast.Tuple:
		tt := &ast.TupleType{Pos: e.Pos}
		for _, x := range e.Elems {
			t := f.typeExpr(x)
			if t == nil {
				return nil
			}
			tt.Elems = append(tt.Elems, t)
		}
		return tt
	}
	return nil
}

// enumRef resolves X in X.Variant. ok is false if X isn't an enum type.
func (f *fn) enumRef(x ast.Expr, name string, args []ast.Expr, want *types.Type, pos ast.Pos) (*opd, bool) {
	c := f.c
	nt, ok := f.typeExpr(x).(*ast.NamedType)
	if !ok {
		return nil, false
	}
	to, ok := c.lookupType(&f.tscope, nt, true).(*typeObj)
	if ok && len(nt.Args) == 0 && len(to.d.TypeParams) > 0 {
		if _, isEnum := to.d.Type.(*ast.EnumType); isEnum {
			if t, i := f.variantIn(want, name); t != nil && origin(t) == to {
				return f.variant(t, i, args, pos), true
			}
			return f.inferVariant(to, name, args, nil, pos), true
		}
	}
	t := c.resolve(&f.tscope, nt)
	if t == c.bad {
		return c.badOpd(pos), true
	}
	if t.Kind != types.Enum {
		return f.bad(pos, "%s is a type; %s.%s means nothing", typeString(nt), typeString(nt), name), true
	}
	i := variantIndex(t, name)
	if i < 0 {
		return f.bad(pos, "%s has no variant %s", c.ts(t), name), true
	}
	return f.variant(t, i, args, pos), true
}

func (f *fn) selector(e *ast.Selector, want *types.Type) *opd {
	c := f.c
	if id, ok := e.X.(*ast.Ident); ok {
		if v := f.localVar(id.Name); v != nil && v.fields != nil {
			v.used = true
			switch e.Name {
			case "name":
				return f.strOpd(v.fields.name, e.Pos)
			case "tag":
				return f.strOpd(v.fields.tag, e.Pos)
			case "value":
				r := v.fields.makeValue()
				r.pos = e.Pos
				if r.name == "" {
					r.name = id.Name + ".value"
				}
				return r
			default:
				return f.bad(e.Pos, "%s.%s is not part of a compile-time loop variable: it has name, tag and value", id.Name, e.Name)
			}
		}
	}
	if im := f.importOf(e.X); im != nil {
		return f.pkgMember(im, e, want)
	}
	if o, ok := f.enumRef(e.X, e.Name, nil, want, e.Pos); ok {
		return o
	}
	o := f.expr(e.X, nil)
	if o.isBad(c) {
		return o
	}
	c.noteDot(e.Pos, o.t)
	if r := f.findField(o, e.Name, e.Pos); r != nil {
		return r
	}
	if m, _, _ := f.findMethod(o, e.Name); m != nil {
		return f.bad(e.Pos, "%s is a method and must be called", exprString(e)).
			help(f, "for a function value write func(..) { .. "+exprString(e)+"(..) }")
	}
	return f.noMember(o, e.Name, e.Pos)
}

func (o *opd) help(f *fn, s string) *opd {
	f.c.d.Diags[len(f.c.d.Diags)-1].Help = s
	return o
}

func (f *fn) noMember(o *opd, name string, pos ast.Pos) *opd {
	c := f.c
	t := f.typeOf(o)
	for t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	r := f.bad(pos, "%s has no field or method %s (it's %s)", o.text(), name, an(c.ts(t)))
	other := ""
	recv := ""
	if t.Named != nil {
		if to := origin(t); to != nil {
			recv = to.d.Name
			if to.pkg != nil {
				other = c.otherMethodLabel(to.pkg.path, recv, name)
			}
		}
		if other == "" && recv != "" {
			other = c.otherMethodLabel(strings.TrimSuffix(t.Named.Pkg, "."), recv, name)
		}
	}
	if other == "" && f.pkg != nil && recv != "" {
		other = c.otherMethodLabel(f.pkg.path, recv, name)
	}
	switch {
	case other != "":
		r.help(f, name+" exists only on "+other+"; this build is for "+c.targetLabel())
	case (c.isPrelude(t, "Option") || c.isPrelude(t, "Result")) && f.hasMember(t.Named.Args[0], name):
		r.help(f, "the value inside has it; take it out with ?, match, if Some(x) := .. or .unwrap()")
	case strings.EqualFold(name, "len") || strings.EqualFold(name, "length") || strings.EqualFold(name, "size"):
		r.help(f, "the length is len("+o.text()+")")
	default:
		members := f.memberNames(t)
		if s := closest(name, members); s != "" {
			r.help(f, "did you mean "+s+"?")
		} else if i := slices.IndexFunc(members, func(m string) bool { return strings.EqualFold(m, name) }); i >= 0 {
			r.help(f, "did you mean "+members[i]+"?")
		}
	}
	return r
}

func (f *fn) hasMember(t *types.Type, name string) bool {
	o := val(nil, t, ast.Pos{})
	for t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	if t.Kind == types.Struct {
		for _, fd := range t.Named.Fields {
			if fd.Name == name {
				return true
			}
		}
	}
	o.t = t
	return f.c.method(t, name).obj != nil || f.c.method(f.c.base(t), name).obj != nil
}

func (f *fn) pkgMember(im *importRef, e *ast.Selector, want *types.Type) *opd {
	name := im.pkg.name
	if im.pkg.objs == nil {
		return f.c.badOpd(e.Pos)
	}
	o, ok := im.pkg.objs[e.Name]
	if !ok {
		if im.pkg.path == "fmt" {
			if _, ok := fmtFuncs[e.Name]; ok {
				return f.bad(e.Pos, "fmt.%s must be called", e.Name)
			}
		}
		r := f.bad(e.Pos, "undefined: %s.%s", name, e.Name)
		if label := f.c.otherLabel(im.pkg.path, e.Name); label != "" {
			r.help(f, e.Name+" exists only on "+label+"; this build is for "+f.c.targetLabel())
		} else if s := closest(e.Name, packageMembers(im.pkg)); s != "" {
			r.help(f, "did you mean "+name+"."+s+"?")
		}
		return r
	}
	if !reachable(f.pkg, e.Name) {
		return f.bad(e.Pos, "%s is not exported by package %s", e.Name, name)
	}
	if fo, ok := o.(*funcObj); ok && !f.c.callable(f.pkg, fo) {
		r := f.bad(e.Pos, "%s.%s is a C function, which only its own module can use", name, e.Name)
		r.help(f, "that module can export an Alloy function that calls it")
		return r
	}
	if r, ok := f.osValue(im, e, o, want); ok {
		return r
	}
	return f.object(o, want, e.Pos)
}

// findField looks for a field through borrows and boxes.
func (f *fn) findField(o *opd, name string, pos ast.Pos) *opd {
	if o.t == nil {
		return nil
	}
	c := f.c
	for {
		switch o.t.Kind {
		case types.Struct:
			for i, fd := range o.t.Named.Fields {
				if fd.Name != name {
					continue
				}
				if !f.visible(o.t.Named.Pkg, name) {
					return f.bad(pos, "%s.%s is not exported", o.text(), name)
				}
				if fd.Type == c.bad {
					return c.badOpd(pos)
				}
				c.noteField(o.t, i, pos)
				r := f.field(o, i)
				r.pos = pos
				return r
			}
			if r := f.promotedField(o, name, pos); r != nil {
				return r
			}
		case types.Tuple:
			if i, err := strconv.Atoi(name); err == nil {
				if i >= len(o.t.Elems) {
					return f.bad(pos, "%s has only %s", o.text(), plural(len(o.t.Elems), "part"))
				}
				r := f.field(o, i)
				r.pos = pos
				return r
			}
		}
		if !f.canDeref(o.t) {
			return nil
		}
		if o = f.deref(o); o == nil {
			return nil
		}
	}
}

// visible reports whether a name of another package can be used here.
func (f *fn) visible(owner, name string) bool {
	if exported(name) || f.pkg == nil || f.pkg.prefix == owner || f.file != nil && f.file.generated {
		return true
	}
	if owner == "" || strings.HasPrefix(name, "__") {
		return f.pkg.std()
	}
	return false
}

// ---- index and slice ----

// container derefs o until it is a list, array, string or map.
func (f *fn) container(o *opd) *opd {
	c := f.c
	if o.t == nil {
		o = val(f.toValue(o), f.typeOf(o), o.pos)
	}
	for {
		switch o.t.Kind {
		case types.List, types.Array, types.String:
			return o
		}
		if c.isPrelude(o.t, "Map") {
			return o
		}
		if c.isPrelude(o.t, "__Window") {
			return f.windowList(o)
		}
		if !f.canDeref(o.t) {
			return nil
		}
		if o = f.deref(o); o == nil {
			return nil
		}
	}
}

// indexValue checks an index and converts it to int. n is the known length or -1.
func (f *fn) indexValue(e ast.Expr, n int64) (hir.Expr, *opd) {
	c := f.c
	o := f.noRef(f.expr(e, c.tInt))
	if o.isBad(c) {
		return o.x, o
	}
	if o.cv != nil {
		if o.t == nil || o.t.IsInt() {
			r := *o
			r.t = nil
			if !f.representable(&r, c.tInt) {
				f.errf(o.pos, "an index must be an integer, not %s", f.describe(o))
				return c.badOpd(o.pos).x, c.badOpd(o.pos)
			}
			x := f.constExpr(&r, c.tInt)
			if k, ok := x.(*hir.Const); ok {
				if v := k.V.(int64); v < 0 || n >= 0 && v > n {
					f.errf(o.pos, "index %d is out of range", v)
				}
			}
			return x, o
		}
	}
	if o.t == nil || !o.t.IsInt() {
		f.errf(o.pos, "an index must be an integer, not %s", f.describe(o))
		return c.badOpd(o.pos).x, c.badOpd(o.pos)
	}
	x := f.take(o, "")
	if o.t != c.tInt {
		x = &hir.Conv{T: ht(c.tInt, o.pos), X: x}
	}
	return x, o
}

func (f *fn) index(e *ast.Index, want *types.Type) *opd {
	c := f.c
	if fo, _ := f.funcRef(e.X); fo != nil && !f.isOsValue(e.X) {
		targs, ok := f.typeArgs(e.Args)
		if !ok {
			return c.badOpd(e.Pos)
		}
		return f.funcValue(fo, targs, want, e.Pos)
	}
	if te := f.typeExpr(e.X); te != nil {
		return f.bad(e.Pos, "%s is a type, not a value", exprString(e))
	}
	base := f.expr(e.X, nil)
	if base.isBad(c) {
		return base
	}
	if len(e.Args) != 1 {
		return f.bad(e.Pos, "an index needs exactly one value")
	}
	// A constant string base (a literal, a folded concatenation, or a
	// fields round's f.name) keeps its value here: container would
	// materialise it and lose cv. An in-range constant index folds to a
	// constant byte below instead of a bounds-checked load.
	var constStr string
	hasConstStr := base.cv != nil && base.cv.Kind() == constant.String
	if hasConstStr {
		constStr = constant.StringVal(base.cv)
	}
	o := f.container(base)
	if o == nil {
		return f.bad(e.Pos, "%s can't be indexed (it's %s)", base.text(), an(c.ts(f.noRef(base).t)))
	}
	if o.t.Kind == types.Struct {
		return f.callMethod(o, "get", []arg{{e: e.Args[0]}}, nil, e.Pos)
	}
	n := int64(-1)
	if o.t.Kind == types.Array {
		n = o.t.Len - 1
	}
	i, io := f.indexValue(e.Args[0], n)
	if io.isBad(c) {
		return io
	}
	if hasConstStr && o.t.Kind == types.String && io.cv != nil {
		if idx, exact := constant.Int64Val(constant.ToInt(io.cv)); exact && idx >= 0 && idx < int64(len(constStr)) {
			return konst(constant.MakeInt64(int64(constStr[idx])), utNone, c.tByte, e.Pos)
		}
	}
	return f.elem(o, i, io.cv != nil && n >= 0, e.Pos)
}

func (f *fn) elem(o *opd, i hir.Expr, unchecked bool, pos ast.Pos) *opd {
	p := f.asPlace(o)
	t := f.c.tByte
	ro := p.ro
	if o.t.Kind != types.String {
		t = o.t.Elem
	} else {
		ro = "the bytes of a string can't be assigned to or changed"
	}
	return &opd{x: &hir.Index{T: ht(t, pos), X: p.x, I: i, Unchecked: unchecked}, t: t, pos: pos, place: true, ro: ro, up: p.up, fparam: -1}
}

func (f *fn) slice(e *ast.Slice) *opd {
	c := f.c
	base := f.expr(e.X, nil)
	if base.isBad(c) {
		return base
	}
	// A slice is a borrowed window, even on a constant base with constant
	// bounds: its type stays Ref[string] (or Ref[[]T]) exactly as for a
	// variable base, so ownership and lifetime see the borrow. The folds
	// that want the constant value (strings.Index, clone) recover it from
	// the window with constStringValue instead.
	o := f.container(base)
	if o == nil || o.t.Kind == types.Struct {
		return f.bad(e.Pos, "%s can't be sliced (it's %s)", base.text(), an(c.ts(f.noRef(base).t)))
	}
	n := int64(-1)
	et := c.tString
	if o.t.Kind != types.String {
		et = c.U.List(o.t.Elem)
	}
	if o.t.Kind == types.Array {
		n = o.t.Len
	}
	bound := func(e ast.Expr) (hir.Expr, *opd) {
		if e == nil {
			return nil, nil
		}
		return f.indexValue(e, n)
	}
	loX, _ := bound(e.Lo)
	hiX, _ := bound(e.Hi)
	p := f.asPlace(o)
	w := &hir.Window{Place: p.x, Lo: loX, Hi: hiX}
	w.T = ht(c.U.Ref(et), e.Pos)
	r := val(w, w.Ty, e.Pos)
	r.window, r.src = true, p
	return r
}

// constStringValue reports the constant string an operand denotes: a plain
// constant operand, or a window over a constant base with constant in-range
// bounds (a slice of a slice of a constant included). Out-of-range bounds
// report false, so the runtime window and its panic stand. The operand is
// unchanged: a window keeps its borrowed Ref[string] type and only the
// folds that key on a constant string (strings.Index, clone) consult this.
func constStringValue(o *opd) (string, bool) {
	if o == nil {
		return "", false
	}
	if o.cv != nil && o.cv.Kind() == constant.String {
		return constant.StringVal(o.cv), true
	}
	if w, ok := o.x.(*hir.Window); ok && o.window {
		return constWindowString(w)
	}
	return "", false
}

func constWindowString(w *hir.Window) (string, bool) {
	base, ok := constStringExpr(w.Place)
	if !ok {
		return "", false
	}
	lo, ok := constBound(w.Lo, 0)
	if !ok {
		return "", false
	}
	hi, ok := constBound(w.Hi, int64(len(base)))
	if !ok {
		return "", false
	}
	if lo < 0 || hi < lo || hi > int64(len(base)) {
		return "", false
	}
	return base[lo:hi], true
}

func constStringExpr(x hir.Expr) (string, bool) {
	switch x := x.(type) {
	case *hir.Const:
		s, ok := x.V.(string)
		return s, ok
	case *hir.Temp:
		return constStringExpr(x.X)
	case *hir.Window:
		return constWindowString(x)
	case *hir.Deref:
		return constStringExpr(x.X)
	case *hir.Borrow:
		return constStringExpr(x.Place)
	}
	return "", false
}

func constBound(x hir.Expr, missing int64) (int64, bool) {
	if x == nil {
		return missing, true
	}
	switch x := x.(type) {
	case *hir.Const:
		switch v := x.V.(type) {
		case int64:
			return v, true
		case uint64:
			if v <= 9223372036854775807 {
				return int64(v), true
			}
		}
	case *hir.Conv:
		return constBound(x.X, missing)
	case *hir.Temp:
		return constBound(x.X, missing)
	}
	return 0, false
}

// ---- operators ----

func (f *fn) unary(e *ast.Unary, want *types.Type) *opd {
	c := f.c
	switch e.Op {
	case "&":
		if want != nil && want.Kind == types.Box {
			want = want.Elem
		}
		o := f.expr(e.X, want)
		if o.isBad(c) {
			return o
		}
		if o.place {
			if o.t.Kind == types.Ref {
				o = f.deref(o)
			}
			x := f.borrow(o, false)
			return val(x, x.Type(), e.Pos)
		}
		x := f.toValue(o)
		t := c.U.Box(x.Type())
		return val(&hir.BoxNew{T: ht(t, e.Pos), X: x}, t, e.Pos)
	case "<-":
		o := f.expr(e.X, nil)
		if o.isBad(c) {
			return o
		}
		if ch := f.chanOf(o); ch == nil {
			return f.bad(e.Pos, "can't receive from %s", f.describe(o))
		}
		return f.callMethod(o, "recv", nil, nil, e.Pos)
	}
	o := f.expr(e.X, want)
	if o.isBad(c) {
		return o
	}
	if o.cv != nil && e.Op != "*" {
		return f.foldUnary(e.Op, o, e.Pos)
	}
	if e.Op == "*" {
		if o.t == nil || !f.canDeref(o.t) {
			return f.bad(e.Pos, "* needs a box or a borrow, not %s", f.describe(o))
		}
		if o.t.Kind == types.Ref && o.t.Elem.Kind == types.Box {
			o = f.deref(o)
		}
		if o.t.Kind == types.Box && !c.isCopy(o.t.Elem) {
			if !o.place {
				return f.blockExpr(e.Pos, func() *opd {
					b := f.hidden("box", o)
					return f.moveOf(f.deref(b))
				})
			}
			r := f.deref(o)
			r.box = o.v != nil && o.v.owned && !o.v.byRef
			if r.box {
				r.v = o.v
			}
			return r
		}
		return f.deref(o)
	}
	o = f.noRef(o)
	t := o.t
	ok := false
	switch e.Op {
	case "-", "+":
		ok = t.IsNumber()
	case "^":
		ok = t.IsInt()
	case "!":
		ok = t.Kind == types.Bool
	}
	if !ok {
		return f.bad(e.Pos, "operator %s doesn't work on %s", e.Op, f.describe(o))
	}
	x := f.take(o, "")
	if e.Op != "+" {
		x = &hir.Unary{T: ht(t, e.Pos), Op: e.Op, X: x}
	}
	return val(x, t, e.Pos)
}

// isVariantName reports whether e is a bare variant that needs a type hint.
func (f *fn) isVariantName(e ast.Expr) bool {
	if call, ok := e.(*ast.Call); ok {
		e = call.Fun
	}
	id, ok := e.(*ast.Ident)
	if !ok || f.hasVar(id.Name) || f.pkg == nil {
		return false
	}
	if id.Name == "None" || id.Name == "Err" {
		return true
	}
	return f.pkg.objs[id.Name] == nil && f.c.preludeVariant(id.Name) == nil && f.c.prelude.objs[id.Name] == nil &&
		builtins[id.Name] == nil && exported(id.Name) && f.c.enumWith(f.pkg, id.Name) != nil
}

func (f *fn) binary(e *ast.Binary) *opd {
	if r := f.nilComparison(e); r != nil {
		return r
	}
	c := f.c
	if e.Op == "&&" || e.Op == "||" {
		return f.logic(e)
	}
	var x, y *opd
	if f.isVariantName(e.X) {
		y = f.expr(e.Y, nil)
		x = f.expr(e.X, y.t)
	} else {
		x = f.expr(e.X, nil)
		hint := x.t
		if e.Op == "<<" || e.Op == ">>" {
			hint = nil
		}
		y = f.expr(e.Y, hint)
	}
	if x.isBad(c) || y.isBad(c) {
		return c.badOpd(e.Pos)
	}
	return f.binaryOp(e, x, y)
}

func (f *fn) binaryOp(e *ast.Binary, x, y *opd) *opd {
	c, op, pos := f.c, e.Op, e.Pos
	if x.cv != nil && y.cv != nil {
		return f.foldBinary(e, x, y)
	}
	if x.t != nil && x.t.Kind == types.Never || y.t != nil && y.t.Kind == types.Never {
		return f.bad(pos, "this operand never has a value")
	}
	if x.t != nil {
		x = f.noRef(x)
	}
	if y.t != nil {
		y = f.noRef(y)
	}
	if op == "<<" || op == ">>" {
		return f.shift(e, x, y)
	}
	if op == "==" || op == "!=" {
		if r := f.isVariant(x, y, op, pos); r != nil {
			return r
		}
	}
	mismatch := func() *opd {
		r := f.bad(pos, "mismatched types in %s: %s and %s", shorten(exprString(e)), f.describe(x), f.describe(y))
		tx, ty := f.typeOf(x), f.typeOf(y)
		if tx.Kind == types.Uint8 && ty.Kind == types.String || ty.Kind == types.Uint8 && tx.Kind == types.String {
			r.help(f, "indexing a string gives a byte: compare it with 'a', or take a one-byte string with s[i:i+1]")
		} else if h := c.mismatchHelp(tx, ty); h != "" && (tx.Kind == types.String || ty.Kind == types.String) {
			n, txt := x, y
			if ty.IsNumber() {
				n, txt = y, x
			}
			if op == "+" && txt.t != nil || op == "+" && txt.cv != nil {
				h = "join text with fmt.Sprintf(\"%v%v\", a, b), or turn the number into text with strconv.Itoa(" + orDefault(n.name, "n") + ")"
			}
			r.help(f, h)
		} else if tx.IsNumber() && ty.IsNumber() {
			r.help(f, "convert one of them, for example "+c.ts(tx)+"("+orDefault(y.name, "y")+")")
		} else if tx.Kind == types.Box && tx.Elem == ty {
			r.help(f, "write *"+orDefault(x.name, "x")+" for the value in the box")
		} else if tx.Kind == types.Enum && (c.isPrelude(tx, "Option") || c.isPrelude(tx, "Result")) {
			r.help(f, "take the value out first, with ?, match, .or(default) or .unwrap()")
		}
		return r
	}
	switch {
	case x.t == nil:
		if !f.representable(x, y.t) {
			return mismatch()
		}
		x = f.typed(x, y.t)
	case y.t == nil:
		if !f.representable(y, x.t) {
			return mismatch()
		}
		y = f.typed(y, x.t)
	}
	if x.isBad(c) || y.isBad(c) {
		return c.badOpd(pos)
	}
	if x.t != y.t {
		return mismatch()
	}
	t := x.t
	if isComparison(op) {
		return f.compare(op, x, y, pos)
	}
	if t.Kind == types.String && op == "+" {
		return f.concat(x, y, pos)
	}
	ok := t.IsNumber()
	if op == "%" || op == "&" || op == "|" || op == "^" || op == "&^" {
		ok = t.IsInt()
	}
	if !ok {
		return f.bad(pos, "operator %s doesn't work on %s", op, f.describe(x))
	}
	if (op == "/" || op == "%") && t.IsInt() && y.cv != nil && constant.Sign(y.cv) == 0 {
		return f.bad(y.pos, "division by zero")
	}
	return val(&hir.Binary{T: ht(t, pos), Op: op, X: f.toValue(x), Y: f.toValue(y)}, t, pos)
}

func (f *fn) logic(e *ast.Binary) *opd {
	c := f.c
	x := f.cond(e.X, "operator "+e.Op)
	if x.isBad(c) {
		f.cond(e.Y, "operator "+e.Op)
		return x
	}
	if x.cv != nil && f.pkg != nil && f.pkg.std() { // needs_drop[T]() && ..
		if constant.BoolVal(x.cv) == (e.Op == "||") {
			return x
		}
		return f.cond(e.Y, "operator "+e.Op)
	}
	y := f.cond(e.Y, "operator "+e.Op)
	if y.isBad(c) {
		return y
	}
	if x.cv != nil && y.cv != nil {
		return f.foldBinary(e, x, y)
	}
	return val(&hir.Logic{T: ht(c.tBool, e.Pos), And: e.Op == "&&", X: f.toValue(x), Y: f.toValue(y)}, c.tBool, e.Pos)
}

// cond checks an expression that must be a bool.
func (f *fn) cond(e ast.Expr, what string) *opd {
	c := f.c
	o := f.expr(e, c.tBool)
	if o.isBad(c) || o.t == nil && o.ut == utBool || o.t == c.tNever {
		return o
	}
	if o.t != nil {
		if o = f.noRef(o); o.t.Kind == types.Bool {
			return o
		}
	}
	r := f.bad(e.Position(), "%s needs a bool, not %s", what, f.describe(o))
	if o.t != nil && o.t.IsInt() {
		r.help(f, "compare it: "+orDefault(o.name, "x")+" != 0")
	}
	return r
}

func (f *fn) shift(e *ast.Binary, x, y *opd) *opd {
	c, pos := f.c, e.Pos
	if x.t == nil {
		if x = f.typed(x, c.tInt); x.isBad(c) {
			return x
		}
	}
	if !x.t.IsInt() || y.t != nil && !y.t.IsInt() || y.t == nil && !f.representable(y, c.tInt) {
		return f.bad(pos, "mismatched types in %s: shifts need whole numbers", shorten(exprString(e)))
	}
	t := x.t
	xv := f.toValue(x)
	if y.cv != nil {
		n, exact := constant.Uint64Val(constant.ToInt(y.cv))
		if !exact || constant.Sign(y.cv) < 0 {
			return f.bad(y.pos, "invalid shift count")
		}
		bits := uint64(t.Bits())
		if n >= bits {
			if e.Op == "<<" || !t.IsSigned() {
				return f.blockExpr(pos, func() *opd {
					f.emit(&hir.ExprStmt{X: xv, Pos: pos})
					return f.typed(konst(constant.MakeInt64(0), utInt, nil, pos), t)
				})
			}
			n = bits - 1
		}
		cnt := f.constExpr(konst(constant.MakeUint64(n), utInt, nil, y.pos), t)
		return val(&hir.Binary{T: ht(t, pos), Op: e.Op, X: xv, Y: cnt}, t, pos)
	}
	cnt := f.toValue(y)
	if y.t != c.tUint {
		cnt = &hir.Conv{T: ht(c.tUint, y.pos), X: cnt}
	}
	return val(&hir.Binary{T: ht(t, pos), Op: e.Op, X: xv, Y: cnt}, t, pos)
}

// isVariant handles x == None: a tag test that needs no comparable payload.
func (f *fn) isVariant(x, y *opd, op string, pos ast.Pos) *opd {
	lit := func(o *opd) *hir.EnumLit {
		if o.t == nil {
			return nil
		}
		l, ok := o.x.(*hir.EnumLit)
		if !ok || len(o.t.Named.Variants[l.Variant].Types) > 0 {
			return nil
		}
		return l
	}
	l := lit(y)
	if l == nil {
		x, y = y, x
		l = lit(y)
	}
	if l == nil || x.t != y.t {
		return nil
	}
	b := func(v bool) hir.Expr {
		return &hir.Const{T: ht(f.c.tBool, pos), V: v == (op == "==")}
	}
	m := &hir.Match{T: ht(f.c.tBool, pos), X: f.asPlace(x).x, Exhaustive: true, Arms: []*hir.Arm{
		{Pat: &hir.VariantPat{Type: x.t, Variant: l.Variant}, Body: b(true)},
		{Pat: &hir.WildPat{}, Body: b(false)}}}
	return val(m, f.c.tBool, pos)
}

// concats are the prelude functions that join 2, 3.. strings in one allocation.
var concats = [...]string{2: "__str_concat", 3: "__str_concat3", 4: "__str_concat4", 5: "__str_concat5", 6: "__str_concat6"}

func (f *fn) concat(x, y *opd, pos ast.Pos) *opd {
	c := f.c
	parts := []*opd{x, y}
	if n := len(x.parts); n > 0 && n+1 < len(concats) && harmless(y) {
		parts = append(append([]*opd(nil), x.parts...), y)
	} else if x.cv == nil && !x.place { // a + b + c: grow the first result
		return f.blockExpr(pos, func() *opd {
			s := f.hidden("s", x)
			f.emitCall(pos, f.callMethod(s, "append", []arg{{o: y}}, nil, pos))
			return f.moveOf(s)
		})
	}
	// Of a type like `type ID string` the sum has that type too.
	t, args := c.tString, make([]*opd, len(parts))
	for i, p := range parts {
		if p.t != nil {
			t = f.noRef0(p.t)
		}
		args[i] = f.asString(p)
	}
	call := f.preludeCall(pos, concats[len(parts)], args...)
	call.t = t
	if !call.isBad(c) {
		call.parts = parts
	}
	return call
}

// harmless reports an operand that can't change the operands to its left, which
// stay borrowed while it is worked out if all are joined at once.
func harmless(o *opd) bool { return o.cv != nil || readsOnly(o.x) }

func readsOnly(x hir.Expr) bool {
	all := func(xs ...hir.Expr) bool {
		for _, x := range xs {
			if x != nil && !readsOnly(x) {
				return false
			}
		}
		return true
	}
	switch x := x.(type) {
	case *hir.Borrow:
		return !x.Mut && readsOnly(x.Place)
	case *hir.Window:
		return !x.Mut && all(x.Place, x.Lo, x.Hi)
	case *hir.Index:
		return all(x.X, x.I)
	case *hir.Field:
		return readsOnly(x.X)
	case *hir.Deref:
		return readsOnly(x.X)
	case *hir.Temp:
		return readsOnly(x.X)
	case *hir.Copy:
		return readsOnly(x.Place)
	case *hir.Binary:
		return all(x.X, x.Y)
	case *hir.Unary:
		return readsOnly(x.X)
	case *hir.Conv:
		return readsOnly(x.X)
	case *hir.Call:
		return x.Fn != nil && all(x.Args...)
	case *hir.Var, *hir.Const:
		return true
	}
	return false
}

// ---- tuples and ? ----

func (f *fn) tuple(es []ast.Expr, wants []*types.Type, pos ast.Pos) *opd {
	c := f.c
	lit := &hir.StructLit{}
	var ts []*types.Type
	for i, e := range es {
		var x hir.Expr
		if wants != nil {
			x = f.value(e, wants[i], "part "+itoa(i+1)+" of the tuple")
			if x.Type() != c.bad {
				ts = append(ts, wants[i])
			}
		} else {
			o := f.expr(e, nil)
			x = f.bindValue(o)
			if o.borrows {
				f.use(o, o.t, "a tuple")
			}
			ts = append(ts, x.Type())
		}
		if x.Type() == c.bad {
			return c.badOpd(pos)
		}
		lit.Fields = append(lit.Fields, x)
	}
	t := c.U.Tuple(ts...)
	lit.T = ht(t, pos)
	return val(lit, t, pos)
}

func (f *fn) try(e *ast.Try) *opd {
	c := f.c
	o := f.expr(e.X, nil)
	if o.isBad(c) {
		return o
	}
	if o.t != nil && o.t.Kind == types.Ref && c.isCopy(o.t.Elem) {
		o = f.deref(o)
	}
	isOpt := o.t != nil && c.isPrelude(o.t, "Option")
	if !isOpt && (o.t == nil || !c.isPrelude(o.t, "Result")) {
		h := f.errf(e.Pos, "? needs a Result or an Option, not %s", f.describe(o))
		if o.t != nil && o.t.Kind == types.Ref && o.t.Elem.Kind == types.Enum {
			h.Help = "it's borrowed; .clone() it first, or use match"
		}
		return c.badOpd(e.Pos)
	}
	t := o.t
	want := "Result"
	if isOpt {
		want = "Option"
	}
	if f.result == nil || !c.isPrelude(f.result, want) {
		if f.result == c.bad {
			return c.badOpd(e.Pos)
		}
		if f.infers {
			return f.bad(e.Pos, "the result type of this func isn't known, so ? can't be used").help(f, "write it: func(x T) R { .. }")
		}
		r := f.bad(e.Pos, "? returns the %s from this function, so the function must return %s[..]", map[bool]string{true: "None", false: "error"}[isOpt], want)
		if !isOpt && f.result != nil && c.isPrelude(f.result, "Option") {
			r.help(f, "write .ok()? to drop the error")
		} else if isOpt && f.result != nil && c.isPrelude(f.result, "Result") {
			r.help(f, "write .ok_or(\"message\")? to turn None into an error")
		}
		return r
	}
	x := f.take(o, "?")
	if x.Type() == c.bad {
		return c.badOpd(e.Pos)
	}
	good, badV := 0, 1
	if isOpt {
		good, badV = 1, 0
	}
	vt := t.Named.Args[0]
	okPat := &hir.VariantPat{Type: t, Variant: good}
	var body hir.Expr = f.void(e.Pos).x
	if vt.Kind != types.Void {
		l := &hir.Local{Name: "v", Type: vt, Pos: e.Pos}
		okPat.Args = []hir.Pat{&hir.BindPat{Local: l, Mode: f.bindOwned(vt)}}
		body = f.readLocal(l, e.Pos)
	}
	errPat := &hir.VariantPat{Type: t, Variant: badV}
	ret := &hir.EnumLit{T: ht(f.result, e.Pos), Variant: badV}
	if !isOpt {
		et := t.Named.Variants[1].Types[0]
		l := &hir.Local{Name: "err", Type: et, Pos: e.Pos}
		errPat.Args = []hir.Pat{&hir.BindPat{Local: l, Mode: f.bindOwned(et)}}
		ret.Args = []hir.Expr{f.readLocal(l, e.Pos)}
	}
	m := &hir.Match{T: ht(vt, e.Pos), X: x, ByMove: true, Exhaustive: true, Arms: []*hir.Arm{
		{Pat: okPat, Body: body},
		{Pat: errPat, Body: f.never(e.Pos, &hir.Return{Value: ret, Cancel: true, Pos: e.Pos}), Cold: true},
	}}
	return val(m, vt, e.Pos)
}

func (f *fn) bindOwned(t *types.Type) hir.BindMode {
	if f.c.isCopy(t) {
		return hir.BindCopy
	}
	return hir.BindMove
}

// readLocal copies or moves a compiler-made local.
func (f *fn) readLocal(l *hir.Local, pos ast.Pos) hir.Expr {
	v := &hir.Var{T: ht(l.Type, pos), Local: l}
	if f.c.isCopy(l.Type) {
		return &hir.Copy{T: ht(l.Type, pos), Place: v}
	}
	return &hir.Move{T: ht(l.Type, pos), Place: v}
}

// ---- literals ----

func (f *fn) composite(e *ast.CompositeLit, want *types.Type) *opd {
	c := f.c
	var t *types.Type
	if want != nil && want.Kind == types.Ref {
		want = want.Elem
	}
	switch te := e.Type.(type) {
	case nil:
		if want == nil {
			return f.bad(e.Pos, "this literal needs a type")
		}
		if want.Kind == types.Box {
			o := f.composite(e, want.Elem)
			if o.isBad(c) {
				return o
			}
			return val(&hir.BoxNew{T: ht(want, e.Pos), X: o.x}, want, e.Pos)
		}
		t = want
	case *ast.ArrayType:
		if te.Len == nil {
			et := c.resolve(&f.tscope, te.Elem)
			if et == c.bad {
				return c.badOpd(e.Pos)
			}
			_, n, ok := f.elemIndexes(e.Elems)
			if !ok {
				return c.badOpd(e.Pos)
			}
			t = c.U.Array(n, et)
		} else {
			t = c.resolve(&f.tscope, te)
		}
	case *ast.NamedType:
		if to, ok := c.lookupType(&f.tscope, te, true).(*typeObj); ok && len(te.Args) == 0 && len(to.d.TypeParams) > 0 {
			t = f.inferLiteral(to, e, want)
		} else {
			t = c.resolve(&f.tscope, te)
		}
	default:
		t = c.resolve(&f.tscope, te)
	}
	if t == c.bad {
		for _, el := range e.Elems { // for the unused variable check
			f.quietly(func() { f.expr(el.Value, nil) })
		}
		return c.badOpd(e.Pos)
	}
	switch {
	case c.isPrelude(t, "Map"):
		return f.mapLit(e, t)
	case t.Kind == types.Struct:
		return f.structLit(e, t)
	case t.Kind == types.List, t.Kind == types.Array:
		at, n, ok := f.elemIndexes(e.Elems)
		if !ok {
			return c.badOpd(e.Pos)
		}
		xs := make([]hir.Expr, n)
		for i, el := range e.Elems {
			xs[at[i]] = f.value(el.Value, t.Elem, "a list element")
			if xs[at[i]].Type() == c.bad {
				ok = false
			}
		}
		for i, x := range xs {
			if x == nil {
				z := f.zero(t.Elem, e.Pos, "element "+itoa(i))
				if z.isBad(c) {
					return z
				}
				xs[i] = f.toValue(z)
			}
		}
		if !ok {
			return c.badOpd(e.Pos)
		}
		if t.Kind == types.List {
			return val(&hir.ListLit{T: ht(t, e.Pos), Elems: xs}, t, e.Pos)
		}
		if int64(len(xs)) > t.Len {
			return f.bad(e.Pos, "%d elements for %s", len(xs), c.ts(t))
		}
		if len(xs) == 0 && t.Len > 0 {
			return f.zero(t, e.Pos, "an element")
		}
		if t.Len-int64(len(xs)) > 1<<16 {
			return f.bad(e.Pos, "give all elements, or none")
		}
		for int64(len(xs)) < t.Len {
			z := f.zero(t.Elem, e.Pos, "an element")
			xs = append(xs, f.toValue(z))
		}
		return val(&hir.ArrayLit{T: ht(t, e.Pos), Elems: xs}, t, e.Pos)
	}
	if t.Kind == types.Enum {
		return f.bad(e.Pos, "%s is an enum; write %s.Variant(..)", c.ts(t), c.ts(t))
	}
	return f.bad(e.Pos, "%s can't be written with { }", c.ts(t))
}

// elemIndexes gives the index of each element of a list or array literal, where
// a constant key sets the index as in Go, and the length they need.
func (f *fn) elemIndexes(es []ast.KeyedElem) (at []int64, n int64, ok bool) {
	next := int64(0)
	var seen map[int64]bool
	for _, el := range es {
		if el.Key != nil {
			o := f.expr(el.Key, f.c.tInt)
			if o.isBad(f.c) {
				return nil, 0, false
			}
			if o.cv == nil || constant.ToInt(o.cv).Kind() != constant.Int {
				f.errf(el.Key.Position(), "the key of a list element is a constant index, not %s", f.describe(o))
				return nil, 0, false
			}
			k, exact := constant.Int64Val(constant.ToInt(o.cv))
			if !exact {
				k = -1
			}
			if k < 0 || k >= 1<<16 {
				f.errf(el.Key.Position(), "index %d is out of range", k)
				return nil, 0, false
			}
			next = k
			if seen == nil {
				seen = map[int64]bool{}
				for _, i := range at {
					seen[i] = true
				}
			}
		}
		if seen[next] {
			f.errf(el.Value.Position(), "element %d is given twice", next)
			return nil, 0, false
		}
		if seen != nil {
			seen[next] = true
		}
		at = append(at, next)
		next++
		n = max(n, next)
	}
	return at, n, true
}

// quietly runs a check only for its side effects on names.
func (f *fn) quietly(body func()) {
	n := len(f.c.d.Diags)
	w := len(f.c.d.Warnings)
	body()
	f.c.dropFnDiags(n)
	f.c.d.Warnings = f.c.d.Warnings[:w]
}

func (f *fn) structLit(e *ast.CompositeLit, t *types.Type) *opd {
	c := f.c
	if c.isIface(t) {
		return f.bad(e.Pos, "%s is an interface: write the value of a type that has its methods", c.ts(t))
	}
	lit := &hir.StructLit{T: ht(t, e.Pos), Fields: make([]hir.Expr, len(t.Named.Fields))}
	keyed := len(e.Elems) > 0 && e.Elems[0].Key != nil
	if len(e.Elems) > 0 && !keyed && len(e.Elems) != len(lit.Fields) {
		return f.bad(e.Pos, "%s has %s, got %d values", c.ts(t), plural(len(lit.Fields), "field"), len(e.Elems))
	}
	ordered, last, ok := true, -1, true
	var order []int
	for i, el := range e.Elems {
		at := i
		if keyed != (el.Key != nil) {
			return f.bad(el.Value.Position(), "give either all fields names or none")
		}
		if keyed {
			id, isID := el.Key.(*ast.Ident)
			at = -1
			for j, fd := range t.Named.Fields {
				if isID && fd.Name == id.Name {
					at = j
				}
			}
			if at < 0 {
				h := f.errf(el.Key.Position(), "%s has no field %s", c.ts(t), exprString(el.Key))
				for _, fd := range t.Named.Fields {
					if strings.EqualFold(fd.Name, exprString(el.Key)) {
						h.Help = "did you mean " + fd.Name + "?"
					}
				}
				f.quietly(func() { f.expr(el.Value, nil) })
				ok = false
				continue
			}
		}
		fd := t.Named.Fields[at]
		if keyed {
			c.noteField(t, at, el.Key.Position())
		}
		if !f.visible(t.Named.Pkg, fd.Name) {
			f.errf(el.Value.Position(), "field %s of %s is not exported", fd.Name, c.ts(t))
			ok = false
		}
		if lit.Fields[at] != nil {
			f.errf(el.Value.Position(), "field %s is given twice", fd.Name)
		}
		x := f.value(el.Value, fd.Type, "field "+fd.Name)
		ok = ok && x.Type() != c.bad
		lit.Fields[at] = x
		ordered = ordered && at > last
		last = at
		order = append(order, at)
	}
	// A value that has something to close is made by its package alone: the empty
	// os.File would be standard input.
	if o := origin(t); ok && t.Named.DropFn != "" && o != nil && o.pkg.kind != pkgUser {
		for i, x := range lit.Fields {
			if name := t.Named.Fields[i].Name; x == nil && !f.visible(t.Named.Pkg, name) {
				return f.bad(e.Pos, "%s can only be made by the functions of its package: its field %s is not exported", c.ts(t), name)
			}
		}
	}
	for i, x := range lit.Fields {
		if x == nil {
			z := f.zero(t.Named.Fields[i].Type, e.Pos, "field "+t.Named.Fields[i].Name+" of "+c.ts(t))
			if z.isBad(c) {
				ok = false
				continue
			}
			lit.Fields[i] = f.toValue(z)
		}
	}
	if !ok {
		return c.badOpd(e.Pos)
	}
	if ordered {
		return val(lit, t, e.Pos)
	}
	// Fields given in another order: evaluate them as written.
	effects := 0
	for _, x := range lit.Fields {
		if !pure(x) {
			effects++
		}
	}
	if effects < 2 {
		return val(lit, t, e.Pos)
	}
	return f.blockExpr(e.Pos, func() *opd {
		for _, at := range order {
			if x := lit.Fields[at]; !pure(x) {
				l := &hir.Local{Name: t.Named.Fields[at].Name, Type: x.Type(), Pos: e.Pos}
				f.emit(&hir.Let{Local: l, Init: x, Pos: e.Pos, Extend: x.Type().HoldsBorrow()})
				lit.Fields[at] = f.readLocal(l, e.Pos)
			}
		}
		return val(lit, t, e.Pos)
	})
}

// pure reports whether an expression only reads variables.
func pure(x hir.Expr) bool {
	switch x := x.(type) {
	case nil, *hir.Const, *hir.Var, *hir.FuncRef, *hir.Repeat:
		return true
	case *hir.Copy:
		return pure(x.Place)
	case *hir.Move:
		return pure(x.Place)
	case *hir.Borrow:
		return pure(x.Place)
	case *hir.Field:
		return pure(x.X)
	case *hir.Deref:
		return pure(x.X)
	}
	return false
}

func (f *fn) mapLit(e *ast.CompositeLit, t *types.Type) *opd {
	return f.blockExpr(e.Pos, func() *opd {
		m := f.hidden("m", f.zero(t, e.Pos, ""))
		for _, el := range e.Elems {
			if el.Key == nil {
				return f.bad(el.Value.Position(), "map literals need a key: value pair")
			}
			f.emitCall(el.Value.Position(), f.callMethod(m, "insert", []arg{{e: el.Key}, {e: el.Value}}, nil, el.Key.Position()))
		}
		return f.moveOf(m)
	})
}

// inferLiteral finds the type arguments of Stack{items: xs}.
func (f *fn) inferLiteral(to *typeObj, e *ast.CompositeLit, want *types.Type) *types.Type {
	c := f.c
	if want != nil && origin(want) == to {
		return want
	}
	st, ok := to.d.Type.(*ast.StructType)
	tps, env := map[string]bool{}, map[string]*types.Type{}
	for _, tp := range to.d.TypeParams {
		tps[tp.Name] = true
	}
	if ok {
		for i, el := range e.Elems {
			var ft ast.TypeExpr
			for j, fd := range st.Fields {
				if el.Key == nil && i == j || el.Key != nil && exprString(el.Key) == fd.Name {
					ft = fd.Type
				}
			}
			if ft != nil && !f.isVariantName(el.Value) {
				f.quietly(func() {
					o := f.expr(el.Value, nil)
					t := f.typeOf(o)
					if t.Kind == types.Ref {
						t = t.Elem
					}
					c.unify(to.scope(nil), ft, t, tps, env)
				})
			}
		}
	}
	var args []*types.Type
	for _, tp := range to.d.TypeParams {
		if env[tp.Name] == nil || env[tp.Name] == c.bad {
			f.errf(e.Pos, "can't tell the type argument %s of %s here", tp.Name, to.d.Name).Help = "write it: " + to.d.Name + "[int]{..}"
			return c.bad
		}
		args = append(args, env[tp.Name])
	}
	return c.typeInst(to, args, e.Pos)
}
