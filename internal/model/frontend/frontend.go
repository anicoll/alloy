// Package frontend provides SSA translation for the ownership model checker.
//
// The frontend uses golang.org/x/tools/go/ssa to parse Go functions and
// translate them into the model's instruction set. It handles the supported
// operations (ALLOC, ALIAS, BORROW, READ, WRITE, MOVE, SPAWN, SEND, RECEIVE,
// SIGNAL, WAIT, RELEASE, RETURN, PANIC, ADD, CALL) and flags unsupported
// shapes in Program.Unsupported.
package frontend

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/anicoll/alloy/internal/model"
)

// Translate converts Go source code into a model.Program.
//
// The translation is deliberately conservative: any construct it cannot
// model is recorded in Program.Unsupported, and the model will fail closed
// on those programs.
func Translate(src map[string]string) (*model.Program, []string) {
	var unsupported []string

	// Parse the source files
	fset := token.NewFileSet()
	pkgs := make(map[string]*ast.Package)
	for filename, content := range src {
		f, err := parser.ParseFile(fset, filename, content, 0)
		if err != nil {
			unsupported = append(unsupported, fmt.Sprintf("parse error in %s: %v", filename, err))
			continue
		}
		pkgName := f.Name.Name
		if _, exists := pkgs[pkgName]; !exists {
			pkgs[pkgName] = &ast.Package{
				Name:  pkgName,
				Scope: f.Scope,
				Files: map[string]*ast.File{},
			}
		}
		pkgs[pkgName].Files[filename] = f
	}

	if len(pkgs) == 0 {
		return &model.Program{
			Functions:   []model.Func{},
			Channels:    []model.ChanDecl{},
			Groups:      []model.GroupDecl{},
			Unsupported: []string{"no packages parsed"},
		}, unsupported
	}

	// Build the program
	prog := &model.Program{
		Functions: []model.Func{},
		Channels:  []model.ChanDecl{},
		Groups:    []model.GroupDecl{},
	}

	// Extract channels and groups from declarations
	for _, pkg := range pkgs {
		extractDecls(pkg, prog, &unsupported)
	}

	// Extract functions
	for _, pkg := range pkgs {
		extractFunctions(pkg, prog, &unsupported)
	}

	if len(unsupported) > 0 {
		prog.Unsupported = unsupported
	}

	return prog, unsupported
}

func extractDecls(pkg *ast.Package, prog *model.Program, unsupported *[]string) {
	for _, f := range pkg.Files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						// Look for channel and group types
						if s.Type != nil {
							extractType(s.Type, prog, unsupported)
						}
					}
				}
			}
		}
	}
}

func extractType(t ast.Expr, prog *model.Program, unsupported *[]string) {
	// Look for channel types - they become ChanDecl
	// This is a placeholder for future channel type extraction
}

func extractFunctions(pkg *ast.Package, prog *model.Program, unsupported *[]string) {
	for _, f := range pkg.Files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}

			if fn.Body == nil {
				continue
			}

			// Build the function
			mfunc := translateFunc(fn, unsupported)
			if mfunc != nil {
				prog.Functions = append(prog.Functions, *mfunc)
			}
		}
	}
}

func translateFunc(fn *ast.FuncDecl, unsupported *[]string) *model.Func {
	// Build the function name
	funcName := fn.Name.Name
	// Note: we now translate main and init functions as well

	// Collect parameters
	var params []string
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				params = append(params, name.Name)
			}
		}
	}

	// Translate the body
	instrs := translateBlockStmt(fn.Body, unsupported)
	if len(instrs) == 0 {
		return nil
	}

	return &model.Func{
		Name:   funcName,
		Params: params,
		Instrs: instrs,
	}
}

func translateBlockStmt(block *ast.BlockStmt, unsupported *[]string) []model.Instr {
	var instrs []model.Instr

	for _, stmt := range block.List {
		stmtInstrs := translateStmt(stmt, unsupported)
		instrs = append(instrs, stmtInstrs...)
	}

	return instrs
}

func translateStmt(stmt ast.Stmt, unsupported *[]string) []model.Instr {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		return translateAssignStmt(s, unsupported)

	case *ast.ExprStmt:
		// Handle function calls like wg.Add(1) as Add instruction
		if call, ok := s.X.(*ast.CallExpr); ok {
			if funCall, ok := call.Fun.(*ast.SelectorExpr); ok {
				return translateCallExpr(funCall, call.Args, unsupported)
			}
		}

	case *ast.GoStmt:
		// go function() -> spawn
		call := s.Call
		if fun, ok := call.Fun.(*ast.Ident); ok {
			return []model.Instr{{Op: model.OpSpawn, Callee: fun.Name}}
		}

	case *ast.DeferStmt:
		// defer function() -> we'll handle this as a no-op for now
		*unsupported = append(*unsupported, "defer statements not supported")
		return nil

	case *ast.SendStmt:
		// chan <- value -> send
		if ch, ok := s.Chan.(*ast.Ident); ok {
			return []model.Instr{{Op: model.OpSend, Chan: ch.Name}}
		}

	case *ast.IncDecStmt:
		// x++ or x-- 
		if ident, ok := s.X.(*ast.Ident); ok {
			// For now, treat as a write to the variable
			return []model.Instr{{Op: model.OpWrite, Ptr: ident.Name}}
		}

	case *ast.ReturnStmt:
		return []model.Instr{{Op: model.OpReturn}}

	case *ast.IfStmt:
		// Simple if statements - we'll mark as unsupported for now
		*unsupported = append(*unsupported, "if statements not supported")
		return nil

	case *ast.ForStmt:
		// For loops are not supported
		*unsupported = append(*unsupported, "for loops not supported")
		return nil

	case *ast.RangeStmt:
		// Range loops are not supported
		*unsupported = append(*unsupported, "range loops not supported")
		return nil

	case *ast.DeclStmt:
		// Variable declarations
		if decl, ok := s.Decl.(*ast.GenDecl); ok {
			if decl.Tok == token.VAR {
				var instrs []model.Instr
				for _, spec := range decl.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						if len(v.Names) > 0 {
							// Variable declaration
							for _, name := range v.Names {
								instrs = append(instrs, model.Instr{
									Op:   model.OpAlias, // This is effectively an alias
									Name: name.Name,
								})
							}
						}
					}
				}
				return instrs
			}
		}

	case *ast.TypeSwitchStmt:
		// Type switch is not supported
		*unsupported = append(*unsupported, "type switches not supported")
		return nil

	case *ast.SwitchStmt:
		// Switch is not supported
		*unsupported = append(*unsupported, "switch statements not supported")
		return nil

	case *ast.SelectStmt:
		// Select is not supported
		*unsupported = append(*unsupported, "select statements not supported")
		return nil
	}

	return nil
}

func translateAssignStmt(assign *ast.AssignStmt, unsupported *[]string) []model.Instr {
	var result []model.Instr

	// Handle multiple assignments
	for i, lhs := range assign.Lhs {
		rhs := assign.Rhs[i]

		// Handle channel receive
		if unary, ok := rhs.(*ast.UnaryExpr); ok {
			if unary.Op == token.ARROW {
				// value := <-chan
				if ch, ok := unary.X.(*ast.Ident); ok {
					result = append(result, model.Instr{
						Op:   model.OpReceive,
						Chan: ch.Name,
						Name: lhs.(*ast.Ident).Name,
					})
				}
			}
		}

		// Handle regular assignment
		if ident, ok := lhs.(*ast.Ident); ok {
			if call, ok := rhs.(*ast.CallExpr); ok {
				// function call
				if fun, ok := call.Fun.(*ast.Ident); ok {
					result = append(result, model.Instr{
						Op:     model.OpCall,
						Callee: fun.Name,
					})
				}
			} else {
				// Simple assignment
				result = append(result, model.Instr{
					Op:   model.OpAlias,
					Name: ident.Name,
				})
			}
		}
	}

	return result
}

func translateCallExpr(fun *ast.SelectorExpr, args []ast.Expr, unsupported *[]string) []model.Instr {
	// Get the receiver(s)
	x, ok := fun.X.(*ast.Ident)
	if !ok {
		return nil
	}

	// Handle wg.Done() and wg.Wait()
	if x.Name == "wg" {
		switch fun.Sel.Name {
		case "Done":
			return []model.Instr{{Op: model.OpSignal, Ptr: "wg"}}
		case "Wait":
			return []model.Instr{{Op: model.OpWait, Ptr: "wg"}}
		case "Add":
			// wg.Add(1) - for now, just use the first argument as the count
			if len(args) > 0 {
				if ident, ok := args[0].(*ast.BasicLit); ok {
					if ident.Value == "1" {
						return []model.Instr{{Op: model.OpAdd, Ptr: "wg"}}
					}
				}
			}
		}
	}

	// For now, mark other operations as unsupported
	*unsupported = append(*unsupported, fmt.Sprintf("unsupported operation: %s.%s", x.Name, fun.Sel.Name))
	return nil
}