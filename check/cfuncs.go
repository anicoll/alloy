package check

import (
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/types"
)

// CWarning is said wherever a tool mentions that a dependency calls C.
const CWarning = "C can do anything: no other permission holds for it, and a mistake in it can corrupt the memory of the whole program."

// CUse is how a dependency calls C.
type CUse struct {
	Module    string
	Pos       ast.Pos
	Functions []string // that it declares
	Libraries []string // that it links
	Memory    bool     // it imports ffi, which reads any address
}

// AllowLine is the line of alloy.mod that allows it.
func (u CUse) AllowLine() string { return "allow-c " + u.Module }

// Lines says what it calls.
func (u CUse) Lines() []string {
	var out []string
	if len(u.Functions) > 0 {
		out = append(out, "C functions: "+strings.Join(u.Functions, ", "))
	}
	if len(u.Libraries) > 0 {
		out = append(out, "C libraries: "+strings.Join(u.Libraries, ", "))
	}
	if u.Memory {
		out = append(out, "imports ffi, which reads memory at any address")
	}
	return out
}

// checkC finds the dependencies that call C, and refuses those that alloy.mod
// doesn't allow it. It returns how many it refused. A declaration is enough: the compiler trusts it, called or
// not. Only the module that declares the functions needs the line, and not those
// that import it: the line is a decision to trust the module's code.
func (c *checker) checkC() (errors int) {
	of := map[string]*CUse{}
	var modules []string
	for _, p := range c.pkgList {
		module := c.in.Modules[p.path]
		if p.kind != pkgUser || module == "" || len(p.files) == 0 {
			continue
		}
		found := func(pos ast.Pos) *CUse {
			if of[module] == nil {
				of[module] = &CUse{Module: module, Pos: pos, Libraries: c.in.Link[module]}
				modules = append(modules, module)
			}
			return of[module]
		}
		for _, f := range p.files {
			for _, im := range f.ast.Imports {
				if im.Path == "ffi" {
					found(im.Pos).Memory = true
				}
			}
		}
		for _, fo := range p.funcs {
			if fo.d.Extern {
				u := found(fo.d.Pos)
				u.Functions = append(u.Functions, fo.d.Name)
			}
		}
		if len(c.in.Link[module]) > 0 {
			found(ast.Pos{File: p.files[0].ast.Path, Line: 1, Col: 1})
		}
	}
	for _, m := range modules {
		u := of[m]
		slices.Sort(u.Functions)
		u.Functions = slices.Compact(u.Functions)
		if c.in.C != nil {
			*c.in.C = append(*c.in.C, *u)
		} else if !c.in.AllowC[m] {
			errors++
			c.errf(u.Pos, "the module %s calls C, which alloy.mod doesn't allow it", m).Help = CWarning +
				"\n    If you trust the module with that, add to alloy.mod:  " + u.AllowLine() + "\n    " + strings.Join(u.Lines(), "\n    ")
		}
	}
	return errors
}

// moduleName says where a package comes from.
func (c *checker) moduleName(p *pkg) string {
	if p.std() {
		return "std"
	}
	if m := c.in.Modules[p.path]; m != "" {
		return "the module " + m
	}
	return "the main module"
}

// callable reports whether a package can use the function: one of C can only be
// used in its own module. An exported one would let others call C without the
// line of alloy.mod for it.
func (c *checker) callable(from *pkg, fo *funcObj) bool {
	return !fo.d.Extern || fo.pkg.std() || c.in.Modules[from.path] == c.in.Modules[fo.pkg.path]
}

// crossesC reports the types of an extern func that have no counterpart in C.
func (c *checker) crossesC(fo *funcObj, in *inst) {
	const help = "numbers, bool and ffi.Ptr can be passed and returned; string, []T and mut []T of those as a pointer and a length; mut T of those, or of a struct or array of them, as a pointer"
	for i, t := range in.params {
		if t != c.bad && !c.cParam(t) {
			c.errf(fo.params[i].Pos, "the parameter %s can't be passed to C", fo.params[i].Name).Help = help
			fo.bad = true
		}
	}
	if r := in.result; r != c.bad && r.Kind != types.Void && r.Kind != types.Never && !c.cScalar(r) {
		c.errf(fo.d.Pos, "extern func %s: C can't return %s", fo.d.Name, c.ts(r)).Help = "return a number, a bool or an ffi.Ptr; ffi.Text copies the text at one"
		fo.bad = true
	}
}

func (c *checker) cParam(t *types.Type) bool {
	if t.Kind != types.Ref {
		return c.cScalar(t)
	}
	switch e := c.base(t.Elem); {
	case e.Kind == types.List:
		return c.cData(e.Elem)
	case t.Mut:
		return c.cData(e)
	default:
		return e.Kind == types.String
	}
}

// cScalar: a number or a bool.
func (c *checker) cScalar(t *types.Type) bool {
	k := c.base(t).Kind
	return k >= types.Bool && k <= types.Float64
}

// cData: C may read and write a value of t in place.
func (c *checker) cData(t *types.Type) bool {
	switch t = c.base(t); t.Kind {
	case types.Array:
		return c.cData(t.Elem)
	case types.Struct:
		return t.Named != nil && !slices.ContainsFunc(t.Named.Fields, func(f types.Field) bool { return !c.cData(f.Type) })
	}
	return c.cScalar(t)
}
