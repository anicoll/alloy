package challenge172

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"slices"
)

// statementText is one assignment or declaration, as syntax: comments, layout
// and line numbers do not count, the function and the number of loops around
// it do.
type statementText struct {
	span
	text       string
	allocates  bool // see the function allocates
	anchor     bool // no assignment or declaration, so no site of a case, but it may allocate all the same
	ambiguous  bool // see changedStatements
	enclosedBy string
	// appended is what a statement x = append(x, ...) appends, with its loops,
	// and stands where values says.
	appended string
	values   span
	renamed  bool // only x took another name, see changedStatements
	// sets are the variables the statement declares or assigns, as this file knows
	// them. reassigned is a statement that stands as it was, while a variable of it
	// is assigned more often than before, see changedStatements.
	sets       []*ast.Object
	reassigned bool
}

func spanOf(fset *token.FileSet, file string, pos, end token.Pos) span {
	from, to := written(fset, pos), written(fset, end)
	return span{file: file, line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line}
}

func parseStatements(file string, src []byte) ([]statementText, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return nil, err
	}
	var out []statementText
	for _, d := range f.Decls {
		where := "package"
		if fn, ok := d.(*ast.FuncDecl); ok {
			where = "func " + fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				where = "func (" + printed(fn.Recv.List[0].Type) + ") " + fn.Name.Name
			}
		}
		var walk func(n ast.Node, loops int)
		walk = func(n ast.Node, loops int) {
			ast.Inspect(n, func(m ast.Node) bool {
				if m == nil || m == n {
					return true
				}
				anchor := func(n ast.Node) {
					pos, end := extent(m)
					out = append(out, statementText{span: spanOf(fset, file, pos, end), text: fmt.Sprintf("%d loops: %s", loops, printed(n)), allocates: allocates(n), anchor: true, enclosedBy: where, sets: sets(n)})
				}
				switch m := m.(type) {
				case *ast.ForStmt:
					anchor(&ast.ForStmt{Init: m.Init, Cond: m.Cond, Post: m.Post, Body: &ast.BlockStmt{}})
					walk(m, loops+1)
					return false
				case *ast.RangeStmt:
					anchor(&ast.RangeStmt{Key: m.Key, Value: m.Value, Tok: m.Tok, X: m.X, Body: &ast.BlockStmt{}})
					walk(m, loops+1)
					return false
				case *ast.IfStmt:
					anchor(&ast.IfStmt{Init: m.Init, Cond: m.Cond, Body: &ast.BlockStmt{}})
				case *ast.ExprStmt, *ast.IncDecStmt, *ast.ReturnStmt, *ast.SendStmt, *ast.BranchStmt, *ast.DeferStmt, *ast.GoStmt:
					anchor(m)
				case *ast.AssignStmt, *ast.DeclStmt:
					s := statementText{
						span:       spanOf(fset, file, m.Pos(), m.End()),
						text:       fmt.Sprintf("%d loops: %s", loops, printed(m)),
						allocates:  allocates(m),
						enclosedBy: where,
						sets:       sets(m),
					}
					if call := appended(m); call != nil {
						s.appended = fmt.Sprintf("%d loops: %s", loops, printed(&ast.CallExpr{Fun: call.Fun, Args: call.Args[1:], Ellipsis: call.Ellipsis}))
						s.values = spanOf(fset, file, call.Args[1].Pos(), call.End())
					}
					out = append(out, s)
				}
				return true
			})
		}
		walk(d, 0)
	}
	return out, nil
}

// extent is where a statement stands: of one with a body, the head alone. The
// zero positions stand for any other node.
func extent(n ast.Node) (pos, end token.Pos) {
	switch n := n.(type) {
	case *ast.ForStmt:
		return n.Pos(), n.Body.Lbrace
	case *ast.RangeStmt:
		return n.Pos(), n.Body.Lbrace
	case *ast.IfStmt:
		return n.Pos(), n.Body.Lbrace
	case *ast.AssignStmt, *ast.DeclStmt, *ast.ExprStmt, *ast.IncDecStmt, *ast.ReturnStmt, *ast.SendStmt, *ast.BranchStmt, *ast.DeferStmt, *ast.GoStmt:
		return n.Pos(), n.End()
	}
	return token.NoPos, token.NoPos
}

// spot is a place in the file as written, with the innermost statement around it.
type spot struct {
	line, col int
	in        span
}

// spots gives, for each position that a tool may report in a file, the places
// that claim it. Only line directives make that several, or another position
// than the place itself. A function literal hides the statement it stands in.
func spots(file string, src []byte, rel func(string) string) (map[string][]spot, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return nil, err
	}
	first := fset.File(f.Pos()).Pos(0)
	in := make([]*span, len(src)+1)
	mark := func(pos, end token.Pos, s *span) {
		for p := pos; p < end; p++ {
			in[p-first] = s
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if fn, ok := n.(*ast.FuncLit); ok {
			mark(fn.Body.Pos(), fn.Body.End(), nil)
		} else if n != nil {
			if pos, end := extent(n); pos != token.NoPos {
				s := spanOf(fset, file, pos, end)
				mark(pos, end, &s)
			}
		}
		return true
	})
	out := map[string][]spot{}
	for i, s := range in {
		if s == nil {
			continue
		}
		at, claimed := written(fset, first+token.Pos(i)), fset.Position(first+token.Pos(i))
		key := fmt.Sprintf("%s:%d:%d", rel(claimed.Filename), claimed.Line, claimed.Column)
		out[key] = append(out[key], spot{at.Line, at.Column, *s})
	}
	return out, nil
}

func printed(n ast.Node) string {
	var b bytes.Buffer
	// A fresh file set drops the positions, and with them the line breaks.
	if err := printer.Fprint(&b, token.NewFileSet(), n); err != nil {
		return err.Error()
	}
	return b.String()
}

// appended gives the call of a statement x = append(x, ...) where x is a
// variable, and nil for any other.
func appended(n ast.Node) *ast.CallExpr {
	st, ok := n.(*ast.AssignStmt)
	if !ok || st.Tok != token.ASSIGN || len(st.Lhs) != 1 || len(st.Rhs) != 1 {
		return nil
	}
	x, ok := st.Lhs[0].(*ast.Ident)
	call, isCall := st.Rhs[0].(*ast.CallExpr)
	if !ok || !isCall || len(call.Args) < 2 {
		return nil
	}
	fn, ok := call.Fun.(*ast.Ident)
	first, same := call.Args[0].(*ast.Ident)
	if !ok || fn.Name != "append" || !same || first.Name != x.Name {
		return nil
	}
	return call
}

// allocates says whether a statement makes storage or begins a slice that will
// be grown: make, new, &T{}, []T{}, a conversion to []T, a slice declared
// without a value, and append unless it grows what it is assigned to. It does
// not look into function literals: their statements are listed on their own.
func allocates(n ast.Node) bool {
	found := false
	grown := map[ast.Expr]bool{} // calls of append that grow what they are assigned to
	ast.Inspect(n, func(m ast.Node) bool {
		switch m := m.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for i, e := range m.Rhs {
				if call, ok := e.(*ast.CallExpr); ok && m.Tok == token.ASSIGN && len(m.Lhs) == len(m.Rhs) && len(call.Args) > 0 && printed(unsliced(call.Args[0])) == printed(m.Lhs[i]) {
					grown[call] = true
				}
			}
		case *ast.ValueSpec:
			found = found || len(m.Values) == 0 && isSlice(m.Type)
		case *ast.CallExpr:
			id, ok := m.Fun.(*ast.Ident)
			found = found || isSlice(m.Fun) || ok && (id.Name == "make" || id.Name == "new" || id.Name == "append" && !grown[m])
		case *ast.CompositeLit:
			found = found || isSlice(m.Type)
		case *ast.UnaryExpr:
			if _, ok := m.X.(*ast.CompositeLit); ok && m.Op == token.AND {
				found = true
			}
		}
		return true
	})
	return found
}

// sets gives the variables that a statement declares or assigns, not what it
// writes through one: b in b = x, not in b[i] = x. A function literal in it is
// not looked into. A variable that this file does not declare is nil.
func sets(n ast.Node) []*ast.Object {
	var names []ast.Expr
	switch n := n.(type) {
	case *ast.AssignStmt:
		names = n.Lhs
	case *ast.RangeStmt:
		names = []ast.Expr{n.Key, n.Value}
	case *ast.DeclStmt:
		if d, ok := n.Decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
			for _, s := range d.Specs {
				for _, id := range s.(*ast.ValueSpec).Names {
					names = append(names, id)
				}
			}
		}
	}
	var out []*ast.Object
	for _, e := range names {
		if id, ok := e.(*ast.Ident); ok {
			out = append(out, id.Obj)
		}
	}
	return out
}

func isSlice(t ast.Expr) bool {
	a, ok := t.(*ast.ArrayType)
	return ok && a.Len == nil
}

// unsliced is x of x[i:j].
func unsliced(e ast.Expr) ast.Expr {
	for {
		s, ok := e.(*ast.SliceExpr)
		if !ok {
			return e
		}
		e = s.X
	}
}

// changedStatements gives the statements of before that after no longer has.
// Statements are matched in order, function by function, with the statements
// around them. Where several best matches disagree about a statement, for
// example because it stands beside an equal one, it is given as ambiguous.
//
// A statement that is still there is given as reassigned if a variable it sets
// is set more often than before: "var b []byte" does nothing where the next line
// is an inserted "b = kept[:0]". Not so where an allocation for the same variable
// changed, because that rewrite may need the assignment.
func changedStatements(file string, before, after []byte) ([]statementText, error) {
	old, err := parseStatements(file, before)
	if err != nil {
		return nil, err
	}
	now, err := parseStatements(file, after)
	if err != nil {
		return nil, fmt.Errorf("the rewritten source: %v", err)
	}
	group := func(all []statementText) map[string][]statementText {
		m := map[string][]statementText{}
		for _, s := range all {
			m[s.enclosedBy] = append(m[s.enclosedBy], s)
		}
		return m
	}
	was, is := group(old), group(now)
	var out []statementText
	type pair struct{ old, now statementText }
	var stands []pair
	for _, fn := range sortedKeys(was) {
		a, b := was[fn], is[fn]
		// head[i][j] and tail[i][j] are the lengths of the longest common
		// subsequences of a[:i], b[:j] and of a[i:], b[j:].
		head, tail := grid(len(a), len(b)), grid(len(a), len(b))
		for i := range a {
			for j := range b {
				if a[i].text == b[j].text {
					head[i+1][j+1] = head[i][j] + 1
				} else {
					head[i+1][j+1] = max(head[i][j+1], head[i+1][j])
				}
			}
		}
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				if a[i].text == b[j].text {
					tail[i][j] = tail[i+1][j+1] + 1
				} else {
					tail[i][j] = max(tail[i+1][j], tail[i][j+1])
				}
			}
		}
		best := tail[0][0]
		for i, s := range a {
			kept, dropped, as := false, false, 0
			for j := range len(b) + 1 {
				dropped = dropped || head[i][j]+tail[i+1][j] == best
				if j < len(b) && s.text == b[j].text && head[i][j]+1+tail[i+1][j+1] == best {
					kept, as = true, j
				}
			}
			if dropped {
				s.ambiguous = kept
				if s.appended != "" && count(b, s.appended) >= count(a, s.appended) {
					// A grown slice took another name. The temporary that is
					// appended is allocated as before.
					s.allocates, s.renamed = false, true
				}
				out = append(out, s)
			} else {
				stands = append(stands, pair{s, b[as]})
			}
		}
	}
	for _, p := range stands {
		for i, v := range p.old.sets {
			if v == nil || p.now.sets[i] == nil {
				continue
			}
			if timesSet(now, p.now.sets[i]) > timesSet(old, v) && !slices.ContainsFunc(out, func(s statementText) bool { return s.allocates && slices.Contains(s.sets, v) }) {
				p.old.reassigned = true
			}
		}
		if p.old.reassigned {
			out = append(out, p.old)
		}
	}
	return out, nil
}

func timesSet(all []statementText, v *ast.Object) (n int) {
	for _, s := range all {
		if slices.Contains(s.sets, v) {
			n++
		}
	}
	return n
}

func count(all []statementText, appended string) (n int) {
	for _, s := range all {
		if s.appended == appended {
			n++
		}
	}
	return n
}

func grid(n, m int) [][]int {
	g := make([][]int, n+1)
	for i := range g {
		g[i] = make([]int, m+1)
	}
	return g
}
