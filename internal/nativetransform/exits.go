package nativetransform

import (
	"errors"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// A scope can end anywhere a return, break, continue, goto or panic leaves it,
// not only at its closing brace. This file places the scope-exit releases on
// every such path, and decides when the end of a scope is a release point.

// blockScope is one block the walker is inside.
type blockScope struct {
	block *ast.BlockStmt
	lit   *ast.FuncLit // the function literal it is the body of
	decls []string     // tracked variables it declares, in order
	// loop and breakable say what an unlabeled continue or break leaves.
	loop, breakable bool
}

func (t *transformer) openBlock(block *ast.BlockStmt) {
	b := &blockScope{block: block, loop: t.enterLoop, breakable: t.enterLoop || t.enterSwitch}
	b.lit = t.enterLit
	t.enterLit, t.enterLoop, t.enterSwitch = nil, false, false
	if b.lit != nil {
		b.decls = resultNames(b.lit.Type)
	}
	t.blocks = append(t.blocks, b)
}

// resultNames lists the named results of a function type.
func resultNames(f *ast.FuncType) []string {
	var out []string
	if f.Results != nil {
		for _, field := range f.Results.List {
			for _, n := range field.Names {
				out = append(out, n.Name)
			}
		}
	}
	return out
}

// noteDecl records a variable declared in the innermost block.
func (t *transformer) noteDecl(name string) {
	if len(t.blocks) == 0 {
		return
	}
	if b := t.blocks[len(t.blocks)-1]; !slices.Contains(b.decls, name) {
		b.decls = append(b.decls, name)
	}
}

// isPanic reports whether s is a call of panic.
func isPanic(s ast.Stmt) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "panic"
}

// isExit reports whether control never reaches the statement after s.
func isExit(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok != token.FALLTHROUGH
	}
	return isPanic(s)
}

// exitReleases returns the releases to place before stmt when it leaves
// scopes early.
func (t *transformer) exitReleases(stmt ast.Stmt) []ast.Stmt {
	if !isExit(stmt) || len(t.blocks) == 0 {
		return nil
	}
	branch, isBranch := stmt.(*ast.BranchStmt)

	// from is the outermost block the statement leaves.
	from := len(t.blocks)
	for from > 0 && !t.stays(branch, t.blocks[from-1]) {
		from--
		if b := t.blocks[from]; b.lit != nil || !isBranch && b.block == t.funcBody {
			break
		}
	}

	// results are the variables whose storage the caller receives. plain ones
	// are returned whole and by name, and the caller of a plain function
	// registers them. It cannot do so for a reslice, for named results
	// (returned by a bare return, or after a recovered panic), or for the
	// results of a method or a function literal.
	var results []string
	plain := false
	if !isBranch && from < len(t.blocks) {
		ftype, isLit := t.funcType, false
		if lit := t.blocks[from].lit; lit != nil {
			ftype, isLit = lit.Type, true
		}
		ret, _ := stmt.(*ast.ReturnStmt)
		if ret != nil && len(ret.Results) > 0 {
			plain = !isLit && !t.isMethod
			for _, r := range ret.Results {
				if name := referenceRoot(r); name != "" {
					results = append(results, name)
					if _, ok := r.(*ast.Ident); !ok {
						plain = false
					}
				}
			}
		} else {
			results = resultNames(ftype)
		}
	}

	var out []ast.Stmt
	release := func(v string, declaredIn *ast.BlockStmt) {
		if t.alias[v] || t.planOwned[v] && !t.planPending(v, stmt) {
			return
		}
		if !t.names.same(v, stmt.Pos(), declaredIn.Rbrace) {
			t.noteUnsupported(stmt, "early exit: "+v+" is hidden by another "+v+" here, so its release is not placed")
			return
		}
		var call ast.Expr
		switch {
		case t.planOwned[v]:
			// The plan releases further on; this path never gets there.
			call = t.trackerCall("ReleaseIfLive", []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(stmt.Pos()))})
		case slices.Contains(results, v):
			if plain {
				return
			}
			call = t.trackerCall("Unplaced", []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(stmt.Pos()))})
		case isBranch:
			call = t.scopeRelease(v, stmt.Pos(), t.holdersOutside(v, t.blocks[from].block)).(*ast.ExprStmt).X
		default:
			holders := t.packageHolders(v)
			for _, r := range results {
				if t.sources[r][v] {
					holders = append(holders, r)
				}
			}
			call = t.scopeRelease(v, stmt.Pos(), holders).(*ast.ExprStmt).X
		}
		if isBranch {
			out = append(out, &ast.ExprStmt{X: call})
			return
		}
		// Deferred here, the release runs after the operands of the return
		// or panic are evaluated and before any deferred call of the
		// program, such as the Done that lets another goroutine go on.
		out = append(out, &ast.DeferStmt{Call: call.(*ast.CallExpr)})
	}

	nested := map[string]bool{}
	for i := len(t.blocks) - 1; i >= 0; i-- {
		b := t.blocks[i]
		if b.block == t.funcBody {
			break // its variables are the ones no nested block declares
		}
		for _, v := range b.decls {
			if !nested[v] && t.tracked[v] && i >= from {
				release(v, b.block)
			}
			nested[v] = true
		}
	}
	if from < len(t.blocks) && t.blocks[from].block == t.funcBody {
		for _, v := range t.sortedTracked() {
			if !nested[v] {
				release(v, t.funcBody)
			}
		}
	}
	return out
}

// stays reports whether a branch statement remains inside b. A return or a
// panic (a nil branch) leaves every block of its function.
func (t *transformer) stays(branch *ast.BranchStmt, b *blockScope) bool {
	if branch == nil {
		return false
	}
	if branch.Label != nil {
		target, ok := labelTarget(branch)
		if !ok {
			return true
		}
		inside := b.block.Pos() <= target.Pos() && target.Pos() < b.block.End()
		return inside
	}
	// Unlabeled: the innermost loop (or switch) body is the last one left.
	for i := len(t.blocks) - 1; i >= 0 && t.blocks[i] != b; i-- {
		if t.blocks[i].loop || branch.Tok == token.BREAK && t.blocks[i].breakable {
			return true
		}
	}
	return false
}

func labelTarget(branch *ast.BranchStmt) (*ast.LabeledStmt, bool) {
	if branch.Label.Obj == nil {
		return nil, false
	}
	l, ok := branch.Label.Obj.Decl.(*ast.LabeledStmt)
	return l, ok
}

// planPending reports whether v has a planned release that lies beyond stmt,
// so that leaving at stmt skips it.
func (t *transformer) planPending(v string, stmt ast.Stmt) bool {
	last := t.blocks[len(t.blocks)-1].block
	for _, p := range t.planVars[v] {
		if t.planDone[p] {
			continue
		}
		// A release at the end of the block goes before its last statement.
		if p.AtBlockEnd && last.List[len(last.List)-1] == stmt && t.fset.Position(last.Rbrace).Line == p.ReleaseLine {
			continue
		}
		return true
	}
	return false
}

// scopeRelease is the release of an owned variable at the end of its scope.
// holders are variables that outlive the scope and may hold its storage.
func (t *transformer) scopeRelease(v string, pos token.Pos, holders []string) ast.Stmt {
	method, args := "ReleaseValue", []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(pos))}
	if t.deferUsed[v] || t.names.packageLevel(v, pos) && !t.scopedGlobals[v] {
		// Deferred calls of the program still use the storage after this
		// point, or a package variable keeps it: not a release point.
		method = "Unplaced"
	} else if len(holders) > 0 {
		method = "ReleaseUnlessOutlived"
		for _, h := range holders {
			args = append(args, t.ident(h))
		}
	}
	return &ast.ExprStmt{X: t.trackerCall(method, args)}
}

// packageHolders lists the package variables that v's storage was assigned to.
// Those under the scope-exit policy are left out: see scopedGlobals.
func (t *transformer) packageHolders(v string) []string {
	var out []string
	for _, h := range sortedNames(t.globalTracked) {
		if h != v && t.sources[h][v] && !t.scopedGlobals[h] && t.names.packageLevel(h, t.funcBody.Rbrace) {
			out = append(out, h)
		}
	}
	return out
}

// holdersOutside lists the variables declared outside block that v's storage
// was assigned to.
func (t *transformer) holdersOutside(v string, block *ast.BlockStmt) []string {
	out := t.packageHolders(v)
	for _, h := range t.sortedTracked() {
		if h != v && t.sources[h][v] && t.names.declaredOutside(h, block) {
			out = append(out, h)
		}
	}
	return out
}

// nilRelease handles `v = nil`, a logical release point unless v only borrows
// its storage from a variable that still holds it.
func (t *transformer) nilRelease(v string, s ast.Stmt) []ast.Stmt {
	args := []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(s.Pos()))}
	for _, src := range sortedNames(t.sources[v]) {
		if src != v && t.names.lookup(src, s.Pos()) != nil {
			args = append(args, t.ident(src))
		}
	}
	switch {
	case len(args) > 2:
		return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("ReleaseUnlessHeld", args)}}
	case t.alias[v] && !t.owns[v]:
		// A parameter, or a view of storage owned elsewhere. An append that
		// grew it gave it storage of its own.
		if len(t.grown[v]) == 0 {
			return nil
		}
		return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("ReleaseGrown", append(args, t.grown[v]...))}}
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("ReleaseValue", args)}}
}

// noteSources records which variables `x := y`, `x = y[a:b]` and `x = &y[i]`
// copy a reference from.
func (t *transformer) noteSources(s *ast.AssignStmt) {
	if len(s.Lhs) != len(s.Rhs) {
		return
	}
	for i, l := range s.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		from := referenceRoot(s.Rhs[i])
		if from == "" || from == id.Name || !t.tracked[from] && !t.globalTracked[from] {
			continue
		}
		if t.sources[id.Name] == nil {
			t.sources[id.Name] = map[string]bool{}
		}
		t.sources[id.Name][from] = true
		for name := range t.sources[from] {
			t.sources[id.Name][name] = true
		}
	}
}

// referenceRoot returns the variable whose storage e refers to: x for `x`,
// `x[a:b]`, `&x[i]` and `&x.f`. An element or a field is another value.
func referenceRoot(e ast.Expr) string {
	address := false
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.ParenExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return ""
			}
			address, e = true, x.X
		case *ast.IndexExpr:
			if !address {
				return ""
			}
			e = x.X
		case *ast.SelectorExpr:
			if !address {
				return ""
			}
			e = x.X
		default:
			return ""
		}
	}
}

// deferredNames lists the names the deferred calls in body can reach: those a
// defer statement mentions, and through them the variables they were copied
// from and the ones the function literals they hold mention.
func deferredNames(body *ast.BlockStmt) map[string]bool {
	out := map[string]bool{}
	mentions := func(n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				out[id.Name] = true
			}
			return true
		})
	}
	bind := func(l, r ast.Expr) {
		if id, ok := l.(*ast.Ident); !ok || !out[id.Name] {
			return
		}
		if lit, ok := r.(*ast.FuncLit); ok {
			mentions(lit.Body)
		} else if name := referenceRoot(r); name != "" {
			out[name] = true
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if d, ok := n.(*ast.DeferStmt); ok {
			mentions(d.Call)
		}
		return true
	})
	for before := -1; before != len(out); {
		before = len(out)
		ast.Inspect(body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.AssignStmt:
				for i := range s.Lhs {
					if len(s.Lhs) == len(s.Rhs) {
						bind(s.Lhs[i], s.Rhs[i])
					}
				}
			case *ast.ValueSpec:
				for i := range s.Values {
					if len(s.Names) == len(s.Values) {
						bind(s.Names[i], s.Values[i])
					}
				}
			}
			return true
		})
	}
	return out
}

// grownBy lists, per variable, the positions of its `x = append(x, ...)`.
func (t *transformer) grownBy(body *ast.BlockStmt) map[string][]ast.Expr {
	out := map[string][]ast.Expr{}
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(*ast.AssignStmt); ok {
			if name, _, ok := appendAssign(s); ok {
				out[name] = append(out[name], t.stringLiteral(t.positionString(s.Pos())))
			}
		}
		return true
	})
	return out
}

func sortedNames(m map[string]bool) []string {
	var out []string
	for name := range m {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// nameScopes resolves names lexically. Types are not needed and imports are
// not loaded, so the type checker's errors are ignored.
type nameScopes struct {
	pkg *types.Package
	// local names the variables declared inside functions of the file.
	local map[string]bool
	info  *types.Info
}

func resolveNames(fset *token.FileSet, file *ast.File) nameScopes {
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Error: func(error) {}, Importer: noImports{}}
	pkg, _ := conf.Check("p", fset, []*ast.File{file}, info)
	n := nameScopes{pkg, map[string]bool{}, info}
	for id, obj := range info.Defs {
		if v, ok := obj.(*types.Var); ok && v.Parent() != pkg.Scope() {
			n.local[id.Name] = true
		}
	}
	return n
}

type noImports struct{}

func (noImports) Import(string) (*types.Package, error) { return nil, errors.New("not loaded") }

// lookup returns the variable name denotes at pos, or nil.
func (n nameScopes) lookup(name string, pos token.Pos) *types.Var {
	if n.pkg == nil {
		return nil
	}
	inner := n.pkg.Scope().Innermost(pos)
	if inner == nil {
		return nil
	}
	_, obj := inner.LookupParent(name, pos)
	v, _ := obj.(*types.Var)
	return v
}

// same reports whether name denotes the same variable at both positions. A
// name the file does not declare is a package variable of another file.
func (n nameScopes) same(name string, a, b token.Pos) bool {
	v := n.lookup(name, a)
	return v == n.lookup(name, b) && (v != nil || !n.local[name])
}

// packageLevel reports whether name denotes a package variable at pos.
func (n nameScopes) packageLevel(name string, pos token.Pos) bool {
	v := n.lookup(name, pos)
	return v != nil && v.Parent() == n.pkg.Scope() || v == nil && !n.local[name]
}

// packageReferences lists the package variables that hold a slice, map or
// pointer. Any function may allocate, read or drop their storage.
func (n nameScopes) packageReferences() []string {
	var out []string
	for _, name := range n.pkg.Scope().Names() {
		if v, ok := n.pkg.Scope().Lookup(name).(*types.Var); ok {
			switch v.Type().Underlying().(type) {
			case *types.Slice, *types.Map, *types.Pointer:
				out = append(out, name)
			}
		}
	}
	return out
}

// declaredOutside reports whether name, just before block ends, denotes a
// local variable declared outside it.
func (n nameScopes) declaredOutside(name string, block *ast.BlockStmt) bool {
	v := n.lookup(name, block.Rbrace)
	return v != nil && v.Parent() != n.pkg.Scope() && (v.Pos() < block.Pos() || v.Pos() >= block.End())
}
