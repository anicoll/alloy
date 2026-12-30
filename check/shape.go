package check

import (
	"reflect"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/types"
)

// Shape patterns (SPEC 4.3): `s struct`, `xs []_`, `m map[_]_`, `o Option[_]`.
// They ask which form the type of a subject has where the instance chose it.
// The binding has that type, so an arm that doesn't fit has no type to be
// checked with and isn't.

// shape returns the test a shape pattern makes, nil if te names a type.
func (f *fn) shape(te ast.TypeExpr) func(*types.Type) bool {
	wild := func(te ast.TypeExpr) bool {
		n, ok := te.(*ast.NamedType)
		return ok && n.Pkg == "" && n.Name == "_" && n.Args == nil
	}
	switch te := te.(type) {
	case *ast.ListType:
		if wild(te.Elem) {
			return func(t *types.Type) bool { return t.Kind == types.List }
		}
	case *ast.MapType:
		if wild(te.Key) && wild(te.Value) {
			return func(t *types.Type) bool { return f.c.isPrelude(t, "Map") }
		}
	case *ast.NamedType:
		if te.Pkg == "" && te.Name == "struct" {
			return f.hasShownFields
		}
		if te.Args == nil {
			return nil
		}
		for _, a := range te.Args {
			if !wild(a) {
				return nil
			}
		}
		if o, ok := f.c.lookupType(&f.tscope, te, true).(*typeObj); ok && len(o.d.TypeParams) == len(te.Args) {
			return func(t *types.Type) bool { return origin(t) == o }
		}
	}
	return nil
}

// hasShownFields reports whether t is a struct that a fields loop here goes
// over as more than nothing: one without fields, or with one it can see. A
// Map or another package's opaque type isn't one.
func (f *fn) hasShownFields(t *types.Type) bool {
	if t.Kind != types.Struct || f.c.isIface(t) {
		return false
	}
	for _, fd := range t.Named.Fields {
		if f.shown(t, fd) {
			return true
		}
	}
	return len(t.Named.Fields) == 0
}

// shown reports whether a fields loop written here has a round for fd of t.
func (f *fn) shown(t *types.Type, fd types.Field) bool {
	o := origin(t)
	return o != nil && o.pkg == f.pkg || exported(fd.Name)
}

// skipped counts what an arm that isn't checked names as used, so that nothing
// is reported as unused for one type and needed for another.
func (f *fn) skipped(nodes ...ast.Expr) {
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return
			}
			if id, ok := v.Interface().(*ast.Ident); ok {
				f.markUsed(id)
				return
			}
			walk(v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		}
	}
	for _, n := range nodes {
		walk(reflect.ValueOf(n))
	}
}

func (f *fn) markUsed(id *ast.Ident) {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if v := s.vars[id.Name]; v != nil {
				v.used = true
				return
			}
		}
	}
	f.importOf(id)
}

// instFrom is where a generic instance was first asked for: the call in code
// that isn't generic, and the fields gone into on the way.
type instFrom struct {
	pos   ast.Pos
	call  string // the function called there
	field string // "User.Home.Zip", "" if no fields loop led here
}
