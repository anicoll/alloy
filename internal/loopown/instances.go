package loopown

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
)

// Blockers of the obligation that every instantiation was analysed.
const (
	// InstantiationNotAnalysed: the program can run the generic function with
	// type arguments that no plan is about, for example through an interface.
	InstantiationNotAnalysed = "instantiation_not_analysed"
	// TestsNotAnalysed: only the package's test files use those type arguments,
	// or the test files could not be loaded.
	TestsNotAnalysed = "test_files_not_analysed"
)

// instances knows which instantiations of a generic function can run. All of
// them share one source text, so a rewrite that is right for one instance and
// not for another changes the program: T(b) copies b when T is a string and
// keeps it when T is a slice. A function without type parameters has none.
type instances struct {
	ctx      *analysis.Context
	analysed map[string]map[string]bool   // generic function -> type arguments
	program  map[string]map[string]string // the same for all loaded code, with a name
	tests    map[string]map[string]string // the same with the packages' test files
	testsErr error
	loaded   bool
}

// missing names an instantiation of the function around fn that may run and
// was not analysed, or returns nil.
func (x *instances) missing(fn *ssa.Function) *ownership.Blocker {
	name, _, ok := instance(fn)
	if !ok {
		return nil
	}
	if x.analysed == nil {
		x.analysed = map[string]map[string]bool{}
		for _, f := range x.ctx.Graph.Functions {
			if n, args, ok := instance(f); ok {
				if x.analysed[n] == nil {
					x.analysed[n] = map[string]bool{}
				}
				x.analysed[n][args] = true
			}
		}
		x.program = instancesOf(x.ctx.Prog.SSA)
	}
	if other := x.unknown(name, x.program); other != "" {
		return &ownership.Blocker{Name: InstantiationNotAnalysed, Source: "loopown.instances", Detail: "no static call reaches " + other + ", which runs the same source"}
	}
	if why := x.callersNotLoaded(fn); why != "" {
		return &ownership.Blocker{Name: ownership.CallersNotAnalysed, Source: "loopown.instances", Detail: why}
	}
	if x.loadTests(); x.testsErr != nil {
		return &ownership.Blocker{Name: TestsNotAnalysed, Source: "loopown.instances", Detail: "the test files could not be loaded: " + x.testsErr.Error()}
	}
	if other := x.unknown(name, x.tests); other != "" {
		return &ownership.Blocker{Name: TestsNotAnalysed, Source: "loopown.instances", Detail: "a test file uses " + other + ", which runs the same source"}
	}
	return nil
}

func (x *instances) unknown(name string, in map[string]map[string]string) string {
	first := ""
	for args, f := range in[name] {
		if !x.analysed[name][args] && (first == "" || f < first) {
			first = f
		}
	}
	return first
}

// instance returns the generic function whose source fn is part of, and a key
// for its type arguments. Closures belong to the function that encloses them.
func instance(fn *ssa.Function) (name, args string, ok bool) {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	o := fn.Origin()
	if o == nil {
		return "", "", false
	}
	var key strings.Builder
	concrete := true
	for _, t := range fn.TypeArgs() {
		key.WriteString(ownership.TypeKey(t) + ";")
		visitTypes(t, map[types.Type]bool{}, func(t types.Type) {
			switch t := t.(type) {
			case *types.TypeParam:
				concrete = false // mentioned in generic code, never run as such
			case *types.Named:
				// Two functions may each declare a type of this name.
				if obj := t.Obj(); obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() {
					key.WriteString("@" + fn.Prog.Fset.Position(obj.Pos()).String() + ";")
				}
			}
		})
	}
	return o.RelString(nil), key.String(), concrete
}

func instancesOf(prog *ssa.Program) map[string]map[string]string {
	out := map[string]map[string]string{}
	for fn := range ssautil.AllFunctions(prog) {
		if n, args, ok := instance(fn); ok && fn.Parent() == nil {
			if out[n] == nil {
				out[n] = map[string]string{}
			}
			out[n][args] = fn.String()
		}
	}
	return out
}

// visitTypes calls f for t and every type it is spelled with. It does not
// look inside a named type.
func visitTypes(t types.Type, seen map[types.Type]bool, f func(types.Type)) {
	t = types.Unalias(t)
	if seen[t] {
		return
	}
	seen[t] = true
	f(t)
	visit := func(t types.Type) { visitTypes(t, seen, f) }
	switch u := t.(type) {
	case *types.Named:
		for a := range u.TypeArgs().Types() {
			visit(a)
		}
	case *types.Pointer:
		visit(u.Elem())
	case *types.Slice:
		visit(u.Elem())
	case *types.Array:
		visit(u.Elem())
	case *types.Chan:
		visit(u.Elem())
	case *types.Map:
		visit(u.Key())
		visit(u.Elem())
	case *types.Signature:
		visit(u.Params())
		visit(u.Results())
	case *types.Tuple:
		for v := range u.Variables() {
			visit(v.Type())
		}
	case *types.Struct:
		for v := range u.Fields() {
			visit(v.Type())
		}
	case *types.Interface:
		for m := range u.Methods() {
			visit(m.Type())
		}
	}
}

// callersNotLoaded says why code that is not loaded can instantiate fn. A
// package's importers can, unless the program that uses it is loaded together
// with every package in between.
func (x *instances) callersNotLoaded(fn *ssa.Function) string {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if fn.Pkg == nil {
		return "the package of " + fn.String() + " is not known"
	}
	pkg := fn.Pkg.Pkg
	if pkg.Name() == "main" {
		return ""
	}
	roots := map[string]bool{}
	for _, p := range x.ctx.Prog.Packages {
		roots[p.PkgPath] = true
	}
	covered, missing := false, ""
	uses, seen := map[*packages.Package]bool{}, map[*packages.Package]bool{}
	var walk func(p *packages.Package) bool
	walk = func(p *packages.Package) bool {
		if seen[p] {
			return uses[p]
		}
		seen[p] = true
		uses[p] = p.PkgPath == pkg.Path()
		for _, imp := range p.Imports {
			uses[p] = walk(imp) || uses[p]
		}
		if uses[p] && !roots[p.PkgPath] {
			missing = p.PkgPath
		}
		return uses[p]
	}
	for _, p := range x.ctx.Prog.Packages {
		if walk(p) && p.Name == "main" {
			covered = true
		}
	}
	switch {
	case missing != "":
		return "package " + missing + " uses " + pkg.Path() + " and is not analysed"
	case !covered:
		return "no program that uses package " + pkg.Path() + " is loaded"
	}
	return ""
}

// loadTests finds the instantiations in the packages as go test builds them.
// A rewrite may be compiled into the tests too.
func (x *instances) loadTests() {
	if x.loaded {
		return
	}
	x.loaded = true
	if x.ctx.Prog.Options.Tests || !hasTestFiles(x.ctx.Prog) {
		return
	}
	opts := x.ctx.Prog.Options
	opts.Tests = true
	prog, err := load.Load(opts)
	if err != nil {
		x.testsErr = err
		return
	}
	x.tests = instancesOf(prog.SSA)
}

func hasTestFiles(prog *load.Program) bool {
	for _, p := range prog.Packages {
		if len(p.GoFiles) == 0 {
			return true
		}
		names, err := filepath.Glob(filepath.Join(filepath.Dir(p.GoFiles[0]), "*_test.go"))
		if _, statErr := os.Stat(filepath.Dir(p.GoFiles[0])); err != nil || statErr != nil || len(names) > 0 {
			return true
		}
	}
	return false
}
