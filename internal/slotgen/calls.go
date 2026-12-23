package slotgen

import (
	gotypes "go/types"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/anicoll/alloy/internal/ownership"
)

// callGraph answers which calls may run a function, through any depth of
// calls, recursion, deferred calls, function values, interfaces and code that is
// not loaded.
//
// A node is a function or one of the names below. Code outside the loaded
// program ("external") can run every function value that was handed to anything
// but a callee that only calls it, and every exported method of a type that was
// put into an interface. A call of a function value may run every such value of
// the same type, or external code that wraps one; a call through an interface
// every method of that name, or external code.
type callGraph struct {
	prog *ssa.Program
	fns  []*ssa.Function

	succs  map[any][]any
	preds  map[any][]any
	taken  map[string][]any // function values by signature
	leaked []any
	byName map[string][]any // methods of types put into an interface
	seen   map[any]bool
	starts []start // what a go statement or external code runs, and where
	onOwn  map[*ssa.Function]string
	mine   map[string]bool // the packages of fns
}

type start struct {
	node any
	at   string
}

const (
	external = "external"
	// anything is assembly or linkname code of an analysed package, which can
	// name any function.
	anything = "anything"
)

// maxBoxedTypes bounds the types whose methods are listed. Past it external code
// may run anything.
const maxBoxedTypes = 20000

type (
	dynamic string // a call of a function value of this type
	invoked string // a call of the method of this name
)

func newCallGraph(prog *ssa.Program, set *ownership.Set) *callGraph {
	g := &callGraph{
		prog: prog, fns: set.Functions(), succs: map[any][]any{}, preds: map[any][]any{}, taken: map[string][]any{},
		byName: map[string][]any{}, seen: map[any]bool{}, mine: map[string]bool{},
	}
	for _, fn := range g.fns {
		if p := pkgPath(fn); p != "" {
			g.mine[p] = true
		}
	}
	var exported []any
	types := new(typeutil.Map)
	for _, fn := range g.fns {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				g.values(ins)
				if mi, ok := ins.(*ssa.MakeInterface); ok {
					g.boxed(mi.X.Type(), types, &exported)
				}
				for _, op := range ins.Operands(nil) {
					// The body of another package's generic function is not
					// here; it may call the methods of its type arguments.
					if f, ok := (*op).(*ssa.Function); ok && f.Blocks == nil {
						for _, t := range f.TypeArgs() {
							g.boxed(t, types, &exported)
						}
					}
				}
			}
		}
	}
	for _, n := range append(g.leaked, exported...) {
		g.edge(external, n)
		g.starts = append(g.starts, start{n, set.Near(n.(*ssa.Function).Blocks[0].Instrs[0])})
	}
	for _, fn := range g.fns {
		g.edge(anything, fn)
		g.visit(fn)
	}
	g.visit(external)
	for _, fn := range g.fns {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if s, ok := ins.(*ssa.Go); ok && g.target(s.Common()) != nil {
					g.visit(g.target(s.Common()))
					g.starts = append(g.starts, start{g.target(s.Common()), set.Near(s)})
				}
			}
		}
	}
	return g
}

func pkgPath(fn *ssa.Function) string {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if fn.Pkg == nil {
		return ""
	}
	return fn.Pkg.Pkg.Path()
}

func (g *callGraph) edge(from, to any) {
	g.succs[from] = append(g.succs[from], to)
	g.preds[to] = append(g.preds[to], from)
}

// visit adds the calls that fn makes.
func (g *callGraph) visit(n any) {
	if n == nil || g.seen[n] {
		return
	}
	g.seen[n] = true
	switch x := n.(type) {
	case *ssa.Function:
		for _, b := range x.Blocks {
			for _, ins := range b.Instrs {
				if c, ok := ins.(ssa.CallInstruction); ok {
					if t := g.target(c.Common()); t != nil {
						g.edge(x, t)
						g.visit(t)
					}
				}
			}
		}
		return
	case dynamic:
		for _, f := range g.taken[string(x)] {
			g.edge(x, f)
		}
		g.edge(x, external)
	case invoked:
		for _, f := range g.byName[string(x)] {
			g.edge(x, f)
		}
		g.edge(x, external)
	}
	for _, s := range g.succs[n] {
		g.visit(s)
	}
}

// target is the node that a call runs, nil for a builtin.
func (g *callGraph) target(c *ssa.CallCommon) any {
	if c.IsInvoke() {
		return invoked(c.Method.Name())
	}
	if _, ok := c.Value.(*ssa.Builtin); ok {
		return nil
	}
	f := c.StaticCallee()
	switch {
	case f == nil:
		return dynamic(ownership.TypeKey(c.Signature()))
	case f.Blocks != nil:
		return f
	case g.mine[pkgPath(f)] && f.TypeParams() == nil:
		return anything
	}
	return external
}

// values records the functions that ins uses as values.
func (g *callGraph) values(ins ssa.Instruction) {
	if mc, ok := ins.(*ssa.MakeClosure); ok {
		for _, b := range mc.Bindings {
			g.take(b, true)
		}
		return // the closure counts where it is used
	}
	c, isCall := ins.(ssa.CallInstruction)
	if !isCall {
		if _, dbg := ins.(*ssa.DebugRef); dbg {
			return
		}
		for _, op := range ins.Operands(nil) {
			if *op != nil {
				g.take(*op, true)
			}
		}
		return
	}
	com := c.Common()
	callee := com.StaticCallee()
	_, isGo := ins.(*ssa.Go)
	for i, a := range com.Args {
		only := !isGo && callee != nil && callee.Blocks != nil && len(callee.Params) == len(com.Args) && onlyCalled(callee.Params[i])
		g.take(a, !only)
	}
}

func (g *callGraph) take(v ssa.Value, leaks bool) {
	f := ownership.FuncValue(v)
	if f == nil || f.Blocks == nil {
		return
	}
	key := ownership.TypeKey(gotypes.NewSignatureType(nil, nil, nil, f.Signature.Params(), f.Signature.Results(), f.Signature.Variadic()))
	g.taken[key] = append(g.taken[key], f)
	if leaks {
		g.leaked = append(g.leaked, f)
	}
}

// boxed records the methods of t and of every type that reflection reaches from
// a value of it.
func (g *callGraph) boxed(t gotypes.Type, seen *typeutil.Map, exported *[]any) {
	t = gotypes.Unalias(t)
	if seen.Len() > maxBoxedTypes {
		if len(g.succs[external]) == 0 {
			g.edge(external, anything)
		}
		return
	}
	// Two functions may each declare a type of one name, so identity counts.
	if seen.Set(t, true) != nil {
		return
	}
	all := func(tt *gotypes.Tuple) {
		for v := range tt.Variables() {
			g.boxed(v.Type(), seen, exported)
		}
	}
	named, isNamed := t.(*gotypes.Named)
	if isNamed {
		for a := range named.TypeArgs().Types() {
			g.boxed(a, seen, exported)
		}
		if p := named.Obj().Pkg(); p == nil || !g.mine[p.Path()] {
			return // nothing of the program inside but its type arguments
		}
	}
	_, isStruct := t.Underlying().(*gotypes.Struct)
	if _, iface := t.Underlying().(*gotypes.Interface); !iface && (isNamed || isStruct) {
		ms := g.prog.MethodSets.MethodSet(gotypes.NewPointer(t))
		for i := range ms.Len() {
			sel := ms.At(i)
			fn := g.prog.MethodValue(sel)
			if fn == nil {
				continue // generic: not in any interface
			}
			if fn.Blocks == nil {
				// Assembly, or another package's method, promoted.
				if g.mine[pkgPath(fn)] {
					g.edge(external, anything)
				}
				continue
			}
			g.byName[sel.Obj().Name()] = append(g.byName[sel.Obj().Name()], fn)
			if sel.Obj().Exported() {
				*exported = append(*exported, fn)
			}
			all(fn.Signature.Params())
			all(fn.Signature.Results())
		}
	}
	switch u := t.Underlying().(type) {
	case *gotypes.Pointer:
		g.boxed(u.Elem(), seen, exported)
	case *gotypes.Slice:
		g.boxed(u.Elem(), seen, exported)
	case *gotypes.Array:
		g.boxed(u.Elem(), seen, exported)
	case *gotypes.Chan:
		g.boxed(u.Elem(), seen, exported)
	case *gotypes.Map:
		g.boxed(u.Key(), seen, exported)
		g.boxed(u.Elem(), seen, exported)
	case *gotypes.Signature:
		all(u.Params())
		all(u.Results())
	case *gotypes.Struct:
		for f := range u.Fields() {
			g.boxed(f.Type(), seen, exported)
		}
	}
}

// reach is the set of nodes from which a function can be run.
type reach struct{ known, any map[any]bool }

// code names what a call of node n means for the function: "" when it cannot
// run it, one name when calls that are all in sight lead there, and another when
// it depends on a function value, an interface or code that is not loaded.
func (r *reach) code(n any) string {
	switch {
	case n == nil || !r.any[n]:
		return ""
	case r.known[n]:
		return SurvivingReader
	}
	return ReplacementUnknown
}

func (g *callGraph) reaching(fn *ssa.Function) *reach {
	back := func(static bool) map[any]bool {
		seen := map[any]bool{fn: true}
		for queue := []any{fn}; len(queue) > 0; queue = queue[1:] {
			for _, p := range g.preds[queue[0]] {
				if _, isFn := p.(*ssa.Function); !seen[p] && (isFn || !static) {
					seen[p] = true
					queue = append(queue, p)
				}
			}
		}
		return seen
	}
	return &reach{known: back(true), any: back(false)}
}

// spawned maps the functions that may run on another goroutine to where that
// starts. External code may start one for whatever it can run.
func (g *callGraph) spawned() map[*ssa.Function]string {
	if g.onOwn != nil {
		return g.onOwn
	}
	g.onOwn = map[*ssa.Function]string{}
	seen := map[any]bool{}
	var walk func(n any, at string)
	walk = func(n any, at string) {
		if seen[n] {
			return
		}
		seen[n] = true
		if f, ok := n.(*ssa.Function); ok {
			g.onOwn[f] = at
		}
		for _, s := range g.succs[n] {
			walk(s, at)
		}
	}
	for _, s := range g.starts {
		walk(s.node, s.at)
	}
	return g.onOwn
}
