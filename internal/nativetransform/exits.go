package nativetransform

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
)

// A scope can end anywhere a return, break, continue, goto or panic leaves it,
// not only at its closing brace. This file places the scope-exit releases on
// every such path, and decides when the end of a scope is a release point.

// blockScope is one block the walker is inside.
type blockScope struct {
	block *ast.BlockStmt
	// from and to are where it lies in the source. A clause has no braces.
	from, to token.Pos
	lit      *ast.FuncLit // the function literal it is the body of
	decls    []string     // tracked variables it declares, in order
	// loop and breakable say what an unlabeled continue or break leaves.
	loop, breakable bool
}

func (t *transformer) openBlock(block *ast.BlockStmt) {
	b := &blockScope{block: block, from: block.Lbrace, to: block.Rbrace, loop: t.enterLoop, breakable: t.enterLoop || t.enterSwitch}
	b.lit = t.enterLit
	t.enterLit, t.enterLoop, t.enterSwitch = nil, false, false
	if !b.from.IsValid() && len(block.List) > 0 {
		b.from = block.List[0].Pos()
	}
	if b.lit != nil {
		b.decls = resultNames(b.lit.Type)
	}
	b.decls = append(b.decls, t.listLocals(block.List)...)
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

// isExit reports whether control never reaches the statement after s.
func isExit(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok != token.FALLTHROUGH
	}
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	return ok && isPanic(call)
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
			plain = !isLit && !t.isMethod && t.allocFuncs[t.planFunc]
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
		if !t.same(v, stmt.Pos(), declaredIn.Rbrace) {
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
			call = t.scopeRelease(v, declaredIn, stmt.Pos(), t.holdersOutside(v, t.blocks[from])).(*ast.ExprStmt).X
		default:
			var holders []string
			for _, r := range results {
				if t.mayHold(r, v) {
					holders = append(holders, r)
				}
			}
			call = t.scopeRelease(v, declaredIn, stmt.Pos(), holders).(*ast.ExprStmt).X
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
			if !nested[v] && t.functionLevel(v) {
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
		return b.from <= target.Pos() && target.Pos() < b.to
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
		if p.AtBlockEnd && last.Lbrace.IsValid() && last.List[len(last.List)-1] == stmt && t.fset.Position(last.Rbrace).Line == p.ReleaseLine {
			continue
		}
		return true
	}
	return false
}

// scopeRelease is the release of an owned variable at the end of its scope.
// declaredIn is the block that declares it, and holders are variables that
// outlive the scope and may hold its storage.
func (t *transformer) scopeRelease(v string, declaredIn *ast.BlockStmt, pos token.Pos, holders []string) ast.Stmt {
	method, args := "ReleaseValue", []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(pos))}
	if t.deferUsed[declaredIn][v] || t.inPackage(v, pos) {
		// Deferred calls of the program still use the storage after this
		// point, or a package variable keeps it: not a release point.
		method = "Unplaced"
	} else if len(holders) > 0 {
		method = "ReleaseUnlessOutlived"
		for _, h := range holders {
			args = append(args, t.ident(h))
		}
	}
	if method == "ReleaseValue" {
		args = append(args, t.ident("true"))
	}
	return &ast.ExprStmt{X: t.ifAssigned(v, pos, t.trackerCall(method, args))}
}

// holdersOutside lists the variables declared outside block that v's storage
// was assigned to.
func (t *transformer) holdersOutside(v string, block *blockScope) []string {
	var out []string
	names := maps.Clone(t.tracked)
	for h := range t.returned {
		names[h] = true // not tracked, but it can keep v's storage in use
	}
	for _, h := range sortedNames(names) {
		if h != v && t.mayHold(h, v) && t.declaredOutside(h, block) {
			out = append(out, h)
		}
	}
	return out
}

// nilRelease handles `v = nil`, a logical release point unless v only borrows
// its storage from a variable that still holds it.
func (t *transformer) nilRelease(v string, s ast.Stmt) []ast.Stmt {
	args := []ast.Expr{t.ident(v), t.stringLiteral(t.positionString(s.Pos()))}
	if t.inPackage(v, s.Pos()) {
		stored := t.ident(strconv.FormatBool(t.names.stored[v]))
		return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("DropPackage", append(args, t.stringLiteral(v), stored))}}
	}
	for _, src := range sortedNames(t.sources[v]) {
		if src != v && t.visible(src, s.Pos()) {
			args = append(args, t.ident(src))
		}
	}
	switch {
	case len(args) > 2:
		return []ast.Stmt{&ast.ExprStmt{X: t.ifAssigned(v, s.Pos(), t.trackerCall("ReleaseUnlessHeld", args))}}
	case t.alias[v] && !t.owns[v]:
		// A parameter, or a view of storage owned elsewhere. An append that
		// grew it gave it storage of its own.
		if len(t.grown[v]) == 0 {
			return nil
		}
		return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("ReleaseGrown", append(args, t.grown[v]...))}}
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.ifAssigned(v, s.Pos(), t.trackerCall("ReleaseValue", append(args, t.ident("true"))))}}
}

// mayHold reports whether h was assigned v's reference, or the result of a call
// that may have returned it.
func (t *transformer) mayHold(h, v string) bool {
	return t.sources[h][v] || t.returned[h][v]
}

// opaqueCall returns the call whose result e is, is part of or was loaded
// through, if that may be storage that existed before: one of its arguments, or
// anything the callee can reach.
func opaqueCall(e ast.Expr) *ast.CallExpr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.TypeAssertExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && types.Universe.Lookup(id.Name) != nil {
				return nil
			}
			return x
		default:
			return nil
		}
	}
}

// eachResult calls f for every variable s assigns the result of an opaque call.
func eachResult(s *ast.AssignStmt, f func(name string, call *ast.CallExpr)) {
	for i, l := range s.Lhs {
		r := s.Rhs[0]
		if len(s.Lhs) == len(s.Rhs) {
			r = s.Rhs[i]
		}
		id, ok := l.(*ast.Ident)
		if call := opaqueCall(r); ok && id.Name != "_" && call != nil {
			f(id.Name, call)
		}
	}
}

// borrowers names the variables of body that are assigned the result of an
// opaque call somewhere, or a copy of such a variable. Their releases must
// check that they own the storage they hold.
func (t *transformer) borrowers(body *ast.BlockStmt) map[string]bool {
	out := map[string]bool{}
	var assigns []*ast.AssignStmt
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			assigns = append(assigns, s)
		case *ast.DeclStmt:
			assigns = append(assigns, initialValues(s)...)
		}
		return true
	})
	for _, s := range assigns {
		if !t.stmtContainsAllocation(s) {
			eachResult(s, func(name string, _ *ast.CallExpr) { out[name] = true })
		}
	}
	for before := 0; before != len(out); {
		before = len(out)
		for _, s := range assigns {
			for i, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); ok && len(s.Lhs) == len(s.Rhs) && id.Name != "_" && out[referenceRoot(s.Rhs[i])] {
					out[id.Name] = true
				}
			}
		}
	}
	return out
}

// initialValues gives each `var x, y = v, w` of d as an assignment.
func initialValues(d *ast.DeclStmt) []*ast.AssignStmt {
	var out []*ast.AssignStmt
	gd, ok := d.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return nil
	}
	for _, spec := range gd.Specs {
		if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Values) > 0 {
			s := &ast.AssignStmt{TokPos: vs.Pos(), Tok: token.DEFINE, Rhs: vs.Values}
			for _, name := range vs.Names {
				s.Lhs = append(s.Lhs, name)
			}
			out = append(out, s)
		}
	}
	return out
}

// ifAssigned makes the release of v that call performs at pos apply only to
// storage v owns, if v may also hold the result of an opaque call. The other
// variables it may have that storage from are passed along: while one of them
// that owned it before v still holds it, v only borrows it.
func (t *transformer) ifAssigned(v string, pos token.Pos, call ast.Expr) ast.Expr {
	if !t.borrows[v] || t.packageLevel(v, t.at) {
		return call
	}
	from := maps.Clone(t.returned[v])
	if from == nil {
		from = map[string]bool{}
	}
	maps.Copy(from, t.sources[v])
	c := call.(*ast.CallExpr)
	args := []ast.Expr{c.Args[0], t.variableKey(v)}
	for _, name := range sortedNames(from) {
		if name != v && t.oneVariable(name, pos) {
			args = append(args, t.variableKey(name), t.ident(name))
		}
	}
	c.Args[0] = t.trackerCall("IfAssigned", args)
	return call
}

// oneVariable reports whether name can be used at pos and its variableKey
// stands for that variable alone.
func (t *transformer) oneVariable(name string, pos token.Pos) bool {
	if t.scope != nil {
		l := t.scope[name]
		return l == nil || l.pos < pos && t.visible(name, pos)
	}
	return t.declared[name] < 2 && t.visible(name, pos)
}

// declarations counts the variables of each name that fn can refer to.
func (n nameScopes) declarations(fn *ast.FuncDecl) map[string]int {
	out := map[string]int{}
	ast.Inspect(fn, func(node ast.Node) bool {
		id, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		if v, ok := n.info.Defs[id].(*types.Var); ok && !v.IsField() {
			out[id.Name]++
			if n.pkg.Scope().Lookup(id.Name) != nil {
				out[id.Name]++ // hides a package variable
			}
		}
		return true
	})
	return out
}

// moved passes ownership on where s copies a reference, as in `x = y` or
// `prev, cur = cur, prev`, for the release of a variable that may also hold call
// results: see Tracker.Moved.
func (t *transformer) moved(s *ast.AssignStmt) []ast.Stmt {
	if len(t.borrows) == 0 {
		return nil
	}
	var out []ast.Stmt
	for i, l := range s.Lhs {
		if i >= len(s.Rhs) {
			break // `x, ok = m[k]`, or the results of a call
		}
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		value := copiedValue(s.Rhs[i])
		from := referenceRoot(value)
		if from == id.Name || from == "" && !loads(value) || from != "" && !t.follows(from) {
			continue
		}
		args := []ast.Expr{t.ident(id.Name), t.variableKey(id.Name)}
		if from != "" && !t.packageLevel(from, id.Pos()) {
			args = append(args, t.variableKey(from))
		}
		if from != "" && from != referenceRoot(s.Rhs[i]) {
			t.mayReturn(id.Name, from) // through a conversion or an append
		}
		out = append(out, &ast.ExprStmt{X: t.trackerCall("Moved", args)})
	}
	return out
}

// copiedValue returns the expression whose storage e shares: the operand of a
// conversion, or the slice an append may extend in place. It is nil for the
// result of any other call.
func copiedValue(e ast.Expr) ast.Expr {
	for {
		e = unparen(e)
		call, ok := e.(*ast.CallExpr)
		if !ok {
			if opaqueCall(e) != nil {
				return nil
			}
			return e
		}
		if loads(call) {
			return call
		}
		if len(call.Args) == 0 {
			return nil
		}
		switch f := unparen(call.Fun).(type) {
		case *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.InterfaceType:
		case *ast.Ident:
			if f.Name != "append" && (f.Obj == nil || f.Obj.Kind != ast.Typ) {
				return nil
			}
		default:
			return nil
		}
		e = call.Args[0]
	}
}

// loads reports whether e reads a reference from a field, an element, a pointer
// or a channel.
func loads(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.SliceExpr:
		return loads(unparen(e.X))
	case *ast.CallExpr:
		// By now a receive is a call of the runtime.
		f, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || f.Sel.Name != "Recv" && f.Sel.Name != "Recv2" {
			return false
		}
		pkg, ok := f.X.(*ast.Ident)
		return ok && pkg.Name == "nativeshadow"
	case *ast.TypeAssertExpr, *ast.SelectorExpr, *ast.IndexExpr, *ast.StarExpr:
		return true
	}
	return false
}

// noteReturned records which variables a call may have returned the storage of.
// The names are compared by the storage they hold when the program runs, so one
// too many is harmless.
func (t *transformer) noteReturned(s *ast.AssignStmt) {
	eachResult(s, func(name string, call *ast.CallExpr) {
		t.mayReturn(name)
		for from := range t.mentioned(call) {
			t.mayReturn(name, from)
		}
	})
}

// mayReturn records that name may hold the storage of from, or any that from
// may hold. Without from, it may hold storage the function does not know.
func (t *transformer) mayReturn(name string, from ...string) {
	if t.returned[name] == nil {
		t.returned[name] = map[string]bool{}
	}
	for _, from := range from {
		t.returned[name][from] = true
		maps.Copy(t.returned[name], t.sources[from])
		maps.Copy(t.returned[name], t.returned[from])
	}
}

// headerInit returns the statement that runs first in the header of s, or nil.
func headerInit(s ast.Stmt) ast.Stmt {
	switch s := s.(type) {
	case *ast.IfStmt:
		return s.Init
	case *ast.ForStmt:
		return s.Init
	case *ast.SwitchStmt:
		return s.Init
	case *ast.TypeSwitchStmt:
		return s.Init
	}
	return nil
}

// mentioned names the variables in n that hold, or may hold, tracked storage.
func (t *transformer) mentioned(n ast.Node) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && t.follows(id.Name) {
			out[id.Name] = true
		}
		return true
	})
	return out
}

// replaced handles `x = f(…, x, …)`. When the result is other storage, the
// callee decided what becomes of the storage x held: no release point is known.
// The old value is kept in a block of its own, since goto must not jump over a
// declaration.
func (t *transformer) replaced(s *ast.AssignStmt) ast.Stmt {
	var pre, post []ast.Stmt
	if s.Tok != token.ASSIGN {
		return s
	}
	eachResult(s, func(name string, call *ast.CallExpr) {
		if !t.mentioned(call)[name] || !t.tracked[name] || t.alias[name] || t.planOwned[name] || t.packageLevel(name, s.Pos()) {
			return
		}
		t.appendSeq++
		old := fmt.Sprintf("__alloy_app%d", t.appendSeq)
		pre = append(pre, &ast.AssignStmt{Lhs: []ast.Expr{t.ident(old)}, Tok: token.DEFINE, Rhs: []ast.Expr{t.ident(name)}})
		post = append(post, &ast.ExprStmt{X: t.trackerCall("Replaced", []ast.Expr{t.ident(old), t.ident(name), t.stringLiteral(t.positionString(s.Pos()))})})
	})
	if pre == nil {
		return s
	}
	b := &ast.BlockStmt{List: append(append(pre, s), post...)}
	if t.replacing == nil {
		t.replacing = map[ast.Stmt]bool{}
	}
	t.replacing[b] = true
	return b
}

// follows reports whether name may hold storage the tracker knows. A variable
// of a statement header is not tracked, but it can pass a reference on.
func (t *transformer) follows(name string) bool {
	return t.observes(name) || t.returned[name] != nil || t.sources[name] != nil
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
		if from == "" || from == id.Name || !t.follows(from) {
			continue
		}
		if !t.observes(from) {
			// Nothing releases what from holds: `x = nil` must not wait for it.
			t.mayReturn(id.Name, from)
			continue
		}
		if t.sources[id.Name] == nil {
			t.sources[id.Name] = map[string]bool{}
		}
		t.sources[id.Name][from] = true
		for name := range t.sources[from] {
			t.sources[id.Name][name] = true
		}
		if held := t.returned[from]; held != nil {
			if t.returned[id.Name] == nil {
				t.returned[id.Name] = map[string]bool{}
			}
			maps.Copy(t.returned[id.Name], held)
		}
	}
}

// noteInitial is noteSources for a `var` declaration or a statement header. The
// variable is known to share that storage only until it is assigned again, so
// it is compared by what it holds and never keeps `x = nil` from releasing.
func (t *transformer) noteInitial(s *ast.AssignStmt) {
	for i, l := range s.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" || len(s.Lhs) != len(s.Rhs) {
			continue
		}
		if from := referenceRoot(s.Rhs[i]); from != "" && from != id.Name && t.follows(from) {
			t.mayReturn(id.Name, from)
		}
	}
	t.noteReturned(s)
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

// inPackage reports whether name denotes at pos a package variable that no
// function allocates at its top level (see scopedGlobals).
func (t *transformer) inPackage(name string, pos token.Pos) bool {
	return t.globalTracked[name] && !t.scopedGlobals[name] && t.packageLevel(name, pos)
}

// observes reports whether uses of name at the current statement are tracked.
func (t *transformer) observes(name string) bool {
	return t.tracked[name] || t.scopedGlobals[name] || t.inPackage(name, t.at)
}

// deferredUses gives, for the body of a function and of each literal in it,
// the names its deferred calls can reach. Only variables declared at the top
// level of such a body live until those calls run.
func deferredUses(body *ast.BlockStmt) map[*ast.BlockStmt]map[string]bool {
	out := map[*ast.BlockStmt]map[string]bool{body: deferredNames(body)}
	ast.Inspect(body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			out[lit.Body] = deferredNames(lit.Body)
		}
		return true
	})
	return out
}

// deferredNames lists the names the deferred calls of one body can reach:
// those its defer statements mention, and through them the variables they were
// copied from and the ones the function literals they hold mention.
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
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // its deferred calls run when it returns
		case *ast.DeferStmt:
			mentions(n.Call)
			return false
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
	// local names the variables declared inside functions.
	local map[string]bool
	info  *types.Info
	// stored names the variables whose reference the package copies into another
	// package variable, a field, an element, a literal or a channel.
	stored map[string]bool
}

// resolveNames looks at all files of the package together, before any local
// gets a unique name.
func resolveNames(fset *token.FileSet, files []*ast.File) nameScopes {
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Error: func(error) {}, Importer: noImports{}}
	pkg, _ := conf.Check("p", fset, files, info)
	n := nameScopes{pkg: pkg, info: info, local: map[string]bool{}, stored: map[string]bool{}}
	for id, obj := range info.Defs {
		if v, ok := obj.(*types.Var); ok && v.Parent() != pkg.Scope() {
			n.local[id.Name] = true
		}
	}
	store := func(e ast.Expr) {
		if name := referenceRoot(e); name != "" {
			n.stored[name] = true
		}
	}
	visit := func(node ast.Node) bool {
		switch s := node.(type) {
		case *ast.AssignStmt:
			for i, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); len(s.Lhs) == len(s.Rhs) && (!ok || n.packageLevel(id.Name, s.Pos())) {
					store(s.Rhs[i])
				}
			}
		case *ast.CompositeLit:
			for _, e := range s.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				store(e)
			}
		case *ast.CallExpr:
			if id, ok := s.Fun.(*ast.Ident); ok && id.Name == "append" && !s.Ellipsis.IsValid() {
				for _, a := range s.Args[1:] {
					store(a)
				}
			}
		case *ast.SendStmt:
			store(s.Value)
		}
		return true
	}
	for _, f := range files {
		ast.Inspect(f, visit)
	}
	return n
}

type noImports struct{}

func (noImports) Import(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil // built in
	}
	return nil, errors.New("not loaded")
}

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

// same reports whether name denotes the same variable at both positions.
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
// pointer. Any function may allocate, read or drop their storage. The type of
// one declared with an imported type is unknown: it is listed if it is assigned
// a make, new, append, &T{…} or nil. (Observing any other could copy a lock.)
func (n nameScopes) packageReferences(files []*ast.File) []string {
	allocated := map[string]bool{}
	visit := func(node ast.Node) bool {
		s, ok := node.(*ast.AssignStmt)
		if !ok || len(s.Lhs) != len(s.Rhs) {
			return true
		}
		for i, l := range s.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok || !n.packageLevel(id.Name, s.Pos()) {
				continue
			}
			switch r := s.Rhs[i].(type) {
			case *ast.Ident:
				if r.Name == "nil" {
					allocated[id.Name] = true
				}
			case *ast.CallExpr:
				if f, ok := r.Fun.(*ast.Ident); ok && (f.Name == "make" && !isChanMake(r) || f.Name == "new" || f.Name == "append") {
					allocated[id.Name] = true
				}
			case *ast.UnaryExpr:
				if _, ok := r.X.(*ast.CompositeLit); ok && r.Op == token.AND {
					allocated[id.Name] = true
				}
			}
		}
		return true
	}
	for _, f := range files {
		ast.Inspect(f, visit)
	}

	var out []string
	for _, name := range n.pkg.Scope().Names() {
		if v, ok := n.pkg.Scope().Lookup(name).(*types.Var); ok {
			switch u := v.Type().Underlying().(type) {
			case *types.Basic:
				if u.Kind() == types.Invalid && allocated[name] {
					out = append(out, name)
				}
			case *types.Slice, *types.Map, *types.Pointer:
				out = append(out, name)
			}
		}
	}
	return out
}

// The questions below are asked with the names the function being transformed
// uses now. In a scoped function (clauses.go) every local has a unique name.

func (t *transformer) packageLevel(name string, pos token.Pos) bool {
	if t.scope != nil {
		return t.scope[name] == nil
	}
	return t.names.packageLevel(name, pos)
}

// same reports whether name denotes the same variable at both positions.
func (t *transformer) same(name string, a, b token.Pos) bool {
	return t.scope != nil || t.names.same(name, a, b)
}

// functionLevel reports whether name may be declared at the top level of the
// function or in its signature. In a scoped function that is exact.
func (t *transformer) functionLevel(name string) bool {
	l := t.scope[name]
	return l == nil || l.top || l.pos < t.funcBody.Lbrace
}

// visible reports whether name can be used at pos.
func (t *transformer) visible(name string, pos token.Pos) bool {
	if l := t.scope[name]; l != nil {
		if l.header {
			// A header's scope is its statement, also for the type checker.
			// It gives a parameter the scope around the function.
			s := t.names.pkg.Scope().Innermost(l.pos)
			return s == nil || s.Contains(pos)
		}
		return l.top || l.list[0].Pos() <= pos && pos < t.end(l.list[len(l.list)-1])
	}
	return t.scope != nil || t.names.lookup(name, pos) != nil
}

// declaredOutside reports whether name, at the end of block, denotes a local
// variable declared outside it.
func (t *transformer) declaredOutside(name string, block *blockScope) bool {
	var at token.Pos
	if t.scope != nil {
		l := t.scope[name]
		if l == nil {
			return false
		}
		at = l.pos
	} else {
		v := t.names.lookup(name, block.to)
		if v == nil || v.Parent() == t.names.pkg.Scope() {
			return false
		}
		at = v.Pos()
	}
	return at < block.from || at >= block.to
}
