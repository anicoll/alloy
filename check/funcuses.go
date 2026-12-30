package check

import (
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

// stubCovered reports whether h, which calls the interface dispatch stub g,
// boxed a value as that interface itself, so the implementations were found
// through h's boxed edges and the stub's unknown adds nothing.
func (c *checker) stubCovered(h, g *hir.Func) bool {
	t, ok := c.ifaceStubs[g]
	if !ok {
		return false
	}
	for _, b := range c.boxed[h] {
		if b.iface == t {
			return true
		}
	}
	return false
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
	unk := map[*hir.Func]bool{}
	terminal := map[*hir.Func]bool{}
	seedUnk := map[*hir.Func]bool{}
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
		if c.externSeed(h) || c.indirect[h] {
			seedUnk[h] = true
		}
	}
	edgeOf := map[*hir.Func][]*hir.Func{}
	for _, h := range nodes {
		if !terminal[h] && !c.isConv(h) {
			edgeOf[h] = c.edges(h)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			var s uint16
			u := seedUnk[h]
			for _, g := range edgeOf[h] {
				s |= svc[g]
				if unk[g] && !c.stubCovered(h, g) {
					u = true
				}
			}
			if s != svc[h] {
				svc[h], changed = s, true
			}
			if u != unk[h] {
				unk[h], changed = u, true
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
		if o := c.owners[h]; o.decl != nil {
			groups[o.decl.Pos] = append(groups[o.decl.Pos], h)
		}
	}
	for pos, insts := range groups {
		var bits uint16
		unknown := false
		for _, h := range insts {
			bits |= svc[h]
			unknown = unknown || unk[h]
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
			if dist[g][i] == d-1 {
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
