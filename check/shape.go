package check

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/types"
)

// Shape patterns (SPEC 4.3): `s struct`, `xs []_`, `m map[_]_`, `o Option[_]`.
// They ask which form the type of a subject has where the instance chose it.
// The binding has that type, so an arm that doesn't fit has no type to be
// checked with and isn't.

// shape returns the test a shape pattern makes, nil if te names a type.
func (f *fn) shape(te ast.TypeExpr) func(*types.Type) bool {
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
			if o == f.c.prelude.objs["Shared"] {
				return nil
			}
			return func(t *types.Type) bool { return origin(t) == o }
		}
	}
	return nil
}

// wild reports whether te is the "_" of a shape pattern.
func wild(te ast.TypeExpr) bool {
	n, ok := te.(*ast.NamedType)
	return ok && n.Pkg == "" && n.Name == "_" && n.Args == nil
}

// badShape says what is wrong with te, a pattern's type that is no shape, if
// it is meant to be one. "" leaves it to be read as a type.
func (f *fn) badShape(te ast.TypeExpr) string {
	if n, ok := te.(*ast.NamedType); ok && len(n.Args) == 1 && wild(n.Args[0]) {
		if o, ok := f.c.lookupType(&f.tscope, n, true).(*typeObj); ok && o == f.c.prelude.objs["Shared"] {
			return "Shared[_] never matches: a match looks through a shared value to what it holds"
		}
	}
	if n, ok := te.(*ast.NamedType); ok && len(n.Args) > 0 && !slices.ContainsFunc(n.Args, func(a ast.TypeExpr) bool { return !wild(a) }) {
		return "" // Name[_, _] of the wrong arity, or of no generic type
	}
	if !hasWild(reflect.ValueOf(te)) {
		return ""
	}
	return "_ only stands for a type in a shape pattern: struct, []_, map[_]_, or a generic type with _ for every argument"
}

func hasWild(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return false
		}
		if te, ok := v.Interface().(ast.TypeExpr); ok && wild(te) {
			return true
		}
		if id, ok := v.Interface().(*ast.Ident); ok {
			return id.Name == "_" // the length in [_]_
		}
		return hasWild(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && hasWild(v.Field(i)) {
				return true
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			if hasWild(v.Index(i)) {
				return true
			}
		}
	}
	return false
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
// is reported as unused for one type and needed for another. As in checked
// code, assigning to a variable doesn't use it, unless a closure does it: one
// in the arm, or the one the arm is in.
func (f *fn) skipped(nodes ...ast.Expr) {
	var walk func(v reflect.Value, closure bool)
	// target walks what is assigned to.
	target := func(e ast.Expr, closure bool) {
		if id, ok := e.(*ast.Ident); !ok || closure || f.fromOutside(id.Name) {
			walk(reflect.ValueOf(e), closure)
		}
	}
	walk = func(v reflect.Value, closure bool) {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return
			}
			switch n := v.Interface().(type) {
			case *ast.Ident:
				f.markUsed(n)
				return
			case *ast.NamedType: // the package is a string, not an Ident
				if im := f.file.imports[n.Pkg]; im != nil {
					im.used = true
				}
			case *ast.TypeExprE:
				// The parser reads &mut x, and &mut p.x, as a type.
				if r, ok := n.Type.(*ast.RefType); ok && r.Mut {
					if t, ok := r.Elem.(*ast.NamedType); ok && t.Args == nil {
						f.markUsed(&ast.Ident{Pos: t.Pos, Name: cmp.Or(t.Pkg, t.Name)})
						return
					}
				}
			case *ast.FuncLit:
				closure = true
			case *ast.IncDecStmt:
				target(n.X, closure)
				return
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					target(l, closure)
				}
				for i, r := range n.Rhs {
					// x = append(x, ..) doesn't use x either.
					if c, ok := r.(*ast.Call); ok && !closure && len(n.Lhs) == len(n.Rhs) && appendsTo(c, n.Lhs[i]) && !f.fromOutside(n.Lhs[i].(*ast.Ident).Name) {
						walk(reflect.ValueOf(c.Fun), closure)
						for _, a := range c.Args[1:] {
							walk(reflect.ValueOf(a), closure)
						}
						continue
					}
					walk(reflect.ValueOf(r), closure)
				}
				return
			}
			walk(v.Elem(), closure)
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i), closure)
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i), closure)
			}
		}
	}
	for _, n := range nodes {
		walk(reflect.ValueOf(n), false)
	}
}

// noteArm records for an editor whether the arm at s is checked.
func (f *fn) noteArm(s Span, checked bool) {
	if c := f.c; c.ix != nil {
		if c.arms == nil {
			c.arms = map[Span]bool{}
		}
		c.arms[s] = c.arms[s] || checked
	}
}

// appendsTo reports whether c is append, or fmt.Append and its kin, onto the
// variable lhs.
func appendsTo(c *ast.Call, lhs ast.Expr) bool {
	id, ok := lhs.(*ast.Ident)
	if !ok || len(c.Args) == 0 {
		return false
	}
	if a, ok := c.Args[0].(*ast.Ident); !ok || a.Name != id.Name {
		return false
	}
	switch fun := c.Fun.(type) {
	case *ast.Ident:
		return fun.Name == "append"
	case *ast.Selector:
		x, ok := fun.X.(*ast.Ident)
		return ok && x.Name == "fmt" && fmtFuncs[fun.Name].dest == intoList
	}
	return false
}

// fromOutside reports whether name is a variable of a function around this one.
func (f *fn) fromOutside(name string) bool {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if s.vars[name] != nil {
				return g != f
			}
		}
	}
	return false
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
