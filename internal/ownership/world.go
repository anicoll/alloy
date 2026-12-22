package ownership

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// world is the code that can touch a container: what the analyses follow, and
// what they do not.
type world struct {
	analysed map[*ssa.Function]bool
	// fns is every function with a body: the analysed ones first, then those
	// declared in a loaded package that nothing analysed reaches.
	fns []*ssa.Function
	// generic is the bodies of generic functions that the program has no
	// instance of. They do not run in it.
	generic []*ssa.Function
	// open says why fns may lack a function, or is "".
	open string
	// linked is a go:linkname directive that gives a variable or a function
	// body of a loaded package a second name, and where it is.
	linked, linkedAt string
	// opaque names, by package path, a declared function without a body
	// (assembly, linkname), which may read any package variable.
	opaque map[string]string
}

func (s *Set) theWorld() *world {
	if s.world != nil {
		return s.world
	}
	w := &world{analysed: map[*ssa.Function]bool{}, opaque: map[string]string{}}
	seen := map[*ssa.Function]bool{}
	add := func(fn *ssa.Function) {
		if fn != nil && !seen[fn] && fn.Blocks != nil && (fn.TypeParams() == nil || fn.Origin() != nil) {
			seen[fn] = true
			w.fns = append(w.fns, fn)
		}
	}
	for _, fn := range Reachable(s.g) {
		w.analysed[fn] = true
		add(fn)
	}
	r := flow.Runnable(s.g.Prog)
	w.generic, w.open = r.Generic, r.Open
	w.linked, w.linkedAt = linkname(s.g.Prog)
	for _, fn := range r.Functions {
		add(fn)
	}
	for _, fn := range r.Bodyless {
		w.opaque[pkgOf(fn).Path()] = fn.String()
	}
	for i := 0; i < len(w.fns); i++ {
		for _, fn := range referenced(w.fns[i]) {
			add(fn)
		}
	}
	s.world = w
	return w
}

// linkname finds a go:linkname directive about something that has memory or a
// body here. Other code reaches it by a name that nothing in the program ties
// to this one. A function without a body is not one of them: calling it is a
// call into code that is not loaded.
func linkname(prog *load.Program) (directive, at string) {
	for _, p := range prog.Packages {
		bodyless := map[string]bool{}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Body == nil {
					bodyless[fd.Name.Name] = true
				}
			}
		}
		for _, f := range p.Syntax {
			for _, g := range f.Comments {
				for _, c := range g.List {
					words := strings.Fields(c.Text)
					if len(words) > 1 && words[0] == "//go:linkname" && !bodyless[words[1]] {
						return c.Text, p.Fset.Position(c.Pos()).String()
					}
				}
			}
		}
	}
	return "", ""
}

// referenced lists the functions fn calls, takes the value of, or encloses.
func referenced(fn *ssa.Function) []*ssa.Function {
	out := slices.Clone(fn.AnonFuncs)
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if cc, ok := ins.(ssa.CallInstruction); ok {
				out = append(out, cc.Common().StaticCallee())
			}
			for _, op := range ins.Operands(nil) {
				if *op != nil {
					out = append(out, FuncValue(*op))
				}
			}
		}
	}
	return out
}

// Reachable extends the flow graph's functions with the same-package
// functions reached through function values and the bodies of wrappers
// ($bound, $thunk), so readers started via wg.Go(c.Loop) are scanned.
func Reachable(g *flow.Graph) []*ssa.Function {
	fns := slices.Clone(g.Functions)
	known := map[*ssa.Function]bool{}
	pkgs := map[*ssa.Package]bool{}
	for _, fn := range fns {
		known[fn] = true
		if fn.Pkg != nil {
			pkgs[fn.Pkg] = true
		}
	}
	var visit func(f *ssa.Function)
	add := func(f *ssa.Function) {
		if f == nil || known[f] || f.Blocks == nil {
			return
		}
		if f.Synthetic == "" && (f.Pkg == nil || !pkgs[f.Pkg]) {
			return
		}
		if f.TypeParams() != nil && f.Origin() == nil {
			return
		}
		known[f] = true
		fns = append(fns, f)
		visit(f)
	}
	visit = func(f *ssa.Function) {
		for _, x := range referenced(f) {
			add(x)
		}
	}
	for _, fn := range g.Functions {
		visit(fn)
	}
	return fns
}

// FuncValue returns the function behind a closure or function value.
func FuncValue(v ssa.Value) *ssa.Function {
	switch x := v.(type) {
	case *ssa.MakeClosure:
		f, _ := x.Fn.(*ssa.Function)
		return f
	case *ssa.Function:
		return x
	}
	return nil
}

// Functions lists every function with a body that the loaded program can run.
func (s *Set) Functions() []*ssa.Function { return s.theWorld().fns }

// CallersNotLoaded says that code outside the loaded program calls the
// functions that use the container of store, or "". It may pass in a function
// that comes back and replaces a slot, or call from two goroutines.
func (s *Set) CallersNotLoaded(store ssa.Instruction) string {
	h := &holderTrace{s: s, holdsT: map[types.Type]bool{}}
	st, ok := store.(*ssa.Store)
	if !ok || !h.identify(st) {
		return ""
	}
	if covered, _ := h.importers(); covered {
		return ""
	}
	return "the callers of package " + h.pkg.Path() + " are not loaded"
}

// openTo says why code that is not loaded can reach the container, or "".
// Only the container's own package names an unexported field, but any code
// that can name a value of the struct can copy it.
func (h *holderTrace) openTo() string {
	if f := h.s.theWorld().opaque[h.pkg.Path()]; f != "" {
		return "function " + f + " has no Go body"
	}
	covered, missing := h.importers()
	if missing != "" {
		return "package " + missing + " uses it and is not analysed"
	}
	if !covered && h.exposed() {
		return "package " + h.pkg.Path() + " exposes it and no program that imports it is loaded"
	}
	return ""
}

// importers looks at the packages that lead to the container's. covered says
// that a program which uses it is loaded; missing names a package in between
// that is not analysed.
func (h *holderTrace) importers() (covered bool, missing string) {
	prog := h.s.g.Prog
	loaded := map[string]bool{}
	for _, rp := range prog.Roots {
		if rp != nil {
			loaded[rp.Pkg.Path()] = true
		}
	}
	// Every package between the container and the programs that use it must
	// be analysed: a package can copy a value without importing its type.
	covered = h.s.ClosedWorld || h.pkg.Name() == "main"
	uses := map[*packages.Package]bool{}
	seen := map[*packages.Package]bool{}
	var walk func(p *packages.Package) bool
	walk = func(p *packages.Package) bool {
		if seen[p] {
			return uses[p]
		}
		seen[p] = true
		uses[p] = p.PkgPath == h.pkg.Path()
		for _, imp := range p.Imports {
			uses[p] = walk(imp) || uses[p]
		}
		if uses[p] && !loaded[p.PkgPath] {
			missing = p.PkgPath
		}
		return uses[p]
	}
	for _, p := range prog.Packages {
		if walk(p) && p.Name == "main" {
			covered = true
		}
	}
	return covered, missing
}

// exposed reports whether code outside the package can name a value that
// holds the container.
func (h *holderTrace) exposed() bool {
	if h.global != nil {
		return h.global.Object() == nil || h.global.Object().Exported()
	}
	seen := map[types.Type]bool{}
	var visit func(t types.Type) bool
	object := func(o types.Object) bool { return o.Exported() && visit(o.Type()) }
	visit = func(t types.Type) bool {
		t = types.Unalias(t)
		if seen[t] {
			return false
		}
		seen[t] = true
		if h.holds(t) {
			return true
		}
		if n, ok := t.(*types.Named); ok {
			for m := range n.Methods() {
				if object(m) {
					return true
				}
			}
			for a := range n.TypeArgs().Types() {
				if visit(a) {
					return true
				}
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			return visit(u.Elem())
		case *types.Slice:
			return visit(u.Elem())
		case *types.Array:
			return visit(u.Elem())
		case *types.Chan:
			return visit(u.Elem())
		case *types.Map:
			return visit(u.Key()) || visit(u.Elem())
		case *types.Signature:
			return visit(u.Params()) || visit(u.Results())
		case *types.Tuple:
			for v := range u.Variables() {
				if visit(v.Type()) {
					return true
				}
			}
		case *types.Interface:
			for m := range u.Methods() {
				if visit(m.Type()) {
					return true
				}
			}
		case *types.Struct:
			// An embedded field's exported members are promoted.
			for f := range u.Fields() {
				if (f.Exported() || f.Embedded()) && visit(f.Type()) {
					return true
				}
			}
		}
		return false
	}
	scope := h.pkg.Scope()
	for _, name := range scope.Names() {
		if object(scope.Lookup(name)) {
			return true
		}
	}
	return false
}
