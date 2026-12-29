package check

import (
	"cmp"
	"fmt"
	"go/constant"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// tscope is where a written type is looked up.
type tscope struct {
	pkg   *pkg
	file  *file
	env   map[string]*types.Type // type parameters
	local *localType             // types declared in the function so far
}

var basicKinds = map[string]types.Kind{"bool": types.Bool, "int": types.Int64, "int8": types.Int8, "int16": types.Int16,
	"int32": types.Int32, "int64": types.Int64, "uint": types.Uint64, "uint8": types.Uint8, "uint16": types.Uint16,
	"uint32": types.Uint32, "uint64": types.Uint64, "uintptr": types.Uint64, "byte": types.Uint8, "rune": types.Int32,
	"float32": types.Float32, "float64": types.Float64, "string": types.String, "void": types.Void, "never": types.Never}

var constraintNames = map[string]bool{"any": true, "comparable": true, "ordered": true, "number": true, "__copy": true, "__owned": true}

// sourceNames maps type names of the language to their prelude declarations.
var sourceNames = map[string]string{"shared": "Shared"}

// lookupType finds what a type name means: a *typeObj, a types.Kind, a
// *types.Type (type parameter), "rawptr", or nil. A constraint name gives a string.
func (c *checker) lookupType(s *tscope, nt *ast.NamedType, use bool) any {
	if nt.Pkg != "" {
		im := s.file.imports[nt.Pkg]
		if im == nil {
			return nil
		}
		if use {
			im.used = true
		}
		if o, ok := im.pkg.objs[nt.Name].(*typeObj); ok {
			return c.unalias(o, use)
		}
		return nil
	}
	for l := s.local; l != nil; l = l.up {
		if l.obj.d.Name == nt.Name {
			return c.unalias(l.obj, use)
		}
	}
	if t, ok := s.env[nt.Name]; ok {
		return t
	}
	if s.pkg != nil {
		if o, ok := s.pkg.objs[nt.Name].(*typeObj); ok {
			return c.unalias(o, use)
		}
	}
	name := nt.Name
	if k, ok := basicKinds[name]; ok {
		return k
	}
	if constraintNames[name] {
		return name
	}
	if name == "rawptr" {
		return name
	}
	if n, ok := sourceNames[name]; ok {
		name = n
	}
	if o, ok := c.prelude.objs[name].(*typeObj); ok {
		return o
	}
	return nil
}

func (c *checker) isTypeName(s *tscope, name string) bool {
	return c.lookupType(s, &ast.NamedType{Name: name}, false) != nil
}

func (c *checker) isInterface(s *tscope, nt *ast.NamedType) bool {
	switch o := c.lookupType(s, nt, false).(type) {
	case string:
		return constraintNames[o]
	case *typeObj:
		_, ok := o.d.Type.(*ast.InterfaceType)
		return ok
	}
	return false
}

func (c *checker) resolveAll(s *tscope, tes []ast.TypeExpr) ([]*types.Type, bool) {
	ts, ok := make([]*types.Type, len(tes)), true
	for i, te := range tes {
		ts[i] = c.resolve(s, te)
		ok = ok && ts[i] != c.bad
	}
	return ts, ok
}

// resolve turns a written type into a concrete one, reporting errors.
func (c *checker) resolve(s *tscope, te ast.TypeExpr) *types.Type {
	elem := func(e ast.TypeExpr, what string) *types.Type {
		t := c.resolve(s, e)
		if t.Kind == types.Ref && !s.pkg.std() {
			if _, written := e.(*ast.RefType); written {
				c.errf(e.Position(), "%s can't hold a borrow", what).Help = "hold the value itself: use " + c.ts(t.Elem) + " and store a .clone()"
				return c.bad
			}
		}
		return t
	}
	wrap := func(t *types.Type, mk func(*types.Type) *types.Type) *types.Type {
		if t == c.bad {
			return t
		}
		return mk(t)
	}
	switch te := te.(type) {
	case nil:
		return c.tVoid
	case *ast.NamedType:
		return c.resolveNamed(s, te)
	case *ast.ListType:
		return wrap(elem(te.Elem, "a list"), c.U.List)
	case *ast.ArrayType:
		e := elem(te.Elem, "an array")
		if te.Len == nil {
			c.errf(te.Pos, "[...]T needs a literal to count")
			return c.bad
		}
		n, ok := c.constInt(s, te.Len)
		if !ok || e == c.bad {
			return c.bad
		}
		if n < 0 || n > 1<<40 {
			c.errf(te.Pos, "invalid array length %d", n)
			return c.bad
		}
		return c.U.Array(n, e)
	case *ast.MapType:
		k, v := elem(te.Key, "a map"), elem(te.Value, "a map")
		if k == c.bad || v == c.bad {
			return c.bad
		}
		return c.preludeType(te.Pos, "Map", k, v)
	case *ast.ChanType:
		return wrap(elem(te.Elem, "a channel"), func(t *types.Type) *types.Type {
			if !s.pkg.std() && t.Kind != types.Func && !c.owned(te.Elem, t, "a channel") {
				return c.bad
			}
			return c.preludeType(te.Pos, "Chan", t)
		})
	case *ast.BoxType:
		return wrap(elem(te.Elem, "a box"), c.U.Box)
	case *ast.RefType:
		t := c.resolve(s, te.Elem)
		if t.Kind == types.Ref {
			return t
		}
		if te.Mut {
			return wrap(t, c.U.RefMut)
		}
		return wrap(t, c.U.Ref)
	case *ast.TupleType:
		ts, ok := c.resolveAll(s, te.Elems)
		if !ok {
			return c.bad
		}
		if len(ts) == 1 {
			return ts[0]
		}
		return c.U.Tuple(ts...)
	case *ast.FuncType:
		var ps []*types.Type
		for _, p := range te.Params {
			if p.Variadic {
				c.errf(p.Pos, "a func type can't be variadic; take a []T")
			}
			t := c.resolve(s, p.Type)
			if t == c.bad {
				return t
			}
			ps = append(ps, c.lowerParam(p.Mode, t))
		}
		r := c.resolve(s, te.Result)
		if r == c.bad {
			return r
		}
		return c.U.Func(ps, r)
	case *ast.StructType:
		return c.anonStruct(s, te)
	case *ast.EnumType:
		c.errf(te.Pos, "an enum needs a name: declare it with type")
	case *ast.InterfaceType:
		h := c.errf(te.Pos, "an interface needs a name: declare it with type")
		if len(te.Methods) == 0 {
			h.Help = "there is no empty interface: take any type with a type parameter [T any], or list the kinds in an enum"
		}
	}
	return c.bad
}

func (c *checker) resolveNamed(s *tscope, te *ast.NamedType) *types.Type {
	o := c.lookupType(s, te, true)
	name := te.Name
	if te.Pkg != "" {
		name = te.Pkg + "." + name
	}
	if _, generic := o.(*typeObj); !generic && len(te.Args) > 0 && o != "rawptr" && o != nil {
		c.errf(te.Pos, "%s takes no type arguments", name)
		return c.bad
	}
	switch o := o.(type) {
	case *types.Type:
		return o
	case types.Kind:
		if o == types.Never && !s.pkg.std() {
			break
		}
		return c.U.Basic(o)
	case string:
		if o == "rawptr" {
			if !s.pkg.std() {
				c.errf(te.Pos, "rawptr can only be used by the standard library")
				return c.bad
			}
			if len(te.Args) != 1 {
				c.errf(te.Pos, "rawptr takes one type argument")
				return c.bad
			}
			if t := c.resolve(s, te.Args[0]); t != c.bad {
				return c.U.RawPtr(t)
			}
			return c.bad
		}
		c.errf(te.Pos, "%s can only be a constraint or the type of a parameter", name)
		return c.bad
	case *typeObj:
		c.note(Ref{Pos: te.Pos, Name: te.Name, Def: o.d.Pos, Kind: RefType})
		if te.Pkg != "" && !reachable(s.pkg, te.Name) {
			c.errf(te.Pos, "%s is not exported by package %s", te.Name, te.Pkg)
			return c.bad
		}
		if len(te.Args) != len(o.d.TypeParams) {
			c.errf(te.Pos, "%s needs %s, got %d", name, plural(len(o.d.TypeParams), "type argument"), len(te.Args))
			return c.bad
		}
		args, ok := c.resolveAll(s, te.Args)
		if !ok {
			return c.bad
		}
		if o.pkg.std() && o.pkg.kind != pkgPrelude && !s.pkg.std() {
			for i, a := range args {
				if a.Kind != types.Func && !c.owned(te.Args[i], a, name) {
					return c.bad
				}
			}
		}
		if o.d.Alias && o.busy {
			c.errf(o.d.Pos, "type %s refers to itself", o.d.Name)
			return c.bad
		}
		return c.typeInst(o, args, te.Pos)
	}
	if te.Pkg != "" && s.file.imports[te.Pkg] == nil {
		c.errf(te.Pos, "undefined: %s", te.Pkg).Help = fmt.Sprintf("add import %q", te.Pkg)
	} else {
		h := c.errf(te.Pos, "undefined type: %s", name)
		if te.Pkg == "sync" && te.Name == "WaitGroup" {
			h.Help = "there is no WaitGroup: put the go statements in scope { }, which waits for them"
		}
		if h.Help == "" {
			pkgPath := ""
			if te.Pkg != "" {
				if s.file != nil && s.file.imports[te.Pkg] != nil {
					pkgPath = s.file.imports[te.Pkg].pkg.path
				}
			} else if s.pkg != nil {
				pkgPath = s.pkg.path
			}
			if label := c.otherLabel(pkgPath, te.Name); label != "" {
				h.Help = te.Name + " exists only on " + label + "; this build is for " + c.targetLabel()
			} else if n := c.suggestType(s, te.Pkg, te.Name); n != "" {
				h.Help = "did you mean " + n + "?"
			}
		}
	}
	return c.bad
}

// reachable reports whether from may name n in another package: what is
// exported, and between the packages of std also their __ names.
func reachable(from *pkg, n string) bool {
	return exported(n) || strings.HasPrefix(n, "__") && from != nil && from.std()
}

func exported(n string) bool { return n != "" && n[0] >= 'A' && n[0] <= 'Z' }

func plural(n int, s string) string {
	if n == 1 {
		return "1 " + s
	}
	return fmt.Sprintf("%d %ss", n, s)
}

// lowerParam is the type of a parameter in HIR.
func (c *checker) lowerParam(m ast.Mode, t *types.Type) *types.Type {
	switch {
	case t == c.bad || t.Kind == types.Void:
		return t
	case m == ast.ModeMut:
		if t.Kind == types.Ref {
			return c.U.RefMut(t.Elem)
		}
		return c.U.RefMut(t)
	case m == ast.ModeBorrow && !c.isCopy(t):
		if t.Kind == types.Ref { // &mut T passes through
			return t
		}
		return c.U.Ref(t)
	}
	return t
}

// isCopy is types.IsCopy that also works while a recursive type is being built.
func (c *checker) isCopy(t *types.Type) bool {
	if c.incomplete[t] {
		// t contains the func type whose parameter is being lowered, and func
		// values move, so t does.
		return false
	}
	if v, ok := c.copyMemo[t]; ok {
		return v
	}
	v := true
	switch t.Kind {
	case types.String, types.List, types.Box, types.Func:
		return false
	case types.Ref:
		return !t.Mut
	case types.Array:
		return c.isCopy(t.Elem)
	case types.Tuple:
		for _, e := range t.Elems {
			v = v && c.isCopy(e)
		}
	case types.Struct, types.Enum:
		v = t.Named.DropFn == "" && !t.Exclusive()
		for _, f := range t.Named.Fields {
			v = v && c.isCopy(f.Type)
		}
		for _, x := range t.Named.Variants {
			for _, p := range x.Types {
				v = v && c.isCopy(p)
			}
		}
	}
	if len(c.incomplete) == 0 {
		c.copyMemo[t] = v
	}
	return v
}

func (c *checker) preludeType(pos ast.Pos, name string, args ...*types.Type) *types.Type {
	o, ok := c.prelude.objs[name].(*typeObj)
	if !ok || len(o.d.TypeParams) != len(args) {
		c.errf(pos, "the prelude has no type %s with %d parameters", name, len(args))
		return c.bad
	}
	return c.typeInst(o, args, pos)
}

// isPrelude reports whether t is an instance of the prelude type.
func (c *checker) isPrelude(t *types.Type, name string) bool {
	if t.Named == nil {
		return false
	}
	o, ok := t.Named.Origin.(*typeObj)
	return ok && o.pkg == c.prelude && o.d.Name == name
}

func origin(t *types.Type) *typeObj {
	if t.Named == nil {
		return nil
	}
	o, _ := t.Named.Origin.(*typeObj)
	return o
}

// typeInst instantiates a declared type.
func (c *checker) typeInst(o *typeObj, args []*types.Type, pos ast.Pos) *types.Type {
	s := o.scope(map[string]*types.Type{})
	name := o.pkg.prefix + o.d.Name
	if o.sym != "" {
		name = o.sym
	}
	if o.d.Alias {
		o.busy = true
		t := c.resolve(s, o.d.Type)
		o.busy = false
		return t
	}
	for i, tp := range o.d.TypeParams {
		s.env[tp.Name] = args[i]
	}
	if len(args) > 0 {
		var as []string
		for _, a := range args {
			as = append(as, a.String())
		}
		name += "[" + strings.Join(as, ", ") + "]"
	}
	var kind types.Kind
	switch o.d.Type.(type) {
	case *ast.StructType:
		kind = types.Struct
	case *ast.EnumType:
		kind = types.Enum
	case *ast.InterfaceType:
		kind = types.Struct
	default:
		return c.otherType(o, s, name, args, pos)
	}
	t, fresh := c.U.NamedType(kind, name)
	if !fresh {
		return t
	}
	t.Named.Pkg, t.Named.Origin, t.Named.Args = o.pkg.prefix, o, args
	if c.depth > 60 || len(name) > 2000 {
		c.errf(pos, "type %s refers to itself with ever larger type arguments", o.d.Name)
		return c.bad
	}
	for i, tp := range o.d.TypeParams {
		if why := c.satisfies(args[i], tp.Constraint, s); why != "" {
			c.errf(pos, "%s can't be a type argument of %s: %s", c.ts(args[i]), o.d.Name, why)
		}
	}
	if it, ok := o.d.Type.(*ast.InterfaceType); ok {
		c.ifaceType(t, o, it, s)
		return t
	}
	c.begin(t)
	defer c.end()
	seen := map[string]bool{}
	dup := func(n string, pos ast.Pos) {
		if seen[n] && n != "_" {
			c.errf(pos, "%s is declared twice in %s", n, o.d.Name)
		}
		seen[n] = true
	}
	if m := c.dropMethod(t); m != "" {
		t.Named.DropFn = m
	}
	switch d := o.d.Type.(type) {
	case *ast.StructType:
		for _, f := range d.Fields {
			dup(f.Name, f.Pos)
			ft := c.resolve(s, f.Type)
			c.borrowField(o.pkg, o.d.Name, f.Type, ft)
			t.Named.Fields = append(t.Named.Fields, types.Field{Name: f.Name, Type: ft, Embedded: f.Embedded})
			c.checkEmbedded(f, ft)
		}
	case *ast.EnumType:
		for _, v := range d.Variants {
			dup(v.Name, v.Pos)
			tv := types.Variant{Name: v.Name}
			for _, te := range v.Types {
				vt := c.resolve(s, te)
				c.borrowField(o.pkg, o.d.Name, te, vt)
				if vt.Kind != types.Void {
					tv.Types = append(tv.Types, vt)
				}
			}
			t.Named.Variants = append(t.Named.Variants, tv)
		}
	}
	return t
}

// borrowField refuses a field or variant payload with a &mut in it, also inside
// an Option, tuple, list or the like (SPEC 5.6). In a generic type the borrow
// can come from a type argument.
func (c *checker) borrowField(p *pkg, what string, te ast.TypeExpr, t *types.Type) bool {
	if p.kind != pkgUser || !holdsMut(t) {
		return false
	}
	c.errf(te.Position(), "%s can't contain a &mut borrow", what).Help = "hold the value itself, and take what is to be changed as a mut parameter"
	return true
}

// owned reports whether a value of type t can be kept by what, which can't hold
// a borrow. While types are being made it isn't known yet, and says yes: the
// error then follows.
func (c *checker) owned(te ast.TypeExpr, t *types.Type, what string) bool {
	if c.depth > 0 {
		c.settled = append(c.settled, func() { c.owned(te, t, what) })
		return true
	}
	if t.HoldsBorrow() {
		c.errf(te.Position(), "%s can't hold a borrow", what).Help = "hold the value itself and store a .clone()"
		return false
	}
	return true
}

// findViews marks the types among ts that can hold a borrow, going round until
// no more are found, as they can contain each other.
func findViews(ts []*types.Type) {
	for again := true; again; {
		again = false
		for _, t := range ts {
			n := t.Named
			if o := origin(t); n.View || n.Iface || o != nil && o.pkg.std() {
				continue
			}
			n.View = slices.ContainsFunc(n.Fields, func(f types.Field) bool { return holdsRef(f.Type) }) ||
				slices.ContainsFunc(n.Variants, func(v types.Variant) bool { return slices.ContainsFunc(v.Types, holdsRef) })
			again = again || n.View
		}
	}
}

// holdsMut reports a &mut anywhere in t.
func holdsMut(t *types.Type) bool {
	switch t.Kind {
	case types.Ref:
		return t.Mut || holdsMut(t.Elem)
	case types.Array, types.List, types.Box:
		return holdsMut(t.Elem)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, holdsMut)
	case types.Struct, types.Enum:
		return slices.ContainsFunc(t.Named.Args, holdsMut)
	}
	return false
}

func (c *checker) begin(t *types.Type) {
	c.incomplete[t] = true
	c.fresh = append(c.fresh, t)
	c.depth++
}

// end closes what c.depth++ opened. After the outermost, every type made since
// is complete.
func (c *checker) end() {
	if c.depth--; c.depth > 0 {
		return
	}
	fresh := c.fresh
	c.fresh = nil
	clear(c.incomplete)
	findViews(fresh)
	settled := c.settled
	c.settled = nil
	for _, f := range settled {
		f()
	}
	for _, t := range fresh {
		c.breakCycle(t, fresh)
	}
}

// breakCycle reports types that contain themselves without a box in between.
func (c *checker) breakCycle(root *types.Type, _ []*types.Type) {
	onPath := map[*types.Type]bool{}
	done := map[*types.Type]bool{}
	var walk func(t *types.Type) bool // true: contains root
	walk = func(t *types.Type) bool {
		if t == root && onPath[t] {
			return true
		}
		if onPath[t] || done[t] {
			return false
		}
		onPath[t] = true
		defer func() { onPath[t] = false; done[t] = true }()
		switch t.Kind {
		case types.Array:
			return walk(t.Elem)
		case types.Tuple:
			for _, e := range t.Elems {
				if walk(e) {
					return true
				}
			}
		case types.Struct, types.Enum:
			for _, f := range t.Named.Fields {
				if walk(f.Type) {
					return true
				}
			}
			for _, v := range t.Named.Variants {
				for _, e := range v.Types {
					if walk(e) {
						return true
					}
				}
			}
		}
		return false
	}
	if !walk(root) {
		return
	}
	if o := origin(root); o != nil && o.pkg != c.prelude {
		c.errf(o.d.Pos, "type %s contains itself, so it would be infinitely large", c.ts(root)).Help =
			"put the inner one in a box: *" + c.ts(root)
	}
	for i := range root.Named.Fields {
		root.Named.Fields[i].Type = c.bad
	}
	for i := range root.Named.Variants {
		for j := range root.Named.Variants[i].Types {
			root.Named.Variants[i].Types[j] = c.bad
		}
	}
}

// otherType is `type Celsius float64`: a type of its own for basic, list, array
// and func types, a plain alias for everything else.
func (c *checker) otherType(o *typeObj, s *tscope, name string, args []*types.Type, pos ast.Pos) *types.Type {
	if c.depth > 60 {
		c.errf(pos, "type %s refers to itself", o.d.Name)
		return c.bad
	}
	c.depth++
	u := c.resolve(s, o.d.Type)
	c.end()
	switch u.Kind {
	case types.Struct, types.Enum, types.Tuple, types.Ref, types.RawPtr, types.Box, types.Void, types.Never:
		return u
	}
	t, fresh := c.U.NamedType(u.Kind, name)
	if fresh {
		t.Elem, t.Mut, t.Len, t.Elems, t.Result = u.Elem, u.Mut, u.Len, u.Elems, u.Result
		t.Named.Pkg, t.Named.Origin, t.Named.Args = o.pkg.prefix, o, args
		c.under[t] = c.base(u)
	}
	return t
}

// base is the type below a declared type like `type ID int`.
func (c *checker) base(t *types.Type) *types.Type {
	if u, ok := c.under[t]; ok {
		return u
	}
	return t
}

func (c *checker) anonStruct(s *tscope, te *ast.StructType) *types.Type {
	var fs []types.Field
	var parts []string
	for _, f := range te.Fields {
		t := c.resolve(s, f.Type)
		if t == c.bad || c.borrowField(s.pkg, "a struct", f.Type, t) {
			return c.bad
		}
		fs = append(fs, types.Field{Name: f.Name, Type: t, Embedded: f.Embedded})
		if part := f.Name + " " + t.String(); f.Embedded {
			parts = append(parts, "embedded "+part)
			c.checkEmbedded(f, t)
		} else {
			parts = append(parts, part)
		}
	}
	t, fresh := c.U.NamedType(types.Struct, "struct{"+strings.Join(parts, "; ")+"}")
	if fresh {
		t.Named.Pkg, t.Named.Fields = s.pkg.prefix, fs
		if c.depth > 0 {
			c.fresh = append(c.fresh, t)
		} else {
			findViews([]*types.Type{t})
		}
	}
	return t
}

// ---- constraints ----

// satisfies returns why t doesn't satisfy the constraint, or "".
func (c *checker) satisfies(t *types.Type, con ast.TypeExpr, s *tscope) string {
	nt, ok := con.(*ast.NamedType)
	if con == nil || t == c.bad || ok && nt == nil {
		return ""
	}
	if !ok {
		return "the constraint must be any, comparable, ordered, number or an interface"
	}
	if nt.Name == "__owned" && s.pkg.std() && t.HoldsBorrow() {
		return "what is behind a lock can't be borrowed longer than the lock is held; return a copy, made with .clone() or .cloned()"
	}
	if t.Kind == types.Ref && nt.Name != "any" {
		t = t.Elem
	}
	switch o := c.lookupType(s, nt, true).(type) {
	case string:
		switch o {
		case "comparable":
			if why := c.whyNotComparable(t); why != "" {
				return why
			}
		case "__copy":
			if !c.isCopy(t) {
				return "it moves"
			}
		case "ordered":
			if !c.isOrdered(t) {
				return "it has no order (numbers, strings, and tuples and structs of those do)"
			}
		case "number":
			if !t.IsNumber() {
				return "it is not a number type"
			}
		}
		return ""
	case *typeObj:
		if _, ok := o.d.Type.(*ast.InterfaceType); !ok {
			break
		}
		if len(nt.Args) != len(o.d.TypeParams) {
			return fmt.Sprintf("interface %s needs %s", nt.Name, plural(len(o.d.TypeParams), "type argument"))
		}
		is := o.scope(map[string]*types.Type{})
		for i, tp := range o.d.TypeParams {
			is.env[tp.Name] = c.resolve(s, nt.Args[i])
		}
		ms, cons := c.ifaceMethods(o, is)
		for _, b := range cons {
			if why := c.satisfies(t, b.con, b.scope); why != "" {
				return why
			}
		}
		for _, m := range ms {
			// clone() I is any clone, as it is for a value of type I.
			if it := c.resolve(m.scope, m.d.Result); m.d.Name == "clone" && c.isIface(it) && c.ifaces[it].obj == o {
				if why, own := c.clones(t, it, m.d, m.scope); own {
					if why != "" {
						return why
					}
					continue
				}
			}
			if why := c.hasMethod(t, m.d, m.scope); why != "" {
				return why
			}
		}
		return ""
	}
	if nt, ok := con.(*ast.NamedType); ok && (nt.Pkg == "constraints" || nt.Pkg == "cmp") {
		return fmt.Sprintf("%s is not a constraint; write ordered, comparable, number or any", typeString(con))
	}
	return fmt.Sprintf("%s is not a constraint", typeString(con))
}

func (c *checker) hasMethod(t *types.Type, m *ast.FuncDecl, is *tscope) string {
	hit := c.anyMethod(t, m.Name)
	if hit.obj == nil && hit.fail != "" {
		return hit.fail
	}
	if hit.obj == nil {
		ct := t
		for ct.Kind == types.Ref || ct.Kind == types.Box {
			ct = ct.Elem
		}
		if to := origin(ct); to != nil && to.pkg != nil {
			if label := c.otherMethodLabel(to.pkg.path, to.d.Name, m.Name); label != "" {
				return "it has no method " + m.Name + " here; " + m.Name + " exists only on " + label + " (this build is for " + c.targetLabel() + ")"
			}
		}
		return "it has no method " + m.Name
	}
	env, ok := c.implicitEnv(hit, m, is)
	if !ok {
		return "its method " + m.Name + " is generic"
	}
	in := c.instantiate(hit.obj, env, m.Pos)
	want := c.U.Func(c.paramTypes(is, m.Params), c.resolve(is, m.Result))
	got := c.U.Func(in.params[1:], in.result)
	if want != got {
		return fmt.Sprintf("its method %s is %s, the interface asks for %s", m.Name, c.ts(got), c.ts(want))
	}
	return ""
}

func (c *checker) paramTypes(s *tscope, ps []ast.Param) []*types.Type {
	var ts []*types.Type
	for _, p := range ps {
		ts = append(ts, c.lowerParam(p.Mode, c.resolve(s, p.Type)))
	}
	return ts
}

func (c *checker) whyNotComparable(t *types.Type) string {
	switch t.Kind {
	case types.List:
		return c.ts(t) + " can't be compared with =="
	case types.Func, types.Box, types.Void:
		return c.ts(t) + " values can't be compared"
	case types.Ref, types.Array:
		return c.whyNotComparable(t.Elem)
	case types.Tuple:
		for _, e := range t.Elems {
			if why := c.whyNotComparable(e); why != "" {
				return why
			}
		}
	case types.Struct, types.Enum:
		if c.isPrelude(t, "error") {
			return "errors can't be compared; a type pattern tells what one is"
		}
		if t.Named.DropFn != "" {
			return c.ts(t) + " values can't be compared"
		}
		for _, f := range t.Named.Fields {
			if why := c.whyNotComparable(f.Type); why != "" {
				return "field " + f.Name + ": " + why
			}
		}
		for _, v := range t.Named.Variants {
			for _, e := range v.Types {
				if why := c.whyNotComparable(e); why != "" {
					return "variant " + v.Name + ": " + why
				}
			}
		}
	}
	return ""
}

func (c *checker) isOrdered(t *types.Type) bool {
	switch t.Kind {
	case types.String:
		return true
	case types.Ref:
		return c.isOrdered(t.Elem)
	case types.Tuple:
		for _, e := range t.Elems {
			if !c.isOrdered(e) {
				return false
			}
		}
		return true
	case types.Struct:
		if t.Named.DropFn != "" || len(t.Named.Fields) == 0 {
			return false
		}
		for _, f := range t.Named.Fields {
			if !c.isOrdered(f.Type) {
				return false
			}
		}
		return true
	}
	return t.IsNumber()
}

// ---- matching written types against concrete ones ----

// unify binds the type parameters in tps that occur in te so that te means t.
func (c *checker) unify(s *tscope, te ast.TypeExpr, t *types.Type, tps map[string]bool, env map[string]*types.Type) bool {
	if t == nil || t == c.bad {
		return t != nil
	}
	rec := func(e ast.TypeExpr, t *types.Type) bool { return c.unify(s, e, t, tps, env) }
	if t.Kind == types.Ref {
		if r, ok := te.(*ast.RefType); ok {
			return rec(r.Elem, t.Elem)
		}
		if nt, ok := te.(*ast.NamedType); !ok || !tps[nt.Name] {
			return rec(te, t.Elem)
		}
	}
	switch te := te.(type) {
	case nil:
		return t.Kind == types.Void
	case *ast.RefType:
		return rec(te.Elem, t)
	case *ast.NamedType:
		if te.Pkg == "" && tps[te.Name] {
			if b := env[te.Name]; b != nil {
				return b == t || b == c.bad || t.Kind == types.Ref && t.Elem == b
			}
			env[te.Name] = t
			return true
		}
		switch o := c.lookupType(s, te, false).(type) {
		case *types.Type:
			return o == t
		case types.Kind:
			return c.U.Basic(o) == t
		case string:
			return o == "rawptr" && t.Kind == types.RawPtr && len(te.Args) == 1 && rec(te.Args[0], t.Elem)
		case *typeObj:
			if origin(t) != o {
				switch o.d.Type.(type) {
				case *ast.StructType, *ast.EnumType:
					return false
				}
				if len(te.Args) == 0 && len(o.d.TypeParams) == 0 {
					return c.typeInst(o, nil, te.Pos) == t
				}
				return false
			}
			if len(te.Args) != len(t.Named.Args) {
				return false
			}
			for i, a := range te.Args {
				if !rec(a, t.Named.Args[i]) {
					return false
				}
			}
			return true
		}
		return false
	case *ast.ListType:
		return t.Kind == types.List && rec(te.Elem, t.Elem)
	case *ast.BoxType:
		return t.Kind == types.Box && rec(te.Elem, t.Elem)
	case *ast.ArrayType:
		if t.Kind != types.Array {
			return false
		}
		if te.Len == nil {
			return false
		}
		n, ok := c.constInt(s, te.Len)
		return ok && n == t.Len && rec(te.Elem, t.Elem)
	case *ast.MapType:
		return c.isPrelude(t, "Map") && rec(te.Key, t.Named.Args[0]) && rec(te.Value, t.Named.Args[1])
	case *ast.ChanType:
		return c.isPrelude(t, "Chan") && rec(te.Elem, t.Named.Args[0])
	case *ast.TupleType:
		if len(te.Elems) == 0 {
			return t.Kind == types.Void
		}
		if t.Kind != types.Tuple || len(te.Elems) != len(t.Elems) {
			return false
		}
		for i, e := range te.Elems {
			if !rec(e, t.Elems[i]) {
				return false
			}
		}
		return true
	case *ast.FuncType:
		if t.Kind != types.Func || len(te.Params) != len(t.Elems) {
			return false
		}
		for i, p := range te.Params {
			pt := t.Elems[i]
			if pt.Kind == types.Ref && p.Mode != ast.ModeOwn && c.unresolved(p.Type, tps, env) {
				pt = pt.Elem
			}
			if !rec(p.Type, pt) {
				return false
			}
		}
		return rec(te.Result, t.Result)
	case *ast.StructType:
		return c.anonStruct(s, te) == t
	}
	return false
}

// unresolved reports whether te mentions a type parameter without a value yet.
func (c *checker) unresolved(te ast.TypeExpr, tps map[string]bool, env map[string]*types.Type) bool {
	found := false
	walkType(te, func(nt *ast.NamedType) {
		if nt.Pkg == "" && tps[nt.Name] && env[nt.Name] == nil {
			found = true
		}
	})
	return found
}

func walkType(te ast.TypeExpr, f func(*ast.NamedType)) {
	switch te := te.(type) {
	case *ast.NamedType:
		f(te)
		for _, a := range te.Args {
			walkType(a, f)
		}
	case *ast.ListType:
		walkType(te.Elem, f)
	case *ast.ArrayType:
		walkType(te.Elem, f)
	case *ast.MapType:
		walkType(te.Key, f)
		walkType(te.Value, f)
	case *ast.ChanType:
		walkType(te.Elem, f)
	case *ast.BoxType:
		walkType(te.Elem, f)
	case *ast.RefType:
		walkType(te.Elem, f)
	case *ast.TupleType:
		for _, e := range te.Elems {
			walkType(e, f)
		}
	case *ast.FuncType:
		for _, p := range te.Params {
			walkType(p.Type, f)
		}
		walkType(te.Result, f)
	}
}

// specificity counts the constructors in a receiver pattern.
func specificity(te ast.TypeExpr, tps map[string]bool) int {
	n := 0
	walkType(te, func(nt *ast.NamedType) {
		if !tps[nt.Name] {
			n++
		}
	})
	if _, named := te.(*ast.NamedType); !named {
		n++
	}
	return n
}

// ---- methods ----

func (fo *funcObj) tpset() map[string]bool {
	m := map[string]bool{}
	for _, tp := range fo.tparams {
		m[tp.name] = true
	}
	return m
}

// method finds the method of exactly this type (no auto-deref).
func (c *checker) method(t *types.Type, name string) *methodHit {
	key := methodKey{t, name}
	if h, ok := c.hits[key]; ok {
		return h
	}
	if c.isIface(t) {
		return c.ifaceMethod(t, name)
	}
	best, bestScore := &methodHit{}, -1
	for _, fo := range c.methods[name] {
		tps, env := fo.tpset(), map[string]*types.Type{}
		s := &tscope{pkg: fo.pkg, file: fo.file, env: nil}
		if nt, ok := fo.recv.(*ast.NamedType); ok && t.Kind == types.Ref && !tps[nt.Name] {
			continue
		}
		if t.Kind == types.Ref && !tps[typeString(fo.recv)] || !c.unify(s, fo.recv, t, tps, env) {
			continue
		}
		s.env = env
		fail := ""
		for _, tp := range fo.tparams {
			if a := env[tp.name]; a != nil {
				if why := c.satisfies(a, tp.con, s); why != "" {
					fail = fmt.Sprintf("%s needs a list or value of %s types: %s", name, typeString(tp.con), why)
					if typeString(tp.con) == "__copy" {
						fail = name + " needs elements that are copied, like numbers, not " + c.ts(a) + "; parallel_mut works for any type"
					}
				}
			}
		}
		score := specificity(fo.recv, tps)
		if fail != "" {
			if best.obj == nil {
				best = &methodHit{fail: fail}
			}
			continue
		}
		if score > bestScore {
			best, bestScore = &methodHit{obj: fo, env: env}, score
		}
	}
	if len(c.incomplete) == 0 {
		c.hits[key] = best
	}
	return best
}

// dropMethod returns the symbol of t's drop method and schedules it.
func (c *checker) dropMethod(t *types.Type) string {
	h := c.method(t, "drop")
	if h.obj == nil || specificity(h.obj.recv, h.obj.tpset()) == 0 {
		return ""
	}
	d := h.obj.d
	if d.Recv.Mode != ast.ModeMut || len(d.Params) > 0 || d.Result != nil {
		c.errf(d.Pos, "drop must be declared as func (x mut %s) drop()", typeString(d.Recv.Type))
		return ""
	}
	return c.instantiate(h.obj, h.env, d.Pos).hf.Sym
}

// instantiate returns the instance of fo for the types in env, checking its
// body later.
func sameSignature(a, b *inst) bool {
	return a.result == b.result && slices.Equal(a.params, b.params)
}

// externClashes reports the extern functions that were declared with two
// signatures. It runs after every body has been checked, whose errors can be
// taken back.
func (c *checker) externClashes() {
	var at []ast.Pos
	for pos := range c.clashes {
		at = append(at, pos)
	}
	slices.SortFunc(at, func(a, b ast.Pos) int { return cmp.Compare(a.String(), b.String()) })
	for _, pos := range at {
		other := c.clashes[pos].obj
		c.errf(pos, "extern func %s is declared elsewhere with another signature", other.d.Name).Help = fmt.Sprintf("a C function has one: this has to be as in %s, at %s", c.moduleName(other.pkg), other.d.Pos)
	}
}

func (c *checker) instantiate(fo *funcObj, env map[string]*types.Type, pos ast.Pos) *inst {
	var key strings.Builder
	var targs, recvArgs []string
	recvTPs := map[string]bool{}
	if fo.recv != nil {
		walkType(fo.recv, func(nt *ast.NamedType) { recvTPs[nt.Name] = true })
	}
	for _, tp := range fo.tparams {
		t := env[tp.name]
		fmt.Fprintf(&key, "%d,", t.ID())
		if recvTPs[tp.name] {
			recvArgs = append(recvArgs, t.String())
		} else {
			targs = append(targs, t.String())
		}
	}
	if in, ok := fo.insts[key.String()]; ok {
		return in
	}
	d := fo.d
	s := &tscope{pkg: fo.pkg, file: fo.file, env: env}
	in := &inst{obj: fo, env: env, hf: &hir.Func{Pos: d.Pos, Extern: d.Extern}}
	fo.insts[key.String()] = in
	name := fo.pkg.prefix + d.Name
	var recv *types.Type
	if d.Recv != nil {
		recv = c.resolve(s, fo.recv)
		if recv == c.bad {
			fo.bad = true
		}
		name = recv.String() + "." + d.Name
		in.params = append(in.params, c.lowerParam(d.Recv.Mode, recv))
	}
	if len(targs) > 0 {
		name += "[" + strings.Join(targs, ", ") + "]"
	}
	if len(targs)+len(recvArgs) > 0 {
		in.note = prettySym(name)
	}
	in.params = append(in.params, c.paramTypes(s, fo.params)...)
	in.result = c.resolve(s, d.Result)
	for _, p := range in.params {
		if p == c.bad {
			fo.bad = true
		}
	}
	if fo.pkg.kind == pkgUser {
		for _, p := range fo.params {
			if r, ok := p.Type.(*ast.RefType); ok {
				c.errf(r.Pos, "a parameter borrows already: write %s %s", p.Name, typeString(r.Elem)).Help = "use mut or own for the other modes"
				fo.bad = true
			}
		}
	}
	if d.Extern {
		name = d.Name
		if strings.HasPrefix(name, "rt_") && !fo.pkg.std() {
			c.errf(d.Pos, "%s belongs to the runtime and can't be declared here", name)
			fo.bad = true
		}
		if !fo.pkg.std() && !fo.bad {
			c.crossesC(fo, in)
		}
		if old := c.externs[name]; old == nil {
			c.externs[name] = in
		} else if sameSignature(old, in) && !fo.bad {
			fo.insts[key.String()] = old
			return old
		} else if !fo.bad {
			// Reported at the program's declaration, whichever came first. Each
			// keeps its own signature, so that std is checked against std's.
			at, other := in, old
			if fo.pkg.std() {
				at, other = old, in
			}
			c.clashes[at.obj.d.Pos] = other
		}
	}
	in.hf.Sym, in.hf.Result = name, in.result
	if fo.pkg.std() && !d.Extern {
		in.hf.Lends = c.writtenLends(fo, in)
	}
	in.hf.Clones = d.Recv != nil && d.Name == "clone" && !fo.pkg.std()
	c.insts++
	switch {
	case d.Extern:
		for i, p := range in.params {
			in.hf.Params = append(in.hf.Params, &hir.Local{Name: paramName(fo, i), Type: p, Pos: d.Pos})
		}
		c.deps[in.hf] = []*hir.Func{}
		c.owners[in.hf] = owner{pkg: fo.pkg, decl: d}
		c.funcs = append(c.funcs, in.hf)
	case c.insts > 200000 || len(name) > 3000:
		c.errf(pos, "%s needs endlessly many instantiations", d.Name)
		fo.bad = true
	case d.Body == nil:
		c.errf(d.Pos, "function %s has no body", d.Name)
		fo.bad = true
	default:
		c.work = append(c.work, in)
	}
	return in
}

// writtenLends works out from the signature of a library function what a call
// hands on. The types as written decide, not those they stand for:
//
//   - The result borrows what the arguments borrow, and the arguments themselves
//     only if its type has a borrow of its own.
//   - What one argument borrows may be stored in another, never the argument
//     itself.
//   - A func that is lent values of a type parameter, as that of fold is, may
//     hand back a borrow of them. Then the arguments with that type parameter
//     count themselves.
func (c *checker) writtenLends(fo *funcObj, in *inst) *hir.Lends {
	var tes []ast.TypeExpr
	if fo.d.Recv != nil {
		tes = append(tes, fo.recv)
	}
	for _, p := range fo.params {
		tes = append(tes, p.Type)
	}
	l := hir.NewLends(len(in.params))
	l.Written = true
	makes, lent := fo.writesBorrow(c, fo.d.Result), c.lentToFuncs(fo)
	s := &tscope{pkg: fo.pkg, file: fo.file, env: in.env}
	for i, t := range in.params {
		part := hir.Inside
		if t.Kind == types.Ref && c.resolve(s, tes[i]) == t {
			part |= hir.Itself // passed as it is: a T that is a borrow
		}
		if c.mute(fo, tes[i]) {
			continue
		}
		walkType(tes[i], func(nt *ast.NamedType) {
			if lent[nt.Name] {
				part |= hir.Itself
			}
		})
		l.Result[i] = part
		if makes {
			l.Result[i] |= hir.Itself
		}
		for j := range l.Store {
			if j != i {
				l.Store[j][i] = part
			}
		}
	}
	return l
}

// lentToFuncs returns the type parameters of which a func parameter that gives
// something back is lent values.
func (c *checker) lentToFuncs(fo *funcObj) map[string]bool {
	lent, tps := map[string]bool{}, fo.tpset()
	for _, p := range fo.params {
		ft, ok := p.Type.(*ast.FuncType)
		if !ok || c.mute(fo, ft) {
			continue
		}
		for _, q := range ft.Params {
			if q.Mode == ast.ModeOwn {
				continue
			}
			walkType(q.Type, func(nt *ast.NamedType) { lent[nt.Name] = lent[nt.Name] || tps[nt.Name] })
		}
	}
	return lent
}

// writesBorrow reports whether a type as written can hold a borrow whatever its
// type parameters are.
func (fo *funcObj) writesBorrow(c *checker, te ast.TypeExpr) bool {
	any := func(tes []ast.TypeExpr) bool {
		return slices.ContainsFunc(tes, func(te ast.TypeExpr) bool { return fo.writesBorrow(c, te) })
	}
	switch te := te.(type) {
	case nil:
		return false
	case *ast.NamedType:
		o, ok := c.lookupType(&tscope{pkg: fo.pkg, file: fo.file}, te, true).(*typeObj)
		return ok && o.pkg.std() && o.pkg.kind != pkgPrelude || any(te.Args)
	case *ast.TupleType:
		return any(te.Elems)
	case *ast.ListType:
		return fo.writesBorrow(c, te.Elem)
	}
	return true
}

// mute reports a parameter that is a func which gives nothing back that could
// borrow: what it captured can't get out through the call.
func (c *checker) mute(fo *funcObj, te ast.TypeExpr) bool {
	ft, ok := te.(*ast.FuncType)
	if !ok || slices.ContainsFunc(ft.Params, func(p ast.Param) bool { return p.Mode == ast.ModeMut }) {
		return false
	}
	if ft.Result == nil {
		return true
	}
	tps, free := fo.tpset(), true
	walkType(ft.Result, func(nt *ast.NamedType) { free = free && !tps[nt.Name] })
	return free && !fo.writesBorrow(c, ft.Result)
}

// fills reports a library function that puts what a func gave it into a list, as
// map does. It does so through raw pointers, unseen by the borrow checker, and
// the func may since have changed what it gave a borrow of.
func (c *checker) fills(fo *funcObj) bool {
	list := false
	var walk func(te ast.TypeExpr)
	walk = func(te ast.TypeExpr) {
		switch te := te.(type) {
		case *ast.ListType:
			list = true
		case *ast.NamedType:
			for _, a := range te.Args {
				walk(a)
			}
		}
	}
	walk(fo.d.Result)
	return fo.pkg.std() && list && slices.ContainsFunc(fo.params, func(p ast.Param) bool {
		_, fn := p.Type.(*ast.FuncType)
		return fn && !c.mute(fo, p.Type)
	})
}

func paramName(fo *funcObj, i int) string {
	if fo.d.Recv != nil {
		if i == 0 {
			return fo.d.Recv.Name
		}
		i--
	}
	return fo.params[i].Name
}

func (c *checker) constInt(s *tscope, e ast.Expr) (int64, bool) {
	f := &fn{c: c, tscope: *s, info: newInfo()}
	o := f.expr(e, nil)
	if o.isBad(c) {
		return 0, false
	}
	if o.cv == nil {
		c.errf(e.Position(), "array length must be a constant")
		return 0, false
	}
	n, ok := constant.Int64Val(constant.ToInt(o.cv))
	if v := constant.ToInt(o.cv); v.Kind() != constant.Int || !ok {
		c.errf(e.Position(), "array length must be a whole number")
		return 0, false
	}
	return n, true
}

// ---- names for messages ----

// ts prints a type the way it's written in source.
func (c *checker) ts(t *types.Type) string {
	if t == nil {
		return "plain constant"
	}
	list := func(ts []*types.Type) string {
		var s []string
		for _, t := range ts {
			s = append(s, c.ts(t))
		}
		return strings.Join(s, ", ")
	}
	if t.Named != nil {
		o := origin(t)
		if o == nil {
			return prettySym(t.String())
		}
		as := t.Named.Args
		if o.pkg == c.prelude {
			switch o.d.Name {
			case "Map":
				return "map[" + c.ts(as[0]) + "]" + c.ts(as[1])
			case "Chan":
				return "chan " + c.ts(as[0])
			case "Shared":
				return "shared[" + c.ts(as[0]) + "]"
			case "__Failure":
				return "error"
			case "__Window":
				return "window of []" + c.ts(as[0])
			case "__Chunks":
				return "chunks of []" + c.ts(as[0])
			}
		}
		n := o.d.Name
		if o.pkg.prefix != "main." {
			n = o.pkg.prefix + n
		}
		if len(as) > 0 {
			n += "[" + list(as) + "]"
		}
		return n
	}
	switch t.Kind {
	case types.List:
		return "[]" + c.ts(t.Elem)
	case types.Array:
		return fmt.Sprintf("[%d]%s", t.Len, c.ts(t.Elem))
	case types.Box:
		return "*" + c.ts(t.Elem)
	case types.Ref:
		if t.Mut {
			return "&mut " + c.ts(t.Elem)
		}
		return "&" + c.ts(t.Elem)
	case types.RawPtr:
		return "rawptr[" + c.ts(t.Elem) + "]"
	case types.Tuple:
		return "(" + list(t.Elems) + ")"
	case types.Func:
		var ps []string
		for _, p := range t.Elems {
			switch {
			case p.Kind == types.Ref && p.Mut:
				ps = append(ps, "mut "+c.ts(p.Elem))
			case p.Kind == types.Ref:
				ps = append(ps, c.ts(p.Elem))
			case !c.isCopy(p):
				ps = append(ps, "own "+c.ts(p))
			default:
				ps = append(ps, c.ts(p))
			}
		}
		s := "func(" + strings.Join(ps, ", ") + ")"
		if t.Result.Kind != types.Void {
			s += " " + c.ts(t.Result)
		}
		return s
	}
	return t.String()
}

// typeString prints a written type.
func typeString(te ast.TypeExpr) string {
	list := func(ts []ast.TypeExpr) string {
		var s []string
		for _, t := range ts {
			s = append(s, typeString(t))
		}
		return strings.Join(s, ", ")
	}
	switch te := te.(type) {
	case *ast.NamedType:
		s := te.Name
		if te.Pkg != "" {
			s = te.Pkg + "." + s
		}
		if len(te.Args) > 0 {
			s += "[" + list(te.Args) + "]"
		}
		return s
	case *ast.ListType:
		return "[]" + typeString(te.Elem)
	case *ast.ArrayType:
		if te.Len == nil {
			return "[...]" + typeString(te.Elem)
		}
		return "[" + exprString(te.Len) + "]" + typeString(te.Elem)
	case *ast.MapType:
		return "map[" + typeString(te.Key) + "]" + typeString(te.Value)
	case *ast.ChanType:
		return "chan " + typeString(te.Elem)
	case *ast.BoxType:
		return "*" + typeString(te.Elem)
	case *ast.RefType:
		if te.Mut {
			return "&mut " + typeString(te.Elem)
		}
		return "&" + typeString(te.Elem)
	case *ast.TupleType:
		return "(" + list(te.Elems) + ")"
	case *ast.FuncType:
		var ps []string
		for _, p := range te.Params {
			ps = append(ps, []string{"", "mut ", "own "}[p.Mode]+typeString(p.Type))
		}
		s := "func(" + strings.Join(ps, ", ") + ")"
		if te.Result != nil {
			s += " " + typeString(te.Result)
		}
		return s
	case *ast.StructType:
		return "struct{..}"
	case *ast.EnumType:
		return "enum{..}"
	case *ast.InterfaceType:
		return "interface{..}"
	}
	return "?"
}
