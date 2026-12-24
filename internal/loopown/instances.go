package loopown

import (
	"fmt"
	"go/types"
	"iter"
	"maps"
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
}

// index lists instantiations by the generic function they come from.
type index struct {
	of   map[*ssa.Function]map[*ssa.Function]bool // the instances themselves, for one load
	args map[string]map[string]string             // function -> type arguments -> a name to print
	// types is the same for what the source mentions: generic types and
	// functions, with written or inferred type arguments.
	types map[string]map[string]string
	open  string // why the list may not be complete, or ""
	local owners
}

func newIndex() *index {
	return &index{of: map[*ssa.Function]map[*ssa.Function]bool{}, args: map[string]map[string]string{}, types: map[string]map[string]string{}}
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
	if _, concrete := owners(nil).argsKey(fn.Prog, fn.TypeArgs()); !concrete {
		return block(InstantiationNotAnalysed, fn.String()+" was analysed with a type parameter of its caller")
	}
	if x.analysed == nil {
		x.analysed = newIndex()
		x.analysed.local = localTypes(slices.Values(x.ctx.Graph.Functions))
		for _, f := range x.ctx.Graph.Functions {
			// A report also covers the others, but no plan of a rewrite does.
			if x.ctx.Graph.StaticallyReached(f) {
				x.analysed.function(f)
			}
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
	if in != x.tests { // the same load: compare the functions themselves
		for f := range in.of[origin] {
			if s := f.String(); !x.analysed.of[origin][f] && (first == "" || s < first) {
				first = s
			}
		}
	}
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
	all := ssautil.AllFunctions(p.SSA)
	for _, fn := range run.Functions {
		all[fn] = true
	}
	x.local = localTypes(maps.Keys(all))
	for fn := range all {
		x.function(fn)
	}
	for _, pkg := range p.Packages {
		for id, inst := range pkg.TypesInfo.Instances {
			args, concrete := x.local.argsKey(p.SSA, slices.Collect(inst.TypeArgs.Types()))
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
	if args, concrete := x.local.argsKey(fn.Prog, fn.TypeArgs()); concrete {
		note(x.args, o.RelString(nil), args, fn.String())
		if x.of[o] == nil {
			x.of[o] = map[*ssa.Function]bool{}
		}
		x.of[o][fn] = true
	}
}

// owners says which instance of a generic function declares a local type.
// go/ssa makes a new type for every instance, with the name and the position of
// the one in the source and no way back to the type arguments. Two of them are
// different types, even if they are defined alike: a type switch or
// reflect.TypeFor tells them apart.
type owners map[*types.Named]*ssa.Function

// localTypes finds the owners among fns: the instance whose source the type is
// declared in, and whose body mentions it.
func localTypes(fns iter.Seq[*ssa.Function]) owners {
	out := owners{}
	for fn := range fns {
		top := fn
		for top.Parent() != nil {
			top = top.Parent()
		}
		if top.Origin() == nil || top.Syntax() == nil {
			continue
		}
		from, to := top.Syntax().Pos(), top.Syntax().End()
		seen := map[types.Type]bool{}
		var add func(t types.Type)
		add = func(t types.Type) {
			n, ok := t.(*types.Named)
			if !ok || !isLocal(n) {
				return
			}
			if n = n.Origin(); from <= n.Obj().Pos() && n.Obj().Pos() < to {
				out[n] = top
			}
			visitTypes(t.Underlying(), seen, add)
		}
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if v, ok := ins.(ssa.Value); ok {
					visitTypes(v.Type(), seen, add)
				}
				for _, op := range ins.Operands(nil) {
					if *op == nil {
						continue
					}
					visitTypes((*op).Type(), seen, add)
					if f, ok := (*op).(*ssa.Function); ok {
						for _, a := range f.TypeArgs() {
							visitTypes(a, seen, add)
						}
					}
				}
			}
		}
	}
	return out
}

func isLocal(n *types.Named) bool {
	obj := n.Obj()
	return obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope()
}

// inGeneric reports whether the source declares obj inside a generic function.
func inGeneric(obj types.Object) bool {
	for sc := obj.Parent(); sc != nil && sc != obj.Pkg().Scope(); sc = sc.Parent() {
		for _, name := range sc.Names() {
			if tn, ok := sc.Lookup(name).(*types.TypeName); ok {
				if _, ok := types.Unalias(tn.Type()).(*types.TypeParam); ok {
					return true
				}
			}
		}
	}
	return false
}

// argsKey names type arguments so that two lists with one key are the same
// types, also in two loads of one program. It returns false if one of them
// mentions a type parameter, or a local type of a generic function that no
// instance has made its own: neither ever runs as such.
func (o owners) argsKey(prog *ssa.Program, ts []types.Type) (string, bool) {
	var key strings.Builder
	concrete := true
	for _, t := range ts {
		if flow.Parameterised(t) {
			return "", false
		}
		key.WriteString(ownership.TypeKey(t))
		// What TypeKey leaves out.
		seen := map[types.Type]bool{}
		var add func(t types.Type)
		add = func(t types.Type) {
			switch t := t.(type) {
			case *types.Struct:
				for i := range t.NumFields() {
					if tag := t.Tag(i); tag != "" {
						fmt.Fprintf(&key, "%d%q", i, tag)
					}
				}
			case *types.Named:
				// Two functions may each declare a type of this name, and so may
				// two instances of one function. The position is the real one: a
				// //line directive could give both the same.
				if obj := t.Obj(); isLocal(t) {
					key.WriteString("@" + prog.Fset.PositionFor(obj.Pos(), false).String() + "=" + ownership.TypeKey(t.Underlying()))
					switch owner := o[t.Origin()]; {
					case owner != nil:
						args, ok := o.argsKey(prog, owner.TypeArgs())
						concrete = concrete && ok
						key.WriteString("in[" + args + "]")
					case obj.Parent() != nil:
						concrete = concrete && !inGeneric(obj)
					case o != nil:
						// Made by go/ssa for an instance that was not seen: like no other.
						fmt.Fprintf(&key, "in %p", t)
					}
					visitTypes(t.Underlying(), seen, add)
				}
			}
		}
		visitTypes(t, seen, add)
		key.WriteString(";")
	}
	return key.String(), concrete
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
	prog := x.ctx.Prog
	covered := false
	if missing := prog.UserAmong(prog.Packages, pkg.Path(), func(p *packages.Package) { covered = covered || p.Name == "main" }); missing != "" {
		return "package " + missing + " uses " + pkg.Path() + " and is not analysed"
	}
	if !covered {
		return "no program that uses package " + pkg.Path() + " is loaded"
	}
	missing, err := prog.UnloadedUser(pkg.Path())
	if err != nil {
		return "the packages that use " + pkg.Path() + " could not be listed: " + err.Error()
	}
	if missing != "" {
		return "package " + missing + " of the module uses " + pkg.Path() + " and is not analysed"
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
	if x.ctx.Prog.Options.Tests || !x.ctx.Prog.HasTestFiles() {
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
