package region

import (
	"fmt"
	gotypes "go/types"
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
	// Producer results are resolved to a fixed point first: a function
	// returning the fresh result of another producer is itself a producer.
	info := map[*ssa.Function]*freshInfo{}
	// A stable pass needs at most one round per level of the call graph.
	// Partial results can omit a parameter a result derives from, so if the
	// bound is reached without stability (recursion that keeps changing),
	// they are all discarded and every in-scope call is treated as unknown.
	stable := false
	for round := 0; !stable && round <= len(g.Functions)+1; round++ {
		next := map[*ssa.Function]*freshInfo{}
		for _, fn := range g.Functions {
			if fn.Blocks == nil {
				continue
			}
			fa := newFuncAnalysis(g, fn, sums, info)
			fa.run()
			next[fn] = fa.freshResults()
		}
		stable = len(next) == len(info)
		for fn, fi := range next {
			if !fi.equal(info[fn]) {
				stable = false
			}
		}
		info = next
	}
	if !stable {
		info = map[*ssa.Function]*freshInfo{}
	}
	var consumers []*pendingConsumer
	for _, fn := range g.Functions {
		if fn.Blocks == nil {
			continue
		}
		fa := newFuncAnalysis(g, fn, sums, info)
		fa.run()
		plans, cons := fa.plans()
		rep.Regions = append(rep.Regions, plans...)
		consumers = append(consumers, cons...)
	}
	linkProducers(rep, consumers)
	authorise(ctx, rep)
	sort.SliceStable(rep.Regions, func(i, j int) bool { return rep.Regions[i].ID < rep.Regions[j].ID })
	for _, p := range rep.Regions {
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
	shared  []*node // members reachable from another root component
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

// holders returns the owned candidates referenced by h.
func (fa *funcAnalysis) owned(h *node) []*node {
	var out []*node
	for _, v := range sortedNodes(h.contents) {
		if fa.candidate(v) {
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
	for _, r := range regs {
		for _, m := range r.members {
			if len(reach[m]) > 1 {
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
		if as.a.iterationConfined() {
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
	for _, v := range sortedNodes(n.contents) {
		if fa.candidate(v) {
			m.Holds = append(m.Holds, fa.nodeID(v))
		}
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
	// Escapes.
	for _, m := range r.members {
		for _, e := range m.esc {
			if rootSet[m] && !r.cohort {
				if e.kind == escReturned {
					a.returned = true
					continue
				}
				a.rootEsc = append(a.rootEsc, e)
			} else if rootSet[m] && r.cohort {
				if e.kind == escReturned {
					a.returned = true
				}
				a.rootEsc = append(a.rootEsc, e)
			} else {
				a.childEsc = append(a.childEsc, e)
			}
			p.ExternalAliases = append(p.ExternalAliases, Alias{Kind: e.kind, Site: fa.nodeID(m), Child: !rootSet[m], Position: e.pos, Detail: e.detail})
		}
		if a.returned && rootSet[m] {
			for _, e := range m.esc {
				if e.kind == escReturned {
					p.ExternalAliases = append(p.ExternalAliases, Alias{Kind: e.kind, Site: fa.nodeID(m), Position: e.pos, Detail: e.detail})
				}
			}
		}
	}
	// A member reaching the same external holder as a root is the same
	// alias, not an independent escaping child.
	if len(a.rootEsc) > 0 {
		var kept []escape
		for _, c := range a.childEsc {
			dup := false
			for _, r := range a.rootEsc {
				if r.kind == c.kind && r.detail == c.detail && (c.kind == escGlobal || c.kind == escParamMem) {
					dup = true
				}
			}
			if !dup {
				kept = append(kept, c)
			}
		}
		a.childEsc = kept
		for i := range p.ExternalAliases {
			al := &p.ExternalAliases[i]
			for _, r := range a.rootEsc {
				if al.Child && al.Kind == r.kind && al.Detail == r.detail && (al.Kind == escGlobal || al.Kind == escParamMem) {
					al.Child = false
				}
			}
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
	// Variable cells and other nodes outside the loop holding region storage.
	for _, n := range fa.nodes {
		if members[n] || n.block == nil || blocks[n.block] {
			continue
		}
		for c := range reach(n.contents) {
			if members[c] {
				a.carried = append(a.carried, "held by "+n.label+" declared outside the loop")
				break
			}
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
				if !ok || !intersects(reach(set), members) {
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

func intersects(s nset, m map[*node]bool) bool {
	for n := range s {
		if m[n] {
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
