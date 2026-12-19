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
		TrackerPkg: "github.com/anicoll/alloy/internal/nativeshadow",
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
	t.transformStmt(fn.Body)
}

// transformStmt transforms a statement.
func (t *transformer) transformStmt(stmt ast.Stmt) {
	// TODO: Implement statement transformation.
	// This will:
	// 1. Find allocation sites (make, new, composite literals)
	// 2. Insert tracker.Allocate calls at allocation sites
	// 3. Insert tracker.LoadValue/StoreValue calls at access sites
	// 4. Insert tracker.ReleaseValue calls at scope exit
}

// transformBlockStmt transforms a block statement.
func (t *transformer) transformBlockStmt(stmt *ast.BlockStmt) {
	// TODO: Implement block transformation.
}

// transformAssignStmt transforms an assignment statement.
func (t *transformer) transformAssignStmt(stmt *ast.AssignStmt) {
	// TODO: Implement assignment transformation.
}

// transformExpr transforms an expression.
func (t *transformer) transformExpr(expr ast.Expr) {
	// TODO: Implement expression transformation.
}

// importList returns the list of imports that were added.
func (t *transformer) importList() []string {
	return t.addedImports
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

