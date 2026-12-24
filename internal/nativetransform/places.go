package nativetransform

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"golang.org/x/tools/go/ast/astutil"
)

// Storage allocated straight into a place, that is a field, element or
// pointer target (`s.d = make(...)`, `T{d: make(...)}`), has no variable that
// owns it. The place owns it: setting the place to nil is its release point,
// as `x = nil` is for a variable, and no other release is claimed for it. The
// runtime recognises such storage by address, so accesses can be observed
// through any variable or path without knowing what it holds; storage that
// belongs to variables is ignored there.
//
// The claim is given up where the reference is copied to somewhere the
// tracker does not follow, because the place is then not its only owner.
// The caller names those expressions (TransformOptions.Leaving) and reports
// each as a coverage gap.

// Span is a source range as byte offsets in the file being transformed.
type Span struct{ Start, End int }

func (t *transformer) span(n ast.Node) Span {
	return Span{t.fset.PositionFor(n.Pos(), false).Offset, t.fset.PositionFor(n.End(), false).Offset}
}

// leaves reports whether n is a node the caller listed as leaving.
func (t *transformer) leaves(n ast.Node) bool {
	return n.Pos().IsValid() && t.opts.Leaving[t.opts.Filename][t.span(n)]
}

// isPlace reports whether an assignment target is a field, an element or a
// pointer target rather than a variable.
func isPlace(e ast.Expr) bool {
	_, variable := unparen(e).(*ast.Ident)
	return !variable
}

// isBuiltinCall reports a call of the named predeclared function.
func isBuiltinCall(c *ast.CallExpr, name string) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && id.Name == name
}

// runtimeCall is a call of a generic function of the runtime that returns its
// last argument unchanged.
func (t *transformer) runtimeCall(fn string, args ...ast.Expr) ast.Expr {
	t.runtime = true
	return &ast.CallExpr{
		Fun:  &ast.SelectorExpr{X: t.ident("nativeshadow"), Sel: t.ident(fn)},
		Args: append([]ast.Expr{t.ident(t.opts.TrackerVar)}, args...),
	}
}

// collectLeaving finds the expressions that leave the tracked variables and
// the slices whose elements are copied, before the tree changes and before any
// local gets a unique name: spans end where the source text does.
func (t *transformer) collectLeaving() {
	t.leaving = map[ast.Expr]string{}
	t.growing = map[*ast.CallExpr]ast.Expr{}
	ast.Inspect(t.file, func(n ast.Node) bool {
		if t.names.unevaluated(n) {
			return false
		}
		if e, ok := n.(ast.Expr); ok && t.leaves(e) {
			t.leaving[e] = "Moved"
			return true
		}
		c, ok := n.(*ast.CallExpr)
		if ok && isBuiltinCall(c, "append") && len(c.Args) > 1 {
			t.noteGrowing(c)
		}
		if !ok || len(c.Args) != 2 {
			return true
		}
		if t.isNil(c.Args[1]) {
			return true
		}
		if isBuiltinCall(c, "copy") || isBuiltinCall(c, "append") && c.Ellipsis.IsValid() {
			t.leaving[c.Args[1]] = "Copied"
		}
		return true
	})
}

// noteGrowing records how many elements an append adds. If they do not fit, it
// copies the ones it has to a new array, and an older slice still holds them.
func (t *transformer) noteGrowing(c *ast.CallExpr) {
	if s, ok := t.names.typeOf(c.Args[0]).(*types.Slice); ok && !refers(s.Elem()) {
		return
	}
	added := strconv.Itoa(len(c.Args) - 1)
	if c.Ellipsis.IsValid() {
		added = "-1" // not known
		if t.isNil(c.Args[1]) {
			added = "0"
		} else if root, pure := pathRoot(c.Args[1]); root != nil && pure && !containsCall(c.Args[0]) {
			t.growing[c] = &ast.CallExpr{Fun: &ast.SelectorExpr{X: t.ident("nativeshadow"), Sel: t.ident("Len")}, Args: []ast.Expr{c.Args[1]}}
			return
		}
	}
	t.growing[c] = &ast.BasicLit{Kind: token.INT, Value: added}
}

// wrapLeaving routes them through the runtime. It runs last: the walker
// recognises statements by the form of their operands.
func (t *transformer) wrapLeaving() {
	astutil.Apply(t.file, nil, func(c *astutil.Cursor) bool {
		switch n := c.Node().(type) {
		case *ast.BinaryExpr:
			if record := t.conditional[n]; len(record) > 0 {
				// A comparison is an untyped boolean, as the operand may be of
				// a named type.
				t.runtime = true
				first := &ast.CallExpr{
					Fun: &ast.SelectorExpr{X: t.ident("nativeshadow"), Sel: t.ident("Before")},
					Args: []ast.Expr{&ast.FuncLit{
						Type: &ast.FuncType{Params: &ast.FieldList{}},
						Body: &ast.BlockStmt{List: record},
					}},
				}
				n.Y = &ast.ParenExpr{X: &ast.BinaryExpr{
					X:  &ast.BinaryExpr{X: first, Op: token.EQL, Y: t.ident("nil")},
					Op: token.LAND, Y: &ast.ParenExpr{X: n.Y},
				}}
			}
		case *ast.CallExpr:
			if added := t.growing[n]; added != nil {
				n.Args[0] = t.runtimeCall("Growing", added, n.Args[0])
			}
		}
		e, ok := c.Node().(ast.Expr)
		if !ok {
			return true
		}
		if fn := t.leaving[e]; fn != "" {
			c.Replace(t.runtimeCall(fn, t.stringLiteral(t.positionString(e.Pos())), e))
		}
		return true
	})
}

// leaveNamed gives up the claims on the named results of a bare return.
func (t *transformer) leaveNamed(s ast.Stmt) []ast.Stmt {
	ret, ok := s.(*ast.ReturnStmt)
	if !ok || len(ret.Results) > 0 || !t.leaves(ret) {
		return nil
	}
	ftype := t.funcType
	for _, b := range t.blocks {
		if b.lit != nil {
			ftype = b.lit.Type
		}
	}
	var out []ast.Stmt
	for _, name := range resultNames(ftype) {
		if name != "_" {
			out = append(out, &ast.ExprStmt{X: t.trackerCall("Leave", []ast.Expr{t.ident(name), t.stringLiteral(t.positionString(s.Pos()))})})
		}
	}
	return out
}

// foreignResult marks the slice or map that a function of another package, or a
// method, returned: its elements may be those of an argument.
func (t *transformer) foreignResult(rhs ast.Expr, name string, pos token.Pos) []ast.Stmt {
	call, ok := unparen(rhs).(*ast.CallExpr)
	if !ok {
		return nil
	}
	if _, ok := unparen(call.Fun).(*ast.SelectorExpr); !ok {
		return nil
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("Leave", []ast.Expr{t.ident(name), t.stringLiteral(t.positionString(pos))})}}
}

// registerPlaced registers every allocation that is stored straight into a
// place, by wrapping the allocating expression.
func (t *transformer) registerPlaced() {
	ast.Inspect(t.file, func(n ast.Node) bool {
		if t.names.unevaluated(n) {
			return false
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) || t.plannedSlot(n) != nil {
				return true
			}
			for i, l := range n.Lhs {
				if isPlace(l) {
					n.Rhs[i] = t.placed(n.Rhs[i])
				}
			}
		case *ast.CompositeLit:
			for i, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					kv.Value = t.placed(kv.Value)
				} else {
					n.Elts[i] = t.placed(e)
				}
			}
		case *ast.CallExpr:
			if isBuiltinCall(n, "append") && !n.Ellipsis.IsValid() {
				for i := 1; i < len(n.Args); i++ {
					n.Args[i] = t.placed(n.Args[i])
				}
			}
		}
		return true
	})
}

// placed wraps e when it allocates. An element whose type is elided cannot be
// wrapped; it is reported when its place is set to nil.
func (t *transformer) placed(e ast.Expr) ast.Expr {
	switch x := unparen(e).(type) {
	case *ast.CallExpr:
		id, ok := x.Fun.(*ast.Ident)
		if !ok || !(id.Name == "new" || id.Name == "make" && !isChanMake(x) || t.allocFuncs[id.Name]) {
			return e
		}
	case *ast.CompositeLit:
		if x.Type == nil {
			return e
		}
		switch t.names.typeOf(x).(type) {
		case *types.Struct, *types.Array:
			return e // a value: its parts are places of their own
		}
	case *ast.UnaryExpr:
		lit, ok := unparen(x.X).(*ast.CompositeLit)
		if !ok || x.Op != token.AND || lit.Type == nil {
			return e
		}
	default:
		return e
	}
	return t.runtimeCall("Placed", t.stringLiteral(t.sitePositionString(e.Pos())), t.stringLiteral(t.positionString(e.Pos())), e)
}

// placeEvents returns the calls to put before a simple statement: the accesses
// it makes through variables and paths that may refer to placed storage, then
// the releases of the places it sets to nil.
func (t *transformer) placeEvents(s ast.Stmt) []ast.Stmt {
	var out []ast.Stmt
	pos := t.stringLiteral(t.positionString(s.Pos()))
	call := func(to *[]ast.Stmt, method string, args ...ast.Expr) {
		*to = append(*to, &ast.ExprStmt{X: t.trackerCall(method, args)})
	}
	observe := func(e ast.Expr, argument bool, to *[]ast.Stmt, seen map[string]bool) {
		if t.leaving[e] == "Moved" {
			return // no claim is left on it
		}
		whole := e
		e = storageOperand(e)
		root, pure := pathRoot(e)
		if root == nil {
			return
		}
		v := t.names.lookup(originalName(root.Name), root.Pos())
		if v == nil {
			return // a package, a type or a function
		}
		if _, decl := s.(*ast.DeclStmt); decl && s.Pos() <= v.Pos() && v.Pos() < t.end(s) {
			// `var ( s = …; n = s[0] )`: s does not exist before the statement.
			t.noteUnsupported(root, "access through "+root.Name+" in the declaration that also declares it: not observed")
			return
		}
		operand := t.names.typeOf(e)
		if root == e {
			operand = v.Type().Underlying()
		}
		switch operand := operand.(type) {
		case *types.Struct:
			if !argument {
				return // a value: only its parts refer to storage
			}
		case *types.Array:
			// Handing it over would copy it for every element used.
			if !argument || whole != e || !refers(operand.Elem()) {
				return
			}
		}
		key := types.ExprString(e)
		if argument {
			key = "arg " + key
		}
		if seen[key] {
			return
		}
		seen[key] = true
		method := "ObservePlaced"
		if argument {
			method = "ObserveArgument"
		}
		if root == e {
			call(to, method, t.ident(root.Name), pos)
			return
		}
		if !pure {
			// Evaluating it a second time could change the program. Behind
			// a pointer the path is the place itself, which cannot hold
			// released storage; a local copy of a struct or an array can.
			switch v.Type().Underlying().(type) {
			case *types.Struct, *types.Array:
				t.noteUnsupported(s, "access through a computed operand of "+root.Name+": not observed")
			}
			return
		}
		// The path may panic, as the statement then does itself: the runtime
		// recovers.
		path := &ast.FuncLit{
			Type: &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{List: []*ast.Field{{Type: &ast.InterfaceType{Methods: &ast.FieldList{}}}}}},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{copyPath(e)}}}},
		}
		if argument {
			call(to, "ObservePathArgument", path, pos)
		} else {
			call(to, "ObservePath", path, pos)
		}
	}
	var visit func(n ast.Node, to *[]ast.Stmt, seen map[string]bool)
	visit = func(n ast.Node, to *[]ast.Stmt, seen map[string]bool) {
		ast.Inspect(n, func(n ast.Node) bool {
			if t.names.unevaluated(n) {
				return false
			}
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.BinaryExpr:
				if n.Op == token.LAND || n.Op == token.LOR {
					// The right operand may not be evaluated, so what it
					// accesses is recorded only just before it is.
					visit(n.X, to, seen)
					var right []ast.Stmt
					visit(n.Y, &right, map[string]bool{})
					t.conditional[n] = right
					return false
				}
			case *ast.IndexExpr:
				if !t.names.isFunc(n.X) {
					observe(n.X, false, to, seen)
				}
			case *ast.StarExpr:
				observe(n.X, false, to, seen)
			case *ast.SelectorExpr:
				observe(n.X, false, to, seen)
			case *ast.CallExpr:
				if isBuiltinCall(n, "len") || isBuiltinCall(n, "cap") {
					return true
				}
				for _, a := range n.Args {
					observe(a, true, to, seen)
				}
			}
			return true
		})
	}
	visit(s, &out, map[string]bool{})

	as, ok := s.(*ast.AssignStmt)
	if !ok || len(as.Lhs) != len(as.Rhs) || t.plannedSlot(as) != nil {
		return out
	}
	computed := false
	for _, r := range as.Rhs {
		computed = computed || !t.isNil(r) && containsCall(r)
	}
	for i, l := range as.Lhs {
		if !isPlace(l) {
			continue
		}
		if !t.isNil(as.Rhs[i]) {
			if c, ok := unparen(as.Rhs[i]).(*ast.CallExpr); ok && len(c.Args) == 1 && t.isNil(c.Args[0]) && !t.names.isFunc(c.Fun) {
				// `net.IP(nil)`: the types of other packages are not loaded.
				t.noteUnsupported(s, "place set to a value that may be nil: the release of its storage is not tracked")
			}
			continue
		}
		if _, pure := pathRoot(unparen(l)); computed || !pure {
			t.noteUnsupported(s, "place set to nil through a computed operand: the release of its storage is not tracked")
			continue
		}
		if container := t.containerOf(l); container != nil {
			call(&out, "ReleaseElement", container, copyPath(l), pos)
			continue
		}
		call(&out, "ReleasePlaced", copyPath(l), pos)
	}
	return out
}

// containerOf returns the slice, map or array that place is stored in: `a` for
// `a[i]`, and for `a[i].f` where the elements are structs. It returns nil for a
// field of a variable or of what a pointer refers to.
func (t *transformer) containerOf(place ast.Expr) ast.Expr {
	var array ast.Expr
	for {
		switch x := place.(type) {
		case *ast.ParenExpr:
			place = x.X
			continue
		case *ast.SelectorExpr:
			if _, pointer := t.names.typeOf(x.X).(*types.Pointer); !pointer { // or not known
				place = x.X
				continue
			}
		case *ast.IndexExpr:
			if _, value := t.names.typeOf(x.X).(*types.Array); !value {
				return copyPath(x.X)
			}
			array = &ast.SliceExpr{X: copyPath(x.X)}
			place = x.X
			continue
		}
		return array
	}
}

// isNil reports `nil` or a conversion of it.
func (t *transformer) isNil(e ast.Expr) bool {
	switch x := unparen(e).(type) {
	case *ast.Ident:
		return x.Name == "nil"
	case *ast.CallExpr:
		return len(x.Args) == 1 && t.names.isType(x.Fun) && t.isNil(x.Args[0])
	}
	return false
}

// storageOperand strips what does not change the storage e refers to.
func storageOperand(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.TypeAssertExpr:
			e = x.X
		default:
			return e
		}
	}
}

// pathRoot returns the variable a path of fields, elements and pointer targets
// starts from. pure says the path can be evaluated twice: its indices are
// themselves paths, constants or arithmetic.
func pathRoot(e ast.Expr) (root *ast.Ident, pure bool) {
	pure = true
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x, pure
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.SliceExpr:
			for _, i := range []ast.Expr{x.Low, x.High, x.Max} {
				pure = pure && (i == nil || pureOperand(i))
			}
			e = x.X
		case *ast.TypeAssertExpr:
			e = x.X
		case *ast.IndexExpr:
			pure = pure && pureOperand(x.Index)
			e = x.X
		default:
			return nil, false
		}
	}
}

func pureOperand(e ast.Expr) bool {
	pure := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			pure = pure && (isBuiltinCall(n, "len") || isBuiltinCall(n, "cap"))
		case *ast.FuncLit:
			pure = false
		case *ast.UnaryExpr:
			pure = pure && n.Op != token.ARROW
		}
		return pure
	})
	return pure
}

// copyPath copies a path, so that later rewrites of the statement do not
// change the tracker call as well.
func copyPath(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.Ident:
		return ast.NewIdent(x.Name)
	case *ast.ParenExpr:
		return &ast.ParenExpr{X: copyPath(x.X)}
	case *ast.SelectorExpr:
		return &ast.SelectorExpr{X: copyPath(x.X), Sel: ast.NewIdent(x.Sel.Name)}
	case *ast.StarExpr:
		return &ast.StarExpr{X: copyPath(x.X)}
	case *ast.IndexExpr:
		return &ast.IndexExpr{X: copyPath(x.X), Index: copyPath(x.Index)}
	}
	return e
}

// typeOf returns the underlying type of e, or nil when it depends on another
// package.
func (n nameScopes) typeOf(e ast.Expr) types.Type {
	if t := n.info.TypeOf(e); t != nil {
		return t.Underlying()
	}
	return nil
}

func (n nameScopes) isType(e ast.Expr) bool { return n.info.Types[unparen(e)].IsType() }

// unevaluated reports a constant expression, or a call of unsafe.Sizeof and the
// like: its operands are not evaluated, and it may not be rewritten.
func (n nameScopes) unevaluated(node ast.Node) bool {
	e, ok := node.(ast.Expr)
	if !ok {
		return false
	}
	if n.info.Types[e].Value != nil {
		return true
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	var name *ast.Ident
	switch f := unparen(call.Fun).(type) {
	case *ast.Ident:
		name = f
	case *ast.SelectorExpr:
		name = f.Sel
	default:
		return false
	}
	b, ok := n.info.Uses[name].(*types.Builtin)
	return ok && (b.Name() == "Alignof" || b.Name() == "Offsetof" || b.Name() == "Sizeof")
}

// isFunc reports a generic function or method, whose index is a type argument.
func (n nameScopes) isFunc(e ast.Expr) bool {
	_, ok := n.typeOf(e).(*types.Signature)
	return ok
}

// refers reports whether a value of type t may refer to storage.
func refers(t types.Type) bool {
	switch t := t.Underlying().(type) {
	case *types.Basic:
		return t.Kind() == types.Invalid || t.Kind() == types.UnsafePointer
	case *types.Array:
		return refers(t.Elem())
	}
	return true
}

// rangesStorage reports whether id is a variable whose range reads storage it
// refers to. An array is a value.
func (n nameScopes) rangesStorage(id *ast.Ident) bool {
	v := n.lookup(originalName(id.Name), id.Pos())
	if v == nil {
		return false
	}
	_, array := v.Type().Underlying().(*types.Array)
	return !array
}
