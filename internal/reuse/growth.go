package reuse

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/appendgen"
)

// ioAssumption is recorded on a growth site that relies on the io contract.
const ioAssumption = "implementations of io.Reader.Read / io.Writer.Write do not retain the slice they are given (source: io.Reader and io.Writer documentation; not checked)"

// growthSites rewrites growth buffers declared in a loop body (issue #75).
//
//	for ... {
//		var buf []byte
//		buf = append(buf, ...)   // any number, any depth, same iteration
//		use(buf)
//	}
//
// becomes
//
//	var alloyGrow []byte
//	for ... {
//		if cap(alloyGrow) > Max { alloyGrow = nil }
//		alloyGrow = alloyGrow[:0]
//		alloyGrow = append(alloyGrow, ...)
//		use(alloyGrow)
//	}
//
// Every reference is renamed to the retained variable, so an early
// continue, break or return needs no write-back, and the variable belongs to
// one call of the enclosing function, never shared between goroutines unless
// the loop is. Nothing may observe what changes: capacity, nil-ness and
// reslicing beyond the length are rejected, as is every use that could keep
// the storage past the iteration. Stale bytes beyond the length stay
// unreachable.
func (a *analyzer) growthSites(pkg *packages.Package, fd *ast.FuncDecl, body *ast.BlockStmt, insertAt int,
	declined string, reentry func() string, fresh func(string) string, constName string, text func(ast.Node) string,
	edits *[]edit, needConst *bool) []Site {
	fset, info := pkg.Fset, pkg.TypesInfo
	var out []Site
	for i, st := range body.List {
		ds, ok := st.(*ast.DeclStmt)
		if !ok {
			continue
		}
		gd, ok := ds.Decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR || len(gd.Specs) != 1 {
			continue
		}
		vs, ok := gd.Specs[0].(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || len(vs.Values) != 0 || vs.Type == nil || vs.Names[0].Name == "_" {
			continue
		}
		if !isByteSlice(info.TypeOf(vs.Type)) {
			continue
		}
		id := vs.Names[0]
		pos := fset.Position(id.Pos())
		site := Site{Position: fmt.Sprintf("%s:%d:%d", pos.Filename, pos.Line, pos.Column), Function: fd.Name.Name, Var: id.Name, Kind: "growth"}
		obj := info.Defs[id]
		if obj == nil {
			continue
		}
		if !isPlainByteSlice(info.TypeOf(vs.Type)) {
			site.Reason = namedByteReason
			out = append(out, site)
			continue
		}
		if declined != "" {
			site.Reason = declined
			out = append(out, site)
			continue
		}
		ga := *a
		ga.memo, ga.trustMemo, ga.strictObserve = map[paramKey]int{}, map[paramKey]bool{}, true
		trustedBefore := ga.trusted
		appends, why := ga.growthUses(pkg, body.List[i+1:], obj)
		if why == "" && len(appends) == 0 {
			why = "the buffer is never grown by append in this loop body"
		}
		if why == "" {
			site.Engine = "plan"
			if a.opts.Appends == nil {
				why = "no append analysis supplied; the append analysis is the only growth eligibility authority"
			} else {
				why = a.growthPlanEligible(fset, appends)
			}
		}
		if why != "" && a.opts.FaultSeed == FaultForceGrowth {
			why, site.Assumption = "", "SEEDED: growth decline ignored"
		}
		if why == "" {
			why = reentry()
		}
		if why != "" {
			site.Reason = why
			out = append(out, site)
			continue
		}

		if ga.trusted != trustedBefore {
			site.Assumption = ioAssumption
		}

		name := fresh("alloyGrow")
		reset := fmt.Sprintf("if cap(%s) > %s {\n%s = nil\n}\n%s = %s[:0]", name, constName, name, name, name)
		if a.opts.FaultSeed == FaultGrowthNoReset {
			reset = fmt.Sprintf("if cap(%s) > %s {\n%s = nil\n}", name, constName, name)
		}
		*edits = append(*edits, edit{fset.Position(ds.Pos()).Offset, fset.Position(ds.End()).Offset, reset})
		for _, s := range body.List[i+1:] {
			ast.Inspect(s, func(n ast.Node) bool {
				if r, ok := n.(*ast.Ident); ok && info.Uses[r] == obj {
					*edits = append(*edits, edit{fset.Position(r.Pos()).Offset, fset.Position(r.End()).Offset, name})
				}
				return true
			})
		}
		*edits = append(*edits, edit{insertAt, insertAt, fmt.Sprintf("var %s []byte\n", name)})
		*needConst = true
		site.Transformed = true
		out = append(out, site)
	}
	return out
}

// growthUses validates every use of obj after its declaration and returns
// the `obj = append(obj, ...)` statements. The reason is empty when the
// buffer stays local to the iteration and nothing observes what reuse
// changes.
func (a *analyzer) growthUses(pkg *packages.Package, stmts []ast.Stmt, obj types.Object) ([]*ast.AssignStmt, string) {
	info := pkg.TypesInfo
	var appends []*ast.AssignStmt
	skip := map[ast.Node]bool{}
	reason := ""
	for _, s := range stmts {
		ast.Inspect(s, func(n ast.Node) bool {
			if reason != "" {
				return false
			}
			if _, ok := n.(*ast.FuncLit); ok {
				return false // a use inside a closure is rejected below
			}
			as, ok := n.(*ast.AssignStmt)
			if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			if l, ok := as.Lhs[0].(*ast.Ident); !ok || info.Uses[l] != obj {
				return true
			}
			call, ok := as.Rhs[0].(*ast.CallExpr)
			if !ok || !isBuiltin(info, call.Fun, "append") || len(call.Args) < 1 {
				return true
			}
			if first, ok := call.Args[0].(*ast.Ident); !ok || info.Uses[first] != obj {
				return true
			}
			for _, arg := range call.Args[1:] {
				ast.Inspect(arg, func(m ast.Node) bool {
					if r, ok := m.(*ast.Ident); ok && info.Uses[r] == obj {
						reason = "an append argument reads the buffer being grown"
					}
					return reason == ""
				})
			}
			appends = append(appends, as)
			skip[as] = true
			return false
		})
	}
	if reason != "" {
		return nil, reason
	}
	a.skip = skip
	for _, s := range stmts {
		if r := a.checkUses(pkg, s, obj, 0); r != "" {
			return nil, r
		}
	}
	return appends, ""
}

// growthPlanEligible asks the append analysis whether growth reuse is
// permitted at every append of the buffer. It returns the rejection reason.
// The join is by allocid identity (file, line and column): two append
// sites on one line are distinct, and a position with more than one
// append site fails closed instead of picking the first match. The
// anchor is the append call's opening parenthesis, not the assignment:
// appendgen reports f.g.Position(*ssa.Call), and the SSA builder sets a
// Call's pos to ast.CallExpr.Lparen.
//
// A site is eligible only with the shared ownership decision (issue #171),
// which is about replacing every append of the chain, so each append of the
// chain must be one this rewrite replaces.
func (a *analyzer) growthPlanEligible(fset *token.FileSet, appends []*ast.AssignStmt) string {
	replaced := map[allocid.PositionKey]bool{}
	for _, as := range appends {
		if call, ok := as.Rhs[0].(*ast.CallExpr); ok {
			replaced[allocid.FromTokenPosition(fset.Position(call.Lparen), "", "", "", 0).PositionKey()] = true
		}
	}
	for _, as := range appends {
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok {
			return fmt.Sprintf("append analysis has no site at %s", allocid.FromTokenPosition(fset.Position(as.Pos()), "", "", "", 0).Position())
		}
		want := allocid.FromTokenPosition(fset.Position(call.Lparen), "", "", "", 0)
		var matched []*appendgen.Site
		for i := range a.opts.Appends.Sites {
			s := &a.opts.Appends.Sites[i]
			id, ok := allocid.ParsePositionString(s.Position)
			// A site without a column cannot be told apart from
			// another append on the line: it does not match.
			if ok && id.Column != 0 && want.SameStaticSite(id) {
				matched = append(matched, s)
			}
		}
		switch len(matched) {
		case 0:
			return fmt.Sprintf("append analysis has no site at %s", want.Position())
		case 1:
		default:
			return fmt.Sprintf("append analysis has %d sites at %s; ambiguous", len(matched), want.Position())
		}
		s := matched[0]
		eligible := false
		for _, e := range s.Eligible {
			eligible = eligible || e == appendgen.GrowthReuse
		}
		if !eligible {
			code := "no growth strategy is eligible"
			for _, b := range s.Blockers {
				if b.Strategy == appendgen.GrowthReuse {
					code = b.Code
					break
				}
			}
			return fmt.Sprintf("append analysis declines growth reuse at %s: %s", want.Position(), code)
		}
		for _, p := range s.Chain {
			if id, ok := allocid.ParsePositionString(p); !ok || !replaced[id.PositionKey()] {
				return fmt.Sprintf("append_outside_rewrite: the append at %s grows the same buffer and is not rewritten with it", p)
			}
		}
	}
	return ""
}
