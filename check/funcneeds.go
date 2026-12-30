package check

import (
	"reflect"
	"slices"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/lower"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own"
	"github.com/anicoll/alloy/types"
)

// What a function runs without a call in its HIR: the drops, which only MIR
// has, and the methods behind an interface value.

// needKey is something a function does with a value whose implementation the
// value decides: a call of method k of iface, or with k -1 a drop of it. A nil
// iface is, with k -1, the drop of a func value, which runs the drops of its
// captures, and with k 0 a run of a generator's body.
type needKey struct {
	iface *types.Type
	k     int
}

// dropTypes lowers the program and returns the types of the values that each
// function drops. A function that only lowering makes (a task's trampoline, the
// drop of a closure's captures) counts for the functions that refer to it.
func (c *checker) dropTypes(funcs []*hir.Func) map[*hir.Func][]*types.Type {
	p := &hir.Program{U: c.U, Funcs: funcs, VTables: c.vtables, Tables: c.tables}
	c.erase(p)
	var d diag.List
	m := lower.LowerDiag(p, &d)
	own.Check(m, &d)
	// Without it there is a drop on every path, also where the value has been
	// moved away: more than happens, never less.
	if !d.HasErrors() {
		own.Elaborate(m)
	}
	declared := map[string]bool{}
	for _, h := range funcs {
		declared[h.Sym] = true
	}
	out := map[*hir.Func][]*types.Type{}
	for _, h := range funcs {
		f := m.BySym[h.Sym]
		if f == nil {
			continue
		}
		seen := map[*mir.Func]bool{}
		var walk func(f *mir.Func)
		walk = func(f *mir.Func) {
			if f == nil || seen[f] {
				return
			}
			seen[f] = true
			ref := func(sym string) {
				if !declared[sym] {
					walk(m.BySym[sym])
				}
			}
			add := func(t *types.Type) {
				if t != nil && t.NeedsDrop() {
					out[h] = append(out[h], t)
				}
			}
			for _, b := range f.Blocks {
				for _, s := range b.Stmts {
					switch s := s.(type) {
					case *mir.Drop:
						add(f.PlaceType(s.Place))
					case *mir.Call:
						ref(s.Sym)
					case *mir.Assign:
						switch x := s.X.(type) {
						case *mir.FuncVal:
							ref(x.Sym)
							if m.BySym[x.EnvDrop] != nil {
								ref(x.EnvDrop)
							} else if x.EnvDrop != "" {
								add(x.Env.Type.Elem)
							}
						case *mir.Intrinsic:
							switch {
							case x.Op != hir.DropAt && x.Op != hir.DropFn:
							case len(x.TArgs) > 0:
								add(x.TArgs[0])
							case len(x.Args) > 0 && x.Args[0].Type.Elem != nil:
								add(x.Args[0].Type.Elem)
							}
						}
					}
					fnSyms(reflect.ValueOf(s), ref)
				}
				fnSyms(reflect.ValueOf(b.Term), ref)
			}
		}
		walk(f)
	}
	return out
}

// fnSyms calls ref for every function that n names as a constant.
func fnSyms(v reflect.Value, ref func(string)) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		// Only MIR's own nodes: the graphs of types cycle.
		if !v.IsNil() && (v.Kind() == reflect.Interface || v.Elem().Type().PkgPath() == reflect.TypeFor[mir.Func]().PkgPath() && v.Elem().Type() != reflect.TypeFor[mir.Block]()) {
			fnSyms(v.Elem(), ref)
		}
	case reflect.Slice:
		for i := range v.Len() {
			fnSyms(v.Index(i), ref)
		}
	case reflect.Struct:
		if o, ok := v.Interface().(mir.Operand); ok {
			if s, ok := o.Const.(mir.FnSym); ok {
				ref(string(s))
			}
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fnSyms(v.Field(i), ref)
			}
		}
	}
}

// dropsOf says what dropping a value of type t runs: the drop methods that the
// type alone decides, and the values in it that decide for themselves.
func (c *checker) dropsOf(t *types.Type, bySym map[string]*hir.Func) (fns []*hir.Func, keys []needKey) {
	seen := map[*types.Type]bool{}
	var walk func(t *types.Type)
	walk = func(t *types.Type) {
		if t == nil || t == c.bad || seen[t] {
			return
		}
		seen[t] = true
		if c.isIface(t) {
			keys = append(keys, needKey{t, -1})
			return
		}
		// What a channel, a task or another handle holds is behind a raw
		// pointer, and is dropped with it.
		if c.stdName(t) != "" {
			for _, a := range t.Named.Args {
				walk(a)
			}
		}
		if c.stdName(t) == "Gen" {
			keys = append(keys, needKey{nil, 0}) // its drop resumes the body
		}
		if t.Named != nil && t.Named.DropFn != "" {
			if df := bySym[t.Named.DropFn]; df != nil {
				fns = append(fns, df)
			}
		}
		switch t.Kind {
		case types.Func:
			keys = append(keys, needKey{nil, -1})
		case types.Box, types.List, types.Array:
			walk(t.Elem)
		case types.Tuple:
			for _, e := range t.Elems {
				walk(e)
			}
		case types.Struct, types.Enum:
			for _, fd := range t.Named.Fields {
				walk(fd.Type)
			}
			for _, v := range t.Named.Variants {
				for _, e := range v.Types {
					walk(e)
				}
			}
		}
	}
	walk(t)
	return fns, keys
}

// given is what a function can get from its caller: the interfaces of the values
// in its parameters and captures, and whether it can get a func value that it
// may have to drop, or a generator that it may run.
type given struct {
	ifaces []*types.Type
	funcs  bool
	gens   bool
}

// stdName is the name of the struct of std or the prelude that t is, or "".
func (c *checker) stdName(t *types.Type) string {
	if t.Named == nil || t.Kind != types.Struct {
		return ""
	}
	if o := origin(t); o != nil && o.d != nil && o.pkg.std() {
		return o.d.Name
	}
	return ""
}

func (c *checker) givenTo(h *hir.Func) given {
	var g given
	type seenKey struct {
		t        *types.Type
		borrowed bool
	}
	seen := map[seenKey]bool{}
	var walk func(t *types.Type, borrowed bool)
	walk = func(t *types.Type, borrowed bool) {
		if t == nil || t == c.bad || seen[seenKey{t, borrowed}] {
			return
		}
		seen[seenKey{t, borrowed}] = true
		if c.isIface(t) {
			g.ifaces = append(g.ifaces, t)
			return
		}
		switch t.Kind {
		case types.Ref:
			walk(t.Elem, !t.Mut)
		case types.Box, types.List, types.Array:
			walk(t.Elem, borrowed)
		case types.Tuple:
			for _, e := range t.Elems {
				walk(e, borrowed)
			}
		case types.Func:
			g.funcs = g.funcs || !borrowed
			// What a func hands back, and what it is handed by others.
			for _, e := range t.Elems {
				walk(e, false)
			}
			walk(t.Result, false)
		case types.Struct, types.Enum:
			switch c.stdName(t) {
			case "Gen":
				g.gens = true
				borrowed = false
			case "Chan", "Task", "Mutex", "RWMutex", "Shared":
				// Its values can be taken out and replaced through a
				// shared borrow of it.
				borrowed = false
			}
			for _, a := range t.Named.Args {
				walk(a, borrowed)
			}
			for _, fd := range t.Named.Fields {
				walk(fd.Type, borrowed)
			}
			for _, v := range t.Named.Variants {
				for _, e := range v.Types {
					walk(e, borrowed)
				}
			}
		}
	}
	for _, p := range h.Params {
		walk(p.Type, false)
	}
	for _, p := range h.Captures {
		walk(p.Type, false)
	}
	// A closure that is returned is handed its arguments by someone else.
	if r := h.Result; r != nil && r.Kind == types.Func {
		for _, e := range r.Elems {
			walk(e, false)
		}
	}
	return g
}

// closeNeeds follows the drops and the interface values. The implementations are
// the types boxed in what a function can call: those methods become its edges.
// A function that is given the value can't say what else runs, so it is in the
// result, unless a caller that made the value answers for it.
func (c *checker) closeNeeds(nodes []*hir.Func, terminal map[*hir.Func]bool, edgeOf map[*hir.Func][]*hir.Func, broken bool) map[*hir.Func]bool {
	bySym := map[string]*hir.Func{}
	for _, h := range nodes {
		bySym[h.Sym] = h
	}
	type set struct {
		list []needKey
		has  map[needKey]bool
	}
	add := func(m map[*hir.Func]*set, h *hir.Func, k needKey) bool {
		s := m[h]
		if s == nil {
			s = &set{has: map[needKey]bool{}}
			m[h] = s
		}
		if s.has[k] {
			return false
		}
		s.has[k] = true
		s.list = append(s.list, k)
		return true
	}
	mine, need, closed := map[*hir.Func]*set{}, map[*hir.Func]*set{}, map[*hir.Func]*set{}
	edges := map[callEdge]bool{}
	for h, gs := range edgeOf {
		for _, g := range gs {
			edges[callEdge{h, g}] = true
		}
	}
	edge := func(h, g *hir.Func) bool {
		if g == h || edges[callEdge{h, g}] {
			return false
		}
		edges[callEdge{h, g}] = true
		edgeOf[h] = append(edgeOf[h], g)
		return true
	}
	drop := func(h *hir.Func, t *types.Type) bool {
		changed := false
		fns, keys := c.dropsOf(t, bySym)
		for _, df := range fns {
			changed = edge(h, df) || changed
		}
		for _, k := range keys {
			changed = add(mine, h, k) || changed
		}
		return changed
	}
	var drops map[*hir.Func][]*types.Type
	if !broken {
		drops = c.dropTypes(nodes)
	}
	for _, h := range nodes {
		if terminal[h] || c.isConv(h) {
			continue
		}
		for _, t := range drops[h] {
			drop(h, t)
		}
		if o := c.owners[h]; o.decl != nil && o.decl.Name == "next" && o.pkg == c.prelude && len(h.Params) > 0 {
			if t := h.Params[0].Type; t.Kind == types.Ref && c.stdName(t.Elem) == "Gen" {
				add(mine, h, needKey{nil, 0})
			}
		}
		if t, ok := c.ifaceStubs[h]; ok {
			add(mine, h, needKey{t, c.ifaceStubIdx[h]})
		}
	}
	gv := map[*hir.Func]given{}
	isGiven := func(h *hir.Func, k needKey) bool {
		g, ok := gv[h]
		if !ok {
			g = c.givenTo(h)
			gv[h] = g
		}
		if k.iface == nil {
			if k.k == 0 {
				return g.gens
			}
			return g.funcs
		}
		return slices.ContainsFunc(g.ifaces, func(t *types.Type) bool {
			return t == k.iface || slices.Contains(c.convertible(t), k.iface)
		})
	}
	// The values boxed in h and in all it can call. Edges added here lead to
	// what was boxed there, so they don't add to it.
	boxedIn := map[*hir.Func][]boxing{}
	reach := func(h *hir.Func) []boxing {
		if b, ok := boxedIn[h]; ok {
			return b
		}
		var out []boxing
		have := map[boxing]bool{}
		seen := map[*hir.Func]bool{h: true}
		queue := []*hir.Func{h}
		for i := 0; i < len(queue); i++ {
			for _, b := range c.boxed[queue[i]] {
				if !have[b] {
					have[b] = true
					out = append(out, b)
				}
			}
			for _, g := range c.deps[queue[i]] {
				if !seen[g] {
					seen[g] = true
					queue = append(queue, g)
				}
			}
		}
		boxedIn[h] = out
		return out
	}
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			meet := func(k needKey) {
				if isGiven(h, k) {
					changed = add(need, h, k) || changed
				}
				// What h boxes itself it may run, given others or not.
				if !add(closed, h, k) || k.iface == nil {
					return // a func or generator made here counts where it is made
				}
				changed = true
				for _, b := range reach(h) {
					if b.iface != k.iface && !slices.Contains(c.convertible(b.iface), k.iface) {
						continue
					}
					if k.k < 0 {
						drop(h, b.t)
					} else if i, ok := c.vtableIdx[vtableKey{k.iface, b.t}]; ok && k.k < len(c.vtables[i].Methods) {
						edge(h, c.vtables[i].Methods[k.k])
					}
				}
			}
			if s := mine[h]; s != nil {
				for i := 0; i < len(s.list); i++ {
					meet(s.list[i])
				}
			}
			for i := 0; i < len(edgeOf[h]); i++ {
				if s := need[edgeOf[h][i]]; s != nil {
					for _, k := range s.list {
						meet(k)
					}
				}
			}
		}
	}
	out := map[*hir.Func]bool{}
	for h := range need {
		out[h] = true
	}
	return out
}

// boundMethods are the methods of the interfaces that constrain the type
// parameters of fo, the implicit ones of an interface parameter among them, and
// the type arguments for those parameters.
func (c *checker) boundMethods(fo *funcObj, env map[string]*types.Type) (map[string]bool, []*types.Type) {
	var out map[string]bool
	var args []*types.Type
	s := &tscope{pkg: fo.pkg, file: fo.file, env: env}
	for _, tp := range fo.tparams {
		nt, ok := tp.con.(*ast.NamedType)
		if !ok || nt == nil {
			continue
		}
		if o, ok := c.lookupType(s, nt, false).(*typeObj); !ok || o.d == nil {
			continue
		} else if _, ok := o.d.Type.(*ast.InterfaceType); !ok {
			continue
		}
		n := len(c.d.Diags)
		t := c.resolve(s, nt)
		c.d.Diags = c.d.Diags[:n]
		if info := c.ifaces[t]; info != nil {
			if a := env[tp.name]; a != nil && len(info.all) > 0 {
				args = append(args, a)
			}
			for _, bm := range info.all {
				if out == nil {
					out = map[string]bool{}
				}
				out[bm.d.Name] = true
			}
		}
	}
	return out, args
}

// boxesArg reports whether h, or a closure in it, makes an interface value of
// one of args, or of a type made with one.
func (c *checker) boxesArg(h *hir.Func, args []*types.Type) bool {
	var mentions func(t *types.Type, seen map[*types.Type]bool) bool
	mentions = func(t *types.Type, seen map[*types.Type]bool) bool {
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		if slices.Contains(args, t) || mentions(t.Elem, seen) {
			return true
		}
		in := func(a *types.Type) bool { return mentions(a, seen) }
		return slices.ContainsFunc(t.Elems, in) || t.Named != nil && slices.ContainsFunc(t.Named.Args, in)
	}
	done := map[*hir.Func]bool{}
	var walk func(h *hir.Func) bool
	walk = func(h *hir.Func) bool {
		done[h] = true
		for _, b := range c.boxed[h] {
			if mentions(b.t, map[*types.Type]bool{}) {
				return true
			}
		}
		return slices.ContainsFunc(c.deps[h], func(g *hir.Func) bool {
			return !done[g] && c.owners[g].decl == nil && walk(g)
		})
	}
	return walk(h)
}

// callsBound reports whether the body of d calls one of methods. A text of a
// value calls its String method, so a call into fmt or log counts for that.
func callsBound(d *ast.FuncDecl, methods map[string]bool) bool {
	found := false
	seen := map[uintptr]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if found {
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			if call, ok := v.Interface().(*ast.Call); ok {
				if sel, ok := call.Fun.(*ast.Selector); ok {
					x, _ := sel.X.(*ast.Ident)
					found = found || methods[sel.Name] || methods["String"] && x != nil && (x.Name == "fmt" || x.Name == "log")
				}
			}
			walk(v.Elem())
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(d.Body))
	return found
}

// dispatchesBound are the instances of generic functions that call a method of a
// type argument, make an interface value of one, which others may call, or hand
// one on to a generic function that does either. A caller of the declaration may
// give it any implementation. An ordinary function that calls such an instance
// names the types, so the mark stops there.
func (c *checker) dispatchesBound(nodes []*hir.Func) map[*hir.Func]bool {
	out := map[*hir.Func]bool{}
	for _, h := range nodes {
		if m := c.bound[h]; m != nil && (callsBound(c.owners[h].decl, m) || c.boxesArg(h, c.boundArgs[h])) {
			out[h] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if c.bound[h] == nil || out[h] {
				continue
			}
			if slices.ContainsFunc(c.deps[h], func(g *hir.Func) bool { return out[g] }) {
				out[h], changed = true, true
			}
		}
	}
	return out
}

// closureCaptures are the expressions that each closure made in h captures.
func closureCaptures(h *hir.Func, into map[callEdge][]hir.Expr) {
	seen := map[any]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Pointer:
			if v.IsNil() || v.Type() == reflect.TypeFor[*hir.Func]() || v.Type() == reflect.TypeFor[*types.Type]() || seen[v.Interface()] {
				return
			}
			seen[v.Interface()] = true
			if x, ok := v.Interface().(*hir.Closure); ok {
				into[callEdge{h, x.Fn}] = x.Captured
			}
			walk(v.Elem())
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(h.Body))
}

// sourceOf is the index of the parameter or capture of h that x reads, the
// captures numbered after the parameters.
func sourceOf(h *hir.Func, x hir.Expr) (int, bool) {
	for {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Copy:
			x = e.Place
		case *hir.Move:
			x = e.Place
		case *hir.Temp:
			x = e.X
		case *hir.Var:
			if i := slices.Index(h.Params, e.Local); i >= 0 {
				return i, true
			}
			if i := slices.Index(h.Captures, e.Local); i >= 0 {
				return len(h.Params) + i, true
			}
			return 0, false
		default:
			return 0, false
		}
	}
}
