package region

import (
	"fmt"
	gotypes "go/types"
	"maps"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

// Analyse infers region plans for every function in scope. It builds a
// shared analysis context; callers running several analyses over one
// load should use AnalyseWith.
func Analyse(prog *load.Program, version string) *Report {
	return AnalyseWith(analysis.Build(prog), version)
}

// AnalyseWith is Analyse over an existing shared context.
func AnalyseWith(ctx *analysis.Context, version string) *Report {
	prog := ctx.Prog
	g := ctx.Graph
	sums := ctx.Summaries
	rep := &Report{Tool: "golife", SchemaVersion: SchemaVersion, Version: version, Fingerprint: prog.Fingerprint, Build: prog.Build, Regions: []Plan{}}
	// Producer results are resolved first: a function returning the fresh
	// result of another producer is itself a producer.
	type found struct {
		plans     []Plan
		consumers []*pendingConsumer
	}
	in := map[*ssa.Function]found{}
	summarise(g, sums, func(fa *funcAnalysis) {
		plans, consumers := fa.plans()
		in[fa.fn] = found{plans, consumers}
	})
	var consumers []*pendingConsumer
	for _, fn := range g.Functions {
		rep.Regions = append(rep.Regions, in[fn].plans...)
		consumers = append(consumers, in[fn].consumers...)
	}
	linkProducers(rep, consumers)
	authorise(ctx, rep)
	sort.SliceStable(rep.Regions, func(i, j int) bool { return rep.Regions[i].ID < rep.Regions[j].ID })
	for i := range rep.Regions {
		p := &rep.Regions[i]
		p.shorten()
		rep.Summary.Regions++
		switch p.Properties.Eligibility {
		case Eligible:
			rep.Summary.Eligible++
		case EligibleConditional:
			rep.Summary.Conditional++
		default:
			rep.Summary.Declined++
		}
		if len(p.Cycles) > 0 {
			rep.Summary.Cyclic++
		}
	}
	return rep
}

// reg is a candidate region before assessment.
type reg struct {
	roots   []*node
	members []*node // includes roots
	shared  []*node // members reachable from another root component, or maybe from there
	cohort  bool
}

type pendingConsumer struct {
	id string
	fn string
}

func (fa *funcAnalysis) candidate(n *node) bool {
	if n.external || n.cell {
		return false
	}
	switch n.kind {
	case "alloc", "make_slice", "make_map", "call_result", "call_child", "append":
		return true
	}
	return false
}

// owns reports whether h, an allocation, has a reference to the allocation v that is
// not only assumed.
func (fa *funcAnalysis) owns(h, v *node) bool {
	return fa.candidate(h) && fa.candidate(v) && !has(fa.assumedOf[h], v)
}

// owned returns the candidates that h owns.
func (fa *funcAnalysis) owned(h *node) []*node {
	var out []*node
	for _, v := range sortedNodes(h.contents) {
		if fa.owns(h, v) {
			out = append(out, v)
		}
	}
	return out
}

func (fa *funcAnalysis) plans() ([]Plan, []*pendingConsumer) {
	var cand []*node
	for _, n := range fa.nodes {
		if fa.candidate(n) {
			cand = append(cand, n)
		}
	}
	if len(cand) == 0 {
		return nil, nil
	}
	comp, comps := scc(cand, fa)
	// Condensation in-degree.
	indeg := map[int]int{}
	for _, h := range cand {
		for _, v := range fa.owned(h) {
			if comp[h] != comp[v] {
				indeg[comp[v]]++
			}
		}
	}
	var regs []*reg
	reach := map[*node][]*reg{}
	for ci, nodes := range comps {
		if indeg[ci] > 0 {
			continue
		}
		r := &reg{roots: nodes}
		seen := map[*node]bool{}
		var walk func(n *node)
		walk = func(n *node) {
			if seen[n] {
				return
			}
			seen[n] = true
			r.members = append(r.members, n)
			for _, v := range fa.owned(n) {
				walk(v)
			}
		}
		for _, n := range nodes {
			walk(n)
		}
		sort.Slice(r.members, func(i, j int) bool { return r.members[i].id < r.members[j].id })
		regs = append(regs, r)
		for _, m := range r.members {
			reach[m] = append(reach[m], r)
		}
	}
	maybe := map[*node][]*node{} // who may hold a candidate besides its owners
	for _, h := range cand {
		for v := range h.contents {
			if fa.candidate(v) && !fa.owns(h, v) {
				maybe[v] = append(maybe[v], h)
			}
		}
	}
	for _, r := range regs {
		outside := func(h *node) bool { return !slices.Contains(reach[h], r) }
		for _, m := range r.members {
			if len(reach[m]) > 1 || !fa.leadsAll(m, r) && slices.ContainsFunc(maybe[m], outside) {
				r.shared = append(r.shared, m)
			}
		}
	}

	var plans []Plan
	var pending []*pendingConsumer
	type assessed struct {
		r *reg
		p *Plan
		a *assessment
	}
	var all []assessed
	for _, r := range regs {
		p, a := fa.assess(r)
		all = append(all, assessed{r, &p, a})
	}
	// Cohorts: iteration-confined, escape-free regions sharing a loop.
	byLoop := map[*ssa.BasicBlock][]assessed{}
	for _, as := range all {
		// Storage with pointers from behind which a callee lets something leave stays
		// out: a cohort with it could not be reused, and it could not be reused itself.
		opened := !as.a.pointerFree && slices.ContainsFunc(as.r.members, func(n *node) bool { return n.opened })
		if as.a.iterationConfined() && !opened {
			byLoop[as.a.loopHeader] = append(byLoop[as.a.loopHeader], as)
		}
	}
	inCohort := map[*reg]string{}
	var headers []*ssa.BasicBlock
	for h := range byLoop {
		headers = append(headers, h)
	}
	sort.Slice(headers, func(i, j int) bool { return headers[i].Index < headers[j].Index })
	var cohorts []Plan
	for _, h := range headers {
		group := byLoop[h]
		if len(group) < 2 {
			continue
		}
		merged := &reg{cohort: true}
		for _, as := range group {
			merged.roots = append(merged.roots, as.r.roots...)
			merged.members = append(merged.members, as.r.members...)
		}
		sort.Slice(merged.members, func(i, j int) bool { return merged.members[i].id < merged.members[j].id })
		cp, _ := fa.assess(merged)
		cp.Kind = KindCohort
		for _, as := range group {
			inCohort[as.r] = cp.ID
		}
		cohorts = append(cohorts, cp)
	}
	for _, as := range all {
		p := *as.p
		singleton := len(as.r.members) == 1 && as.r.roots[0].kind != "call_result" && len(as.r.roots) == 1 && !hasCycle(as.r, fa)
		if singleton && inCohort[as.r] == "" {
			continue
		}
		if c, ok := inCohort[as.r]; ok {
			p.Cohort = c
		}
		if as.r.roots[0].kind == "call_result" && as.r.roots[0].producer != nil {
			plans = append(plans, p)
			pending = append(pending, &pendingConsumer{id: p.ID, fn: as.r.roots[0].producer.String()})
			continue
		}
		plans = append(plans, p)
	}
	plans = append(plans, cohorts...)
	return plans, pending
}

// leadsAll reports whether m stands for the whole region r: it is the root, or, of the
// roots of a cycle, one that leads to all others by references that are there on every
// path. Whoever holds another member holds a child.
func (fa *funcAnalysis) leadsAll(m *node, r *reg) bool {
	if !slices.Contains(r.roots, m) {
		return false
	}
	if len(r.roots) == 1 || r.cohort {
		return true
	}
	seen := nset{}
	for due := []*node{m}; len(due) > 0; {
		n := due[len(due)-1]
		due = due[:len(due)-1]
		if seen.add(n) {
			due = append(due, fa.always()[n]...)
		}
	}
	return !slices.ContainsFunc(r.roots, func(o *node) bool { return !has(seen, o) })
}

// always returns the references that are there whenever control gets to the end: a
// store of the allocation itself into the other itself, neither in a loop nor under a
// condition, that nothing overwrites.
func (fa *funcAnalysis) always() map[*node][]*node {
	if fa.sure != nil {
		return fa.sure
	}
	type field struct {
		of *node
		at int // -1 for all
	}
	stores := map[field][]ssa.Instruction{}
	refs := map[ssa.Instruction]*node{}
	changed := maps.Clone(fa.written)
	changed.addAll(fa.taken)
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			switch x := ins.(type) {
			case *ssa.Store:
				h, at := fa.allocOf(x.Addr), -1
				if f, ok := x.Addr.(*ssa.FieldAddr); ok {
					if at = f.Field; fa.byIns[asInstr(f.X)] == nil {
						at = -1 // a field of a field
					}
				}
				if h != nil && trackedType(x.Val.Type()) {
					stores[field{h, at}] = append(stores[field{h, at}], ins)
					refs[ins] = fa.allocOf(x.Val)
				} else if trackedType(x.Val.Type()) {
					changed.addAll(fa.get(x.Addr))
				}
			case *ssa.MapUpdate:
				changed.addAll(fa.get(x.Map))
			}
		}
	}
	fa.sure = map[*node][]*node{}
	for f, all := range stores {
		v := refs[all[0]]
		if v != nil && f.at >= 0 && len(all) == 1 && len(stores[field{f.of, -1}]) == 0 && !has(changed, f.of) && !fa.factsOf(all[0].Block()).dynamic {
			fa.sure[f.of] = append(fa.sure[f.of], v)
		}
	}
	return fa.sure
}

// allocOf returns the allocation that v always refers to, nil if there is none.
func (fa *funcAnalysis) allocOf(v ssa.Value) *node {
	for {
		switch x := v.(type) {
		case *ssa.FieldAddr:
			v = x.X
		case *ssa.MakeInterface:
			v = x.X
		case *ssa.ChangeType:
			v = x.X
		case *ssa.ChangeInterface:
			v = x.X
		default:
			return fa.byIns[asInstr(v)]
		}
	}
}

func asInstr(v ssa.Value) ssa.Instruction {
	ins, _ := v.(ssa.Instruction)
	return ins
}

func hasCycle(r *reg, fa *funcAnalysis) bool {
	for _, n := range r.members {
		for _, v := range fa.owned(n) {
			if v == n {
				return true
			}
		}
	}
	return false
}

// scc computes strongly connected components of the ownership graph
// restricted to cand.
func scc(cand []*node, fa *funcAnalysis) (map[*node]int, [][]*node) {
	index := 0
	idx := map[*node]int{}
	low := map[*node]int{}
	on := map[*node]bool{}
	var stack []*node
	comp := map[*node]int{}
	var comps [][]*node
	var strong func(v *node)
	strong = func(v *node) {
		idx[v], low[v] = index, index
		index++
		stack = append(stack, v)
		on[v] = true
		for _, w := range fa.owned(v) {
			if _, ok := idx[w]; !ok {
				strong(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if on[w] && idx[w] < low[v] {
				low[v] = idx[w]
			}
		}
		if low[v] == idx[v] {
			var c []*node
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[w] = false
				comp[w] = len(comps)
				c = append(c, w)
				if w == v {
					break
				}
			}
			sort.Slice(c, func(i, j int) bool { return c[i].id < c[j].id })
			comps = append(comps, c)
		}
	}
	for _, v := range cand {
		if _, ok := idx[v]; !ok {
			strong(v)
		}
	}
	return comp, comps
}

// assessment carries the facts a plan was derived from.
type assessment struct {
	returned     bool
	rootEsc      []escape
	childEsc     []escape
	carried      []string
	outside      bool
	spans        bool
	taken        bool // others may have a reference to a child, loaded through a root
	replaced     []string
	loopHeader   *ssa.BasicBlock
	loopBlocks   map[*ssa.BasicBlock]bool
	safetyNeeds  string
	pointerFree  bool
	escapeAdmits bool
}

// iterationConfined reports a region proven confined to one loop iteration
// with no escape of any kind.
func (a *assessment) iterationConfined() bool {
	return a.loopHeader != nil && !a.returned && len(a.rootEsc) == 0 && len(a.childEsc) == 0 && len(a.carried) == 0 && !a.outside && !a.spans
}

func (fa *funcAnalysis) nodeID(n *node) string {
	if n.site != nil {
		return n.site.ID
	}
	switch n.kind {
	case "append":
		return fmt.Sprintf("%s#append@%s", fa.fn.String(), n.label)
	case "call_child":
		return fmt.Sprintf("%s#callchild@%s", fa.fn.String(), n.label)
	}
	return fmt.Sprintf("%s#call@%s", fa.fn.String(), n.label)
}

func (fa *funcAnalysis) member(n *node, role string, root *node) Member {
	m := Member{Site: fa.nodeID(n), Kind: n.kind, Role: role, Multiplicity: MultiplicityOne, PointerFree: pointerFree(n)}
	if n.site != nil {
		m.Position, m.Object, m.Elem = n.site.Position, n.site.Object, elemOf(n)
	} else {
		m.Position = n.label
		switch n.kind {
		case "append":
			m.Object = "slice backing array grown by append"
		case "call_child":
			m.Object = "child reachable from a result of " + n.producer.String()
		default:
			m.Object = "fresh result of " + n.producer.String()
		}
	}
	if n.lastUse.IsValid() {
		m.LastUse = fa.g.Prog.SSA.Fset.Position(n.lastUse).String()
	}
	if n.block != nil && root != nil {
		// A site in a deeper loop than the root can create many objects.
		if rb := root.block; rb != nil {
			_, nl, _ := iterlife.InnermostLoop(n.block)
			_, rl, _ := iterlife.InnermostLoop(rb)
			if nl != nil && (rl == nil || len(nl) < len(rl) || !sameLoop(nl, rl)) {
				m.Multiplicity = MultiplicityMany
			}
			if rl == nil && n.site != nil && n.site.InLoop {
				m.Multiplicity = MultiplicityMany
			}
		}
	}
	for _, v := range fa.owned(n) {
		m.Holds = append(m.Holds, fa.nodeID(v))
	}
	return m
}

func sameLoop(a, b map[*ssa.BasicBlock]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func elemOf(n *node) string {
	switch x := n.site.Instr.(type) {
	case *ssa.MakeSlice:
		if sl, ok := x.Type().Underlying().(*gotypes.Slice); ok {
			return sl.Elem().String()
		}
	case *ssa.Alloc:
		if p, ok := x.Type().Underlying().(*gotypes.Pointer); ok {
			return p.Elem().String()
		}
	}
	return ""
}

func pointerFree(n *node) bool {
	if n.site == nil {
		return false
	}
	switch x := n.site.Instr.(type) {
	case *ssa.MakeSlice:
		if sl, ok := x.Type().Underlying().(*gotypes.Slice); ok {
			return !flow.TypeHasPointer(sl.Elem())
		}
	case *ssa.Alloc:
		if p, ok := x.Type().Underlying().(*gotypes.Pointer); ok {
			return !flow.TypeHasPointer(p.Elem())
		}
	}
	return false
}

func (fa *funcAnalysis) assess(r *reg) (Plan, *assessment) {
	a := &assessment{}
	rootSet := map[*node]bool{}
	for _, n := range r.roots {
		rootSet[n] = true
	}
	first := r.roots[0]
	p := Plan{Function: fa.fn.String(), Kind: KindAggregate, Strategy: "retain_gc", Properties: Properties{OwnershipClosure: Unknown, LifetimeSafety: Unknown, BoundedRetention: Unknown, ReclamationProgress: Unknown, Eligibility: Declined}}
	if first.kind == "call_result" {
		p.Kind = KindConsumer
	}
	if r.cohort {
		p.Kind = KindCohort
	}
	rootPos := first.label
	if first.site != nil {
		rootPos = first.site.Position
	}
	p.ID = fmt.Sprintf("%s#region@%s", fa.fn.String(), rootPos)
	if r.cohort {
		p.ID = fmt.Sprintf("%s#cohort@%s", fa.fn.String(), rootPos)
	}
	for _, n := range r.roots {
		p.Roots = append(p.Roots, fa.nodeID(n))
	}
	memberSet := map[*node]bool{}
	for _, m := range r.members {
		memberSet[m] = true
	}
	for _, m := range r.members {
		role := RoleMember
		if rootSet[m] {
			role = RoleRoot
		}
		p.Members = append(p.Members, fa.member(m, role, first))
	}
	for _, m := range r.shared {
		a.spans = true
		_ = m
	}
	// Escapes. What a root leads to leaves with it. Only an escape of a member by
	// itself is one of a child, unless it goes to a holder that has a root as well:
	// that is the same alias. A cohort is made of regions without any.
	whole, with := map[*node]bool{}, map[holding]bool{}
	for _, m := range r.roots {
		if len(m.esc) == 0 || !fa.leadsAll(m, r) {
			continue
		}
		whole[m] = true
		for _, e := range m.esc {
			with[e.holding()] = e.into != nil
		}
	}
	for _, m := range r.members {
		for _, e := range m.esc {
			child := !whole[m] && (e.more || !with[e.holding()])
			if child {
				a.childEsc = append(a.childEsc, e)
			}
			switch {
			case !rootSet[m]:
			case e.kind == escReturned:
				a.returned = true
			default: // a node of a cycle may be both
				a.rootEsc = append(a.rootEsc, e)
			}
			p.ExternalAliases = append(p.ExternalAliases, Alias{Kind: e.kind, Site: fa.nodeID(m), Child: child, Position: e.pos, Detail: e.detail})
		}
	}
	sort.SliceStable(p.ExternalAliases, func(i, j int) bool {
		x, y := p.ExternalAliases[i], p.ExternalAliases[j]
		if x.Site != y.Site {
			return x.Site < y.Site
		}
		return x.Position+x.Kind < y.Position+y.Kind
	})
	// Borrowed storage.
	for _, m := range r.members {
		var keys []*node
		for b := range m.borrows {
			keys = append(keys, b)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].label != keys[j].label {
				return keys[i].label < keys[j].label
			}
			return keys[i].id < keys[j].id
		})
		for _, b := range keys {
			valid := "satisfied"
			if strings.HasPrefix(b.label, "result of") || strings.HasPrefix(b.label, "value received") {
				valid = "pending"
			}
			p.Borrowed = append(p.Borrowed, Borrowed{Source: b.label, Holder: fa.nodeID(m), Position: m.borrows[b], Valid: valid})
		}
	}
	// Cycles.
	for _, c := range cyclesOf(fa, r) {
		p.Cycles = append(p.Cycles, c)
	}
	for k, ei := range fa.edges {
		if ei.replaced && memberSet[k[0]] && memberSet[k[1]] {
			a.replaced = append(a.replaced, fa.nodeID(k[1])+" overwrites a slot of "+fa.nodeID(k[0])+" on every iteration")
		}
	}
	a.replaced = dedup(a.replaced)
	// Loop confinement.
	fa.confine(r, rootSet, memberSet, a, &p)
	// Concurrency kinds.
	concurrent := false
	unknownCall := false
	for _, e := range append(append([]escape{}, a.rootEsc...), a.childEsc...) {
		switch e.kind {
		case escGoroutine, escChannel, escClosure:
			concurrent = true
		case escUnknown, escRetains:
			unknownCall = true
		}
	}
	if len(r.members) > 1 || first.kind == "call_result" {
		a.taken = concurrent || unknownCall || slices.ContainsFunc(r.members, func(n *node) bool { return has(fa.taken, n) })
	}
	// Scope.
	switch {
	case a.spans:
		p.Lifetime.Scope = ScopeUnknown
	case a.returned && len(a.rootEsc) == 0 && len(a.childEsc) == 0:
		p.Lifetime.Scope = ScopeReturned
	case hasKind(a.rootEsc, escGlobal, escParamMem, escMap, escBoxedStore) && !concurrent && !unknownCall:
		p.Lifetime.Scope = ScopeUnbounded
	case len(a.rootEsc) > 0 || len(a.childEsc) > 0:
		p.Lifetime.Scope = ScopeUnknown
	case len(a.carried) > 0 || a.outside:
		p.Lifetime.Scope = ScopeLoopCarried
	case a.loopHeader != nil:
		p.Lifetime.Scope = ScopeIteration
	default:
		p.Lifetime.Scope = ScopeFunction
	}
	for c := range fa.assumptions {
		if c != "" {
			p.Assumptions = append(p.Assumptions, c)
		}
	}
	sort.Strings(p.Assumptions)
	a.pointerFree = true
	for _, m := range r.members {
		if !pointerFree(m) {
			a.pointerFree = false
		}
	}
	fa.release(r, &p, a)
	fa.derive(&p, a, concurrent, unknownCall)
	return p, a
}

func hasKind(es []escape, kinds ...string) bool {
	for _, e := range es {
		for _, k := range kinds {
			if e.kind == k {
				return true
			}
		}
	}
	return false
}

func cyclesOf(fa *funcAnalysis, r *reg) []Cycle {
	_, comps := scc(r.members, fa)
	var out []Cycle
	for _, c := range comps {
		self := len(c) == 1 && hasSelf(fa, c[0])
		if len(c) < 2 && !self {
			continue
		}
		cy := Cycle{Note: "static ownership cycle: a candidate-discovery signal; closure is decided by the independent escape and alias checks"}
		for _, n := range c {
			cy.Sites = append(cy.Sites, fa.nodeID(n))
		}
		in := map[*node]bool{}
		for _, n := range c {
			in[n] = true
		}
		for _, h := range c {
			for _, v := range fa.owned(h) {
				if in[v] {
					if ei := fa.edges[[2]*node{h, v}]; ei != nil && ei.dynamic {
						cy.RuntimeTopology = true
					}
				}
			}
		}
		if cy.RuntimeTopology {
			cy.Note += "; an edge is created under a loop or condition, so the static cycle may not exist at run time"
		}
		out = append(out, cy)
	}
	return out
}

func hasSelf(fa *funcAnalysis, n *node) bool {
	for _, v := range fa.owned(n) {
		if v == n {
			return true
		}
	}
	return false
}

// confine determines whether the region is confined to one iteration of its
// creating loop, filling a.carried / a.outside / a.loopHeader.
func (fa *funcAnalysis) confine(r *reg, roots, members map[*node]bool, a *assessment, p *Plan) {
	var hdr *ssa.BasicBlock
	var blocks map[*ssa.BasicBlock]bool
	var latches []*ssa.BasicBlock
	for _, n := range r.roots {
		if n.block == nil {
			continue
		}
		h, bl, lt := iterlife.InnermostLoop(n.block)
		if h == nil {
			hdr = nil
			break
		}
		if hdr == nil {
			hdr, blocks, latches = h, bl, lt
		} else if hdr != h {
			hdr = nil
			break
		}
	}
	if hdr == nil {
		return
	}
	a.loopHeader, a.loopBlocks = hdr, blocks
	p.Lifetime.Loop = &iterlife.Loop{Header: blockLabel(fa, hdr), Blocks: len(blocks)}
	for _, l := range latches {
		p.Lifetime.Loop.Latches = append(p.Lifetime.Loop.Latches, blockLabel(fa, l))
	}
	for m := range members {
		if m.block != nil && !blocks[m.block] {
			a.outside = true
			a.carried = append(a.carried, "member "+fa.nodeID(m)+" is allocated outside the loop")
		}
	}
	leads := fa.leading(func(n *node) bool { return members[n] })
	// Variable cells and other nodes outside the loop holding region storage.
	for _, n := range fa.nodes {
		if members[n] || n.block == nil || blocks[n.block] {
			continue
		}
		if has(leads, n) { // n is no member, so something that it holds leads to one
			a.carried = append(a.carried, "held by "+n.label+" declared outside the loop")
		}
	}
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			if _, ok := ins.(*ssa.DebugRef); ok {
				continue
			}
			for _, op := range ins.Operands(nil) {
				if op == nil || *op == nil {
					continue
				}
				set, ok := fa.pts[*op]
				if !ok || !intersects(set, leads) {
					continue
				}
				if !blocks[b] {
					a.carried = append(a.carried, "used after the loop at "+fa.pos(ins))
				}
				if ph, ok := ins.(*ssa.Phi); ok && b == hdr {
					a.carried = append(a.carried, "carried across iterations by "+ph.Name()+" at "+fa.pos(ins))
				}
			}
		}
	}
	a.carried = dedup(a.carried)
}

func intersects(s, other nset) bool {
	for n := range s {
		if has(other, n) {
			return true
		}
	}
	return false
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func blockLabel(fa *funcAnalysis, b *ssa.BasicBlock) string {
	for _, ins := range b.Instrs {
		if p := fa.pos(ins); p != "" {
			return p
		}
	}
	return fmt.Sprintf("block %d", b.Index)
}

// release fills release points and the static retention gap.
func (fa *funcAnalysis) release(r *reg, p *Plan, a *assessment) {
	fset := fa.g.Prog.SSA.Fset
	var maxUse int
	var maxPos string
	lines := map[*node]int{}
	for _, m := range r.members {
		if m.lastUse.IsValid() {
			pos := fset.Position(m.lastUse)
			lines[m] = pos.Line
			if pos.Line > maxUse {
				maxUse, maxPos = pos.Line, pos.String()
			}
		}
	}
	switch p.Lifetime.Scope {
	case ScopeIteration:
		end := ""
		endLine, endColumn := 0, 0
		if a.loopHeader != nil {
			for _, lt := range p.Lifetime.Loop.Latches {
				end = lt
			}
			// The iteration ends at the last instruction of the loop body
			// positioned after the region's last use.
			for b := range a.loopBlocks {
				for _, ins := range b.Instrs {
					if ins.Pos().IsValid() {
						// Ties on the line go to the larger column, so the
						// block map's order does not pick the position.
						if at := fset.Position(ins.Pos()); at.Line > endLine || (at.Line == endLine && at.Column > endColumn) {
							endLine, endColumn = at.Line, at.Column
							end = at.String()
						}
					}
				}
			}
		}
		p.Releases = append(p.Releases, ReleasePoint{Kind: "iteration_end", Position: end})
		fa.retention(p, lines, endLine, end)
	case ScopeFunction:
		p.Releases = append(p.Releases, ReleasePoint{Kind: "last_use", Position: maxPos})
		fa.retention(p, lines, maxUse, maxPos)
	case ScopeReturned:
		p.Releases = append(p.Releases, ReleasePoint{Kind: "caller"})
	}
}
