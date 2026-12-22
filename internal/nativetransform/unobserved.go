package nativetransform

import (
	"go/ast"
	"go/parser"
	"go/token"
)

// The statement walker does not reach every statement. Rather than change
// what is instrumented, the code it skips is reported as a coverage gap, so a
// run over it is never read as clean (#121). This pass parses the source
// again and only produces text: it cannot affect the instrumented output.

// unobservedGaps lists the places in src that the walker leaves unobserved.
func unobservedGaps(src []byte, filename string) []string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil // Transform reports the parse error
	}
	f := &gapFinder{t: transformer{fset: fset}, seen: map[string]bool{}}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body != nil {
				f.list(d.Body.List)
			}
		case *ast.GenDecl:
			// Package-level initializers are not walked at all.
			ast.Inspect(d, func(n ast.Node) bool {
				if lit, ok := n.(*ast.FuncLit); ok {
					if usesNames(lit.Body) {
						f.gap(lit, "function literal in a package-level initializer")
					}
					return false
				}
				return true
			})
		}
	}
	return f.t.unsupported
}

type gapFinder struct {
	t    transformer // for positions and noteUnsupported
	seen map[string]bool
	// twice is set while visiting statements of a nested block or clause:
	// the walker instruments their function literals once from the
	// enclosing statement and again from their own block.
	twice bool
}

func (f *gapFinder) list(list []ast.Stmt) {
	for _, s := range list {
		f.stmt(s)
	}
}

// nested visits a block that the walker reaches through another statement.
func (f *gapFinder) nested(s ast.Stmt) {
	outer := f.twice
	f.twice = true
	if b, ok := s.(*ast.BlockStmt); ok {
		f.list(b.List)
	} else {
		f.stmt(s) // an else-if, or nil
	}
	f.twice = outer
}

// lit visits a function literal the walker instruments.
func (f *gapFinder) lit(lit *ast.FuncLit) {
	if f.twice && synchronises(lit.Body) {
		f.report(lit, "function literal instrumented twice: its synchronization is stamped twice")
	}
	f.list(lit.Body.List)
}

func (f *gapFinder) gap(n ast.Node, what string) {
	f.report(n, what+": not observed")
}

func (f *gapFinder) report(n ast.Node, message string) {
	key := f.t.positionString(n.Pos()) + message
	if !f.seen[key] {
		f.seen[key] = true
		f.t.noteUnsupported(n, message)
	}
}

func (f *gapFinder) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case nil:
	case *ast.BlockStmt:
		f.nested(s)
	case *ast.IfStmt:
		f.header(s.Init, "if init statement")
		f.header(s.Cond, "if condition")
		f.nested(s.Body)
		f.nested(s.Else)
	case *ast.ForStmt:
		f.header(s.Init, "for init statement")
		f.header(s.Cond, "for condition")
		f.header(s.Post, "for post statement")
		f.nested(s.Body)
	case *ast.RangeStmt:
		// A plain or resliced variable is observed by the walker, but
		// not the slice bounds or what `=` assigns to.
		if s.Tok == token.ASSIGN {
			for _, e := range []ast.Expr{s.Key, s.Value} {
				if _, ok := e.(*ast.Ident); e != nil && !ok {
					f.gap(e, "range assignment target")
				}
			}
		}
		x := s.X
		for {
			if e, ok := x.(*ast.SliceExpr); ok {
				for _, bound := range []ast.Expr{e.Low, e.High, e.Max} {
					if bound != nil {
						f.header(bound, "range slice bound")
					}
				}
				x = e.X
			} else if e, ok := x.(*ast.ParenExpr); ok {
				x = e.X
			} else {
				break
			}
		}
		if _, ok := x.(*ast.Ident); !ok {
			f.header(x, "range operand")
		}
		f.nested(s.Body)
	case *ast.SwitchStmt:
		f.header(s.Init, "switch init statement")
		f.header(s.Tag, "switch tag")
		f.clauses(s.Body, "switch clause")
	case *ast.TypeSwitchStmt:
		f.header(s.Init, "type switch init statement")
		f.header(s.Assign, "type switch guard")
		f.clauses(s.Body, "type switch clause")
	case *ast.SelectStmt:
		f.clauses(s.Body, "select clause")
	case *ast.LabeledStmt:
		if usesNames(s.Stmt) {
			f.gap(s, "labeled statement")
		}
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, v := range vs.Values {
						// Allocations are registered by the walker.
						if !f.t.isAllocationExpr(v) {
							f.header(v, "variable declaration value")
						}
					}
				}
			}
		}
		f.funcLits(s)
	default:
		f.funcLits(s)
	}
}

// funcLits walks the bodies of the outermost function literals in n.
func (f *gapFinder) funcLits(n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			f.lit(lit)
			return false
		}
		return true
	})
}

// clauses reports the case expressions and bodies of a switch or select: the
// walker visits neither.
func (f *gapFinder) clauses(body *ast.BlockStmt, kind string) {
	for _, clause := range body.List {
		var list []ast.Stmt
		switch c := clause.(type) {
		case *ast.CaseClause:
			list = c.Body
			outer := f.twice
			f.twice = true
			for _, e := range c.List {
				f.header(e, "case expression")
			}
			f.twice = outer
		case *ast.CommClause:
			list = c.Body
		}
		for _, s := range list {
			if usesNames(s) {
				f.gap(clause, kind)
				break
			}
		}
	}
}

// synchronises reports whether body contains an operation the instrumentation
// stamps: a send, receive, close, goroutine, lock or WaitGroup operation, or a
// range that may be over a channel.
func synchronises(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SendStmt, *ast.GoStmt:
			found = true
		case *ast.UnaryExpr:
			found = found || n.Op == token.ARROW
		case *ast.RangeStmt:
			// A channel range has no value variable.
			_, literal := n.X.(*ast.BasicLit)
			found = found || n.Value == nil && !literal
		case *ast.CallExpr:
			switch fun := n.Fun.(type) {
			case *ast.Ident:
				found = found || fun.Name == "close"
			case *ast.SelectorExpr:
				switch fun.Sel.Name {
				case "Done", "Wait", "Lock", "Unlock", "RLock", "RUnlock":
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// header reports an init or post statement, condition or operand that could
// touch memory. The walker places no tracker call there; arithmetic and
// comparisons on plain variables do not matter.
func (f *gapFinder) header(n ast.Node, what string) {
	if n == nil {
		return
	}
	touches := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			f.lit(n) // the walker does instrument these
			return false
		case *ast.IndexExpr, *ast.SliceExpr, *ast.StarExpr, *ast.SelectorExpr, *ast.CompositeLit, *ast.SendStmt:
			touches = true
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); !ok || id.Name != "len" && id.Name != "cap" {
				touches = true
			}
		}
		return true
	})
	if touches {
		f.gap(n, what)
	}
}

// usesNames reports whether s calls, sends, or mentions any variable.
// Literal-only and empty statements cannot touch memory that matters.
func usesNames(s ast.Stmt) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BranchStmt:
			return false // its identifier is a label
		case *ast.CallExpr, *ast.SendStmt:
			found = true
		case *ast.Ident:
			if n.Name != "_" && n.Name != "nil" && n.Name != "true" && n.Name != "false" {
				found = true
			}
		}
		return !found
	})
	return found
}
