package check

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Spellings a Go programmer writes, turned into what the language means by
// them.

// mapGrows lists the list methods that may create the map entry they add to.
var mapGrows = map[string]bool{"append": true, "extend": true, "insert": true}

// mapListCall handles m[k].append(v): the list of k, empty if k is new, as
// m[k] += v starts from zero.
func (f *fn) mapListCall(x ast.Expr, name string, args []arg, pos ast.Pos) (*opd, bool) {
	if !mapGrows[name] {
		return nil, false
	}
	return f.withMapList(x, pos, nil, func(list *opd) *opd { return f.callMethod(list, name, args, nil, pos) })
}

// withMapList runs use on the list at m[k], where it is; a missing one starts
// empty. It reports false if x is no such list, or not one of the type want.
func (f *fn) withMapList(x ast.Expr, pos ast.Pos, want *types.Type, use func(list *opd) *opd) (*opd, bool) {
	c := f.c
	n := len(c.d.Diags)
	m, k := f.mapIndex(x)
	if m == nil || !c.isPrelude(m.t, "Map") || m.t.Named.Args[1].Kind != types.List || want != nil && m.t.Named.Args[1] != want {
		c.dropFnDiags(n)
		return nil, false
	}
	h := c.method(m.t, "__entry")
	if h.obj == nil {
		return nil, false
	}
	return f.blockExpr(pos, func() *opd {
		z := f.zero(m.t.Named.Args[1], pos, "m[k].append(x)")
		m.tempOK = true
		r := f.callFunc(h.obj, h.env, m, []arg{{e: k}, {o: z}}, nil, nil, pos)
		if r.isBad(c) {
			return r
		}
		return use(f.deref(f.hidden("e", r)))
	}), true
}

// mapListAssign handles m[k] = append(m[k], v...), and fmt.Append likewise.
func (f *fn) mapListAssign(lhs ast.Expr, rhs arg, pos ast.Pos) bool {
	call, ok := rhs.e.(*ast.Call)
	if ok && repeatable(lhs) {
		if name, ok := f.fmtAppendTo(lhs, call); ok {
			o, ok := f.withMapList(lhs, pos, f.c.U.List(f.c.tByte), func(list *opd) *opd {
				list.name = exprString(lhs)
				return f.fmtInto(name, argsOf(call.Args[1:]), call.Fun.(*ast.Selector).X.Position(), list)
			})
			if ok {
				f.emitOK(pos, o)
			}
			return ok
		}
	}
	if !ok || len(call.Args) < 2 {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "append" || f.hasVar("append") || !repeatable(lhs) || exprString(call.Args[0]) != exprString(lhs) {
		return false
	}
	name := "append"
	if call.Spread {
		name = "extend"
	} else if len(call.Args) > 2 {
		return false
	}
	o, ok := f.mapListCall(lhs, name, argsOf(call.Args[1:]), pos)
	if ok {
		f.emitOK(pos, o)
	}
	return ok
}

// osValue lets os.Args, os.Stdin, os.Stdout and os.Stderr be written as the
// values they are in Go. They are functions, so this calls them.
func (f *fn) osValue(im *importRef, e *ast.Selector, o any, want *types.Type) (*opd, bool) {
	fo, ok := o.(*funcObj)
	if !ok || im.pkg.kind != pkgStd || want != nil && want.Kind == types.Func {
		return nil, false
	}
	switch im.pkg.path + "." + e.Name {
	case "os.Args", "os.Stdin", "os.Stdout", "os.Stderr", "encoding/base64.StdEncoding", "encoding/base64.URLEncoding", "encoding/base64.RawStdEncoding", "encoding/base64.RawURLEncoding":
		return f.callFunc(fo, nil, nil, nil, nil, nil, e.Pos), true
	}
	return nil, false
}

// isFmtWrite reports whether e is a call of fmt.Fprint, Fprintf or Fprintln,
// whose result Go programmers leave unread.
func (f *fn) isFmtWrite(e ast.Expr) bool {
	call, ok := e.(*ast.Call)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.Selector)
	if !ok {
		return false
	}
	switch sel.Name {
	case "Fprint", "Fprintf", "Fprintln":
		im := f.importOf(sel.X)
		return im != nil && im.pkg.path == "fmt" && im.pkg.kind == pkgStd
	}
	return false
}

// isOsValue reports whether e is os.Args, which is indexed like a list and not
// instantiated like a generic function.
func (f *fn) isOsValue(e ast.Expr) bool {
	s, ok := e.(*ast.Selector)
	if !ok || s.Name != "Args" {
		return false
	}
	im := f.importOf(s.X)
	return im != nil && im.pkg.path == "os" && im.pkg.kind == pkgStd
}

// neverReturns types a call of os.Exit as panic is typed, so it can end a
// function or a match arm that needs a value.
func (f *fn) neverReturns(call *opd, pos ast.Pos) *opd {
	return f.blockExpr(pos, func() *opd {
		f.emit(&hir.ExprStmt{X: call.x, Pos: pos})
		return biPanic(f, &bcall{name: "panic", args: []arg{{o: f.strOpd("os.Exit returned", pos)}}, pos: pos})
	})
}

// repeatable reports whether writing e twice means the same as evaluating it
// once, as in m[len(w)] = append(m[len(w)], w).
func repeatable(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Index:
		return repeatable(e.X) && len(e.Args) == 1 && repeatable(e.Args[0])
	case *ast.Selector:
		return repeatable(e.X)
	case *ast.Unary:
		return repeatable(e.X)
	case *ast.Binary:
		return repeatable(e.X) && repeatable(e.Y)
	case *ast.Call:
		id, ok := e.Fun.(*ast.Ident)
		return ok && id.Name == "len" && len(e.Args) == 1 && simplePlace(e.Args[0])
	}
	return simplePlace(e)
}
