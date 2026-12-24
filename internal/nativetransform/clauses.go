package nativetransform

import (
	"fmt"
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Instrumentation of switch, type switch and select clause bodies and of
// labeled statements (#121).
//
// The transformer keeps its state by variable name. Clauses reuse names
// freely, so a function that contains such a statement is "scoped" first:
// every local gets a unique name, which makes the by-name state exact, and
// each local's scope is recorded so that nothing the instrumentation inserts
// refers to a variable outside it. A function that cannot be scoped keeps its
// clauses unobserved, and unobservedGaps reports them.

// local is one variable or constant declared in a scoped function.
type local struct {
	name string      // its unique name
	obj  *ast.Object // its declaration; nil for a callee's parameter
	pos  token.Pos   // of its declaration; obj.Pos works only before renaming
	// top is a variable declared directly in the function body. header is
	// one declared by a parameter list, a statement header or a type switch
	// guard: no statement list ends its scope.
	top, header bool
	list        []ast.Stmt // the statement list that declares it
	index       int        // its declaration in list
	// ends: a call after the declaration may end the program or goroutine,
	// and no release can be placed before it.
	ends bool
	// borrowed is why releasing the variable at the end of its scope could
	// release storage it does not own or that is still in use; empty when it
	// is safe.
	borrowed string
}

// localSuffix marks the unique names; gap messages show the original.
var localSuffix = regexp.MustCompile(`__alloy_v\d+`)

func originalName(s string) string { return localSuffix.ReplaceAllString(s, "") }

// hasClauses reports whether body contains a statement that needs scoping.
func hasClauses(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
			found = true
		}
		return !found
	})
	return found
}

// localNames plans a unique name for every variable and constant fn declares.
// fields holds the composite literal keys that name struct fields. reason is
// set when the function cannot be scoped.
func localNames(files []*transformer, file *ast.File, fn *ast.FuncDecl) (names map[*ast.Object]string, fields map[*ast.Ident]bool, reason string) {
	names, fields = map[*ast.Object]string{}, map[*ast.Ident]bool{}
	declare := func(e ast.Expr) {
		id, ok := e.(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		if id.Obj == nil {
			reason = "the declaration of " + id.Name + " is not resolved"
		} else if id.Obj.Pos() == id.Pos() { // `:=` also lists variables it reuses
			names[id.Obj] = fmt.Sprintf("%s__alloy_v%d", id.Name, len(names)+1)
		}
	}
	params := func(lists ...*ast.FieldList) {
		for _, l := range lists {
			if l == nil {
				continue
			}
			for _, f := range l.List {
				for _, id := range f.Names {
					declare(id)
				}
			}
		}
	}
	params(fn.Recv, fn.Type.Params, fn.Type.Results)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			params(n.Type.Params, n.Type.Results)
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				for _, l := range n.Lhs {
					declare(l)
				}
			}
		case *ast.RangeStmt:
			if n.Tok == token.DEFINE {
				declare(n.Key)
				declare(n.Value)
			}
		case *ast.ValueSpec:
			for _, id := range n.Names {
				declare(id)
			}
		case *ast.BranchStmt:
			if n.Tok == token.GOTO {
				// It may jump over, or skip, what the instrumentation adds.
				reason = "the function uses goto"
			}
		case *ast.LabeledStmt:
			switch n.Stmt.(type) {
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			default:
				if reason == "" {
					reason = "a label is not on a loop, switch or select"
				}
			}
		}
		return true
	})
	if reason != "" {
		return nil, nil, reason
	}
	// `T{k: v}`: k is a field or a variable, depending on what T is.
	kept := map[string]*ast.Object{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		switch literalKind(lit.Type) {
		case "map", "array":
			return true
		case "struct":
			for _, e := range lit.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						fields[id] = true
					}
				}
			}
			return true
		}
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok && names[id.Obj] != "" {
					kept[id.Name] = id.Obj // it can stay if nothing else has the name
				}
			}
		}
		return true
	})
	for name, obj := range kept {
		clash := slices.ContainsFunc(files, func(f *transformer) bool { return f.file.Scope.Lookup(name) != nil })
		for other := range names {
			clash = clash || other != obj && other.Name == name
		}
		// A same-named local elsewhere in the file shares by-name state.
		ast.Inspect(file, func(n ast.Node) bool {
			if n == fn {
				return false
			}
			if id, ok := n.(*ast.Ident); ok && id.Name == name && id.Obj != nil {
				clash = true
			}
			return !clash
		})
		if clash {
			return nil, nil, "a composite literal key " + name + " may be a field or one of several variables"
		}
		names[obj] = name
	}
	return names, fields, ""
}

// literalKind classifies a composite literal's type as far as syntax shows:
// "map", "array" (or slice), "struct", or "".
func literalKind(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.MapType:
		return "map"
	case *ast.ArrayType:
		return "array"
	case *ast.StructType:
		return "struct"
	case *ast.Ident:
		if e.Obj != nil {
			if spec, ok := e.Obj.Decl.(*ast.TypeSpec); ok && spec.Type != ast.Expr(e) {
				if _, named := spec.Type.(*ast.Ident); !named {
					return literalKind(spec.Type)
				}
			}
		}
	}
	return ""
}

// scopeFunctions renames the locals of every function of the package that
// contains a clause or label and can be scoped. It runs before anything reads
// names.
func scopeFunctions(files []*transformer) {
	linkFiles(files)
	c := newCallees(files)
	// Object positions are looked up by name, so analyse everything first.
	for _, t := range files {
		for i, d := range t.file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || !hasClauses(fn.Body) {
				continue
			}
			u := c.of(fn)
			if u == nil {
				_, _, t.unscoped[i] = localNames(files, c.file(fn), fn)
				continue
			}
			t.locals[fn] = map[string]*local{}
			for obj, name := range u.names {
				t.locals[fn][name] = u.local(obj, name)
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if n != nil {
					t.ends[n] = n.End()
				}
				return true
			})
		}
	}
	for fn := range files[0].locals {
		u := c.of(fn)
		for obj, ids := range u.idents {
			for _, id := range ids {
				id.Name = u.names[obj]
			}
		}
	}
}

// linkFiles resolves names one file uses and another declares. The parser
// resolves names within a file only.
func linkFiles(files []*transformer) {
	for _, t := range files {
		for _, id := range t.file.Unresolved {
			for _, other := range files {
				if id.Obj == nil {
					id.Obj = other.file.Scope.Lookup(id.Name)
				}
			}
		}
	}
}

// end is where n ends in the source, whatever its variables are called now.
func (t *transformer) end(n ast.Node) token.Pos {
	if end, ok := t.ends[n]; ok {
		return end
	}
	return n.End()
}

// callees gives the uses of the package's functions, computed on demand; nil
// for a function whose names cannot be resolved.
type callees struct {
	files []*transformer
	uses  map[*ast.FuncDecl]*uses
	funcs []*ast.FuncDecl // of the whole package
	// ending holds the functions that may end the program or goroutine.
	ending map[*ast.FuncDecl]bool
}

func newCallees(files []*transformer) *callees {
	c := &callees{files: files, uses: map[*ast.FuncDecl]*uses{}, ending: map[*ast.FuncDecl]bool{}}
	for d := range files[0].packageDecls() {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
			c.funcs = append(c.funcs, fn)
		}
	}
	methods := map[string][]*ast.FuncDecl{}
	for _, fn := range c.funcs {
		if fn.Recv != nil {
			methods[fn.Name.Name] = append(methods[fn.Name.Name], fn)
		}
	}
	callers := map[*ast.FuncDecl][]*ast.FuncDecl{}
	var found []*ast.FuncDecl
	for _, fn := range c.funcs {
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if isPanic(call) || c.ends(call) {
				found = append(found, fn)
			}
			switch f := unparen(call.Fun).(type) {
			case *ast.Ident:
				if callee := declaredFunc(f); callee != nil {
					callers[callee] = append(callers[callee], fn)
				}
			case *ast.SelectorExpr: // whichever type's method it is
				for _, callee := range methods[f.Sel.Name] {
					callers[callee] = append(callers[callee], fn)
				}
			}
			return true
		})
	}
	for len(found) > 0 {
		fn := found[len(found)-1]
		found = found[:len(found)-1]
		if !c.ending[fn] {
			c.ending[fn] = true
			found = append(found, callers[fn]...)
		}
	}
	return c
}

// declaredFunc returns the package's function id names, or nil.
func declaredFunc(id *ast.Ident) *ast.FuncDecl {
	if id.Obj == nil {
		return nil
	}
	fn, _ := id.Obj.Decl.(*ast.FuncDecl)
	return fn
}

// file returns the file n is in.
func (c *callees) file(n ast.Node) *ast.File {
	for _, t := range c.files {
		if t.file.FileStart <= n.Pos() && n.Pos() < t.file.FileEnd {
			return t.file
		}
	}
	return nil
}

// pkg returns the import path x names, or "".
func (c *callees) pkg(x ast.Expr) string {
	id, ok := x.(*ast.Ident)
	if !ok || id.Obj != nil {
		return ""
	}
	for _, imp := range c.file(id).Imports {
		path := strings.Trim(imp.Path.Value, "`\"")
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == id.Name {
			return path
		}
	}
	return ""
}

// ends reports whether call may not return because it ends the program or the
// goroutine, itself or in a function of this package.
func (c *callees) ends(call *ast.CallExpr) bool {
	switch f := unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		path := c.pkg(f.X)
		switch path + "." + f.Sel.Name {
		case "os.Exit", "syscall.Exit", "runtime.Goexit", "log.Fatal", "log.Fatalf", "log.Fatalln", "log.Panic", "log.Panicf", "log.Panicln":
			return true
		}
		return path == "" && slices.ContainsFunc(c.funcs, func(fn *ast.FuncDecl) bool {
			return fn.Recv != nil && fn.Name.Name == f.Sel.Name && c.ending[fn]
		})
	case *ast.Ident:
		return c.ending[declaredFunc(f)]
	}
	return false
}

func (c *callees) of(fn *ast.FuncDecl) *uses {
	u, ok := c.uses[fn]
	if !ok {
		if names, fields, reason := localNames(c.files, c.file(fn), fn); reason == "" {
			u = newUses(fn, names, fields)
			u.callees = c
		}
		c.uses[fn] = u
	}
	return u
}

// method returns the method called name of the type x is declared with, or nil
// when syntax does not show that type or it has no such method here.
func (c *callees) method(x ast.Expr, name string) *ast.FuncDecl {
	id, ok := x.(*ast.Ident)
	if !ok || id.Obj == nil {
		return nil
	}
	typ := declaredType(id.Obj)
	if typ == nil {
		return nil
	}
	for _, fn := range c.funcs {
		if fn.Recv != nil && fn.Name.Name == name && namedType(fn.Recv.List[0].Type) == typ {
			return fn
		}
	}
	return nil
}

// declaredType finds the named type T of a variable declared as a T or *T, or
// with new(T), T{} or &T{}.
func declaredType(obj *ast.Object) *ast.Object {
	var value ast.Expr
	switch d := obj.Decl.(type) {
	case *ast.Field:
		return namedType(d.Type)
	case *ast.ValueSpec:
		if d.Type != nil {
			return namedType(d.Type)
		}
		for i, n := range d.Names {
			if n.Obj == obj && len(d.Names) == len(d.Values) {
				value = d.Values[i]
			}
		}
	case *ast.AssignStmt:
		for i, l := range d.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Obj == obj && len(d.Lhs) == len(d.Rhs) {
				value = d.Rhs[i]
			}
		}
	}
	value = unparen(value)
	if u, ok := value.(*ast.UnaryExpr); ok && u.Op == token.AND {
		value = unparen(u.X)
	}
	switch v := value.(type) {
	case *ast.CompositeLit:
		return namedType(v.Type)
	case *ast.CallExpr:
		if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "new" && id.Obj == nil && len(v.Args) == 1 {
			return namedType(v.Args[0])
		}
	}
	return nil
}

func namedType(e ast.Expr) *ast.Object {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	if id, ok := e.(*ast.Ident); ok && id.Obj != nil && id.Obj.Kind == ast.Typ {
		return id.Obj
	}
	return nil
}

// uses answers scope questions about one function's variables.
type uses struct {
	fn     *ast.FuncDecl
	names  map[*ast.Object]string
	idents map[*ast.Object][]*ast.Ident
	parent map[ast.Node]ast.Node
	*callees
}

func newUses(fn *ast.FuncDecl, names map[*ast.Object]string, fields map[*ast.Ident]bool) *uses {
	u := &uses{fn: fn, names: names, idents: map[*ast.Object][]*ast.Ident{}, parent: map[ast.Node]ast.Node{}}
	var stack []ast.Node
	ast.Inspect(fn, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			u.parent[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		if id, ok := n.(*ast.Ident); ok && id.Obj != nil && names[id.Obj] != "" && !fields[id] {
			u.idents[id.Obj] = append(u.idents[id.Obj], id)
		}
		return true
	})
	return u
}

// local finds where obj is declared and how it is used.
func (u *uses) local(obj *ast.Object, name string) *local {
	l := &local{name: name, obj: obj, pos: obj.Pos(), header: true}
	var decl ast.Node
	for _, id := range u.idents[obj] {
		if id.Pos() == obj.Pos() {
			decl = id
		}
	}
	for ; decl != nil; decl = u.parent[decl] {
		if _, ok := decl.(*ast.FuncType); ok {
			break // a parameter
		}
		s, ok := decl.(ast.Stmt)
		if !ok {
			continue
		}
		if list := stmtList(u.parent[s]); list != nil {
			for i := range list {
				if list[i] == s {
					switch s.(type) {
					case *ast.AssignStmt, *ast.DeclStmt:
						l.header, l.list, l.index = false, list, i
					}
				}
			}
			l.top = !l.header && u.parent[s] == ast.Node(u.fn.Body)
			break
		}
	}
	if l.header {
		l.borrowed = "declared by a parameter or statement header"
		return l
	}
	l.ends = u.mayEnd(l.list[l.index:])
	switch {
	case !u.onlyAllocations(obj):
		l.borrowed = "may hold storage it did not allocate"
	case u.escapes(obj, l, map[*ast.Object]bool{}):
		l.borrowed = "may still be in use when its scope ends"
	}
	return l
}

// stmtList returns the statement list n directly holds.
func stmtList(n ast.Node) []ast.Stmt {
	switch n := n.(type) {
	case *ast.BlockStmt:
		return n.List
	case *ast.CaseClause:
		return n.Body
	case *ast.CommClause:
		return n.Body
	}
	return nil
}

// mayEnd reports whether a call in list may end the program or the goroutine,
// or panic in a callee. Statements that leave the list have releases placed
// before them (see exitReleases).
func (c *callees) mayEnd(list []ast.Stmt) bool {
	found := false
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				found = found || c.ends(n)
			}
			return !found
		})
	}
	return found
}

func isPanic(c *ast.CallExpr) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && id.Name == "panic" && id.Obj == nil
}

// onlyAllocations reports whether everything obj is assigned is storage of
// its own: an allocation, nil, or its own value grown or resliced.
func (u *uses) onlyAllocations(obj *ast.Object) bool {
	own := func(e ast.Expr) bool {
		id, ok := unparen(e).(*ast.Ident)
		return ok && id.Obj == obj
	}
	var ok func(e ast.Expr) bool
	ok = func(e ast.Expr) bool {
		switch e := unparen(e).(type) {
		case *ast.Ident:
			return e.Name == "nil" && e.Obj == nil
		case *ast.SliceExpr:
			return own(e.X)
		case *ast.CallExpr:
			if id, isID := e.Fun.(*ast.Ident); isID && id.Name == "append" && len(e.Args) > 0 {
				return own(e.Args[0])
			}
		}
		return directAllocation(e)
	}
	for _, id := range u.idents[obj] {
		switch p := u.parent[id].(type) {
		case *ast.AssignStmt:
			for i, l := range p.Lhs {
				if l == ast.Expr(id) && (len(p.Lhs) != len(p.Rhs) || p.Tok != token.ASSIGN && p.Tok != token.DEFINE || !ok(p.Rhs[i])) {
					return false
				}
			}
		case *ast.ValueSpec:
			for i, n := range p.Names {
				if n == id && len(p.Values) > 0 && (len(p.Values) != len(p.Names) || !ok(p.Values[i])) {
					return false
				}
			}
		case *ast.RangeStmt:
			if p.Key == ast.Expr(id) || p.Value == ast.Expr(id) {
				return false
			}
		}
	}
	return true
}

// directAllocation reports an expression whose value is new storage.
func directAllocation(e ast.Expr) bool {
	switch e := unparen(e).(type) {
	case *ast.CallExpr:
		id, ok := e.Fun.(*ast.Ident)
		return ok && id.Obj == nil && (id.Name == "make" && !isChanMake(e) || id.Name == "new")
	case *ast.CompositeLit:
		return true
	case *ast.UnaryExpr:
		_, lit := unparen(e.X).(*ast.CompositeLit)
		return e.Op == token.AND && lit
	}
	return false
}

// valueLiteral reports a composite literal that is a plain value (a struct or
// an array): it has no storage identity.
func valueLiteral(e ast.Expr) bool {
	lit, ok := unparen(e).(*ast.CompositeLit)
	if !ok {
		return false
	}
	return arrayLiteral(lit) || literalKind(lit.Type) == "struct"
}

// assignsArray reports whether target i of as is assigned an array literal.
func assignsArray(as *ast.AssignStmt, i int) bool {
	return len(as.Lhs) == len(as.Rhs) && arrayLiteral(as.Rhs[i])
}

func arrayLiteral(e ast.Expr) bool {
	lit, ok := unparen(e).(*ast.CompositeLit)
	if !ok {
		return false
	}
	typ := lit.Type
	if id, ok := typ.(*ast.Ident); ok && id.Obj != nil {
		if spec, ok := id.Obj.Decl.(*ast.TypeSpec); ok {
			typ = spec.Type
		}
	}
	a, ok := typ.(*ast.ArrayType)
	return ok && a.Len != nil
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

// escapes reports whether obj's storage may be used after the end of l's
// statement list, or by the return that ends it. Anything not recognised as
// harmless counts.
func (u *uses) escapes(obj *ast.Object, l *local, seen map[*ast.Object]bool) bool {
	if seen[obj] {
		return false
	}
	seen[obj] = true
	for _, id := range u.idents[obj] {
		if u.flows(id, l, seen) {
			return true
		}
	}
	return false
}

// flows follows the reference that expression e evaluates to.
func (u *uses) flows(e ast.Expr, l *local, seen map[*ast.Object]bool) bool {
	if !u.runsInScope(e, l) {
		return true
	}
	switch p := u.parent[e].(type) {
	case *ast.ParenExpr:
		return u.flows(p, l, seen)
	case *ast.IndexExpr:
		return p.X == e && u.interior(p, l, seen)
	case *ast.SelectorExpr:
		return u.interior(p, l, seen)
	case *ast.StarExpr:
		return u.interior(p, l, seen)
	case *ast.SliceExpr:
		return p.X == e && u.flows(p, l, seen)
	case *ast.Field, // its own declaration as a parameter
		*ast.BinaryExpr, *ast.ExprStmt, *ast.IncDecStmt, *ast.IfStmt, *ast.ForStmt, *ast.SwitchStmt, *ast.CaseClause:
		return false
	case *ast.RangeStmt:
		return p.X != e // `for x[i] = range`: not followed
	case *ast.CallExpr:
		if p.Fun == e {
			return false
		}
		if id, ok := p.Fun.(*ast.Ident); ok {
			if id.Obj == nil {
				switch id.Name {
				case "len", "cap", "copy", "print", "println", "delete", "clear", "string", "min", "max":
					return false
				case "append":
					if p.Args[0] != e {
						return !p.Ellipsis.IsValid()
					}
					return u.flows(p, l, seen)
				}
			}
		}
		return u.passed(p, e, l, seen)
	case *ast.AssignStmt:
		if p.Tok != token.ASSIGN && p.Tok != token.DEFINE {
			return false // arithmetic
		}
		for i, r := range p.Rhs {
			if r != e {
				continue
			}
			targets := p.Lhs
			if len(p.Lhs) == len(p.Rhs) {
				targets = p.Lhs[i : i+1]
			}
			for _, target := range targets {
				if u.reaches(target, l, seen) {
					return true
				}
			}
		}
		return false
	case *ast.ValueSpec:
		for _, n := range p.Names {
			if n != e && u.reaches(n, l, seen) {
				return true
			}
		}
		return false
	case *ast.ReturnStmt:
		// `return b` hands ownership over (see exitReleases), but only b's: an
		// alias takes the storage along while b is released here.
		id, bare := e.(*ast.Ident)
		return !bare || l.obj != nil && id.Obj != l.obj
	}
	return true
}

// interior follows an element, field or pointee: loading or storing through
// it is harmless, its address or a slice of it is a reference to the storage,
// and a method call may return its receiver.
func (u *uses) interior(e ast.Expr, l *local, seen map[*ast.Object]bool) bool {
	switch p := u.parent[e].(type) {
	case *ast.ParenExpr:
		return u.interior(p, l, seen)
	case *ast.IndexExpr:
		return p.X == e && u.interior(p, l, seen)
	case *ast.SelectorExpr, *ast.StarExpr:
		return u.interior(p.(ast.Expr), l, seen)
	case *ast.SliceExpr:
		return p.X == e && u.flows(p, l, seen)
	case *ast.UnaryExpr:
		return p.Op == token.AND && u.flows(p, l, seen)
	case *ast.CallExpr:
		return p.Fun == e && u.passed(p, nil, l, seen)
	}
	return false
}

// readOnlyPackages keep no argument, other than through their result.
var readOnlyPackages = map[string]bool{"bytes": true, "fmt": true, "maps": true, "slices": true, "sort": true, "strconv": true, "strings": true, "unicode/utf8": true}

// passed follows an argument of call, or its method receiver when arg is nil:
// into the callee, which may keep it, and through the result.
func (u *uses) passed(call *ast.CallExpr, arg ast.Expr, l *local, seen map[*ast.Object]bool) bool {
	if _, ok := u.parent[call].(*ast.GoStmt); ok {
		return true // the end of the scope need not wait for it
	}
	var fn *ast.FuncDecl
	switch f := unparen(call.Fun).(type) {
	case *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.InterfaceType:
		return u.flows(call, l, seen) // a conversion
	case *ast.Ident:
		if f.Obj == nil {
			return f.Name != "any" || u.flows(call, l, seen)
		}
		if f.Obj.Kind == ast.Typ {
			return u.flows(call, l, seen)
		}
		fn, _ = f.Obj.Decl.(*ast.FuncDecl)
	case *ast.SelectorExpr:
		if readOnlyPackages[u.pkg(f.X)] {
			return u.flows(call, l, seen)
		}
		fn = u.method(f.X, f.Sel.Name)
	}
	if fn == nil || fn.Body == nil {
		return true
	}
	params := fn.Type.Params
	if arg == nil {
		params = fn.Recv
	}
	var obj *ast.Object
	n := 0
	for _, field := range params.List {
		for _, name := range field.Names {
			_, variadic := field.Type.(*ast.Ellipsis)
			if arg == nil || n < len(call.Args) && call.Args[n] == arg && !variadic {
				obj = name.Obj
				if name.Name == "_" {
					return !scalarResults(fn) && u.flows(call, l, seen)
				}
			}
			n++
		}
	}
	callee := u.of(fn)
	if arg == nil && n == 0 {
		return !scalarResults(fn) && u.flows(call, l, seen) // an unnamed receiver
	}
	if obj == nil || callee == nil || len(fn.Body.List) == 0 {
		return obj == nil || callee == nil
	}
	if callee.escapes(obj, &local{list: fn.Body.List}, seen) {
		return true
	}
	return !scalarResults(fn) && u.flows(call, l, seen)
}

// reaches follows a reference assigned to target.
func (u *uses) reaches(target ast.Expr, l *local, seen map[*ast.Object]bool) bool {
	id, ok := target.(*ast.Ident)
	if !ok {
		return true
	}
	if id.Name == "_" || seen[id.Obj] {
		return false
	}
	if id.Obj == nil || u.names[id.Obj] == "" {
		return true
	}
	// Runs before the renaming, so End is exact.
	first, last := l.list[0].Pos(), l.list[len(l.list)-1].End()
	if pos := id.Obj.Pos(); pos < first || pos >= last {
		return true
	}
	return u.escapes(id.Obj, l, seen)
}

// runsInScope reports whether e is evaluated before l's scope ends: not in a
// deferred call, a goroutine or a stored function literal, and not in a call made by the
// return that a release would precede.
func (u *uses) runsInScope(e ast.Expr, l *local) bool {
	inCall := false
	for n := u.parent[e]; n != nil; n = u.parent[n] {
		switch n := n.(type) {
		case *ast.CallExpr:
			id, ok := n.Fun.(*ast.Ident)
			inCall = inCall || !ok || id.Name != "len" && id.Name != "cap"
		case *ast.ReturnStmt:
			if inCall {
				return false
			}
		case *ast.DeferStmt:
			return false
		case *ast.FuncLit:
			if n.Pos() < l.list[0].Pos() {
				return true // l is declared inside this literal
			}
			call, ok := u.parent[n].(*ast.CallExpr)
			if !ok || call.Fun != ast.Expr(n) {
				return false
			}
			if _, spawned := u.parent[call].(*ast.GoStmt); spawned {
				return false
			}
			inCall = false
		}
	}
	return true
}

// scalarResults reports whether nothing fn returns can refer to an argument.
func scalarResults(fn *ast.FuncDecl) bool {
	if fn.Type.Results == nil {
		return true
	}
	for _, f := range fn.Type.Results.List {
		id, ok := f.Type.(*ast.Ident)
		if !ok || !noStorageType(id) {
			return false
		}
	}
	return true
}

// transformClauses instruments the clauses of a switch, type switch or
// select. Case expressions are headers (unobservedGaps); only their function
// literals are instrumented.
func (t *transformer) transformClauses(body *ast.BlockStmt) {
	if body == nil {
		return
	}
	if t.scope == nil {
		t.instrumentFuncLits(body, true, nil)
		return
	}
	for _, clause := range body.List {
		switch c := clause.(type) {
		case *ast.CaseClause:
			for _, e := range c.List {
				t.instrumentFuncLits(e, false, nil)
			}
			t.enterSwitch = true
			c.Body = t.transformClause(c.Body)
		case *ast.CommClause:
			if c.Comm != nil {
				t.instrumentFuncLits(c.Comm, false, nil)
			}
			t.enterSwitch = true
			c.Body = t.transformClause(c.Body)
		}
	}
}

// transformClause instruments a statement list that has no braces.
func (t *transformer) transformClause(list []ast.Stmt) []ast.Stmt {
	if len(list) == 0 {
		t.enterSwitch = false
		return list
	}
	block := &ast.BlockStmt{List: list, Rbrace: t.end(list[len(list)-1])}
	return t.transformBlockStmt(block).List
}

// labeled instruments the statement under a label, keeping the label on the
// loop, switch or select itself so that `break L` and `continue L` compile.
func (t *transformer) labeled(s *ast.LabeledStmt) []ast.Stmt {
	if t.scope == nil {
		t.instrumentFuncLits(s.Stmt, true, nil)
		return []ast.Stmt{s}
	}
	inner := s.Stmt
	out := t.transformClause([]ast.Stmt{inner})
	for i, st := range out {
		if st == inner {
			out[i] = s
		} else if b, ok := st.(*ast.BlockStmt); ok && b.List[len(b.List)-1] == inner {
			b.List[len(b.List)-1] = s // a range over a computed operand
		}
	}
	return out
}

// instrumentFuncLits instruments the bodies of the outermost function
// literals in n. Nested statement lists and labeled statements are left to
// their own pass, unless whole is set because they will not get one.
func (t *transformer) instrumentFuncLits(n ast.Node, whole bool, done func(*ast.FuncLit)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt, *ast.LabeledStmt:
			return whole
		case *ast.FuncLit:
			if n.Type.Params != nil {
				for _, f := range n.Type.Params.List {
					isChan := noStorageType(f.Type)
					for _, nm := range f.Names {
						if nm.Name != "_" && !isChan && !t.tracked[nm.Name] {
							t.tracked[nm.Name] = true
							t.alias[nm.Name] = true
						}
					}
				}
			}
			t.enterLit = n
			t.transformBlockStmt(n.Body)
			if done != nil {
				done(n)
			}
			return false
		}
		return true
	})
}

// nested reports whether the statement being instrumented lies in a nested
// statement list of a scoped function. Only there do the rules below apply.
func (t *transformer) nested() bool { return t.scope != nil && len(t.blocks) > 1 }

// registers reports whether the value assigned to name is registered here. In
// a nested list only what is certainly new storage is, or what has a planned
// release. Another value built from an allocation (`b := clone([]byte{1})`)
// may be that storage, somebody else's or none, so it is a gap, unless syntax
// shows that it holds no storage.
func (t *transformer) registers(rhs ast.Expr, stmt ast.Node, name string) bool {
	if arrayLiteral(rhs) {
		// The array has no storage identity to register.
		t.gapRelease(stmt, name, "an array element holds an allocation")
		return false
	}
	if !t.nested() || rhs == nil || directAllocation(rhs) && !valueLiteral(rhs) || len(t.planByAlloc[t.fset.Position(stmt.Pos()).Line]) > 0 {
		return true
	}
	rhs = unparen(rhs)
	if _, binary := rhs.(*ast.BinaryExpr); binary || valueLiteral(rhs) {
		return false
	}
	if call, ok := rhs.(*ast.CallExpr); ok {
		if id, ok := call.Fun.(*ast.Ident); ok {
			if t.allocFuncs[id.Name] {
				return true
			}
			if id.Obj == nil && (id.Name == "len" || id.Name == "cap" || id.Name == "copy" || noStorageType(id)) {
				return false
			}
			if id.Obj != nil {
				if fn, ok := id.Obj.Decl.(*ast.FuncDecl); ok && scalarResults(fn) {
					return false
				}
			}
		}
	}
	t.gapRelease(stmt, name, "may hold storage it did not allocate")
	return false
}

// gapRelease reports, once per variable, that nothing checks its release.
func (t *transformer) gapRelease(at ast.Node, name, why string) {
	if !t.waived[name] {
		t.waived[name] = true
		t.unchecked++
		t.noteUnsupported(at, "release of "+name+" not checked: "+why)
	}
}

// adopt decides who releases an allocation just bound to name in a nested
// list; owned says name already had a scope-exit release. It returns the
// statement that waives the obligation when no release can be placed safely:
// accesses stay observed, but nothing checks the end of the lifetime, so that
// is a gap. A package variable keeps its obligation: see exits.go.
func (t *transformer) adopt(at ast.Node, name string, owned bool) []ast.Stmt {
	if !t.nested() || owned {
		return nil
	}
	l, why := t.scope[name], ""
	if l == nil {
		if t.inPackage(name, at.Pos()) {
			t.unchecked++
			t.noteUnsupported(at, "release of "+name+" not checked at the end of a function: a package variable")
		}
		return nil
	}
	if l.ends {
		why = "its scope can be left early"
	}
	if len(t.planVars[name]) > 0 {
		for _, p := range t.planVars[name] {
			if l.header || !l.top && p.ReleaseLine > t.fset.Position(t.end(l.list[len(l.list)-1])).Line {
				t.planDone[p] = true
				t.planGap(p, "proposed release point lies outside the scope of "+originalName(name))
				why = "its planned release is out of scope"
			}
		}
	} else if why == "" && !t.planOwned[name] {
		why = l.borrowed
	}
	if why == "" {
		return nil
	}
	t.alias[name] = true
	t.gapRelease(at, name, why)
	return []ast.Stmt{t.waive(name)}
}

func (t *transformer) waive(name string) ast.Stmt {
	return &ast.ExprStmt{X: t.trackerCall("Waive", []ast.Expr{t.ident(name)})}
}

// A waived name may hold storage the variable does not own, so `v = nil` must
// release only an allocation that was assigned to v itself. Which names are
// waived is known at the end of the function: a loop may run a later clause
// first.

// variableKey identifies a local in the whole package. In a function that is
// not scoped, the locals of one name share it.
func (t *transformer) variableKey(name string) ast.Expr {
	if t.scope[name] == nil {
		return t.stringLiteral(name + "@" + t.positionString(t.funcBody.Lbrace))
	}
	return t.stringLiteral(name + "@" + t.positionString(t.scope[name].pos))
}

// assigned records that name was assigned the allocation it now holds.
func (t *transformer) assigned(name string) []ast.Stmt {
	if t.scope[name] == nil && len(t.borrows) == 0 {
		return nil
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("Assigned", []ast.Expr{t.ident(name), t.variableKey(name)})}}
}

// recordDrop keeps the releases of `name = nil` in a block for guardDrops.
func (t *transformer) recordDrop(name string, pos token.Pos, rel []ast.Stmt) []ast.Stmt {
	if t.scope[name] == nil || len(rel) == 0 || t.inPackage(name, pos) {
		return rel
	}
	block := &ast.BlockStmt{List: rel}
	t.drops[name] = append(t.drops[name], block)
	return []ast.Stmt{block}
}

// guardDrops makes the recorded releases of waived names conditional.
func (t *transformer) guardDrops() {
	for name, blocks := range t.drops {
		if !t.waived[name] {
			continue
		}
		for _, b := range blocks {
			args := append([]ast.Expr{t.ident(name), t.variableKey(name)}, t.grown[name]...)
			b.List = []ast.Stmt{&ast.IfStmt{Cond: t.trackerCall("WasAssigned", args), Body: &ast.BlockStmt{List: b.List}}}
		}
	}
}

// listLocals returns the variables of a scoped function that list declares.
func (t *transformer) listLocals(list []ast.Stmt) []string {
	var names []string
	for name, l := range t.scope {
		if !l.header && len(list) > 0 && &l.list[0] == &list[0] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// closeList ends the scope of the variables list declares: it reports planned
// releases never placed.
func (t *transformer) closeList(list, stmts []ast.Stmt) []ast.Stmt {
	for _, name := range t.listLocals(list) {
		for _, p := range t.planVars[name] {
			if t.planDone[p] {
				continue
			}
			t.planDone[p] = true
			t.planGap(p, "proposed release point does not fall on a releasable statement in the scope of "+originalName(name))
			t.planOwned[name] = false
			if t.scope[name].borrowed != "" && !t.alias[name] {
				stmts = placeReleases(stmts, []ast.Stmt{t.waive(name)})
				t.alias[name] = true
			}
		}
		delete(t.planVars, name)
	}
	return stmts
}

// placeReleases puts releases at the end of a statement list: before a
// trailing return or branch. The end of a list that finishes with any other
// terminating statement is never reached, and a statement there would stop
// the function from compiling ("missing return"), so nothing is added.
func placeReleases(stmts, rel []ast.Stmt) []ast.Stmt {
	if n := len(stmts); n > 0 {
		switch last := stmts[n-1].(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
			return append(append(append([]ast.Stmt{}, stmts[:n-1]...), rel...), last)
		default:
			if isTerminating(last, "") {
				return stmts
			}
		}
	}
	return append(stmts, rel...)
}

// isTerminating follows the Go specification's "terminating statements";
// label is the label attached to s, if any.
func isTerminating(s ast.Stmt, label string) bool {
	endsTerminating := func(list []ast.Stmt) bool {
		return len(list) > 0 && isTerminating(list[len(list)-1], "")
	}
	clauses := func(body *ast.BlockStmt, needDefault bool) bool {
		hasDefault := false
		for _, c := range body.List {
			var list []ast.Stmt
			switch c := c.(type) {
			case *ast.CaseClause:
				list, hasDefault = c.Body, hasDefault || c.List == nil
			case *ast.CommClause:
				list = c.Body
			}
			fallsThrough := false
			if n := len(list); n > 0 {
				b, ok := list[n-1].(*ast.BranchStmt)
				fallsThrough = ok && b.Tok == token.FALLTHROUGH
			}
			if hasBreak(list, label, true) || !fallsThrough && !endsTerminating(list) {
				return false
			}
		}
		return hasDefault || !needDefault
	}
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.GOTO
	case *ast.ExprStmt:
		c, ok := s.X.(*ast.CallExpr)
		return ok && isPanic(c)
	case *ast.BlockStmt:
		return endsTerminating(s.List)
	case *ast.IfStmt:
		return s.Else != nil && isTerminating(s.Body, "") && isTerminating(s.Else, "")
	case *ast.ForStmt:
		return s.Cond == nil && !hasBreak(s.Body.List, label, true)
	case *ast.SwitchStmt:
		return clauses(s.Body, true)
	case *ast.TypeSwitchStmt:
		return clauses(s.Body, true)
	case *ast.SelectStmt:
		return clauses(s.Body, false)
	case *ast.LabeledStmt:
		return isTerminating(s.Stmt, s.Label.Name)
	}
	return false
}

// hasBreak reports whether list breaks out of the enclosing statement: an
// unlabeled break not captured by a nested statement, or `break label`.
func hasBreak(list []ast.Stmt, label string, unlabeled bool) bool {
	found := false
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.BranchStmt:
				if n.Tok == token.BREAK && (n.Label == nil && unlabeled || n.Label != nil && n.Label.Name == label) {
					found = true
				}
			case *ast.ForStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.RangeStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.SwitchStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.TypeSwitchStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.SelectStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			}
			return !found
		})
	}
	return found
}
