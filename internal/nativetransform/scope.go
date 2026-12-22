package nativetransform

import (
	"go/ast"
	"go/token"
)

// The transformer keys its state by variable name, so every lexical scope
// must give the names it declares their own state and hand the outer state
// back when it ends. Otherwise a nested `b := ...` ends observation of the
// outer b, or leaves a release behind that refers to a variable out of scope.

type scope struct {
	names []string // declared here, in order
	saved map[string]nameState
}

// nameState is what the by-name maps hold for one name.
type nameState struct {
	tracked, alias, planOwned, returned, global, weak bool
	plans                                             []PlannedRelease
}

func (t *transformer) openScope() {
	t.scopes = append(t.scopes, &scope{saved: map[string]nameState{}})
}

// declare starts fresh state for a name declared in the innermost scope.
//
// A nested declaration that shadows a tracked name may well hold the same
// storage (`b := <-ch`, `for _, b := range list`), which nothing syntactic can
// rule out. Such a name stays "weak": it is observed where it turns out to be
// tracked storage, and owns nothing unless its declaration allocates.
func (t *transformer) declare(id *ast.Ident) {
	if len(t.scopes) == 0 || id == nil || id.Name == "_" {
		return
	}
	sc, name := t.scopes[len(t.scopes)-1], id.Name
	if _, ok := sc.saved[name]; ok {
		return
	}
	sc.saved[name] = nameState{t.tracked[name], t.alias[name], t.planOwned[name], t.returned[name], t.globalTracked[name], t.weak[name], t.planVars[name]}
	sc.names = append(sc.names, name)
	// globalTracked also collects the names of top-level locals: a nested
	// declaration is a different variable from either.
	nested := len(t.scopes) > 1
	outer := sc.saved[name]
	weak := nested && (outer.tracked || outer.global || outer.weak)
	t.setState(name, nameState{returned: id.Obj != nil && t.returnedObj[id.Obj], global: !nested && outer.global,
		tracked: weak, alias: weak, weak: weak})
	// Carried aliases are found ahead of the walk, before their declaration.
	if t.carried[name] {
		t.tracked[name], t.alias[name] = true, true
	}
}

func (t *transformer) setState(name string, s nameState) {
	set := func(m map[string]bool, v bool) {
		if v {
			m[name] = true
		} else {
			delete(m, name)
		}
	}
	set(t.tracked, s.tracked)
	set(t.alias, s.alias)
	set(t.planOwned, s.planOwned)
	set(t.returned, s.returned)
	set(t.globalTracked, s.global)
	set(t.weak, s.weak)
	if len(s.plans) > 0 {
		t.planVars[name] = s.plans
	} else {
		delete(t.planVars, name)
	}
}

// own marks a name whose declaration or assignment allocates: it is no
// longer a mere view of whatever it shadows.
func (t *transformer) own(name string) {
	if t.weak[name] {
		delete(t.weak, name)
		delete(t.alias, name)
	}
}

// closeScope ends the innermost scope: it returns the releases its owned
// names need and restores the outer state. lastLine is the last source line
// of the scope; a release planned beyond it cannot be placed, because the
// variable no longer exists there.
func (t *transformer) closeScope(end token.Pos, lastLine int) []ast.Stmt {
	sc := t.scopes[len(t.scopes)-1]
	t.scopes = t.scopes[:len(t.scopes)-1]
	var rel []ast.Stmt
	for _, name := range sc.names {
		outlives := false
		for _, p := range t.planVars[name] {
			if !t.planDone[p] {
				t.planDone[p] = true
				t.planGap(p, "proposed release point is not a releasable statement in the scope of "+name)
				t.planOwned[name] = false
				outlives = outlives || p.ReleaseLine > lastLine
			}
		}
		if t.tracked[name] && !t.alias[name] && !t.returned[name] && !t.planOwned[name] {
			method, args := "ReleaseValue", []ast.Expr{t.ident(name), t.stringLiteral(t.positionString(end))}
			if outlives {
				// The analyser proposed a later release: releasing at the
				// end of the scope would report a use the program is
				// entitled to make. The plan gap records the loss.
				method, args = "Unplaced", args[:1]
			}
			rel = append(rel, &ast.ExprStmt{X: t.trackerCall(method, args)})
		}
		t.setState(name, sc.saved[name])
	}
	return rel
}

// declaredBy reports whether id is newly declared by s (`:=` may also reuse
// names of the same scope).
func declaredBy(id *ast.Ident, s *ast.AssignStmt) bool {
	return s.Tok == token.DEFINE && id.Obj != nil && id.Obj.Decl == s
}

// declareAssign declares the new names of a `:=`. A right-hand side that
// mentions an outer variable of the same name is an access of that variable,
// observed before the statement, and `b := b[1:]` stays an alias of it.
func (t *transformer) declareAssign(s *ast.AssignStmt) (pre, post []ast.Stmt) {
	declared := map[string]*ast.Ident{}
	for _, l := range s.Lhs {
		if id, ok := l.(*ast.Ident); ok && id.Name != "_" && declaredBy(id, s) {
			declared[id.Name] = id
		}
	}
	seen := map[string]bool{}
	for _, rhs := range s.Rhs {
		ast.Inspect(rhs, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if id, ok := n.(*ast.Ident); ok && declared[id.Name] != nil && !seen[id.Name] &&
				(t.tracked[id.Name] || t.globalTracked[id.Name]) {
				seen[id.Name] = true
				pre = append(pre, &ast.ExprStmt{X: t.trackerCall("LoadValue", []ast.Expr{
					t.ident(id.Name), t.stringLiteral(t.positionString(s.Pos())),
				})})
			}
			return true
		})
	}
	var views []string
	if len(s.Lhs) == len(s.Rhs) {
		for i, l := range s.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok || declared[id.Name] != id {
				continue
			}
			src := s.Rhs[i]
			if se, ok := src.(*ast.SliceExpr); ok {
				src = se.X
			}
			if sid, ok := src.(*ast.Ident); ok && sid.Name == id.Name && seen[id.Name] {
				views = append(views, id.Name)
			}
		}
	}
	for _, id := range declared {
		t.declare(id)
	}
	for _, name := range views {
		t.tracked[name], t.alias[name] = true, true
	}
	return pre, post
}

// declareStmt declares the names introduced by a declaration statement or by
// the header of an if, for, range or switch statement.
func (t *transformer) declareStmt(s ast.Stmt) {
	ident := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			t.declare(id)
		}
	}
	switch s := s.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			for _, l := range s.Lhs {
				ident(l)
			}
		}
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok {
			return
		}
		for _, spec := range gd.Specs {
			switch spec := spec.(type) {
			case *ast.ValueSpec:
				for _, n := range spec.Names {
					t.declare(n)
				}
			case *ast.TypeSpec:
				t.declare(spec.Name)
			}
		}
	case *ast.IfStmt:
		t.declareStmt(s.Init)
	case *ast.ForStmt:
		t.declareStmt(s.Init)
	case *ast.SwitchStmt:
		t.declareStmt(s.Init)
	case *ast.TypeSwitchStmt:
		t.declareStmt(s.Init)
	case *ast.RangeStmt:
		if s.Tok == token.DEFINE {
			ident(s.Key)
			ident(s.Value)
		}
	}
}

// declaresTemp reports whether the instrumentation added a variable to stmts.
func declaresTemp(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if as, ok := s.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
			if id, ok := as.Lhs[0].(*ast.Ident); ok && isTemp(id.Name) {
				return true
			}
		}
	}
	return false
}

func isTemp(name string) bool { return len(name) > 8 && name[:8] == "__alloy_" }

// gotoTargets lists the labels some goto jumps to.
func gotoTargets(f *ast.File) map[*ast.Object]bool {
	out := map[*ast.Object]bool{}
	names := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if b, ok := n.(*ast.BranchStmt); ok && b.Tok == token.GOTO && b.Label != nil {
			names[b.Label.Name] = true
		}
		return true
	})
	// Labels are function-scoped and unresolved by the parser; matching by
	// name over the file only ever adds a gap.
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.LabeledStmt); ok && names[l.Label.Name] && l.Label.Obj != nil {
			out[l.Label.Obj] = true
		}
		return true
	})
	return out
}

// returnedObjects lists the variables body returns directly.
func returnedObjects(body *ast.BlockStmt) map[*ast.Object]bool {
	out := map[*ast.Object]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				if id, ok := r.(*ast.Ident); ok && id.Obj != nil {
					out[id.Obj] = true
				}
			}
		}
		return true
	})
	return out
}
