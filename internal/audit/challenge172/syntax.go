package challenge172

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
)

// statementText is one assignment or declaration, as syntax: comments, layout
// and line numbers do not count, the function and the number of loops around
// it do.
type statementText struct {
	span
	text       string
	allocates  bool // directly contains make, new or &T{}
	anchor     bool // another statement, only used to match the ones around it
	ambiguous  bool // see changedStatements
	enclosedBy string
	// appended is what a statement x = append(x, ...) appends, with its loops.
	appended string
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
					out = append(out, statementText{text: fmt.Sprintf("%d loops: %s", loops, printed(n)), anchor: true, enclosedBy: where})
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
					from, to := written(fset, m.Pos()), written(fset, m.End())
					s := statementText{
						span:       span{file: file, line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line},
						text:       fmt.Sprintf("%d loops: %s", loops, printed(m)),
						allocates:  allocates(m),
						enclosedBy: where,
					}
					if rest := appended(m); rest != "" {
						s.appended = fmt.Sprintf("%d loops: %s", loops, rest)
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

func printed(n ast.Node) string {
	var b bytes.Buffer
	// A fresh file set drops the positions, and with them the line breaks.
	if err := printer.Fprint(&b, token.NewFileSet(), n); err != nil {
		return err.Error()
	}
	return b.String()
}

// appended gives the appended values of a statement x = append(x, ...) where x
// is a variable.
func appended(n ast.Node) string {
	st, ok := n.(*ast.AssignStmt)
	if !ok || st.Tok != token.ASSIGN || len(st.Lhs) != 1 || len(st.Rhs) != 1 {
		return ""
	}
	x, ok := st.Lhs[0].(*ast.Ident)
	call, isCall := st.Rhs[0].(*ast.CallExpr)
	if !ok || !isCall || len(call.Args) < 2 {
		return ""
	}
	fn, ok := call.Fun.(*ast.Ident)
	first, same := call.Args[0].(*ast.Ident)
	if !ok || fn.Name != "append" || !same || first.Name != x.Name {
		return ""
	}
	return printed(&ast.CallExpr{Fun: fn, Args: call.Args[1:], Ellipsis: call.Ellipsis})
}

// allocates does not look into function literals: their statements are listed
// on their own.
func allocates(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(m ast.Node) bool {
		switch m := m.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if id, ok := m.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") {
				found = true
			}
		case *ast.UnaryExpr:
			if _, ok := m.X.(*ast.CompositeLit); ok && m.Op == token.AND {
				found = true
			}
		}
		return true
	})
	return found
}

// changedStatements gives the statements of before that after no longer has.
// Statements are matched in order, function by function, with the statements
// around them. Where several best matches disagree about a statement, for
// example because it stands beside an equal one, it is given as ambiguous.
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
			kept, dropped := false, false
			for j := range len(b) + 1 {
				dropped = dropped || head[i][j]+tail[i+1][j] == best
				kept = kept || j < len(b) && s.text == b[j].text && head[i][j]+1+tail[i+1][j+1] == best
			}
			if dropped && !s.anchor {
				s.ambiguous = kept
				if s.appended != "" && count(b, s.appended) >= count(a, s.appended) {
					// A grown slice took another name. The temporary that is
					// appended is allocated as before.
					s.allocates = false
				}
				out = append(out, s)
			}
		}
	}
	return out, nil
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
