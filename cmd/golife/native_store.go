package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/summary"
)

// storedReferenceGaps contains the references the native tracker loses (#121).
// The tracker follows a reference only through a variable: `x := y`, a
// reslice of y, an address into y, a parameter and a closure capture. A
// reference that goes anywhere else can be used after y's release without an
// event, so each such place is a gap. The second result lists, per file base
// name, the expressions that hand a reference on: storage a field owns has a
// second owner from there on, so the instrumentation stops claiming its
// release.
//
// Loads need no gap: whatever they read was put there by a store this pass
// has already reported, or by an allocation that the instrumentation registers
// for its place (or reports when the place is set to nil).
func storedReferenceGaps(pkg *packages.Package, stderr io.Writer) ([]string, map[string]map[nativetransform.Span]bool) {
	if pkg == nil || pkg.TypesInfo == nil || pkg.Fset == nil {
		return nil, nil // opaqueChannelGaps reports missing type information
	}
	c := &storeChecker{pkg: pkg, info: pkg.TypesInfo, seen: map[string]bool{}, leaving: map[string]map[nativetransform.Span]bool{}}
	for _, f := range pkg.Syntax {
		c.file(f)
	}
	sort.Strings(c.out)
	for _, g := range c.out {
		fmt.Fprintf(stderr, "native shadow gap: %s\n", g)
	}
	return c.out, c.leaving
}

type storeChecker struct {
	pkg   *packages.Package
	info  *types.Info
	out   []string
	seen  map[string]bool
	stack []ast.Node
	// leaving is the second result of storedReferenceGaps.
	leaving map[string]map[nativetransform.Span]bool
}

// leaves reports a gap for a node that hands a reference on.
func (c *storeChecker) leaves(n ast.Node, what string) {
	c.gap(n, what)
	start, end := c.pkg.Fset.PositionFor(n.Pos(), false), c.pkg.Fset.PositionFor(n.End(), false)
	file := filepath.Base(start.Filename)
	if c.leaving[file] == nil {
		c.leaving[file] = map[nativetransform.Span]bool{}
	}
	c.leaving[file][nativetransform.Span{Start: start.Offset, End: end.Offset}] = true
}

func (c *storeChecker) gap(n ast.Node, what string) {
	p := c.pkg.Fset.Position(n.Pos())
	msg := fmt.Sprintf("reference leaves tracked variables at %s:%d (%s): later use is not observed", filepath.Base(p.Filename), p.Line, what)
	if !c.seen[msg] {
		c.seen[msg] = true
		c.out = append(c.out, msg)
	}
}

// holdsReference reports whether a value of type t can refer to storage the
// tracker may release. Strings are immutable, channels are covered by the
// boundary rule, function literals are instrumented where they are written,
// and an interface's content is reported where it was converted.
func (c *storeChecker) holdsReference(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	switch u := t.(type) {
	case *types.Pointer, *types.Slice, *types.Map, *types.TypeParam:
		return true
	case *types.Basic:
		return u.Kind() == types.UnsafePointer
	case *types.Named:
		if _, ok := u.Underlying().(*types.Struct); ok && u.Obj().Pkg() != c.pkg.Types {
			return false // another package's struct gets ours only through a reported call or literal
		}
		if seen == nil {
			seen = map[types.Type]bool{}
		}
		if seen[u] {
			return false
		}
		seen[u] = true
		return c.holdsReference(u.Underlying(), seen)
	case *types.Array:
		return c.holdsReference(u.Elem(), seen)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if c.holdsReference(u.Field(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

// carries reports whether e may hand on a reference that already exists.
// Allocations, literals (whose elements are checked themselves) and call
// results (checked at the callee's return or the call's arguments) do not.
func (c *storeChecker) carries(e ast.Expr) bool {
	e = unparen(e)
	tv := c.info.Types[e]
	if tv.IsNil() || tv.Value != nil || !c.holdsReference(c.info.TypeOf(e), nil) {
		return false
	}
	switch x := e.(type) {
	case *ast.CompositeLit, *ast.FuncLit:
		return false
	case *ast.UnaryExpr:
		if _, lit := unparen(x.X).(*ast.CompositeLit); lit && x.Op == token.AND {
			return false
		}
	case *ast.CallExpr:
		if c.isType(x.Fun) {
			return len(x.Args) == 1 && c.carries(x.Args[0])
		}
		// append's result is its first operand's storage.
		return c.builtin(x) == "append" && c.carries(x.Args[0])
	}
	return true
}

func (c *storeChecker) isType(e ast.Expr) bool { return c.info.Types[e].IsType() }

func (c *storeChecker) builtin(call *ast.CallExpr) string {
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

// flow checks a value handed to a destination of type dst. followed says the
// tracker observes the destination.
func (c *storeChecker) flow(e ast.Expr, dst types.Type, followed bool, what string) {
	if e == nil || !c.carries(e) {
		return
	}
	if dst != nil && types.IsInterface(dst) {
		if _, param := types.Unalias(dst).(*types.TypeParam); !param {
			c.leaves(e, "converted to an interface")
			return
		}
	}
	if !followed {
		c.leaves(e, what)
	}
}

// followedForm mirrors the transformer's noteAliases.
func followedForm(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SliceExpr:
		_, ok := x.X.(*ast.Ident)
		return ok
	case *ast.UnaryExpr:
		if x.Op != token.AND {
			return false
		}
		for t := x.X; ; {
			switch s := t.(type) {
			case *ast.IndexExpr:
				t = s.X
			case *ast.SelectorExpr:
				t = s.X
			case *ast.ParenExpr:
				t = s.X
			default:
				_, ok := t.(*ast.Ident)
				return ok && t != x.X // &y itself is the variable, not its storage
			}
		}
	}
	return false
}

// loaded reports an expression that reads a reference out of storage or
// receives it from a call; see storedReferenceGaps for why that is no gap.
func (c *storeChecker) loaded(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.IndexExpr, *ast.SelectorExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.CompositeLit, *ast.FuncLit:
		return true
	case *ast.UnaryExpr:
		_, lit := x.X.(*ast.CompositeLit)
		return x.Op == token.ARROW || lit
	case *ast.SliceExpr:
		return c.loaded(x.X)
	case *ast.CallExpr:
		return !c.isType(x.Fun) && c.builtin(x) == ""
	}
	return false
}

// bind checks `lhs = rhs`. aliases is false where the transformer does not
// look for one: a var declaration or an if, switch or for header.
func (c *storeChecker) bind(lhs, rhs ast.Expr, aliases bool) {
	id, local := lhs.(*ast.Ident)
	if local && id.Name == "_" {
		return
	}
	if call, ok := unparen(rhs).(*ast.CallExpr); ok && c.builtin(call) == "append" {
		// Appended elements are checked at the call; growing a slice in
		// place hands on nothing new.
		if types.ExprString(lhs) == types.ExprString(unparen(call.Args[0])) {
			return
		}
	}
	if s, ok := unparen(rhs).(*ast.SliceExpr); ok && types.ExprString(lhs) == types.ExprString(s.X) {
		return
	}
	if local {
		o := c.info.ObjectOf(id)
		local = o != nil && o.Parent() != c.pkg.Types.Scope()
	}
	followed := local && (aliases && followedForm(rhs) || c.loaded(rhs))
	what := "stored in a field, element or package variable"
	if local {
		what = "aliased by an expression the tracker does not follow"
	}
	c.flow(rhs, c.info.TypeOf(lhs), followed, what)
}

func (c *storeChecker) file(f *ast.File) {
	unfollowed := map[ast.Stmt]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			c.stack = c.stack[:len(c.stack)-1]
			return true
		}
		c.stack = append(c.stack, n)
		switch n := n.(type) {
		case *ast.ForStmt:
			unfollowed[n.Init], unfollowed[n.Post] = true, true
		case *ast.IfStmt:
			unfollowed[n.Init] = true
		case *ast.SwitchStmt:
			unfollowed[n.Init] = true
		case *ast.TypeSwitchStmt:
			unfollowed[n.Init] = true
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i := range n.Lhs {
					c.bind(n.Lhs[i], n.Rhs[i], !unfollowed[n])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i := range n.Names {
					c.bind(n.Names[i], n.Values[i], false)
				}
			}
		case *ast.CompositeLit:
			isMap := false // elsewhere a key is a field name or an index
			if t := c.info.TypeOf(n); t != nil {
				_, isMap = t.Underlying().(*types.Map)
			}
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if isMap {
						c.flow(kv.Key, nil, false, "used as a map key")
					}
					e = kv.Value
				}
				c.flow(e, nil, false, "stored in a composite literal")
			}
		case *ast.SendStmt:
			c.flow(n.Value, nil, false, "sent over a channel")
		case *ast.UnaryExpr:
			if id, ok := unparen(n.X).(*ast.Ident); ok && n.Op == token.AND && c.holdsReference(c.info.TypeOf(id), nil) {
				if _, v := c.info.Uses[id].(*types.Var); v && !c.decoderArg() {
					c.gap(n, "address of a reference variable taken")
				}
			}
		case *ast.ReturnStmt:
			c.returns(n)
		case *ast.CallExpr:
			c.call(n)
		case *ast.SelectorExpr:
			c.methodValue(n)
		}
		return true
	})
}

// decoderArg reports whether the node on top of the stack is an argument of a
// decoder, which keeps no reference to its destination.
func (c *storeChecker) decoderArg() bool {
	if len(c.stack) < 2 {
		return false
	}
	call, ok := c.stack[len(c.stack)-2].(*ast.CallExpr)
	if !ok {
		return false
	}
	f := c.callee(call)
	if f == nil {
		return false
	}
	for i, a := range call.Args {
		if a == c.stack[len(c.stack)-1] {
			_, ok := summary.DecoderTarget(f.FullName(), i)
			return ok
		}
	}
	return false
}

// callee returns the statically called function or method, or nil.
func (c *storeChecker) callee(call *ast.CallExpr) *types.Func {
	fun := unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	switch x := fun.(type) {
	case *ast.Ident:
		f, _ := c.info.Uses[x].(*types.Func)
		return f
	case *ast.SelectorExpr:
		if s := c.info.Selections[x]; s != nil {
			if s.Kind() == types.FieldVal || types.IsInterface(s.Recv()) {
				return nil
			}
		}
		f, _ := c.info.Uses[x.Sel].(*types.Func)
		return f
	}
	return nil
}

// keepsNoReference lists callees that read their arguments and keep none.
func keepsNoReference(f *types.Func) bool {
	if _, ok := summary.Package(f.FullName()); ok {
		return true
	}
	name := f.Name()
	return f.Pkg() != nil && f.Pkg().Path() == "fmt" &&
		(strings.HasPrefix(name, "Print") || strings.HasPrefix(name, "Sprint") || strings.HasPrefix(name, "Fprint"))
}

func (c *storeChecker) call(call *ast.CallExpr) {
	if c.isType(call.Fun) {
		return // a conversion is checked where its result goes
	}
	switch c.builtin(call) {
	case "":
	case "append":
		if !call.Ellipsis.IsValid() {
			for _, a := range call.Args[1:] {
				c.flow(a, nil, false, "appended as an element")
			}
		}
		return
	case "panic":
		c.flow(call.Args[0], nil, false, "passed to panic")
		return
	default:
		return
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
		if b, ok := c.info.Uses[sel.Sel].(*types.Builtin); ok {
			switch b.Name() {
			case "Alignof", "Offsetof", "Sizeof":
				return // package unsafe: the operand is not evaluated
			}
		}
	}
	if _, lit := unparen(call.Fun).(*ast.FuncLit); !lit {
		f := c.callee(call)
		if f == nil || f.Pkg() != c.pkg.Types {
			if f != nil && (keepsNoReference(f) || f.Pkg() != nil && f.Pkg().Path() == "sync") {
				return
			}
			for i, a := range call.Args {
				if f != nil {
					if _, ok := summary.DecoderTarget(f.FullName(), i); ok {
						continue
					}
				}
				c.flow(a, nil, false, "passed to "+types.ExprString(call.Fun)+", which is not instrumented")
			}
			return
		}
		// Parameters are tracked, receivers are not.
		if recv := f.Type().(*types.Signature).Recv(); recv != nil && c.holdsReference(recv.Type(), nil) && !c.neverAllocated(call.Fun) {
			c.gap(call, "method receiver of "+types.ExprString(call.Fun))
		}
	}
	sig, _ := c.info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if sig == nil {
		return
	}
	for i, a := range call.Args {
		last := sig.Params().Len() - 1
		switch {
		case sig.Variadic() && i >= last && !call.Ellipsis.IsValid():
			c.flow(a, nil, false, "passed as a variadic element")
		case i <= last:
			c.flow(a, sig.Params().At(i).Type(), true, "")
		}
	}
}

// neverAllocated reports a method call on a `var w T` that is never assigned
// as a whole: the tracker registers no storage for it, so releases none.
func (c *storeChecker) neverAllocated(fun ast.Expr) bool {
	sel, ok := unparen(fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := c.info.Uses[id].(*types.Var)
	if !ok {
		return false
	}
	if _, ok := v.Type().Underlying().(*types.Struct); !ok {
		return false
	}
	declared, assigned := false, false
	for _, f := range c.pkg.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for _, name := range n.Names {
					if c.info.Defs[name] == v {
						declared = len(n.Values) == 0
					}
				}
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					if id, ok := unparen(l).(*ast.Ident); ok && c.info.ObjectOf(id) == v {
						assigned = true
					}
				}
			}
			return true
		})
	}
	return declared && !assigned
}

// methodValue reports `x.m` used as a value: it binds x's storage.
func (c *storeChecker) methodValue(sel *ast.SelectorExpr) {
	s := c.info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return
	}
	if call, ok := c.stack[len(c.stack)-2].(*ast.CallExpr); ok && unparen(call.Fun) == ast.Expr(sel) {
		return
	}
	if c.holdsReference(s.Recv(), nil) || c.holdsReference(c.info.TypeOf(sel.X), nil) {
		c.gap(sel, "bound as the receiver of a method value")
	}
}

// returns checks each result. A local that only ever held fresh storage moves
// its ownership to the caller, which registers it.
func (c *storeChecker) returns(r *ast.ReturnStmt) {
	var body *ast.BlockStmt
	var sig *types.Signature
	for i := len(c.stack) - 1; i >= 0 && body == nil; i-- {
		switch f := c.stack[i].(type) {
		case *ast.FuncDecl:
			body = f.Body
			if o, ok := c.info.Defs[f.Name].(*types.Func); ok {
				sig = o.Type().(*types.Signature)
			}
		case *ast.FuncLit:
			body = f.Body
			sig, _ = c.info.TypeOf(f).(*types.Signature)
		}
	}
	if sig == nil {
		return
	}
	if len(r.Results) == 0 {
		for i := 0; i < sig.Results().Len(); i++ {
			if v := sig.Results().At(i); v.Name() != "" && c.holdsReference(v.Type(), nil) && !c.onlyFresh(body, v) {
				c.leaves(r, "returned in a named result")
			}
		}
		return
	}
	if len(r.Results) != sig.Results().Len() {
		return // a forwarded call, checked in the callee
	}
	for i, e := range r.Results {
		if id, ok := unparen(e).(*ast.Ident); ok {
			if v, ok := c.info.Uses[id].(*types.Var); ok && v.Pos() >= body.Pos() && c.onlyFresh(body, v) {
				continue
			}
		}
		c.flow(e, sig.Results().At(i).Type(), false, "returned")
	}
}

// onlyFresh reports whether every value v is given in body is new storage, or
// v grown or resliced.
func (c *storeChecker) onlyFresh(body *ast.BlockStmt, v *types.Var) bool {
	fresh := true
	is := func(e ast.Expr) bool {
		id, ok := unparen(e).(*ast.Ident)
		return ok && c.info.ObjectOf(id) == v
	}
	check := func(l, r ast.Expr) {
		if !is(l) {
			return
		}
		switch x := unparen(r).(type) {
		case *ast.SliceExpr:
			fresh = fresh && is(x.X)
		case *ast.CallExpr:
			fresh = fresh && (!c.carries(x) || c.builtin(x) == "append" && is(x.Args[0]))
		default:
			fresh = fresh && !c.carries(x)
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i := range n.Lhs {
					check(n.Lhs[i], n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i := range n.Names {
					check(n.Names[i], n.Values[i])
				}
			}
		}
		return true
	})
	return fresh
}
