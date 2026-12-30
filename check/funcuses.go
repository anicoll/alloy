package check

import (
	"reflect"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
	"github.com/anicoll/alloy/types"
)

// FuncUse is what one function was found to reach of the system: the services
// of the standard functions with a "Uses:" line that it can call, and how it
// reaches each one. Unknown says it may use more than Services: it reaches a
// declared extern of the user's own, or calls through a function value or an
// interface whose implementation wasn't found where the call is.
//
// A generic function that nothing instantiates has no entry, as nothing was
// worked out for it.
type FuncUse struct {
	Services []string            // in service.All order
	Via      map[string][]string // service -> the chain after this function, ending at a function of std
	Unknown  bool
}

// terminalNote returns the services a function of std or the prelude says it
// gives access to, in its "Uses:" line.
func (c *checker) terminalNote(h *hir.Func) ([]string, bool) {
	o := c.owners[h]
	if o.decl == nil || o.pkg == nil || o.pkg.kind == pkgUser {
		return nil, false
	}
	return usesNote(o.decl.Doc)
}

// externSeed reports whether h is opaque at the C boundary: a declared extern
// of a package of the program's own. The externs of std and the prelude are
// the substrate the "Uses:" lines are written against, and functions the
// compiler writes (clone, drop, eq and the like) have no declaration at all.
func (c *checker) externSeed(h *hir.Func) bool {
	if !h.Extern {
		return false
	}
	o := c.owners[h]
	return o.decl != nil && o.pkg != nil && o.pkg.kind == pkgUser
}

// ffiSeed reports whether h is a function of the ffi package, which reads
// or prepares arbitrary C memory: C reached through it can do anything, so
// its callers may use more than any "Uses:" line could say.
func (c *checker) ffiSeed(h *hir.Func) bool {
	o := c.owners[h]
	return o.decl != nil && o.pkg != nil && o.pkg.kind == pkgStd && o.pkg.path == "ffi"
}

// stubCovered reports whether h, which calls the interface dispatch stub g,
// can only dispatch values it boxed itself: every type that could be boxed
// as the stub's interface in this program is one h boxed. Boxing one type
// while dispatching values a caller supplied is not covered, as a type h
// never boxed may be among them.
func (c *checker) stubCovered(h, g *hir.Func) bool {
	if c.stubCovCache != nil {
		if v, ok := c.stubCovCache[callEdge{h, g}]; ok {
			return v
		}
	}
	v := c.stubCoveredUncached(h, g)
	if c.stubCovCache != nil {
		c.stubCovCache[callEdge{h, g}] = v
	}
	return v
}

func (c *checker) stubCoveredUncached(h, g *hir.Func) bool {
	t, ok := c.ifaceStubs[g]
	if !ok {
		return false
	}
	for _, cand := range c.ifaceCandidates(t) {
		if !c.boxesAs(h, cand, t) {
			return false
		}
	}
	return true
}

// cleanCoveredStubs reports the dispatch stubs that may stop seeding
// unknown because every implementation they can dispatch to is already
// known to reach nothing.
//
// The candidates are every type that could be boxed as t in this program
// (ifaceCandidates, including types that merely implement t and were
// never boxed here): a caller may supply a value of any of them, so
// coverage requires a non-empty candidate set and every candidate clean
// in the pass-1 results. A candidate of generic origin is never clean
// here (see genericOrigin): its instantiations in this program may all
// be clean while a downstream instantiation another program supplies is
// not, so it blocks coverage outright, by either route below. Otherwise
// a candidate with a (t, T) vtable is clean when its k-th entry (the
// method's, as vtable entries are built in the interface's method order
// — the order k indexes — checked here by the entry's name) reaches
// nothing. A candidate without one is clean when the declaration of its
// method for k is clean in every instantiation and the declaration is
// not generic. A declaration with no instantiation is not clean —
// nothing was checked of it. The prelude error type is exempt for
// __Failure: an error value
// wraps a __Failure, it is never boxed as one, so it can never be
// dispatched to through that interface.
//
// Two passes are sound together because coverage only shrinks unknown:
// pass 1, with boxed coverage alone, over-approximates unknown, so a
// method clean in pass 1 is clean in truth. Suppressing clean-covered
// stubs in pass 2 therefore removes only unknown that cannot happen; a
// stub missed in pass 2 stays unknown. Coverage is not iterated to a
// fixpoint.
func (c *checker) cleanCoveredStubs(svc map[*hir.Func]uint16, unkRest map[*hir.Func]bool, unkParam map[*hir.Func]map[int]bool) map[*hir.Func]bool {
	clean := func(h *hir.Func) bool {
		return h != nil && svc[h] == 0 && !unkRest[h] && len(unkParam[h]) == 0
	}
	byDecl := map[*ast.FuncDecl][]*hir.Func{}
	for _, h := range c.funcs {
		if h == nil {
			continue
		}
		if d := c.owners[h].decl; d != nil {
			byDecl[d] = append(byDecl[d], h)
		}
	}
	declCache := map[*ast.FuncDecl]bool{}
	declClean := func(d *ast.FuncDecl) bool {
		if d == nil {
			return false
		}
		if v, ok := declCache[d]; ok {
			return v
		}
		res := len(byDecl[d]) > 0
		for _, h := range byDecl[d] {
			if !clean(h) {
				res = false
				break
			}
		}
		declCache[d] = res
		return res
	}
	out := map[*hir.Func]bool{}
	for g, t := range c.ifaceStubs {
		k, ok := c.ifaceStubIdx[g]
		if !ok {
			continue
		}
		info := c.ifaces[t]
		if info == nil || k < 0 || k >= len(info.all) {
			continue
		}
		bm := info.all[k]
		name := bm.d.Name
		// An enumeration blocked by a never-instantiated generic
		// implementer grants no coverage at all: a caller may supply
		// a value of that generic type, boxed downstream, whose
		// methods were never checked here (see
		// ifaceCandidatesBlocked).
		cands, blocked := c.ifaceCandidatesBlocked(t)
		if blocked {
			continue
		}
		if len(cands) == 0 {
			continue
		}
		covered := true
		for _, T := range cands {
			if c.isPrelude(T, "error") && c.isPrelude(t, "__Failure") {
				continue
			}
			if genericOrigin(T) {
				// A candidate of generic origin blocks coverage
				// outright: its clean instantiations and vtables here
				// say nothing about a downstream instantiation
				// another program supplies (a Box[EvilInner] boxed
				// downstream arrives as a service here). The boxed
				// rule in pass 1 still covers a dispatch over exactly
				// the values h boxed itself.
				covered = false
				break
			}
			if i, ok := c.vtableIdx[vtableKey{t, T}]; ok {
				methods := c.vtables[i].Methods
				if k >= len(methods) || methods[k] == nil || !strings.HasSuffix(methods[k].Sym, "."+name) || !clean(methods[k]) {
					covered = false
					break
				}
				continue
			}
			ok := false
			// A generic declaration cannot vouch for dispatch: its
			// instantiations in this program may all be clean while a
			// downstream instantiation, checked in the downstream
			// program that supplies it, is not. The decl route therefore
			// does not apply to a generic method declaration or a generic
			// instantiation of a receiver type — such candidates block
			// coverage (the vtable route above still applies per
			// instantiation). The clone fallback takes the same block
			// through the origin type: a generic instantiation's clone
			// can reach whatever its type arguments reach downstream.
			hit := c.method(T, name)
			generic := hit.obj != nil && len(hit.obj.tparams) > 0
			if hit.obj != nil && hit.obj.d != nil && !generic && declClean(hit.obj.d) {
				ok = true
			} else if name == "clone" && !generic {
				// The compiler-generated clone of T, when one was made.
				if hf := c.gen["clone$"+T.String()]; hf != nil && clean(hf) {
					ok = true
				}
			}
			if !ok {
				covered = false
				break
			}
		}
		if covered {
			out[g] = true
		}
	}
	return out
}

// boxesAs reports whether h boxed a value of exactly cand's type as the
// interface t, or as an interface that converts to t. Boxing a different
// instantiation of a generic candidate does not count: the candidate set
// names concrete types, and an uninstantiated generic candidate (resolved
// from a method's receiver) matches nothing and so blocks coverage.
func (c *checker) boxesAs(h *hir.Func, cand, t *types.Type) bool {
	for _, b := range c.boxed[h] {
		if b.iface != t && !slices.Contains(c.convertible(b.iface), t) {
			continue
		}
		if sameType(b.t, cand) {
			return true
		}
	}
	return false
}

// genericOrigin reports whether t is an instantiation of a generic type
// declaration, or such a declaration half-resolved without its arguments.
func genericOrigin(t *types.Type) bool {
	if t == nil {
		return false
	}
	if t.Named != nil && len(t.Named.Args) > 0 {
		return true
	}
	o := origin(t)
	return o != nil && o.d != nil && len(o.d.TypeParams) > 0
}

// sameType reports whether a and b are the same type: pointer-equal (types
// are canonicalised by instantiation), or the same origin with equal type
// arguments.
func sameType(a, b *types.Type) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Named == nil || b.Named == nil {
		return false
	}
	if origin(a) == nil || origin(a) != origin(b) {
		return false
	}
	if len(a.Named.Args) != len(b.Named.Args) {
		return false
	}
	for i := range a.Named.Args {
		if !sameType(a.Named.Args[i], b.Named.Args[i]) {
			return false
		}
	}
	return true
}

// candEntry is one memoized candidate enumeration: the candidate types,
// and whether an uninstantiated generic implementer blocks clean
// coverage for the interface (see ifaceCandidatesUncached).
type candEntry struct {
	list    []*types.Type
	blocked bool
}

// ifaceCandidates are the types that could be boxed as the interface t in
// this program: the concrete types of its vtables, the types boxed as it
// anywhere, and every type that has all its methods.
func (c *checker) ifaceCandidates(t *types.Type) []*types.Type {
	list, _ := c.ifaceCandidatesBlocked(t)
	return list
}

// ifaceCandidatesBlocked is ifaceCandidates with the enumeration's
// blocked flag: some generic type that implements t was never
// instantiated here, so its (half-resolved) receiver never became a
// candidate at all. A caller may still supply such a value, so clean
// coverage must not be granted on the candidate list alone.
func (c *checker) ifaceCandidatesBlocked(t *types.Type) ([]*types.Type, bool) {
	if c.candCache != nil {
		if out, ok := c.candCache[t]; ok {
			return out.list, out.blocked
		}
	}
	list, blocked := c.ifaceCandidatesUncached(t)
	if c.candCache != nil {
		c.candCache[t] = candEntry{list, blocked}
	}
	return list, blocked
}

func (c *checker) ifaceCandidatesUncached(t *types.Type) ([]*types.Type, bool) {
	seen := map[*types.Type]bool{}
	var out []*types.Type
	add := func(x *types.Type) {
		if x != nil && x != c.bad && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	for _, v := range c.vtables {
		if v.Iface == t {
			add(v.Concrete)
		}
	}
	for _, bs := range c.boxed {
		for _, b := range bs {
			if b.iface == t {
				add(b.t)
			}
		}
	}
	info := c.ifaces[t]
	if info == nil {
		return out, false
	}
	blocked := false
	for _, bm := range info.all {
		for _, fo := range c.methods[bm.d.Name] {
			if fo.recv == nil || fo.pkg == nil {
				continue
			}
			// A generic receiver resolves half-way without its type
			// arguments, which must not become errors of the program.
			// When it does not resolve at all and its origin is a
			// generic type, the implementer was never instantiated
			// here: it never becomes a candidate, so the candidate
			// list alone would wrongly grant clean coverage over a
			// dispatch a caller may supply it to. The blocked flag
			// records it for cleanCoveredStubs.
			n := len(c.d.Diags)
			cand := c.resolve(&tscope{pkg: fo.pkg, file: fo.file}, fo.recv)
			isBad := cand == c.bad
			generic := isBad && c.recvGeneric(fo)
			ok := cand != c.bad && !seen[cand] && c.implementsAll(cand, t, info)
			c.d.Diags = c.d.Diags[:n]
			if generic {
				blocked = true
			}
			if !ok {
				continue
			}
			add(cand)
		}
	}
	return out, blocked
}

// recvGeneric reports whether fo's receiver type names a generic type
// declaration (one with type parameters), as genericOrigin does for a
// resolved type. It is the syntactic fallback for a receiver that only
// resolves half-way, without its type arguments.
func (c *checker) recvGeneric(fo *funcObj) bool {
	generic := false
	walkType(fo.recv, func(nt *ast.NamedType) {
		if generic {
			return
		}
		if o, ok := c.lookupType(&tscope{pkg: fo.pkg, file: fo.file}, nt, false).(*typeObj); ok && o.d != nil && len(o.d.TypeParams) > 0 {
			generic = true
		}
	})
	return generic
}

// implementsAll reports whether cand has every method of the interface, as
// vtable would need, without building the vtable.
func (c *checker) implementsAll(cand, t *types.Type, info *ifaceInfo) bool {
	for _, bm := range info.all {
		if _, own := c.clones(cand, t, bm.d, bm.scope); own {
			continue
		}
		if c.method(cand, bm.d.Name).obj == nil {
			return false
		}
	}
	return true
}

// useEdges are the edges funcUses walks from h: what h calls, without the
// vtable methods it depended on only for boxing, plus the credited ones —
// for each type h boxed as an interface it also dispatches through, the
// methods of that type's vtable for the dispatched interface. Boxing alone
// (constructing and returning a value) earns no credit: nothing is called.
func (c *checker) useEdges(h *hir.Func) []*hir.Func {
	var out []*hir.Func
	for _, g := range c.deps[h] {
		if !c.boxDeps[h][g] {
			out = append(out, g)
		}
	}
	added := map[*hir.Func]bool{}
	for _, g := range out {
		added[g] = true
	}
	for _, b := range c.boxed[h] {
		targets := append([]*types.Type{b.iface}, c.convertible(b.iface)...)
		for _, to := range targets {
			if !c.depsStub(h, to) {
				continue
			}
			if i, ok := c.vtableIdx[vtableKey{to, b.t}]; ok {
				for _, m := range c.vtables[i].Methods {
					if !added[m] {
						added[m] = true
						out = append(out, m)
					}
				}
			}
		}
	}
	return out
}

// depsStub reports whether h directly calls a dispatch stub for the
// interface to, or calls a function that does: error.message dispatches
// __Failure.Error on h's behalf, so boxing an error and calling message
// on it counts as dispatching __Failure.
func (c *checker) depsStub(h *hir.Func, to *types.Type) bool {
	for _, g := range c.deps[h] {
		if c.ifaceStubs[g] == to {
			return true
		}
	}
	for _, g := range c.deps[h] {
		for _, s := range c.deps[g] {
			if c.ifaceStubs[s] == to {
				return true
			}
		}
	}
	return false
}

// dropEdges are the drop methods of user types in the types of h's own
// parameters and locals that h itself drops. Drops are emitted by the code
// generator from the types alone, so no call is on record in deps. A
// borrowed parameter (a Ref) is never dropped by the borrower, and a local
// or parameter moved out by a return is dropped by the caller, not here:
// neither earns an edge. A local moved into an own argument or a returned
// structure through other shapes may still be credited: that overstates
// what h reaches, which is the safe direction.
func (c *checker) dropEdges(h *hir.Func, bySym map[string]*hir.Func) []*hir.Func {
	seen := map[*hir.Func]bool{}
	var out []*hir.Func
	var walk func(t *types.Type, seenT map[*types.Type]bool)
	walk = func(t *types.Type, seenT map[*types.Type]bool) {
		if t == nil || t == c.bad || seenT[t] {
			return
		}
		seenT[t] = true
		switch t.Kind {
		case types.Ref, types.Box, types.List, types.Array:
			walk(t.Elem, seenT)
		case types.Tuple:
			for _, e := range t.Elems {
				walk(e, seenT)
			}
		case types.Struct, types.Enum:
			if t.Named != nil && t.Named.DropFn != "" {
				if df, ok := bySym[t.Named.DropFn]; ok && c.userDrop(df) && !seen[df] {
					seen[df] = true
					out = append(out, df)
				}
			}
			for _, a := range t.Named.Args {
				walk(a, seenT)
			}
			if o := origin(t); o == nil || o.pkg == c.prelude {
				return
			}
			for _, fd := range t.Named.Fields {
				walk(fd.Type, seenT)
			}
			for _, v := range t.Named.Variants {
				for _, e := range v.Types {
					walk(e, seenT)
				}
			}
		}
	}
	seenT := map[*types.Type]bool{}
	locals, moved := bodyLocals(h)
	visit := func(l *hir.Local) {
		if l == nil || l.Type == nil || l.Type.Kind == types.Ref || moved[l] {
			return
		}
		walk(l.Type, seenT)
	}
	for _, p := range h.Params {
		visit(p)
	}
	for _, p := range h.Captures {
		visit(p)
	}
	for l := range locals {
		visit(l)
	}
	return out
}

// userDrop reports whether df is the drop method a user wrote for a type.
func (c *checker) userDrop(df *hir.Func) bool {
	o := c.owners[df]
	return o.decl != nil && o.decl.Name == "drop" && o.pkg != nil && o.pkg.kind == pkgUser
}

// bodyLocals gathers every *hir.Local in h's body, and those the body
// moves out on every path out of it: h has at least one return, every
// return in the body moves the local out (see movedOut), and the body
// cannot fall off its end. A local moved out on only some paths — or named
// in a return only under a borrow, a call or an index — is dropped here on
// the remaining paths and keeps its drop edge. Struct fields that cannot
// be read are skipped. Closure bodies are other functions and are not
// entered; a closure literal named in a return is not entered either, so
// a local it captures by borrow keeps its drop edge here, which overstates
// (never understates) what h reaches.
func bodyLocals(h *hir.Func) (locals, moved map[*hir.Local]bool) {
	locals = map[*hir.Local]bool{}
	moved = map[*hir.Local]bool{}
	var rets []hir.Expr
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Local:
				locals[e] = true
				return
			case *hir.Var:
				return
			case *hir.Return:
				rets = append(rets, e.Value)
				if e.Value != nil {
					walk(reflect.ValueOf(e.Value))
				}
				return
			case *hir.Closure, *hir.Func:
				return
			}
			// Types and other functions are not part of this body, and their
			// graphs cycle.
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(h.Body))
	if len(rets) == 0 || !blockReturns(h.Body) {
		return locals, moved
	}
	for loc := range movedOut(rets[0]) {
		moved[loc] = true
	}
	for _, v := range rets[1:] {
		here := movedOut(v)
		for loc := range moved {
			if !here[loc] {
				delete(moved, loc)
			}
		}
	}
	return locals, moved
}

// movedOut are the locals a return value moves out: the value itself, or a
// direct element or field of a composite literal being returned, nested
// composites included. A local merely borrowed, called, indexed or passed
// under any other expression in the return value is not moved out.
func movedOut(x hir.Expr) map[*hir.Local]bool {
	out := map[*hir.Local]bool{}
	var add func(x hir.Expr)
	var placeVar func(p hir.Expr)
	placeVar = func(p hir.Expr) {
		if v, ok := p.(*hir.Var); ok && v.Local != nil {
			out[v.Local] = true
		}
	}
	add = func(x hir.Expr) {
		switch e := x.(type) {
		case *hir.Var:
			placeVar(e)
		case *hir.Move:
			placeVar(e.Place)
		case *hir.Copy:
			placeVar(e.Place)
		case *hir.StructLit:
			for _, f := range e.Fields {
				add(f)
			}
		case *hir.EnumLit:
			for _, a := range e.Args {
				add(a)
			}
		case *hir.ArrayLit:
			for _, a := range e.Elems {
				add(a)
			}
		case *hir.ListLit:
			for _, a := range e.Elems {
				add(a)
			}
		case *hir.Temp:
			add(e.X)
		case *hir.BlockExpr:
			if len(e.Block.Stmts) == 0 && e.Value != nil {
				add(e.Value)
			}
		}
	}
	add(x)
	return out
}

// blockReturns reports whether a block cannot fall off its end, by its
// last statement alone: a return, or an if whose both branches return.
// Anything else is treated as falling off, which keeps drop edges the
// function may still earn (the safe direction).
func blockReturns(b *hir.Block) bool {
	if b == nil || len(b.Stmts) == 0 {
		return false
	}
	return stmtReturns(b.Stmts[len(b.Stmts)-1])
}

func stmtReturns(s hir.Stmt) bool {
	switch e := s.(type) {
	case *hir.Return:
		return true
	case *hir.IfStmt:
		return e.Else != nil && blockReturns(e.Then) && blockReturns(e.Else)
	case *hir.BlockStmt:
		return blockReturns(e.Block)
	case *hir.Scope:
		return blockReturns(e.Body)
	}
	return false
}

// resolvePendings records indirect calls through local func values whose
// targets are known only now that bodies are complete: a local whose sole
// definition is a Let of a FuncRef or Closure. A call that does not resolve
// to a known target seeds unknown on the caller when the local's value may
// have come from outside the function (see localInfo.external): an alias of
// a parameter, capture, field, index or match binding, an assignment from
// such a value, or a local handed to any call (a mut borrow may overwrite
// it). A local of internal origin the walk could not resolve — a call
// result whose callee the dep walk already credits, or a reassignment among
// internal values — seeds nothing and is credited through those dep edges.
// Returns the callers seeded that way.
func (c *checker) resolvePendings() map[*hir.Func]bool {
	lateRest := map[*hir.Func]bool{}
	if len(c.pend) == 0 {
		return lateRest
	}
	bodies := map[*hir.Func]map[*hir.Local]*hir.Func{}
	tainted := map[*hir.Func]map[*hir.Local]bool{}
	targets := func(h *hir.Func) map[*hir.Local]*hir.Func {
		if m, ok := bodies[h]; ok {
			return m
		}
		m := map[*hir.Local]*hir.Func{}
		t := map[*hir.Local]bool{}
		bodies[h], tainted[h] = m, t
		collectLocalFuncs(reflect.ValueOf(h.Body), m, t)
		return m
	}
	infos := map[*hir.Func]*localInfo{}
	infoOf := func(h *hir.Func) *localInfo {
		if in, ok := infos[h]; ok {
			return in
		}
		in := collectLocalInfo(h)
		infos[h] = in
		return in
	}
	for _, p := range c.pend {
		ext := infoOf(p.from).external(p.local, map[*hir.Local]bool{})
		tgt := targets(p.from)[p.local]
		if ext || (tgt == nil && p.anyParamCall) {
			lateRest[p.from] = true
			continue
		}
		if tgt == nil || tainted[p.from][p.local] {
			continue
		}
		if len(tgt.Params) != len(p.lit) {
			lateRest[p.from] = true
			continue
		}
		rec := c.callRec(p.from, tgt)
		for i := range p.lit {
			rec.add(i, p.lit[i], p.litFn[i], p.param[i])
		}
	}
	return lateRest
}

// localInfo is what one function body says about its locals' origins, for
// resolvePendings. Nested closure bodies are other functions and are not
// entered, except that a mut capture is recorded: the closure may write
// the captured local.
type localInfo struct {
	params    map[*hir.Local]bool
	captures  map[*hir.Local]bool
	inits     map[*hir.Local]hir.Expr // Let initializers within the body
	hasInit   map[*hir.Local]bool
	multi     map[*hir.Local]bool // defined more than once
	binds     map[*hir.Local]bool // match bindings and LetTuple destinations
	assigns   map[*hir.Local][]hir.Expr
	argPassed map[*hir.Local]bool // supplied as an argument to some call
	capMut    map[*hir.Local]bool // captured by mut borrow by a closure here
}

func collectLocalInfo(h *hir.Func) *localInfo {
	in := &localInfo{
		params: map[*hir.Local]bool{}, captures: map[*hir.Local]bool{},
		inits: map[*hir.Local]hir.Expr{}, hasInit: map[*hir.Local]bool{},
		multi: map[*hir.Local]bool{}, binds: map[*hir.Local]bool{},
		assigns: map[*hir.Local][]hir.Expr{}, argPassed: map[*hir.Local]bool{},
		capMut: map[*hir.Local]bool{},
	}
	for _, p := range h.Params {
		in.params[p] = true
	}
	for _, p := range h.Captures {
		in.captures[p] = true
	}
	var walkVars func(v reflect.Value)
	walkVars = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Var:
				if e.Local != nil {
					in.argPassed[e.Local] = true
				}
				return
			case *hir.Closure, *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walkVars(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walkVars(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walkVars(v.Index(i))
			}
		case reflect.Struct:
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walkVars(v.Field(i))
				}
			}
		}
	}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Let:
				if e.Local != nil {
					if in.hasInit[e.Local] || in.binds[e.Local] {
						in.multi[e.Local] = true
					} else {
						in.hasInit[e.Local] = true
						in.inits[e.Local] = e.Init
					}
				}
			case *hir.LetTuple:
				for _, l := range e.Locals {
					if l != nil {
						if in.hasInit[l] {
							in.multi[l] = true
						}
						in.binds[l] = true
					}
				}
			case *hir.Assign:
				if loc := varLocalExpr(e.Place); loc != nil {
					in.assigns[loc] = append(in.assigns[loc], e.Value)
				}
			case *hir.BindPat:
				if e.Local != nil {
					in.binds[e.Local] = true
				}
			case *hir.Call:
				for _, a := range e.Args {
					walkVars(reflect.ValueOf(a))
				}
			case *hir.Go:
				for _, a := range e.Args {
					walkVars(reflect.ValueOf(a))
				}
			case *hir.Closure:
				for _, a := range e.Captured {
					if b, ok := a.(*hir.Borrow); ok && b.Mut {
						if loc := varLocalExpr(b.Place); loc != nil {
							in.capMut[loc] = true
						}
					}
				}
				return
			case *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(hir.BindPat{}) && v.CanInterface() {
				if bp, ok := v.Interface().(hir.BindPat); ok && bp.Local != nil {
					in.binds[bp.Local] = true
				}
			}
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(h.Body))
	return in
}

// external reports whether loc's value in this body may have come from
// outside internal definitions: loc is a parameter or capture, a match or
// destructure binding, defined more than once, handed to a call, mutably
// captured, assigned an external value anywhere in the body, or defined by
// a Let whose initializer is external, following Var-to-Var chains through
// Let initializers. A local with no Let initializer is external as well:
// shapes this does not classify default to external, never to internal.
func (in *localInfo) external(loc *hir.Local, visiting map[*hir.Local]bool) bool {
	if loc == nil || visiting[loc] {
		return true
	}
	if in.params[loc] || in.captures[loc] || in.binds[loc] || in.multi[loc] || in.argPassed[loc] || in.capMut[loc] {
		return true
	}
	visiting[loc] = true
	defer delete(visiting, loc)
	for _, v := range in.assigns[loc] {
		if in.exprExternal(v, visiting) {
			return true
		}
	}
	if !in.hasInit[loc] {
		return true
	}
	return in.exprExternal(in.inits[loc], visiting)
}

// exprExternal reports whether expression x's value may have come from
// outside the function's internal definitions. A FuncRef or Closure is
// internal, as is a call whose arguments carry nothing callable from
// outside: the callee's body is credited through dep edges. Anything not
// classified here is external.
func (in *localInfo) exprExternal(x hir.Expr, visiting map[*hir.Local]bool) bool {
	switch e := x.(type) {
	case nil:
		return true
	case *hir.Var:
		return in.external(e.Local, visiting)
	case *hir.FuncRef, *hir.Closure:
		return false
	case *hir.Call:
		for _, a := range e.Args {
			if typeMayCall(a.Type()) && in.exprExternal(a, visiting) {
				return true
			}
		}
		return false
	case *hir.Go:
		for _, a := range e.Args {
			if typeMayCall(a.Type()) && in.exprExternal(a, visiting) {
				return true
			}
		}
		return false
	case *hir.BlockExpr:
		if len(e.Block.Stmts) > 0 || e.Value == nil {
			return true
		}
		return in.exprExternal(e.Value, visiting)
	case *hir.Temp:
		return in.exprExternal(e.X, visiting)
	case *hir.Copy:
		return in.exprExternal(e.Place, visiting)
	case *hir.Move:
		return in.exprExternal(e.Place, visiting)
	case *hir.Borrow:
		return in.exprExternal(e.Place, visiting)
	default:
		return true
	}
}

// collectLocalFuncs records, per local defined in v by a Let whose
// initializer unwraps directly to a known function, that function. A
// local defined twice or assigned later is tainted and dropped.
func collectLocalFuncs(v reflect.Value, m map[*hir.Local]*hir.Func, taint map[*hir.Local]bool) {
	if !v.IsValid() {
		return
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		switch e := v.Interface().(type) {
		case *hir.Let:
			if e.Local != nil {
				if _, dup := m[e.Local]; dup || taint[e.Local] {
					taint[e.Local] = true
					delete(m, e.Local)
				} else if tgt := targetOf(e.Init); tgt != nil {
					m[e.Local] = tgt
				}
			}
		case *hir.Assign:
			if loc := varLocalExpr(e.Place); loc != nil {
				taint[loc] = true
				delete(m, loc)
			}
		case *hir.Func, *hir.Closure:
			return
		}
		if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
			return
		}
		if v.Elem().Kind() == reflect.Struct {
			collectLocalFuncs(v.Elem(), m, taint)
		}
		return
	}
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			collectLocalFuncs(v.Elem(), m, taint)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectLocalFuncs(v.Index(i), m, taint)
		}
	case reflect.Struct:
		vt := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if vt.Field(i).IsExported() {
				collectLocalFuncs(v.Field(i), m, taint)
			}
		}
	}
}

// targetOf unwraps an expression that is directly a known function.
func targetOf(x hir.Expr) *hir.Func {
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.BlockExpr:
			if len(e.Block.Stmts) > 0 || e.Value == nil {
				return nil
			}
			x = e.Value
		case *hir.FuncRef:
			return e.Fn
		case *hir.Closure:
			return e.Fn
		default:
			return nil
		}
	}
	return nil
}

func varLocalExpr(x hir.Expr) *hir.Local {
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Var:
			return e.Local
		default:
			return nil
		}
	}
	return nil
}

// funcUses works out, for every declared function that was instantiated, what
// it reaches. Terminal functions of std cut the walk: their noted services
// are theirs, and what they call below the note does not reach their callers.
func (c *checker) funcUses() map[ast.Pos]FuncUse {
	out := map[ast.Pos]FuncUse{}
	c.candCache = map[*types.Type]candEntry{}
	c.stubCovCache = map[callEdge]bool{}
	c.liveCache = map[liveParamKey]int{}
	defer func() { c.candCache, c.stubCovCache, c.liveCache = nil, nil, nil }()
	var nodes []*hir.Func
	seenNode := map[*hir.Func]bool{}
	for _, h := range c.funcs {
		if h != nil && !seenNode[h] {
			seenNode[h] = true
			nodes = append(nodes, h)
		}
	}
	lateRest := c.resolvePendings()
	svc := map[*hir.Func]uint16{}
	// unkRest is unknown no parameter of the function explains (a user
	// extern, a func value from a field or a local, an uncovered interface
	// stub); unkParam[i] is unknown explained by calling the func value in
	// parameter i, directly or through calls that forwarded it. A caller
	// that supplied a literal closure for parameter i does not inherit
	// that unknown: the literal's body is walked through the dep edge.
	// They are filled by runUnk below, first with no coverage beyond the
	// boxed rule (pass 1) and then, if any stub is clean-covered from
	// pass 1, again with those stubs suppressed (pass 2).
	var unkRest map[*hir.Func]bool
	var unkParam map[*hir.Func]map[int]bool
	terminal := map[*hir.Func]bool{}
	seedRest := map[*hir.Func]bool{}
	for _, h := range nodes {
		if notes, ok := c.terminalNote(h); ok {
			terminal[h] = true
			for _, s := range notes {
				if i := slices.Index(service.All, s); i >= 0 {
					svc[h] |= 1 << uint(i)
				}
			}
			continue
		}
		if c.externSeed(h) || c.ffiSeed(h) || c.indirectRest[h] || lateRest[h] {
			seedRest[h] = true
		}
	}
	bySym := map[string]*hir.Func{}
	for _, h := range nodes {
		bySym[h.Sym] = h
	}
	edgeOf := map[*hir.Func][]*hir.Func{}
	for _, h := range nodes {
		if !terminal[h] && !c.isConv(h) {
			edges := c.useEdges(h)
			for _, df := range c.dropEdges(h, bySym) {
				if df != h && !slices.Contains(edges, df) {
					edges = append(edges, df)
				}
			}
			edgeOf[h] = edges
		}
	}
	// Services do not depend on unknown, so their fixpoint runs alone;
	// the unknown fixpoint then runs on the same edges.
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			var s uint16
			for _, g := range edgeOf[h] {
				s |= svc[g]
			}
			if s != svc[h] {
				svc[h], changed = s, true
			}
		}
	}
	// runUnk is the unknown fixpoint. A stub in covered in addition to the
	// boxed rule does not seed unknown and its unknown does not reach
	// callers: every implementation it can dispatch to is known clean.
	runUnk := func(covered map[*hir.Func]bool) (map[*hir.Func]bool, map[*hir.Func]map[int]bool) {
		rest := map[*hir.Func]bool{}
		param := map[*hir.Func]map[int]bool{}
		for changed := true; changed; {
			changed = false
			for _, h := range nodes {
				if terminal[h] || c.isConv(h) {
					continue
				}
				r := seedRest[h] && !covered[h]
				pm := map[int]bool{}
				for i := range c.indirectParam[h] {
					pm[i] = true
				}
				for _, g := range edgeOf[h] {
					if covered[g] || c.stubCovered(h, g) {
						continue
					}
					if rest[g] {
						r = true
					}
					if len(param[g]) == 0 {
						continue
					}
					rec := c.callArgs[callEdge{h, g}]
					for j := range param[g] {
						if rec != nil && rec.seen[j] && rec.allLit[j] {
							// Every recorded call from h to g supplied a
							// literal for parameter j: its body was walked
							// through a dep edge of h, so g's unknown
							// through j does not reach h.
							continue
						}
						if rec == nil || !rec.seen[j] {
							// h reached g without a recorded direct call
							// supplying j (a closure body, a drop, a boxed
							// credit, a go wrapper): nothing here explains
							// the unknown as one of h's parameters.
							r = true
							continue
						}
						if rec.otherSrc[j] {
							r = true
						}
						for pi := range rec.paramSrc[j] {
							pm[pi] = true
						}
						if !rec.otherSrc[j] && len(rec.paramSrc[j]) == 0 {
							r = true
						}
					}
				}
				if r != rest[h] {
					rest[h], changed = r, true
				}
				if len(pm) != len(param[h]) {
					param[h], changed = pm, true
				} else {
					for i := range pm {
						if !param[h][i] {
							param[h], changed = pm, true
							break
						}
					}
				}
			}
		}
		return rest, param
	}
	unkRest, unkParam = runUnk(nil)
	if clean := c.cleanCoveredStubs(svc, unkRest, unkParam); len(clean) > 0 {
		unkRest, unkParam = runUnk(clean)
	}
	// dist[h][i] is the fewest edges from h to a terminal with service i.
	dist := map[*hir.Func]map[int]int{}
	rev := map[*hir.Func][]*hir.Func{}
	for h, gs := range edgeOf {
		for _, g := range gs {
			rev[g] = append(rev[g], h)
		}
	}
	for i := range service.All {
		bit := uint16(1 << uint(i))
		d := map[*hir.Func]int{}
		var queue []*hir.Func
		for _, h := range nodes {
			if terminal[h] && svc[h]&bit != 0 {
				d[h] = 0
				queue = append(queue, h)
			}
		}
		for qi := 0; qi < len(queue); qi++ {
			cur := queue[qi]
			for _, pre := range rev[cur] {
				if _, ok := d[pre]; !ok {
					d[pre] = d[cur] + 1
					queue = append(queue, pre)
				}
			}
		}
		for h, dd := range d {
			if dist[h] == nil {
				dist[h] = map[int]int{}
			}
			dist[h][i] = dd
		}
	}
	groups := map[ast.Pos][]*hir.Func{}
	for _, h := range nodes {
		if o := c.owners[h]; o.decl != nil {
			groups[o.decl.Pos] = append(groups[o.decl.Pos], h)
		}
	}
	for pos, insts := range groups {
		var bits uint16
		unknown := false
		for _, h := range insts {
			bits |= svc[h]
			unknown = unknown || unkRest[h] || len(unkParam[h]) > 0
		}
		fu := FuncUse{Unknown: unknown}
		for i, name := range service.All {
			if bits>>uint(i)&1 == 0 {
				continue
			}
			fu.Services = append(fu.Services, name)
			best, bestD := (*hir.Func)(nil), -1
			for _, h := range insts {
				if d, ok := dist[h][i]; ok && (bestD < 0 || d < bestD) {
					best, bestD = h, d
				}
			}
			if best != nil && bestD > 0 {
				if chain := c.viaChain(best, i, edgeOf, dist, unkParam); len(chain) > 0 {
					if fu.Via == nil {
						fu.Via = map[string][]string{}
					}
					fu.Via[name] = chain
				}
			}
		}
		out[pos] = fu
	}
	return out
}

// param call kinds, as paramCallKind finds them in a body.
const (
	paramCallNone = iota // no call through the parameter at all
	paramCallDead        // calls through it, but every one is in a branch a constant condition makes dead
	paramCallLive        // a call through it that can run
)

// paramCallValidated reports whether hf can be named as invoking the
// value it received for parameter pj: it calls through pj somewhere
// that can run, or it forwards pj to a callee that does (possibly
// through further forwarding), or that callee is a terminal for service
// i, which may call anything it is handed. unkParam alone is syntactic
// — a call under `if false` seeds it — so a chain may name the hop only
// when this corroborates it. A shape the body scan cannot see (a call
// through an alias local, or inside a nested closure) reads as no call:
// uncorroborated, the hop goes unnamed and the chain falls back to
// walking the distances, never naming it.
func (c *checker) paramCallValidated(h *hir.Func, pj, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool, visiting map[liveParamKey]bool) bool {
	if c.paramCallKind(h, pj) == paramCallLive {
		return true
	}
	key := liveParamKey{h, pj}
	if visiting[key] {
		return false
	}
	visiting[key] = true
	defer delete(visiting, key)
	for _, g := range edgeOf[h] {
		rec := c.callArgs[callEdge{h, g}]
		if rec == nil {
			continue
		}
		for pj2, srcs := range rec.paramSrc {
			if !srcs[pj] || !unkParam[g][pj2] {
				continue
			}
			if dh, ok := dist[g][i]; ok && dh == 0 {
				return true
			}
			if c.paramCallValidated(g, pj2, i, edgeOf, dist, unkParam, visiting) {
				return true
			}
		}
	}
	return false
}

// paramCallKind reports how hf's body calls through its parameter idx:
// live (somewhere that can run), dead (only in branches a constant
// condition makes dead: the then of a constant-false if, the else of a
// constant-true one, the body of a loop with a constant-false
// condition), or none (no call through it the scan can see).
func (c *checker) paramCallKind(hf *hir.Func, idx int) int {
	if hf == nil || idx < 0 || idx >= len(hf.Params) || hf.Body == nil {
		return paramCallNone
	}
	key := liveParamKey{hf, idx}
	if c.liveCache != nil {
		if v, ok := c.liveCache[key]; ok {
			return v
		}
	}
	param := hf.Params[idx]
	constLocals := constBoolLocals(hf.Body)
	constCond := func(x hir.Expr) (bool, bool) {
		return constBoolExpr(x, constLocals, map[*hir.Local]bool{})
	}
	kind := paramCallNone
	var walk func(v reflect.Value, dead bool)
	walk = func(v reflect.Value, dead bool) {
		if kind == paramCallLive || !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.IfStmt:
				cb, isConst := constCond(e.Cond)
				walk(reflect.ValueOf(e.Cond), dead)
				if e.Then != nil {
					walk(reflect.ValueOf(e.Then), dead || (isConst && !cb))
				}
				if e.Else != nil {
					walk(reflect.ValueOf(e.Else), dead || (isConst && cb))
				}
				return
			case *hir.If:
				cb, isConst := constCond(e.Cond)
				walk(reflect.ValueOf(e.Cond), dead)
				if e.Then != nil {
					walk(reflect.ValueOf(e.Then), dead || (isConst && !cb))
				}
				if e.Else != nil {
					walk(reflect.ValueOf(e.Else), dead || (isConst && cb))
				}
				return
			case *hir.Loop:
				bodyDead := dead
				if e.Cond != nil {
					cb, isConst := constCond(e.Cond)
					walk(reflect.ValueOf(e.Cond), dead)
					bodyDead = dead || (isConst && !cb)
				}
				if e.Body != nil {
					walk(reflect.ValueOf(e.Body), bodyDead)
				}
				if e.Post != nil {
					walk(reflect.ValueOf(e.Post), bodyDead)
				}
				return
			case *hir.Call:
				if ptrThroughParam(e.Ptr, param) {
					if dead {
						kind = paramCallDead
					} else {
						kind = paramCallLive
						return
					}
				}
			case *hir.Go:
				if ptrThroughParam(e.Ptr, param) {
					if dead {
						kind = paramCallDead
					} else {
						kind = paramCallLive
						return
					}
				}
			case *hir.Closure, *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem(), dead)
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem(), dead)
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), dead)
			}
		case reflect.Struct:
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i), dead)
				}
			}
		}
	}
	walk(reflect.ValueOf(hf.Body), false)
	if c.liveCache != nil {
		c.liveCache[key] = kind
	}
	return kind
}

// constBoolLocals is the first pass for constBoolExpr: the Let
// initializers of body for locals bound exactly once there — one Let, no
// Assign anywhere in the body, no other binding (LetTuple, pattern), and
// no mut borrow of the local (a &mut escape, or a closure capturing it by
// mut borrow, may rewrite it unseen). Anything else is absent, so a
// condition on it reads as unknown, never as a constant.
func constBoolLocals(body *hir.Block) map[*hir.Local]hir.Expr {
	inits := map[*hir.Local]hir.Expr{}
	tainted := map[*hir.Local]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Let:
				if e.Local != nil {
					if _, dup := inits[e.Local]; dup {
						tainted[e.Local] = true
					} else {
						inits[e.Local] = e.Init
					}
				}
			case *hir.LetTuple:
				for _, l := range e.Locals {
					if l != nil {
						tainted[l] = true
					}
				}
			case *hir.BindPat:
				if e.Local != nil {
					tainted[e.Local] = true
				}
			case *hir.Assign:
				if loc := varLocalExpr(e.Place); loc != nil {
					tainted[loc] = true
				}
			case *hir.Borrow:
				if e.Mut {
					if loc := varLocalExpr(e.Place); loc != nil {
						tainted[loc] = true
					}
				}
			case *hir.Closure:
				for _, a := range e.Captured {
					if b, ok := a.(*hir.Borrow); ok && b.Mut {
						if loc := varLocalExpr(b.Place); loc != nil {
							tainted[loc] = true
						}
					}
				}
				return
			case *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(hir.BindPat{}) && v.CanInterface() {
				if bp, ok := v.Interface().(hir.BindPat); ok && bp.Local != nil {
					tainted[bp.Local] = true
				}
			}
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(body))
	for loc := range tainted {
		delete(inits, loc)
	}
	return inits
}

// constBoolExpr reports the constant boolean value of x, through temps,
// conversions, bare blocks, negations and place reads (copy, move, borrow,
// deref), when x is one. A Var resolves through locals (see
// constBoolLocals) to its single Let initializer, recursively, so
// `b := false; if b` and `c := b; if c` fold as the literal does.
func constBoolExpr(x hir.Expr, locals map[*hir.Local]hir.Expr, visiting map[*hir.Local]bool) (bool, bool) {
	for x != nil {
		switch e := x.(type) {
		case *hir.Const:
			b, ok := e.V.(bool)
			return b, ok
		case *hir.Var:
			if e.Local == nil || visiting[e.Local] {
				return false, false
			}
			init, ok := locals[e.Local]
			if !ok {
				return false, false
			}
			visiting[e.Local] = true
			b, isConst := constBoolExpr(init, locals, visiting)
			delete(visiting, e.Local)
			return b, isConst
		case *hir.Temp:
			x = e.X
		case *hir.Conv:
			x = e.X
		case *hir.Copy:
			x = e.Place
		case *hir.Move:
			x = e.Place
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.BlockExpr:
			if e.Block == nil || len(e.Block.Stmts) > 0 || e.Value == nil {
				return false, false
			}
			x = e.Value
		case *hir.Unary:
			if e.Op != "!" {
				return false, false
			}
			b, ok := constBoolExpr(e.X, locals, visiting)
			return !b, ok
		default:
			return false, false
		}
	}
	return false, false
}

// ptrThroughParam reports whether x is exactly param, through borrows,
// derefs, copies, moves and temps.
func ptrThroughParam(x hir.Expr, param *hir.Local) bool {
	for x != nil {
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
			return e.Local == param
		default:
			return false
		}
	}
	return false
}

// viaChain is the chain from start to a terminal with service i, without
// start itself. It prefers the calls start actually made: when a recorded
// call supplied a literal closure for a parameter the callee calls
// through, the walk routes through that callee first and then through the
// literal (pending), naming the helpers in between. Otherwise it walks
// down the distances, preferring recorded direct calls. A literal
// supplied through a local variable has no recorded target, so such a
// chain may still name only the terminal. If no route reaches a terminal,
// no chain is reported. Empty and repeated names are skipped, as in
// reached.
func (c *checker) viaChain(start *hir.Func, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool) []string {
	var walk []*hir.Func
	pending := map[int]*hir.Func{}
	for cur := start; cur != nil; {
		walk = append(walk, cur)
		if d, ok := dist[cur][i]; ok && d == 0 {
			break
		}
		next, nextPending := c.chainStep(cur, i, pending, edgeOf, dist, unkParam)
		if next == nil {
			break
		}
		pending = nextPending
		cur = next
		if len(walk) > len(edgeOf)+2 {
			break
		}
	}
	if len(walk) == 0 {
		return nil
	}
	if d, ok := dist[walk[len(walk)-1]][i]; !ok || d != 0 {
		return nil
	}
	var chain []string
	for _, h := range walk[1:] {
		name := c.owners[h].name()
		if name != "" && (len(chain) == 0 || chain[len(chain)-1] != name) {
			chain = append(chain, name)
		}
	}
	return chain
}

// chainStep picks the next hop from cur, and the literal pending for it: a
// literal closure supplied for a parameter of the next hop that an earlier
// hop's recorded call provided.
func (c *checker) chainStep(cur *hir.Func, i int, pending map[int]*hir.Func, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool) (*hir.Func, map[int]*hir.Func) {
	// cur calls through a parameter a literal was supplied for: route
	// through a recorded forwarding call if there is one, else straight
	// to the literal. A cur with no distance to this service (a terminal
	// for another service, like os.Walk handed a literal) can only reach
	// it through the literal.
	_, curHasD := dist[cur][i]
	for j, lit := range pending {
		if !unkParam[cur][j] && curHasD {
			continue
		}
		// A forwarding hop may be named only if it actually invokes the
		// parameter it receives (its unkParam for that index, possibly
		// through its own forwarding, and a live call through it in its
		// body — unkParam alone is syntactic, seeded even under
		// `if false`) and, when it has a distance to this service of
		// its own, the literal is the next step toward it. A hop that
		// never calls the value must not be named as its invoker.
		for _, h := range edgeOf[cur] {
			rec := c.callArgs[callEdge{cur, h}]
			if rec == nil {
				continue
			}
			for pj := range rec.paramSrc {
				if !rec.paramSrc[pj][j] || !unkParam[h][pj] {
					continue
				}
				if dh, ok := dist[h][i]; !ok || dh != 0 {
					if !c.paramCallValidated(h, pj, i, edgeOf, dist, unkParam, map[liveParamKey]bool{}) {
						continue
					}
				}
				if dh, ok := dist[h][i]; ok && dh > 0 {
					if dl, ok := dist[lit][i]; !ok || dl != dh-1 {
						continue
					}
				}
				return h, map[int]*hir.Func{pj: lit}
			}
		}
		return lit, map[int]*hir.Func{}
	}
	d, hasD := dist[cur][i]
	// A recorded call supplied a literal that reaches the service one
	// step closer: name the callee actually called, then the literal.
	// The callee must actually invoke that parameter (or be a terminal
	// for this service itself): a first recorded hop that never calls
	// the value it was handed must not be named as its invoker, and
	// unkParam alone does not prove invocation — a call under
	// `if false` seeds it without ever running.
	if hasD {
		for _, h := range edgeOf[cur] {
			rec := c.callArgs[callEdge{cur, h}]
			if rec == nil {
				continue
			}
			hTerm := false
			if dh, ok := dist[h][i]; ok && dh == 0 {
				hTerm = true
			}
			for pj, hfs := range rec.litFns {
				if !hTerm && (!unkParam[h][pj] || !c.paramCallValidated(h, pj, i, edgeOf, dist, unkParam, map[liveParamKey]bool{})) {
					continue
				}
				var sorted []*hir.Func
				for hf := range hfs {
					sorted = append(sorted, hf)
				}
				slices.SortFunc(sorted, func(a, b *hir.Func) int { return strings.Compare(a.Sym, b.Sym) })
				for _, hf := range sorted {
					if dd, ok := dist[hf][i]; ok && dd == d-1 {
						return h, map[int]*hir.Func{pj: hf}
					}
				}
			}
		}
	}
	// Down the distances, preferring a recorded direct call.
	if hasD && d > 0 {
		var best *hir.Func
		for _, g := range edgeOf[cur] {
			if dd, ok := dist[g][i]; !ok || dd != d-1 {
				continue
			}
			if c.callArgs[callEdge{cur, g}] != nil {
				return g, map[int]*hir.Func{}
			}
			if best == nil {
				best = g
			}
		}
		if best != nil {
			return best, map[int]*hir.Func{}
		}
	}
	return nil, nil
}
