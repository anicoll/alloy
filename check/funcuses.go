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
// The implementations a stub for method k of t can dispatch to are the
// concretes of the (t, T) vtables: a value of t is created only where a
// concrete is boxed as t or as an interface convertible to t, boxing
// builds that vtable, and finishConvs builds the (t, T) vtable for every
// such boxing before funcUses runs. A type that merely implements t but
// was never boxed as t or a convertible interface — ifaceCandidates also
// lists those — can never be dispatched to, so it does not block coverage.
// A dispatchable T whose (t, T) vtable is missing (its build failed) does
// block it, as does any whose k-th entry is not clean in the pass-1
// results: no services, and not unknown. The k-th entry is the method's,
// as vtable entries are built in the interface's method order — the order
// k indexes — checked here by the entry's name.
//
// Two passes are sound together because coverage only shrinks unknown:
// pass 1, with boxed coverage alone, over-approximates unknown, so a
// method clean in pass 1 is clean in truth. Suppressing clean-covered
// stubs in pass 2 therefore removes only unknown that cannot happen; a
// stub missed in pass 2 stays unknown. Coverage is not iterated to a
// fixpoint.
func (c *checker) cleanCoveredStubs(svc map[*hir.Func]uint16, unkRest map[*hir.Func]bool, unkParam map[*hir.Func]map[int]bool) map[*hir.Func]bool {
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
		name := info.all[k].d.Name
		reaches := map[*types.Type]bool{}
		covered := true
		seen := map[*types.Type]bool{}
		for _, v := range c.vtables {
			u := v.Iface
			if u != t {
				r, ok := reaches[u]
				if !ok {
					r = slices.Contains(c.convertible(u), t)
					reaches[u] = r
				}
				if !r {
					continue
				}
			}
			T := v.Concrete
			if seen[T] {
				continue
			}
			seen[T] = true
			i, ok := c.vtableIdx[vtableKey{t, T}]
			if !ok {
				covered = false
				break
			}
			methods := c.vtables[i].Methods
			if k >= len(methods) || methods[k] == nil || !strings.HasSuffix(methods[k].Sym, "."+name) {
				covered = false
				break
			}
			hf := methods[k]
			if svc[hf] != 0 || unkRest[hf] || len(unkParam[hf]) > 0 {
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

// boxesAs reports whether h boxed a value of cand's type as the interface t,
// or as an interface that converts to t. A candidate resolved from a method's
// receiver may be a generic type uninstantiated, which any instantiation of
// the same declared type counts for.
func (c *checker) boxesAs(h *hir.Func, cand, t *types.Type) bool {
	for _, b := range c.boxed[h] {
		if b.iface != t && !slices.Contains(c.convertible(b.iface), t) {
			continue
		}
		if b.t == cand {
			return true
		}
		if o := origin(cand); o != nil && origin(b.t) == o {
			return true
		}
	}
	return false
}

// ifaceCandidates are the types that could be boxed as the interface t in
// this program: the concrete types of its vtables, the types boxed as it
// anywhere, and every type that has all its methods.
func (c *checker) ifaceCandidates(t *types.Type) []*types.Type {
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
		return out
	}
	for _, bm := range info.all {
		for _, fo := range c.methods[bm.d.Name] {
			if fo.recv == nil || fo.pkg == nil {
				continue
			}
			// A generic receiver resolves half-way without its type
			// arguments, which must not become errors of the program.
			n := len(c.d.Diags)
			cand := c.resolve(&tscope{pkg: fo.pkg, file: fo.file}, fo.recv)
			ok := cand != c.bad && !seen[cand] && c.implementsAll(cand, t, info)
			c.d.Diags = c.d.Diags[:n]
			if !ok {
				continue
			}
			add(cand)
		}
	}
	return out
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
// interface to.
func (c *checker) depsStub(h *hir.Func, to *types.Type) bool {
	for _, g := range c.deps[h] {
		if c.ifaceStubs[g] == to {
			return true
		}
	}
	return false
}

// dropEdges are the drop methods of user types in the types of h's parameters
// and locals. Drops are emitted by the code generator from the types alone,
// so no call is on record in deps; a function that merely holds such a value
// may move it out instead of dropping it, which overstates what it reaches.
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
	for _, p := range h.Params {
		walk(p.Type, seenT)
	}
	for _, p := range h.Captures {
		walk(p.Type, seenT)
	}
	locals := map[*hir.Local]bool{}
	collectLocals(reflect.ValueOf(h.Body), locals)
	for l := range locals {
		walk(l.Type, seenT)
	}
	return out
}

// userDrop reports whether df is the drop method a user wrote for a type.
func (c *checker) userDrop(df *hir.Func) bool {
	o := c.owners[df]
	return o.decl != nil && o.decl.Name == "drop" && o.pkg != nil && o.pkg.kind == pkgUser
}

// collectLocals gathers every *hir.Local reachable from v, through pointers,
// interfaces and slices. Struct fields that cannot be read are skipped.
func collectLocals(v reflect.Value, out map[*hir.Local]bool) {
	if !v.IsValid() {
		return
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		if l, ok := v.Interface().(*hir.Local); ok {
			out[l] = true
			return
		}
		// Types and other functions are not part of this body, and their
		// graphs cycle.
		if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
			return
		}
		if v.Elem().Kind() == reflect.Struct {
			collectLocals(v.Elem(), out)
		}
		return
	}
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			collectLocals(v.Elem(), out)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectLocals(v.Index(i), out)
		}
	case reflect.Struct:
		vt := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if vt.Field(i).IsExported() {
				collectLocals(v.Field(i), out)
			}
		}
	}
}

// funcUses works out, for every declared function that was instantiated, what
// it reaches. Terminal functions of std cut the walk: their noted services
// are theirs, and what they call below the note does not reach their callers.
func (c *checker) funcUses() map[ast.Pos]FuncUse {
	out := map[ast.Pos]FuncUse{}
	var nodes []*hir.Func
	seenNode := map[*hir.Func]bool{}
	for _, h := range c.funcs {
		if h != nil && !seenNode[h] {
			seenNode[h] = true
			nodes = append(nodes, h)
		}
	}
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
		if c.externSeed(h) || c.ffiSeed(h) || c.indirectRest[h] {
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
				if chain := c.viaChain(best, i, edgeOf, dist); len(chain) > 0 {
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

// viaChain is the shortest chain from start to a terminal with service i,
// walking down the distances, without start itself. Empty and repeated names
// are skipped, as in reached.
func (c *checker) viaChain(start *hir.Func, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int) []string {
	var walk []*hir.Func
	for cur := start; cur != nil; {
		walk = append(walk, cur)
		d, ok := dist[cur][i]
		if !ok || d == 0 {
			break
		}
		var next *hir.Func
		for _, g := range edgeOf[cur] {
			if dd, ok := dist[g][i]; ok && dd == d-1 {
				next = g
				break
			}
		}
		cur = next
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
