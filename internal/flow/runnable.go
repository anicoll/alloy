package flow

import (
	"fmt"
	"go/types"
	"maps"
	"slices"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/anicoll/alloy/internal/load"
)

// maxRunnableTypes bounds the types whose methods Runnable lists.
const maxRunnableTypes = 100000

// RunnableSet is the code of the loaded packages.
type RunnableSet struct {
	// Functions is every function with a body that the program can run:
	// declared functions and methods, every instance of a generic function or
	// type that some function mentions, and the closures, bound methods and
	// thunks that those refer to.
	Functions []*ssa.Function
	// Generic is the bodies, with free type parameters, of generic functions
	// and methods of which Functions has no instance.
	Generic []*ssa.Function
	// Bodyless is the functions and methods the packages declare without a Go
	// body.
	Bodyless []*ssa.Function
	// Open says why Functions may not be complete, or is "".
	Open string
}

// Runnable lists the code of the root packages without looking for calls.
//
// A function can run only if something names it or if it is in the method set
// of a type. So this is a fixed point: every declared function runs; what the
// body of a running function refers to runs; and so do the methods of every
// type that such a body, a signature or a declaration mentions. It makes no
// difference how a method is called: through an interface, by reflection, by a
// generic function of another package, or not at all.
//
// The wrappers that go/ssa makes for promoted methods and for pointers to
// value receivers are not listed: each only calls a method that is.
func Runnable(p *load.Program) *RunnableSet {
	r := &runnable{prog: p.SSA, out: &RunnableSet{}, mine: map[string]bool{}, seen: map[*ssa.Function]bool{}, visited: map[*ssa.Function]bool{}, types: new(typeutil.Map)}
	for _, rp := range p.Roots {
		if rp != nil {
			r.mine[rp.Pkg.Path()] = true
		}
	}
	for _, rp := range p.Roots {
		if rp == nil {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(rp.Members)) {
			switch m := rp.Members[name].(type) {
			case *ssa.Function:
				r.add(m)
			case *ssa.Global:
				r.typ(m.Type())
			case *ssa.Type:
				r.typ(m.Type())
				if n, ok := types.Unalias(m.Type()).(*types.Named); ok && n.Obj() == m.Object() {
					for f := range n.Methods() {
						r.add(r.prog.FuncValue(f))
					}
				}
			}
		}
	}
	// An independent source: what go/ssa itself put into interfaces.
	for _, t := range r.prog.RuntimeTypes() {
		r.typ(t)
	}
	for i := 0; i < len(r.out.Functions); i++ {
		r.body(r.out.Functions[i])
	}
	instance := map[*ssa.Function]bool{}
	for _, fn := range r.out.Functions {
		instance[fn.Origin()] = true
	}
	// What a generic function names it needs with any type arguments.
	for i := 0; i < len(r.generic); i++ {
		if fn := r.generic[i]; !instance[fn] {
			r.out.Generic = append(r.out.Generic, fn)
			r.body(fn)
		}
	}
	for i := 0; i < len(r.out.Functions); i++ {
		r.body(r.out.Functions[i])
	}
	return r.out
}

type runnable struct {
	prog    *ssa.Program
	out     *RunnableSet
	mine    map[string]bool // the root packages
	seen    map[*ssa.Function]bool
	visited map[*ssa.Function]bool
	generic []*ssa.Function
	types   *typeutil.Map
}

func (r *runnable) add(fn *ssa.Function) {
	if fn == nil || r.seen[fn] {
		return
	}
	r.seen[fn] = true
	own := r.mine[declaringPkg(fn)]
	switch {
	case fn.Blocks == nil:
		if own && fn.Synthetic == "" {
			r.out.Bodyless = append(r.out.Bodyless, fn)
		}
	case !own && fn.Synthetic == "":
		// A dependency that was loaded with its bodies.
	case fn.TypeParams() != nil && fn.Origin() == nil:
		r.generic = append(r.generic, fn)
	default:
		r.out.Functions = append(r.out.Functions, fn)
	}
}

// body adds what fn refers to.
func (r *runnable) body(fn *ssa.Function) {
	if r.visited[fn] {
		return
	}
	r.visited[fn] = true
	r.typ(fn.Signature)
	for _, a := range fn.AnonFuncs {
		r.add(a)
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if v, ok := ins.(ssa.Value); ok {
				r.typ(v.Type())
			}
			for _, op := range ins.Operands(nil) {
				if *op == nil {
					continue
				}
				r.typ((*op).Type())
				if f, ok := (*op).(*ssa.Function); ok {
					for _, t := range f.TypeArgs() {
						r.typ(t)
					}
					// Inside a generic body: not an instance, but a use of one.
					if !slices.ContainsFunc(f.TypeArgs(), Parameterised) && (f.Synthetic == "" || !Parameterised(f.Signature)) {
						r.add(f)
					}
				}
			}
		}
	}
}

// typ adds the methods of t and of every type that t is made of.
func (r *runnable) typ(t types.Type) {
	t = types.Unalias(t)
	if r.types.Len() > maxRunnableTypes {
		r.out.Open = fmt.Sprintf("more than %d types: not every method is listed", maxRunnableTypes)
		return
	}
	if r.types.Set(t, true) != nil {
		return
	}
	if n, ok := t.(*types.Named); ok {
		for a := range n.TypeArgs().Types() {
			r.typ(a)
		}
		if p := n.Obj().Pkg(); p == nil || !r.mine[p.Path()] {
			return // it can only lead back here through its type arguments
		}
		r.methods(n)
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		r.typ(u.Elem())
	case *types.Slice:
		r.typ(u.Elem())
	case *types.Array:
		r.typ(u.Elem())
	case *types.Chan:
		r.typ(u.Elem())
	case *types.Map:
		r.typ(u.Key())
		r.typ(u.Elem())
	case *types.Signature:
		r.typ(u.Params())
		r.typ(u.Results())
	case *types.Tuple:
		for v := range u.Variables() {
			r.typ(v.Type())
		}
	case *types.Struct:
		for f := range u.Fields() {
			r.typ(f.Type())
		}
	case *types.Interface:
		for m := range u.Methods() {
			r.typ(m.Type())
		}
		for e := range u.EmbeddedTypes() {
			if x, ok := e.(*types.Union); ok {
				for term := range x.Terms() {
					r.typ(term.Type())
				}
			} else {
				r.typ(e)
			}
		}
	}
}

// methods adds the methods that n itself declares.
func (r *runnable) methods(n *types.Named) {
	if types.IsInterface(n) || Parameterised(n) {
		return // Generic has the bodies
	}
	for _, t := range []types.Type{n, types.NewPointer(n)} {
		for sel := range r.prog.MethodSets.MethodSet(t).Methods() {
			m := sel.Obj().(*types.Func)
			_, byPointer := types.Unalias(m.Signature().Recv().Type()).(*types.Pointer)
			if len(sel.Index()) != 1 || byPointer != (t != types.Type(n)) || m.Signature().TypeParams().Len() > 0 {
				continue // promoted, a wrapper, or generic itself
			}
			fn := r.prog.MethodValue(sel)
			if fn == nil {
				r.out.Open = "method " + m.FullName() + " has no function"
				continue
			}
			r.add(fn)
		}
	}
}

func declaringPkg(fn *ssa.Function) string {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	return pkgOf(fn)
}

// Parameterised reports whether t mentions a type parameter.
func Parameterised(t types.Type) bool { return parameterised(t, map[types.Type]bool{}) }

func parameterised(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	is := func(x types.Type) bool { return parameterised(x, seen) }
	switch t := t.(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		if t.TypeParams().Len() > 0 && t.TypeArgs().Len() == 0 {
			return true
		}
		for a := range t.TypeArgs().Types() {
			if is(a) {
				return true
			}
		}
		// A type declared inside a generic function has no type arguments of
		// its own, but its definition may mention theirs.
		if o := t.Obj(); o.Pkg() != nil && o.Parent() != o.Pkg().Scope() {
			return is(t.Underlying())
		}
	case *types.Pointer:
		return is(t.Elem())
	case *types.Slice:
		return is(t.Elem())
	case *types.Array:
		return is(t.Elem())
	case *types.Chan:
		return is(t.Elem())
	case *types.Map:
		return is(t.Key()) || is(t.Elem())
	case *types.Signature:
		return is(t.Params()) || is(t.Results())
	case *types.Tuple:
		for v := range t.Variables() {
			if is(v.Type()) {
				return true
			}
		}
	case *types.Struct:
		for f := range t.Fields() {
			if is(f.Type()) {
				return true
			}
		}
	case *types.Interface:
		for m := range t.Methods() {
			if is(m.Type()) {
				return true
			}
		}
		for e := range t.EmbeddedTypes() {
			if is(e) {
				return true
			}
		}
	case *types.Union:
		for term := range t.Terms() {
			if is(term.Type()) {
				return true
			}
		}
	}
	return false
}
