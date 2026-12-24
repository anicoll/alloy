package std_test

import (
	"io/fs"
	"reflect"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/parser"
	"github.com/anicoll/alloy/lang/std"
)

// walk calls visit on every syntax node under v.
func walk(v reflect.Value, visit func(any)) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			if v.Kind() == reflect.Pointer {
				visit(v.Interface())
			}
			walk(v.Elem(), visit)
		}
	case reflect.Slice:
		for i := range v.Len() {
			walk(v.Index(i), visit)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				walk(v.Field(i), visit)
			}
		}
	}
}

// called is the name of a call to an intrinsic: f(..) or f[T](..).
func called(c *ast.Call) string {
	f := c.Fun
	if x, ok := f.(*ast.Index); ok {
		f = x.X
	}
	if id, ok := f.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// heap reports whether e may point into the storage of a list or string, given
// the variables that already do.
func heap(e ast.Expr, vars map[string]bool) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return vars[e.Name]
	case *ast.Call:
		switch called(e) {
		case "list_ptr", "str_ptr":
			return true
		case "ptr_add", "ptr_cast":
			return len(e.Args) > 0 && heap(e.Args[0], vars)
		}
	}
	return false
}

// TestNoCastOfElements: codegen/alias.go tells LLVM that storing into a list of
// numbers can't change a list that holds pointers or headers. That holds only if
// the element type of a heap block never changes, so std must never ptr_cast a
// pointer that came from list_ptr or str_ptr.
func TestNoCastOfElements(t *testing.T) {
	err := fs.WalkDir(std.FS, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		src, err := fs.ReadFile(std.FS, path)
		if err != nil {
			return err
		}
		var d diag.List
		file := parser.ParseFile(path, src, &d)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			vars := map[string]bool{}
			walk(reflect.ValueOf(fn), func(n any) {
				switch n := n.(type) {
				case *ast.VarStmt:
					for i, v := range n.Values {
						if i < len(n.Names) && heap(v, vars) {
							vars[n.Names[i]] = true
						}
					}
				case *ast.AssignStmt:
					for i, v := range n.Rhs {
						if i < len(n.Lhs) && heap(v, vars) {
							if id, ok := n.Lhs[i].(*ast.Ident); ok {
								vars[id.Name] = true
							}
						}
					}
				case *ast.Call:
					if called(n) == "ptr_cast" && len(n.Args) == 1 && heap(n.Args[0], vars) {
						p := n.Pos
						t.Errorf("std/%s:%d: ptr_cast of list or string storage (see codegen/alias.go)", path, p.Line)
					}
				}
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
