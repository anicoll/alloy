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
	enclosedBy string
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
				switch m := m.(type) {
				case *ast.ForStmt, *ast.RangeStmt:
					walk(m, loops+1)
					return false
				case *ast.AssignStmt, *ast.DeclStmt:
					from, to := fset.Position(m.Pos()), fset.Position(m.End())
					out = append(out, statementText{
						span:       span{file: file, line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line},
						text:       fmt.Sprintf("%d loops: %s", loops, printed(m)),
						allocates:  allocates(m),
						enclosedBy: where,
					})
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
// Statements are matched in order, function by function, so of two equal ones
// only the rewritten one counts as changed.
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
		// common[i][j] is the longest common subsequence of a[i:] and b[j:].
		common := make([][]int, len(a)+1)
		for i := range common {
			common[i] = make([]int, len(b)+1)
		}
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				if a[i].text == b[j].text {
					common[i][j] = common[i+1][j+1] + 1
				} else {
					common[i][j] = max(common[i+1][j], common[i][j+1])
				}
			}
		}
		for i, j := 0, 0; i < len(a); {
			switch {
			case j < len(b) && a[i].text == b[j].text:
				i, j = i+1, j+1
			case j < len(b) && common[i][j+1] >= common[i+1][j]:
				j++
			default:
				out = append(out, a[i])
				i++
			}
		}
	}
	return out, nil
}
