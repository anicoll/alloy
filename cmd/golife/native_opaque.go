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
)

// opaqueChannelGaps implements the NATIVE-OPAQUE-001 containment. The native
// transformer stamps channel operations only in the analysed package's own
// files, so any channel operation performed by other code is invisible and
// can pair a receive with the wrong stamp (a false "no violations").
//
// The rule is positive: every expression whose type contains a channel must
// occur in one of the allowed contexts below. Any other use is a named gap
// ("channel crosses uninstrumented boundary at file:line (context)") that
// marks the run incomplete.
//
// Allowed contexts for a channel-containing expression e:
//   - operand of an instrumented send, receive, range, close, len or cap
//     (the value being sent is NOT allowed: a channel sent over a channel is a gap);
//   - assigned or declared into a variable (local or package-level, or blank) of the package,
//     whose type still contains a channel (no interface);
//   - argument to a static call of a top-level function, or of a method with
//     a concrete receiver, declared in the package, into a parameter whose
//     type still contains a channel; returned from a function or closure of
//     the package into a result whose type still contains a channel;
//   - compared with nil; operand of a field selection, index, slice, address
//     or dereference (the derived expression is checked on its own);
//   - callee of a static own call, or of an immediately invoked closure.
//
// Independently, a channel-containing value must not originate in opaque
// code (result of a non-own call, field of another package's struct, variable
// of another package, type assertion out of an interface), and a generic
// instantiated with a channel-containing type argument is a gap. Without type
// information the run gets a single gap.
func opaqueChannelGaps(pkg *packages.Package, stderr io.Writer) []string {
	gaps := opaqueChannelGapsOf(pkg)
	for _, g := range gaps {
		fmt.Fprintf(stderr, "native shadow gap: %s\n", g)
	}
	return gaps
}

func opaqueChannelGapsOf(pkg *packages.Package) []string {
	if pkg == nil || pkg.TypesInfo == nil || pkg.Types == nil || pkg.Fset == nil || len(pkg.Syntax) == 0 {
		return []string{"channel crosses uninstrumented boundary: type information unavailable, so channel flow out of the package cannot be ruled out"}
	}
	c := &opaqueChecker{pkg: pkg, info: pkg.TypesInfo, seen: map[string]bool{}, bodiless: map[types.Object]bool{}}
	for _, f := range pkg.Syntax {
		c.preScan(f)
	}
	for _, f := range pkg.Syntax {
		c.file(f)
	}
	for id, inst := range c.info.Instances {
		for i := 0; i < inst.TypeArgs.Len(); i++ {
			if containsChan(inst.TypeArgs.At(i), pkg.Types, nil) {
				c.gap(id.Pos(), "generic instantiated with a channel-containing type argument")
			}
		}
	}
	sort.Strings(c.out)
	return c.out
}

type opaqueChecker struct {
	pkg   *packages.Package
	info  *types.Info
	out   []string
	seen  map[string]bool
	stack []ast.Node
	// bodiless holds own functions declared without a body (assembly,
	// //go:linkname): their code is not instrumented Go.
	bodiless map[types.Object]bool
}

func (c *opaqueChecker) gap(pos token.Pos, ctx string) {
	p := c.pkg.Fset.Position(pos)
	msg := fmt.Sprintf("channel crosses uninstrumented boundary at %s:%d (%s)", filepath.Base(p.Filename), p.Line, ctx)
	if !c.seen[msg] {
		c.seen[msg] = true
		c.out = append(c.out, msg)
	}
}

// preScan records bodiless own functions and raises the run-level gap for
// unsafe imports and //go:linkname directives, which can reach channel
// operations without any visible call.
func (c *opaqueChecker) preScan(f *ast.File) {
	for _, im := range f.Imports {
		if im.Path.Value == `"unsafe"` {
			c.gap(im.Pos(), "package imports unsafe; channel operations behind unsafe pointers cannot be tracked")
		}
	}
	for _, cg := range f.Comments {
		for _, cm := range cg.List {
			if strings.HasPrefix(cm.Text, "//go:linkname") {
				c.gap(cm.Pos(), "//go:linkname directive can bind channel operations to uninstrumented code")
			}
		}
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Body == nil {
			if o := c.info.Defs[fd.Name]; o != nil {
				c.bodiless[o] = true
			}
		}
	}
}

func (c *opaqueChecker) file(f *ast.File) {
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			c.stack = c.stack[:len(c.stack)-1]
			return true
		}
		c.stack = append(c.stack, n)
		if e, ok := n.(ast.Expr); ok {
			c.expr(e)
		}
		return true
	})
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

// containsChan reports whether values of type t can hold or reach a channel.
func containsChan(t types.Type, own *types.Package, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Chan:
		return true
	case *types.Named:
		// Fields of another package's struct are reachable only through
		// selections (checked as foreign-field origins) or gapped stores.
		if _, isStruct := t.Underlying().(*types.Struct); isStruct && t.Obj().Pkg() != own {
			return false
		}
		return containsChan(t.Underlying(), own, seen)
	case *types.Pointer:
		return containsChan(t.Elem(), own, seen)
	case *types.Slice:
		return containsChan(t.Elem(), own, seen)
	case *types.Array:
		return containsChan(t.Elem(), own, seen)
	case *types.Map:
		return containsChan(t.Key(), own, seen) || containsChan(t.Elem(), own, seen)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if containsChan(t.Field(i).Type(), own, seen) {
				return true
			}
		}
	case *types.Signature:
		return containsChan(t.Params(), own, seen) || containsChan(t.Results(), own, seen)
	case *types.Tuple:
		for i := 0; i < t.Len(); i++ {
			if containsChan(t.At(i).Type(), own, seen) {
				return true
			}
		}
	}
	return false
}

// valueType returns the type of e when e is a value expression (not a type,
// package name, defining identifier, field name or builtin).
func (c *opaqueChecker) valueType(e ast.Expr) types.Type {
	if id, ok := e.(*ast.Ident); ok {
		if _, def := c.info.Defs[id]; def {
			return nil
		}
		switch o := c.info.Uses[id].(type) {
		case *types.Var:
			if o.IsField() {
				return nil
			}
			return o.Type()
		case *types.Func:
			return o.Type()
		}
		return nil
	}
	tv, ok := c.info.Types[e]
	if !ok || tv.IsType() || tv.IsVoid() || tv.IsBuiltin() || tv.Value != nil {
		return nil
	}
	return tv.Type
}

// parent returns the nearest non-parenthesis ancestor of the node on top of
// the stack, and the child (outermost paren wrapper) beneath it.
func (c *opaqueChecker) parent() (ast.Node, ast.Node) {
	i := len(c.stack) - 2
	child := c.stack[len(c.stack)-1]
	for i >= 0 {
		if pe, ok := c.stack[i].(*ast.ParenExpr); ok {
			child = pe
			i--
			continue
		}
		return c.stack[i], child
	}
	return nil, child
}

func (c *opaqueChecker) isLocalVar(o types.Object) bool {
	v, ok := o.(*types.Var)
	// Package-level variables of the analysed package are own state: only
	// its own instrumented code can reach them, and any hand-off out of it is
	// checked where it happens. Another package's variables never qualify.
	return ok && !v.IsField() && v.Parent() != nil && v.Pkg() == c.pkg.Types
}

// localRoot reports whether an assignment target is blank or rooted in a
// local variable of the package, reached by field, index, slice or pointer
// steps (those steps are checked on their own).
func (c *opaqueChecker) localRoot(e ast.Expr) bool {
	for {
		switch x := unparen(e).(type) {
		case *ast.Ident:
			if x.Name == "_" {
				return true
			}
			o := c.info.Defs[x]
			if o == nil {
				o = c.info.Uses[x]
			}
			return c.isLocalVar(o)
		case *ast.SelectorExpr:
			if s := c.info.Selections[x]; s == nil || s.Kind() != types.FieldVal {
				return false
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return false
		}
	}
}

// staticOwnCallee reports whether call invokes a top-level function, or a
// method with a concrete receiver, declared in the analysed package.
func (c *opaqueChecker) staticOwnCallee(call *ast.CallExpr) bool {
	fun := unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = unparen(x.X)
	case *ast.IndexListExpr:
		fun = unparen(x.X)
	}
	switch x := fun.(type) {
	case *ast.Ident:
		f, ok := c.info.Uses[x].(*types.Func)
		return ok && f.Pkg() == c.pkg.Types && f.Type().(*types.Signature).Recv() == nil && !c.bodiless[f]
	case *ast.SelectorExpr:
		s := c.info.Selections[x]
		if s == nil || s.Kind() != types.MethodVal {
			return false
		}
		f, ok := s.Obj().(*types.Func)
		if !ok || f.Pkg() != c.pkg.Types || c.bodiless[f] {
			return false
		}
		recv := f.Type().(*types.Signature).Recv()
		return recv != nil && !types.IsInterface(recv.Type())
	case *ast.FuncLit:
		return true
	}
	return false
}

func (c *opaqueChecker) isConversion(call *ast.CallExpr) bool {
	tv, ok := c.info.Types[call.Fun]
	return ok && tv.IsType()
}

func (c *opaqueChecker) builtinName(call *ast.CallExpr) string {
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

func (c *opaqueChecker) enclosingSig() *types.Signature {
	for i := len(c.stack) - 1; i >= 0; i-- {
		switch f := c.stack[i].(type) {
		case *ast.FuncDecl:
			if o, ok := c.info.Defs[f.Name].(*types.Func); ok {
				return o.Type().(*types.Signature)
			}
			return nil
		case *ast.FuncLit:
			s, _ := c.info.TypeOf(f).(*types.Signature)
			return s
		}
	}
	return nil
}

func (c *opaqueChecker) describe(call *ast.CallExpr) string {
	return types.ExprString(call.Fun)
}

func (c *opaqueChecker) expr(e ast.Expr) {
	if _, ok := e.(*ast.ParenExpr); ok {
		return
	}
	t := c.valueType(e)
	if t == nil || !containsChan(t, c.pkg.Types, nil) {
		return
	}
	pos := e.Pos()
	p, _ := c.parent()
	if se, ok := p.(*ast.SelectorExpr); ok && se.Sel == e {
		return
	}

	// Origin: a channel must not be born in opaque code.
	switch x := e.(type) {
	case *ast.CallExpr:
		if !c.isConversion(x) && c.builtinName(x) == "" && !c.staticOwnCallee(x) {
			c.gap(pos, "channel returned by uninstrumented callee "+c.describe(x))
		}
	case *ast.SelectorExpr:
		if s := c.info.Selections[x]; s != nil {
			if s.Kind() == types.FieldVal && s.Obj().Pkg() != c.pkg.Types {
				c.gap(pos, "field "+x.Sel.Name+" of a type from another package")
			}
		} else if v, ok := c.info.Uses[x.Sel].(*types.Var); ok && v.Pkg() != c.pkg.Types {
			c.gap(pos, "variable "+types.ExprString(x)+" of another package")
		}
	case *ast.TypeAssertExpr:
		c.gap(pos, "channel recovered from an interface value")
	}

	if ctx := c.badContext(e, p); ctx != "" {
		c.gap(pos, ctx)
	}
}

// badContext returns "" when e is used in an allowed context, else a name for
// the context.
func (c *opaqueChecker) badContext(e ast.Expr, p ast.Node) string {
	is := func(x ast.Expr) bool { return x != nil && unparen(x) == e }
	switch p := p.(type) {
	case *ast.ExprStmt:
		return ""
	case *ast.SendStmt:
		if is(p.Chan) {
			return ""
		}
		return "sent over a channel"
	case *ast.UnaryExpr:
		if p.Op == token.ARROW || p.Op == token.AND {
			return ""
		}
	case *ast.StarExpr:
		return ""
	case *ast.SliceExpr:
		if is(p.X) {
			return ""
		}
	case *ast.IndexExpr:
		if is(p.X) {
			return ""
		}
		return "used as an index or map key"
	case *ast.RangeStmt:
		if is(p.X) {
			return c.rangeContext(p)
		}
		for _, l := range []ast.Expr{p.Key, p.Value} {
			if is(l) {
				if c.localRoot(l) {
					return ""
				}
				return "range variable that is not a local"
			}
		}
	case *ast.SelectorExpr:
		if !is(p.X) {
			return ""
		}
		s := c.info.Selections[p]
		if s != nil && s.Kind() == types.FieldVal {
			return ""
		}
		if s != nil && s.Kind() == types.MethodVal && c.isStaticCallFun(p) {
			return ""
		}
		return "method value or expression " + types.ExprString(p)
	case *ast.BinaryExpr:
		if p.Op == token.EQL || p.Op == token.NEQ {
			other := p.Y
			if is(p.Y) {
				other = p.X
			}
			if tv, ok := c.info.Types[other]; ok && tv.IsNil() {
				return ""
			}
		}
		return "comparison with something other than nil"
	case *ast.AssignStmt:
		for _, l := range p.Lhs {
			if is(l) {
				if c.localRoot(l) {
					return ""
				}
				return "store into a non-local (package variable or foreign value)"
			}
		}
		return c.assignTo(e, p.Lhs, p.Rhs, "assigned")
	case *ast.ValueSpec:
		var lhs []ast.Expr
		for _, n := range p.Names {
			lhs = append(lhs, n)
		}
		return c.assignTo(e, lhs, p.Values, "declared")
	case *ast.ReturnStmt:
		return c.returnContext(e, p)
	case *ast.CallExpr:
		return c.callContext(e, p, is)
	case *ast.GoStmt, *ast.DeferStmt:
		return ""
	case *ast.CompositeLit, *ast.KeyValueExpr:
		return "stored in a composite literal"
	}
	return fmt.Sprintf("unrecognised use (%T)", p)
}

func (c *opaqueChecker) isStaticCallFun(sel *ast.SelectorExpr) bool {
	for i := len(c.stack) - 1; i > 0; i-- {
		if c.stack[i] != ast.Node(sel) {
			continue
		}
		j := i - 1
		for j >= 0 {
			if _, ok := c.stack[j].(*ast.ParenExpr); !ok {
				break
			}
			j--
		}
		call, ok := c.stack[j].(*ast.CallExpr)
		return ok && unparen(call.Fun) == ast.Expr(sel) && c.staticOwnCallee(call)
	}
	return false
}

// dest is the destination of one flowing value: blank discards it; otherwise
// t is the declared type of the variable, parameter or result receiving it.
type dest struct {
	t     types.Type
	blank bool
}

// flows is the central destination-type check. src is the type of the
// expression being stored (a *types.Tuple for a multi-value expression,
// forwarded element by element). Every channel-containing source element
// needs a destination that is known and itself channel-containing, which
// excludes interfaces and any destination the checker cannot determine.
func (c *opaqueChecker) flows(src types.Type, dsts []dest, what string) string {
	var srcs []types.Type
	if tup, ok := src.(*types.Tuple); ok {
		for i := 0; i < tup.Len(); i++ {
			srcs = append(srcs, tup.At(i).Type())
		}
	} else {
		srcs = []types.Type{src}
	}
	for i, s := range srcs {
		if !containsChan(s, c.pkg.Types, nil) {
			continue
		}
		if i >= len(dsts) {
			return what + ": destination cannot be determined"
		}
		d := dsts[i]
		if d.blank {
			continue
		}
		if d.t == nil || !containsChan(d.t, c.pkg.Types, nil) {
			return what + " into a non-channel type (interface conversion)"
		}
	}
	return ""
}

func (c *opaqueChecker) lhsDest(l ast.Expr) dest {
	if id, ok := unparen(l).(*ast.Ident); ok && id.Name == "_" {
		return dest{blank: true}
	}
	return dest{t: c.info.TypeOf(l)}
}

func (c *opaqueChecker) assignTo(e ast.Expr, lhs, rhs []ast.Expr, verb string) string {
	idx := -1
	for i, r := range rhs {
		if unparen(r) == e {
			idx = i
		}
	}
	if idx < 0 {
		return "unrecognised assignment"
	}
	var targets []ast.Expr
	if len(lhs) == len(rhs) {
		targets = lhs[idx : idx+1]
	} else {
		targets = lhs // tuple or comma-ok form: every target must qualify
	}
	var dsts []dest
	for _, l := range targets {
		if id, ok := unparen(l).(*ast.Ident); !(ok && id.Name == "_") && !c.localRoot(l) {
			return verb + " into a non-local (package variable or foreign value)"
		}
		dsts = append(dsts, c.lhsDest(l))
	}
	return c.flows(c.info.TypeOf(e), dsts, verb)
}

// rangeSources returns the types of the key and value a range over t yields.
func rangeSources(t types.Type) ([]types.Type, bool) {
	switch u := t.Underlying().(type) {
	case *types.Chan:
		return []types.Type{u.Elem()}, true
	case *types.Slice:
		return []types.Type{types.Typ[types.Int], u.Elem()}, true
	case *types.Array:
		return []types.Type{types.Typ[types.Int], u.Elem()}, true
	case *types.Pointer:
		if a, ok := u.Elem().Underlying().(*types.Array); ok {
			return []types.Type{types.Typ[types.Int], a.Elem()}, true
		}
	case *types.Map:
		return []types.Type{u.Key(), u.Elem()}, true
	case *types.Basic:
		return nil, true
	case *types.Signature:
		if u.Params().Len() == 1 {
			if y, ok := u.Params().At(0).Type().Underlying().(*types.Signature); ok {
				var out []types.Type
				for i := 0; i < y.Params().Len(); i++ {
					out = append(out, y.Params().At(i).Type())
				}
				return out, true
			}
		}
	}
	return nil, false
}

func (c *opaqueChecker) rangeContext(r *ast.RangeStmt) string {
	srcs, ok := rangeSources(c.info.TypeOf(r.X))
	if !ok {
		return "range over a value of unknown element type"
	}
	targets := []ast.Expr{r.Key, r.Value}
	for i, s := range srcs {
		if i >= len(targets) || targets[i] == nil {
			continue
		}
		l := targets[i]
		if !c.localRoot(l) {
			return "range variable that is not a local"
		}
		if why := c.flows(s, []dest{c.lhsDest(l)}, "ranged"); why != "" {
			return why
		}
	}
	return ""
}

func (c *opaqueChecker) returnContext(e ast.Expr, r *ast.ReturnStmt) string {
	sig := c.enclosingSig()
	if sig == nil {
		return "return from unknown function"
	}
	var all []dest
	for i := 0; i < sig.Results().Len(); i++ {
		all = append(all, dest{t: sig.Results().At(i).Type()})
	}
	for i, x := range r.Results {
		if unparen(x) != e {
			continue
		}
		if len(r.Results) == 1 {
			return c.flows(c.info.TypeOf(e), all, "returned")
		}
		if i >= len(all) {
			return "returned: destination cannot be determined"
		}
		return c.flows(c.info.TypeOf(e), all[i:i+1], "returned")
	}
	return ""
}

// paramDests lists the destination of each value of the argument list. A
// single multi-value argument f(g()) is forwarded element by element.
func paramDests(sig *types.Signature, call *ast.CallExpr, from, count int) []dest {
	n := sig.Params().Len()
	var out []dest
	for k := 0; k < count; k++ {
		i := from + k
		var t types.Type
		switch {
		case sig.Variadic() && i >= n-1:
			t = sig.Params().At(n - 1).Type()
			if s, ok := t.(*types.Slice); ok && !call.Ellipsis.IsValid() {
				t = s.Elem()
			}
		case i < n:
			t = sig.Params().At(i).Type()
		}
		out = append(out, dest{t: t})
	}
	return out
}

func (c *opaqueChecker) callContext(e ast.Expr, call *ast.CallExpr, is func(ast.Expr) bool) string {
	if is(call.Fun) {
		if c.staticOwnCallee(call) {
			return ""
		}
		return "call of uninstrumented, interface, func-value or method-value callee " + c.describe(call)
	}
	if c.isConversion(call) {
		if containsChan(c.info.TypeOf(call), c.pkg.Types, nil) {
			return ""
		}
		return "conversion to a non-channel type (interface)"
	}
	switch name := c.builtinName(call); name {
	case "close", "len", "cap":
		return ""
	case "append", "copy":
		return c.sliceBuiltin(e, call, name)
	case "":
	default:
		return "argument to builtin " + name
	}
	if !c.staticOwnCallee(call) {
		return "argument to uninstrumented, interface, func-value or method-value callee " + c.describe(call)
	}
	sig, _ := c.info.TypeOf(call.Fun).(*types.Signature)
	if sig == nil {
		return "argument to call of unknown signature"
	}
	for i, a := range call.Args {
		if !is(a) {
			continue
		}
		if tup, ok := c.info.TypeOf(a).(*types.Tuple); ok {
			return c.flows(tup, paramDests(sig, call, 0, tup.Len()), "passed")
		}
		return c.flows(c.info.TypeOf(a), paramDests(sig, call, i, 1), "passed")
	}
	return ""
}

// sliceBuiltin checks append and copy: the elements must land in a slice
// whose element type is itself channel-containing.
func (c *opaqueChecker) sliceBuiltin(e ast.Expr, call *ast.CallExpr, name string) string {
	elem := func(t types.Type) types.Type {
		if s, ok := t.Underlying().(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	}
	if len(call.Args) == 0 {
		return ""
	}
	dstElem := elem(c.info.TypeOf(call.Args[0]))
	if dstElem == nil || !containsChan(dstElem, c.pkg.Types, nil) {
		// destination slice cannot hold channels: any channel flowing in is an interface conversion
		return name + " into a slice of non-channel element type (interface conversion)"
	}
	for i, a := range call.Args[1:] {
		if unparen(a) != e {
			continue
		}
		src := c.info.TypeOf(a)
		if call.Ellipsis.IsValid() || name == "copy" {
			if se := elem(src); se != nil {
				src = se
			}
		}
		_ = i
		return c.flows(src, []dest{{t: dstElem}}, name)
	}
	return ""
}
