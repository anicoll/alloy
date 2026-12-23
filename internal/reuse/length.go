package reuse

import (
	"go/ast"
	"go/token"
	"go/types"
)

// lengthDecl declares name with the value that length has as an argument of
// make, and with the type it has there. `name := length` does not always do
// that. make gives an untyped constant the type int, and the constant on the
// left of a shift takes the type of its surroundings: 'a'<<k is an int inside
// make and a rune, which overflows sooner, outside it.
func lengthDecl(info *types.Info, name string, length ast.Expr, text func(ast.Node) string) string {
	t := info.TypeOf(length)
	b, ok := t.(*types.Basic)
	// An operand of another type gives that type to every untyped one.
	if !ok || b.Kind() != types.Int && b.Info()&types.IsUntyped == 0 || typedAlone(info, length) {
		return name + " := " + text(length)
	}
	return "var " + name + " int = " + text(length)
}

// lengthIntDecl is lengthDecl for a length of type int or of a type defined as
// int, which it converts: the bookkeeping of the typed rewrite is in int.
func lengthIntDecl(info *types.Info, name string, length ast.Expr, text func(ast.Node) string) string {
	if _, named := types.Unalias(info.TypeOf(length)).(*types.Named); named {
		return name + " := int(" + text(length) + ")"
	}
	return lengthDecl(info, name, length, text)
}

// typedAlone reports whether e, of type int, is known to have that type
// wherever it is written. Only then may its declaration leave the type out.
func typedAlone(info *types.Info, e ast.Expr) bool {
	object := func(id *ast.Ident) bool {
		switch o := info.Uses[id].(type) {
		case *types.Var:
			return true
		case *types.Const:
			b, ok := o.Type().(*types.Basic)
			return !ok || b.Kind() == types.UntypedInt || b.Info()&types.IsUntyped == 0
		}
		return false
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return typedAlone(info, e.X)
	case *ast.BasicLit:
		return e.Kind == token.INT
	case *ast.Ident:
		return object(e)
	case *ast.SelectorExpr:
		return object(e.Sel)
	case *ast.IndexExpr, *ast.StarExpr, *ast.TypeAssertExpr:
		return true
	case *ast.CallExpr:
		id, ok := ast.Unparen(e.Fun).(*ast.Ident)
		if !ok {
			return true
		}
		if b, ok := info.Uses[id].(*types.Builtin); ok {
			return b.Name() == "len" || b.Name() == "cap" || b.Name() == "copy" // min(1.5, 2) is untyped
		}
		return true
	case *ast.BinaryExpr:
		if e.Op == token.SHL || e.Op == token.SHR {
			return typedAlone(info, e.X)
		}
		return typedAlone(info, e.X) && typedAlone(info, e.Y)
	}
	return false
}
