package nativetransform

import (
	"cmp"
	"fmt"
	"go/ast"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"

	"github.com/anicoll/alloy/pkg/nativeshadow"
)

// The seeded plan "after-call-N" (issue #172) releases a planned variable right
// after the Nth of several calls that pass it to one callee, also when a later
// one stands in the same statement. The program and what is observed of it stay
// the same. A check that takes the calls of one callee for one gives the plans
// for the first and for the last call the same answer.

// ReleaseAfterCall returns N of the mutation after-call-N, or 0.
func ReleaseAfterCall(mutate string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(mutate, "after-call-"))
	if err != nil || n < 1 || mutate != fmt.Sprintf("after-call-%d", n) {
		return 0
	}
	return n
}

// seeded hands a fault of the plan to the tracker that newTracker makes.
func (t *transformer) seeded(newTracker ast.Expr) ast.Expr {
	if !slices.Contains(nativeshadow.PlanFaults, t.opts.PlanMutate) {
		return newTracker
	}
	return &ast.CallExpr{Fun: &ast.SelectorExpr{X: newTracker, Sel: ast.NewIdent("SeedPlan")}, Args: []ast.Expr{t.stringLiteral(t.opts.PlanMutate)}}
}

// callRelease is a release to place after a call.
type callRelease struct {
	t       *transformer
	fn      *ast.FuncDecl
	call    *ast.CallExpr
	results int
	v, pos  string
	plan    PlannedRelease
	last    bool // no later call of the callee is in the same statement
}

// releasesAfterCalls chooses the call for each plan that has one and takes the
// plan's own release away. It runs before the tree is rewritten.
func releasesAfterCalls(files []*transformer) []callRelease {
	n := ReleaseAfterCall(files[0].opts.PlanMutate)
	if n == 0 {
		return nil
	}
	results := map[string]int{} // of the functions and of the methods whose name is unique
	seen := map[string]int{}
	for d := range files[0].packageDecls() {
		if fn, ok := d.(*ast.FuncDecl); ok {
			seen[fn.Name.Name]++
			results[fn.Name.Name] = fn.Type.Results.NumFields()
		}
	}
	var out []callRelease
	done := map[PlannedRelease]bool{}
	for _, t := range files {
		for _, p := range t.opts.Plan {
			if p.File != t.opts.Filename || p.AllocFunc != p.ReleaseFunc || done[p] {
				continue
			}
			for _, d := range t.file.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				v, found := t.crossAllocVar(fn, p)
				if found != 1 {
					continue
				}
				name, calls := t.repeatedCalls(fn, v, p.AllocLine, func(name string) bool { return seen[name] == 1 && results[name] < 2 })
				if len(calls) < n {
					continue
				}
				pos := fmt.Sprintf("%s (right after call %d of %d to %s)", t.positionString(calls[n-1].Pos()), n, len(calls), name)
				out = append(out, callRelease{t, fn, calls[n-1], results[name], v, pos, p, n == len(calls) || t.statementOf(fn, calls[n]) != t.statementOf(fn, calls[n-1])})
				done[p], t.planDone[p] = true, true
			}
		}
	}
	if len(out) == 0 {
		t := files[0]
		t.unsupported = append(t.unsupported, fmt.Sprintf("the seeded plan %s changed no release: no planned variable goes to one function of the package in %d or more calls", t.opts.PlanMutate, max(n, 2)))
	}
	return out
}

// statementOf returns the innermost statement around the call.
func (t *transformer) statementOf(fn *ast.FuncDecl, call *ast.CallExpr) ast.Stmt {
	var at ast.Stmt
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if n == nil || n.Pos() > call.Pos() || n.End() < call.End() {
			return false
		}
		if s, ok := n.(ast.Stmt); ok {
			at = s
		}
		return true
	})
	return at
}

// repeatedCalls returns the calls, in the order in which they end, that pass v
// itself to the first callee which gets it at least twice after line.
func (t *transformer) repeatedCalls(fn *ast.FuncDecl, v string, line int, known func(string) bool) (string, []*ast.CallExpr) {
	calls := map[string][]*ast.CallExpr{}
	var order []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit, *ast.GoStmt, *ast.DeferStmt:
			return false // runs at another time
		case *ast.CallExpr:
			name := ""
			switch f := n.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			passed := slices.ContainsFunc(n.Args, func(a ast.Expr) bool { id, ok := a.(*ast.Ident); return ok && id.Name == v })
			if passed && known(name) && t.fset.Position(n.Pos()).Line > line {
				if calls[name] == nil {
					order = append(order, name)
				}
				calls[name] = append(calls[name], n)
			}
		}
		return true
	})
	for _, name := range order {
		if cs := calls[name]; len(cs) > 1 {
			slices.SortStableFunc(cs, func(a, b *ast.CallExpr) int { return cmp.Compare(a.Rparen, b.Rparen) })
			return name, cs
		}
	}
	return "", nil
}

// place puts the release into the rewritten tree: behind the statement when no
// later call of the callee stands in it, and inside the expression otherwise.
// The uses that a statement makes of its operands are observed behind it, so a
// release inside the last one would seem to come before its own call.
func (r callRelease) place() {
	t, placed := r.t, false
	release := &ast.ExprStmt{X: t.trackerCall("ReleaseValue", []ast.Expr{t.ident(r.v), t.stringLiteral(r.pos)})}
	if r.last {
		placed = r.placeBehind(release)
	}
	fn := func(body ...ast.Stmt) *ast.FuncLit {
		return &ast.FuncLit{Type: &ast.FuncType{Params: &ast.FieldList{}}, Body: &ast.BlockStmt{List: body}}
	}
	astutil.Apply(r.fn.Body, func(c *astutil.Cursor) bool {
		if c.Node() != ast.Node(r.call) || placed {
			return !placed
		}
		placed = true
		if r.results == 0 {
			c.Replace(&ast.CallExpr{Fun: fn(&ast.ExprStmt{X: r.call}, release)})
		} else {
			t.addImport(t.opts.TrackerPkg)
			c.Replace(&ast.CallExpr{Fun: &ast.SelectorExpr{X: ast.NewIdent("nativeshadow"), Sel: ast.NewIdent("AfterCall")}, Args: []ast.Expr{r.call, fn(release)}})
		}
		return false
	}, nil)
	if placed {
		t.planReport.Mapped++
	} else {
		t.planGap(r.plan, "the call after which the seeded release belongs is not in the instrumented program")
	}
}

// placeBehind inserts release behind the simple statement that makes the call
// and the observations that follow it.
func (r callRelease) placeBehind(release ast.Stmt) bool {
	placed := false
	in := func(list []ast.Stmt) []ast.Stmt {
		for i, s := range list {
			switch s.(type) {
			case *ast.ExprStmt, *ast.AssignStmt, *ast.DeclStmt:
			default:
				if !r.t.replacing[s] {
					continue
				}
			}
			if !calls(s, r.call) {
				continue
			}
			for i++; i < len(list) && r.t.recordsUse(list[i]); i++ {
			}
			placed = true
			return slices.Insert(list, i, release)
		}
		return list
	}
	ast.Inspect(r.fn.Body, func(n ast.Node) bool {
		if placed {
			return false
		}
		switch n := n.(type) {
		case *ast.BlockStmt:
			n.List = in(n.List)
		case *ast.CaseClause:
			n.Body = in(n.Body)
		case *ast.CommClause:
			n.Body = in(n.Body)
		}
		return !placed
	})
	return placed
}

func calls(s ast.Stmt, call *ast.CallExpr) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		found = found || n == ast.Node(call)
		return !found
	})
	return found
}

// recordsUse reports whether s is a load or store that the instrumentation
// records, or a note on who owns the storage, which can stand before them.
func (t *transformer) recordsUse(s ast.Stmt) bool {
	x, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	c, ok := x.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	f, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	tracker, ok := f.X.(*ast.Ident)
	return ok && tracker.Name == t.opts.TrackerVar &&
		(strings.HasPrefix(f.Sel.Name, "LoadValue") || strings.HasPrefix(f.Sel.Name, "StoreValue") || strings.HasPrefix(f.Sel.Name, "ObserveValue") || f.Sel.Name == "Moved")
}
