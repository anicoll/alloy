package nativetransform

import (
	"go/ast"
	"go/parser"
	"go/token"
)

// The statement walker does not reach everything: statement headers, function
// literals in package-level initializers, and the clauses of a function whose
// names cannot be made unique (clauses.go). That code is reported as a
// coverage gap, so a run over it is never read as clean (#121). This pass
// parses the source again and only produces text: it cannot affect the
// instrumented output.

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
				f.reason = ""
				if hasClauses(d.Body) {
					// The same decision scopeFunctions makes.
					_, _, f.reason = localNames(file, d)
				}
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
	// reason is why the clauses and labeled statements of the current
	// function are not instrumented; empty when they are.
	reason string
}

func (f *gapFinder) list(list []ast.Stmt) {
	for _, s := range list {
		f.stmt(s)
	}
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
		f.list(s.List)
	case *ast.IfStmt:
		f.header(s.Init, "if init statement")
		f.header(s.Cond, "if condition")
		f.list(s.Body.List)
		f.stmt(s.Else)
	case *ast.ForStmt:
		f.header(s.Init, "for init statement")
		f.header(s.Cond, "for condition")
		f.header(s.Post, "for post statement")
		f.list(s.Body.List)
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
		f.list(s.Body.List)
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
		if f.reason == "" {
			f.stmt(s.Stmt)
		} else if usesNames(s.Stmt) {
			f.skipped(s, "labeled statement")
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
			f.list(lit.Body.List)
			return false
		}
		return true
	})
}

// clauses visits a switch or select. Case expressions and what a select case
// sends or assigns to are headers; bodies are observed unless the function
// could not be scoped.
func (f *gapFinder) clauses(body *ast.BlockStmt, kind string) {
	for _, clause := range body.List {
		var list []ast.Stmt
		switch c := clause.(type) {
		case *ast.CaseClause:
			list = c.Body
			for _, e := range c.List {
				f.header(e, "case expression")
			}
		case *ast.CommClause:
			list = c.Body
			switch comm := c.Comm.(type) {
			case *ast.SendStmt:
				f.header(comm.Value, "select send value")
			case *ast.AssignStmt:
				for _, l := range comm.Lhs {
					f.header(l, "select receive target")
				}
			}
		}
		if f.reason == "" {
			f.list(list)
			continue
		}
		for _, s := range list {
			if usesNames(s) {
				f.skipped(clause, kind)
				break
			}
		}
	}
}

func (f *gapFinder) skipped(n ast.Node, what string) {
	f.report(n, what+": not observed ("+f.reason+")")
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
			f.list(n.Body.List) // the walker does instrument these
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
