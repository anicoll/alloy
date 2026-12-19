// Package nativetransform provides source-to-source transformation for
// native execution shadow instrumentation.
//
// The transformer rewrites Go source code to route allocation, access,
// and release operations through the nativeshadow runtime. This provides
// an independent source of evidence for lifetime verification, separate
// from the model-based shadow simulator.
package nativetransform

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strconv"
)

// TransformOptions controls the transformation behavior.
type TransformOptions struct {
	// TrackerPkg is the import path of the nativeshadow runtime.
	TrackerPkg string
	// TrackerVar is the name of the tracker variable to use.
	TrackerVar string
}

// DefaultOptions returns default transformation options.
func DefaultOptions() TransformOptions {
	return TransformOptions{
		TrackerPkg: "github.com/anicoll/alloy/pkg/nativeshadow",
		TrackerVar: "__alloy_shadow",
	}
}

// TransformResult contains the result of a transformation.
type TransformResult struct {
	// Code is the transformed source code.
	Code []byte
	// Imports lists the imports that were added.
	Imports []string
	// Errors lists any transformation errors.
	Errors []error
}

// Transform parses and transforms Go source code into instrumented code.
func Transform(src []byte, opts TransformOptions) *TransformResult {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return &TransformResult{
			Errors: []error{fmt.Errorf("parse: %w", err)},
		}
	}

	// Create a transformer for this file.
	t := &transformer{
		fset: fset,
		file: file,
		opts: opts,
	}

	// Transform the AST.
	t.transform()

	// Add the import for the nativeshadow package.
	t.addImport(opts.TrackerPkg)

	// Render the transformed AST.
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), t.file); err != nil {
		return &TransformResult{
			Errors: []error{fmt.Errorf("render: %w", err)},
		}
	}

	return &TransformResult{
		Code:    buf.Bytes(),
		Imports: t.importList(),
	}
}

// transformer holds the state for a single file transformation.
type transformer struct {
	fset         *token.FileSet
	file         *ast.File
	opts         TransformOptions
	addedImports []string
	errs         []error
}

// transform performs the actual transformation.
func (t *transformer) transform() {
	// Visit all declarations and insert tracking calls.
	for _, decl := range t.file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			t.transformFuncDecl(d)
		}
	}
}

// transformFuncDecl transforms a function declaration.
func (t *transformer) transformFuncDecl(fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}

	// Transform the function body.
	t.transformBlockStmt(fn.Body)
}

// transformBlockStmt transforms a block statement.
func (t *transformer) transformBlockStmt(block *ast.BlockStmt) *ast.BlockStmt {
	if block == nil {
		return nil
	}

	// Transform each statement in the block and collect instrumentation.
	var newStmts []ast.Stmt
	
	// Add tracker declaration at the start of the block.
	// var __alloy_shadow = nativeshadow.NewTracker()
	trackerDecl := t.makeTrackerDecl()
	if trackerDecl != nil {
		newStmts = append(newStmts, trackerDecl)
	}
	for _, stmt := range block.List {
		// Check if this statement contains access operations that need tracking.
		// If so, insert access tracking calls before the statement.
		if t.stmtContainsAccess(stmt) {
			// Insert access tracking before the statement.
			// For now, we'll track all accesses as loads.
			pos := t.positionString(stmt.Pos())
			accessCall := t.makeTrackerCall("LoadValue",
				t.stringLiteral(pos),
				t.stringLiteral("access"))
			accessStmt := &ast.ExprStmt{X: accessCall}
			newStmts = append(newStmts, accessStmt)
		}
		
		// Transform the statement itself.
		transformed := t.transformStmt(stmt)
		
		// Add the transformed statement.
		newStmts = append(newStmts, transformed)

		// If this statement contains an allocation, insert tracking after it.
		if t.stmtContainsAllocation(stmt) {
			// Create tracking call: __alloy_shadow.Allocate("site", "pos", value)
			pos := t.positionString(stmt.Pos())
			site := t.positionString(stmt.Pos()) // Use same position for site as pos for now
			var lhss []ast.Expr
			if assignStmt, ok := stmt.(*ast.AssignStmt); ok {
				for _, lhs := range assignStmt.Lhs {
					lhss = append(lhss, lhs)
				}
			}
			
			if len(lhss) > 0 {
				args := []ast.Expr{
					t.makeStringLiteral(site),
					t.makeStringLiteral(pos),
				}
				args = append(args, lhss...)
				allocCall := t.makeTrackerCall("Allocate", args...)
				allocStmt := &ast.ExprStmt{X: allocCall}
				newStmts = append(newStmts, allocStmt)
			}
		}
	}

	block.List = newStmts
	return block
}

// stmtContainsAllocation reports whether a statement contains an allocation.
func (t *transformer) stmtContainsAllocation(stmt ast.Stmt) bool {
	var allocFound bool
	ast.Inspect(stmt, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if fun, ok := call.Fun.(*ast.Ident); ok {
				if fun.Name == "make" || fun.Name == "new" {
					allocFound = true
					return false
				}
			}
		}
		if _, ok := n.(*ast.CompositeLit); ok {
			allocFound = true
			return false
		}
		return true
	})
	return allocFound
}

// stmtContainsAccess reports whether a statement contains memory access operations.
func (t *transformer) stmtContainsAccess(stmt ast.Stmt) bool {
	// For now, we'll be conservative and track all accesses.
	// A full implementation would analyze which variables are being accessed.
	return true
}

// stringLiteral creates a string literal expression.
func (t *transformer) stringLiteral(s string) ast.Expr {
	return &ast.BasicLit{
		Kind:  token.STRING,
		Value: strconv.Quote(s),
	}
}

// makeTrackerDecl creates a variable declaration for the tracker.
func (t *transformer) makeTrackerDecl() ast.Stmt {
	// var __alloy_shadow = nativeshadow.NewTracker()
	trackerVar := &ast.Ident{
		Name: t.opts.TrackerVar,
	}
	
	trackerPkg := &ast.Ident{
		Name: "nativeshadow",
	}
	
	newTracker := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   trackerPkg,
			Sel: &ast.Ident{
				Name: "NewTracker",
			},
		},
	}
	
	decl := &ast.DeclStmt{
		Decl: &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names: []*ast.Ident{trackerVar},
					Values: []ast.Expr{newTracker},
				},
			},
		},
	}
	
	return decl
}

// transformStmt transforms a statement.
func (t *transformer) transformStmt(stmt ast.Stmt) ast.Stmt {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		return t.transformAssignStmt(s)
	case *ast.ExprStmt:
		return t.transformExprStmt(s)
	case *ast.ReturnStmt:
		return t.transformReturnStmt(s)
	case *ast.IfStmt:
		return t.transformIfStmt(s)
	case *ast.ForStmt:
		return t.transformForStmt(s)
	case *ast.RangeStmt:
		return t.transformRangeStmt(s)
	case *ast.DeferStmt:
		return t.transformDeferStmt(s)
	case *ast.GoStmt:
		return t.transformGoStmt(s)
	case *ast.SendStmt:
		return t.transformSendStmt(s)
	case *ast.IncDecStmt:
		return t.transformIncDecStmt(s)
	case *ast.DeclStmt:
		return t.transformDeclStmt(s)
	case *ast.SwitchStmt:
		return t.transformSwitchStmt(s)
	case *ast.SelectStmt:
		return t.transformSelectStmt(s)
	case *ast.CaseClause:
		return t.transformCaseClause(s)
	case *ast.CommClause:
		return t.transformCommClause(s)
	case *ast.LabeledStmt:
		return t.transformLabeledStmt(s)
	case *ast.BlockStmt:
		return t.transformBlockStmt(s)
	}
	return stmt
}

// transformAssignStmt transforms an assignment statement.
func (t *transformer) transformAssignStmt(stmt *ast.AssignStmt) ast.Stmt {
	// Assignment statements are returned as-is.
	// The transformBlockStmt method will handle inserting allocation tracking
	// after any statement that contains an allocation.
	return stmt
}

// isAllocationExpr checks if an expression is an allocation.
func (t *transformer) isAllocationExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		// Check for make() and new() calls.
		if fun, ok := e.Fun.(*ast.Ident); ok {
			if fun.Name == "make" || fun.Name == "new" {
				return true
			}
		}
	case *ast.CompositeLit:
		// Check for composite literals like []byte{}, T{}, etc.
		return true
	}
	return false
}

// transformExprStmt transforms an expression statement.
func (t *transformer) transformExprStmt(stmt *ast.ExprStmt) ast.Stmt {
	// TODO: Implement expression statement transformation.
	return stmt
}

// transformReturnStmt transforms a return statement.
func (t *transformer) transformReturnStmt(stmt *ast.ReturnStmt) ast.Stmt {
	// TODO: Implement return statement transformation.
	return stmt
}

// transformIfStmt transforms an if statement.
func (t *transformer) transformIfStmt(stmt *ast.IfStmt) ast.Stmt {
	// TODO: Implement if statement transformation.
	return stmt
}

// transformForStmt transforms a for statement.
func (t *transformer) transformForStmt(stmt *ast.ForStmt) ast.Stmt {
	// TODO: Implement for statement transformation.
	return stmt
}

// transformRangeStmt transforms a range statement.
func (t *transformer) transformRangeStmt(stmt *ast.RangeStmt) ast.Stmt {
	// TODO: Implement range statement transformation.
	return stmt
}

// transformDeferStmt transforms a defer statement.
func (t *transformer) transformDeferStmt(stmt *ast.DeferStmt) ast.Stmt {
	// TODO: Implement defer statement transformation.
	return stmt
}

// transformGoStmt transforms a go statement.
func (t *transformer) transformGoStmt(stmt *ast.GoStmt) ast.Stmt {
	// TODO: Implement go statement transformation.
	return stmt
}

// transformSendStmt transforms a send statement.
func (t *transformer) transformSendStmt(stmt *ast.SendStmt) ast.Stmt {
	// TODO: Implement send statement transformation.
	return stmt
}

// transformIncDecStmt transforms an increment/decrement statement.
func (t *transformer) transformIncDecStmt(stmt *ast.IncDecStmt) ast.Stmt {
	// TODO: Implement inc/dec statement transformation.
	return stmt
}

// transformDeclStmt transforms a declaration statement.
func (t *transformer) transformDeclStmt(stmt *ast.DeclStmt) ast.Stmt {
	// TODO: Implement declaration statement transformation.
	return stmt
}

// transformSwitchStmt transforms a switch statement.
func (t *transformer) transformSwitchStmt(stmt *ast.SwitchStmt) ast.Stmt {
	// TODO: Implement switch statement transformation.
	return stmt
}

// transformSelectStmt transforms a select statement.
func (t *transformer) transformSelectStmt(stmt *ast.SelectStmt) ast.Stmt {
	// TODO: Implement select statement transformation.
	return stmt
}

// transformCaseClause transforms a case clause.
func (t *transformer) transformCaseClause(stmt *ast.CaseClause) ast.Stmt {
	// TODO: Implement case clause transformation.
	return stmt
}

// transformCommClause transforms a communication clause.
func (t *transformer) transformCommClause(stmt *ast.CommClause) ast.Stmt {
	// TODO: Implement communication clause transformation.
	return stmt
}

// transformLabeledStmt transforms a labeled statement.
func (t *transformer) transformLabeledStmt(stmt *ast.LabeledStmt) ast.Stmt {
	// TODO: Implement labeled statement transformation.
	return stmt
}

// importList returns the list of imports that were added.
func (t *transformer) importList() []string {
	return t.addedImports
}

// addImport adds an import to the file.
func (t *transformer) addImport(path string) {
	// Add the import to the list.
	t.addedImports = append(t.addedImports, path)
	
	// Add the import declaration to the file.
	// We'll add it after the package declaration.
	importSpec := &ast.ImportSpec{
		Path: &ast.BasicLit{
			Kind:  token.STRING,
			Value: strconv.Quote(path),
		},
	}
	
	importDecl := &ast.GenDecl{
		Tok: token.IMPORT,
		Specs: []ast.Spec{
			importSpec,
		},
	}
	
	// Insert the import at the beginning of the file (after package declaration).
	t.file.Decls = append([]ast.Decl{importDecl}, t.file.Decls...)
}

// formatNode renders a node as code.
func (t *transformer) formatNode(n ast.Node) []byte {
	var buf bytes.Buffer
	if err := format.Node(&buf, t.fset, n); err != nil {
		return []byte(fmt.Sprintf("/* error: %v */", err))
	}
	return buf.Bytes()
}

// formatType renders an expression as a type string.
func (t *transformer) formatType(e ast.Expr) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, t.fset, e); err != nil {
		return "?"
	}
	return buf.String()
}

// positionString returns a "file:line" string for the given position.
func (t *transformer) positionString(pos token.Pos) string {
	position := t.fset.Position(pos)
	if !position.IsValid() {
		return "?"
	}
	return fmt.Sprintf("%s:%d", position.Filename, position.Line)
}

// makeTrackerCall creates a call expression to the tracker method.
func (t *transformer) makeTrackerCall(method string, args ...ast.Expr) ast.Expr {
	// Create the tracker variable access.
	tracker := &ast.SelectorExpr{
		X:   ast.NewIdent(t.opts.TrackerVar),
		Sel: ast.NewIdent(method),
	}

	// Create the call expression.
	call := &ast.CallExpr{
		Fun:  tracker,
		Args: args,
	}

	return call
}

// makeStringLiteral creates a string literal expression.
func (t *transformer) makeStringLiteral(s string) ast.Expr {
	return &ast.BasicLit{
		Kind:  token.STRING,
		Value: strconv.Quote(s),
	}
}