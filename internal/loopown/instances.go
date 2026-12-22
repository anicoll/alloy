package loopown

import (
	"fmt"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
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
	analysed *index // the functions the plans are about
	program  *index // what the loaded packages can run
	tests    *index // what they can run together with their test files
	testsErr error
	loaded   bool
	module   []*packages.Package // every package of the module
	listed   bool
	listErr  error
}

// index lists instantiations by the generic function they come from.
type index struct {
	args map[string]map[string]string // function -> type arguments -> a name to print
	// types is the same for what the source mentions: generic types and
	// functions, with written or inferred type arguments.
	types map[string]map[string]string
	open  string // why the list may not be complete, or ""
}

func newIndex() *index {
	return &index{args: map[string]map[string]string{}, types: map[string]map[string]string{}}
}

func note(m map[string]map[string]string, name, args, print string) {
	if m[name] == nil {
		m[name] = map[string]string{}
	}
	m[name][args] = print
}

// missing names an instantiation of the function around fn that may run and
// was not analysed, or returns nil.
func (x *instances) missing(fn *ssa.Function) *ownership.Blocker {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	block := func(name, detail string) *ownership.Blocker {
		return &ownership.Blocker{Name: name, Source: "loopown.instances", Detail: detail}
	}
	if fn.Origin() == nil {
		if fn.TypeParams().Len() == 0 {
			return nil
		}
		return block(InstantiationNotAnalysed, fn.String()+" was analysed with its type parameters, not with type arguments")
	}
	if _, concrete := argsKey(fn.Prog, fn.TypeArgs()); !concrete {
		return block(InstantiationNotAnalysed, fn.String()+" was analysed with a type parameter of its caller")
	}
	if x.analysed == nil {
		x.analysed = newIndex()
		for _, f := range x.ctx.Graph.Functions {
			x.analysed.function(f)
		}
		x.program = indexOf(x.ctx.Prog)
	}
	if other := x.unknown(fn.Origin(), x.program); other != "" {
		return block(InstantiationNotAnalysed, "no static call reaches "+other+", which runs the same source")
	}
	if why := x.callersNotLoaded(fn.Origin()); why != "" {
		return block(ownership.CallersNotAnalysed, why)
	}
	if x.loadTests(); x.testsErr != nil {
		return block(TestsNotAnalysed, "the test files could not be loaded: "+x.testsErr.Error())
	}
	if x.tests == nil {
		return nil
	}
	if other := x.unknown(fn.Origin(), x.tests); other != "" {
		return block(TestsNotAnalysed, "a test file uses "+other+", which runs the same source")
	}
	return nil
}

// unknown names an instantiation of origin in in that was not analysed.
func (x *instances) unknown(origin *ssa.Function, in *index) string {
	if in.open != "" {
		return "a function that could not be listed (" + in.open + ")"
	}
	name := origin.RelString(nil)
	known := x.analysed.args[name]
	first := ""
	for args, f := range in.args[name] {
		if _, ok := known[args]; !ok && (first == "" || f < first) {
			first = f
		}
	}
	if first != "" {
		return first
	}
	for args, f := range in.types[declared(origin)] {
		ok := false
		for k := range known {
			ok = ok || strings.HasPrefix(k, args) // a method may have type arguments of its own
		}
		if !ok && (first == "" || f < first) {
			first = f
		}
	}
	return first
}

// declared names what has the type parameters of origin: the receiver's type
// for a method, the function itself otherwise.
func declared(origin *ssa.Function) string {
	if recv := origin.Signature.Recv(); recv != nil {
		t := types.Unalias(recv.Type())
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if n, ok := t.(*types.Named); ok {
			return objectName(n.Origin().Obj())
		}
	}
	return objectName(origin.Object())
}

func objectName(o types.Object) string {
	if o == nil || o.Pkg() == nil {
		return ""
	}
	return o.Pkg().Path() + "." + o.Name()
}

// indexOf lists every instantiation that the root packages of p can run. There
// are three sources, because a missed one changes a program without a word:
// the code that can run (flow.Runnable), what go/ssa reaches from the types it
// puts into interfaces, and the instantiations the type checker recorded in
// the source. A package that is not a root has no body here, but it can only
// run instantiations that a root mentions: to name another it must import the
// generic function's package (see callersNotLoaded).
func indexOf(p *load.Program) *index {
	x := newIndex()
	run := flow.Runnable(p)
	x.open = run.Open
	for _, fn := range run.Functions {
		x.function(fn)
	}
	for fn := range ssautil.AllFunctions(p.SSA) {
		x.function(fn)
	}
	for _, pkg := range p.Packages {
		for id, inst := range pkg.TypesInfo.Instances {
			args, concrete := argsKey(p.SSA, slices.Collect(inst.TypeArgs.Types()))
			if o := pkg.TypesInfo.Uses[id]; o != nil && concrete {
				note(x.types, objectName(o), args, types.TypeString(inst.Type, nil))
			}
		}
	}
	return x
}

func (x *index) function(fn *ssa.Function) {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	o := fn.Origin()
	if o == nil {
		return
	}
	// A type parameter among the arguments is a mention in generic code,
	// which never runs as such.
	if args, concrete := argsKey(fn.Prog, fn.TypeArgs()); concrete {
		note(x.args, o.RelString(nil), args, fn.String())
	}
}

// argsKey names type arguments so that two lists with one key are the same
// types, also in two loads of one program. It returns false if one of them
// mentions a type parameter.
func argsKey(prog *ssa.Program, ts []types.Type) (string, bool) {
	var key strings.Builder
	for _, t := range ts {
		if flow.Parameterised(t) {
			return "", false
		}
		key.WriteString(ownership.TypeKey(t))
		// What TypeKey leaves out.
		visitTypes(t, map[types.Type]bool{}, func(t types.Type) {
			switch t := t.(type) {
			case *types.Struct:
				for i := range t.NumFields() {
					if tag := t.Tag(i); tag != "" {
						fmt.Fprintf(&key, "%d%q", i, tag)
					}
				}
			case *types.Named:
				// Two functions may each declare a type of this name. The
				// position is the real one: a //line directive could give both
				// the same.
				if obj := t.Obj(); obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() {
					key.WriteString("@" + prog.Fset.PositionFor(obj.Pos(), false).String())
				}
			}
		})
		key.WriteString(";")
	}
	return key.String(), true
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

// callersNotLoaded says why code that is not loaded can instantiate origin.
// Whatever imports its package can, directly or through a package in between,
// so all of these must be loaded: those that the loaded packages lead to, and
// those of the module, because the rewritten source is built into every program
// of the module, not only into the ones that were loaded.
func (x *instances) callersNotLoaded(origin *ssa.Function) string {
	if origin.Pkg == nil {
		return "the package of " + origin.String() + " is not known"
	}
	pkg := origin.Pkg.Pkg
	if pkg.Name() == "main" {
		return "" // nothing but its own tests can import it
	}
	roots := map[string]bool{}
	covered := false
	for _, p := range x.ctx.Prog.Packages {
		roots[p.PkgPath] = true
	}
	if missing := importer(x.ctx.Prog.Packages, pkg.Path(), roots, func(p *packages.Package) { covered = covered || p.Name == "main" }); missing != "" {
		return "package " + missing + " uses " + pkg.Path() + " and is not analysed"
	}
	if !covered {
		return "no program that uses package " + pkg.Path() + " is loaded"
	}
	if !x.listed {
		x.listed = true
		x.module, x.listErr = load.ListModule(x.ctx.Prog.Options)
	}
	module, err := x.module, x.listErr
	if err == nil && !slices.ContainsFunc(module, func(p *packages.Package) bool { return p.PkgPath == pkg.Path() }) {
		err = fmt.Errorf("it belongs to another module")
	}
	if err != nil {
		return "the packages that use " + pkg.Path() + " could not be listed: " + err.Error()
	}
	if missing := importer(module, pkg.Path(), roots, func(*packages.Package) {}); missing != "" {
		return "package " + missing + " of the module uses " + pkg.Path() + " and is not analysed"
	}
	return ""
}

// importer returns a package among those reachable from pkgs that uses the
// package path, directly or not, and is not a root. It calls user for each of
// pkgs that does. The test files of a root are not its concern (loadTests).
func importer(pkgs []*packages.Package, path string, roots map[string]bool, user func(*packages.Package)) string {
	missing := ""
	uses, seen := map[*packages.Package]bool{}, map[*packages.Package]bool{}
	var walk func(p *packages.Package) bool
	walk = func(p *packages.Package) bool {
		if seen[p] {
			return uses[p]
		}
		seen[p] = true
		uses[p] = p.PkgPath == path
		for _, imp := range p.Imports {
			uses[p] = walk(imp) || uses[p]
		}
		of := p.PkgPath
		if p.ForTest != "" && p.PkgPath == p.ForTest+"_test" {
			of = p.ForTest
		} else if p.Name == "main" && strings.HasSuffix(p.PkgPath, ".test") {
			of = strings.TrimSuffix(p.PkgPath, ".test")
		}
		if uses[p] && !roots[of] && (missing == "" || of < missing) {
			missing = of
		}
		return uses[p]
	}
	for _, p := range pkgs {
		if walk(p) {
			user(p)
		}
	}
	return missing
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
	x.tests = indexOf(prog)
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
