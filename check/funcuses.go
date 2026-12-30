package check

import (
	"maps"
	"slices"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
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

// useEdges are the edges funcUses walks from h: what h calls, without the
// vtable methods it depended on only for boxing. Boxing alone (constructing and
// returning a value) earns no credit: nothing is called. See closeNeeds.
func (c *checker) useEdges(h *hir.Func) []*hir.Func {
	var out []*hir.Func
	for _, g := range c.deps[h] {
		if !c.boxDeps[h][g] && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// funcUses works out, for every declared function that was instantiated, what
// it reaches. Terminal functions of std cut the walk: their noted services
// are theirs, and what they call below the note does not reach their callers.
// broken says that the program has errors, so there is no MIR to see the drops in.
func (c *checker) funcUses(broken bool) map[ast.Pos]FuncUse {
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
	edgeOf := map[*hir.Func][]*hir.Func{}
	captured := map[callEdge][]hir.Expr{}
	for _, h := range nodes {
		if !terminal[h] && !c.isConv(h) {
			edgeOf[h] = c.useEdges(h)
			closureCaptures(h, captured)
		}
	}
	// Adds the edges of the drops and of the interface values.
	given := c.closeNeeds(nodes, terminal, edgeOf, broken)
	bound := c.dispatchesBound(nodes)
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
	// unkRest is unknown no parameter of the function explains (a user
	// extern, a func value from a field or a local); unkParam[i] is unknown
	// explained by calling the func value in parameter or capture i, directly
	// or through calls that forwarded it. A caller that supplied a literal
	// closure for parameter i does not inherit that unknown: the literal's
	// body is walked through the dep edge.
	unkRest := map[*hir.Func]bool{}
	unkParam := map[*hir.Func]map[int]bool{}
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			r := seedRest[h]
			pm := map[int]bool{}
			for i := range c.indirectParam[h] {
				pm[i] = true
			}
			for _, g := range edgeOf[h] {
				if unkRest[g] {
					r = true
				}
				if len(unkParam[g]) == 0 {
					continue
				}
				rec := c.callArgs[callEdge{h, g}]
				for j := range unkParam[g] {
					if j >= len(g.Params) {
						// A closure calling what it captured: from h,
						// that is what h captured it from.
						if caps := captured[callEdge{h, g}]; j-len(g.Params) < len(caps) {
							if i, ok := sourceOf(h, caps[j-len(g.Params)]); ok {
								pm[i] = true
								continue
							}
						}
						r = true
						continue
					}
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
			if r != unkRest[h] {
				unkRest[h], changed = r, true
			}
			if !maps.Equal(pm, unkParam[h]) {
				unkParam[h], changed = pm, true
			}
		}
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
		if o := c.owners[h]; o.decl != nil && !terminal[h] {
			groups[o.decl.Pos] = append(groups[o.decl.Pos], h)
		}
	}
	for pos, insts := range groups {
		var bits uint16
		unknown := false
		for _, h := range insts {
			bits |= svc[h]
			unknown = unknown || unkRest[h] || len(unkParam[h]) > 0 || given[h] || bound[h] || broken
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

// viaChain names the functions on a shortest way from start to a terminal with
// service i, start left out. Functions without a name (func literals) and
// repeated names are skipped, as in reached.
func (c *checker) viaChain(start *hir.Func, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int) []string {
	var chain []string
	for cur := start; dist[cur][i] > 0; {
		for _, g := range edgeOf[cur] {
			if d, ok := dist[g][i]; ok && d == dist[cur][i]-1 {
				cur = g
				break
			}
		}
		name := c.owners[cur].name()
		if name != "" && (len(chain) == 0 || chain[len(chain)-1] != name) {
			chain = append(chain, name)
		}
	}
	return chain
}
